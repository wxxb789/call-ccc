package ccc

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func reasoningSyntheticConversation() Conversation {
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "reasoning-shapes", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", SourceUUID: "r0", DialogueProjected: true, Dialogue: "start"},
			{Ordinal: 1, Role: "assistant", SourceUUID: "r1", SourceParentUUID: "r0",
				DialogueProjected: true, Dialogue: "the answer", Thinking: "the assistant trace"},
			{Ordinal: 2, Role: "assistant", SourceUUID: "r2", SourceParentUUID: "r1",
				Thinking: "only a trace"},
			{Ordinal: 3, Role: "user", SourceUUID: "r3", SourceParentUUID: "r2",
				DialogueProjected: true, Dialogue: "the output", Thinking: "the user's trace"},
			{Ordinal: 4, Role: "assistant", SourceUUID: "r4", SourceParentUUID: "r3",
				IsCompactBoundary: true, IsSystem: true, Content: "the boundary summary",
				Thinking: "a boundary trace"},
			{Ordinal: 5, Role: "assistant", SourceUUID: "r5", SourceParentUUID: "r4",
				DialogueProjected: true, ContentRendersThinking: true,
				Content: "[Thinking]\nrendered trace\n[/Thinking]", Thinking: "rendered trace"},
			{Ordinal: 6, Role: "assistant", SourceUUID: "r6", SourceParentUUID: "r5",
				ContentRendersThinking: true, Thinking: "unresolved trace",
				Content: "[Thinking]\nunresolved trace\n[/Thinking]\nwords beside it"},
		},
	}
}

func reasoningTestOptions(target, mode string) ContinueOptions {
	return ContinueOptions{Target: target, Reasoning: &mode}
}

func mustReasoningRun(t *testing.T, read Conversation, opts ContinueOptions) *reasoningRun {
	t.Helper()
	run, err := runReasoning(read, nil, opts)
	if err != nil {
		t.Fatalf("running the reasoning transform: %v", err)
	}
	if run == nil {
		t.Fatal("the reasoning transform answered no run")
	}
	return run
}

func reasoningActions(run *reasoningRun) map[int]string {
	actions := make(map[int]string, len(run.report.Traces))
	for _, trace := range run.report.Traces {
		actions[trace.Position] = trace.Action
	}
	return actions
}

func reasoningDispositionRow(t *testing.T, run *reasoningRun, position int) SelectionDisposition {
	t.Helper()
	for _, row := range run.dispositionsWithReasoning(nil) {
		if row.Position == position {
			return row
		}
	}
	t.Fatalf("no disposition row for position %d", position)
	return SelectionDisposition{}
}

func TestReasoningDropClearsEveryCarriedTraceAndOmitsReasoningOnlyRecords(t *testing.T) {
	read := reasoningSyntheticConversation()
	before := append([]Message(nil), read.Messages...)
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeDrop))
	actions := reasoningActions(run)
	for position := 1; position <= 6; position++ {
		if actions[position] != ReasoningActionDropped {
			t.Errorf("position %d action = %q, want dropped", position, actions[position])
		}
	}
	for position, message := range run.outcome.conversation.Messages {
		if message.Thinking != "" {
			t.Errorf("position %d still carries a trace: %q", position, message.Thinking)
		}
	}
	if !run.outcome.omitted[2] || !run.outcome.omitted[5] || !run.outcome.omitted[6] {
		t.Errorf("reasoning-only positions omitted = %v, want 2, 5 and 6", run.outcome.omitted)
	}
	if run.outcome.omitted[1] || run.outcome.omitted[3] || run.outcome.omitted[4] {
		t.Errorf("a record with dialogue or a boundary was omitted: %v", run.outcome.omitted)
	}
	if boundary := run.outcome.conversation.Messages[4]; !boundary.IsCompactBoundary ||
		boundary.Content != "the boundary summary" {
		t.Errorf("the boundary record moved: %+v", boundary)
	}
	if run.outcome.conversation.Messages[1].Dialogue != "the answer" {
		t.Errorf("dropping the trace changed the dialogue: %q",
			run.outcome.conversation.Messages[1].Dialogue)
	}
	totals := run.report.Totals
	if totals.TracesFound != 6 || totals.TracesDropped != 6 || totals.ReasoningOnlyOmitted != 3 {
		t.Errorf("totals = %+v, want six dropped traces and three omitted records", totals)
	}
	if run.selection == nil {
		t.Fatal("a run that modified traces carried no closed selection")
	}
	row := reasoningDispositionRow(t, run, 2)
	if row.Reasoning != ReasoningActionDropped {
		t.Errorf("the emptied reasoning-only row = %+v", row)
	}
	for _, decision := range run.selection.decisions {
		if decision.kind != occurrenceRecord || decision.ordinal != 2 {
			continue
		}
		if decision.planned != planOmit {
			t.Errorf("the emptied record's decision plans %d, want omit", decision.planned)
		}
	}
	for position, message := range read.Messages {
		if message.Thinking != before[position].Thinking {
			t.Errorf("the transform mutated the read at position %d", position)
		}
	}
}

