package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func summaryTestConversation() Conversation {
	return Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "summary-session", Cwd: "/work/example"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "Summarize the retry policy for the 重试预算 🚀."},
			{Ordinal: 1, Role: "assistant", Content: "I will read the policy first."},
			{Ordinal: 2, Role: "assistant", ToolCalls: []ToolCall{{
				ToolUseID: "call-read", Name: "Read",
				InputJSON: `{"file_path":"/work/example/retry.go","limit":40}`,
			}}},
			{Ordinal: 3, Role: "user", ToolResults: []ToolResult{{
				ToolUseID: "call-read", Status: "completed", ContentRaw: "package retry\nconst MaxAttempts = 4\n",
			}}},
			{Ordinal: 4, Role: "assistant", Dialogue: "The policy allows four attempts.", DialogueProjected: true},
		},
	}
}

func summaryOptions(style string) ContinueOptions {
	value := style
	return ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex, Summary: &value,
	}
}

func TestSummaryStylesAreDeterministicAndDistinct(t *testing.T) {
	read := summaryTestConversation()
	bodies := map[string]string{}
	for _, style := range []string{SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions} {
		first, err := runSummary(read, read, nil, "", summaryOptions(style))
		if err != nil {
			t.Fatalf("%s: %v", style, err)
		}
		second, err := runSummary(read, read, nil, "", summaryOptions(style))
		if err != nil {
			t.Fatalf("%s second run: %v", style, err)
		}
		firstJSON, _ := json.Marshal(first.artifact)
		secondJSON, _ := json.Marshal(second.artifact)
		if string(firstJSON) != string(secondJSON) {
			t.Errorf("%s: two runs produced different artifacts", style)
		}
		if first.artifact.BodySHA256 != second.artifact.BodySHA256 ||
			first.report.SummarySHA256 != second.report.SummarySHA256 {
			t.Errorf("%s: two runs produced different digests", style)
		}
		if !utf8.ValidString(first.artifact.BodyMarkdown) {
			t.Errorf("%s: body is not valid UTF-8", style)
		}
		bodies[style] = first.artifact.BodyMarkdown
	}
	if bodies[SummaryStyleBrief] == bodies[SummaryStyleEvidence] ||
		bodies[SummaryStyleBrief] == bodies[SummaryStyleDecisions] ||
		bodies[SummaryStyleEvidence] == bodies[SummaryStyleDecisions] {
		t.Error("two styles produced the same body")
	}
	if !strings.Contains(bodies[SummaryStyleBrief], "## Opening user intent") ||
		!strings.Contains(bodies[SummaryStyleBrief], "## Tools observed") {
		t.Errorf("brief body lacks its sections:\n%s", bodies[SummaryStyleBrief])
	}
	if !strings.Contains(bodies[SummaryStyleEvidence], "## Turn index") ||
		!strings.Contains(bodies[SummaryStyleEvidence], "result: completed") {
		t.Errorf("evidence body lacks its index or result outcome:\n%s", bodies[SummaryStyleEvidence])
	}
	if !strings.Contains(bodies[SummaryStyleDecisions], "## Requests / prompts") ||
		!strings.Contains(bodies[SummaryStyleDecisions], "## Recorded actions") ||
		!strings.Contains(bodies[SummaryStyleDecisions], "## Final recorded state") {
		t.Errorf("decisions body lacks its sections:\n%s", bodies[SummaryStyleDecisions])
	}
}

func TestSummaryArtifactSerializesEmptySlicesAsArrays(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "empty-session"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	run, err := runSummary(read, read, nil, "", summaryOptions(SummaryStyleBrief))
	if err != nil {
		t.Fatalf("summarizing an empty session: %v", err)
	}
	encoded, err := json.Marshal(run.artifact)
	if err != nil {
		t.Fatalf("encoding the artifact: %v", err)
	}
	document := string(encoded)
	for _, key := range []string{
		`"summarized_regions":[]`, `"records":[]`,
		`"tool_names":[]`, `"undischarged_calls":[]`, `"error_results":[]`,
	} {
		if !strings.Contains(document, key) {
			t.Errorf("artifact JSON does not hold %s: %s", key, document)
		}
	}
	if strings.Contains(document, `null`) {
		t.Errorf("artifact JSON holds null: %s", document)
	}
	if run.artifact.Coverage.RecordCount != 0 || run.artifact.BodyMarkdown == "" {
		t.Errorf("empty session artifact = %+v", run.artifact)
	}
	if run.report.Totals.RecordsSummarized != 0 || len(run.report.SummarizedRegions) != 0 {
		t.Errorf("empty session report = %+v", run.report)
	}
}

func TestSummaryBoundedUTF8NeverSplitsRunes(t *testing.T) {
	read := summaryTestConversation()
	read.Messages[0].Content = strings.Repeat("重试预算🚀", 200)
	read.Messages[4].Dialogue = strings.Repeat("失败😀", 200)
	options := summaryOptions(SummaryStyleEvidence)
	budget := 256
	options.SummaryMaxBytes = &budget
	run, err := runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if !utf8.ValidString(run.artifact.BodyMarkdown) {
		t.Fatal("bounded body is not valid UTF-8")
	}
	if len(run.artifact.BodyMarkdown) > budget {
		t.Errorf("body is %d bytes, above the %d-byte budget", len(run.artifact.BodyMarkdown), budget)
	}
	if !run.artifact.Truncated {
		t.Error("artifact does not state truncation")
	}
	if !strings.Contains(run.artifact.BodyMarkdown, "truncated") {
		t.Errorf("bounded body states no truncation:\n%s", run.artifact.BodyMarkdown)
	}
}

