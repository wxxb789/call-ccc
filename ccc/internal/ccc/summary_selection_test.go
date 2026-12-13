package ccc

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func summarySpanOmission(span summarySpan, prefix string) string {
	for _, omission := range span.omissions {
		if strings.HasPrefix(omission, prefix) {
			return omission
		}
	}
	return ""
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

func TestSummarySingleTurnUsesTheWholeSessionAndReplaceKeepsTheDefaultTail(t *testing.T) {
	read := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "one-turn"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "one prompt"}},
	}
	opts := summaryOptions(SummaryStyleBrief)
	opts.SummaryMode = new(SummaryModeReplace)
	run, err := runSummary(read, read, nil, "", opts)
	if err != nil || run.report.Totals.RecordsReplaced != 0 || len(run.report.RetainedRegions) != 1 ||
		!strings.Contains(run.report.Detail, "retained tail") {
		t.Fatalf("default tail replace = %+v err=%v", run.report, err)
	}
	keep := 0
	opts.SummaryKeepRecent = &keep
	run, err = runSummary(read, read, nil, "", opts)
	if err != nil || run.report.Totals.RecordsReplaced != 1 || run.report.Totals.RecordsRetained != 0 ||
		len(run.conversation.Messages) != 1 {
		t.Fatalf("keep 0 replace = %+v err=%v", run.report, err)
	}
}

func TestSummaryRegionsRefuseAnOrdinalTheReadDoesNotHold(t *testing.T) {
	read := summaryTestConversation()
	opts := summaryOptions(SummaryStyleBrief)
	opts.SummaryRegions = new("9")
	if _, err := runSummary(read, read, nil, "", opts); !errors.Is(err, ErrBadSummary) {
		t.Errorf("out-of-range err = %v, want ErrBadSummary", err)
	}
	empty := Conversation{Source: SourceIdentity{Provider: "claude", SessionID: "empty"}, Fidelity: Fidelity{ReadFrom: transcriptRead}}
	opts.SummaryRegions = new("0")
	if _, err := runSummary(empty, empty, nil, "", opts); !errors.Is(err, ErrBadSummary) {
		t.Errorf("empty-session err = %v, want ErrBadSummary", err)
	}
}

func TestSummaryReplaceWithoutRegionsCoversOnlyThePrefix(t *testing.T) {
	opts := summaryOptions(SummaryStyleBrief)
	opts.SummaryMode = new(SummaryModeReplace)
	keep := 2
	opts.SummaryKeepRecent = &keep
	run, err := runSummary(summaryTestConversation(), summaryTestConversation(), nil, "", opts)
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	if len(run.report.SummarizedRegions) == 0 || len(run.report.ReplacedRegions) == 0 ||
		len(run.report.RetainedRegions) == 0 || len(run.report.RetainedClosureRegions) == 0 ||
		len(run.conversation.Messages) != 4 {
		t.Errorf("replace report=%+v msgs=%d", run.report, len(run.conversation.Messages))
	}
}

func TestSummaryEmptyDetailNamesWhatKeptTheNamedRegion(t *testing.T) {
	opts := summaryOptions(SummaryStyleBrief)
	opts.SummaryMode = new(SummaryModeReplace)
	opts.SummaryRegions = new("4")
	run, err := runSummary(summaryTestConversation(), summaryTestConversation(), nil, "", opts)
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	if len(run.report.SummarizedRegions) != 0 || run.report.Totals.RecordsSummarized != 0 ||
		!strings.Contains(run.report.Detail, "stayed verbatim") ||
		strings.Contains(run.report.Detail, "no carried record lies") {
		t.Errorf("report = %+v", run.report)
	}
}

func TestSummaryOmitsARecordTheTargetCannotCarry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "carries-nothing.jsonl")
	mustWriteTestFile(t, path, []byte("probe\n"))
	read := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "carries-nothing", Cwd: "/work/example", SourcePath: path},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "hello"}, {Ordinal: 1, Role: "system"}, {Ordinal: 2, Role: "assistant", Content: "hi"}},
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "carries-nothing"}, Target: TargetCodex, Config: fixtureConfig(t),
		Reader: &summaryFakeReader{conversation: read}, TargetHome: t.TempDir(),
		TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if err != nil || result.Verification.Structure.State != VerificationStateVerified ||
		result.Conversion.Summary == nil || result.Conversion.Summary.Totals.RecordsSummarized != 2 ||
		result.Conversion.Dispositions[1].Summary != SummaryDispositionOmitted {
		t.Fatalf("result err=%v summary=%+v disp1=%+v", err, result.Conversion.Summary, result.Conversion.Dispositions[1])
	}
}