func TestReasoningPreserveKeepsTracesVerbatimAndDropsOutsideNamedRegions(t *testing.T) {
	read := reasoningSyntheticConversation()
	mode, regions, preserve := ReasoningModePreserve, "0-1", "3"
	run := mustReasoningRun(t, read, ContinueOptions{
		Target: TargetPi, Reasoning: &mode, ReasoningRegions: &regions, ReasoningPreserve: &preserve,
	})
	actions := reasoningActions(run)
	if actions[1] != ReasoningActionPreserved || actions[3] != ReasoningActionPreserved {
		t.Errorf("actions = %v, want ordinal 1 kept and ordinal 3 protected", actions)
	}
	if actions[2] != ReasoningActionDropped || actions[4] != ReasoningActionDropped ||
		actions[5] != ReasoningActionDropped || actions[6] != ReasoningActionDropped {
		t.Errorf("actions = %v, want the traces outside the regions dropped", actions)
	}
	if run.outcome.conversation.Messages[1].Thinking != "the assistant trace" ||
		run.outcome.conversation.Messages[3].Thinking != "the user's trace" {
		t.Error("a preserved trace was rewritten")
	}
	if !run.outcome.omitted[2] || !run.outcome.omitted[5] || !run.outcome.omitted[6] {
		t.Errorf("emptied reasoning-only rows omitted = %v", run.outcome.omitted)
	}
	report := run.report
	if report.PreservedRegions.Count != 1 || len(report.PreservedRegions.Regions) != 1 ||
		report.PreservedRegions.Regions[0] != "3" {
		t.Errorf("preserved regions = %+v", report.PreservedRegions)
	}
	if got := strings.Join(report.EligibleRegions, ","); got != "0-1" {
		t.Errorf("eligible regions = %q, want 0-1", got)
	}
	if got := strings.Join(report.AffectedOrdinals, ","); got != "2,4-6" {
		t.Errorf("affected ordinals = %q, want 2,4-6", got)
	}
	if report.Totals.TracesDropped != 4 || report.Totals.TracesPreserved != 2 {
		t.Errorf("totals = %+v", report.Totals)
	}
}

func TestReasoningExcerptBoundsMultiByteTracesAtRuneBoundaries(t *testing.T) {
	trace := strings.Repeat("重试预算🚀", 120) + "e\u0301"
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "excerpt", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "go"},
			{Ordinal: 1, Role: "assistant", DialogueProjected: true, Dialogue: "done", Thinking: trace},
			{Ordinal: 2, Role: "assistant", DialogueProjected: true, Dialogue: "short",
				Thinking: "短い trace"},
			{Ordinal: 3, Role: "assistant", DialogueProjected: true, Dialogue: "invalid",
				Thinking: "\xff" + strings.Repeat("a", 100)},
		},
	}
	budget := 64
	options := ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModeExcerpt),
		ReasoningMaxBytes: &budget}
	first := mustReasoningRun(t, read, options)
	second := mustReasoningRun(t, read, options)
	excerpted := first.outcome.conversation.Messages[1].Thinking
	if !utf8.ValidString(excerpted) {
		t.Fatalf("the excerpt is not valid UTF-8: %q", excerpted)
	}
	marker := "[ccc:reasoning mode=excerpt source=claude ordinal=1 orig_bytes=" +
		strconv.Itoa(len(trace)) + " sha256=" + fullSHA256(trace)[:8] + "]"
	if !strings.HasPrefix(excerpted, marker+"\n") {
		t.Errorf("the excerpt does not start with the provenance header:\n%q", excerpted)
	}
	body := strings.TrimPrefix(excerpted, marker+"\n")
	if len(body) > budget {
		t.Errorf("the excerpt body is %d bytes, above the %d-byte budget", len(body), budget)
	}
	if !strings.Contains(body, "\n...\n") {
		t.Errorf("a truncated excerpt carries no head/tail separator: %q", body)
	}
	if first.outcome.conversation.Messages[1].Thinking != second.outcome.conversation.Messages[1].Thinking {
		t.Error("two runs over one document answered different excerpts")
	}
	if got := first.outcome.conversation.Messages[2].Thinking; got != "短い trace" {
		t.Errorf("a trace within the budget moved: %q", got)
	}
	actions := reasoningActions(first)
	if actions[1] != ReasoningActionExcerpted || actions[2] != ReasoningActionUnchanged ||
		actions[3] != ReasoningActionExcerpted {
		t.Errorf("actions = %v", actions)
	}
	if invalid := first.outcome.conversation.Messages[3].Thinking; !utf8.ValidString(invalid) {
		t.Errorf("an invalid raw trace answered invalid UTF-8: %q", invalid)
	}
	if !first.report.Traces[0].Truncated || first.report.Traces[1].Truncated {
		t.Errorf("truncation flags = %+v", first.report.Traces)
	}
}

