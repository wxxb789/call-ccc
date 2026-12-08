package ccc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// PiBinaryDefault is the executable a Pi target is resumed with when the caller named none.
const PiBinaryDefault = "pi"

const (
	piLoadTimeout   = 90 * time.Second
	piResumeTimeout = 5 * time.Minute
	piHomeEnv       = "PI_CODING_AGENT_DIR"
	// Set to the project subdirectory (not `<home>/sessions`): Pi 1.5.2 looks up sessions directly
	// inside PI_CODING_AGENT_SESSION_DIR and gives it precedence over settings.json.
	piSessionDirEnv = "PI_CODING_AGENT_SESSION_DIR"
)

var piVersionPattern = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+`)

// ProbePiBinary finds the Pi executable and reads its version (`pi --version` -> `1.5.2`).
func ProbePiBinary(ctx context.Context, binary string) harnessProbe {
	return probeBinary(ctx, binary, PiBinaryDefault, piVersionFrom, func(path, output string) string {
		return fmt.Sprintf("%s --version answered %q, which names no version",
			path, summariseText(strings.TrimSpace(output), 120))
	})
}

func piVersionFrom(output string) string {
	return piVersionPattern.FindString(output)
}

var piLoadEnvDenied = []string{
	"PI_API_KEY",
	"ANTHROPIC_API_KEY",
	"OPENAI_API_KEY",
	"OPENROUTER_API_KEY",
	"GOOGLE_API_KEY",
	"GEMINI_API_KEY",
	"XAI_API_KEY",
	"AWS_ACCESS_KEY_ID",
	"AWS_SECRET_ACCESS_KEY",
	"AZURE_OPENAI_API_KEY",
}

// PiLoadOptions configures one native Pi load verification.
type PiLoadOptions struct {
	Binary    string
	SessionID string
	Cwd       string
	Directory string
	FileName  string
	Data      []byte
	Installed string
	Timeout   time.Duration
	Stderr    io.Writer
}

// VerifyPiLoad drives `pi --mode rpc` against a throw-away copy of the converted session (loading
// appends records to the opened file) with provider credentials stripped, checks `get_state` and
// `get_messages`, runs an unknown-id control arm, and confirms the installed file digest is unchanged.
func VerifyPiLoad(ctx context.Context, opts PiLoadOptions) LoadVerification {
	verification := LoadVerification{
		State:     VerificationStateNotVerified,
		Method:    loadMethodPi,
		SessionID: opts.SessionID,
		Path:      opts.Installed,
		Cwd:       opts.Cwd,
	}
	binary := opts.Binary
	if strings.TrimSpace(binary) == "" {
		binary = PiBinaryDefault
	}
	path, err := resolvePiExecutable(binary)
	if err != nil {
		verification.Detail = fmt.Sprintf(
			"%s is not on PATH, so the installed session's native load could not be verified", binary)
		return verification
	}
	verification.Binary = path

	before, beforeErr := installedDigest(opts.Installed)

	scratch, err := os.MkdirTemp("", "ccc-pi-load-")
	if err != nil {
		verification.Detail = fmt.Sprintf("a scratch data directory could not be created for the check: %v", err)
		return verification
	}
	defer os.RemoveAll(scratch)
	copyPath, _, err := InstallPiSession(PiSession{
		Directory: opts.Directory,
		FileName:  opts.FileName,
		Data:      opts.Data,
	}, scratch)
	if err != nil {
		verification.Detail = fmt.Sprintf("the check's own copy of the session could not be written: %v", err)
		return verification
	}
	sessionsRoot := filepath.Join(scratch, piSessionsSubdir)
	copySessionDir := filepath.Join(sessionsRoot, opts.Directory)

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = piLoadTimeout
	}
	loaderCwd, err := piLoaderCwd(scratch, opts.Cwd)
	if err != nil {
		verification.Detail = fmt.Sprintf(
			"the installed session's native load could not be verified: %v", err)
		return verification
	}
	state, err := piAskLoader(ctx, path, scratch, copySessionDir, loaderCwd, opts.SessionID, opts.Data, timeout, opts.Stderr)
	if err != nil {
		verification.Detail = fmt.Sprintf(
			"the harness's own loader did not answer for session %s: %v", opts.SessionID, err)
		return verification
	}
	if state.SessionID != opts.SessionID {
		verification.Detail = fmt.Sprintf(
			"the harness answered about session %q, not the installed %q", state.SessionID, opts.SessionID)
		return verification
	}
	if want := piExpectedMessageCount(opts.Data); want > 0 && state.MessageCount != want {
		verification.Detail = fmt.Sprintf(
			"the harness loaded session %s with %d message(s), while the session file holds %d: the "+
				"conversation the loader built is not the one this conversion wrote",
			opts.SessionID, state.MessageCount, want)
		return verification
	}
	if state.SessionFile != "" && !sameFile(state.SessionFile, copyPath) {
		verification.Detail = fmt.Sprintf(
			"the harness answered from %s, not from the copy this check installed at %s",
			state.SessionFile, copyPath)
		return verification
	}

	unknown, err := newUUIDV4()
	if err != nil {
		verification.Detail = fmt.Sprintf("a control identity could not be generated: %v", err)
		return verification
	}
	_, controlErr := piAskLoader(ctx, path, scratch, copySessionDir, loaderCwd, unknown, nil, timeout, opts.Stderr)
	if controlErr == nil {
		verification.Detail = fmt.Sprintf(
			"the control arm answered for session %q, which this check never installed, so the loader is "+
				"not answering from the installed file", unknown)
		return verification
	}
	if !strings.Contains(controlErr.Error(), "No session found matching") {
		verification.Detail = fmt.Sprintf(
			"the control arm did not report the unknown session as missing; it answered: %s",
			summariseText(controlErr.Error(), 300))
		return verification
	}
	planted, plantedErr := piSessionNamed(sessionsRoot, unknown)
	if plantedErr != nil {
		verification.Detail = fmt.Sprintf(
			"the control arm did not report the unknown session as missing from a tree this check could "+
				"not read: %v", plantedErr)
		return verification
	}
	if planted != "" {
		verification.Detail = fmt.Sprintf(
			"the control arm wrote a session file for the unknown id %s (%s), so the missed lookup did "+
				"not stop before a new session was created", unknown, planted)
		return verification
	}

	if beforeErr != nil {
		verification.Detail = fmt.Sprintf(
			"the harness's loader resolved the installed session %s and the installed file could not be "+
				"read to confirm the check left it alone: %v", opts.SessionID, beforeErr)
		return verification
	}
	after, afterErr := installedDigest(opts.Installed)
	if afterErr != nil || after != before {
		verification.Detail = fmt.Sprintf(
			"the harness's loader resolved the installed session %s, and the check cannot report the "+
				"installed file as unchanged afterwards (%v)", opts.SessionID, afterErr)
		return verification
	}

	verification.State = VerificationStateVerified
	verification.Detail = fmt.Sprintf(
		"the harness's own loader read the session and answered about it (%s); the same question with an "+
			"unknown session id answered \"No session found matching\". The check ran against a "+
			"throw-away copy of the converted bytes (%s) with %s removed from the environment, so the "+
			"loader read the session without a model turn, and the installed file is unchanged (%s)",
		stateSummary(state), copyPath, strings.Join(piLoadEnvDenied, ", "), shortDigest(before))
	return verification
}

func piAskLoader(
	ctx context.Context, binary, home, sessionDir, cwd, sessionID string, data []byte,
	timeout time.Duration, stderr io.Writer,
) (piLoadState, error) {
	arguments := []string{
		"--mode", "rpc",
		"--session", sessionID,
		"--no-tools",
		"--offline",
	}
	stdin := strings.Join([]string{
		`{"id":"state","type":"get_state"}`,
		`{"id":"messages","type":"get_messages"}`,
	}, "\n") + "\n"
	responses, err := runPiLoaderRPC(ctx, binary, cwd, home, sessionDir, arguments, stdin, timeout, stderr)
	if err != nil {
		return piLoadState{}, err
	}
	state, err := readPiState(responses)
	if err != nil {
		return piLoadState{}, err
	}
	if len(data) > 0 {
		if detail, err := piMessageDetail(responses, data); err != nil {
			return piLoadState{}, err
		} else if detail != "" {
			return piLoadState{}, errors.New(detail)
		}
	}
	return state, nil
}

// piLoaderCwd validates and returns the session's recorded cwd verbatim (trimming only to check
// emptiness, since directory names may contain leading/trailing spaces). Pi prompts to fork when
// run from a directory whose project spelling differs from the session header's cwd.
func piLoaderCwd(_ string, sessionCwd string) (string, error) {
	if strings.TrimSpace(sessionCwd) == "" {
		return "", errors.New("the session records no working directory")
	}
	info, err := os.Stat(sessionCwd)
	if err != nil {
		return "", fmt.Errorf(
			"the session's recorded working directory %s is not readable here, and the harness resolves a "+
				"session id through the process's own working directory: %w", sessionCwd, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the session's recorded working directory %s is not a directory", sessionCwd)
	}
	return sessionCwd, nil
}

func runPiRPC(
	ctx context.Context, binary, cwd, home, sessionDir string, arguments []string, stdin string,
	timeout time.Duration, stderr io.Writer,
) ([]piRPCResponse, error) {
	return runHarnessRPC(ctx, binary, cwd, arguments, stdin,
		piEnvironment(home, sessionDir, piLoadEnvDenied), timeout, stderr)
}

var runPiLoaderRPC = runPiRPC

func piEnvironment(home, sessionDir string, denied []string) []string {
	return childEnvironment(home, piHomeEnv, denied, map[string]string{piSessionDirEnv: sessionDir})
}

func piResumeEnvironment(home, projectDir string) map[string]string {
	return map[string]string{
		piHomeEnv:       home,
		piSessionDirEnv: piSessionTree(home, projectDir),
	}
}

func piSessionTree(home, projectDir string) string {
	return filepath.Join(home, piSessionsSubdir, projectDir)
}

// piResumeArguments uses `-p` because Pi 1.5.2 otherwise opens its interactive TUI on a TTY.
func piResumeArguments(sessionID, prompt string) []string {
	return []string{"-p", "--session", sessionID, promptTerminator, prompt}
}

// PiResumeOptions configures one real Pi resume turn.
type PiResumeOptions struct {
	Home        string
	Binary      string
	SessionID   string
	ProjectDir  string
	Cwd         string
	SessionPath string
	Prompt      string
	Timeout     time.Duration
	Stderr      io.Writer
}

// VerifyPiResume runs one real turn in the installed Pi session using the exact printed invocation
// and confirms the session file grew on disk.
func VerifyPiResume(ctx context.Context, opts PiResumeOptions) ResumeVerification {
	verification := ResumeVerification{
		State:  VerificationStateNotVerified,
		Method: resumeMethodPi,
	}
	binary := opts.Binary
	if strings.TrimSpace(binary) == "" {
		binary = PiBinaryDefault
	}
	if strings.TrimSpace(opts.Prompt) == "" {
		verification.Detail = "no resume prompt was given, and call/ccc does not invent one: it becomes part of the session"
		return verification
	}
	path, err := resolvePiExecutable(binary)
	if err != nil {
		verification.Detail = fmt.Sprintf("%s is not on PATH, so no turn could be run in the installed session", binary)
		return verification
	}
	arguments := piResumeArguments(opts.SessionID, opts.Prompt)
	verification.Command = renderInvocation(append([]string{path}, arguments...),
		piResumeEnvironment(opts.Home, opts.ProjectDir), opts.Cwd)

	before, beforeErr := fileSize(opts.SessionPath)
	if beforeErr != nil {
		verification.Detail = fmt.Sprintf("the installed session %s could not be measured before the turn: %v",
			opts.SessionPath, beforeErr)
		return verification
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = piResumeTimeout
	}
	answer, diagnostics, runErr := runPiResumeTurn(ctx, path, opts.Cwd, opts.Home,
		piSessionTree(opts.Home, opts.ProjectDir), arguments, timeout, opts.Stderr)
	after, afterErr := fileSize(opts.SessionPath)
	verification.SessionBytesBefore = before
	verification.SessionBytesAfter = after
	growthDetail := turnGrowthDetail(before, after)
	if afterErr != nil {
		growthDetail = fmt.Sprintf(" (the installed session could not be measured after the turn: %v)", afterErr)
	}
	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	verification.ExitCode = &exitCode
	verification.Output, verification.OutputTruncated = boundedText(strings.TrimSpace(answer), 0)
	if runErr != nil {
		reason := strings.TrimSpace(answer)
		if reason == "" {
			reason = strings.TrimSpace(diagnostics)
		}
		verification.Detail = fmt.Sprintf("the harness did not answer: %s (exit status %d)%s",
			summariseText(reason, 300), exitCode, growthDetail)
		return verification
	}
	if strings.TrimSpace(answer) == "" {
		verification.Detail = fmt.Sprintf("the harness exited successfully and reported no answer%s", growthDetail)
		return verification
	}
	if afterErr != nil {
		verification.Detail = "the turn ran, but the installed session could not be measured afterwards: " + afterErr.Error()
		return verification
	}
	if after <= before {
		verification.Detail = fmt.Sprintf(
			"the harness answered from the installed session in one turn, but the session file did not "+
				"grow (%d bytes before and after), so the turn was not appended to the installed session", before)
		return verification
	}
	verification.State = VerificationStateVerified
	verification.Detail = fmt.Sprintf(
		"the harness answered from the installed session in one turn and wrote its own records into it%s",
		turnGrowthDetail(before, after))
	return verification
}

func runPiTurn(
	ctx context.Context, executable, cwd, home, sessionDir string, args []string, timeout time.Duration, stderr io.Writer,
) (string, string, error) {
	return runRouteTurn(ctx, executable, cwd, args, piEnvironment(home, sessionDir, nil), timeout, stderr)
}

var runPiResumeTurn = runPiTurn

var resolvePiExecutable = resolveTargetExecutable