func TestSummaryKeepsThePairingTheReadCouldNotCloseUnpaired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ambiguous-tool-id.jsonl")
	mustWriteTestFile(t, path, []byte("probe\n"))
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "read both files", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", ToolCalls: []ToolCall{{ToolUseID: "call-duplicated", Name: "Read", InputJSON: `{"file_path":"/work/project/a.go"}`}}},
		Message{Ordinal: 2, Role: "assistant", ToolCalls: []ToolCall{{ToolUseID: "call-duplicated", Name: "Read", InputJSON: `{"file_path":"/work/project/b.go"}`}}},
		Message{Ordinal: 3, Role: "user", Dialogue: "both reads finished", DialogueProjected: true,
			ToolResults: []ToolResult{{ToolUseID: "call-duplicated", Status: "completed", ContentRaw: "package a\n"}}},
	)
	read.Source.SourcePath = path
	style, replaceMode, keepRecent2 := SummaryStyleBrief, SummaryModeReplace, 2
	binding := keepAll(read)
	results := 0
	for _, h := range binding.recordHandles() {
		bound, _ := binding.record(h)
		for _, r := range bound.results {
			if facts, _ := binding.result(r); facts.Linked {
				t.Fatalf("read linked ambiguous id")
			}
			results++
		}
	}
	if results != 1 {
		t.Fatalf("results = %d, want 1", results)
	}
	opts := summaryOptions(SummaryStyleBrief)
	opts.SummaryMode, opts.SummaryKeepRecent = &replaceMode, &keepRecent2
	run, err := runSummary(read, read, nil, "", opts)
	if err != nil || len(run.selection.units) != 0 || run.selection.unpaired != 1 {
		t.Fatalf("runSummary err=%v units=%d unpaired=%d", err, len(run.selection.units), run.selection.unpaired)
	}
	for _, h := range run.selection.binding.recordHandles() {
		bound, _ := run.selection.binding.record(h)
		for _, r := range bound.results {
			if facts, _ := run.selection.binding.result(r); facts.Linked {
				t.Errorf("summary binding fabricated link at ordinal %d", bound.message.Ordinal)
			}
		}
	}
	rollout, err := ConvertSelectedToCodexRollout(*run.selection, testOptions())
	if err != nil || bytes.Contains(rollout.Data, []byte("function_call_output")) ||
		bytes.Contains(rollout.Data, []byte("package a")) ||
		lossCount(t, rollout.Losses, "unpaired_tool_results").Count != 1 {
		t.Fatalf("rollout leaked or miscounted unpaired result: err=%v", err)
	}
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Config: fixtureConfig(t),
		Reader: &summaryFakeReader{conversation: read}, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
		Verify: VerifyNone, Summary: &style, SummaryMode: &replaceMode, SummaryKeepRecent: &keepRecent2,
	})
	if err != nil || result.Verification.Structure.State != VerificationStateVerified ||
		lossCount(t, result.Conversion.Losses, "unpaired_tool_results").Count != 1 {
		t.Fatalf("Continue err=%v ver=%+v", err, result.Verification.Structure)
	}
	if bytes.Contains(mustRead(t, result.TargetSession.Path), []byte("function_call_output")) {
		t.Error("installed session emitted function_call_output for ambiguous result")
	}
}

func TestSummaryKeepsTheSystemRecordOmissionInTheConversionLosses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "withheld-system-record.jsonl")
	mustWriteTestFile(t, path, []byte("probe\n"))
	const bookkeeping = "provider bookkeeping text no target record holds"
	read := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "withheld-system", Cwd: "/work/example", SourcePath: path},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "hello"}, {Ordinal: 1, Role: "system", Content: bookkeeping}, {Ordinal: 2, Role: "assistant", Content: "hi"}},
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "withheld-system"}, Target: TargetCodex, Config: fixtureConfig(t),
		Reader: &summaryFakeReader{conversation: read}, TargetHome: t.TempDir(),
		TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if err != nil {
		t.Fatalf("Continue: %v", err)
	}
	if loss := lossCount(t, result.Conversion.Losses, "system_records"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
		t.Errorf("system_records = %+v", loss)
	}
	if bytes.Contains(mustRead(t, result.TargetSession.Path), []byte(bookkeeping)) ||
		result.Conversion.Dispositions[1].Summary != SummaryDispositionOmitted {
		t.Errorf("bookkeeping row leaked or mis-marked")
	}
}

