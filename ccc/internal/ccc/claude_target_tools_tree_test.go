package ccc

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestClaudeWriterHoldsOnlyObjectToolInputs(t *testing.T) {
	conv := testConversation(Message{Ordinal: 0, Role: "assistant", Content: "calling", ToolCalls: []ToolCall{
		{ToolUseID: "toolu_object", Name: "shell", InputJSON: `{"command":  "ls"}`},
		{ToolUseID: "toolu_array", Name: "shell", InputJSON: `[1,2]`},
		{ToolUseID: "toolu_number", Name: "shell", InputJSON: `42`},
		{ToolUseID: "toolu_string", Name: "shell", InputJSON: `"ls"`},
		{ToolUseID: "toolu_null", Name: "shell", InputJSON: `null`},
		{ToolUseID: "toolu_absent", Name: "shell", InputJSON: "  "},
		{ToolUseID: "toolu_unparsed", Name: "shell", InputJSON: `{"command":`},
	}})
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if got := lossCount(t, transcript.Losses, "empty_tool_inputs").Count; got != 6 {
		t.Errorf("empty_tool_inputs = %d, want 6", got)
	}
	inputs := map[string]map[string]any{}
	for _, rec := range decodeTranscript(t, transcript) {
		for _, b := range recordBlocks(rec) {
			if b["type"] != claudeBlockToolUse {
				continue
			}
			id, _ := b["id"].(string)
			in, ok := b["input"].(map[string]any)
			if !ok {
				t.Errorf("call %s non-object input %#v", id, b["input"])
				continue
			}
			inputs[id] = in
		}
	}
	if len(inputs) != 7 || inputs["toolu_object"]["command"] != "ls" {
		t.Fatalf("inputs = %v", inputs)
	}
	for _, id := range []string{"toolu_array", "toolu_number", "toolu_string", "toolu_null", "toolu_absent", "toolu_unparsed"} {
		if len(inputs[id]) != 0 {
			t.Errorf("call %s input = %v, want empty object", id, inputs[id])
		}
	}
	for _, item := range transcript.Items {
		if item.Kind != ItemToolCall {
			continue
		}
		want := "{}"
		if item.CallID == "toolu_object" {
			want = `{"command":"ls"}`
		}
		if item.InputJSON != want {
			t.Errorf("item %s input = %s, want %s", item.CallID, item.InputJSON, want)
		}
	}
}

func TestClaudeWriterWritesAnArchiveSummaryOnlyForACallWithoutResults(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "Ask", Dialogue: "Ask", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", Content: "[a batch of calls]",
			ToolCalls: []ToolCall{
				{ToolUseID: "toolu_1", Name: "Bash", InputJSON: `{"command":"ls"}`, ResultContent: "the recorded output", ResultContentSize: 19},
				{ToolUseID: "toolu_2", Name: "Task", InputJSON: `{"prompt":"x"}`, ResultContent: "agent-1:\nfirst\n\nagent-2:\nsecond", ResultContentSize: 32},
				{ToolUseID: "toolu_3", Name: "Bash", InputJSON: `{"command":"du"}`, ResultContent: "summary-only outcome", ResultContentSize: 20},
			},
			ToolResults: []ToolResult{
				{ToolUseID: "toolu_1", ContentRaw: "the recorded output", ContentDecoded: true},
				{ToolUseID: "toolu_2", ContentRaw: "first", ContentDecoded: true},
				{ToolUseID: "toolu_2", ContentRaw: "second", ContentDecoded: true},
			}},
	)
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	var outputs []string
	for _, rec := range decodeTranscript(t, transcript) {
		for _, b := range recordBlocks(rec) {
			if b["type"] == claudeBlockToolResult {
				id, _ := b["tool_use_id"].(string)
				content, _ := b["content"].(string)
				outputs = append(outputs, id+": "+content)
			}
		}
	}
	want := []string{"toolu_1: the recorded output", "toolu_2: first", "toolu_2: second", "toolu_3: summary-only outcome"}
	sort.Strings(outputs)
	if strings.Join(outputs, " | ") != strings.Join(want, " | ") ||
		transcript.Carried.ToolResults != 4 || lossCount(t, transcript.Losses, "empty_tool_results").Count != 0 {
		t.Fatalf("outputs=%v carried=%d", outputs, transcript.Carried.ToolResults)
	}
	home := t.TempDir()
	if _, _, err := InstallClaudeTranscript(transcript, home); err != nil {
		t.Fatalf("install: %v", err)
	}
	ver, err := VerifyClaudeTranscriptStructure(context.Background(), filepath.Join(home, claudeProjectsSubdir), transcript, fixtureConfig(t))
	if err != nil || ver.State != VerificationStateVerified || ver.ReadBack.ToolResults != 4 {
		t.Fatalf("verify err=%v ver=%+v", err, ver)
	}
}

