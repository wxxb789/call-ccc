package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var (
	redactionLongProse    = strings.Repeat("the live branch keeps its own long account of the fixture. ", 6)
	redactionJWTSignature = "c2lnbmF0dXJlLXZhbHVl"
	redactionJWT          = "eyJhbGciOiJIUzI1NiJ9" + "." + "eyJzdWIiOiIxMjM0NTY3ODkw" + "." + redactionJWTSignature
)

const (
	redactionSampleImage  = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	redactionBlockPayload = `[{"type":"text","text":"the screenshot names redaction.fixture@example.invalid"},` +
		`{"type":"image","source":{"media_type":"image/png","data":"iVBORw0KGgoAAAANSUhEUg"}}]`
)

func redactionSyntheticConv(sessionID string, msgs ...Message) Conversation {
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: sessionID, Cwd: "/home/user/code/redaction"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: msgs,
	}
}

func redactionShapeConversation() Conversation {
	return redactionSyntheticConv("redaction-shapes",
		Message{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "start the work"},
		Message{Ordinal: 1, Role: "assistant", SourceUUID: "shape-a", DialogueProjected: true, Dialogue: "reading the fixtures"},
		Message{Ordinal: 2, Role: "assistant", SourceUUID: "shape-b", SourceParentUUID: "shape-a", DialogueProjected: true,
			Dialogue: "the abandoned branch names redaction.fixture@example.invalid"},
		Message{Ordinal: 3, Role: "assistant", SourceUUID: "shape-c", SourceParentUUID: "shape-a", DialogueProjected: true,
			Dialogue: redactionLongProse + "the live branch names redaction.fixture@example.invalid too"},
		Message{Ordinal: 4, Role: "assistant", SourceUUID: "shape-d", SourceParentUUID: "shape-c", DialogueProjected: true, Dialogue: "the live branch continues"},
		Message{Ordinal: 5, Role: "system", IsSystem: true, Content: "system note: nothing sensitive"},
		Message{Ordinal: 6, Role: "assistant", IsSidechain: true, Content: "a subagent turn"},
		Message{Ordinal: 7, Role: "assistant", Thinking: "a persisted trace"},
		Message{Ordinal: 8, Role: "assistant", DialogueProjected: true, Dialogue: "   "},
		Message{Ordinal: 9, Role: "assistant", Thinking: "rendered trace", Content: "[Thinking]\nrendered trace\n[/Thinking]", ContentRendersThinking: true},
		Message{Ordinal: 10, Role: "user", IsSystem: true, IsCompactBoundary: true},
		Message{Ordinal: 11, Role: "assistant", SourceUUID: "shape-e", SourceParentUUID: "shape-d", DialogueProjected: true, Dialogue: "closing note"},
		Message{Ordinal: 12, Role: "assistant", SourceUUID: "shape-f", SourceParentUUID: "shape-e",
			ToolCalls: []ToolCall{{ToolUseID: "shape-call-1", Name: "Read", InputJSON: `{"file_path":"/home/user/code/redaction/shot.png"}`}}},
		Message{Ordinal: 13, Role: "user", SourceParentUUID: "shape-f", DialogueProjected: true, Dialogue: "here is the screenshot",
			ToolResults: []ToolResult{{ToolUseID: "shape-call-1", Status: "completed", ContentRaw: redactionBlockPayload}}},
		Message{Ordinal: 14, Role: "user", DialogueProjected: true, Dialogue: "the orphaned output follows",
			ToolResults: []ToolResult{{ToolUseID: "shape-orphan-call", Status: "completed", ContentDecoded: true, ContentRaw: "orphan output text"}}},
	)
}

