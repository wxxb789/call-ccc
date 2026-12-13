package ccc

import (
	"sort"
	"strings"
	"testing"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

func TestCodexRolloutKeepsRepeatedToolIDsApart(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Dialogue: "list it", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_shared", Name: "Bash", InputJSON: `{"command":"ls"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), Dialogue: "and where", DialogueProjected: true},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_shared", Name: "Bash", InputJSON: `{"command":"pwd"}`}}},
	)
	rollout := convertCodexForTest(t, conv)
	var ids, args []string
	for _, l := range decodeRollout(t, rollout.Data) {
		if l.Type == "response_item" && payloadField(t, l, "type") == "function_call" {
			ids = append(ids, payloadField(t, l, "call_id"))
			args = append(args, payloadField(t, l, "arguments"))
		}
	}
	loss := lossCount(t, rollout.Losses, "repeated_tool_ids")
	if rollout.Carried.ToolCalls != 2 || len(ids) != 2 || ids[0] != "toolu_shared" || ids[1] != "toolu_shared" ||
		strings.Join(args, "\n") != "{\"command\":\"ls\"}\n{\"command\":\"pwd\"}" ||
		loss.Disposition != DispositionCarriedWithCaveat || loss.Count != 1 {
		t.Errorf("repeated tool ids mismatch: ids=%v args=%v loss=%+v", ids, args, loss)
	}
}

func TestCodexRolloutDoesNotReportOmittedResultsAsCarried(t *testing.T) {
	omitted := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Read: /x]", ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_gone", Status: "errored", ContentRaw: "the orphan's recorded text", PersistedOutputUnresolved: true}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_1", Status: "errored", PersistedOutputUnresolved: true}}},
	)
	rollout := convertCodexForTest(t, omitted)
	if rollout.Carried.ToolResults != 0 ||
		lossCount(t, rollout.Losses, "unpaired_tool_results").Count != 1 ||
		lossCount(t, rollout.Losses, "empty_tool_results").Count != 1 ||
		lossCount(t, rollout.Losses, "unresolved_tool_outputs").Count != 0 ||
		lossCount(t, rollout.Losses, "tool_result_outcomes").Count != 0 ||
		strings.Contains(string(rollout.Data), "the orphan's recorded text") {
		t.Errorf("omitted results misreported")
	}

	written := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Read: /x]", ToolCalls: []ToolCall{
			{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/x"}`},
			{ToolUseID: "toolu_2", Name: "Read", InputJSON: `{"file_path":"/y"}`},
		}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{
			{ToolUseID: "toolu_1", Status: "errored", ContentRaw: `"Error: missing"`},
			{ToolUseID: "toolu_2", ContentRaw: "placeholder for a side file", PersistedOutputUnresolved: true},
		}},
	)
	rollout = convertCodexForTest(t, written)
	if rollout.Carried.ToolResults != 2 ||
		lossCount(t, rollout.Losses, "unresolved_tool_outputs").Count != 1 ||
		lossCount(t, rollout.Losses, "tool_result_outcomes").Count != 1 {
		t.Errorf("written results misreported")
	}
}

func TestCodexRolloutCarriesAToolRoleMessageOnlyThroughItsResult(t *testing.T) {
	paired := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Read: /x]", ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleTool), Content: "the tool's own output", ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the tool's own output"}}},
	)
	rollout := convertCodexForTest(t, paired)
	if rollout.Carried.ToolResults != 1 || rollout.Carried.Messages != 1 || rollout.Carried.AssistantMessages != 0 ||
		lossCount(t, rollout.Losses, "tool_role_messages").Count != 1 ||
		strings.Count(string(rollout.Data), "the tool's own output") != 1 {
		t.Errorf("paired tool-role mismatch: carried=%+v", rollout.Carried)
	}
	for _, l := range decodeRollout(t, rollout.Data) {
		if strings.Contains(string(l.Payload), "the tool's own output") && payloadField(t, l, "type") != codexItemFunctionOutput {
			t.Errorf("tool output leaked into %s", l.Type)
		}
	}

	orphan := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleTool), Content: "ORPHAN-TOOL-OUTPUT", ToolResults: []ToolResult{{ToolUseID: "toolu_missing", ContentRaw: "ORPHAN-TOOL-OUTPUT"}}},
	)
	rollout = convertCodexForTest(t, orphan)
	if strings.Contains(string(rollout.Data), "ORPHAN-TOOL-OUTPUT") ||
		lossCount(t, rollout.Losses, "unpaired_tool_results").Count != 1 ||
		lossCount(t, rollout.Losses, "tool_role_messages").Count != 1 {
		t.Errorf("orphan tool-role mismatch")
	}
}

