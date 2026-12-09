package ccc

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

const (
	harnessOutputMax      = 1 << 20
	harnessDiagnosticsMax = 4096
)

// installFile publishes a converted session exclusively via temp file + hard link so an existing
// target session is never overwritten and readers never observe partial writes. Refuses
// ErrNoExclusiveInstall on filesystems without hard links.
func installFile(home, subdir, projectDir, fileName string, data []byte, mode os.FileMode) (string, string, error) {
	directory := filepath.Join(home, subdir, filepath.FromSlash(projectDir))
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", "", fmt.Errorf("creating %s: %w", directory, err)
	}
	target := filepath.Join(directory, fileName)
	if _, err := os.Lstat(target); err == nil {
		return "", "", fmt.Errorf("%w: %s", ErrTargetExists, target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("checking %s: %w", target, err)
	}

	temp, err := os.CreateTemp(directory, "."+fileName+".tmp-")
	if err != nil {
		return "", "", fmt.Errorf("creating a temporary session file in %s: %w", directory, err)
	}
	tempName := temp.Name()
	cleanup := func() {
		temp.Close()
		removeFile(tempName)
	}
	if err := temp.Chmod(mode); err != nil {
		cleanup()
		return "", "", fmt.Errorf("restricting %s: %w", tempName, err)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return "", "", fmt.Errorf("writing %s: %w", tempName, err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return "", "", fmt.Errorf("flushing %s: %w", tempName, err)
	}
	if err := temp.Close(); err != nil {
		removeFile(tempName)
		return "", "", fmt.Errorf("closing %s: %w", tempName, err)
	}

	if err := linkSession(tempName, target); err != nil {
		removeFile(tempName)
		if errors.Is(err, os.ErrExist) {
			return "", "", fmt.Errorf("%w: %s", ErrTargetExists, target)
		}
		return "", "", fmt.Errorf("%w: %s: %v; install into a filesystem that supports hard links",
			ErrNoExclusiveInstall, directory, err)
	}
	if err := removeFile(tempName); err != nil {
		return target, "hard-link", fmt.Errorf("removing the temporary file %s: %w", tempName, err)
	}
	return target, "hard-link", nil
}

// verifyStructure reads an installed session back by exact path reference through the inherited
// AgentsView reader and runs the route's structural comparison without mutating cfg.AgentDirs.
func verifyStructure(
	ctx context.Context,
	sessionsDir string,
	agent parser.AgentType,
	method, readerMessage, readerLabel, targetPath string,
	installedBytes func(targetPath string) ([]byte, error),
	compare func(readBack Conversation, installed []byte) roundTripComparison,
	cfg config.Config,
) (StructureVerification, error) {
	verification := StructureVerification{
		State:      VerificationStateNotVerified,
		Method:     method,
		TargetPath: targetPath,
	}
	readerConfig := cfg
	dirs := make(map[parser.AgentType][]string, len(cfg.AgentDirs)+1)
	for name, roots := range cfg.AgentDirs {
		dirs[name] = roots
	}
	dirs[agent] = []string{sessionsDir}
	readerConfig.AgentDirs = dirs
	readerConfig.DisabledAgents = nil

	conversation, err := NewSourceReader(readerConfig).Read(ctx,
		Ref{Provider: string(agent), ID: verification.TargetPath})
	if err != nil {
		verification.Detail = "the inherited " + readerMessage + " reader could not read the installed session back: " + err.Error()
		return verification, nil
	}
	verification.ReadBack = readBackCounts(conversation)
	installed, err := installedBytes(verification.TargetPath)
	if err != nil {
		verification.Detail = "the installed session could not be read back for comparison: " + err.Error()
		return verification, nil
	}
	roundTrip := compare(conversation, installed)
	verification.NotReadBackVerbatim = roundTrip.notReadBackVerbatim
	if len(roundTrip.differences) > 0 {
		verification.Detail = "the installed session does not hold the evidence in the target document: " +
			strings.Join(roundTrip.differences, "; ")
		return verification, nil
	}
	verification.State = VerificationStateVerified
	verification.Detail = roundTrip.detail(readerLabel)
	return verification, nil
}

func plainRoundTripReader() roundTripReader {
	return roundTripReader{
		classifiesAway: func(Message) bool { return false },
		kindOf: func(message Message) (TargetItemKind, bool) {
			switch parser.RoleType(message.Role) {
			case parser.RoleUser:
				return ItemUser, true
			case parser.RoleTool:
				return "", false
			default:
				return ItemAssistant, true
			}
		},
	}
}

// piRoundTripReader is the Pi family's own: the same rules as the plain reader, plus the `thinking` block
// the family's reader projects as a message's plaintext trace, which is the shape those writers persist a
// source trace in.
func piRoundTripReader() roundTripReader {
	reader := plainRoundTripReader()
	reader.reasoning = true
	return reader
}

func probeBinary(
	ctx context.Context, binary, defaultBinary string,
	versionOf func(output string) string,
	noVersion func(path, output string) string,
) harnessProbe {
	if strings.TrimSpace(binary) == "" {
		binary = defaultBinary
	}
	probe := harnessProbe{Binary: binary}
	path, err := exec.LookPath(binary)
	if err != nil {
		probe.Detail = fmt.Sprintf("%s is not on PATH", binary)
		return probe
	}
	probe.Found = true
	probe.Binary = path
	output, err := runBounded(ctx, path, 30*time.Second, "--version")
	if err != nil {
		probe.Detail = fmt.Sprintf("%s --version failed: %v", path, err)
		return probe
	}
	if version := versionOf(output); version != "" {
		probe.Version = version
		return probe
	}
	probe.Detail = noVersion(path, output)
	return probe
}

// childEnvironment builds a deterministic child environment with homeEnv and set applied and
// denied/alsoDeny stripped case-insensitively (required on Windows where os/exec keeps the last
// matching casing).
func childEnvironment(home, homeEnv string, denied []string, set map[string]string, alsoDeny ...string) []string {
	blocked := make(map[string]struct{}, len(denied)+len(alsoDeny)+len(set))
	for _, name := range denied {
		blocked[strings.ToUpper(name)] = struct{}{}
	}
	for _, name := range alsoDeny {
		blocked[strings.ToUpper(name)] = struct{}{}
	}
	for name := range set {
		blocked[strings.ToUpper(name)] = struct{}{}
	}
	environment := make([]string, 0, len(os.Environ())+1+len(set))
	for _, entry := range os.Environ() {
		name, _, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		folded := strings.ToUpper(name)
		if _, deny := blocked[folded]; deny {
			continue
		}
		if folded == homeEnv {
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment, homeEnv+"="+home)
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		environment = append(environment, name+"="+set[name])
	}
	sort.Strings(environment)
	return environment
}

func runRouteTurn(
	ctx context.Context, executable, cwd string, args []string, environment []string,
	timeout time.Duration, stderr io.Writer,
) (string, string, error) {
	answer := newBoundedBuffer(harnessOutputMax)
	diagnostics, err := runHarnessInvocation(ctx, executable, cwd, args, environment, timeout, stderr, answer)
	return answer.String(), diagnostics, err
}

func runRouteDocument(
	ctx context.Context, executable, cwd string, args []string, environment []string,
	timeout time.Duration, stderr io.Writer,
) (string, string, error) {
	answer := new(bytes.Buffer)
	diagnostics, err := runHarnessInvocation(ctx, executable, cwd, args, environment, timeout, stderr, answer)
	return answer.String(), diagnostics, err
}

func runHarnessInvocation(
	ctx context.Context, executable, cwd string, args []string, environment []string,
	timeout time.Duration, stderr io.Writer, answer io.Writer,
) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(runCtx, executable, args...)
	if dir := cwd; strings.TrimSpace(dir) != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			command.Dir = dir
		}
	}
	command.Env = environment
	diagnostics := newBoundedBuffer(harnessDiagnosticsMax)
	command.Stdout = answer
	if stderr != nil {
		command.Stderr = io.MultiWriter(diagnostics, stderr)
	} else {
		command.Stderr = diagnostics
	}
	err := command.Run()
	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return diagnostics.String(), fmt.Errorf("timed out after %s", timeout)
	}
	return diagnostics.String(), err
}

