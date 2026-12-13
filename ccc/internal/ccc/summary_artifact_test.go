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
				ToolUseID: "call-read", Name: "Read", InputJSON: `{"file_path":"/work/example/retry.go","limit":40}`,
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

type summaryFakeReader struct {
	conversation Conversation
	err          error
	calls        int
}

func (r *summaryFakeReader) Read(context.Context, Ref) (Conversation, error) {
	r.calls++
	return r.conversation, r.err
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
		if string(firstJSON) != string(secondJSON) ||
			first.artifact.BodySHA256 != second.artifact.BodySHA256 ||
			first.report.SummarySHA256 != second.report.SummarySHA256 ||
			!utf8.ValidString(first.artifact.BodyMarkdown) {
			t.Errorf("%s: non-deterministic or invalid UTF-8", style)
		}
		bodies[style] = first.artifact.BodyMarkdown
	}
	if bodies[SummaryStyleBrief] == bodies[SummaryStyleEvidence] ||
		bodies[SummaryStyleBrief] == bodies[SummaryStyleDecisions] ||
		bodies[SummaryStyleEvidence] == bodies[SummaryStyleDecisions] {
		t.Error("two styles produced the same body")
	}
	for style, wants := range map[string][]string{
		SummaryStyleBrief:     {"## Opening user intent", "## Tools observed"},
		SummaryStyleEvidence:  {"## Turn index", "result: completed"},
		SummaryStyleDecisions: {"## Requests / prompts", "## Recorded actions", "## Final recorded state"},
	} {
		for _, want := range wants {
			if !strings.Contains(bodies[style], want) {
				t.Errorf("%s body missing %q:\n%s", style, want, bodies[style])
			}
		}
	}
}

func TestSummaryArtifactSerializesEmptySlicesAsArrays(t *testing.T) {
	read := Conversation{Source: SourceIdentity{Provider: "claude", SessionID: "empty-session"}, Fidelity: Fidelity{ReadFrom: transcriptRead}}
	run, err := runSummary(read, read, nil, "", summaryOptions(SummaryStyleBrief))
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	encoded, err := json.Marshal(run.artifact)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	doc := string(encoded)
	for _, key := range []string{`"summarized_regions":[]`, `"records":[]`, `"tool_names":[]`, `"undischarged_calls":[]`, `"error_results":[]`} {
		if !strings.Contains(doc, key) {
			t.Errorf("JSON missing %s: %s", key, doc)
		}
	}
	if strings.Contains(doc, `null`) || run.artifact.Coverage.RecordCount != 0 || run.artifact.BodyMarkdown == "" ||
		run.report.Totals.RecordsSummarized != 0 || len(run.report.SummarizedRegions) != 0 {
		t.Errorf("empty session artifact/report = %+v / %+v", run.artifact, run.report)
	}
}

func TestSummaryBoundedUTF8NeverSplitsRunes(t *testing.T) {
	read := summaryTestConversation()
	read.Messages[0].Content = strings.Repeat("重试预算🚀", 200)
	read.Messages[4].Dialogue = strings.Repeat("失败😀", 200)
	opts := summaryOptions(SummaryStyleEvidence)
	budget := 256
	opts.SummaryMaxBytes = &budget
	run, err := runSummary(read, read, nil, "", opts)
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	if !utf8.ValidString(run.artifact.BodyMarkdown) || len(run.artifact.BodyMarkdown) > budget ||
		!run.artifact.Truncated || !strings.Contains(run.artifact.BodyMarkdown, "truncated") {
		t.Errorf("bounded body invalid: len=%d truncated=%v", len(run.artifact.BodyMarkdown), run.artifact.Truncated)
	}
}