func TestCodexRolloutPairsAnIdLessResultWithItsCall(t *testing.T) {
	pairable := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[Read: /x]", ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "content of /x"}}},
	))
	var callID, resultID string
	for _, l := range decodeRollout(t, pairable.Data) {
		switch payloadField(t, l, "type") {
		case codexItemFunctionCall:
			callID = payloadField(t, l, "call_id")
		case codexItemFunctionOutput:
			resultID = payloadField(t, l, "call_id")
		}
	}
	if pairable.Carried.ToolCalls != 1 || pairable.Carried.ToolResults != 1 ||
		lossCount(t, pairable.Losses, "generated_call_ids").Count != 2 || callID == "" || callID != resultID {
		t.Errorf("pairable id-less failed: call=%q res=%q", callID, resultID)
	}

	// Ambiguous / unpairable shapes: 2 calls, 3 calls, 2 calls across ordinal-0 messages, no calls, foreign call.
	for _, tc := range []struct {
		name          string
		msgs          []Message
		wantGenIDs    int
		wantCalls     int
		absent        string
		distinctCalls bool
	}{
		{
			"two id-less calls",
			[]Message{
				{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
				{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"file_path":"/x"}`}, {Name: "Read", InputJSON: `{"file_path":"/y"}`}}},
				{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "content of one of them"}}},
			},
			2, 2, "", false,
		},
		{
			"three id-less calls",
			[]Message{
				{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
				{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"file_path":"/x"}`}, {Name: "Read", InputJSON: `{"file_path":"/y"}`}, {Name: "Read", InputJSON: `{"file_path":"/z"}`}}},
				{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "content of one of the three"}}},
			},
			3, 3, "", false,
		},
		{
			"two ordinal-0 messages",
			[]Message{
				{Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
				{Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{Name: "Read", InputJSON: `{"file_path":"/y"}`}}},
				{Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "content of one of them"}}},
			},
			2, 2, "", true,
		},
		{
			"no outstanding call",
			[]Message{
				{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
				{Ordinal: 1, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "NO-CALL-TO-PAIR-WITH"}}},
			},
			0, 0, "NO-CALL-TO-PAIR-WITH", false,
		},
		{
			"foreign call id",
			[]Message{
				{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
				{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_written", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
				{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_not_written", ContentRaw: "THE WORDS OF A RESULT WHOSE CALL IS NOT HERE"}}},
			},
			0, 1, "THE WORDS OF A RESULT WHOSE CALL IS NOT HERE", false,
		},
	} {
		rollout := convertCodexForTest(t, testConversation(tc.msgs...))
		if rollout.Carried.ToolCalls != tc.wantCalls || rollout.Carried.ToolResults != 0 ||
			lossCount(t, rollout.Losses, "unpaired_tool_results").Count != 1 ||
			lossCount(t, rollout.Losses, "generated_call_ids").Count != tc.wantGenIDs ||
			len(rolloutOutputs(t, rollout.Data)) != 0 {
			t.Errorf("%s: carried=%+v", tc.name, rollout.Carried)
		}
		if tc.absent != "" && strings.Contains(string(rollout.Data), tc.absent) {
			t.Errorf("%s: %q leaked", tc.name, tc.absent)
		}
		if tc.distinctCalls {
			var ids []string
			for _, l := range decodeRollout(t, rollout.Data) {
				if payloadField(t, l, "type") == codexItemFunctionCall {
					ids = append(ids, payloadField(t, l, "call_id"))
				}
			}
			if len(ids) != 2 || ids[0] == ids[1] {
				t.Errorf("%s: call ids %v not distinct", tc.name, ids)
			}
		}
	}

	afterExplicit := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{
			{ToolUseID: "toolu_a", Name: "Read", InputJSON: `{"file_path":"/x"}`},
			{ToolUseID: "toolu_b", Name: "Read", InputJSON: `{"file_path":"/y"}`},
		}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_a", ContentRaw: "content of /x"}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "content of the one that is left"}}},
	))
	outs := rolloutOutputs(t, afterExplicit.Data)
	if afterExplicit.Carried.ToolResults != 2 || lossCount(t, afterExplicit.Losses, "unpaired_tool_results").Count != 0 ||
		len(outs) != 2 || outs[1] != [2]string{"toolu_b", "content of the one that is left"} {
		t.Errorf("afterExplicit failed: outs=%v", outs)
	}
}

