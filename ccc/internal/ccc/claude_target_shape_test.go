package ccc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func decodeTranscript(t *testing.T, transcript ClaudeTranscript) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimRight(string(transcript.Data), "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("non-JSON line: %v\n%s", err, line)
		}
		records = append(records, record)
	}
	return records
}

func messageBlocks(t *testing.T, record map[string]any) []map[string]any {
	t.Helper()
	blocks := recordBlocks(record)
	if blocks == nil {
		t.Fatalf("record has no valid message content: %v", record)
	}
	return blocks
}

func recordBlocks(record map[string]any) []map[string]any {
	message, ok := record["message"].(map[string]any)
	if !ok {
		return nil
	}
	switch content := message["content"].(type) {
	case string:
		return []map[string]any{{"type": "text", "text": content}}
	case []any:
		var blocks []map[string]any
		for _, raw := range content {
			if block, ok := raw.(map[string]any); ok {
				blocks = append(blocks, block)
			}
		}
		return blocks
	default:
		return nil
	}
}

func readFixtureConversation(t *testing.T, ref Ref) Conversation {
	t.Helper()
	conv, err := NewSourceReader(fixtureConfig(t)).Read(context.Background(), ref)
	if err != nil {
		t.Fatalf("reading %s:%s: %v", ref.Provider, ref.ID, err)
	}
	return conv
}

func assistantRecordsByMessageID(t *testing.T, records []map[string]any) map[string][]map[string]any {
	t.Helper()
	grouped := map[string][]map[string]any{}
	for _, record := range records {
		if record["type"] != claudeTypeAssistant {
			continue
		}
		msg, _ := record["message"].(map[string]any)
		id, _ := msg["id"].(string)
		if id == "" {
			t.Fatalf("assistant record missing message id: %v", record)
		}
		grouped[id] = append(grouped[id], record)
	}
	return grouped
}

func assistantMessageIDWithText(t *testing.T, records []map[string]any, want string) string {
	t.Helper()
	for _, record := range records {
		if record["type"] != claudeTypeAssistant {
			continue
		}
		for _, block := range messageBlocks(t, record) {
			if block["type"] == claudeBlockText && block["text"] == want {
				id, _ := record["message"].(map[string]any)["id"].(string)
				return id
			}
		}
	}
	t.Fatalf("no assistant record holds text %q", want)
	return ""
}

func claudeRecordUUIDByText(t *testing.T, records []map[string]any, text string) string {
	t.Helper()
	for _, rec := range records {
		for _, b := range recordBlocks(rec) {
			if b["type"] == "text" && b["text"] == text {
				id, _ := rec["uuid"].(string)
				return id
			}
		}
	}
	t.Fatalf("no Claude record carries text %q", text)
	return ""
}

func claudeParentOfText(t *testing.T, records []map[string]any, text string) any {
	t.Helper()
	id := claudeRecordUUIDByText(t, records, text)
	for _, rec := range records {
		if rec["uuid"] == id {
			return rec["parentUuid"]
		}
	}
	t.Fatalf("no record carries uuid %q", id)
	return nil
}

func TestClaudeProjectDirSpelling(t *testing.T) {
	for _, tc := range []struct{ cwd, want string }{
		{"/Users/alice/code/my-app", "-Users-alice-code-my-app"},
		{"/tmp/probe3/WS.Upper Case_1+plus", "-tmp-probe3-WS-Upper-Case-1-plus"},
		{"/home/user/project", "-home-user-project"},
		{"C:\\Users\\alice\\project", "C--Users-alice-project"},
		{"/tmp/café-app", "-tmp-caf--app"},
		{"relative/dir", "relative-dir"},
	} {
		if got := ClaudeProjectDir(tc.cwd); got != tc.want {
			t.Errorf("ClaudeProjectDir(%q) = %q, want %q", tc.cwd, got, tc.want)
		}
	}
}