func TestReasoningNoteDemotesTracesIntoVisibleDialogue(t *testing.T) {
	read := reasoningSyntheticConversation()
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeNote))
	actions := reasoningActions(run)
	if actions[1] != ReasoningActionNoted || actions[2] != ReasoningActionNoted ||
		actions[5] != ReasoningActionNoted {
		t.Errorf("actions = %v, want assistant traces noted", actions)
	}
	if actions[3] != ReasoningActionSkippedNonAssistant {
		t.Errorf("the user row's trace = %q, want skipped_non_assistant", actions[3])
	}
	if actions[4] != ReasoningActionSkippedCompactBoundary {
		t.Errorf("the boundary trace = %q, want skipped_compact_boundary", actions[4])
	}
	if actions[6] != ReasoningActionSkippedUnresolved {
		t.Errorf("the unresolved record = %q, want skipped_unresolved_dialogue", actions[6])
	}
	withDialogue := run.outcome.conversation.Messages[1]
	if withDialogue.Thinking != "" || !withDialogue.DialogueProjected {
		t.Errorf("the noted record keeps a trace or lost its projection: %+v", withDialogue)
	}
	wantPrefix := "[ccc:reasoning mode=note source=claude ordinal=1 orig_bytes=19 sha256="
	if !strings.HasPrefix(withDialogue.Dialogue, wantPrefix) ||
		!strings.HasSuffix(withDialogue.Dialogue, "[/ccc:reasoning]\n\nthe answer") {
		t.Errorf("the note did not precede the dialogue:\n%q", withDialogue.Dialogue)
	}
	only := run.outcome.conversation.Messages[2]
	if only.Thinking != "" || !only.DialogueProjected ||
		!strings.HasPrefix(only.Dialogue, "[ccc:reasoning mode=note source=claude ordinal=2 ") ||
		!strings.HasSuffix(only.Dialogue, "\n[/ccc:reasoning]") {
		t.Errorf("the reasoning-only record is not a visible note: %+v", only)
	}
	if run.outcome.conversation.Messages[3].Thinking != "the user's trace" {
		t.Error("a non-assistant trace was moved into dialogue")
	}
	if run.outcome.conversation.Messages[6].Thinking != "unresolved trace" {
		t.Error("the unresolved record's trace was rewritten")
	}
	if run.report.TargetNativeReasoning {
		t.Error("Codex was reported as a native plaintext-reasoning target")
	}
}

func TestReasoningReportReconcilesTracesTotalsAndDispositions(t *testing.T) {
	run := mustReasoningRun(t, reasoningSyntheticConversation(),
		reasoningTestOptions(TargetPi, ReasoningModeExcerpt))
	report := run.report
	counts := map[string]int{}
	original, output := 0, 0
	for _, trace := range report.Traces {
		counts[trace.Action]++
		original += trace.OriginalBytes
		output += trace.OutputBytes
		if len(trace.OriginalSHA256) != 64 {
			t.Errorf("trace %d original digest = %q", trace.Ordinal, trace.OriginalSHA256)
		}
		if trace.OutputBytes == 0 && trace.OutputSHA256 != "" {
			t.Errorf("trace %d has a digest without bytes", trace.Ordinal)
		}
		if trace.OutputBytes > 0 && len(trace.OutputSHA256) != 64 {
			t.Errorf("trace %d output digest = %q", trace.Ordinal, trace.OutputSHA256)
		}
	}
	totals := report.Totals
	if totals.TracesFound != len(report.Traces) ||
		totals.TracesDropped != counts[ReasoningActionDropped] ||
		totals.TracesPreserved != counts[ReasoningActionPreserved] ||
		totals.TracesExcerpted != counts[ReasoningActionExcerpted] ||
		totals.TracesNoted != counts[ReasoningActionNoted] ||
		totals.TracesUnchanged != counts[ReasoningActionUnchanged] ||
		totals.TracesSkipped != counts[ReasoningActionSkippedNonAssistant]+
			counts[ReasoningActionSkippedCompactBoundary]+counts[ReasoningActionSkippedUnresolved] {
		t.Errorf("totals do not reconcile with the trace rows: totals=%+v rows=%v", totals, counts)
	}
	if totals.OriginalBytes != original || totals.OutputBytes != output {
		t.Errorf("byte totals = %d -> %d, want %d -> %d",
			totals.OriginalBytes, totals.OutputBytes, original, output)
	}
	rows := run.dispositionsWithReasoning(nil)
	if len(rows) != len(reasoningSyntheticConversation().Messages) {
		t.Fatalf("the identity disposition table holds %d row(s)", len(rows))
	}
	for _, row := range rows {
		want := run.outcome.marks[row.Position]
		if row.Reasoning != want {
			t.Errorf("row %d reasoning = %q, want %q", row.Position, row.Reasoning, want)
		}
		if row.Planned != compactionPlanKept || row.Disposition != compactionDispositionKept {
			t.Errorf("row %d plan = %s/%s, want keep/kept",
				row.Position, row.Planned, row.Disposition)
		}
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshalling the report: %v", err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"eligible_regions", "affected_ordinals", "traces"} {
		if string(document[field]) == "null" {
			t.Errorf("%s serialized as null", field)
		}
	}
	if string(document["preserved_regions"]) == "" ||
		!strings.Contains(string(document["preserved_regions"]), `"regions":[]`) {
		t.Errorf("preserved_regions = %s, want an empty regions array",
			document["preserved_regions"])
	}
}