func TestSummaryInvalidUTF8IsSanitizedWhileTheDigestHashesSourceBytes(t *testing.T) {
	first := summaryTestConversation()
	first.Messages[0].Content = "prompt \xff bytes"
	second := summaryTestConversation()
	second.Messages[0].Content = "prompt \xfe bytes"
	firstArtifact, _, err := newSummaryArtifact(first, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("summarizing invalid UTF-8: %v", err)
	}
	secondArtifact, _, err := newSummaryArtifact(second, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("summarizing invalid UTF-8: %v", err)
	}
	if firstArtifact.Coverage.SourceRecordsSHA256 == secondArtifact.Coverage.SourceRecordsSHA256 {
		t.Error("two different source byte sequences produced the same source digest")
	}
	span, _ := buildSummarySpan(first, []int{0, 1, 2, 3, 4})
	body, _ := boundSummaryBody(renderSummaryBody(firstArtifact, span), 4096)
	if !utf8.ValidString(body) {
		t.Error("rendered body is not valid UTF-8")
	}
	if !strings.Contains(body, "\uFFFD") {
		t.Errorf("invalid source bytes were not sanitized in the body:\n%s", body)
	}
}

func TestSummaryRespectsDialogueProvenance(t *testing.T) {
	read := summaryTestConversation()
	read.Messages[1] = Message{
		Ordinal: 1, Role: "assistant", Content: "rendered reasoning the model never wrote",
		Thinking: "a private trace", ContentRendersThinking: true,
		ToolCalls: []ToolCall{{ToolUseID: "call-unresolved", Name: "Read", InputJSON: `{"file_path":"/work/example/a.go"}`}},
	}
	read.Messages[2] = Message{Ordinal: 2, Role: "assistant", Content: "unprojected reader text"}
	run, err := runSummary(read, read, nil, "", summaryOptions(SummaryStyleEvidence))
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if strings.Contains(run.artifact.BodyMarkdown, "rendered reasoning the model never wrote") {
		t.Error("the unresolved record's rendered Content crossed into the summary")
	}
	if !strings.Contains(run.artifact.BodyMarkdown, "dialogue: unresolved (not restated)") {
		t.Errorf("unresolved dialogue is not disclosed:\n%s", run.artifact.BodyMarkdown)
	}
	unprojected := false
	for _, ref := range run.artifact.Provenance.Records {
		if ref.Ordinal == 1 && !ref.HasUnresolvedDialogue {
			t.Error("the unresolved record's provenance does not state it")
		}
		if ref.Ordinal == 2 && ref.HasUnprojectedDialogue {
			unprojected = true
		}
	}
	if !unprojected {
		t.Error("the record's unprojected projection is not stated in provenance")
	}
}

func TestSummarySingleTurnUsesTheWholeSessionAndReplaceKeepsTheDefaultTail(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "one-turn"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "one prompt"}},
	}
	options := summaryOptions(SummaryStyleBrief)
	options.SummaryMode = new(SummaryModeReplace)
	run, err := runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("summarizing one turn: %v", err)
	}
	if run.report.Totals.RecordsReplaced != 0 || len(run.report.RetainedRegions) != 1 {
		t.Errorf("default replace tail replaced the single record: %+v", run.report)
	}
	if !strings.Contains(run.report.Detail, "retained tail") {
		t.Errorf("a fully retained run does not state why nothing was summarized: %+v", run.report)
	}
	keep := 0
	options.SummaryKeepRecent = &keep
	run, err = runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("summarizing one turn with keep 0: %v", err)
	}
	if run.report.Totals.RecordsReplaced != 1 ||
		run.report.Totals.RecordsRetained != 0 ||
		len(run.conversation.Messages) != 1 {
		t.Errorf("keep 0 did not replace the single record: %+v", run.report)
	}
}

func TestSummaryExternalFileIsValidatedAndStamped(t *testing.T) {
	read := summaryTestConversation()
	path := filepath.Join(t.TempDir(), "external.md")
	if err := os.WriteFile(path, []byte("# Handoff\n\nThe retry policy allows four attempts.\n"), 0o600); err != nil {
		t.Fatalf("writing the external summary: %v", err)
	}
	options := ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
		SummaryFile: &path,
	}
	run, err := runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("carrying an external summary: %v", err)
	}
	if run.artifact.Origin != SummaryOriginExternalFile || run.artifact.Style != SummaryStyleExternal {
		t.Errorf("external artifact provenance = %+v", run.artifact)
	}
	if run.report.InputFile != "external.md" || run.artifact.BodyMarkdown != "# Handoff\n\nThe retry policy allows four attempts.\n" {
		t.Errorf("external body or label = %+v / %q", run.report, run.artifact.BodyMarkdown)
	}
	artifactPath := filepath.Join(t.TempDir(), "artifact.json")
	generated, _, err := newSummaryArtifact(read, []int{0, 1, 2, 3, 4}, SummaryStyleEvidence, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("building an artifact: %v", err)
	}
	span, _ := buildSummarySpan(read, []int{0, 1, 2, 3, 4})
	generated.BodyMarkdown = renderSummaryBody(generated, span)
	generated.BodyBytes = len(generated.BodyMarkdown)
	generated.BodySHA256 = fullSHA256(generated.BodyMarkdown)
	encoded, _ := json.Marshal(generated)
	if err := os.WriteFile(artifactPath, encoded, 0o600); err != nil {
		t.Fatalf("writing the artifact: %v", err)
	}
	options.SummaryFile = &artifactPath
	run, err = runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("carrying a JSON artifact: %v", err)
	}
	if run.artifact.Style != SummaryStyleEvidence || run.report.InputFile != "artifact.json" {
		t.Errorf("JSON artifact provenance = %+v / %+v", run.artifact, run.report)
	}
	if !strings.Contains(run.artifact.BodyMarkdown, "## Turn index") {
		t.Errorf("the artifact's body did not cross: %q", run.artifact.BodyMarkdown)
	}
}

