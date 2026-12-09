package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
)

// compactionSessionID is the committed compaction fixture's own session id.
const compactionSessionID = "d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58"

// compactionPair names the pairs the shipped help surface says perform compaction: the five selection
// pairs. The matrices below use their own answer rather than the gate under test, so a gate that wrongly
// accepted a pair would not be skipped by its own list.
func compactionPair(source, target string) bool {
	switch target {
	case ccc.TargetCodex, ccc.TargetPi, ccc.TargetOMP, ccc.TargetOpenCode:
		return source == "claude"
	case ccc.TargetClaude:
		return source == "codex"
	}
	return false
}

// TestCompactionFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened pins the pair gate: each of the
// five flags is refused by name on every accepted source crossed with every target except the five
// lowering pairs, with the usage exit code, no read and no file written.
func TestCompactionFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	arms := []struct {
		name string
		args []string
		want string
	}{
		{name: "compact", args: []string{"--compact", "light"}, want: "--compact"},
		{name: "compact-empty", args: []string{"--compact", ""}, want: "--compact"},
		{name: "compact-regions", args: []string{"--compact", "light", "--compact-regions", "0"}, want: "--compact-regions"},
		{name: "protect", args: []string{"--compact", "dense", "--protect", "0"}, want: "--protect"},
		{name: "protect-recent", args: []string{"--compact", "light", "--protect-recent", "1"}, want: "--protect-recent"},
		{name: "max-bytes", args: []string{"--compact", "dense", "--compact-max-bytes", "64"}, want: "--compact-max-bytes"},
		{name: "dependent-without-compact", args: []string{"--protect", "0"}, want: "--protect"},
	}
	for _, source := range acceptedSources(t) {
		for _, target := range ccc.Targets() {
			if compactionPair(source, target) {
				continue
			}
			for _, arm := range arms {
				t.Run(source+"-to-"+target+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					args := append([]string{"continue", source + ":compaction-refusal-test", "--to", target,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, stdout, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
					}
					if !strings.Contains(stderr, "compaction") && !strings.Contains(stderr, arm.want) {
						t.Errorf("stderr = %q, want the named compaction refusal", stderr)
					}
					if !strings.Contains(stderr, arm.want) {
						t.Errorf("stderr = %q, want it to name %s", stderr, arm.want)
					}
					if strings.Contains(stderr, "usage:") {
						t.Errorf("the refusal quoted the usage text instead of a diagnostic of its own: %q", stderr)
					}
					if stdout != "" {
						t.Errorf("a refused run wrote a report: %q", stdout)
					}
					if reads.calls != 0 {
						t.Errorf("the refused run read the source %d time(s)", reads.calls)
					}
					if files := targetTreeFiles(t, targetHome); len(files) != 0 {
						t.Errorf("a refused run wrote %d file(s) under the target home: %v", len(files), files)
					}
				})
			}
		}
	}
}