func TestConvertToClaudeTranscriptWritesTheMeasuredShape(t *testing.T) {
	conv := readFixtureConversation(t, codexFixtureRef)
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{
		SessionID: "8f1a1d2c-0000-4000-8000-000000000001",
		Now:       time.Date(2026, 5, 4, 9, 15, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	records := decodeTranscript(t, transcript)
	if len(records) == 0 || transcript.FileName != transcript.SessionID+".jsonl" ||
		transcript.Directory != ClaudeProjectDir(conv.Source.Cwd) {
		t.Fatalf("transcript metadata invalid: %+v", transcript)
	}

	previous, lastTime := "", time.Time{}
	for i, rec := range records {
		if rec["sessionId"] != transcript.SessionID || rec["version"] != ClaudeFormatVersion || rec["cwd"] != conv.Source.Cwd {
			t.Errorf("record %d envelope mismatch: %v", i, rec)
		}
		uuid, _ := rec["uuid"].(string)
		if uuid == "" {
			t.Fatalf("record %d missing uuid", i)
		}
		if i == 0 {
			if parent, ok := rec["parentUuid"]; ok && parent != nil {
				t.Errorf("first record parentUuid = %v, want nil", parent)
			}
		} else if got, _ := rec["parentUuid"].(string); got != previous {
			t.Errorf("record %d parentUuid = %v, want %q", i, rec["parentUuid"], previous)
		}
		previous = uuid
		parsed, err := time.Parse(time.RFC3339, rec["timestamp"].(string))
		if err != nil || parsed.Before(lastTime) {
			t.Fatalf("record %d timestamp = %v (err=%v, prev=%s)", i, rec["timestamp"], err, lastTime)
		}
		lastTime = parsed
	}

	var boundarySeen, summarySeen bool
	var callID, callMessageID, resultID string
	for i, rec := range records {
		if rec["type"] == claudeTypeSystem && rec["subtype"] == claudeSubtypeCompactBoundary {
			boundarySeen = true
			if next := records[i+1]; next["type"] != claudeTypeUser || next["isCompactSummary"] != true {
				t.Errorf("record after boundary = %v", next)
			}
		}
		if rec["isCompactSummary"] == true {
			summarySeen = true
			if blocks := messageBlocks(t, rec); len(blocks) != 1 || blocks[0]["type"] != claudeBlockText || blocks[0]["text"] == "" {
				t.Errorf("summary blocks = %v", blocks)
			}
		}
		for _, block := range recordBlocks(rec) {
			switch block["type"] {
			case claudeBlockToolUse:
				callID, _ = block["id"].(string)
				callMessageID, _ = rec["message"].(map[string]any)["id"].(string)
				if input, ok := block["input"].(map[string]any); block["name"] != "shell" || !ok || input["command"] == nil || rec["type"] != claudeTypeAssistant {
					t.Errorf("tool_use block/record mismatch: %v", rec)
				}
			case claudeBlockToolResult:
				resultID, _ = block["tool_use_id"].(string)
				if content, _ := block["content"].(string); content == "" || rec["type"] != claudeTypeUser {
					t.Errorf("tool_result block/record mismatch: %v", rec)
				}
			}
		}
	}
	if !boundarySeen || !summarySeen || callID == "" || resultID != callID {
		t.Errorf("boundary=%v summary=%v callID=%q resultID=%q", boundarySeen, summarySeen, callID, resultID)
	}

	grouped := assistantRecordsByMessageID(t, records)
	textMsgID := assistantMessageIDWithText(t, records, "It is set in internal/retry/config.go.")
	lastMsgID := assistantMessageIDWithText(t, records, "Four attempts, in internal/retry/policy.go.")
	if len(grouped[textMsgID]) != 1 || len(grouped[callMessageID]) != 1 || lastMsgID == textMsgID || lastMsgID == callMessageID {
		t.Errorf("assistant message id grouping mismatch: text=%q call=%q last=%q", textMsgID, callMessageID, lastMsgID)
	}
}

func TestClaudeWriterReportsEveryCategoryAndOmitsTheOthers(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "Where is the retry cap configured?", Dialogue: "Where is the retry cap configured?", DialogueProjected: true, Timestamp: time.Unix(1000, 0)},
		Message{Ordinal: 1, Role: "assistant", Content: "At the top of config.go. [Read: /x]", Dialogue: "At the top of config.go.", DialogueProjected: true, Thinking: "let me look", Model: "gpt-5.6-luna", Timestamp: time.Unix(1001, 0),
			ToolCalls: []ToolCall{
				{ToolUseID: "toolu_a", Name: "shell", InputJSON: `{"command":  "grep -rn cap internal/retry"}`},
				{ToolUseID: "toolu_b", Name: "shell", InputJSON: `{"command":"cat /dev/null"}`},
			}},
		Message{Ordinal: 2, Role: "user", Timestamp: time.Unix(1002, 0), ToolResults: []ToolResult{
			{ToolUseID: "toolu_a", ContentRaw: "config.go:41: cap = 30", ContentDecoded: true, Status: "errored"},
			{ToolUseID: "toolu_missing", ContentRaw: "nowhere", ContentDecoded: true},
			{ToolUseID: "toolu_b", ContentRaw: "   \n  ", ContentDecoded: true},
		}},
		Message{Ordinal: 3, Role: "assistant", Content: "Four attempts.", DialogueProjected: true, IsSidechain: true, Timestamp: time.Unix(1003, 0)},
		Message{Ordinal: 4, Role: "system", Content: "provider notice", IsSystem: true, Timestamp: time.Unix(1004, 0)},
		Message{Ordinal: 5, Role: "tool", Content: "raw tool output", Timestamp: time.Unix(1005, 0)},
		Message{Ordinal: 6, Role: "user", Content: "   ", Dialogue: "   ", DialogueProjected: true, Timestamp: time.Unix(1006, 0)},
		Message{Ordinal: 7, Role: "assistant", Content: "It is set in policy.go.", Dialogue: "It is set in policy.go.", DialogueProjected: true, Timestamp: time.Unix(1007, 0)},
		Message{Ordinal: 8, Role: "assistant", Content: "Compacted summary", IsCompactBoundary: true, Timestamp: time.Unix(1008, 0)},
	)
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	for _, cat := range []string{
		"reasoning_text", "sidechain_messages", "system_records", "tool_role_messages",
		"unclassified_role_messages", "empty_user_messages", "empty_assistant_messages",
		"non_dialogue_content", "whitespace_only_dialogue", "unpaired_tool_results",
		"empty_tool_results", "whitespace_only_tool_results", "unrepresentable_result_blocks",
		"unresolved_tool_outputs", "tool_result_statuses", "empty_tool_inputs",
		"generated_call_ids", "coalesced_tool_call_projections", "subagent_session_links",
		"tool_result_sources", "result_completion_fallbacks", "result_record_instants",
		"substituted_record_instants", "tool_name_vocabulary", "message_model_attribution",
		"unresolved_source_parents", "pre_compaction_history", "empty_compaction_summary",
		"malformed_source_lines", "summary_transcript", "source_needs_retry",
		"unresolved_dialogue", "unprojected_dialogue",
	} {
		lossCount(t, transcript.Losses, cat)
	}
	for cat, want := range map[string]int{
		"reasoning_text": 1, "sidechain_messages": 1, "system_records": 1, "tool_role_messages": 1,
		"whitespace_only_dialogue": 1, "unpaired_tool_results": 1, "whitespace_only_tool_results": 1,
		"message_model_attribution": 1, "tool_name_vocabulary": 1, "subagent_session_links": 0,
		"result_completion_fallbacks": 1, "result_record_instants": 0, "substituted_record_instants": 0,
		"unresolved_source_parents": 0, "pre_compaction_history": 3, "empty_user_messages": 0,
		"summary_transcript": 0, "tool_result_statuses": 0,
	} {
		if got := lossCount(t, transcript.Losses, cat).Count; got != want {
			t.Errorf("%s = %d, want %d", cat, got, want)
		}
	}

	records := decodeTranscript(t, transcript)
	var sawFailedResult bool
	for _, rec := range records {
		if rec["isSidechain"] == true {
			t.Errorf("transcript leaked sidechain: %v", rec)
		}
		for _, block := range recordBlocks(rec) {
			if block["type"] == "thinking" {
				t.Errorf("transcript leaked thinking block: %v", block)
			}
			if text, _ := block["text"].(string); text != "" && strings.TrimSpace(text) == "" {
				t.Errorf("transcript leaked whitespace text: %q", text)
			}
			if content, _ := block["content"].(string); content != "" && strings.TrimSpace(content) == "" {
				t.Errorf("transcript leaked whitespace tool result: %q", content)
			}
			if block["type"] == claudeBlockToolResult && block["tool_use_id"] == "toolu_a" {
				sawFailedResult = block["is_error"] == true
			}
			if block["type"] == claudeBlockToolUse {
				if _, ok := block["input"].(map[string]any); !ok {
					t.Fatalf("tool_use input not an object: %v", block["input"])
				}
			}
		}
	}
	if !sawFailedResult || transcript.Carried.ToolCalls != 2 || transcript.Carried.ToolResults != 1 ||
		transcript.Carried.Messages != 3 || transcript.Carried.UserMessages != 1 ||
		transcript.Carried.AssistantMessages != 2 || transcript.Carried.CompactionBoundaries != 1 {
		t.Errorf("sawFailed=%v carried=%+v", sawFailedResult, transcript.Carried)
	}

	grouped := assistantRecordsByMessageID(t, records)
	sharedID := assistantMessageIDWithText(t, records, "At the top of config.go.")
	if len(grouped[sharedID]) != 3 || assistantMessageIDWithText(t, records, "It is set in policy.go.") == sharedID {
		t.Errorf("message id grouping mismatch for %q", sharedID)
	}
	for _, rec := range grouped[sharedID] {
		blocks := recordBlocks(rec)
		if len(blocks) != 1 || (blocks[0]["type"] != claudeBlockText && blocks[0]["type"] != claudeBlockToolUse) {
			t.Errorf("unexpected grouped record blocks: %v", blocks)
		}
	}
}