func TestSummaryExternalFileRefusals(t *testing.T) {
	read := summaryTestConversation()
	directory := t.TempDir()
	empty := filepath.Join(directory, "empty.md")
	whitespace := filepath.Join(directory, "space.md")
	invalid := filepath.Join(directory, "invalid.md")
	oversized := filepath.Join(directory, "large.md")
	mismatch := filepath.Join(directory, "mismatch.json")
	malformed := filepath.Join(directory, "malformed.json")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(whitespace, []byte("  \n\t\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte{0xff, 0xfe, 'x'}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oversized, []byte(strings.Repeat("a", 300)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(malformed, []byte(`{"schema":`), 0o600); err != nil {
		t.Fatal(err)
	}
	artifact, _, err := newSummaryArtifact(read, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatal(err)
	}
	artifact.BodyMarkdown = "body"
	artifact.BodyBytes = 4
	artifact.BodySHA256 = fullSHA256("body")
	artifact.Source.Provider = "claude"
	artifact.Source.SessionID = "another-session"
	encoded, _ := json.Marshal(artifact)
	if err := os.WriteFile(mismatch, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	budget := summaryMinMaxBytes
	cases := []struct {
		name string
		path string
		max  int
	}{
		{name: "missing", path: filepath.Join(directory, "absent.md"), max: 4096},
		{name: "directory", path: directory, max: 4096},
		{name: "empty", path: empty, max: 4096},
		{name: "whitespace", path: whitespace, max: 4096},
		{name: "invalid-utf8", path: invalid, max: 4096},
		{name: "oversized", path: oversized, max: budget},
		{name: "malformed-json", path: malformed, max: 4096},
		{name: "mismatched-session", path: mismatch, max: 4096},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			path := item.path
			options := ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
				SummaryFile: &path, SummaryMaxBytes: &item.max,
			}
			_, err := runSummary(read, read, nil, "", options)
			if !errors.Is(err, ErrSummaryInputInvalid) {
				t.Fatalf("%s: error = %v, want ErrSummaryInputInvalid", item.name, err)
			}
		})
	}
}

func TestSummaryRegionsRefuseAnOrdinalTheReadDoesNotHold(t *testing.T) {
	read := summaryTestConversation()
	outside := "9"
	options := summaryOptions(SummaryStyleBrief)
	options.SummaryRegions = &outside
	if _, err := runSummary(read, read, nil, "", options); !errors.Is(err, ErrBadSummary) {
		t.Errorf("out-of-range region error = %v, want ErrBadSummary", err)
	}
	empty := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "empty"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	zero := "0"
	options.SummaryRegions = &zero
	if _, err := runSummary(empty, empty, nil, "", options); !errors.Is(err, ErrBadSummary) {
		t.Errorf("empty-session region error = %v, want ErrBadSummary", err)
	}
}

func TestSummaryReplaceWithoutRegionsCoversOnlyThePrefix(t *testing.T) {
	read := summaryTestConversation()
	options := summaryOptions(SummaryStyleBrief)
	options.SummaryMode = new(SummaryModeReplace)
	keep := 2
	options.SummaryKeepRecent = &keep
	run, err := runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if len(run.report.SummarizedRegions) == 0 || len(run.report.ReplacedRegions) == 0 {
		t.Errorf("replace report = %+v", run.report)
	}
	if len(run.report.RetainedRegions) == 0 {
		t.Errorf("replace report names no retained region: %+v", run.report)
	}
	if len(run.conversation.Messages) != 4 {
		t.Errorf("replace conversation holds %d messages, want the summary and three retained records",
			len(run.conversation.Messages))
	}
	if len(run.report.RetainedClosureRegions) == 0 {
		t.Error("the split call/result pair was not pulled into the retained tail")
	}
}

func TestSummaryEmptyDetailNamesWhatKeptTheNamedRegion(t *testing.T) {
	read := summaryTestConversation()
	options := summaryOptions(SummaryStyleBrief)
	options.SummaryMode = new(SummaryModeReplace)
	options.SummaryRegions = new("4")
	run, err := runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if len(run.report.SummarizedRegions) != 0 || run.report.Totals.RecordsSummarized != 0 {
		t.Errorf("a named region inside the retained tail was summarized: %+v", run.report)
	}
	if !strings.Contains(run.report.Detail, "stayed verbatim") {
		t.Errorf("detail = %q, want the retained set named", run.report.Detail)
	}
	if strings.Contains(run.report.Detail, "no carried record lies") {
		t.Errorf("detail = %q, but the named region is carried and retained", run.report.Detail)
	}
}

func TestSummaryOmitsARecordTheTargetCannotCarry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "carries-nothing.jsonl")
	if err := os.WriteFile(path, []byte("probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "carries-nothing", Cwd: "/work/example",
			SourcePath: path},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "hello"},
			{Ordinal: 1, Role: "system"},
			{Ordinal: 2, Role: "assistant", Content: "hi"},
		},
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "carries-nothing"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: read},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Summary: &style,
	})
	if err != nil {
		t.Fatalf("converting a session that holds a record carrying nothing: %v", err)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v", result.Verification.Structure)
	}
	if result.Conversion.Summary == nil || result.Conversion.Summary.Totals.RecordsSummarized != 2 {
		t.Errorf("summary totals = %+v", result.Conversion.Summary)
	}
	marked := ""
	for _, row := range result.Conversion.Dispositions {
		if row.Position == 1 {
			marked = row.Summary
		}
	}
	if marked != SummaryDispositionOmitted {
		t.Errorf("the record that carries nothing is marked %q, want %q", marked, SummaryDispositionOmitted)
	}
}