func TestReasoningSkipsNonAssistantAndCompactBoundaryTraces(t *testing.T) {
	for _, mode := range []string{ReasoningModePreserve, ReasoningModeExcerpt, ReasoningModeNote} {
		read := reasoningSyntheticConversation()
		run := mustReasoningRun(t, read, reasoningTestOptions(TargetPi, mode))
		actions := reasoningActions(run)
		if actions[3] != ReasoningActionSkippedNonAssistant {
			t.Errorf("%s: the user row = %q, want skipped_non_assistant", mode, actions[3])
		}
		if actions[4] != ReasoningActionSkippedCompactBoundary {
			t.Errorf("%s: the boundary = %q, want skipped_compact_boundary", mode, actions[4])
		}
		if run.outcome.conversation.Messages[3].Thinking != "the user's trace" ||
			run.outcome.conversation.Messages[4].Thinking != "a boundary trace" {
			t.Errorf("%s: a skipped trace was rewritten", mode)
		}
		if !run.outcome.conversation.Messages[4].IsCompactBoundary ||
			run.outcome.conversation.Messages[4].Content != "the boundary summary" {
			t.Errorf("%s: the boundary record moved", mode)
		}
	}
	run := mustReasoningRun(t, reasoningSyntheticConversation(),
		reasoningTestOptions(TargetPi, ReasoningModeDrop))
	if run.outcome.conversation.Messages[3].Thinking != "" ||
		run.outcome.conversation.Messages[4].Thinking != "" {
		t.Error("drop left a non-assistant or boundary trace in place")
	}
	if !run.outcome.conversation.Messages[4].IsCompactBoundary ||
		run.outcome.conversation.Messages[4].Content != "the boundary summary" ||
		run.outcome.omitted[4] {
		t.Error("drop rewrote or omitted the boundary record")
	}
}

func TestReasoningPreserveFlagProtectsTracesFromNoteAndDrop(t *testing.T) {
	preserve := "1-2"
	for _, mode := range []string{ReasoningModeNote, ReasoningModeDrop} {
		read := reasoningSyntheticConversation()
		run := mustReasoningRun(t, read, ContinueOptions{
			Target: TargetPi, Reasoning: &mode, ReasoningPreserve: &preserve,
		})
		actions := reasoningActions(run)
		if actions[1] != ReasoningActionPreserved || actions[2] != ReasoningActionPreserved {
			t.Errorf("%s: protected traces = %v, want preserved", mode, actions)
		}
		if run.outcome.conversation.Messages[1].Thinking != "the assistant trace" ||
			run.outcome.conversation.Messages[2].Thinking != "only a trace" {
			t.Errorf("%s: a protected trace was rewritten", mode)
		}
		if run.outcome.conversation.Messages[1].Dialogue != "the answer" {
			t.Errorf("%s: a protected record's dialogue moved", mode)
		}
	}
	regions := "0-1"
	run := mustReasoningRun(t, reasoningSyntheticConversation(), ContinueOptions{
		Target: TargetPi, Reasoning: new(ReasoningModeNote), ReasoningRegions: &regions,
	})
	if reasoningActions(run)[2] != ReasoningActionUnchanged {
		t.Errorf("a trace outside --reasoning-regions was transformed under note")
	}
	if run.outcome.conversation.Messages[2].Thinking != "only a trace" {
		t.Error("an out-of-region trace under note was rewritten")
	}
}

