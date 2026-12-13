package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
)

func TestInspectJSONReportsIdentityAndConversation(t *testing.T) {
	isolatedEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, "inspect", "claude:"+sessionID, "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	var inspection ccc.Inspection
	if err := json.Unmarshal([]byte(stdout), &inspection); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if inspection.Agent != "Claude Code" || inspection.Source == nil || inspection.Archive != nil {
		t.Fatalf("unexpected inspection: agent=%q source=%v archive=%v", inspection.Agent, inspection.Source != nil, inspection.Archive)
	}
	src := inspection.Source
	if src.Identity.Provider != "claude" || src.Identity.SessionID == "" ||
		!strings.HasSuffix(src.Identity.SourcePath, sessionID+".jsonl") ||
		src.Counts.Messages != 8 || src.Counts.ToolCalls != 1 || src.Counts.CompactBoundaries != 1 ||
		src.Fidelity.MalformedLines != 1 || src.Boundary != nil ||
		len(src.ToolNames) != 1 || src.ToolNames[0] != "Read" {
		t.Errorf("unexpected source report: %+v", src)
	}
	if !strings.Contains(stdout, `"upstream_revision": "`+upstreamRevision+`"`) {
		t.Errorf("JSON omits upstream_revision: %s", stdout)
	}
}

func TestInspectHumanOutputIsReadable(t *testing.T) {
	isolatedEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, "inspect", "claude:"+sessionID)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"claude:" + sessionID,
		"agent:        Claude Code",
		"conversation: 8 message(s)",
		"tools:        Read",
		"1 malformed line(s)",
		"carried:      AgentsView " + upstreamRevision,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
}

func TestInspectReportsArchiveStateWithoutCreatingOne(t *testing.T) {
	dataDir := isolatedEnvironment(t)
	dbPath := filepath.Join(dataDir, "sessions.db")
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("isolated dir already holds archive: %v", err)
	}
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, "inspect", "claude:"+sessionID)
	if code != 0 || !strings.Contains(stdout, "archive:      none at ") {
		t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("inspect created archive: %v", err)
	}
}

func TestInspectReadsTheArchiveItIsGiven(t *testing.T) {
	dataDir := isolatedEnvironment(t)
	sessionID, _ := ingestClaudeFixtureToDataDir(t, dataDir)
	code, stdout, stderr := runCLI(t, "inspect", "claude:"+sessionID, "--data-dir", dataDir)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"archive:      " + filepath.Join(dataDir, "sessions.db") + " [tool-payloads]",
		"archived:     7 message(s)",
		"agreement:    every archived message matches the source read",
		"tool-result-only message(s) are stored in the archive folded",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
}

func TestInspectResolvesAnArchiveBySourcePath(t *testing.T) {
	dataDir := isolatedEnvironment(t)
	_, fixture := ingestClaudeFixtureToDataDir(t, dataDir)
	code, stdout, stderr := runCLI(t, "inspect", "claude:"+fixture, "--data-dir", dataDir)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "archived id:") || strings.Contains(stdout, "is not in "+filepath.Join(dataDir, "sessions.db")+" yet") {
		t.Errorf("archive not resolved by source path:\n%s", stdout)
	}
}

func TestInspectHumanOutputForAnArchiveOnlySession(t *testing.T) {
	dataDir := isolatedEnvironment(t)
	sessionID, _ := ingestClaudeFixtureToDataDir(t, dataDir)
	t.Setenv("CLAUDE_PROJECTS_DIR", t.TempDir())

	code, stdout, stderr := runCLI(t, "inspect", "claude:"+sessionID, "--data-dir", dataDir)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"source:       not readable here (see warnings)",
		"archive:      " + filepath.Join(dataDir, "sessions.db") + " [tool-payloads]",
		"agreement:    not compared (the source was not readable)",
		"warning:      no readable source session for claude:" + sessionID,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}

	code, stdout, stderr = runCLI(t, "inspect", "claude:"+sessionID, "--data-dir", dataDir, "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	var doc struct {
		Archive struct {
			ContentShown         string `json:"content_shown"`
			SameMessagesAsSource *bool  `json:"same_messages_as_source"`
		} `json:"archive"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, `"same_messages_as_source": null`) ||
		doc.Archive.SameMessagesAsSource != nil || doc.Archive.ContentShown != "tool-payloads" {
		t.Errorf("unexpected JSON archive block: %s", stdout)
	}
}

func TestUsageErrors(t *testing.T) {
	isolatedEnvironment(t)
	for _, args := range [][]string{
		{"inspect"},
		{"inspect", "9f"},
		{"inspect", "no-such-agent:whatever"},
		{"inspect", "claude:"},
		{"inspect", "claude:9f2c1d47", "--no-such-option"},
		{"frobnicate"},
		{},
	} {
		code, stdout, stderr := runCLI(t, args...)
		if code != exitUsage || stdout != "" {
			t.Errorf("ccc %v: exit=%d stdout=%q stderr=%q, want exitUsage and empty stdout", args, code, stdout, stderr)
		}
	}
}

func TestInspectAcceptsAStoredAgentLabel(t *testing.T) {
	isolatedEnvironment(t)
	code, stdout, stderr := runCLI(t, "inspect", "freebuff:example-project:2026-07-15T20-01-32.065Z")
	if code != exitFailure || stdout != "" || strings.Contains(stderr, "unknown provider") {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"freebuff:example-project:2026-07-15T20-01-32.065Z", "freebuff"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q: %s", want, stderr)
		}
	}
}

func TestMissingSessionIsAFailureWithACandidateList(t *testing.T) {
	isolatedEnvironment(t)
	code, _, stderr := runCLI(t, "inspect", "claude:00000000-0000-4000-8000-000000000000")
	if code != exitFailure || !strings.Contains(stderr, "claude") || !strings.Contains(stderr, "codex") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestNoResultExitKeepsTheDiagnostics(t *testing.T) {
	dataDir := isolatedEnvironment(t)
	const unknown = "00000000-0000-4000-8000-000000000000"
	for _, tc := range []struct{ name, operand, diagnose string }{
		{"nothing readable answers", "claude:" + unknown, "no readable source session for claude:" + unknown},
		{"recorded on another machine", "claude:host-a~" + unknown, "was recorded on another machine"},
	} {
		for _, asJSON := range []bool{false, true} {
			suffix := ""
			args := []string{"inspect", tc.operand, "--data-dir", dataDir}
			if asJSON {
				suffix = " --json"
				args = append(args, "--json")
			}
			t.Run(tc.name+suffix, func(t *testing.T) {
				code, stdout, stderr := runCLI(t, args...)
				if code != exitFailure || stdout != "" {
					t.Errorf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
				}
				for _, want := range []string{tc.diagnose, "no archive at ", "no session found for " + tc.operand} {
					if !strings.Contains(stderr, want) {
						t.Errorf("stderr missing %q: %s", want, stderr)
					}
				}
			})
		}
	}
}

func TestHelpNeedsNoEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGENTSVIEW_DATA_DIR", filepath.Join(t.TempDir(), "absent"))
	code, stdout, _ := runCLI(t, "help")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"ccc inspect", "--json", "exit codes"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help missing %q", want)
		}
	}
	for _, args := range [][]string{{"inspect", "-h"}, {"inspect", "--help"}} {
		code, stdout, stderr := runCLI(t, args...)
		if code != exitOK || !strings.Contains(stdout, "usage: ccc inspect") {
			t.Errorf("ccc %v: exit=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
}