func TestClaudeWriterReportsACompactionBoundaryWhoseSummaryHoldsNoText(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "hello", Dialogue: "hello", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", IsSystem: true, IsCompactBoundary: true},
	)
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if loss := lossCount(t, transcript.Losses, "empty_compaction_summary"); loss.Count != 1 || loss.Disposition != DispositionOmitted ||
		transcript.Carried.CompactionBoundaries != 1 {
		t.Fatalf("loss=%+v carried=%+v", loss, transcript.Carried)
	}
	var boundarySeen, summarySeen bool
	for _, rec := range decodeTranscript(t, transcript) {
		if rec["type"] == claudeTypeSystem && rec["subtype"] == claudeSubtypeCompactBoundary {
			boundarySeen = true
			for _, b := range recordBlocks(rec) {
				if b["type"] == claudeBlockText {
					t.Errorf("boundary marker holds text: %v", b)
				}
			}
		}
		if rec["isCompactSummary"] == true {
			summarySeen = true
			if blocks := messageBlocks(t, rec); len(blocks) != 1 || blocks[0]["type"] != claudeBlockText || blocks[0]["text"] != "" {
				t.Errorf("summary blocks = %v", blocks)
			}
		}
	}
	if !boundarySeen || !summarySeen {
		t.Errorf("boundary=%v summary=%v", boundarySeen, summarySeen)
	}
}