func TestSummaryInvalidUTF8IsSanitizedWhileTheDigestHashesSourceBytes(t *testing.T) {
	first, second := summaryTestConversation(), summaryTestConversation()
	first.Messages[0].Content = "prompt \xff bytes"
	second.Messages[0].Content = "prompt \xfe bytes"
	a1, _, err := newSummaryArtifact(first, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("newSummaryArtifact first: %v", err)
	}
	a2, _, err := newSummaryArtifact(second, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("newSummaryArtifact second: %v", err)
	}
	if a1.Coverage.SourceRecordsSHA256 == a2.Coverage.SourceRecordsSHA256 {
		t.Error("distinct invalid UTF-8 bytes produced identical digest")
	}
	span, _ := buildSummarySpan(first, []int{0, 1, 2, 3, 4})
	body, _ := boundSummaryBody(renderSummaryBody(a1, span), 4096)
	if !utf8.ValidString(body) || !strings.Contains(body, "\uFFFD") {
		t.Errorf("body not sanitized: %q", body)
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
		t.Fatalf("runSummary: %v", err)
	}
	if strings.Contains(run.artifact.BodyMarkdown, "rendered reasoning the model never wrote") ||
		!strings.Contains(run.artifact.BodyMarkdown, "dialogue: unresolved (not restated)") {
		t.Errorf("unexpected body:\n%s", run.artifact.BodyMarkdown)
	}
	unprojected := false
	for _, ref := range run.artifact.Provenance.Records {
		if ref.Ordinal == 1 && !ref.HasUnresolvedDialogue {
			t.Error("ordinal 1 missing HasUnresolvedDialogue")
		}
		if ref.Ordinal == 2 && ref.HasUnprojectedDialogue {
			unprojected = true
		}
	}
	if !unprojected {
		t.Error("ordinal 2 missing HasUnprojectedDialogue")
	}
}

func TestSummaryExternalFileIsValidatedAndStamped(t *testing.T) {
	read := summaryTestConversation()
	path := filepath.Join(t.TempDir(), "external.md")
	mustWriteTestFile(t, path, []byte("# Handoff\n\nThe retry policy allows four attempts.\n"))
	opts := ContinueOptions{Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex, SummaryFile: &path}
	run, err := runSummary(read, read, nil, "", opts)
	if err != nil {
		t.Fatalf("external md: %v", err)
	}
	if run.artifact.Origin != SummaryOriginExternalFile || run.artifact.Style != SummaryStyleExternal ||
		run.report.InputFile != "external.md" || run.artifact.BodyMarkdown != "# Handoff\n\nThe retry policy allows four attempts.\n" {
		t.Errorf("external md result = %+v / %+v", run.artifact, run.report)
	}

	artifactPath := filepath.Join(t.TempDir(), "artifact.json")
	gen, _, err := newSummaryArtifact(read, []int{0, 1, 2, 3, 4}, SummaryStyleEvidence, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("newSummaryArtifact: %v", err)
	}
	span, _ := buildSummarySpan(read, []int{0, 1, 2, 3, 4})
	gen.BodyMarkdown = renderSummaryBody(gen, span)
	gen.BodyBytes, gen.BodySHA256 = len(gen.BodyMarkdown), fullSHA256(gen.BodyMarkdown)
	encoded, _ := json.Marshal(gen)
	mustWriteTestFile(t, artifactPath, encoded)
	opts.SummaryFile = &artifactPath
	run, err = runSummary(read, read, nil, "", opts)
	if err != nil || run.artifact.Style != SummaryStyleEvidence || run.report.InputFile != "artifact.json" ||
		!strings.Contains(run.artifact.BodyMarkdown, "## Turn index") {
		t.Fatalf("external json result: err=%v style=%q file=%q", err, run.artifact.Style, run.report.InputFile)
	}
}

