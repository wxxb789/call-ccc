package ccc

import (
	"strings"
	"testing"
	"time"
)

func TestOpenCodeToolPartsCarryOnlyWhatTheImporterAccepts(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "assistant", Content: "[Read: x]", Timestamp: at, ToolCalls: []ToolCall{
			openCodeTestCall("call-ok", "Read", `{"file_path":"/x"}`),
			openCodeTestCall("call-failed", "Bash", `{"command":"false"}`),
			openCodeTestCall("call-unpaired", "Grep", `{"pattern":"x"}`),
			openCodeTestCall("call-empty", "Read", `{"file_path":"/y"}`),
			openCodeTestCall("call-noinput", "Read", ""),
			openCodeTestCall("call-repeated", "Read", `{"file_path":"/z"}`),
			openCodeTestCall("call-blocks", "Read", `{"file_path":"/w"}`),
			openCodeTestCall("call-rawinput", "apply_patch", "*** Begin Patch\n*** End Patch"),
		}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{
			openCodeTestResult("call-ok", "completed", `"line one\nline two"`),
			openCodeTestResult("call-failed", "errored", `"permission denied"`),
			openCodeTestResult("call-empty", "completed", ""),
			openCodeTestResult("call-noinput", "completed", `"ok"`),
			openCodeTestResult("call-repeated", "completed", `"first"`),
			openCodeTestResult("call-repeated", "completed", `"second"`),
			openCodeTestResult("call-blocks", "completed", `[{"type":"text","text":"shown"},{"type":"image","source":{"data":"AAAA"}}]`),
			openCodeTestResult("call-rawinput", "completed", `"applied"`),
			openCodeTestResult("call-nowhere", "completed", `"orphan"`),
		}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	parts := openCodeToolParts(t, session)

	for id, part := range parts {
		if part.Time == nil || part.Time.Created != at.UnixMilli() || part.Time.Completed != at.Add(time.Second).UnixMilli() {
			t.Errorf("%s time = %+v, want %d..%d", id, part.Time, at.UnixMilli(), at.Add(time.Second).UnixMilli())
		}
	}
	if ok := parts["call-ok"]; ok.State == nil || ok.State.Status != openCodeToolCompleted || len(ok.State.Content) != 1 || ok.State.Content[0].Text != "line one\nline two" {
		t.Errorf("call-ok = %+v", ok)
	}
	if f := parts["call-failed"]; f.State == nil || f.State.Status != openCodeToolError || f.State.Error == nil ||
		f.State.Error.Type != openCodeToolErrorType || f.State.Error.Message != "permission denied" || f.State.Content != nil {
		t.Errorf("call-failed = %+v", f)
	}
	for _, absent := range []string{"call-unpaired", "call-empty"} {
		if _, ok := parts[absent]; ok {
			t.Errorf("%s should be omitted", absent)
		}
	}
	if r := parts["call-repeated"]; r.State == nil || len(r.State.Content) != 1 || r.State.Content[0].Text != "first" {
		t.Errorf("call-repeated = %+v", r)
	}
	for _, emptyIn := range []string{"call-noinput", "call-rawinput"} {
		if p := parts[emptyIn]; p.State == nil || string(p.State.Input) != "{}" {
			t.Errorf("%s input = %+v, want {}", emptyIn, p.State)
		}
	}
	items := map[string]TargetItem{}
	for _, item := range session.Items {
		if item.Kind == ItemToolCall {
			items[item.CallID] = item
		}
	}
	for id, want := range map[string]string{"call-ok": `{"file_path":"/x"}`, "call-noinput": "{}", "call-rawinput": "{}"} {
		if item, ok := items[id]; !ok || item.InputJSON != want {
			t.Errorf("item[%s] = %+v, want input %q", id, item, want)
		}
	}
	if b := parts["call-blocks"]; b.State == nil || len(b.State.Content) != 1 || b.State.Content[0].Text != "shown" {
		t.Errorf("call-blocks = %+v", b)
	}
	openCodeRequireLosses(t, session, map[string]int{
		"unpaired_tool_calls": 1, "empty_tool_results": 1, "repeated_tool_results": 1,
		"nonterminal_tool_events": 0, "unpaired_tool_results": 1, "empty_tool_inputs": 2,
		"tool_result_statuses": 0, "unrepresentable_result_blocks": 1,
	})
	if session.Carried.ToolCalls != 6 || session.Carried.ToolResults != 6 {
		t.Errorf("carried = %+v, want 6/6", session.Carried)
	}
}