func TestReasoningEmptySessionIsANoOpAndNamesItsEmptyOrdinalSpace(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "empty", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeDrop))
	if run.selection != nil {
		t.Error("an empty session produced a closed selection")
	}
	report := run.report
	if report.Totals.TracesFound != 0 || report.Totals.RecordsInspected != 0 ||
		len(report.Traces) != 0 || len(report.AffectedOrdinals) != 0 {
		t.Errorf("empty-session report = %+v", report)
	}
	if report.Detail == "" {
		t.Error("the zero-trace run states no detail")
	}
	if len(run.losses) != 0 {
		t.Errorf("the zero-trace run reports reasoning losses: %+v", run.losses)
	}
	regions := "0"
	_, err := runReasoning(read, nil, ContinueOptions{Target: TargetCodex,
		Reasoning: new(ReasoningModeDrop), ReasoningRegions: &regions})
	if !errors.Is(err, ErrBadReasoning) {
		t.Fatalf("a named region on an empty session = %v, want ErrBadReasoning", err)
	}
}

func TestReasoningAllDroppedRefusesAsUnrepresentable(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "only-trace", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{{Ordinal: 0, Role: "assistant", DialogueProjected: true,
			Thinking: "the whole record"}},
	}
	_, err := runReasoning(read, nil, reasoningTestOptions(TargetPi, ReasoningModeDrop))
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if IsSelectionRefusal(err) || IsCompactionRefusal(err) || IsReasoningRefusal(err) {
		t.Error("the empty-session refusal was classified as a usage error")
	}
}

func TestReasoningIsDeterministicAndKeepsTheReadBytes(t *testing.T) {
	read := reasoningSyntheticConversation()
	mode := ReasoningModeNote
	options := ContinueOptions{Target: TargetPi, Reasoning: &mode}
	first := mustReasoningRun(t, read, options)
	second := mustReasoningRun(t, read, options)
	firstBytes, err := json.Marshal(first.outcome.conversation)
	if err != nil {
		t.Fatal(err)
	}
	secondBytes, err := json.Marshal(second.outcome.conversation)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstBytes) != string(secondBytes) {
		t.Error("two runs over one conversation answered different documents")
	}
	firstReport, err := json.Marshal(first.report)
	if err != nil {
		t.Fatal(err)
	}
	secondReport, err := json.Marshal(second.report)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstReport) != string(secondReport) {
		t.Error("two runs over one conversation answered different audits")
	}
	original, err := json.Marshal(reasoningSyntheticConversation())
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(read)
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != string(after) {
		t.Error("the transform mutated the conversation it was handed")
	}
}

// TestReasoningNoteSeparatesOnlyEstablishedDialogue pins the envelope's own bytes: a record whose
// established dialogue is empty carries the envelope alone, with no dangling separator.
func TestReasoningNoteSeparatesOnlyEstablishedDialogue(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "note-empty", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "go"},
			{Ordinal: 1, Role: "assistant", DialogueProjected: true, Thinking: "a trace",
				ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: "{}"}}},
		},
	}
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetPi, ReasoningModeNote))
	noted := run.outcome.conversation.Messages[1]
	want := "[ccc:reasoning mode=note source=claude ordinal=1 orig_bytes=7 sha256=" +
		fullSHA256("a trace")[:8] + "]\na trace\n[/ccc:reasoning]"
	if noted.Dialogue != want {
		t.Errorf("the noted record's dialogue = %q, want %q", noted.Dialogue, want)
	}
	if trace := run.report.Traces[0]; trace.OutputBytes != len(want) ||
		trace.OutputSHA256 != fullSHA256(want) {
		t.Errorf("the audit row = %+v, want the envelope's own bytes and digest", trace)
	}
}

// TestReasoningNoteBoundsMultiByteTracesAtRuneBoundaries pins the note half of the byte budget: the
// body snaps to rune boundaries, stays valid UTF-8 and never exceeds what the caller named.
func TestReasoningNoteBoundsMultiByteTracesAtRuneBoundaries(t *testing.T) {
	trace := strings.Repeat("重试预算🚀", 40)
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "note-budget", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", DialogueProjected: true, Dialogue: "go"},
			{Ordinal: 1, Role: "assistant", DialogueProjected: true, Dialogue: "done", Thinking: trace},
		},
	}
	budget := 64
	run := mustReasoningRun(t, read, ContinueOptions{Target: TargetPi,
		Reasoning: new(ReasoningModeNote), ReasoningMaxBytes: &budget})
	noted := run.outcome.conversation.Messages[1].Dialogue
	header := reasoningHeader(ReasoningModeNote, claudeCodeProvider, 1, len(trace), fullSHA256(trace))
	body, trimmed := strings.CutPrefix(noted, header+"\n")
	if !trimmed {
		t.Fatalf("the note does not start with its provenance header: %q", noted)
	}
	body, trimmed = strings.CutSuffix(body, "\n"+reasoningNoteClosingDelimiter+"\n\ndone")
	if !trimmed {
		t.Fatalf("the note does not close before the dialogue: %q", noted)
	}
	if !utf8.ValidString(body) {
		t.Errorf("the note body is not valid UTF-8: %q", body)
	}
	if len(body) > budget {
		t.Errorf("the note body is %d bytes, above the %d-byte budget", len(body), budget)
	}
	if !strings.Contains(body, reasoningExcerptSeparator) {
		t.Errorf("a truncated note body carries no head/tail separator: %q", body)
	}
	if trace := run.report.Traces[0]; !trace.Truncated {
		t.Errorf("the audit row is not marked truncated: %+v", trace)
	}
}