// TestSummaryKeepsThePairingTheReadCouldNotCloseUnpaired is the binding invariant on the reduced stream:
// two recorded calls share one tool-use id, so the read establishes no link for the result that names it,
// and replacing one call with the summary must not let the surviving call become that result's pair. The
// writer's own loss row names the result it cannot pair rather than publishing an invented link.
func TestSummaryKeepsThePairingTheReadCouldNotCloseUnpaired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ambiguous-tool-id.jsonl")
	if err := os.WriteFile(path, []byte("probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "read both files", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", ToolCalls: []ToolCall{{
			ToolUseID: "call-duplicated", Name: "Read",
			InputJSON: `{"file_path":"/work/project/a.go"}`}}},
		Message{Ordinal: 2, Role: "assistant", ToolCalls: []ToolCall{{
			ToolUseID: "call-duplicated", Name: "Read",
			InputJSON: `{"file_path":"/work/project/b.go"}`}}},
		Message{Ordinal: 3, Role: "user", Dialogue: "both reads finished", DialogueProjected: true,
			ToolResults: []ToolResult{{ToolUseID: "call-duplicated", Status: "completed",
				ContentRaw: "package a\n"}}},
	)
	read.Source.SourcePath = path
	style, replaceMode, keepRecent2 := SummaryStyleBrief, SummaryModeReplace, 2
	binding := keepAll(read)
	results := 0
	for _, handle := range binding.recordHandles() {
		bound, held := binding.record(handle)
		if !held {
			t.Fatalf("the read's own binding did not answer a record it minted")
		}
		for _, result := range bound.results {
			facts, held := binding.result(result)
			if !held {
				t.Fatalf("the read's own binding did not answer a result it minted")
			}
			if facts.Linked {
				t.Fatalf("the read linked a result two calls share the id of, so the case proves nothing")
			}
			results++
		}
	}
	if results != 1 {
		t.Fatalf("the read surfaced %d result(s), want the ambiguous one", results)
	}
	options := summaryOptions(SummaryStyleBrief)
	options.SummaryMode = &replaceMode
	options.SummaryKeepRecent = &keepRecent2
	run, err := runSummary(read, read, nil, "", options)
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if len(run.selection.units) != 0 {
		t.Errorf("the summary's selection closed %d unit(s) over a read that established none",
			len(run.selection.units))
	}
	if run.selection.unpaired != 1 {
		t.Errorf("the selection names %d unpaired result(s), want the ambiguous one",
			run.selection.unpaired)
	}
	for _, handle := range run.selection.binding.recordHandles() {
		bound, held := run.selection.binding.record(handle)
		if !held {
			t.Fatalf("the summary's own binding did not answer a record it minted")
		}
		for _, result := range bound.results {
			facts, held := run.selection.binding.result(result)
			if !held {
				t.Fatalf("the summary's own binding did not answer a result it minted")
			}
			if facts.Linked {
				t.Errorf("the result at ordinal %d answers a call the read never established it for",
					bound.message.Ordinal)
			}
		}
	}
	rollout, err := ConvertSelectedToCodexRollout(*run.selection, testOptions())
	if err != nil {
		t.Fatalf("lowering the summary's selection: %v", err)
	}
	if bytes.Contains(rollout.Data, []byte("function_call_output")) {
		t.Errorf("the rollout answers the ambiguous result with a call the read never paired it to:\n%s",
			rollout.Data)
	}
	if bytes.Contains(rollout.Data, []byte("package a")) {
		t.Errorf("the rollout writes the ambiguous result's output:\n%s", rollout.Data)
	}
	if loss := lossCount(t, rollout.Losses, "unpaired_tool_results"); loss.Count != 1 {
		t.Errorf("unpaired_tool_results = %+v, want the result the target cannot pair counted", loss)
	}

	// The whole conversion, not only its writer: the installed session verifies against the plan the
	// selection built from the source's own facts.
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: read},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Summary: &style, SummaryMode: &replaceMode, SummaryKeepRecent: &keepRecent2,
	})
	if err != nil {
		t.Fatalf("continuing with a summary over an ambiguous pairing: %v", err)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v", result.Verification.Structure)
	}
	installed, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading the installed session: %v", err)
	}
	if bytes.Contains(installed, []byte("function_call_output")) {
		t.Errorf("the installed session answers the ambiguous result with a call the read never "+
			"paired it to:\n%s", installed)
	}
	if loss := lossCount(t, result.Conversion.Losses, "unpaired_tool_results"); loss.Count != 1 {
		t.Errorf("conversion unpaired_tool_results = %+v", loss)
	}
}

