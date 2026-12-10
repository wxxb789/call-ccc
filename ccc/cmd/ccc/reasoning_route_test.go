package main

import (
	"encoding/json"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
)

const reasoningSessionID = "3d7f2a91-5c4e-4b16-9f82-6a1d0e4c7b53"

func reasoningPair(source, target string) bool {
	switch target {
	case ccc.TargetCodex, ccc.TargetPi, ccc.TargetOMP, ccc.TargetOpenCode:
		return source == "claude"
	case ccc.TargetClaude:
		return source == "codex"
	}
	return false
}

func TestReasoningFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	arms := []struct {
		name string
		args []string
		want string
	}{
		{name: "mode", args: []string{"--reasoning", "drop"}, want: "--reasoning"},
		{name: "empty-mode", args: []string{"--reasoning", ""}, want: "--reasoning"},
		{name: "regions", args: []string{"--reasoning-regions", "0"}, want: "--reasoning-regions"},
		{name: "preserve", args: []string{"--reasoning-preserve", "0"}, want: "--reasoning-preserve"},
		{name: "budget", args: []string{"--reasoning-max-bytes", "64"}, want: "--reasoning-max-bytes"},
	}
	for _, source := range acceptedSources(t) {
		for _, target := range ccc.Targets() {
			if reasoningPair(source, target) {
				continue
			}
			for _, arm := range arms {
				t.Run(source+"-to-"+target+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					args := append([]string{"continue", source + ":reasoning-refusal-test", "--to", target,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, stdout, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
					}
					if !strings.Contains(stderr, arm.want) {
						t.Errorf("stderr = %q, want it to name %s", stderr, arm.want)
					}
					if !strings.Contains(stderr, "reasoning traces are not handled on this pair") {
						t.Errorf("stderr = %q, want the pair's own refusal first", stderr)
					}
					if stdout != "" {
						t.Errorf("a refused run wrote a report: %q", stdout)
					}
					if reads.calls != 0 {
						t.Errorf("the refused run read the source %d time(s)", reads.calls)
					}
					if files := targetTreeFiles(t, targetHome); len(files) != 0 {
						t.Errorf("a refused run wrote %d file(s) under the target home: %v",
							len(files), files)
					}
				})
			}
		}
	}
}

func TestTheSeamPairsRefuseABadReasoningRequestBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	grammar := []struct {
		name string
		args []string
		want []string
	}{
		{name: "empty-mode", args: []string{"--reasoning", ""}, want: []string{"--reasoning", "case-sensitive"}},
		{name: "cased-mode", args: []string{"--reasoning", "Drop"}, want: []string{"--reasoning"}},
		{name: "dependent-regions", args: []string{"--reasoning-regions", "0"},
			want: []string{"--reasoning-regions", "requires"}},
		{name: "dependent-preserve", args: []string{"--reasoning-preserve", "0"},
			want: []string{"--reasoning-preserve", "requires"}},
		{name: "budget-with-drop", args: []string{"--reasoning", "drop", "--reasoning-max-bytes", "64"},
			want: []string{"--reasoning-max-bytes", "excerpt"}},
		{name: "budget-too-small", args: []string{"--reasoning", "excerpt", "--reasoning-max-bytes", "63"},
			want: []string{"--reasoning-max-bytes", "64"}},
		{name: "budget-too-large", args: []string{"--reasoning", "note", "--reasoning-max-bytes", "16385"},
			want: []string{"--reasoning-max-bytes", "16384"}},
		{name: "malformed-regions", args: []string{"--reasoning", "note", "--reasoning-regions", "0,,2"},
			want: []string{"--reasoning-regions", "grammar"}},
		{name: "overlap", args: []string{"--reasoning", "note", "--reasoning-regions", "0-2",
			"--reasoning-preserve", "2"}, want: []string{"common ordinal"}},
	}
	for _, arm := range grammar {
		for _, pair := range selectionPairCases() {
			t.Run(arm.name+"-"+pair.target, func(t *testing.T) {
				targetHome := t.TempDir()
				args := append([]string{"continue", pair.source + ":reasoning-refusal-test", "--to", pair.target,
					"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
				reads.calls = 0
				code, stdout, stderr := runCLI(t, args...)
				if code != exitUsage {
					t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
				}
				for _, want := range arm.want {
					if !strings.Contains(stderr, want) {
						t.Errorf("stderr = %q, want it to name %q", stderr, want)
					}
				}
				if strings.Contains(stderr, "0,,2") {
					t.Errorf("the refusal echoed the caller's specification: %q", stderr)
				}
				if stdout != "" {
					t.Errorf("a refused run wrote a report: %q", stdout)
				}
				if reads.calls != 0 {
					t.Errorf("the refused run read the source %d time(s)", reads.calls)
				}
				if files := targetTreeFiles(t, targetHome); len(files) != 0 {
					t.Errorf("a refused run wrote %d file(s)", len(files))
				}
			})
		}
	}
	target := []struct {
		name string
		args []string
	}{
		{name: "preserve", args: []string{"--reasoning", "preserve"}},
		{name: "excerpt", args: []string{"--reasoning", "excerpt"}},
		{name: "preserve-list", args: []string{"--reasoning", "note", "--reasoning-preserve", "0"}},
	}
	for _, source := range []string{"claude", "codex"} {
		for _, name := range []string{ccc.TargetCodex, ccc.TargetClaude} {
			if !reasoningPair(source, name) {
				continue
			}
			for _, arm := range target {
				t.Run("capability-"+source+"-to-"+name+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					args := append([]string{"continue", source + ":reasoning-refusal-test", "--to", name,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, _, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stderr %q)", code, exitUsage, stderr)
					}
					if !strings.Contains(stderr, "signed or encrypted artifact") {
						t.Errorf("stderr = %q, want the target-capability refusal", stderr)
					}
					if reads.calls != 0 {
						t.Errorf("the refused run read the source %d time(s)", reads.calls)
					}
				})
			}
		}
	}
}