func TestSummaryExternalFileRefusals(t *testing.T) {
	read := summaryTestConversation()
	dir := t.TempDir()
	artifact, _, err := newSummaryArtifact(read, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatal(err)
	}
	artifact.BodyMarkdown, artifact.BodyBytes, artifact.BodySHA256 = "body", 4, fullSHA256("body")
	artifact.Source.Provider, artifact.Source.SessionID = "claude", "another-session"
	mismatchJSON, _ := json.Marshal(artifact)

	files := map[string][]byte{
		"empty.md":       nil,
		"space.md":       []byte("  \n\t\n"),
		"invalid.md":     {0xff, 0xfe, 'x'},
		"large.md":       []byte(strings.Repeat("a", 300)),
		"malformed.json": []byte(`{"schema":`),
		"mismatch.json":  mismatchJSON,
	}
	for name, body := range files {
		mustWriteTestFile(t, filepath.Join(dir, name), body)
	}
	for _, tc := range []struct {
		name, path string
		max        int
	}{
		{"missing", filepath.Join(dir, "absent.md"), 4096},
		{"directory", dir, 4096},
		{"empty", filepath.Join(dir, "empty.md"), 4096},
		{"whitespace", filepath.Join(dir, "space.md"), 4096},
		{"invalid-utf8", filepath.Join(dir, "invalid.md"), 4096},
		{"oversized", filepath.Join(dir, "large.md"), summaryMinMaxBytes},
		{"malformed-json", filepath.Join(dir, "malformed.json"), 4096},
		{"mismatched-session", filepath.Join(dir, "mismatch.json"), 4096},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, max := tc.path, tc.max
			_, err := runSummary(read, read, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
				SummaryFile: &path, SummaryMaxBytes: &max,
			})
			if !errors.Is(err, ErrSummaryInputInvalid) {
				t.Fatalf("err = %v, want ErrSummaryInputInvalid", err)
			}
		})
	}
}

func TestSummaryRecordsDigestHashesRawContent(t *testing.T) {
	build := func(content string) Conversation {
		return testConversation(
			Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
			Message{Ordinal: 1, Role: "assistant", Content: content, ContentRendersThinking: true, Thinking: "the plan", SourceUUID: "a1"},
		)
	}
	first, second := build("[Thinking]\nthe plan\n[/Thinking]\nran it"), build("[Thinking]\nthe plan\n[/Thinking]\nran it twice")
	span, err := buildSummarySpan(first, []int{0, 1})
	if err != nil || span.records[1].dialogue.Text != "" {
		t.Fatalf("span err=%v dialogue=%q", err, span.records[1].dialogue.Text)
	}
	if summaryRecordsDigest(first, []int{0, 1}) == summaryRecordsDigest(second, []int{0, 1}) {
		t.Error("distinct raw Contents produced same digest")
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
		s := style
		run, err := runSummary(read, read, nil, "", ContinueOptions{
			Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Summary: &s,
		})
		if err != nil {
			t.Fatalf("%s: %v", style, err)
		}
		omitted := strings.Join(run.artifact.Sections.Omissions, "\n")
		if !strings.Contains(omitted, "unresolved_dialogue: 1 record(s)") ||
			!strings.Contains(omitted, "unprojected_dialogue: 1 record(s)") ||
			!strings.Contains(run.artifact.BodyMarkdown, "## Disclosure") ||
			!strings.Contains(run.artifact.BodyMarkdown, "unresolved_dialogue:") ||
			strings.Contains(run.artifact.BodyMarkdown, "Then I ran it.") ||
			!strings.Contains(run.artifact.BodyMarkdown, "the reader's own words") {
			t.Errorf("%s: disclosure/body mismatch:\n%s", style, run.artifact.BodyMarkdown)
		}
	}
}

func TestSummaryRenderersDoNotRestateUnestablishedDialogue(t *testing.T) {
	span := summarySpan{records: []summarySpanRecord{{
		ordinal: 1, role: "user", dialogue: recordDialogue{Text: "leaked rendering", State: dialogueUnestablished},
	}}}
	var out strings.Builder
	renderSummaryOpening(&out, span)
	renderSummaryDecisions(&out, span)
	if strings.Contains(out.String(), "leaked rendering") {
		t.Errorf("renderers leaked unestablished text:\n%s", out.String())
	}
}