// reasoningBranchConversation is the shape a linear target's walk leaves records off: one sidechain turn
// (the subagent's) and one record on a branch the conversation left, both carrying a trace, beside the
// records on the read's own line. Every trace names itself so a case can assert which ones were written.
func reasoningBranchConversation() Conversation {
	trace := func(name string) string {
		return name + ` api_key = "` + reasoningSecretValue + `"`
	}
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "go", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "the answer", DialogueProjected: true,
			Thinking: trace("live trace"), SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", Thinking: trace("only trace"),
			SourceUUID: "a2", SourceParentUUID: "a1"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "stale answer", DialogueProjected: true,
			Thinking: trace("abandoned trace"), SourceUUID: "a3", SourceParentUUID: "a2"},
		Message{Ordinal: 4, Role: "assistant", Dialogue: "done", DialogueProjected: true,
			Thinking: trace("second trace"), SourceUUID: "a4", SourceParentUUID: "a2"},
		Message{Ordinal: 5, Role: "user", Thinking: trace("user trace"),
			SourceUUID: "u5", SourceParentUUID: "a4"},
		Message{Ordinal: 6, Role: "assistant", IsSidechain: true, Dialogue: "sidechain answer",
			DialogueProjected: true, Thinking: trace("sidechain trace"),
			SourceUUID: "a6", SourceParentUUID: "u5"},
	)
	read.Source.Provider = claudeCodeProvider
	return read
}

// TestReasoningWithholdsSidechainAndOffLineRowsBeforeTheTransform pins P1-1's ordering on the unflagged
// run: a record the writer withholds or leaves off a linear target's line is not this transform's to
// rewrite or audit, whatever trace it carries.
func TestReasoningWithholdsSidechainAndOffLineRowsBeforeTheTransform(t *testing.T) {
	read := reasoningBranchConversation()
	before := append([]Message(nil), read.Messages...)
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeNote))
	audited := map[int]bool{}
	for _, trace := range run.report.Traces {
		audited[trace.Ordinal] = true
	}
	for _, ordinal := range []int{3, 6} {
		if audited[ordinal] {
			t.Errorf("ordinal %d was audited, want a record the unflagged walk never delivers", ordinal)
		}
		if run.outcome.conversation.Messages[ordinal].Thinking != before[ordinal].Thinking {
			t.Errorf("ordinal %d's trace was rewritten: %q", ordinal,
				run.outcome.conversation.Messages[ordinal].Thinking)
		}
	}
	for _, ordinal := range []int{1, 2, 4, 5} {
		if !audited[ordinal] {
			t.Errorf("ordinal %d is on the read's line and was not audited", ordinal)
		}
	}
	if run.report.Totals.TracesNoted != 3 || run.report.Totals.TracesSkipped != 1 {
		t.Errorf("totals = %+v, want three noted traces and one skipped", run.report.Totals)
	}
}