func TestCodexRolloutDecodesEncodedContentExactlyOnce(t *testing.T) {
	rollout := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{
			{ToolUseID: "toolu_1", Name: "Bash", InputJSON: `{"command":"x"}`},
			{ToolUseID: "toolu_2", Name: "Bash", InputJSON: `{"command":"y"}`},
		}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{
			{ToolUseID: "toolu_1", ContentRaw: `"a quoted \"output\""`},
			{ToolUseID: "toolu_2", ContentRaw: `"alpha"`, ContentDecoded: true},
		}},
	))
	outputs := map[string]string{}
	for _, pair := range rolloutOutputs(t, rollout.Data) {
		outputs[pair[0]] = pair[1]
	}
	if outputs["toolu_1"] != `a quoted "output"` || outputs["toolu_2"] != `"alpha"` || rollout.Carried.ToolResults != 2 {
		t.Errorf("outputs = %v", outputs)
	}
}

func TestCodexRolloutReportsToolResultBlocksTheTargetCannotCarry(t *testing.T) {
	rollout := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{
			{ToolUseID: "toolu_1", Name: "Bash", InputJSON: `{"command":"x"}`},
			{ToolUseID: "toolu_2", Name: "Bash", InputJSON: `{"command":"y"}`},
			{ToolUseID: "toolu_3", Name: "Bash", InputJSON: `{"command":"z"}`},
		}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{
			{ToolUseID: "toolu_1", ContentRaw: `[{"type":"text","text":"the text","cache_control":{"type":"ephemeral"}},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"QUFB"}}]`},
			{ToolUseID: "toolu_2", ContentRaw: `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"QUFB"}}]`},
			{ToolUseID: "toolu_3", ContentRaw: `[{"type":"text","text":"just text","cache_control":{"type":"ephemeral"}}]`},
		}},
	))
	outputs := map[string]string{}
	for _, pair := range rolloutOutputs(t, rollout.Data) {
		outputs[pair[0]] = pair[1]
	}
	if outputs["toolu_1"] != "the text" || outputs["toolu_3"] != "just text" || outputs["toolu_2"] != "" ||
		lossCount(t, rollout.Losses, "unrepresentable_result_blocks").Count != 2 ||
		lossCount(t, rollout.Losses, "empty_tool_results").Count != 1 ||
		strings.Contains(string(rollout.Data), "QUFB") {
		t.Errorf("blocks mismatch: outputs=%v", outputs)
	}
}

func TestCodexRolloutWritesAnArchiveSummaryOnlyForACallWithoutResults(t *testing.T) {
	rollout := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "[a batch of calls]",
			ToolCalls: []ToolCall{
				{ToolUseID: "toolu_1", Name: "Bash", InputJSON: `{"command":"ls"}`, ResultContent: "the recorded output", ResultContentSize: 19},
				{ToolUseID: "toolu_2", Name: "Task", InputJSON: `{"prompt":"x"}`, ResultContent: "agent-1:\nfirst\n\nagent-2:\nsecond", ResultContentSize: len("agent-1:\nfirst\n\nagent-2:\nsecond")},
				{ToolUseID: "toolu_3", Name: "Bash", InputJSON: `{"command":"du"}`, ResultContent: "summary-only outcome", ResultContentSize: 20},
			},
			ToolResults: []ToolResult{
				{ToolUseID: "toolu_1", ContentRaw: "the recorded output", ContentDecoded: true},
				{ToolUseID: "toolu_2", ContentRaw: "first", ContentDecoded: true},
				{ToolUseID: "toolu_2", ContentRaw: "second", ContentDecoded: true},
			}},
	))
	var got []string
	for _, pair := range rolloutOutputs(t, rollout.Data) {
		got = append(got, pair[0]+": "+pair[1])
	}
	want := []string{"toolu_1: the recorded output", "toolu_2: first", "toolu_2: second", "toolu_3: summary-only outcome"}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, " | ") != strings.Join(want, " | ") || rollout.Carried.ToolResults != 4 {
		t.Errorf("outputs = %q (carried=%d), want %q", got, rollout.Carried.ToolResults, want)
	}
}