// TestSummaryKeepsTheSystemRecordOmissionInTheConversionLosses pins the fidelity audit on the records the
// summary's delivery rule filters: no writer lowers their text, and their normal system_records omission
// must still travel in conversion.losses[] rather than disappearing because a summary was requested.
func TestSummaryKeepsTheSystemRecordOmissionInTheConversionLosses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "withheld-system-record.jsonl")
	if err := os.WriteFile(path, []byte("probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const bookkeeping = "provider bookkeeping text no target record holds"
	read := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "withheld-system", Cwd: "/work/example",
			SourcePath: path},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "hello"},
			{Ordinal: 1, Role: "system", Content: bookkeeping},
			{Ordinal: 2, Role: "assistant", Content: "hi"},
		},
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "withheld-system"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: read},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Summary: &style,
	})
	if err != nil {
		t.Fatalf("converting a session that holds a bookkeeping record: %v", err)
	}
	if loss := lossCount(t, result.Conversion.Losses, "system_records"); loss.Count != 1 ||
		loss.Disposition != DispositionOmitted {
		t.Errorf("system_records = %+v, want the record the delivery rule withheld counted", loss)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading the installed session: %v", err)
	}
	if bytes.Contains(data, []byte(bookkeeping)) {
		t.Errorf("the installed session holds the bookkeeping record's text:\n%s", data)
	}
	marked := ""
	for _, row := range result.Conversion.Dispositions {
		if row.Position == 1 {
			marked = row.Summary
		}
	}
	if marked != SummaryDispositionOmitted {
		t.Errorf("the bookkeeping record is marked %q, want %q", marked, SummaryDispositionOmitted)
	}
}

func TestSummarizeSourceSelectsAClosedSubset(t *testing.T) {
	read := summaryTestConversation()
	reader := &summaryFakeReader{conversation: read}
	spec := "2"
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: reader,
		Style: SummaryStyleEvidence, Selection: &spec,
	})
	if err != nil {
		t.Fatalf("summarizing a selection: %v", err)
	}
	if artifact.Coverage.RecordCount != 2 {
		t.Errorf("selection coverage = %+v, want the call and its counterpart", artifact.Coverage)
	}
	if len(artifact.Coverage.SummarizedRegions) != 1 || artifact.Coverage.SummarizedRegions[0] != "2-3" {
		t.Errorf("selection regions = %v, want 2-3", artifact.Coverage.SummarizedRegions)
	}
}

func TestSummarySourceRejectsArchivesAndUncharacterizedProviders(t *testing.T) {
	read := summaryTestConversation()
	reader := &summaryFakeReader{conversation: read}
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: reader, Style: SummaryStyleBrief,
	})
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if artifact.Schema != SummarySchema || artifact.Coverage.RecordCount != 5 {
		t.Errorf("artifact = %+v", artifact)
	}
	archive := read
	archive.Fidelity.ReadFrom = archiveRead
	reader.conversation = archive
	_, err = SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: reader, Style: SummaryStyleBrief,
	})
	if !errors.Is(err, ErrSummarySourceUnsupported) {
		t.Errorf("archive read error = %v, want ErrSummarySourceUnsupported", err)
	}
	reader.calls = 0
	_, err = SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "pi", ID: "pi-session"}, Reader: reader, Style: SummaryStyleBrief,
	})
	if !errors.Is(err, ErrSummaryUnsupported) {
		t.Errorf("unsupported provider error = %v, want ErrSummaryUnsupported", err)
	}
	if reader.calls != 0 {
		t.Errorf("an uncharacterized provider opened the source %d time(s)", reader.calls)
	}
}

type summaryFakeReader struct {
	conversation Conversation
	err          error
	calls        int
}

func (r *summaryFakeReader) Read(context.Context, Ref) (Conversation, error) {
	r.calls++
	return r.conversation, r.err
}

func TestSummaryNamesAnEmptySpanWithoutClaimingTheReadWasEmpty(t *testing.T) {
	read := summaryTestConversation()
	read.Messages[0] = Message{Ordinal: 0, Role: "system"}
	spec := "0"
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref:    Ref{Provider: "claude", ID: "summary-session"},
		Reader: &summaryFakeReader{conversation: read},
		Style:  SummaryStyleBrief, Selection: &spec,
	})
	if err != nil {
		t.Fatalf("summarizing an empty selection: %v", err)
	}
	if artifact.Coverage.RecordCount != 0 || artifact.Source.OrdinalSpace.Records == 0 {
		t.Fatalf("artifact coverage = %+v, want an empty span over a non-empty read",
			artifact.Coverage)
	}
	if !strings.Contains(artifact.BodyMarkdown, "empty span") {
		t.Errorf("body = %q, want the empty span named", artifact.BodyMarkdown)
	}
	if strings.Contains(artifact.BodyMarkdown, "the read returned no records") {
		t.Errorf("body = %q, but the read holds records", artifact.BodyMarkdown)
	}
	omitted := strings.Join(artifact.Sections.Omissions, "\n")
	if !strings.Contains(omitted, "empty_span:") {
		t.Errorf("omissions = %q, want the empty span disclosed", omitted)
	}
}

func TestSummaryEmptySessionConvertsWithZeroRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.jsonl")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	empty := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "empty-summary", Cwd: "/work/example",
			SourcePath: path},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "empty-summary"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: empty},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Summary: &style,
	})
	if err != nil {
		t.Fatalf("converting an empty summarized session: %v", err)
	}
	if result.Conversion.Summary == nil ||
		result.Conversion.Summary.SummarizedRegions == nil ||
		len(result.Conversion.Summary.SummarizedRegions) != 0 ||
		result.Conversion.Summary.Totals.RecordsSummarized != 0 {
		t.Errorf("empty-session summary report = %+v", result.Conversion.Summary)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v, want the summary-only artifact verified", result.Verification.Structure)
	}
}

func TestSummaryRefusesAnArchiveReadAfterReadingIt(t *testing.T) {
	projection := summaryTestConversation()
	projection.Fidelity.ReadFrom = archiveRead
	style := SummaryStyleBrief
	home := t.TempDir()
	_, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: projection},
		TargetHome: home, TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if !errors.Is(err, ErrSummarySourceUnsupported) {
		t.Fatalf("error = %v, want ErrSummarySourceUnsupported", err)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("a refused archive read wrote %d entr(ies) under the target home", len(entries))
	}
}