func redactionTreeConversation() Conversation {
	return redactionSyntheticConv("redaction-tree",
		Message{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "start the work"},
		Message{Ordinal: 1, Role: "assistant", SourceUUID: "tree-a", DialogueProjected: true, Dialogue: "reading the fixtures"},
		Message{Ordinal: 2, Role: "system", IsSystem: true, Content: "system note: nothing sensitive"},
		Message{Ordinal: 3, Role: "assistant", IsSidechain: true, Content: "a subagent turn"},
		Message{Ordinal: 4, Role: "assistant", DialogueProjected: true, Dialogue: "   "},
		Message{Ordinal: 5, Role: "assistant", SourceUUID: "tree-b", SourceParentUUID: "tree-a", Thinking: "rendered trace",
			Content: "[Thinking]\nrendered trace\n[/Thinking]", ContentRendersThinking: true},
		Message{Ordinal: 6, Role: "assistant", SourceUUID: "tree-c", SourceParentUUID: "tree-b", DialogueProjected: true,
			Dialogue: "the live line names redaction.fixture@example.invalid"},
		Message{Ordinal: 7, Role: "assistant", SourceUUID: "tree-d", SourceParentUUID: "tree-c", Thinking: "a persisted trace"},
	)
}

func runSyntheticRedactionRoute(
	t *testing.T, target string, conv Conversation, mutate func(*ContinueOptions),
) redactionRouteRun {
	t.Helper()
	sourcePath := filepath.Join(t.TempDir(), "synthetic-transcript.jsonl")
	bytesOnDisk := []byte("{\"synthetic\":true}\n")
	mustWriteTestFile(t, sourcePath, bytesOnDisk)
	conv.Source.SourcePath = sourcePath
	conv.Source.FileSize = int64(len(bytesOnDisk))
	opts := ContinueOptions{
		Ref: Ref{Provider: conv.Source.Provider, ID: conv.Source.SessionID}, Target: target,
		Config: fixtureConfig(t), Reader: fixedCoreReads{conversation: conv},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
	}
	if mutate != nil {
		mutate(&opts)
	}
	result, err := Continue(context.Background(), opts)
	if err != nil || result.Installation.State != InstallationStateInstalled {
		t.Fatalf("%s: Continue err=%v install=%+v", target, err, result.Installation)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("%s: read installed: %v", target, err)
	}
	return redactionRouteRun{result: result, bytes: data}
}

func redactionLossParity(baseline, redacted []Loss) []string {
	want := make(map[string]string, len(baseline))
	for _, loss := range baseline {
		want[loss.Category] = loss.Disposition + "×" + strconv.Itoa(loss.Count)
	}
	var problems []string
	for _, loss := range redacted {
		if strings.HasPrefix(loss.Category, "redacted_") {
			continue
		}
		held, known := want[loss.Category]
		delete(want, loss.Category)
		if !known {
			if loss.Count != 0 {
				problems = append(problems, loss.Category+"="+strconv.Itoa(loss.Count)+", want none")
			}
			continue
		}
		if got := loss.Disposition + "×" + strconv.Itoa(loss.Count); got != held {
			problems = append(problems, loss.Category+"="+got+", want "+held)
		}
	}
	for cat, held := range want {
		problems = append(problems, cat+" missing, want "+held)
	}
	sort.Strings(problems)
	return problems
}

func lossRowCount(losses []Loss, category string) (int, bool) {
	for _, loss := range losses {
		if loss.Category == category {
			return loss.Count, loss.Disposition == DispositionNarrowed
		}
	}
	return 0, false
}

func TestRedactionImplicitRunCarriesTheShapesUnflaggedConversionAccepts(t *testing.T) {
	stubOpenCodeImporter(t)
	cases := []struct {
		name   string
		target string
		conv   func() Conversation
		mutate func(*ContinueOptions)
	}{
		{"codex", TargetCodex, redactionShapeConversation, nil},
		{"codex-with-compaction", TargetCodex, redactionShapeConversation, func(o *ContinueOptions) { o.Compact = new(CompactionPolicyLight) }},
		{"opencode", TargetOpenCode, redactionShapeConversation, nil},
		{"pi", TargetPi, redactionTreeConversation, nil},
		{"omp", TargetOMP, redactionTreeConversation, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conv := tc.conv()
			baseline := runSyntheticRedactionRoute(t, tc.target, conv, tc.mutate)
			if baseline.result.Conversion.Redaction != nil {
				t.Fatal("unflagged run reported redaction")
			}
			redacted := runSyntheticRedactionRoute(t, tc.target, conv, func(o *ContinueOptions) {
				if tc.mutate != nil {
					tc.mutate(o)
				}
				o.Redact = new(RedactionCategoryPII)
			})
			if report := redacted.result.Conversion.Redaction; report == nil || len(report.RedactedSpans) == 0 {
				t.Fatalf("redaction report = %+v", report)
			}
			if redacted.result.Conversion.Selection != nil {
				t.Error("implicit redaction reported selection block")
			}
			if problems := redactionLossParity(baseline.result.Conversion.Losses, redacted.result.Conversion.Losses); len(problems) > 0 {
				t.Errorf("loss parity mismatches: %s", strings.Join(problems, "; "))
			}
			if bytes.Contains(redacted.bytes, []byte("redaction.fixture@example.invalid")) ||
				!bytes.Contains(redacted.bytes, []byte("[ccc:redacted category=pii")) {
				t.Error("artifact missing marker or leaked value")
			}
			for _, row := range redacted.result.Conversion.Dispositions {
				if row.Requirement != "" {
					t.Errorf("row %d requirement = %q, want empty", row.Position, row.Requirement)
				}
			}
		})
	}
}