func TestOpenCodeCaveatCountsFollowThePartThatWasWritten(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	unresolved := func(id, status, content string) ToolResult {
		return ToolResult{ToolUseID: id, Status: status, ContentRaw: content, ContentSize: len(content), PersistedOutputUnresolved: true}
	}
	conv := openCodeTestConversation(
		Message{Role: "assistant", Content: "[Read: x]", Timestamp: at, ToolCalls: []ToolCall{
			openCodeTestCall("call-noinput-cancelled", "Bash", ""),
			openCodeTestCall("call-unresolved-cancelled", "Read", `{"file_path":"/a"}`),
			openCodeTestCall("call-unresolved-empty", "Read", `{"file_path":"/b"}`),
			openCodeTestCall("call-noinput-ok", "Read", ""),
			openCodeTestCall("call-unresolved-ok", "Read", `{"file_path":"/c"}`),
		}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{
			openCodeTestResult("call-noinput-cancelled", "cancelled", `"Stop requested"`),
			unresolved("call-unresolved-cancelled", "cancelled", `"the side file could not be read"`),
			unresolved("call-unresolved-empty", "completed", ""),
			openCodeTestResult("call-noinput-ok", "completed", `"ok"`),
			unresolved("call-unresolved-ok", "completed", `"the side file could not be read"`),
		}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	parts := openCodeToolParts(t, session)
	for _, absent := range []string{"call-noinput-cancelled", "call-unresolved-cancelled", "call-unresolved-empty"} {
		if _, ok := parts[absent]; ok {
			t.Errorf("%s should be omitted", absent)
		}
	}
	for _, present := range []string{"call-noinput-ok", "call-unresolved-ok"} {
		if _, ok := parts[present]; !ok {
			t.Errorf("%s missing", present)
		}
	}
	openCodeRequireLosses(t, session, map[string]int{
		"tool_result_statuses": 2, "empty_tool_results": 1, "empty_tool_inputs": 1, "unresolved_tool_outputs": 1,
	})
	if session.Carried.ToolCalls != 2 || session.Carried.ToolResults != 2 {
		t.Errorf("carried = %+v, want 2/2", session.Carried)
	}
	for _, cat := range []string{"empty_tool_inputs", "unresolved_tool_outputs"} {
		if lossCount(t, session.Losses, cat).Disposition != DispositionCarriedWithCaveat {
			t.Errorf("%s disposition wrong", cat)
		}
	}
}

func TestOpenCodeWriterCountsADiscardedSubagentSessionLink(t *testing.T) {
	const childSession = "codex:019c9c96-6ee7-77c0-ba4c-380f844289d5"
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "assistant", Content: "spawn_agent", Timestamp: at, ToolCalls: []ToolCall{
			{ToolUseID: "call_spawn", Name: "spawn_agent", InputJSON: `{"agent_type":"awaiter"}`, SubagentSessionID: childSession},
			openCodeTestCall("call_wait", "wait", `{"ids":["019c9c96"]}`),
			{ToolUseID: "call_cancelled", Name: "wait", InputJSON: `{"ids":["019c9c96"]}`, SubagentSessionID: childSession},
		}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{
			{ToolUseID: "call_spawn", Status: "completed", ContentRaw: `"spawned"`, ContentSize: 9, Source: "subagent_notification"},
			openCodeTestResult("call_wait", "completed", `"done"`),
			openCodeTestResult("call_cancelled", "cancelled", `"Stop requested"`),
		}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	openCodeRequireLosses(t, session, map[string]int{"subagent_session_links": 1, "tool_result_statuses": 1, "tool_result_sources": 1})
	linkLoss := lossCount(t, session.Losses, "subagent_session_links")
	if linkLoss.Disposition != DispositionOmitted || !strings.Contains(linkLoss.Detail, "child session") ||
		lossCount(t, session.Losses, "tool_result_sources").Disposition != DispositionOmitted {
		t.Errorf("unexpected subagent losses")
	}
	parts := openCodeToolParts(t, session)
	if _, ok := parts["call_spawn"]; !ok || strings.Contains(string(session.Data), "019c9c96-6ee7-77c0-ba4c-380f844289d5") {
		t.Errorf("spawn part missing or child session leaked")
	}
	if _, ok := parts["call_cancelled"]; ok || session.Carried.ToolCalls != 2 || session.Carried.ToolResults != 2 {
		t.Errorf("unexpected cancelled/carried: carried=%+v", session.Carried)
	}
}

func TestOpenCodeGeneratedCallIDsDoNotAliasRecordedOnes(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "hello", DialogueProjected: true, Content: "hello", Timestamp: at},
		Message{Role: "assistant", Dialogue: "two calls", DialogueProjected: true, Content: "two calls", Timestamp: at.Add(time.Second),
			ToolCalls: []ToolCall{openCodeTestCall("call_1_1", "Read", `{"file_path":"/recorded"}`), openCodeTestCall("", "Read", `{"file_path":"/id-less"}`)}},
		Message{Role: "user", Timestamp: at.Add(2 * time.Second), ToolResults: []ToolResult{openCodeTestResult("call_1_1", "completed", `"the recorded call's output"`)}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	parts := openCodeToolParts(t, session)
	if p, ok := parts["call_1_1"]; len(parts) != 1 || !ok || p.State == nil ||
		string(p.State.Input) != `{"file_path":"/recorded"}` || len(p.State.Content) != 1 || p.State.Content[0].Text != "the recorded call's output" {
		t.Fatalf("call_1_1 part = %+v", parts)
	}
	openCodeRequireLosses(t, session, map[string]int{"unpaired_tool_calls": 1, "unpaired_tool_results": 0, "generated_call_ids": 0})

	orphaned := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "one call", DialogueProjected: true, Content: "one call", Timestamp: at,
			ToolCalls: []ToolCall{openCodeTestCall("", "Read", `{"file_path":"/id-less"}`)}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{openCodeTestResult("call_0_0", "completed", `"an orphan result"`)}},
	)
	session, _ = convertOpenCodeForTest(t, orphaned)
	openCodeRequireNoToolPart(t, session)
	openCodeRequireLosses(t, session, map[string]int{"unpaired_tool_calls": 1, "unpaired_tool_results": 1, "generated_call_ids": 0})

	twoBare := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "two calls", DialogueProjected: true, Content: "two calls", Timestamp: at,
			ToolCalls: []ToolCall{openCodeTestCall("", "Read", `{"file_path":"/first"}`), openCodeTestCall("", "Read", `{"file_path":"/second"}`)}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{openCodeTestResult("", "completed", `"the only recorded result"`)}},
	)
	session, _ = convertOpenCodeForTest(t, twoBare)
	openCodeRequireNoToolPart(t, session)
	openCodeRequireLosses(t, session, map[string]int{"unpaired_tool_calls": 2, "unpaired_tool_results": 1, "generated_call_ids": 0})
}