func summarySpanOmission(span summarySpan, prefix string) string {
	for _, omission := range span.omissions {
		if strings.HasPrefix(omission, prefix) {
			return omission
		}
	}
	return ""
}

func TestSummarySpanCountsOnlyItsOwnUnpairedFacts(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "reading a", DialogueProjected: true,
			SourceUUID: "c1", ToolCalls: []ToolCall{{ToolUseID: "call-in", Name: "Read",
				InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r1", ToolResults: []ToolResult{{
			ToolUseID: "call-in", Status: "completed", ContentRaw: "ok"}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "reading b", DialogueProjected: true,
			SourceUUID: "c2", ToolCalls: []ToolCall{{ToolUseID: "call-out", Name: "Read",
				InputJSON: `{"file_path":"b"}`}}},
		Message{Ordinal: 4, Role: "user", SourceUUID: "r2", ToolResults: []ToolResult{{
			ToolUseID: "call-out", Status: "completed", ContentRaw: "unread",
			PersistedOutputUnresolved: true}}},
	)
	cases := []struct {
		name string
		span []int
		want []string
		deny []string
	}{
		{name: "call-inside-result-outside", span: []int{0, 1},
			want: []string{"results_outside_span: 1"}, deny: []string{"unpaired_tool_results", "unresolved_tool_outputs"}},
		{name: "result-inside-call-outside", span: []int{0, 2},
			want: []string{"unpaired_tool_results: 1"},
			deny: []string{"results_outside_span", "unresolved_tool_outputs"}},
		{name: "unresolved-result-inside", span: []int{4},
			want: []string{"unresolved_tool_outputs: 1", "unpaired_tool_results: 1"},
			deny: []string{"results_outside_span"}},
		{name: "no-result-in-span", span: []int{0},
			want: nil, deny: []string{"unresolved_tool_outputs", "unpaired_tool_results", "results_outside_span"}},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			span, err := buildSummarySpan(read, item.span)
			if err != nil {
				t.Fatalf("building the span: %v", err)
			}
			for _, prefix := range item.want {
				if got := summarySpanOmission(span, prefix); got == "" ||
					!strings.HasPrefix(got, prefix+" ") {
					t.Errorf("omissions = %q, want %q", span.omissions, prefix)
				}
			}
			for _, prefix := range item.deny {
				if got := summarySpanOmission(span, prefix); got != "" {
					t.Errorf("omissions hold %q, want no %s", got, prefix)
				}
			}
		})
	}
}

func TestSummaryDisclosesDialogueItCouldNotEstablish(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Content: "[Thinking]\nthe plan\n[/Thinking]\nThen I ran it.",
			ContentRendersThinking: true, Thinking: "the plan", SourceUUID: "a1",
			ToolCalls: []ToolCall{{ToolUseID: "call-unresolved", Name: "Bash", InputJSON: `{"command":"pwd"}`}}},
		Message{Ordinal: 2, Role: "assistant", Content: "the reader's own words", SourceUUID: "a2"},
	)
	for _, style := range []string{SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions} {
		options := ContinueOptions{
			Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Summary: &style,
		}
		run, err := runSummary(read, read, nil, "", options)
		if err != nil {
			t.Fatalf("%s: summarizing: %v", style, err)
		}
		omitted := strings.Join(run.artifact.Sections.Omissions, "\n")
		if !strings.Contains(omitted, "unresolved_dialogue: 1 record(s)") {
			t.Errorf("%s: omissions = %q, want the unresolved dialogue disclosed", style, omitted)
		}
		if !strings.Contains(omitted, "unprojected_dialogue: 1 record(s)") {
			t.Errorf("%s: omissions = %q, want the unprojected dialogue disclosed", style, omitted)
		}
		if !strings.Contains(run.artifact.BodyMarkdown, "## Disclosure") ||
			!strings.Contains(run.artifact.BodyMarkdown, "unresolved_dialogue:") {
			t.Errorf("%s: body lacks the disclosure:\n%s", style, run.artifact.BodyMarkdown)
		}
		if strings.Contains(run.artifact.BodyMarkdown, "Then I ran it.") {
			t.Errorf("%s: the unresolved record's rendering leaked into the body:\n%s",
				style, run.artifact.BodyMarkdown)
		}
		if !strings.Contains(run.artifact.BodyMarkdown, "the reader's own words") {
			t.Errorf("%s: the unprojected record's own text is not restated:\n%s",
				style, run.artifact.BodyMarkdown)
		}
	}
}

func TestSummaryBranchedClaudeTranscriptContinuesWithASummary(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	if conversation.Branch == nil || !conversation.Branch.Resolved || conversation.Branch.Joined {
		t.Fatalf("the crafted read's branch answer = %+v, want resolved and not joined", conversation.Branch)
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: craftedClaudeSession}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: conversation},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if err != nil {
		t.Fatalf("continuing a branched Claude transcript with a summary: %v", err)
	}
	if result.Conversion.Summary == nil || result.Conversion.Summary.Totals.RecordsSummarized != 2 {
		t.Errorf("summary report = %+v, want the read's two delivered records summarized",
			result.Conversion.Summary)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v", result.Verification.Structure)
	}
}

type summaryOffLineBinding struct {
	boundSource
	handle recordHandle
}

func (b summaryOffLineBinding) onSourceLine(id recordHandle) (bool, bool) {
	if id == b.handle {
		return false, true
	}
	return b.boundSource.onSourceLine(id)
}

