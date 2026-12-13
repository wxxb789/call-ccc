package ccc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

// missingTargetBinary names a harness absent on every host so verification paths run deterministically.
const missingTargetBinary = "ccc-no-such-target-harness"

func hashFile(t *testing.T, path string) string {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if info.Size() == 0 {
		t.Fatalf("%s is empty", path)
	}
	digest, err := fileDigest(path)
	if err != nil {
		t.Fatalf("digesting %s: %v", path, err)
	}
	return digest
}

func continueCodex(t *testing.T, opts ContinueOptions) ContinueResult {
	t.Helper()
	if opts.Target == "" {
		opts.Target = TargetCodex
	}
	if opts.TargetHome == "" {
		opts.TargetHome = t.TempDir()
	}
	if opts.TargetBinary == "" {
		opts.TargetBinary = missingTargetBinary
	}
	result, err := Continue(t.Context(), opts)
	if err != nil {
		t.Fatalf("continuing %s:%s -> %s: %v", opts.Ref.Provider, opts.Ref.ID, opts.Target, err)
	}
	return result
}

func installCodexRolloutForTest(t *testing.T, conv Conversation, sessionID string) (CodexRollout, string, string) {
	t.Helper()
	opts := testOptions()
	if sessionID != "" {
		opts.SessionID = sessionID
	}
	rollout, err := ConvertToCodexRollout(conv, opts)
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	home := t.TempDir()
	installed, _, err := InstallCodexRollout(rollout, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	return rollout, installed, filepath.Join(home, codexSessionsSubdir)
}

func withLinkSessionHook(t *testing.T, hook func(orig func(string, string) error, oldname, newname string) error) {
	t.Helper()
	orig := linkSession
	linkSession = func(oldname, newname string) error { return hook(orig, oldname, newname) }
	t.Cleanup(func() { linkSession = orig })
}

func sourceFixtureCopy(
	t *testing.T, cfg config.Config, agent parser.AgentType, fixture, destination string,
) (config.Config, string) {
	t.Helper()
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}
	root := t.TempDir()
	copyPath := filepath.Join(root, destination)
	if err := os.MkdirAll(filepath.Dir(copyPath), 0o700); err != nil {
		t.Fatalf("creating copied project dir: %v", err)
	}
	if err := os.WriteFile(copyPath, data, 0o600); err != nil {
		t.Fatalf("writing copy: %v", err)
	}
	cfg.AgentDirs = map[parser.AgentType][]string{agent: {root}}
	return cfg, copyPath
}

func archiveFixtureCopy(t *testing.T, cfg config.Config, fixture, destination string) config.Config {
	t.Helper()
	cfg, copyPath := sourceFixtureCopy(t, cfg, parser.AgentClaude, fixture, destination)
	ingestor, err := NewIngestor(cfg, cfg.DBPath)
	if err != nil {
		t.Fatalf("building ingestor: %v", err)
	}
	if err := ingestor.IngestPaths(context.Background(), copyPath); err != nil {
		t.Fatalf("ingesting copy: %v", err)
	}
	if err := os.Remove(copyPath); err != nil {
		t.Fatalf("removing copy: %v", err)
	}
	return cfg
}

type fixedCoreReads struct{ conversation Conversation }

func (r fixedCoreReads) Read(context.Context, Ref) (Conversation, error) {
	return r.conversation, nil
}

func stoppedRunChecks(t *testing.T, result ContinueResult) {
	t.Helper()
	const reason = "the run stopped before this check ran"
	for _, block := range []struct{ name, state, detail string }{
		{"structure", result.Verification.Structure.State, result.Verification.Structure.Detail},
		{"load", result.Verification.Load.State, result.Verification.Load.Detail},
	} {
		if block.state != VerificationStateNotVerified || !strings.Contains(block.detail, reason) {
			t.Errorf("%s = %q (%q), want %q naming stopped run",
				block.name, block.state, block.detail, VerificationStateNotVerified)
		}
	}
	if result.Verification.Resume.State != VerificationStateNotRequested {
		t.Errorf("resume = %q, want %q", result.Verification.Resume.State, VerificationStateNotRequested)
	}
	if !strings.Contains(strings.Join(result.Warnings, " "), "the run stopped after the conversion") {
		t.Errorf("warnings = %v, want stopped-run warning", result.Warnings)
	}
}