func TestRedactionImplicitCompactionKeepsTheUnflaggedOmissions(t *testing.T) {
	conv := redactionShapeConversation()
	baseline := runSyntheticRedactionRoute(t, TargetCodex, conv, nil)
	if !bytes.Contains(baseline.bytes, []byte("redaction.fixture@example.invalid")) {
		t.Fatal("baseline missing fixture value")
	}
	dense := CompactionPolicyDense
	redacted := runSyntheticRedactionRoute(t, TargetCodex, conv, func(o *ContinueOptions) {
		o.Redact = new(RedactionCategoryPII)
		o.Compact = &dense
	})
	if redacted.result.Conversion.Redaction == nil || len(redacted.result.Conversion.Redaction.RedactedSpans) == 0 ||
		redacted.result.Conversion.Selection != nil ||
		redacted.result.Conversion.Compaction == nil || redacted.result.Conversion.Compaction.Totals.RecordsCompacted == 0 {
		t.Fatalf("unexpected conversion blocks: %+v", redacted.result.Conversion)
	}
	countOf := func(losses []Loss, cat string) (int, bool) {
		for _, l := range losses {
			if l.Category == cat {
				return l.Count, true
			}
		}
		return 0, false
	}
	for _, cat := range []string{"inactive_branch_records", "system_records", "sidechain_messages", "unpaired_tool_results"} {
		want, wOk := countOf(baseline.result.Conversion.Losses, cat)
		got, gOk := countOf(redacted.result.Conversion.Losses, cat)
		if !wOk || !gOk || want == 0 || got != want {
			t.Errorf("%s: got (%d,%v) want (%d,%v)", cat, got, gOk, want, wOk)
		}
	}
	withoutCompaction := func(losses []Loss) []Loss {
		var kept []Loss
		for _, l := range losses {
			if !strings.HasPrefix(l.Category, "compacted_") {
				kept = append(kept, l)
			}
		}
		return kept
	}
	if problems := redactionLossParity(withoutCompaction(baseline.result.Conversion.Losses), withoutCompaction(redacted.result.Conversion.Losses)); len(problems) > 0 {
		t.Errorf("composed parity mismatches: %s", strings.Join(problems, "; "))
	}
	if bytes.Contains(redacted.bytes, []byte("redaction.fixture@example.invalid")) ||
		!bytes.Contains(redacted.bytes, []byte("[ccc:compacted policy=dense")) {
		t.Error("composed artifact leaked value or lost compaction marker")
	}
}

func TestRedactionImplicitRunOmitsWithheldRecords(t *testing.T) {
	conv := redactionSyntheticConv("redaction-withheld",
		Message{Ordinal: 0, Role: "assistant", SourceUUID: "held-a", DialogueProjected: true, Dialogue: "opening the work"},
		Message{Ordinal: 1, Role: "system", IsSystem: true, Content: "the system row names redaction.fixture@example.invalid"},
		Message{Ordinal: 2, Role: "assistant", SourceUUID: "held-b", SourceParentUUID: "held-a", DialogueProjected: true,
			Dialogue: "the live line names redaction.fixture@example.invalid"},
	)
	run := runSyntheticRedactionRoute(t, TargetCodex, conv, func(o *ContinueOptions) { o.Redact = new(RedactionCategoryPII) })
	if run.result.Conversion.Redaction == nil || len(run.result.Conversion.Redaction.RedactedSpans) == 0 {
		t.Fatalf("redaction = %+v", run.result.Conversion.Redaction)
	}
	for _, span := range run.result.Conversion.Redaction.RedactedSpans {
		if span.Ordinal == 1 {
			t.Errorf("withheld system row scanned: %+v", span)
		}
	}
	for _, row := range run.result.Conversion.Dispositions {
		if row.Position == 1 && row.Redaction != RedactionDispositionOmitted {
			t.Errorf("withheld row = %q, want omitted", row.Redaction)
		}
	}
	if bytes.Contains(run.bytes, []byte("redaction.fixture@example.invalid")) {
		t.Error("artifact leaked withheld row text")
	}
}

