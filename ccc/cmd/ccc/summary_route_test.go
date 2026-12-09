package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
)

type reportedSummary struct {
	Schema                 string   `json:"schema"`
	Origin                 string   `json:"origin"`
	Style                  string   `json:"style"`
	Mode                   string   `json:"mode"`
	MaxBytes               int      `json:"max_bytes"`
	KeepRecent             int      `json:"keep_recent"`
	SummarizedRegions      []string `json:"summarized_regions"`
	ReplacedRegions        []string `json:"replaced_regions"`
	RetainedRegions        []string `json:"retained_regions"`
	RetainedClosureRegions []string `json:"retained_closure_regions"`
	SourceRecordsSHA256    string   `json:"source_records_sha256"`
	SummarySHA256          string   `json:"summary_sha256"`
	SummaryBytes           int      `json:"summary_bytes"`
	InputFile              string   `json:"input_file"`
	Truncated              bool     `json:"truncated"`
	Totals                 struct {
		RecordsSummarized int `json:"records_summarized"`
		RecordsReplaced   int `json:"records_replaced"`
		RecordsRetained   int `json:"records_retained"`
		SummaryBytes      int `json:"summary_bytes"`
	} `json:"totals"`
	Detail string `json:"detail"`
}

type reportedSummaryArtifact struct {
	Schema   string `json:"schema"`
	Origin   string `json:"origin"`
	Style    string `json:"style"`
	Coverage struct {
		SummarizedRegions []string `json:"summarized_regions"`
		RecordCount       int      `json:"record_count"`
	} `json:"coverage"`
	Provenance struct {
		Records []struct {
			Ordinal    int      `json:"ordinal"`
			ToolUseIDs []string `json:"tool_use_ids"`
		} `json:"records"`
	} `json:"provenance"`
	Sections struct {
		ToolNames []string `json:"tool_names"`
		Omissions []string `json:"omissions"`
	} `json:"sections"`
	BodyMarkdown string `json:"body_markdown"`
	BodyBytes    int    `json:"body_bytes"`
	BodySHA256   string `json:"body_sha256"`
	Truncated    bool   `json:"truncated"`
}

func TestSummaryFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	file := "summary.md"
	arms := []struct {
		name string
		args []string
	}{
		{name: "summary", args: []string{"--summary", "brief"}},
		{name: "summary-empty", args: []string{"--summary", ""}},
		{name: "summary-file", args: []string{"--summary-file", file}},
		{name: "summary-mode-only", args: []string{"--summary-mode", "replace"}},
		{name: "summary-regions-only", args: []string{"--summary-regions", "0"}},
		{name: "summary-keep-recent-only", args: []string{"--summary-keep-recent", "1"}},
		{name: "summary-max-bytes-only", args: []string{"--summary-max-bytes", "4096"}},
	}
	for _, source := range acceptedSources(t) {
		for _, target := range ccc.Targets() {
			if compactionPair(source, target) {
				continue
			}
			for _, arm := range arms {
				t.Run(source+"-to-"+target+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					args := append([]string{"continue", source + ":summary-refusal-test", "--to", target,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, stdout, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
					}
					if !strings.Contains(stderr, "refused on this pair") {
						t.Errorf("stderr = %q, want the pair's own refusal", stderr)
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

func TestTheSeamPairsRefuseABadSummaryRequestBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	file := "summary.md"
	arms := []struct {
		name string
		args []string
		want []string
	}{
		{name: "empty-style", args: []string{"--summary", ""}, want: []string{"--summary", "case-sensitive"}},
		{name: "padded-style", args: []string{"--summary", " brief "}, want: []string{"case-sensitive"}},
		{name: "unknown-style", args: []string{"--summary", "Brief"}, want: []string{"case-sensitive"}},
		{name: "both-sources", args: []string{"--summary", "brief", "--summary-file", file}, want: []string{"supply one"}},
		{name: "dependent-only", args: []string{"--summary-mode", "replace"}, want: []string{"requires"}},
		{name: "unknown-mode", args: []string{"--summary", "brief", "--summary-mode", "REPLACE"},
			want: []string{"case-sensitive"}},
		{name: "keep-recent-with-prepend", args: []string{"--summary", "brief", "--summary-keep-recent", "0"},
			want: []string{"setting of --summary-mode replace"}},
		{name: "negative-keep-recent", args: []string{"--summary", "brief", "--summary-mode", "replace",
			"--summary-keep-recent", "-1"}, want: []string{"at or above 0"}},
		{name: "small-max-bytes", args: []string{"--summary", "brief", "--summary-max-bytes", "255"},
			want: []string{"between"}},
		{name: "large-max-bytes", args: []string{"--summary", "brief", "--summary-max-bytes", "65537"},
			want: []string{"between"}},
		{name: "empty-regions", args: []string{"--summary", "brief", "--summary-regions", ""},
			want: []string{"empty specification"}},
		{name: "malformed-regions", args: []string{"--summary", "brief", "--summary-regions", "3-1"},
			want: []string{"cannot be read"}},
		{name: "empty-file", args: []string{"--summary-file", ""}, want: []string{"names no path"}},
		{name: "padded-file", args: []string{"--summary-file", "   "}, want: []string{"names no path"}},
	}
	for _, arm := range arms {
		for _, pair := range selectionPairCases() {
			t.Run(arm.name+"-"+pair.target, func(t *testing.T) {
				targetHome := t.TempDir()
				args := append([]string{"continue", pair.source + ":summary-refusal-test", "--to", pair.target,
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

func TestSummaryContinueReportsTheHandoffAndItsDispositions(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID, "--summary", "brief", "--json")...)
	if code != exitOK {
		t.Fatalf("exit %d (stderr %q)", code, stderr)
	}
	var document struct {
		Conversion struct {
			Summary      *reportedSummary `json:"summary"`
			Dispositions []struct {
				Position int    `json:"position"`
				Planned  string `json:"planned"`
				Summary  string `json:"summary"`
			} `json:"record_dispositions"`
			Losses []struct {
				Category    string `json:"category"`
				Disposition string `json:"disposition"`
				Count       int    `json:"count"`
			} `json:"losses"`
		} `json:"conversion"`
	}
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decoding the report: %v\n%s", err, stdout)
	}
	summary := document.Conversion.Summary
	if summary == nil {
		t.Fatalf("no summary block: %s", stdout)
	}
	if summary.Schema != ccc.SummarySchema || summary.Origin != ccc.SummaryOriginGenerated ||
		summary.Style != ccc.SummaryStyleBrief || summary.Mode != ccc.SummaryModePrepend {
		t.Errorf("summary block = %+v", summary)
	}
	if len(summary.SummarizedRegions) == 0 || summary.SummaryBytes == 0 ||
		len(summary.SourceRecordsSHA256) != 64 || len(summary.SummarySHA256) != 64 {
		t.Errorf("summary block = %+v", summary)
	}
	if len(document.Conversion.Dispositions) == 0 {
		t.Fatal("no disposition rows")
	}
	added := false
	for _, loss := range document.Conversion.Losses {
		if loss.Category == "summary_context_added" {
			added = loss.Count == 1 && loss.Disposition == "carried-with-caveat"
		}
	}
	if !added {
		t.Errorf("summary_context_added is missing: %+v", document.Conversion.Losses)
	}
	code, stdout, stderr = runCLI(t, continueArgs(sessionID, "--summary", "brief")...)
	if code != exitOK {
		t.Fatalf("human run exit %d (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "summary:") || !strings.Contains(stdout, "summary src:") {
		t.Errorf("human output has no summary block:\n%s", stdout)
	}
	if !strings.Contains(stdout, "summary src:  envelope ") {
		t.Errorf("human output does not label the summary's byte count as the envelope's:\n%s", stdout)
	}
	if strings.Contains(stdout, "重试预算") {
		t.Error("human output printed the summary body")
	}
}

func TestSummarizeOutputFallsBackWhenHardLinksAreUnavailable(t *testing.T) {
	original := linkSummaryFile
	t.Cleanup(func() { linkSummaryFile = original })
	linkSummaryFile = func(oldname, newname string) error {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: os.ErrPermission}
	}
	path := filepath.Join(t.TempDir(), "summary.json")
	if err := writeSummaryExclusive(path, []byte("the summary")); err != nil {
		t.Fatalf("writing the summary without hard links: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the output: %v", err)
	}
	if string(data) != "the summary" {
		t.Errorf("output = %q, want the document written", data)
	}
	if err := writeSummaryExclusive(path, []byte("again")); !errors.Is(err, ccc.ErrTargetExists) {
		t.Errorf("second write = %v, want ErrTargetExists", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "the summary" {
		t.Errorf("a refused write changed the file to %q (error %v)", data, err)
	}
}

func TestSummaryContinueRefusesAnInvalidFileWithNothingWritten(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	directory := t.TempDir()
	malformed := filepath.Join(directory, "malformed.json")
	if err := os.WriteFile(malformed, []byte(`{"schema":`), 0o600); err != nil {
		t.Fatal(err)
	}
	mismatch := filepath.Join(directory, "mismatch.json")
	artifact := ccc.SummaryArtifact{
		Schema: ccc.SummarySchema, Origin: ccc.SummaryOriginGenerated, Style: ccc.SummaryStyleBrief,
		Source:       ccc.SummarySource{Provider: "claude", SessionID: "another-session"},
		BodyMarkdown: "body",
	}
	encoded, _ := json.Marshal(artifact)
	if err := os.WriteFile(mismatch, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		path string
	}{
		{name: "missing", path: filepath.Join(directory, "absent.md")},
		{name: "directory", path: directory},
		{name: "malformed", path: malformed},
		{name: "mismatch", path: mismatch},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			home := t.TempDir()
			code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
				"--summary-file", item.path, "--target-home", home,
				"--target-binary", missingTargetBinary, "--verify", "none")
			if code != exitFailure {
				t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitFailure, stdout, stderr)
			}
			if !strings.Contains(stderr, "summary") {
				t.Errorf("stderr = %q, want the summary refusal", stderr)
			}
			if files := targetTreeFiles(t, home); len(files) != 0 {
				t.Errorf("a refused run wrote %d file(s): %v", len(files), files)
			}
		})
	}
}

func TestSummaryContinueStrictRefusesASplitBoundary(t *testing.T) {
	continueEnvironment(t)
	code, stdout, stderr := runCLI(t, "continue",
		"claude:d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58", "--to", "codex",
		"--select", "0-", "--strict-selection", "--summary", "evidence",
		"--summary-mode", "replace", "--summary-keep-recent", "5",
		"--target-home", t.TempDir(), "--target-binary", missingTargetBinary, "--verify", "none")
	if code != exitFailure {
		t.Fatalf("exit %d, want %d (stdout %q, stderr %q)", code, exitFailure, stdout, stderr)
	}
	if !strings.Contains(stderr, "--strict-selection") {
		t.Errorf("stderr = %q, want the strict refusal", stderr)
	}
}

func TestSummarizeWritesMarkdownJSONAndAnExclusiveFile(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, "summarize", "claude:"+sessionID)
	if code != exitOK {
		t.Fatalf("exit %d (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stdout, "[ccc:summary schema=ccc-summary/v1 origin=generated style=brief") {
		t.Errorf("markdown output = %q", stdout)
	}
	code, stdout, stderr = runCLI(t, "summarize", "claude:"+sessionID, "--style", "evidence", "--json")
	if code != exitOK {
		t.Fatalf("json exit %d (stderr %q)", code, stderr)
	}
	var artifact reportedSummaryArtifact
	if err := json.Unmarshal([]byte(stdout), &artifact); err != nil {
		t.Fatalf("decoding the artifact: %v\n%s", err, stdout)
	}
	if artifact.Schema != ccc.SummarySchema || artifact.Style != ccc.SummaryStyleEvidence ||
		artifact.Origin != ccc.SummaryOriginGenerated {
		t.Errorf("artifact = %+v", artifact)
	}
	if artifact.Coverage.RecordCount == 0 || len(artifact.Coverage.SummarizedRegions) == 0 ||
		len(artifact.Provenance.Records) != artifact.Coverage.RecordCount {
		t.Errorf("artifact coverage = %+v", artifact)
	}
	if artifact.BodyBytes != len(artifact.BodyMarkdown) || artifact.BodySHA256 == "" || artifact.Truncated {
		t.Errorf("artifact body = %+v", artifact)
	}
	output := filepath.Join(t.TempDir(), "summary.json")
	code, _, stderr = runCLI(t, "summarize", "claude:"+sessionID, "--json", "--output", output)
	if code != exitOK {
		t.Fatalf("output exit %d (stderr %q)", code, stderr)
	}
	first, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("reading the output: %v", err)
	}
	if !json.Valid(first) {
		t.Errorf("--output did not write the JSON artifact: %q", first)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatalf("statting the output: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("output mode = %v, want 0600", info.Mode().Perm())
	}
	code, _, stderr = runCLI(t, "summarize", "claude:"+sessionID, "--json", "--output", output)
	if code != exitFailure {
		t.Errorf("second --output exit %d, want %d (stderr %q)", code, exitFailure, stderr)
	}
	second, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("reading the output again: %v", err)
	}
	if string(first) != string(second) {
		t.Error("a refused --output overwrote the existing file")
	}
}

func TestSummarizeRefusesBadRequestsBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	original := newSummarizeReader
	t.Cleanup(func() { newSummarizeReader = original })
	reads := &countingSourceReads{}
	newSummarizeReader = func(config.Config) ccc.SourceReads { return reads }
	arms := []struct {
		name string
		args []string
		want string
	}{
		{name: "unsupported-provider", args: []string{"pi:01a1c335-7098-71c2-a91b-b5295c0464f5"},
			want: "not a source this build summarizes"},
		{name: "provider-before-format", args: []string{"pi:01a1c335-7098-71c2-a91b-b5295c0464f5",
			"--format", "yaml"}, want: "not a source this build summarizes"},
		{name: "empty-style", args: []string{"claude:x", "--style", ""}, want: "case-sensitive"},
		{name: "unknown-style", args: []string{"claude:x", "--style", "Brief"}, want: "case-sensitive"},
		{name: "conflicting-formats", args: []string{"claude:x", "--format", "markdown", "--json"},
			want: "two output formats"},
		{name: "unknown-format", args: []string{"claude:x", "--format", "yaml"}, want: "the formats are"},
		{name: "small-max-bytes", args: []string{"claude:x", "--summary-max-bytes", "10"}, want: "between"},
		{name: "strict-without-select", args: []string{"claude:x", "--strict-selection"},
			want: "strict arm of --select"},
		{name: "malformed-select", args: []string{"claude:x", "--select", "3-1"},
			want: "backwards"},
		{name: "empty-select", args: []string{"claude:x", "--select", ""},
			want: "empty specification"},
		{name: "empty-output", args: []string{"claude:x", "--output", ""}, want: "names no path"},
		{name: "padded-output", args: []string{"claude:x", "--output", "   "}, want: "names no path"},
	}
	for _, arm := range arms {
		t.Run(arm.name, func(t *testing.T) {
			reads.calls = 0
			code, stdout, stderr := runCLI(t, append([]string{"summarize"}, arm.args...)...)
			if code != exitUsage {
				t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
			}
			if !strings.Contains(stderr, arm.want) {
				t.Errorf("stderr = %q, want %q", stderr, arm.want)
			}
			if reads.calls != 0 {
				t.Errorf("the refused run read the source %d time(s)", reads.calls)
			}
		})
	}
}

func TestSummarizeMarkdownAtMaxBudgetRoundTripsThroughContinueSummaryFile(t *testing.T) {
	continueEnvironment(t)
	directory := t.TempDir()
	projectDir := filepath.Join(directory, "claude", "-work-large")
	if err := os.MkdirAll(projectDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sessionID := "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d"
	sessionPath := filepath.Join(projectDir, sessionID+".jsonl")
	var lines strings.Builder
	previous := ""
	for index := range 450 {
		entryType := "user"
		role := "user"
		if index%2 == 1 {
			entryType = "assistant"
			role = "assistant"
		}
		msgUUID := fmt.Sprintf("rec-%04d", index)
		line, err := json.Marshal(map[string]any{
			"type":       entryType,
			"uuid":       msgUUID,
			"parentUuid": previous,
			"sessionId":  sessionID,
			"cwd":        "/work/large",
			"timestamp":  "2026-12-10T00:00:00Z",
			"message": map[string]any{
				"role":    role,
				"content": strings.Repeat("evidence turn payload with detail ", 8),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		previous = msgUUID
		lines.Write(line)
		lines.WriteByte('\n')
	}
	if err := os.WriteFile(sessionPath, []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PROJECTS_DIR", filepath.Join(directory, "claude"))

	exportedPath := filepath.Join(directory, "exported.md")
	code, _, stderr := runCLI(t, "summarize", "claude:"+sessionID,
		"--style", "evidence", "--format", "markdown",
		"--summary-max-bytes", "65536", "--output", exportedPath)
	if code != exitOK {
		t.Fatalf("summarize exit %d (stderr %q)", code, stderr)
	}
	exportedBytes, err := os.ReadFile(exportedPath)
	if err != nil {
		t.Fatalf("reading exported markdown: %v", err)
	}
	if len(exportedBytes) <= 65536 {
		t.Fatalf("exported markdown is %d bytes, expected > 65536", len(exportedBytes))
	}

	targetHome := filepath.Join(directory, "codex-home")
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--summary-file", exportedPath, "--summary-max-bytes", "65536",
		"--target-home", targetHome, "--target-binary", missingTargetBinary,
		"--verify", "none", "--json")
	if code != exitOK {
		t.Fatalf("continue --summary-file exit %d (stdout %q, stderr %q)", code, stdout, stderr)
	}
	var report struct {
		Conversion struct {
			Summary *reportedSummary `json:"summary"`
		} `json:"conversion"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("decoding continue report: %v\n%s", err, stdout)
	}
	if report.Conversion.Summary == nil ||
		report.Conversion.Summary.Origin != ccc.SummaryOriginExternalFile ||
		report.Conversion.Summary.Style != ccc.SummaryStyleEvidence {
		t.Fatalf("summary report = %+v, want external-file/evidence", report.Conversion.Summary)
	}

	files := targetTreeFiles(t, targetHome)
	if len(files) != 1 {
		t.Fatalf("installed target files = %v, want 1", files)
	}
	installed, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("reading installed target: %v", err)
	}
	// Codex persists each user turn once in response_item and once in event_msg; parse the first
	// response_item message text directly to assert single-envelope wrapping.
	var summaryText string
	for _, rawLine := range strings.Split(strings.TrimSpace(string(installed)), "\n") {
		var record struct {
			Type    string `json:"type"`
			Payload struct {
				Type    string `json:"type"`
				Role    string `json:"role"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"payload"`
		}
		if err := json.Unmarshal([]byte(rawLine), &record); err != nil {
			continue
		}
		if record.Type == "response_item" && record.Payload.Type == "message" &&
			record.Payload.Role == "user" && len(record.Payload.Content) > 0 {
			summaryText = record.Payload.Content[0].Text
			break
		}
	}
	if !strings.HasPrefix(summaryText, "[ccc:summary schema=ccc-summary/v1 origin=external-file style=evidence ") {
		t.Fatalf("installed summary text did not open with external-file/evidence envelope: %q",
			summaryText[:min(len(summaryText), 160)])
	}
	if count := strings.Count(summaryText, "[ccc:summary schema="); count != 1 {
		t.Errorf("installed summary text opened [ccc:summary schema= %d time(s), want 1", count)
	}
	if count := strings.Count(summaryText, "[/ccc:summary]"); count != 1 {
		t.Errorf("installed summary text closed [/ccc:summary] %d time(s), want 1", count)
	}

	plainOver := filepath.Join(directory, "plain-over.md")
	if err := os.WriteFile(plainOver, []byte(strings.Repeat("p", 65537)), 0o600); err != nil {
		t.Fatal(err)
	}
	overHome := filepath.Join(directory, "codex-over")
	code, _, stderr = runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--summary-file", plainOver, "--summary-max-bytes", "65536",
		"--target-home", overHome, "--target-binary", missingTargetBinary, "--verify", "none")
	if code != exitFailure {
		t.Fatalf("oversized plain-text exit %d, want %d (stderr %q)", code, exitFailure, stderr)
	}
	if !strings.Contains(stderr, "--summary-max-bytes") {
		t.Errorf("oversized plain-text stderr = %q, want --summary-max-bytes refusal", stderr)
	}
	if leftover := targetTreeFiles(t, overHome); len(leftover) != 0 {
		t.Errorf("refused plain-text run wrote %v", leftover)
	}
}