func TestSummaryEmptySessionConvertsWithZeroRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.jsonl")
	mustWriteTestFile(t, path, nil)
	empty := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "empty-summary", Cwd: "/work/example", SourcePath: path},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "empty-summary"}, Target: TargetCodex, Config: fixtureConfig(t),
		Reader: &summaryFakeReader{conversation: empty}, TargetHome: t.TempDir(),
		TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if err != nil || result.Conversion.Summary == nil || result.Conversion.Summary.SummarizedRegions == nil ||
		len(result.Conversion.Summary.SummarizedRegions) != 0 || result.Conversion.Summary.Totals.RecordsSummarized != 0 ||
		result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("empty session continue failed: err=%v summary=%+v ver=%+v", err, result.Conversion.Summary, result.Verification.Structure)
	}
}

func TestSummarySpanCountsOnlyItsOwnUnpairedFacts(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "reading a", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{{ToolUseID: "call-in", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r1", ToolResults: []ToolResult{{ToolUseID: "call-in", Status: "completed", ContentRaw: "ok"}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "reading b", DialogueProjected: true, SourceUUID: "c2",
			ToolCalls: []ToolCall{{ToolUseID: "call-out", Name: "Read", InputJSON: `{"file_path":"b"}`}}},
		Message{Ordinal: 4, Role: "user", SourceUUID: "r2", ToolResults: []ToolResult{{ToolUseID: "call-out", Status: "completed", ContentRaw: "unread", PersistedOutputUnresolved: true}}},
	)
	for _, tc := range []struct {
		name       string
		span       []int
		want, deny []string
	}{
		{"call-inside-result-outside", []int{0, 1}, []string{"results_outside_span: 1"}, []string{"unpaired_tool_results", "unresolved_tool_outputs"}},
		{"result-inside-call-outside", []int{0, 2}, []string{"unpaired_tool_results: 1"}, []string{"results_outside_span", "unresolved_tool_outputs"}},
		{"unresolved-result-inside", []int{4}, []string{"unresolved_tool_outputs: 1", "unpaired_tool_results: 1"}, []string{"results_outside_span"}},
		{"no-result-in-span", []int{0}, nil, []string{"unresolved_tool_outputs", "unpaired_tool_results", "results_outside_span"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			span, err := buildSummarySpan(read, tc.span)
			if err != nil {
				t.Fatalf("buildSummarySpan: %v", err)
			}
			for _, p := range tc.want {
				if got := summarySpanOmission(span, p); !strings.HasPrefix(got, p+" ") {
					t.Errorf("omissions %q missing %q", span.omissions, p)
				}
			}
			for _, p := range tc.deny {
				if got := summarySpanOmission(span, p); got != "" {
					t.Errorf("omissions unexpectedly contain %q", got)
				}
			}
		})
	}
}

func TestSummaryBranchedClaudeTranscriptContinuesWithASummary(t *testing.T) {
	conv := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	if conv.Branch == nil || !conv.Branch.Resolved || conv.Branch.Joined {
		t.Fatalf("branch = %+v", conv.Branch)
	}
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: craftedClaudeSession}, Target: TargetCodex, Config: fixtureConfig(t),
		Reader: &summaryFakeReader{conversation: conv}, TargetHome: t.TempDir(),
		TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if err != nil || result.Conversion.Summary == nil || result.Conversion.Summary.Totals.RecordsSummarized != 2 ||
		result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("branched summary failed: err=%v summary=%+v ver=%+v", err, result.Conversion.Summary, result.Verification.Structure)
	}
}

func TestSummaryLeavesOutRecordsTheReadEstablishesOffItsLine(t *testing.T) {
	read := summaryTestConversation()
	binding := keepAll(read)
	offLine := summaryOffLineBinding{boundSource: binding, handle: binding.recordHandles()[2]}
	positions, inactive, err := summaryLinePositions(offLine, allPositions(binding))
	if err != nil || inactive != 1 || !slices.Equal(positions, []int{0, 1, 3, 4}) {
		t.Fatalf("offLine positions=%v inactive=%d err=%v", positions, inactive, err)
	}
	if kept, keptInactive, err := summaryLinePositions(binding, allPositions(binding)); err != nil || len(kept) != len(read.Messages) || keptInactive != 0 {
		t.Errorf("unestablished kept=%v inactive=%d err=%v", kept, keptInactive, err)
	}
}