func TestRedactionZeroMatchWarnsAndImplicitRowsCarryNoRequirement(t *testing.T) {
	run := runSyntheticRedactionRoute(t, TargetCodex, redactionShapeConversation(), func(o *ContinueOptions) {
		o.RedactPatterns = []string{`NO-SUCH-VALUE-[0-9]{4}`}
	})
	if report := run.result.Conversion.Redaction; report == nil || report.Totals.SpansRedacted != 0 {
		t.Fatalf("zero-match report = %+v", report)
	}
	if !slices.ContainsFunc(run.result.Warnings, func(w string) bool { return strings.Contains(w, "no span matched the active redaction rules") }) {
		t.Errorf("warnings missing zero-match note: %v", run.result.Warnings)
	}
	for _, row := range run.result.Conversion.Dispositions {
		if row.Requirement != "" {
			t.Errorf("row %d requirement = %q, want empty", row.Position, row.Requirement)
		}
	}
}

func TestRedactionRedactsEveryProjectionRowOfOneInvocation(t *testing.T) {
	patch := readFixtureConversation(t, codexPatchFixtureRef)
	run := mustRedactionRun(t, patch, ContinueOptions{Target: TargetClaude, RedactPatterns: []string{`\*\*\* Update File: internal/retry/config\.go`}})
	run.finalize(nil, false)
	if len(run.report.RedactedSpans) != 1 {
		t.Fatalf("spans = %+v, want 1 coalesced unit", run.report.RedactedSpans)
	}
	rows := 0
	for _, msg := range run.outcome.conversation.Messages {
		for _, call := range msg.ToolCalls {
			rows++
			if !strings.Contains(call.InputJSON, "[ccc:redacted category=custom") {
				t.Errorf("row ordinal %d kept unredacted input", msg.Ordinal)
			}
		}
	}
	if rows != 2 {
		t.Fatalf("rows = %d, want 2", rows)
	}
	if count, narrowed := lossRowCount(run.losses, redactionLossToolInputs); !narrowed || count != 1 {
		t.Errorf("tool-input loss = %d narrowed=%v, want 1", count, narrowed)
	}
}

func TestRedactionLossesCountTwoIdLessCallsOnOneRecord(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("b", 40)
	conv := redactionSyntheticConv("id-less-calls", Message{
		Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "two anonymous calls",
		ToolCalls: []ToolCall{
			{Name: "Bash", InputJSON: `{"command":"curl -H 'Authorization: Bearer ` + token + `'"}`},
			{Name: "Bash", InputJSON: `{"command":"echo ` + token + `"}`},
		},
	})
	run := mustRedactionRun(t, conv, testRedactionOptions(RedactionCategorySecrets))
	run.finalize(nil, false)
	if count, narrowed := lossRowCount(run.losses, redactionLossToolInputs); !narrowed || count != 2 || len(run.report.RedactedSpans) != 2 {
		t.Errorf("loss=%d/%v spans=%d, want 2", count, narrowed, len(run.report.RedactedSpans))
	}
}

