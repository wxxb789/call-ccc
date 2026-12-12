package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copilotShellUnsafeHome answers a Copilot CLI data directory a POSIX shell would act on, so the
// printed resume line has to quote it on every host.
func copilotShellUnsafeHome(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "copilot home")
}

// TestContinueToCopilotConvertsInstallsAndReportsTheRoute pins the target through the CLI: a supported
// source session installs as a new Copilot CLI session directory, the report separates converted /
// installed / verified, and the printed invocation names the data directory and the session.
func TestContinueToCopilotConvertsInstallsAndReportsTheRoute(t *testing.T) {
	isolatedEnvironment(t)
	home := copilotShellUnsafeHome(t)
	sessionID, sourcePath := claudeFixture(t)
	sourceBefore, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("reading the source fixture: %v", err)
	}
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "copilot",
		"--target-home", home, "--target-binary", missingTargetBinary, "--json")
	if code != exitOK {
		t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	var document reportedContinueDocument
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, stdout)
	}
	if document.Target != "copilot" || document.TargetSession.Provider != "copilot" {
		t.Errorf("target = %q / provider = %q", document.Target, document.TargetSession.Provider)
	}
	if document.Conversion.State != "converted" ||
		document.Conversion.Format != "github-copilot-cli-session-jsonl" {
		t.Errorf("conversion = %+v", document.Conversion)
	}
	if document.Installation.State != "installed" {
		t.Fatalf("installation = %+v, want the session installed", document.Installation)
	}
	wantPath := filepath.Join(home, "session-state", document.TargetSession.SessionID, "events.jsonl")
	if document.TargetSession.Path != wantPath {
		t.Errorf("path = %q, want %q", document.TargetSession.Path, wantPath)
	}
	if document.Verification.Structure.State != "verified" {
		t.Errorf("structure = %+v, want the installed session read back", document.Verification.Structure)
	}
	if document.TargetSession.ResumeEnvironment["COPILOT_HOME"] != home {
		t.Errorf("resume environment = %v, want the data directory named",
			document.TargetSession.ResumeEnvironment)
	}
	if !strings.Contains(document.TargetSession.ResumeCommand, "COPILOT_HOME='"+home+"'") {
		t.Errorf("resume command = %q, want the data directory quoted (it holds a space)",
			document.TargetSession.ResumeCommand)
	}
	if !strings.Contains(document.TargetSession.ResumeCommand, "--resume "+document.TargetSession.SessionID) {
		t.Errorf("resume command = %q, want the session named by id", document.TargetSession.ResumeCommand)
	}
	if !strings.Contains(document.TargetSession.ExecResumeCommand, "-p '<prompt>'") {
		t.Errorf("exec resume command = %q, want the one-turn form", document.TargetSession.ExecResumeCommand)
	}
	limits := map[string]bool{}
	for _, limit := range document.TargetSession.FormatLimits {
		limits[limit.Category] = true
	}
	for _, want := range []string{"resume_interface", "session_store", "tool_result_statuses"} {
		if !limits[want] {
			t.Errorf("format limits = %v, want %q named", limits, want)
		}
	}
	directory := filepath.Join(home, "session-state", document.TargetSession.SessionID)
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("reading the installed session directory: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, ",") != "events.jsonl,workspace.yaml" {
		t.Errorf("session directory holds %v, want the event log and workspace metadata only", names)
	}
	if _, err := os.Stat(filepath.Join(home, "session-store.db")); !os.IsNotExist(err) {
		t.Errorf("the install created a derived session-store.db: %v", err)
	}
	after, err := os.ReadFile(sourcePath)
	if err != nil || string(after) != string(sourceBefore) {
		t.Errorf("the conversion changed the source fixture (err %v)", err)
	}
}

// TestContinueFromCopilotThroughTheCLI pins the source direction through the CLI: the inherited Copilot
// CLI reader answers the reference and the conversion reaches a previously supported target.
func TestContinueFromCopilotThroughTheCLI(t *testing.T) {
	isolatedEnvironment(t)
	home := t.TempDir()
	code, stdout, stderr := runCLI(t, "continue",
		"copilot:0cb916db-26aa-40f2-86b5-1ba81b225fd2", "--to", "codex",
		"--target-home", home, "--target-binary", missingTargetBinary, "--json")
	if code != exitOK {
		t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	var document struct {
		reportedContinueDocument
		Source struct {
			Identity struct {
				Provider string `json:"provider"`
				Agent    string `json:"agent"`
			} `json:"identity"`
		} `json:"source"`
	}
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, stdout)
	}
	if document.Source.Identity.Provider != "copilot" || document.Source.Identity.Agent != "Copilot" {
		t.Errorf("source = %+v, want the Copilot CLI's own provider and label", document.Source)
	}
	if document.Conversion.ReadFrom != "source" || document.Conversion.Carried.ToolCalls != 3 {
		t.Errorf("conversion = %+v, want the fixture's three calls read from the source",
			document.Conversion)
	}
	if document.Verification.Structure.State != "verified" {
		t.Errorf("structure = %+v, want the installed Codex rollout read back",
			document.Verification.Structure)
	}
}

// TestContinueToCopilotDryRunWritesNothing pins the dry run's boundary: the conversion is checked in a
// throw-away tree, and the named target home is not created or written.
func TestContinueToCopilotDryRunWritesNothing(t *testing.T) {
	isolatedEnvironment(t)
	home := filepath.Join(t.TempDir(), "dry-run-home")
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "copilot",
		"--target-home", home, "--target-binary", missingTargetBinary, "--dry-run", "--json")
	if code != exitOK {
		t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	var document reportedContinueDocument
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, stdout)
	}
	if !document.Conversion.DryRun || document.Installation.State != "not-installed" {
		t.Errorf("dry run = %+v / installation = %+v", document.Conversion, document.Installation)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("the dry run created %s: %v", home, err)
	}
}

// TestContinueToCopilotLeavesTheEditorsUnsupported pins the product boundary: the Copilot CLI target
// does not make VS Code Copilot or Visual Studio Copilot writable.
func TestContinueToCopilotLeavesTheEditorsUnsupported(t *testing.T) {
	isolatedEnvironment(t)
	for _, target := range []string{"vscode-copilot", "visualstudio-copilot"} {
		code, stdout, stderr := runCLI(t, "continue",
			"copilot:0cb916db-26aa-40f2-86b5-1ba81b225fd2", "--to", target,
			"--target-home", t.TempDir(), "--target-binary", missingTargetBinary)
		if code != exitUsage {
			t.Errorf("--to %s = exit %d, want %d (stdout %q, stderr %q)", target, code, exitUsage,
				stdout, stderr)
		}
		if !strings.Contains(stderr, "this build writes") || !strings.Contains(stderr, target) {
			t.Errorf("--to %s refusal = %q, want the target named", target, stderr)
		}
	}
}