// TestReasoningDropKeepsUnestablishedDialogueAndItsLoss pins P1-2's first half: clearing a trace the
// reader rendered into Content must not turn that rendering into the record's own words, and must not
// replace the read's "no dialogue established" answer with an established empty one -- the
// unresolved_dialogue loss stays the writer's to report.
func TestReasoningDropKeepsUnestablishedDialogueAndItsLoss(t *testing.T) {
	trace := "the rendered trace"
	rendered := "[Thinking]\n" + trace + "\n[/Thinking]\n"
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "unestablished", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "go", DialogueProjected: true, SourceUUID: "u0"},
			{Ordinal: 1, Role: "assistant", ContentRendersThinking: true, Thinking: trace,
				Content: rendered + "words beside it", SourceUUID: "a1", SourceParentUUID: "u0",
				ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{}`}}},
			{Ordinal: 2, Role: "assistant", ContentRendersThinking: true, Thinking: trace,
				Content: rendered + "nothing else", SourceUUID: "a2", SourceParentUUID: "a1"},
		},
	}
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeDrop))
	delivered := run.outcome.conversation.Messages[1]
	if delivered.Thinking != "" {
		t.Errorf("the delivered record keeps its trace: %q", delivered.Thinking)
	}
	if dialogueOf(delivered).State != dialogueUnestablished {
		t.Errorf("the delivered record's dialogue = %v, want unestablished", dialogueOf(delivered).State)
	}
	if run.outcome.omitted[1] {
		t.Error("a record carrying a call was omitted")
	}
	emptied := run.outcome.conversation.Messages[2]
	if dialogueOf(emptied).State != dialogueUnestablished {
		t.Errorf("the emptied record's dialogue = %v, want unestablished", dialogueOf(emptied).State)
	}
	if !run.outcome.omitted[2] {
		t.Error("a record whose whole content was the trace was not omitted")
	}
	if delivered.Content != rendered+"words beside it" {
		t.Errorf("the read's own Content was rewritten: %q", delivered.Content)
	}
	if dialogueOf(delivered).Text != "" {
		t.Errorf("the dropped trace's rendering was published: %q", dialogueOf(delivered).Text)
	}
}

// TestReasoningNoteEstablishesRenderingAndWhitespaceDialogue pins P1-2's second half: a note answers a
// record whose Content was only the reader's rendering with the envelope alone, and one whose Content was
// whitespace with no separator trailing text that is not dialogue.
func TestReasoningNoteEstablishesRenderingAndWhitespaceDialogue(t *testing.T) {
	trace := "rendered"
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "note-shapes", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "go", DialogueProjected: true, SourceUUID: "u0"},
			{Ordinal: 1, Role: "assistant", ContentRendersThinking: true, Thinking: trace,
				Content: "[Thinking]\n" + trace + "\n[/Thinking]", SourceUUID: "a1",
				SourceParentUUID: "u0",
				ToolCalls:        []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{}`}}},
			{Ordinal: 2, Role: "assistant", Thinking: "spaced", Content: "  \n ",
				SourceUUID: "a2", SourceParentUUID: "a1"},
			{Ordinal: 3, Role: "assistant", Thinking: "worded", Content: "words",
				SourceUUID: "a3", SourceParentUUID: "a2"},
		},
	}
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeNote))
	envelope := func(ordinal, bytes int, digest, body string) string {
		return reasoningHeader(ReasoningModeNote, claudeCodeProvider, ordinal, bytes, digest) +
			"\n" + body + "\n" + reasoningNoteClosingDelimiter
	}
	rendered := run.outcome.conversation.Messages[1]
	if !rendered.DialogueProjected ||
		rendered.Dialogue != envelope(1, len(trace), fullSHA256(trace), trace) {
		t.Errorf("the rendering-only record's dialogue = %q", rendered.Dialogue)
	}
	spaced := run.outcome.conversation.Messages[2]
	if got := dialogueOf(spaced).Text; got != envelope(2, len("spaced"), fullSHA256("spaced"), "spaced") {
		t.Errorf("the whitespace record's dialogue = %q", got)
	}
	worded := run.outcome.conversation.Messages[3]
	if got := dialogueOf(worded).Text; !strings.HasSuffix(got, "\n[/ccc:reasoning]\n\nwords") {
		t.Errorf("the record with words lost them or their separator: %q", got)
	}
}

// TestReasoningAuditMeasuresTheNoteEnvelopeAlone pins P2-4: output_bytes and output_sha256 describe the
// note the trace produced, not the record's dialogue with it.
func TestReasoningAuditMeasuresTheNoteEnvelopeAlone(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "note-audit", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "go", DialogueProjected: true},
			{Ordinal: 1, Role: "assistant", Dialogue: "the answer", DialogueProjected: true,
				Thinking: "a trace"},
		},
	}
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetCodex, ReasoningModeNote))
	envelope := reasoningHeader(ReasoningModeNote, claudeCodeProvider, 1, len("a trace"),
		fullSHA256("a trace")) + "\na trace\n" + reasoningNoteClosingDelimiter
	audit := run.report.Traces[0]
	if audit.OutputBytes != len(envelope) || audit.OutputSHA256 != fullSHA256(envelope) {
		t.Errorf("the audit row = %+v, want the %d-byte envelope alone", audit, len(envelope))
	}
	if got := dialogueOf(run.outcome.conversation.Messages[1]).Text; got != envelope+"\n\nthe answer" {
		t.Errorf("the noted dialogue = %q", got)
	}
}

