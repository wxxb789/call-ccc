package ccc

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenCodeToolPartsCarryTheResultsOwnRecordInstant(t *testing.T) {
	callAt := time.Date(2026, 5, 4, 9, 15, 5, 0, time.UTC)
	resultAt := time.Date(2026, 5, 4, 9, 15, 6, 0, time.UTC)

	checkReadResultTime := func(t *testing.T, conv Conversation) {
		t.Helper()
		saw := false
		for _, msg := range conv.Messages {
			for _, res := range msg.ToolResults {
				if strings.TrimSpace(res.ToolUseID) == "" {
					continue
				}
				saw = true
				if !res.Timestamp.Equal(resultAt) {
					t.Errorf("result %s timestamp = %s, want %s", res.ToolUseID, res.Timestamp, resultAt)
				}
			}
		}
		if !saw {
			t.Fatal("read holds no tool result")
		}
	}

	conv := readFixtureConversation(t, codexFixtureRef)
	checkReadResultTime(t, conv)
	session, _ := convertOpenCodeForTest(t, conv)
	times := openCodeToolPartTimes(t, session.Data)
	if len(times) != 1 || times[0] == nil || times[0].Created != callAt.UnixMilli() || times[0].Completed != resultAt.UnixMilli() {
		t.Errorf("fixture tool times = %+v", times)
	}
	openCodeRequireLoss(t, session, "result_completion_fallbacks", 0)

	at := time.UnixMilli(1_700_000_000_000).UTC()
	blank := openCodeTestConversation(
		Message{Role: "assistant", Content: "[Read: x]", Timestamp: at, ToolCalls: []ToolCall{openCodeTestCall("call-blank", "Read", `{"file_path":"/x"}`)}},
		Message{Role: "user", Timestamp: at.Add(3 * time.Second), ToolResults: []ToolResult{openCodeTestResult("call-blank", "completed", `"x"`)}},
	)
	session, _ = convertOpenCodeForTest(t, blank)
	times = openCodeToolPartTimes(t, session.Data)
	if len(times) != 1 || times[0] == nil || times[0].Created != at.UnixMilli() || times[0].Completed != at.Add(3*time.Second).UnixMilli() {
		t.Errorf("fallback tool times = %+v", times)
	}
	openCodeRequireLoss(t, session, "result_completion_fallbacks", 1)
	if !strings.Contains(openCodeLossDetail(t, session, "result_completion_fallbacks"), "no timestamp") {
		t.Errorf("detail missing 'no timestamp'")
	}

	summary := openCodeTestConversation(
		Message{Role: "assistant", Content: "[Read: x]", Timestamp: at, ToolCalls: []ToolCall{
			{ToolUseID: "call-summary", Name: "Read", InputJSON: `{"file_path":"/x"}`, ResultContent: "the outcome the archive kept", ResultContentSize: 29},
		}},
	)
	session, _ = convertOpenCodeForTest(t, summary)
	times = openCodeToolPartTimes(t, session.Data)
	if len(times) != 1 || times[0] == nil || times[0].Created != at.UnixMilli() || times[0].Completed != at.UnixMilli() {
		t.Errorf("summary tool times = %+v", times)
	}
	openCodeRequireLoss(t, session, "result_completion_fallbacks", 1)

	cfg := fixtureConfig(t)
	sourcePath := fixturePath(t, filepath.Join("codex", "2026", "05", "04", "rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl"))
	_, archivePath := ingestFile(t, cfg, sourcePath)
	archive := openTestArchive(t, archivePath, nil)
	archived, err := archive.Read(t.Context(), codexFixtureRef)
	if err != nil || archived.Fidelity.ReadFrom != "archive" {
		t.Fatalf("archive read err=%v readFrom=%q", err, archived.Fidelity.ReadFrom)
	}
	checkReadResultTime(t, archived)
	session, _ = convertOpenCodeForTest(t, archived)
	times = openCodeToolPartTimes(t, session.Data)
	if len(times) != 1 || times[0] == nil || times[0].Created != callAt.UnixMilli() || times[0].Completed != resultAt.UnixMilli() {
		t.Errorf("archived tool times = %+v", times)
	}
	openCodeRequireLoss(t, session, "result_completion_fallbacks", 0)
}