func TestCodexRolloutCountsTheSubagentSessionLinkItsLogDoesNotHold(t *testing.T) {
	const childSession = "codex:019c9c96-6ee7-77c0-ba4c-380f844289d5"
	rollout := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "run a child agent", Dialogue: "run a child agent", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "spawning a child", Dialogue: "spawning a child", DialogueProjected: true,
			ToolCalls: []ToolCall{
				{ToolUseID: "call_spawn", Name: "spawn_agent", InputJSON: `{"agent_type":"awaiter"}`, SubagentSessionID: childSession},
				{ToolUseID: "call_wait", Name: "wait", InputJSON: `{"ids":["019c9c96"]}`},
			}},
	))
	loss := lossCount(t, rollout.Losses, "subagent_session_links")
	data := string(rollout.Data)
	if loss.Count != 1 || loss.Disposition != DispositionOmitted || !strings.Contains(loss.Detail, "child session") ||
		!strings.Contains(data, `"call_id":"call_spawn"`) || !strings.Contains(data, `"name":"spawn_agent"`) ||
		!strings.Contains(data, `"call_id":"call_wait"`) || strings.Contains(data, "019c9c96-6ee7-77c0-ba4c-380f844289d5") ||
		rollout.Carried.ToolCalls != 2 {
		t.Errorf("subagent link check failed: loss=%+v carried=%+v", loss, rollout.Carried)
	}
}

func TestCodexRolloutCountsTheResultRecordInstantsItDoesNotWrite(t *testing.T) {
	at := time.Date(2026, 5, 5, 9, 15, 5, 0, time.UTC)
	late := at.Add(time.Second)
	same := time.Date(2026, 5, 5, 9, 15, 7, 0, time.UTC)
	rollout := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "run it", Dialogue: "run it", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "calling", Dialogue: "calling", DialogueProjected: true, Timestamp: at,
			ToolCalls: []ToolCall{
				{ToolUseID: "call_late", Name: "shell", InputJSON: `{"command":"ls"}`},
				{ToolUseID: "call_none", Name: "shell", InputJSON: `{"command":"pwd"}`},
				{ToolUseID: "call_same", Name: "shell", InputJSON: `{"command":"date"}`},
			}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), Timestamp: same, ToolResults: []ToolResult{
			{ToolUseID: "call_late", ContentRaw: "late output", ContentDecoded: true, Timestamp: late, Source: "wait_output"},
			{ToolUseID: "call_none", ContentRaw: "no instant", ContentDecoded: true},
			{ToolUseID: "call_same", ContentRaw: "own record", ContentDecoded: true, Timestamp: same},
		}},
	))
	omitted := lossCount(t, rollout.Losses, "result_record_instants")
	fallbacks := lossCount(t, rollout.Losses, "result_completion_fallbacks")
	sources := lossCount(t, rollout.Losses, "tool_result_sources")
	data := string(rollout.Data)
	if omitted.Count != 1 || omitted.Disposition != DispositionOmitted || !strings.Contains(omitted.Detail, "result's own recorded instant") ||
		fallbacks.Count != 1 || fallbacks.Disposition != DispositionCarriedWithCaveat ||
		sources.Count != 1 || sources.Disposition != DispositionOmitted ||
		!strings.Contains(data, "late output") || strings.Contains(data, late.Format(time.RFC3339Nano)) ||
		lossCount(t, rollout.Losses, "substituted_record_instants").Count != 0 {
		t.Errorf("result instants mismatch: omitted=%+v fallbacks=%+v sources=%+v", omitted, fallbacks, sources)
	}
}