// TestReasoningExcerptSanitizesShortTracesAndBoundsAShortBudget pins P2-5: a trace within the budget is
// still written back as valid UTF-8 when the source held bytes no reader can decode, and a budget too
// small for the head/tail separator never emits more than it was given.
func TestReasoningExcerptSanitizesShortTracesAndBoundsAShortBudget(t *testing.T) {
	raw := "short \xff trace"
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "excerpt-short", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "go", DialogueProjected: true},
			{Ordinal: 1, Role: "assistant", Dialogue: "done", DialogueProjected: true, Thinking: raw},
		},
	}
	run := mustReasoningRun(t, read, reasoningTestOptions(TargetPi, ReasoningModeExcerpt))
	excerpted := run.outcome.conversation.Messages[1].Thinking
	if !utf8.ValidString(excerpted) {
		t.Fatalf("the sanitized trace is not valid UTF-8: %q", excerpted)
	}
	if excerpted != strings.ToValidUTF8(raw, "\uFFFD") {
		t.Errorf("the short trace = %q, want the sanitized bytes", excerpted)
	}
	if audit := run.report.Traces[0]; audit.Truncated || audit.Action != ReasoningActionExcerpted {
		t.Errorf("the audit row = %+v, want an untruncated excerpt", audit)
	}
	if body := reasoningExcerptBody("abcdefghij", 3); len(body) > 3 || !utf8.ValidString(body) {
		t.Errorf("a 3-byte budget emitted %q (%d bytes)", body, len(body))
	}
}

// TestReasoningTreatsAMintedSelectionAsNoSelection pins P2-2's flag: a closed selection an earlier stage
// minted is the unflagged lowering's own, so this run's rows answer the plan's own columns rather than a
// specification's requirement.
func TestReasoningTreatsAMintedSelectionAsNoSelection(t *testing.T) {
	read := reasoningSyntheticConversation()
	minted, _, err := selectFrom(read, "0-6", false)
	if err != nil {
		t.Fatalf("minting the earlier stage's closure: %v", err)
	}
	options := reasoningTestOptions(TargetCodex, ReasoningModeDrop)
	run, err := runReasoning(read, &minted, options)
	if err != nil {
		t.Fatalf("running the reasoning transform over a minted closure: %v", err)
	}
	if !run.implicit {
		t.Error("a run whose caller named no --select answered an explicit selection")
	}
	writerRows := []SelectionDisposition{
		{Position: 1, Ordinal: 1, Requirement: requirementName(requirementSelected),
			Planned: planName(planEmit), Disposition: "emitted", PulledBy: -1},
	}
	rows := run.dispositionsWithReasoning(writerRows)
	if len(rows) != 1 || rows[0].Requirement != "" {
		t.Errorf("rows = %+v, want the plan's own columns with no requirement", rows)
	}
	if rows[0].Reasoning != ReasoningActionDropped {
		t.Errorf("the row's reasoning column = %q", rows[0].Reasoning)
	}
}

// TestReasoningRecomputesUnpairedOverTheRecordsItDelivers pins P2-3: omitting a record also omits the
// unpaired results it carried, so the count states what the writer receives rather than what the earlier
// closure held, while the omissions that closure already stated stay reported.
func TestReasoningRecomputesUnpairedOverTheRecordsItDelivers(t *testing.T) {
	trace := "the rendered trace"
	read := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "unpaired", Cwd: "/work"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Dialogue: "go", DialogueProjected: true, SourceUUID: "u0"},
			{Ordinal: 1, Role: "assistant", ContentRendersThinking: true, Thinking: trace,
				Content: "[Thinking]\n" + trace + "\n[/Thinking]\nbeside", SourceUUID: "a1",
				SourceParentUUID: "u0",
				ToolResults:      []ToolResult{{ToolUseID: "call-nobody-made", ContentRaw: "output"}}},
			{Ordinal: 2, Role: "assistant", Dialogue: "kept", DialogueProjected: true,
				SourceUUID: "a2", SourceParentUUID: "a1"},
		},
	}
	selection, report, err := selectFrom(read, "0-2", false)
	if err != nil {
		t.Fatalf("selecting the read: %v", err)
	}
	if report.UnpairedToolResults.Count != 1 {
		t.Fatalf("the read's unpaired results = %+v, want one", report.UnpairedToolResults)
	}
	selection.withheld = []Message{{Ordinal: 9, Role: "assistant", IsSidechain: true}}
	selection.inactiveBranch, selection.unresolvedParents = 2, 3
	spec := "0-2"
	run, err := runReasoning(read, &selection, ContinueOptions{
		Target: TargetCodex, Selection: &spec, Reasoning: new(ReasoningModeDrop),
	})
	if err != nil {
		t.Fatalf("running the transform over the selection: %v", err)
	}
	if !run.outcome.omitted[1] {
		t.Fatalf("omitted = %v, want the emptied record", run.outcome.omitted)
	}
	product := run.selection
	if product.unpaired != 0 {
		t.Errorf("unpaired = %d, want the delivered records' own count", product.unpaired)
	}
	if len(product.withheld) != 1 || product.inactiveBranch != 2 || product.unresolvedParents != 3 {
		t.Errorf("the closures' omissions = %d/%d/%d, want 1/2/3", len(product.withheld),
			product.inactiveBranch, product.unresolvedParents)
	}
}
