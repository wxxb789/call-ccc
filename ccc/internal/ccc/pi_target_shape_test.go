package ccc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

func TestPiSessionRecordShape(t *testing.T) {
	session, err := ConvertToPiSession(piFixtureConversation(), PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	lines := decodePiSession(t, session.Data)
	if lines[0].Type != "session" {
		t.Fatalf("first line type = %q, want session", lines[0].Type)
	}
	var header struct {
		Version   int    `json:"version"`
		ID        string `json:"id"`
		Timestamp string `json:"timestamp"`
		Cwd       string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(session.Data), "\n", 2)[0]), &header); err != nil {
		t.Fatalf("decoding header: %v", err)
	}
	if header.Version != PiSessionVersion || header.ID != session.SessionID ||
		header.Cwd != "/work/project" || header.Timestamp == "" {
		t.Errorf("header = %+v", header)
	}
	if session.Directory != "--work-project--" {
		t.Errorf("directory = %q, want --work-project--", session.Directory)
	}
	if want := "2026-05-05T10-00-00Z_" + session.SessionID + ".jsonl"; session.FileName != want {
		t.Errorf("file name = %q, want %q", session.FileName, want)
	}

	if lines[1].ParentID != nil {
		t.Errorf("first entry parentId = %v, want nil", *lines[1].ParentID)
	}
	for i := 2; i < len(lines); i++ {
		if lines[i].ParentID == nil || *lines[i].ParentID != lines[i-1].ID {
			t.Fatalf("entry %d parentId = %v, want %q", i, lines[i].ParentID, lines[i-1].ID)
		}
	}

	var roles []string
	for _, line := range lines[1:] {
		if line.Type != "message" {
			continue
		}
		var msg struct {
			Role       string                       `json:"role"`
			Content    json.RawMessage              `json:"content"`
			Usage      *struct{ Input, Output int } `json:"usage"`
			StopReason string                       `json:"stopReason"`
			ToolCallID string                       `json:"toolCallId"`
			ToolName   string                       `json:"toolName"`
		}
		if err := json.Unmarshal(line.Message, &msg); err != nil {
			t.Fatalf("decoding message: %v", err)
		}
		roles = append(roles, msg.Role)
		switch msg.Role {
		case "assistant":
			if msg.Usage == nil || msg.StopReason == "" {
				t.Errorf("assistant message missing usage/stopReason: %+v", msg)
			}
		case "toolResult":
			if msg.ToolCallID != "toolu_1" || msg.ToolName != "Read" {
				t.Errorf("toolResult = (%q, %q), want (toolu_1, Read)", msg.ToolCallID, msg.ToolName)
			}
		}
	}
	if got, want := strings.Join(roles, ","), "user,assistant,assistant,toolResult"; got != want {
		t.Errorf("roles = %s, want %s", got, want)
	}

	var callMsg struct {
		Content []struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"content"`
	}
	if err := json.Unmarshal(lines[3].Message, &callMsg); err != nil {
		t.Fatalf("decoding call message: %v", err)
	}
	if len(callMsg.Content) != 1 || callMsg.Content[0].Type != "toolCall" ||
		callMsg.Content[0].ID != "toolu_1" || callMsg.Content[0].Name != "Read" ||
		compactJSON(string(callMsg.Content[0].Arguments)) != `{"file_path":"/work/project/policy.go"}` {
		t.Errorf("call block = %+v", callMsg.Content)
	}
}

func TestPiSessionCarriesReasoningAsItsOwnBlock(t *testing.T) {
	session, err := ConvertToPiSession(piFixtureConversation(), PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if !strings.Contains(string(session.Data), `{"type":"thinking","thinking":"Read the policy file first."}`) {
		t.Error("session missing thinking block")
	}
	if loss := lossCount(t, session.Losses, "reasoning_text"); loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat {
		t.Errorf("reasoning_text = %+v, want count=1 carried_with_caveat", loss)
	}
}

func TestPiSessionEntryIDsAreDistinct(t *testing.T) {
	long := piFixtureConversation()
	for i := range 40 {
		long.Messages = append(long.Messages, Message{
			Ordinal: 4 + i, Role: string(parser.RoleUser), Content: "another turn", Dialogue: "another turn",
			Timestamp: time.Date(2026, 5, 5, 10, 1, i, 0, time.UTC),
		})
	}
	session, err := ConvertToPiSession(long, PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	seen := map[string]bool{}
	for _, line := range decodePiSession(t, session.Data)[1:] {
		if seen[line.ID] {
			t.Fatalf("duplicate entry id %q", line.ID)
		}
		seen[line.ID] = true
		if len(line.ID) != 8 {
			t.Errorf("entry id %q length != 8", line.ID)
		}
	}
}

func TestPiSessionWritesNoProviderItCannotAnswer(t *testing.T) {
	conv := piFixtureConversation()
	conv.Source.Provider = "example-harness"
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	data := string(session.Data)
	if strings.Contains(data, `"provider"`) || strings.Contains(data, "example-harness") {
		t.Errorf("session leaked provider:\n%s", data)
	}
	if !strings.Contains(data, `"model":"claude-sonnet-4-5"`) {
		t.Errorf("session missing model:\n%s", data)
	}
	loss := lossCount(t, session.Losses, "message_model_attribution")
	if loss.Count != 2 || !strings.Contains(loss.Detail, "endpoint") {
		t.Errorf("message_model_attribution = %+v", loss)
	}
}

func TestPiSessionCarriesACompactionBoundaryAsTheTargetsOwnRecord(t *testing.T) {
	conv := piFixtureConversation()
	conv.Messages = append(conv.Messages,
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "The user asked about retries.",
			IsSystem: true, IsCompactBoundary: true, Timestamp: time.Date(2026, 5, 5, 10, 5, 0, 0, time.UTC)},
		Message{Ordinal: 5, Role: string(parser.RoleUser), Content: "And the attempt limit?",
			Dialogue: "And the attempt limit?", Timestamp: time.Date(2026, 5, 5, 10, 6, 0, 0, time.UTC)},
	)
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	lines := decodePiSession(t, session.Data)
	var boundary *piLine
	for i := range lines {
		if lines[i].Type == "compaction" {
			boundary = &lines[i]
			break
		}
	}
	if boundary == nil {
		t.Fatalf("missing compaction entry:\n%s", session.Data)
	}
	var payload struct {
		Summary          string          `json:"summary"`
		FirstKeptEntryID string          `json:"firstKeptEntryId"`
		SystemMessage    json.RawMessage `json:"systemMessage"`
	}
	if err := json.Unmarshal([]byte(rawLine(t, session.Data, boundary.ID)), &payload); err != nil {
		t.Fatalf("decoding compaction entry: %v", err)
	}
	if payload.Summary != "The user asked about retries." || payload.FirstKeptEntryID != boundary.ID ||
		string(payload.SystemMessage) != "null" {
		t.Errorf("compaction payload = %+v (systemMessage=%s)", payload, payload.SystemMessage)
	}
	if !strings.Contains(string(session.Data), "Check the retry policy.") {
		t.Error("pre-boundary turns missing from file")
	}
	var roles []string
	for _, line := range lines {
		if line.ID == boundary.ID {
			break
		}
		if line.Type != "message" {
			continue
		}
		var msg struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(line.Message, &msg); err != nil {
			t.Fatalf("decoding pre-boundary message: %v", err)
		}
		roles = append(roles, msg.Role)
	}
	if got, want := strings.Join(roles, ","), "user,assistant,assistant,toolResult"; got != want {
		t.Errorf("pre-boundary roles = %s, want %s", got, want)
	}
	if loss := lossCount(t, session.Losses, "pre_compaction_history"); loss.Count != 3 {
		t.Errorf("pre_compaction_history = %d, want 3", loss.Count)
	}
}

func TestPiSessionOmitsWhatItCannotExpress(t *testing.T) {
	conv := piFixtureConversation()
	conv.Messages = append(conv.Messages,
		Message{Ordinal: 4, Role: string(parser.RoleAssistant), Content: "subagent said this",
			Dialogue: "subagent said this", IsSidechain: true, Timestamp: time.Date(2026, 5, 5, 10, 7, 0, 0, time.UTC)},
		Message{Ordinal: 5, Role: "somefuturerole", Content: "an unrecognised record",
			Dialogue: "an unrecognised record", Timestamp: time.Date(2026, 5, 5, 10, 8, 0, 0, time.UTC)},
		Message{Ordinal: 6, Role: string(parser.RoleAssistant), Timestamp: time.Date(2026, 5, 5, 10, 9, 0, 0, time.UTC)},
	)
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	for _, text := range []string{"subagent said this", "an unrecognised record"} {
		if strings.Contains(string(session.Data), text) {
			t.Errorf("session leaked %q", text)
		}
	}
	for _, cat := range []string{"sidechain_messages", "unclassified_role_messages", "empty_assistant_messages"} {
		if loss := lossCount(t, session.Losses, cat); loss.Count != 1 {
			t.Errorf("%s = %d, want 1", cat, loss.Count)
		}
	}
}

func TestPiSessionReportsEveryLossCategory(t *testing.T) {
	session, err := ConvertToPiSession(piFixtureConversation(), PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	wanted := []string{
		"reasoning_text", "non_assistant_reasoning", "sidechain_messages", "system_records",
		"tool_role_messages", "synthesized_tool_call_messages",
		"unclassified_role_messages", "empty_user_messages", "empty_assistant_messages",
		"non_dialogue_content", "whitespace_only_dialogue", "unresolved_dialogue",
		"unprojected_dialogue", "unpaired_tool_results",
		"empty_tool_results", "whitespace_only_tool_results", "unrepresentable_result_blocks",
		"unresolved_tool_outputs", "unrecorded_token_usage", "tool_result_statuses",
		"empty_tool_inputs", "generated_call_ids", "coalesced_tool_call_projections",
		"subagent_session_links", "tool_result_sources",
		"result_completion_fallbacks", "result_record_instants",
		"substituted_record_instants", "tool_name_vocabulary",
		"message_model_attribution", "pre_compaction_history", "empty_compaction_summary",
		"malformed_source_lines", "summary_transcript", "source_needs_retry", "unresolved_source_parents",
	}
	listed := make(map[string]struct{}, len(wanted))
	for _, cat := range wanted {
		listed[cat] = struct{}{}
		loss := lossCount(t, session.Losses, cat)
		if (loss.Disposition != DispositionOmitted && loss.Disposition != DispositionCarriedWithCaveat) ||
			strings.TrimSpace(loss.Detail) == "" {
			t.Errorf("invalid loss entry for %s: %+v", cat, loss)
		}
	}
	for _, loss := range session.Losses {
		if _, ok := listed[loss.Category]; !ok {
			t.Errorf("unlisted loss category %q", loss.Category)
		}
	}
}

func TestPiSessionCountsTheResultRecordInstantsItDoesNotWrite(t *testing.T) {
	at := time.Date(2026, 5, 5, 9, 15, 5, 0, time.UTC)
	late := at.Add(time.Second)
	conv := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "source-session", Cwd: "/work/project"},
		Messages: []Message{
			{Ordinal: 0, Role: string(parser.RoleUser), Content: "run it", Dialogue: "run it",
				DialogueProjected: true, Timestamp: at},
			{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "calling", Dialogue: "calling",
				DialogueProjected: true, Timestamp: at, ToolCalls: []ToolCall{
					{ToolUseID: "call_late", Name: "shell", InputJSON: `{"command":"ls"}`},
					{ToolUseID: "call_none", Name: "shell", InputJSON: `{"command":"pwd"}`},
					{ToolUseID: "call_same", Name: "shell", InputJSON: `{"command":"date"}`},
				}},
			{Ordinal: 2, Role: string(parser.RoleUser), Timestamp: late, ToolResults: []ToolResult{
				{ToolUseID: "call_late", ContentRaw: "late output", ContentDecoded: true, Timestamp: at, Source: "wait_output"},
				{ToolUseID: "call_none", ContentRaw: "no instant", ContentDecoded: true},
				{ToolUseID: "call_same", ContentRaw: "own record", ContentDecoded: true, Timestamp: late},
			}},
		},
	}
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	if loss := lossCount(t, session.Losses, "result_record_instants"); loss.Count != 1 ||
		loss.Disposition != DispositionOmitted || !strings.Contains(loss.Detail, "result's own recorded instant") {
		t.Errorf("result_record_instants = %+v", loss)
	}
	if loss := lossCount(t, session.Losses, "result_completion_fallbacks"); loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat {
		t.Errorf("result_completion_fallbacks = %+v", loss)
	}
	if loss := lossCount(t, session.Losses, "tool_result_sources"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
		t.Errorf("tool_result_sources = %+v", loss)
	}
	installed := string(session.Data)
	if !strings.Contains(installed, "late output") || !strings.Contains(installed, late.UTC().Format(piEntryTimestampLayout)) {
		t.Errorf("unexpected session payload:\n%s", installed)
	}
	if loss := lossCount(t, session.Losses, "substituted_record_instants"); loss.Count != 0 {
		t.Errorf("substituted_record_instants = %+v, want 0", loss)
	}
}

func TestPiSessionRefusesASourceWithoutAWorkingDirectory(t *testing.T) {
	conv := piFixtureConversation()
	conv.Source.Cwd = "   "
	if _, err := ConvertToPiSession(conv, PiTargetOptions{}); err != ErrNoTargetCwd {
		t.Fatalf("error = %v, want ErrNoTargetCwd", err)
	}
}

func TestPiProjectDirMatchesTheTargetsOwnSpelling(t *testing.T) {
	for cwd, want := range map[string]string{
		"/home/azureuser/.hermes/cache/scratch": "--home-azureuser-.hermes-cache-scratch--",
		"/tmp/pi-probe3-abc/work":               "--tmp-pi-probe3-abc-work--",
		"/work/project":                         "--work-project--",
	} {
		if got := PiProjectDir(cwd); got != want {
			t.Errorf("PiProjectDir(%q) = %q, want %q", cwd, got, want)
		}
	}
}

func TestPiSessionKeepsAReasoningTraceUnderWhitespaceDialogue(t *testing.T) {
	conv := piConv("claude",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "start", Dialogue: "start",
			SourceUUID: "u1", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), DialogueProjected: true, Dialogue: "   ",
			Thinking: "The retry cap is in the config file.", SourceUUID: "a1", SourceParentUUID: "u1", Timestamp: piTestTime(1)},
	)
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	data := string(session.Data)
	if !strings.Contains(data, `"thinking":"The retry cap is in the config file."`) || strings.Contains(data, `"type":"text"`) {
		t.Errorf("unexpected payload:\n%s", data)
	}
	if loss := lossCount(t, session.Losses, "whitespace_only_dialogue"); loss.Count != 1 {
		t.Errorf("whitespace_only_dialogue = %+v", loss)
	}
	if loss := lossCount(t, session.Losses, "reasoning_text"); loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat {
		t.Errorf("reasoning_text = %+v", loss)
	}
	if got := strings.Join(piModelVisibleRoles(session.Data), ","); got != "user,assistant" {
		t.Errorf("roles = %s, want user,assistant", got)
	}
}