func TestSummarizeSourceSelectsAClosedSubset(t *testing.T) {
	spec := "2"
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: &summaryFakeReader{conversation: summaryTestConversation()},
		Style: SummaryStyleEvidence, Selection: &spec,
	})
	if err != nil || artifact.Coverage.RecordCount != 2 ||
		len(artifact.Coverage.SummarizedRegions) != 1 || artifact.Coverage.SummarizedRegions[0] != "2-3" {
		t.Fatalf("artifact coverage = %+v err=%v", artifact.Coverage, err)
	}
}

func TestSummarySourceRejectsArchivesAndUncharacterizedProviders(t *testing.T) {
	read := summaryTestConversation()
	reader := &summaryFakeReader{conversation: read}
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: reader, Style: SummaryStyleBrief,
	})
	if err != nil || artifact.Schema != SummarySchema || artifact.Coverage.RecordCount != 5 {
		t.Fatalf("artifact=%+v err=%v", artifact, err)
	}
	archive := read
	archive.Fidelity.ReadFrom = archiveRead
	reader.conversation = archive
	if _, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: reader, Style: SummaryStyleBrief,
	}); !errors.Is(err, ErrSummarySourceUnsupported) {
		t.Errorf("archive err = %v, want ErrSummarySourceUnsupported", err)
	}
	reader.calls = 0
	if _, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "pi", ID: "pi-session"}, Reader: reader, Style: SummaryStyleBrief,
	}); !errors.Is(err, ErrSummaryUnsupported) || reader.calls != 0 {
		t.Errorf("unsupported provider err=%v calls=%d", err, reader.calls)
	}
}

func TestSummaryNamesAnEmptySpanWithoutClaimingTheReadWasEmpty(t *testing.T) {
	read := summaryTestConversation()
	read.Messages[0] = Message{Ordinal: 0, Role: "system"}
	spec := "0"
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: &summaryFakeReader{conversation: read},
		Style: SummaryStyleBrief, Selection: &spec,
	})
	if err != nil || artifact.Coverage.RecordCount != 0 || artifact.Source.OrdinalSpace.Records == 0 ||
		!strings.Contains(artifact.BodyMarkdown, "empty span") ||
		strings.Contains(artifact.BodyMarkdown, "the read returned no records") ||
		!strings.Contains(strings.Join(artifact.Sections.Omissions, "\n"), "empty_span:") {
		t.Fatalf("empty span artifact = %+v err=%v", artifact, err)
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
		t.Fatalf("runSummary: %v", err)
	}
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Reader: &summaryFakeReader{conversation: read}, Style: SummaryStyleBrief,
	})
	if err != nil {
		t.Fatalf("SummarizeSource: %v", err)
	}
	if artifact.Coverage.RecordCount != run.artifact.Coverage.RecordCount ||
		artifact.Coverage.RecordCount != len(read.Messages)-1 ||
		strings.Join(artifact.Coverage.SummarizedRegions, ",") != strings.Join(run.artifact.Coverage.SummarizedRegions, ",") ||
		artifact.Coverage.SourceRecordsSHA256 != run.artifact.Coverage.SourceRecordsSHA256 ||
		artifact.BodySHA256 != run.artifact.BodySHA256 {
		t.Errorf("standalone vs continue mismatch: %+v vs %+v", artifact.Coverage, run.artifact.Coverage)
	}
}

func TestSummaryRefusesAnArchiveReadAfterReadingIt(t *testing.T) {
	projection := summaryTestConversation()
	projection.Fidelity.ReadFrom = archiveRead
	style := SummaryStyleBrief
	home := t.TempDir()
	if _, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "summary-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: projection},
		TargetHome: home, TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	}); !errors.Is(err, ErrSummarySourceUnsupported) {
		t.Fatalf("err = %v, want ErrSummarySourceUnsupported", err)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("refused archive read wrote %d entries", len(entries))
	}
}