func TestContinueReportsReasoningWithoutRawTraceText(t *testing.T) {
	continueEnvironment(t)
	traceTexts := []string{
		"Reading the fixture's own bytes before answering",
		"The trace exists only as persisted reasoning text",
		"A user row's trace is not assistant reasoning",
		strings.Repeat("重试预算🚀", 8),
	}
	humanHome := t.TempDir()
	code, stdout, stderr := runCLI(t, "continue", "claude:"+reasoningSessionID, "--to", ccc.TargetCodex,
		"--target-home", humanHome, "--target-binary", missingTargetBinary, "--verify", "none",
		"--reasoning", "drop")
	if code != exitOK {
		t.Fatalf("exit %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	for _, want := range []string{"reasoning:", "mode drop", "traces:", "dropped", "reasoning bytes:"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the human report lacks %q:\n%s", want, stdout)
		}
	}
	for _, needle := range traceTexts {
		if strings.Contains(stdout, needle) || strings.Contains(stderr, needle) {
			t.Errorf("the drop report leaked a trace body: %q", needle)
		}
	}

	jsonHome := t.TempDir()
	code, stdout, stderr = runCLI(t, "continue", "claude:"+reasoningSessionID, "--to", ccc.TargetCodex,
		"--target-home", jsonHome, "--target-binary", missingTargetBinary, "--verify", "none",
		"--reasoning", "note", "--json")
	if code != exitOK {
		t.Fatalf("exit %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	for _, needle := range traceTexts {
		if strings.Contains(stdout, needle) || strings.Contains(stderr, needle) {
			t.Errorf("the note report leaked a trace body: %q", needle)
		}
	}
	var document struct {
		Conversion struct {
			Reasoning map[string]json.RawMessage `json:"reasoning"`
			Rows      []struct {
				Ordinal   int    `json:"ordinal"`
				Reasoning string `json:"reasoning"`
			} `json:"record_dispositions"`
		} `json:"conversion"`
	}
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decoding the JSON report: %v", err)
	}
	block := document.Conversion.Reasoning
	if len(block) == 0 {
		t.Fatal("the JSON report carries no conversion.reasoning block")
	}
	for _, field := range []string{"eligible_regions", "affected_ordinals", "traces"} {
		if string(block[field]) == "null" || string(block[field]) == "" {
			t.Errorf("%s = %s, want an array", field, block[field])
		}
	}
	var preserved struct {
		Count   int               `json:"count"`
		Regions []json.RawMessage `json:"regions"`
	}
	if err := json.Unmarshal(block["preserved_regions"], &preserved); err != nil {
		t.Fatalf("decoding preserved_regions: %v", err)
	}
	if preserved.Regions == nil || preserved.Count != 0 {
		t.Errorf("preserved_regions = %s, want an empty regions array", block["preserved_regions"])
	}
	var traces []struct {
		Ordinal        int    `json:"ordinal"`
		Position       int    `json:"position"`
		Role           string `json:"role"`
		ReasoningOnly  bool   `json:"reasoning_only"`
		Action         string `json:"action"`
		OriginalBytes  int    `json:"original_bytes"`
		OriginalSHA256 string `json:"original_sha256"`
	}
	if err := json.Unmarshal(block["traces"], &traces); err != nil {
		t.Fatalf("decoding the trace rows: %v", err)
	}
	if len(traces) == 0 {
		t.Fatal("the note run audited no trace")
	}
	for _, trace := range traces {
		if trace.Ordinal < 0 || trace.Position < 0 || trace.Role == "" ||
			len(trace.OriginalSHA256) != 64 || trace.OriginalBytes <= 0 {
			t.Errorf("trace row = %+v", trace)
		}
	}
	rows := document.Conversion.Rows
	if len(rows) == 0 {
		t.Fatal("the note run reported no disposition table")
	}
	for _, row := range rows {
		if row.Reasoning == "" {
			t.Errorf("row %d carries no reasoning disposition", row.Ordinal)
		}
	}
}

func TestReasoningRedactionCompositionLeaksNoSecret(t *testing.T) {
	continueEnvironment(t)
	code, stdout, stderr := runCLI(t, "continue", "claude:"+reasoningSessionID, "--to", ccc.TargetCodex,
		"--target-home", t.TempDir(), "--target-binary", missingTargetBinary, "--verify", "none",
		"--redact", "secrets", "--reasoning", "note", "--json")
	if code != exitOK {
		t.Fatalf("exit %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	for _, stream := range []string{stdout, stderr} {
		if strings.Contains(stream, "abcabcabcabcabcabc") {
			t.Error("the composed CLI run leaked the synthetic secret")
		}
	}
	if !strings.Contains(stdout, `"reasoning_trace"`) {
		t.Error("the composed report audits no reasoning_trace span")
	}
}

func TestReasoningFlagsAreNamedByTheHelpSurface(t *testing.T) {
	code, stdout, stderr := runCLI(t, "continue", "-h")
	if code != exitOK {
		t.Fatalf("exit %d (stderr %q)", code, stderr)
	}
	for _, want := range []string{"--reasoning drop|preserve|excerpt|note",
		"--reasoning-regions SPEC", "--reasoning-preserve SPEC", "--reasoning-max-bytes N"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("continue help lacks %q", want)
		}
	}
}