// TestTheSeamPairsRefuseABadCompactionRequestBeforeTheSourceIsOpened pins the request's own refusals on
// the pairs that accept the flags.
func TestTheSeamPairsRefuseABadCompactionRequestBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	arms := []struct {
		name string
		args []string
		want []string
	}{
		{name: "empty-policy", args: []string{"--compact", ""}, want: []string{"--compact", "light", "dense"}},
		{name: "unknown-policy", args: []string{"--compact", "Deep"}, want: []string{"--compact", "light", "dense"}},
		{name: "empty-regions", args: []string{"--compact", "light", "--compact-regions", ""}, want: []string{"--compact-regions", "empty specification"}},
		{name: "malformed-regions", args: []string{"--compact", "light", "--compact-regions", "3-1"}, want: []string{"backwards"}},
		{name: "overlap", args: []string{"--compact", "light", "--compact-regions", "0-2", "--protect", "2-4"}, want: []string{"common ordinal"}},
		{name: "negative-recent", args: []string{"--compact", "light", "--protect-recent", "-1"}, want: []string{"--protect-recent"}},
		{name: "small-max-bytes", args: []string{"--compact", "dense", "--compact-max-bytes", "10"}, want: []string{"--compact-max-bytes", "64"}},
		{name: "non-integer-recent", args: []string{"--compact", "light", "--protect-recent", "two"}, want: []string{"invalid value"}},
		{name: "non-integer-max-bytes", args: []string{"--compact", "dense", "--compact-max-bytes", "ten"}, want: []string{"invalid value"}},
	}
	for _, arm := range arms {
		for _, pair := range selectionPairCases() {
			t.Run(arm.name+"-"+pair.target, func(t *testing.T) {
				targetHome := t.TempDir()
				args := append([]string{"continue", pair.source + ":compaction-refusal-test", "--to", pair.target,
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
				if reads.calls != 0 {
					t.Errorf("the refused run read the source %d time(s)", reads.calls)
				}
				if files := targetTreeFiles(t, targetHome); len(files) != 0 {
					t.Errorf("a refused run wrote %d file(s) under the target home: %v", len(files), files)
				}
			})
		}
	}
}

// reportedCompaction is the JSON shape a compaction case reads, declared here rather than the production
// type so a renamed field is a failing case instead of a silent zero.
type reportedCompaction struct {
	Policy   string `json:"policy"`
	MaxBytes int    `json:"max_bytes"`
	Totals   struct {
		RecordsInspected int `json:"records_inspected"`
		RecordsProtected int `json:"records_protected"`
		RecordsCompacted int `json:"records_compacted"`
		RecordsUnchanged int `json:"records_unchanged"`
		OriginalBytes    int `json:"original_bytes"`
		CompactedBytes   int `json:"compacted_bytes"`
		BytesSaved       int `json:"bytes_saved"`
	} `json:"totals"`
	Spans []struct {
		Ordinal        int    `json:"ordinal"`
		Position       int    `json:"position"`
		Kind           string `json:"kind"`
		OriginalBytes  int    `json:"original_bytes"`
		CompactedBytes int    `json:"compacted_bytes"`
		OriginalSHA256 string `json:"original_sha256"`
		Action         string `json:"action"`
	} `json:"compacted_spans"`
	Protected struct {
		Explicit struct {
			Count   int      `json:"count"`
			Regions []string `json:"regions"`
		} `json:"explicit_protect"`
		RecentTail struct {
			Count int `json:"count"`
		} `json:"recent_tail"`
		Boundary struct {
			Count int `json:"count"`
		} `json:"compact_boundary"`
		System struct {
			Count int `json:"count"`
		} `json:"system_record"`
	} `json:"protected_regions"`
}

type reportedCompactionDocument struct {
	Conversion struct {
		Compaction   *reportedCompaction `json:"compaction"`
		Dispositions []struct {
			Position   int    `json:"position"`
			Ordinal    int    `json:"ordinal"`
			Compaction string `json:"compaction"`
		} `json:"record_dispositions"`
		Losses []struct {
			Category    string `json:"category"`
			Disposition string `json:"disposition"`
			Count       int    `json:"count"`
		} `json:"losses"`
	} `json:"conversion"`
	TargetSession struct {
		Path string `json:"path"`
	} `json:"target_session"`
}

func compactionArgs(targetHome string, extra ...string) []string {
	args := []string{"continue", "claude:" + compactionSessionID, "--to", "codex",
		"--target-home", targetHome, "--target-binary", missingTargetBinary, "--verify", "none"}
	return append(args, extra...)
}

// TestCompactionReportIsWrittenOnBothSurfaces pins D3's CLI half: the JSON document carries the audit,
// the per-record compaction dispositions and the narrowed losses, the human block prints the policy, the
// protected regions and the byte totals, and the installed file carries the marker.
func TestCompactionReportIsWrittenOnBothSurfaces(t *testing.T) {
	_, targetHome := continueEnvironment(t)
	code, stdout, stderr := runCLI(t, compactionArgs(targetHome, "--compact", "light", "--json")...)
	if code != exitOK {
		t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	var document reportedCompactionDocument
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decoding the report: %v (stdout %q)", err, stdout)
	}
	report := document.Conversion.Compaction
	if report == nil {
		t.Fatal("the JSON document carries no conversion.compaction block")
	}
	if report.Policy != "light" || report.MaxBytes != 1024 {
		t.Errorf("policy/max bytes = %q/%d, want light/1024", report.Policy, report.MaxBytes)
	}
	if len(report.Spans) == 0 {
		t.Fatal("the report holds no compacted span")
	}
	for _, span := range report.Spans {
		if span.OriginalSHA256 == "" || span.OriginalBytes == 0 || span.CompactedBytes == 0 ||
			span.Action == "" {
			t.Errorf("incomplete span: %+v", span)
		}
	}
	if report.Totals.RecordsInspected == 0 ||
		report.Totals.RecordsCompacted+report.Totals.RecordsProtected+report.Totals.RecordsUnchanged !=
			report.Totals.RecordsInspected {
		t.Errorf("totals do not reconcile: %+v", report.Totals)
	}
	if report.Totals.BytesSaved <= 0 || len(report.Protected.Explicit.Regions) != 0 {
		t.Errorf("unexpected totals/protected regions: %+v", report.Totals)
	}
	if report.Protected.RecentTail.Count != 2 {
		t.Errorf("default recent tail = %d, want 2", report.Protected.RecentTail.Count)
	}
	if report.Protected.Boundary.Count == 0 {
		t.Error("the source compaction boundary was not reported protected")
	}
	dispositions := document.Conversion.Dispositions
	if len(dispositions) == 0 {
		t.Fatal("the report holds no record dispositions")
	}
	for index, row := range dispositions {
		if row.Position != index || row.Compaction == "" {
			t.Errorf("row %d = %+v, want a position and a compaction disposition", index, row)
		}
	}
	narrowed := map[string]int{}
	for _, loss := range document.Conversion.Losses {
		if loss.Disposition == "narrowed" {
			narrowed[loss.Category] = loss.Count
		}
	}
	for _, category := range []string{"compacted_dialogue", "compacted_tool_results", "compacted_tool_inputs"} {
		if _, ok := narrowed[category]; !ok {
			t.Errorf("the report does not carry a narrowed %s category", category)
		}
	}
	data, err := os.ReadFile(document.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading the installed session: %v", err)
	}
	if !strings.Contains(string(data), "[ccc:compacted policy=light") {
		t.Error("the installed session carries no compaction marker")
	}

	code, human, stderr := runCLI(t, compactionArgs(t.TempDir(), "--compact", "light")...)
	if code != exitOK {
		t.Fatalf("human run: exit %d (stderr %q)", code, stderr)
	}
	for _, want := range []string{
		"compaction:   policy light",
		"protected:    explicit",
		"recent-tail 2",
		"compacted:    dialogue",
		"bytes, ",
	} {
		if !strings.Contains(human, want) {
			t.Errorf("human output is missing %q:\n%s", want, human)
		}
	}
}

// TestCompactionIsRefusedOnAnArchiveReadWithTheFailureExit pins the read-dependent refusal's exit code:
// the command line was valid, so the run fails as a conversion rather than as a usage error.
func TestCompactionIsRefusedOnAnArchiveReadWithTheFailureExit(t *testing.T) {
	continueEnvironment(t)
	original := newContinueReader
	t.Cleanup(func() { newContinueReader = original })
	newContinueReader = func(config.Config) ccc.SourceReads { return archiveContinueReads{} }
	code, stdout, stderr := runCLI(t, compactionArgs(t.TempDir(), "--compact", "light")...)
	if code != exitFailure {
		t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitFailure, stdout, stderr)
	}
	if !strings.Contains(stderr, "compaction") || !strings.Contains(stderr, "archive") {
		t.Errorf("stderr = %q, want the read-dependent compaction refusal", stderr)
	}
}

// archiveContinueReads answers one archive projection, which compaction refuses.
type archiveContinueReads struct{}

func (archiveContinueReads) Read(context.Context, ccc.Ref) (ccc.Conversation, error) {
	return ccc.Conversation{
		Source:   ccc.SourceIdentity{Provider: "claude", SessionID: compactionSessionID},
		Fidelity: ccc.Fidelity{ReadFrom: "archive"},
		Messages: []ccc.Message{{Ordinal: 0, Role: "user", Content: "from the archive"}},
	}, nil
}

// TestCompactionHelpNamesEveryFlag pins the help surface callers learn the feature from.
func TestCompactionHelpNamesEveryFlag(t *testing.T) {
	code, stdout, stderr := runCLI(t, "help")
	if code != exitOK {
		t.Fatalf("exit %d (stderr %q)", code, stderr)
	}
	for _, want := range []string{
		"--compact POLICY", "--compact-regions SPEC", "--protect SPEC", "--protect-recent N",
		"--compact-max-bytes N", "[ccc:compacted", "light", "dense",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help is missing %q", want)
		}
	}
}