// skipJSONValue consumes one JSON value token by token instead of calling jsontext.SkipValue
// (which buffers the entire skipped subtree in memory).
func skipJSONValue(dec *jsontext.Decoder) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch token.Kind() {
	case '{', '[':
	default:
		return nil
	}
	depth := 1
	for depth > 0 {
		token, err := dec.ReadToken()
		if err != nil {
			return err
		}
		switch token.Kind() {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
	}
	return nil
}

// resolveRouteHome resolves the target home directory from explicit flag, env var, or defaultDir
// under $HOME, preserving leading/trailing whitespace in non-empty explicit or env paths.
func resolveRouteHome(explicit, homeEnv string, defaultDir ...string) (string, bool, error) {
	if strings.TrimSpace(explicit) != "" {
		home, err := filepath.Abs(explicit)
		if err != nil {
			return "", true, fmt.Errorf("resolving %s: %w", explicit, err)
		}
		return home, true, nil
	}
	if fromEnv := os.Getenv(homeEnv); strings.TrimSpace(fromEnv) != "" {
		home, err := filepath.Abs(fromEnv)
		if err != nil {
			return "", false, fmt.Errorf("resolving $%s: %w", homeEnv, err)
		}
		return home, false, nil
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", false, fmt.Errorf("resolving the home directory: %w", err)
	}
	return filepath.Join(append([]string{dir}, defaultDir...)...), false, nil
}