func TestOpenCodeOverlappingCallsOnSeparateMessagesKeepTheirOwnInstants(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "run two checks", DialogueProjected: true, Content: "run two checks", Timestamp: at},
		Message{Role: "assistant", DialogueProjected: true, Timestamp: at, ToolCalls: []ToolCall{openCodeTestCall("call-a", "Bash", `{"command":"a"}`)}},
		Message{Role: "assistant", DialogueProjected: true, Timestamp: at.Add(time.Second), ToolCalls: []ToolCall{openCodeTestCall("call-b", "Bash", `{"command":"b"}`)}},
		Message{Role: "user", Timestamp: at.Add(10 * time.Second), ToolResults: []ToolResult{openCodeTestResult("call-a", "completed", `"a"`)}},
		Message{Role: "user", Timestamp: at.Add(20 * time.Second), ToolResults: []ToolResult{openCodeTestResult("call-b", "completed", `"b"`)}},
		Message{Role: "assistant", Dialogue: "both checked", DialogueProjected: true, Content: "both checked", Timestamp: at.Add(21 * time.Second)},
	)
	session, doc := convertOpenCodeForTest(t, conv)
	parts := openCodeToolParts(t, session)
	for id, want := range map[string]openCodeTimeSpan{
		"call-a": {Created: at.UnixMilli(), Completed: at.Add(10 * time.Second).UnixMilli()},
		"call-b": {Created: at.Add(time.Second).UnixMilli(), Completed: at.Add(20 * time.Second).UnixMilli()},
	} {
		if p, ok := parts[id]; !ok || p.Time == nil || *p.Time != want {
			t.Errorf("%s time = %+v, want %+v", id, p.Time, want)
		}
	}
	if doc.Info.Time.Updated != at.Add(21*time.Second).UnixMilli() {
		t.Errorf("info.time.updated = %d, want %d", doc.Info.Time.Updated, at.Add(21*time.Second).UnixMilli())
	}
}

func TestOpenCodeParallelToolSpansKeepTheirOwnInstants(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "two calls", DialogueProjected: true, Content: "two calls", Timestamp: at,
			ToolCalls: []ToolCall{openCodeTestCall("call-a", "Read", `{"file_path":"/a"}`), openCodeTestCall("call-b", "Read", `{"file_path":"/b"}`)}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{openCodeTestResult("call-a", "completed", `"a"`)}},
		Message{Role: "user", Timestamp: at.Add(2 * time.Second), ToolResults: []ToolResult{openCodeTestResult("call-b", "completed", `"b"`)}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	parts := openCodeToolParts(t, session)
	for id, want := range map[string]openCodeTimeSpan{
		"call-a": {Created: at.UnixMilli(), Completed: at.Add(time.Second).UnixMilli()},
		"call-b": {Created: at.UnixMilli(), Completed: at.Add(2 * time.Second).UnixMilli()},
	} {
		if parts[id].Time == nil || *parts[id].Time != want {
			t.Errorf("%s time = %+v, want %+v", id, parts[id].Time, want)
		}
	}
	openCodeRequireLosses(t, session, map[string]int{"unpaired_tool_calls": 0, "repeated_tool_results": 0, "result_completion_adjustments": 0})

	unordered := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "later call", DialogueProjected: true, Content: "later call", Timestamp: at.Add(time.Second),
			ToolCalls: []ToolCall{openCodeTestCall("call-late", "Read", `{"file_path":"/c"}`)}},
		Message{Role: "user", Timestamp: at, ToolResults: []ToolResult{openCodeTestResult("call-late", "completed", `"c"`)}},
	)
	session, _ = convertOpenCodeForTest(t, unordered)
	wantSpan := openCodeTimeSpan{Created: at.Add(time.Second).UnixMilli(), Completed: at.Add(time.Second).UnixMilli()}
	if p := openCodeToolParts(t, session)["call-late"]; p.Time == nil || *p.Time != wantSpan {
		t.Errorf("call-late time = %+v, want %+v", p.Time, wantSpan)
	}
	openCodeRequireLosses(t, session, map[string]int{"result_completion_fallbacks": 1, "result_completion_adjustments": 1})

	stampedResult := openCodeTestResult("call-stamped", "completed", `"d"`)
	stampedResult.Timestamp = at
	stamped := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "later call", DialogueProjected: true, Content: "later call", Timestamp: at.Add(time.Second),
			ToolCalls: []ToolCall{openCodeTestCall("call-stamped", "Read", `{"file_path":"/d"}`)}},
		Message{Role: "user", Timestamp: at, ToolResults: []ToolResult{stampedResult}},
	)
	session, _ = convertOpenCodeForTest(t, stamped)
	if p := openCodeToolParts(t, session)["call-stamped"]; p.Time == nil || *p.Time != wantSpan {
		t.Errorf("call-stamped time = %+v, want %+v", p.Time, wantSpan)
	}
	openCodeRequireLosses(t, session, map[string]int{"result_completion_adjustments": 1, "result_completion_fallbacks": 0})
	if !strings.Contains(openCodeLossDetail(t, session, "result_completion_adjustments"), "raised to the part's `created`") {
		t.Errorf("adjustment detail missing raise wording")
	}
}