func TestOpenCodeFlatTargetOmitsABranchAndCountsIt(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "first", DialogueProjected: true, Content: "first", SourceUUID: "rec-1", Timestamp: at},
		Message{Role: "assistant", Dialogue: "off the line", DialogueProjected: true, Content: "off the line", SourceUUID: "rec-2", SourceParentUUID: "rec-1", Timestamp: at.Add(time.Second)},
		Message{Role: "assistant", Dialogue: "on the line", DialogueProjected: true, Content: "on the line", SourceUUID: "rec-3", SourceParentUUID: "rec-1", Timestamp: at.Add(2 * time.Second)},
	)
	session, doc := convertOpenCodeForTest(t, conv)
	var spoken []string
	for _, msg := range doc.Messages {
		if msg.Text != "" {
			spoken = append(spoken, msg.Text)
		}
		if d := openCodePartsDialogue(msg.Content); d != "" {
			spoken = append(spoken, d)
		}
	}
	dialogue := strings.Join(spoken, "\n")
	if !strings.Contains(dialogue, "on the line") || strings.Contains(dialogue, "off the line") {
		t.Errorf("dialogue = %q", dialogue)
	}
	openCodeRequireLosses(t, session, map[string]int{"inactive_branch_records": 1, "unresolved_source_parents": 0})

	orphan := openCodeTestConversation(
		Message{Role: "user", Dialogue: "first", DialogueProjected: true, Content: "first", SourceUUID: "rec-1", Timestamp: at},
		Message{Role: "assistant", Dialogue: "with no parent recorded", DialogueProjected: true, Content: "with no parent recorded", SourceUUID: "rec-2", Timestamp: at.Add(time.Second)},
	)
	session, _ = convertOpenCodeForTest(t, orphan)
	openCodeRequireLosses(t, session, map[string]int{"unresolved_source_parents": 1, "inactive_branch_records": 0})
}