func TestConvertToClaudeTranscriptRefusesASourceWithoutAWorkingDirectory(t *testing.T) {
	conv := testConversation(Message{Ordinal: 0, Role: "user", Content: "hello", Dialogue: "hello", DialogueProjected: true})
	conv.Source.Cwd = ""
	if _, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{}); err != ErrNoTargetCwd {
		t.Fatalf("err = %v, want ErrNoTargetCwd", err)
	}
}

func TestConvertToClaudeTranscriptKeepsAWorkingDirectoryEndingInWhitespace(t *testing.T) {
	const cwd = "/home/user/code/project "
	conv := testConversation(Message{Ordinal: 0, Role: "user", Content: "hello", Dialogue: "hello", DialogueProjected: true})
	conv.Source.Cwd = cwd
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil || transcript.Cwd != cwd || transcript.Directory != ClaudeProjectDir(cwd) {
		t.Fatalf("transcript err=%v cwd=%q dir=%q", err, transcript.Cwd, transcript.Directory)
	}
	for i, rec := range decodeTranscript(t, transcript) {
		if rec["cwd"] != cwd {
			t.Errorf("record %d cwd = %v, want %q", i, rec["cwd"], cwd)
		}
	}
	conv.Source.Cwd = "   "
	if _, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{}); err != ErrNoTargetCwd {
		t.Errorf("whitespace cwd err = %v, want ErrNoTargetCwd", err)
	}
}