func TestOpenCodeSubstitutedMessageInstantsAreCounted(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	result := openCodeTestResult("call-x", "completed", `"x"`)
	result.Timestamp = at.Add(3 * time.Second)
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "first", DialogueProjected: true, Content: "first", Timestamp: at.Add(2 * time.Second)},
		Message{Role: "assistant", Dialogue: "second", DialogueProjected: true, Content: "second", Timestamp: at.Add(time.Second),
			ToolCalls: []ToolCall{openCodeTestCall("call-x", "Read", `{"file_path":"/x"}`)}},
		Message{Role: "user", Timestamp: at.Add(3 * time.Second), ToolResults: []ToolResult{result}},
	)
	session, doc := convertOpenCodeForTest(t, conv)
	if len(doc.Messages) != 2 || doc.Messages[0].Time.Created != at.Add(2*time.Second).UnixMilli() ||
		doc.Messages[1].Time.Created != at.Add(2*time.Second).UnixMilli() {
		t.Fatalf("unexpected message timestamps: %+v", doc.Messages)
	}
	wantSpan := openCodeTimeSpan{Created: at.Add(2 * time.Second).UnixMilli(), Completed: at.Add(3 * time.Second).UnixMilli()}
	if p := openCodeToolParts(t, session)["call-x"]; p.Time == nil || *p.Time != wantSpan {
		t.Errorf("call-x span = %+v, want %+v", p.Time, wantSpan)
	}
	openCodeRequireLosses(t, session, map[string]int{
		"substituted_record_instants": 1, "result_completion_fallbacks": 0, "result_completion_adjustments": 0,
	})
	if lossCount(t, session.Losses, "substituted_record_instants").Disposition != DispositionCarriedWithCaveat {
		t.Errorf("substituted_record_instants disposition wrong")
	}
	detail := openCodeLossDetail(t, session, "substituted_record_instants")
	for _, want := range []string{"recorded instant precedes the previous written message's instant", "never one this build invented", "call→result span"} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail missing %q: %q", want, detail)
		}
	}

	ordered := openCodeTestConversation(
		Message{Role: "user", Dialogue: "first", DialogueProjected: true, Content: "first", Timestamp: at},
		Message{Role: "assistant", Dialogue: "second", DialogueProjected: true, Content: "second", Timestamp: at.Add(time.Second),
			ToolCalls: []ToolCall{openCodeTestCall("call-x", "Read", `{"file_path":"/x"}`)}},
		Message{Role: "user", Timestamp: at.Add(3 * time.Second), ToolResults: []ToolResult{result}},
	)
	session, doc = convertOpenCodeForTest(t, ordered)
	if len(doc.Messages) != 2 || doc.Messages[0].Time.Created != at.UnixMilli() || doc.Messages[1].Time.Created != at.Add(time.Second).UnixMilli() {
		t.Errorf("ordered timestamps mismatch: %+v", doc.Messages)
	}
	openCodeRequireLoss(t, session, "substituted_record_instants", 0)
}