func TestSummaryLeavesOutRecordsTheReadEstablishesOffItsLine(t *testing.T) {
	read := summaryTestConversation()
	binding := keepAll(read)
	handles := binding.recordHandles()
	offLine := summaryOffLineBinding{boundSource: binding, handle: handles[2]}
	positions, inactive, err := summaryLinePositions(offLine, allPositions(binding))
	if err != nil {
		t.Fatalf("filtering the line: %v", err)
	}
	if inactive != 1 {
		t.Errorf("inactive = %d, want 1", inactive)
	}
	want := []int{0, 1, 3, 4}
	if len(positions) != len(want) {
		t.Fatalf("positions = %v, want %v", positions, want)
	}
	for index := range want {
		if positions[index] != want[index] {
			t.Errorf("positions = %v, want %v", positions, want)
			break
		}
	}
	kept, keptInactive, err := summaryLinePositions(binding, allPositions(binding))
	if err != nil || len(kept) != len(read.Messages) || keptInactive != 0 {
		t.Errorf("a read with no established membership kept %v inactive %d (error %v), want every record", kept, keptInactive, err)
	}
}

func TestSummaryLeavesOutBookkeepingRowsWithNoEvidence(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", IsSystem: true, Content: "bookkeeping text",
			Dialogue: "bookkeeping text", SourceUUID: "s1"},
		Message{Ordinal: 2, Role: "assistant", IsSystem: true, SourceUUID: "s2",
			ToolCalls: []ToolCall{{ToolUseID: "call-b", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "hi", DialogueProjected: true, SourceUUID: "a3"},
	)
	binding := keepAll(read)
	positions, withheld, err := summaryDeliverablePositions(
		binding, binding.recordHandles(), allPositions(binding), summaryDelivery{})
	if err != nil {
		t.Fatalf("planning the delivery: %v", err)
	}
	want := []int{0, 2, 3}
	if len(positions) != len(want) {
		t.Fatalf("delivered positions = %v, want %v", positions, want)
	}
	for index := range want {
		if positions[index] != want[index] {
			t.Errorf("delivered positions = %v, want %v", positions, want)
			break
		}
	}
	if len(withheld) != 1 || withheld[0].SourceUUID != "s1" {
		t.Errorf("withheld records = %+v, want the bookkeeping row whose text no target holds",
			withheld)
	}
}

func TestSummaryRecordsDigestHashesRawContent(t *testing.T) {
	build := func(content string) Conversation {
		return testConversation(
			Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
			Message{Ordinal: 1, Role: "assistant", Content: content, ContentRendersThinking: true,
				Thinking: "the plan", SourceUUID: "a1"},
		)
	}
	first, second := build("[Thinking]\nthe plan\n[/Thinking]\nran it"),
		build("[Thinking]\nthe plan\n[/Thinking]\nran it twice")
	firstSpan, err := buildSummarySpan(first, []int{0, 1})
	if err != nil {
		t.Fatalf("building the first span: %v", err)
	}
	if firstSpan.records[1].dialogue.Text != "" {
		t.Fatalf("the unresolved record carries dialogue %q", firstSpan.records[1].dialogue.Text)
	}
	firstDigest := summaryRecordsDigest(first, []int{0, 1})
	secondDigest := summaryRecordsDigest(second, []int{0, 1})
	if firstDigest == secondDigest {
		t.Errorf("digest = %s for both raw Contents, want the raw bytes hashed", firstDigest)
	}
}

func TestSummaryClosurePullsAreCanonical(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "early call", DialogueProjected: true,
			SourceUUID: "c1", ToolCalls: []ToolCall{{ToolUseID: "call-early", Name: "Read",
				InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "user", Dialogue: "note", DialogueProjected: true, SourceUUID: "u2"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "thinking", DialogueProjected: true, SourceUUID: "a3"},
		Message{Ordinal: 4, Role: "user", Dialogue: "more", DialogueProjected: true, SourceUUID: "u4"},
		Message{Ordinal: 5, Role: "assistant", Dialogue: "late call", DialogueProjected: true,
			SourceUUID: "c5", ToolCalls: []ToolCall{{ToolUseID: "call-late", Name: "Read",
				InputJSON: `{"file_path":"b"}`}}},
		Message{Ordinal: 6, Role: "user", SourceUUID: "r6", ToolResults: []ToolResult{{
			ToolUseID: "call-late", Status: "completed", ContentRaw: "late"}}},
		Message{Ordinal: 7, Role: "user", SourceUUID: "r7", ToolResults: []ToolResult{{
			ToolUseID: "call-early", Status: "completed", ContentRaw: "early"}}},
	)
	binding := keepAll(read)
	settings := summarySettings{mode: SummaryModeReplace, keepRecent: 2}
	summarized, retained, closure, err := summaryRegions(
		read, binding, binding.recordHandles(), allPositions(binding), settings, false)
	if err != nil {
		t.Fatalf("planning the replace: %v", err)
	}
	if len(closure) != 2 || closure[0] != 1 || closure[1] != 5 {
		t.Errorf("closure pulls = %v, want the ascending ordinals 1 and 5", closure)
	}
	if len(summarized) != 4 || len(retained) != 4 {
		t.Errorf("summarized = %v, retained = %v", summarized, retained)
	}
}

func TestSummarySyntheticRecordAvoidsASourceUUIDCollision(t *testing.T) {
	read := summaryTestConversation()
	digest := summaryRecordsDigest(read, []int{0, 1, 2, 3, 4})
	taken := "ccc-summary-" + prefix8(digest)
	read.Messages[4].SourceUUID = taken
	artifact, _, err := newSummaryArtifact(
		read, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("building the artifact: %v", err)
	}
	combined, _ := buildSummaryStream(read, []int{4}, artifact)
	if len(combined.Messages) != 2 {
		t.Fatalf("the combined stream holds %d message(s), want the summary and the kept record",
			len(combined.Messages))
	}
	summaryUUID := combined.Messages[0].SourceUUID
	if summaryUUID == taken {
		t.Errorf("the summary record reuses the source's own uuid %q", taken)
	}
	if summaryUUID != taken+"-2" {
		t.Errorf("summary uuid = %q, want the next free spelling %q", summaryUUID, taken+"-2")
	}
}