func TestSummaryLeavesOutBookkeepingRowsWithNoEvidence(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", IsSystem: true, Content: "bookkeeping text", Dialogue: "bookkeeping text", SourceUUID: "s1"},
		Message{Ordinal: 2, Role: "assistant", IsSystem: true, SourceUUID: "s2",
			ToolCalls: []ToolCall{{ToolUseID: "call-b", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "hi", DialogueProjected: true, SourceUUID: "a3"},
	)
	binding := keepAll(read)
	positions, withheld, err := summaryDeliverablePositions(binding, binding.recordHandles(), allPositions(binding), summaryDelivery{})
	if err != nil || !slices.Equal(positions, []int{0, 2, 3}) || len(withheld) != 1 || withheld[0].SourceUUID != "s1" {
		t.Fatalf("positions=%v withheld=%+v err=%v", positions, withheld, err)
	}
}

func TestSummaryClosurePullsAreCanonical(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "early call", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{{ToolUseID: "call-early", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "user", Dialogue: "note", DialogueProjected: true, SourceUUID: "u2"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "thinking", DialogueProjected: true, SourceUUID: "a3"},
		Message{Ordinal: 4, Role: "user", Dialogue: "more", DialogueProjected: true, SourceUUID: "u4"},
		Message{Ordinal: 5, Role: "assistant", Dialogue: "late call", DialogueProjected: true, SourceUUID: "c5",
			ToolCalls: []ToolCall{{ToolUseID: "call-late", Name: "Read", InputJSON: `{"file_path":"b"}`}}},
		Message{Ordinal: 6, Role: "user", SourceUUID: "r6", ToolResults: []ToolResult{{ToolUseID: "call-late", Status: "completed", ContentRaw: "late"}}},
		Message{Ordinal: 7, Role: "user", SourceUUID: "r7", ToolResults: []ToolResult{{ToolUseID: "call-early", Status: "completed", ContentRaw: "early"}}},
	)
	binding := keepAll(read)
	summarized, retained, closure, err := summaryRegions(read, binding, binding.recordHandles(), allPositions(binding),
		summarySettings{mode: SummaryModeReplace, keepRecent: 2}, false)
	if err != nil || !slices.Equal(closure, []int{1, 5}) || len(summarized) != 4 || len(retained) != 4 {
		t.Fatalf("summarized=%v retained=%v closure=%v err=%v", summarized, retained, closure, err)
	}
}

func TestSummarySyntheticRecordAvoidsASourceUUIDCollision(t *testing.T) {
	read := summaryTestConversation()
	taken := "ccc-summary-" + prefix8(summaryRecordsDigest(read, []int{0, 1, 2, 3, 4}))
	read.Messages[4].SourceUUID = taken
	artifact, _, err := newSummaryArtifact(read, []int{0, 1, 2, 3, 4}, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("newSummaryArtifact: %v", err)
	}
	combined, _ := buildSummaryStream(read, []int{4}, artifact)
	if len(combined.Messages) != 2 || combined.Messages[0].SourceUUID != taken+"-2" {
		t.Fatalf("combined uuid = %q, want %q", combined.Messages[0].SourceUUID, taken+"-2")
	}
}

func TestSummaryHandoffSkipsAnOffLineRecordAfterTheBoundary(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "before", DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", IsSystem: true, IsCompactBoundary: true, Content: "compacted so far", SourceUUID: "b2", SourceParentUUID: "a1"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "abandoned attempt", DialogueProjected: true, SourceUUID: "x3", SourceParentUUID: "a1"},
		Message{Ordinal: 4, Role: "assistant", Dialogue: "the kept line", DialogueProjected: true, SourceUUID: "a4", SourceParentUUID: "b2"},
	)
	retained := []int{0, 1, 2, 3, 4}
	artifact, _, err := newSummaryArtifact(read, retained, SummaryStyleBrief, SummaryOriginGenerated)
	if err != nil {
		t.Fatalf("newSummaryArtifact: %v", err)
	}
	combined, origin := buildSummaryStream(read, retained, artifact)
	if len(combined.Messages) != len(retained)+1 || combined.Messages[4].Ordinal >= 0 {
		t.Fatalf("handoff not placed at index 4: len=%d ord4=%d", len(combined.Messages), combined.Messages[4].Ordinal)
	}
	if combined.Messages[4].SourceParentUUID != "b2" ||
		combined.Messages[3].SourceParentUUID != "a1" ||
		combined.Messages[5].SourceParentUUID != combined.Messages[4].SourceUUID ||
		origin[3] != 3 || origin[4] != -1 || origin[5] != 4 {
		t.Errorf("splice parents/origins invalid: m3=%q m4=%q m5=%q origin=%v",
			combined.Messages[3].SourceParentUUID, combined.Messages[4].SourceParentUUID, combined.Messages[5].SourceParentUUID, origin)
	}
}

func TestSummaryNamesNoNotApplicableRegionWithoutASelect(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "system", SourceUUID: "s1"},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "hi", DialogueProjected: true, SourceUUID: "a2"},
	)
	regions, style := "1", SummaryStyleBrief
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Summary: &style, SummaryRegions: &regions,
	})
	if err != nil || run.report.NotApplicable != nil || !strings.Contains(run.report.Detail, "no carried record lies") {
		t.Fatalf("report=%+v err=%v", run.report, err)
	}
}