func TestOpenCodeCarriesATerminalOutcomeRatherThanProgress(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "run a child agent", DialogueProjected: true, Content: "run a child agent", Timestamp: at},
		Message{Role: "assistant", Dialogue: "spawning", DialogueProjected: true, Content: "spawning", Timestamp: at.Add(time.Second),
			ToolCalls: []ToolCall{openCodeTestCall("call_spawn", "spawn_agent", `{"agent_type":"awaiter"}`)},
			ToolResults: []ToolResult{
				openCodeTestResult("call_spawn", "running", "Still working"),
				openCodeTestResult("call_spawn", "completed", "Finished successfully"),
			}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	if strings.Contains(string(session.Data), "Still working") {
		t.Error("progress text leaked into document")
	}
	spawn := openCodeToolParts(t, session)["call_spawn"]
	if spawn.State == nil || spawn.State.Status != openCodeToolCompleted || len(spawn.State.Content) != 1 || spawn.State.Content[0].Text != "Finished successfully" {
		t.Errorf("spawn part = %+v", spawn)
	}
	openCodeRequireLosses(t, session, map[string]int{"nonterminal_tool_events": 1, "repeated_tool_results": 0, "tool_result_statuses": 0, "unpaired_tool_calls": 0})

	progressOnly := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "spawning", DialogueProjected: true, Content: "spawning", Timestamp: at,
			ToolCalls:   []ToolCall{openCodeTestCall("call_pending", "spawn_agent", `{"agent_type":"awaiter"}`)},
			ToolResults: []ToolResult{openCodeTestResult("call_pending", "running", "Still working")}},
	)
	session, _ = convertOpenCodeForTest(t, progressOnly)
	if strings.Contains(string(session.Data), "Still working") {
		t.Error("progress-only text leaked")
	}
	openCodeRequireLosses(t, session, map[string]int{"nonterminal_tool_events": 1, "unpaired_tool_calls": 1, "repeated_tool_results": 0})
	openCodeRequireNoToolPart(t, session)
}

func TestOpenCodeArchiveSummaryIsAViewOfRecordedEvents(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	const progress = "Still working"
	archive := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "spawning", DialogueProjected: true, Content: "spawning", Timestamp: at,
			ToolCalls:   []ToolCall{{ToolUseID: "call_pending", Name: "spawn_agent", InputJSON: `{"agent_type":"awaiter"}`, ResultContent: progress, ResultContentSize: len(progress)}},
			ToolResults: []ToolResult{{ToolUseID: "call_pending", Status: "running", ContentRaw: progress, ContentSize: len(progress), ContentDecoded: true}}},
	)
	session, _ := convertOpenCodeForTest(t, archive)
	if strings.Contains(string(session.Data), progress) {
		t.Error("archive progress summary leaked")
	}
	openCodeRequireLosses(t, session, map[string]int{"nonterminal_tool_events": 1, "unpaired_tool_calls": 1})
	openCodeRequireNoToolPart(t, session)

	summaryOnly := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "reading", DialogueProjected: true, Content: "reading", Timestamp: at,
			ToolCalls: []ToolCall{{ToolUseID: "call_summary", Name: "Read", InputJSON: `{"file_path":"/x"}`, ResultContent: "summary-only outcome", ResultContentSize: len("summary-only outcome")}}},
	)
	session, _ = convertOpenCodeForTest(t, summaryOnly)
	part := openCodeToolParts(t, session)["call_summary"]
	if part.State == nil || part.State.Status != openCodeToolCompleted || len(part.State.Content) != 1 || part.State.Content[0].Text != "summary-only outcome" {
		t.Errorf("call_summary = %+v", part)
	}
	openCodeRequireLosses(t, session, map[string]int{"nonterminal_tool_events": 0, "unpaired_tool_calls": 0})
}