// TestSummaryHandoffSkipsAnOffLineRecordAfterTheBoundary pins the splice target: the handoff follows the
// last boundary a writer emits, but only the record carrying the last kept record's line hangs off it,
// so an abandoned-branch record that sits next in the file keeps its own parent.
func TestSummaryHandoffSkipsAnOffLineRecordAfterTheBoundary(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "before", DialogueProjected: true,
			SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", IsSystem: true, IsCompactBoundary: true,
			Content: "compacted so far", SourceUUID: "b2", SourceParentUUID: "a1"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "abandoned attempt", DialogueProjected: true,
			SourceUUID: "x3", SourceParentUUID: "a1"},
		Message{Ordinal: 4, Role: "assistant", Dialogue: "the kept line", DialogueProjected: true,
			SourceUUID: "a4", SourceParentUUID: "b2"},
	)
	retained := []int{0, 1, 2, 3, 4}
	artifact, _, err := newSummaryArtifact(
		read, retained, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("building the artifact: %v", err)
	}
	combined, origin := buildSummaryStream(read, retained, artifact)
	if len(combined.Messages) != len(retained)+1 {
		t.Fatalf("the combined stream holds %d message(s)", len(combined.Messages))
	}
	summaryIndex := -1
	for index, message := range combined.Messages {
		if message.Ordinal < 0 {
			summaryIndex = index
		}
	}
	if summaryIndex != 4 {
		t.Fatalf("the handoff sits at %d, want it after the abandoned record at 3", summaryIndex)
	}
	summaryUUID := combined.Messages[summaryIndex].SourceUUID
	if parent := combined.Messages[summaryIndex].SourceParentUUID; parent != "b2" {
		t.Errorf("the handoff names parent %q, want the boundary record %q", parent, "b2")
	}
	if parent := combined.Messages[3].SourceParentUUID; parent != "a1" {
		t.Errorf("the abandoned record names parent %q, want its own %q", parent, "a1")
	}
	if parent := combined.Messages[5].SourceParentUUID; parent != summaryUUID {
		t.Errorf("the kept line's first record names parent %q, want the handoff %q", parent, summaryUUID)
	}
	if origin[3] != 3 || origin[4] != -1 || origin[5] != 4 {
		t.Errorf("origin = %v, want the handoff between the source positions 3 and 4", origin)
	}
}

func TestSummaryNamesNoNotApplicableRegionWithoutASelect(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "system", SourceUUID: "s1"},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "hi", DialogueProjected: true, SourceUUID: "a2"},
	)
	regions := "1"
	style := SummaryStyleBrief
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Summary: &style, SummaryRegions: &regions,
	})
	if err != nil {
		t.Fatalf("summarizing: %v", err)
	}
	if run.report.NotApplicable != nil {
		t.Errorf("not-applicable = %+v, want none without --select", run.report.NotApplicable)
	}
	if !strings.Contains(run.report.Detail, "no carried record lies") {
		t.Errorf("detail = %q, want the named region answered as not carried", run.report.Detail)
	}
}

func TestSummarizeSourceAgreesWithTheContinueSummary(t *testing.T) {
	read := summaryTestConversation()
	read.Messages = append(read.Messages, Message{Ordinal: 5, Role: "system"})
	style := SummaryStyleBrief
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex, Summary: &style,
	})
	if err != nil {
		t.Fatalf("summarizing through the continue path: %v", err)
	}
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref:    Ref{Provider: "claude", ID: "summary-session"},
		Reader: &summaryFakeReader{conversation: read}, Style: SummaryStyleBrief,
	})
	if err != nil {
		t.Fatalf("summarizing through the standalone path: %v", err)
	}
	if artifact.Coverage.RecordCount != run.artifact.Coverage.RecordCount {
		t.Errorf("record counts = %d (standalone) and %d (continue)",
			artifact.Coverage.RecordCount, run.artifact.Coverage.RecordCount)
	}
	if strings.Join(artifact.Coverage.SummarizedRegions, ",") !=
		strings.Join(run.artifact.Coverage.SummarizedRegions, ",") {
		t.Errorf("summarized regions = %v (standalone) and %v (continue)",
			artifact.Coverage.SummarizedRegions, run.artifact.Coverage.SummarizedRegions)
	}
	if artifact.Coverage.SourceRecordsSHA256 != run.artifact.Coverage.SourceRecordsSHA256 ||
		artifact.BodySHA256 != run.artifact.BodySHA256 {
		t.Errorf("digests = %+v (standalone) and %+v (continue)", artifact.Coverage, run.artifact.Coverage)
	}
	if artifact.Coverage.RecordCount != len(read.Messages)-1 {
		t.Errorf("record count = %d, want the %d delivered records", artifact.Coverage.RecordCount,
			len(read.Messages)-1)
	}
}

func TestSummaryRenderersDoNotRestateUnestablishedDialogue(t *testing.T) {
	span := summarySpan{records: []summarySpanRecord{{
		ordinal: 1, role: "user",
		dialogue: recordDialogue{Text: "leaked rendering", State: dialogueUnestablished},
	}}}
	var out strings.Builder
	renderSummaryOpening(&out, span)
	renderSummaryDecisions(&out, span)
	if strings.Contains(out.String(), "leaked rendering") {
		t.Errorf("renderers published unestablished text:\n%s", out.String())
	}
}
