package ccc

import (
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