func TestClaudeWriterPairsAnIdlessResultOnlyWithSoleOutstandingCall(t *testing.T) {
	paired := testConversation(
		Message{Ordinal: 0, Role: "assistant", Content: "calling", ToolCalls: []ToolCall{{Name: "shell", InputJSON: `{"command":"ls"}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ContentRaw: "output", ContentDecoded: true}}},
	)
	tr, err := ConvertToClaudeTranscript(paired, ClaudeTargetOptions{})
	if err != nil || lossCount(t, tr.Losses, "generated_call_ids").Count != 2 ||
		lossCount(t, tr.Losses, "unpaired_tool_results").Count != 0 || tr.Carried.ToolResults != 1 {
		t.Fatalf("paired err=%v carried=%+v", err, tr.Carried)
	}

	ambiguous := testConversation(
		Message{Ordinal: 0, Role: "assistant", Content: "calling twice", ToolCalls: []ToolCall{{Name: "shell", InputJSON: `{}`}, {Name: "shell", InputJSON: `{}`}}},
		Message{Ordinal: 1, Role: "user", ToolResults: []ToolResult{{ContentRaw: "output", ContentDecoded: true}}},
	)
	tr, err = ConvertToClaudeTranscript(ambiguous, ClaudeTargetOptions{})
	if err != nil || lossCount(t, tr.Losses, "unpaired_tool_results").Count != 1 {
		t.Fatalf("ambiguous err=%v", err)
	}

	crossMsg := testConversation(
		Message{Role: "assistant", Content: "calling once", ToolCalls: []ToolCall{{Name: "shell", InputJSON: `{"command":"first"}`}}},
		Message{Role: "assistant", Content: "calling twice", ToolCalls: []ToolCall{{Name: "shell", InputJSON: `{"command":"second"}`}}},
		Message{Role: "user", ToolResults: []ToolResult{{ContentRaw: "output", ContentDecoded: true}}},
	)
	tr, err = ConvertToClaudeTranscript(crossMsg, ClaudeTargetOptions{})
	if err != nil || lossCount(t, tr.Losses, "unpaired_tool_results").Count != 1 ||
		lossCount(t, tr.Losses, "generated_call_ids").Count != 2 || tr.Carried.ToolResults != 0 {
		t.Fatalf("crossMsg err=%v carried=%+v", err, tr.Carried)
	}
	var ids []string
	for _, rec := range decodeTranscript(t, tr) {
		for _, b := range recordBlocks(rec) {
			if b["type"] == claudeBlockToolUse {
				id, _ := b["id"].(string)
				ids = append(ids, id)
			}
		}
	}
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Errorf("ids = %v, want 2 distinct", ids)
	}
}

func TestClaudeWriterCountsADiscardedSubagentSessionLink(t *testing.T) {
	const childSession = "codex:019c9c96-6ee7-77c0-ba4c-380f844289d5"
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "run a child agent", Dialogue: "run a child agent", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", Content: "spawning a child", Dialogue: "spawning a child", DialogueProjected: true,
			ToolCalls: []ToolCall{
				{ToolUseID: "call_spawn", Name: "spawn_agent", InputJSON: `{"agent_type":"awaiter"}`, SubagentSessionID: childSession},
				{ToolUseID: "call_spawn", Name: "spawn_agent", InputJSON: `{"agent_type":"awaiter"}`, SubagentSessionID: childSession},
				{ToolUseID: "call_wait", Name: "wait", InputJSON: `{"ids":["019c9c96"]}`},
			}},
	)
	tr, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if loss := lossCount(t, tr.Losses, "subagent_session_links"); loss.Count != 1 || loss.Disposition != DispositionOmitted || !strings.Contains(loss.Detail, "child session") {
		t.Errorf("subagent_session_links = %+v", loss)
	}
	if lossCount(t, tr.Losses, "coalesced_tool_call_projections").Count != 1 || tr.Carried.ToolCalls != 2 {
		t.Errorf("coalesced/carried mismatch: carried=%+v", tr.Carried)
	}
	installed := string(tr.Data)
	if !strings.Contains(installed, `"id":"call_spawn"`) || !strings.Contains(installed, `"name":"spawn_agent"`) ||
		!strings.Contains(installed, `"id":"call_wait"`) || strings.Contains(installed, "019c9c96-6ee7-77c0-ba4c-380f844289d5") {
		t.Errorf("unexpected transcript:\n%s", installed)
	}
}

func TestClaudeWriterCountsTheResultRecordInstantsItsBlocksCannotState(t *testing.T) {
	at := time.Date(2026, 5, 5, 9, 15, 5, 0, time.UTC)
	late := at.Add(time.Second)
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "run it", Dialogue: "run it", DialogueProjected: true, Timestamp: at},
		Message{Ordinal: 1, Role: "assistant", Content: "calling", Dialogue: "calling", DialogueProjected: true, Timestamp: at,
			ToolCalls: []ToolCall{
				{ToolUseID: "call_late", Name: "shell", InputJSON: `{"command":"ls"}`},
				{ToolUseID: "call_none", Name: "shell", InputJSON: `{"command":"pwd"}`},
				{ToolUseID: "call_same", Name: "shell", InputJSON: `{"command":"date"}`},
			}},
		Message{Ordinal: 2, Role: "user", Timestamp: late, ToolResults: []ToolResult{
			{ToolUseID: "call_late", ContentRaw: "late output", ContentDecoded: true, Timestamp: at, Source: "wait_output"},
			{ToolUseID: "call_none", ContentRaw: "no instant", ContentDecoded: true},
			{ToolUseID: "call_same", ContentRaw: "own record", ContentDecoded: true, Timestamp: late},
		}},
	)
	tr, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if loss := lossCount(t, tr.Losses, "result_record_instants"); loss.Count != 1 || loss.Disposition != DispositionOmitted || !strings.Contains(loss.Detail, "result's own recorded instant") {
		t.Errorf("result_record_instants = %+v", loss)
	}
	if loss := lossCount(t, tr.Losses, "result_completion_fallbacks"); loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat {
		t.Errorf("result_completion_fallbacks = %+v", loss)
	}
	if loss := lossCount(t, tr.Losses, "tool_result_sources"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
		t.Errorf("tool_result_sources = %+v", loss)
	}
	if loss := lossCount(t, tr.Losses, "substituted_record_instants"); loss.Count != 0 {
		t.Errorf("substituted_record_instants = %+v", loss)
	}
	installed := string(tr.Data)
	if !strings.Contains(installed, "late output") || !strings.Contains(installed, late.Format(time.RFC3339Nano)) {
		t.Errorf("unexpected transcript:\n%s", installed)
	}
}

func TestClaudeTranscriptRefusesASelectedLeafOffTheLine(t *testing.T) {
	base := func(leaf Message) Conversation {
		return piConv("claude",
			Message{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1", Timestamp: piTestTime(0)},
			Message{Ordinal: 1, Role: "assistant", Content: "answer", Dialogue: "answer", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "u1", Timestamp: piTestTime(1)},
			Message{Ordinal: 2, Role: "assistant", Content: "left turn", Dialogue: "left turn", DialogueProjected: true, SourceUUID: "b3", SourceParentUUID: "a2", Timestamp: piTestTime(2)},
			leaf,
		)
	}
	empty := Message{Ordinal: 3, Role: "assistant", SourceUUID: "e4", SourceParentUUID: "u1", Timestamp: piTestTime(3)}
	if _, err := ConvertToClaudeTranscript(base(empty), ClaudeTargetOptions{}); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("err = %v, want ErrUnrepresentableLeaf", err)
	}
	spoken := empty
	spoken.Content, spoken.Dialogue, spoken.DialogueProjected = "the last word", "the last word", true
	if _, err := ConvertToClaudeTranscript(base(spoken), ClaudeTargetOptions{}); err != nil {
		t.Fatalf("representable leaf failed: %v", err)
	}
}

func TestClaudeTranscriptKeepsAFoldedOutcomeOffAnAbandonedBranch(t *testing.T) {
	for _, tc := range []struct {
		name            string
		outcomeAsResult bool
	}{
		{"the outcome as the call's message's own results", true},
		{"the outcome as the call's summary", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := ToolCall{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}
			if !tc.outcomeAsResult {
				call.ResultContent, call.ResultContentSize = `"internal/retry/config.go:41"`, 28
			}
			callMsg := Message{
				Ordinal: 1, Role: "assistant", Content: "running the check", Dialogue: "running the check",
				DialogueProjected: true, SourceUUID: "c2", SourceParentUUID: "u1", Timestamp: piTestTime(1), ToolCalls: []ToolCall{call},
			}
			if tc.outcomeAsResult {
				callMsg.ToolResults = []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28, ContentDecoded: true}}
			}
			conv := testConversation(
				Message{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1", Timestamp: piTestTime(0)},
				callMsg,
				Message{Ordinal: 2, Role: "assistant", Content: "after the branch", Dialogue: "after the branch", DialogueProjected: true, SourceUUID: "d3", SourceParentUUID: "u1", Timestamp: piTestTime(2)},
			)
			conv.Source.Provider = "pi"
			tr, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
			if err != nil {
				t.Fatalf("converting: %v", err)
			}
			records := decodeTranscript(t, tr)
			if got := claudeParentOfText(t, records, "after the branch"); got != claudeRecordUUIDByText(t, records, "start") {
				t.Errorf("parent('after the branch') = %v, want uuid('start')", got)
			}
			if !strings.Contains(string(tr.Data), "internal/retry/config.go:41") ||
				lossCount(t, tr.Losses, "unresolved_source_parents").Count != 0 {
				t.Errorf("abandoned outcome lost or parent miscounted")
			}
		})
	}
}

func TestClaudeTranscriptChainsPastAnOmittedRecordToItsResolvedPlace(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: "assistant", Content: "[grep: maxBackoff]", DialogueProjected: true, SourceUUID: "c2", SourceParentUUID: "u1", Timestamp: piTestTime(1),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "grep", InputJSON: `{"pattern":"maxBackoff"}`}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r3", SourceParentUUID: "c2", Timestamp: piTestTime(2),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"internal/retry/config.go:41"`, ContentSize: 28}}},
		Message{Ordinal: 3, Role: "assistant", SourceUUID: "e4", SourceParentUUID: "c2", Timestamp: piTestTime(3)},
		Message{Ordinal: 4, Role: "assistant", Content: "after the omitted record", Dialogue: "after the omitted record", DialogueProjected: true, SourceUUID: "a5", SourceParentUUID: "e4", Timestamp: piTestTime(4)},
	)
	conv.Source.Provider = "pi"
	tr, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil || lossCount(t, tr.Losses, "empty_assistant_messages").Count != 1 {
		t.Fatalf("converting err=%v", err)
	}
	records := decodeTranscript(t, tr)
	resultUUID := ""
	for _, rec := range records {
		for _, b := range recordBlocks(rec) {
			if b["type"] == "tool_result" && b["tool_use_id"] == "toolu_1" {
				resultUUID, _ = rec["uuid"].(string)
			}
		}
	}
	if resultUUID == "" || claudeParentOfText(t, records, "after the omitted record") != resultUUID ||
		!strings.Contains(string(tr.Data), "internal/retry/config.go:41") ||
		lossCount(t, tr.Losses, "unresolved_source_parents").Count != 1 {
		t.Errorf("omitted-record chaining failed (resultUUID=%q)", resultUUID)
	}
}