func TestCodexRolloutRetiresACallWhenItsResultIsOmitted(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result ToolResult
		loss   string
		blocks int
	}{
		{"no text at all", ToolResult{ToolUseID: "toolu_a"}, "empty_tool_results", 0},
		{"whitespace only", ToolResult{ToolUseID: "toolu_a", ContentRaw: "  \n  "}, "whitespace_only_tool_results", 0},
		{"an image block only", ToolResult{ToolUseID: "toolu_a", ContentRaw: `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}]`}, "empty_tool_results", 1},
	} {
		rollout := convertCodexForTest(t, testConversation(
			Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
			Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
			Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{tc.result}},
			Message{Ordinal: 3, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "A LATER RESULT WITH NO ID"}}},
		))
		if rollout.Carried.ToolResults != 0 || lossCount(t, rollout.Losses, tc.loss).Count != 1 ||
			lossCount(t, rollout.Losses, "unrepresentable_result_blocks").Count != tc.blocks ||
			lossCount(t, rollout.Losses, "unpaired_tool_results").Count != 1 ||
			strings.Contains(string(rollout.Data), "A LATER RESULT WITH NO ID") {
			t.Errorf("(%s) retirement failed", tc.name)
		}
	}

	for _, results := range [][]ToolResult{
		{{ToolUseID: "toolu_a", ContentRaw: "the recorded output"}, {ToolUseID: "toolu_a"}},
		{{ToolUseID: "toolu_a"}, {ToolUseID: "toolu_a", ContentRaw: "the recorded output"}},
	} {
		rollout := convertCodexForTest(t, testConversation(
			Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
			Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
			Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: results},
		))
		outs := rolloutOutputs(t, rollout.Data)
		if rollout.Carried.ToolResults != 1 || lossCount(t, rollout.Losses, "empty_tool_results").Count != 1 ||
			lossCount(t, rollout.Losses, "unpaired_tool_results").Count != 0 ||
			len(outs) != 1 || outs[0] != [2]string{"toolu_a", "the recorded output"} {
			t.Errorf("two-results order failed: outs=%v", outs)
		}
	}

	twoCalls := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{
			{ToolUseID: "toolu_a", Name: "Read", InputJSON: `{"file_path":"/x"}`},
			{ToolUseID: "toolu_b", Name: "Read", InputJSON: `{"file_path":"/y"}`},
		}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ToolUseID: "toolu_a"}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "the answer to the one that is left"}}},
	))
	outs := rolloutOutputs(t, twoCalls.Data)
	if twoCalls.Carried.ToolResults != 1 || lossCount(t, twoCalls.Losses, "unpaired_tool_results").Count != 0 ||
		len(outs) != 1 || outs[0] != [2]string{"toolu_b", "the answer to the one that is left"} {
		t.Errorf("twoCalls retirement failed: outs=%v", outs)
	}
}

func TestCodexRolloutCountsAnInferredResultPairingOnlyWhenItIsWritten(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result ToolResult
		loss   string
		blocks int
	}{
		{"no text at all", ToolResult{Status: "errored", PersistedOutputUnresolved: true}, "empty_tool_results", 0},
		{"whitespace only", ToolResult{ContentRaw: "  \n  "}, "whitespace_only_tool_results", 0},
		{"an image block only", ToolResult{ContentRaw: `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}]`}, "empty_tool_results", 1},
	} {
		rollout := convertCodexForTest(t, testConversation(
			Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
			Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
			Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{tc.result}},
		))
		if rollout.Carried.ToolResults != 0 || lossCount(t, rollout.Losses, tc.loss).Count != 1 ||
			lossCount(t, rollout.Losses, "unrepresentable_result_blocks").Count != tc.blocks {
			t.Errorf("(%s) counts mismatch", tc.name)
		}
		for _, cat := range []string{"generated_call_ids", "unresolved_tool_outputs", "tool_result_outcomes"} {
			if l := lossCount(t, rollout.Losses, cat); l.Count != 0 || l.Disposition != DispositionCarriedWithCaveat {
				t.Errorf("(%s) %s = %+v", tc.name, cat, l)
			}
		}
		for _, item := range rollout.Items {
			if item.Kind == ItemToolResult {
				t.Errorf("(%s) unexpected ItemToolResult", tc.name)
			}
		}
	}

	written := convertCodexForTest(t, testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask"},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/x"}`}}},
		Message{Ordinal: 2, Role: string(parser.RoleUser), ToolResults: []ToolResult{{ContentRaw: "content of /x"}}},
	))
	outs := rolloutOutputs(t, written.Data)
	if written.Carried.ToolResults != 1 || lossCount(t, written.Losses, "generated_call_ids").Count != 1 ||
		len(outs) != 1 || outs[0] != [2]string{"toolu_1", "content of /x"} {
		t.Errorf("written inferred pairing failed: outs=%v", outs)
	}
}