func TestRedactionRedactsAToolCallsFilePath(t *testing.T) {
	path := "/home/user/private/redaction.fixture@example.invalid/notes.md"
	conv := redactionSyntheticConv("file-path",
		Message{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "opening the notes",
			ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", FilePath: path, InputJSON: `{"file_path":"` + path + `"}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ToolUseID: "call_1", Status: "completed", ContentDecoded: true, ContentRaw: "the notes"}}},
		Message{Ordinal: 2, Role: "assistant", DialogueProjected: true, Dialogue: "closing"},
	)
	style := SummaryStyleDecisions
	run := runSyntheticRedactionRoute(t, TargetCodex, conv, func(o *ContinueOptions) {
		o.Redact = new(RedactionCategoryPII)
		o.Summary = &style
	})
	if run.result.Conversion.Redaction == nil || run.result.Conversion.Summary == nil ||
		!slices.ContainsFunc(run.result.Conversion.Redaction.RedactedSpans, func(s RedactionSpan) bool { return s.Kind == RedactionSpanToolInput }) {
		t.Fatalf("missing redaction tool_input span or summary: %+v", run.result.Conversion.Redaction)
	}
	if bytes.Contains(run.bytes, []byte("redaction.fixture@example.invalid")) || !bytes.Contains(run.bytes, []byte("[ccc:summary schema=")) {
		t.Errorf("artifact leaked address or missing summary:\n%s", run.bytes)
	}
}

func TestRedactionPreserveNamesAUnitExcludedBySelect(t *testing.T) {
	selection, preserve := "0-3", "4"
	run := runRedactionRoute(t, t.TempDir(), redactionRouteCase{
		name: "claude-to-codex", ref: claudeRedactionFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-redaction/" + claudeRedactionFixtureRef.ID + ".jsonl",
	}, redactionRouteOptions(func(o *ContinueOptions) {
		o.Selection = &selection
		o.RedactPreserve = &preserve
	}))
	if report := run.result.Conversion.Redaction; report == nil || report.NotApplicable == nil ||
		report.NotApplicable.Count != 1 || report.NotApplicable.Regions[0] != "4" {
		t.Fatalf("not_applicable = %+v", report)
	}
}

func TestRedactionRedactsAnImportedSummaryFile(t *testing.T) {
	const secret = "abcabcabcabcabcabc"
	read := readFixtureConversation(t, claudeRedactionFixtureRef)
	cases := []struct {
		name     string
		envelope bool
		write    func(*testing.T, SummaryArtifact) string
	}{
		{"json-artifact", false, func(t *testing.T, a SummaryArtifact) string {
			encoded, err := json.Marshal(a)
			if err != nil {
				t.Fatalf("marshal artifact: %v", err)
			}
			p := filepath.Join(t.TempDir(), "handoff.json")
			mustWriteTestFile(t, p, encoded)
			return p
		}},
		{"markdown-envelope", true, func(t *testing.T, a SummaryArtifact) string {
			p := filepath.Join(t.TempDir(), "handoff.md")
			mustWriteTestFile(t, p, []byte(a.Envelope()))
			return p
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			artifact, _, err := newSummaryArtifact(read, identityPositions(len(read.Messages)), SummaryStyleBrief, SummaryOriginGenerated)
			if err != nil {
				t.Fatalf("newSummaryArtifact: %v", err)
			}
			body := "## Handoff\n\n- the fixture key is api_key = \"" + secret + "\"\n"
			artifact.BodyMarkdown, artifact.BodyBytes, artifact.BodySHA256 = body, len(body), fullSHA256(body)
			path := tc.write(t, artifact)
			run := runSyntheticRedactionRoute(t, TargetCodex, read, func(o *ContinueOptions) {
				o.Redact = new(RedactionCategorySecrets)
				o.SummaryFile = &path
			})
			report := run.result.Conversion.Redaction
			if report == nil || report.Totals.SpansRedacted == 0 ||
				!slices.ContainsFunc(report.RedactedSpans, func(s RedactionSpan) bool { return s.Kind == RedactionSpanSummaryBody }) {
				t.Fatalf("missing summary-body redaction: %+v", report)
			}
			if bytes.Contains(run.bytes, []byte(secret)) {
				t.Errorf("artifact leaked imported secret:\n%s", run.bytes)
			}
			if count, narrowed := lossRowCount(run.result.Conversion.Losses, redactionLossSummary); !narrowed || count != 1 {
				t.Errorf("summary loss = %d/%v, want 1/true", count, narrowed)
			}
			if tc.envelope && !bytes.Contains(run.bytes, []byte("[/ccc:summary]")) {
				t.Error("imported envelope not re-emitted")
			}
		})
	}
}