func TestOpenCodeOmitsAStatusWordWithNoTruthfulState(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	const cancelled = "Stop requested"
	conv := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "running the suite", DialogueProjected: true, Content: "running the suite", Timestamp: at,
			ToolCalls: []ToolCall{openCodeTestCall("call-ok", "Read", `{"file_path":"/x"}`), openCodeTestCall("call-cancelled", "Bash", `{"command":"sleep 60"}`)}},
		Message{Role: "user", Timestamp: at.Add(time.Second), ToolResults: []ToolResult{
			openCodeTestResult("call-ok", "completed", `"done"`),
			openCodeTestResult("call-cancelled", "cancelled", cancelled),
		}},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	parts := openCodeToolParts(t, session)
	if strings.Contains(string(session.Data), cancelled) || parts["call-cancelled"].ID != "" ||
		parts["call-ok"].State == nil || parts["call-ok"].State.Status != openCodeToolCompleted ||
		len(parts["call-ok"].State.Content) != 1 || parts["call-ok"].State.Content[0].Text != "done" ||
		session.Carried.ToolCalls != 1 || session.Carried.ToolResults != 1 {
		t.Errorf("unexpected cancelled conversion: parts=%+v carried=%+v", parts, session.Carried)
	}
	openCodeRequireLosses(t, session, map[string]int{"tool_result_statuses": 1, "unpaired_tool_calls": 0, "empty_tool_results": 0})

	archive := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "running the suite", DialogueProjected: true, Content: "running the suite", Timestamp: at,
			ToolCalls:   []ToolCall{{ToolUseID: "call-cancelled", Name: "Bash", InputJSON: `{"command":"sleep 60"}`, ResultContent: cancelled, ResultContentSize: len(cancelled)}},
			ToolResults: []ToolResult{{ToolUseID: "call-cancelled", Status: "cancelled", ContentRaw: cancelled, ContentSize: len(cancelled), ContentDecoded: true}}},
	)
	session, _ = convertOpenCodeForTest(t, archive)
	if strings.Contains(string(session.Data), cancelled) {
		t.Error("archive summary restored cancelled result")
	}
	openCodeRequireLosses(t, session, map[string]int{"tool_result_statuses": 1, "unpaired_tool_calls": 0})
	openCodeRequireNoToolPart(t, session)
}

func TestOpenCodePlansNoEvidenceFromARecordItWillNotWrite(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	call := openCodeTestCall("call-1", "Read", `{"file_path":"internal/retry/policy.go"}`)
	result := openCodeTestResult("call-1", "completed", `"the recorded output"`)

	branched := openCodeTestConversation(
		Message{Role: "user", Dialogue: "first", DialogueProjected: true, Content: "first", SourceUUID: "rec-1", Timestamp: at},
		Message{Role: "assistant", Dialogue: "calling", DialogueProjected: true, Content: "calling", SourceUUID: "rec-2", SourceParentUUID: "rec-1", Timestamp: at.Add(time.Second), ToolCalls: []ToolCall{call}},
		Message{Role: "user", SourceUUID: "rec-3", SourceParentUUID: "rec-2", Timestamp: at.Add(2 * time.Second), ToolResults: []ToolResult{result}},
		Message{Role: "assistant", Dialogue: "final", DialogueProjected: true, Content: "final", SourceUUID: "rec-4", SourceParentUUID: "rec-2", Timestamp: at.Add(3 * time.Second)},
	)
	session, _ := convertOpenCodeForTest(t, branched)
	openCodeRequireLosses(t, session, map[string]int{"inactive_branch_records": 1, "unpaired_tool_calls": 1, "unpaired_tool_results": 0})
	openCodeRequireNoToolPart(t, session)

	subagent := openCodeTestConversation(
		Message{Role: "assistant", Dialogue: "calling", DialogueProjected: true, Content: "calling", Timestamp: at, ToolCalls: []ToolCall{call}},
		Message{Role: "user", IsSidechain: true, Timestamp: at.Add(time.Second), ToolResults: []ToolResult{result}},
	)
	session, _ = convertOpenCodeForTest(t, subagent)
	openCodeRequireLosses(t, session, map[string]int{"sidechain_messages": 1, "unpaired_tool_calls": 1})
	openCodeRequireNoToolPart(t, session)
}
