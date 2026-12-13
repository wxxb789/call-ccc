package ccc

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"go.kenn.io/agentsview/internal/parser"
)

func openCodeTargetTestOptions() OpenCodeTargetOptions {
	return OpenCodeTargetOptions{
		CLIVersion:     OpenCodeFormatVersion,
		Provider:       "target-provider",
		Model:          "target-model",
		ModelVariant:   "max",
		Agent:          "build",
		ProviderDetail: "the harness resolved `target-provider/target-model` for its primary agent `build`",
		Now:            time.UnixMilli(1_800_000_000_000).UTC(),
	}
}

func openCodeTestConversation(messages ...Message) Conversation {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: "claude", SessionID: "source-session", Cwd: "/tmp/ccc-opencode-test"},
		Messages: messages,
	}
	for i := range conversation.Messages {
		conversation.Messages[i].Ordinal = i
	}
	return conversation
}

func openCodeTestCall(id, name, input string) ToolCall {
	return ToolCall{ToolUseID: id, Name: name, InputJSON: input}
}

func openCodeTestResult(id, status, raw string) ToolResult {
	return ToolResult{ToolUseID: id, Status: status, ContentRaw: raw, ContentSize: len(raw)}
}

func convertOpenCodeForTest(t *testing.T, conv Conversation, opts ...OpenCodeTargetOptions) (OpenCodeSession, openCodeDocument) {
	t.Helper()
	opt := openCodeTargetTestOptions()
	if len(opts) > 0 {
		opt = opts[0]
	}
	session, err := ConvertToOpenCodeSession(conv, opt)
	if err != nil {
		t.Fatalf("converting to OpenCode: %v", err)
	}
	return session, decodeOpenCodeDoc(t, session.Data)
}

func decodeOpenCodeDoc(t *testing.T, data []byte) openCodeDocument {
	t.Helper()
	var doc openCodeDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decoding OpenCode document: %v", err)
	}
	return doc
}

func openCodeLossCount(session OpenCodeSession, category string) (int, bool) {
	for _, loss := range session.Losses {
		if loss.Category == category {
			return loss.Count, true
		}
	}
	return 0, false
}

func openCodeRequireLoss(t *testing.T, session OpenCodeSession, category string, want int) {
	t.Helper()
	count, ok := openCodeLossCount(session, category)
	if !ok {
		t.Fatalf("no %s category in losses", category)
	}
	if count != want {
		t.Errorf("%s = %d, want %d", category, count, want)
	}
}

func openCodeRequireLosses(t *testing.T, session OpenCodeSession, want map[string]int) {
	t.Helper()
	for cat, count := range want {
		openCodeRequireLoss(t, session, cat, count)
	}
}

func openCodeLossDetail(t *testing.T, session OpenCodeSession, category string) string {
	t.Helper()
	for _, loss := range session.Losses {
		if loss.Category == category {
			return loss.Detail
		}
	}
	t.Fatalf("no %s category in losses", category)
	return ""
}

func openCodeToolParts(t *testing.T, session OpenCodeSession) map[string]openCodePart {
	t.Helper()
	doc := decodeOpenCodeDoc(t, session.Data)
	parts := map[string]openCodePart{}
	for _, msg := range doc.Messages {
		for _, part := range msg.Content {
			if part.Type == openCodePartTool {
				parts[part.ID] = part
			}
		}
	}
	return parts
}

func openCodeToolPartTimes(t *testing.T, data []byte) []*openCodeTimeSpan {
	t.Helper()
	doc := decodeOpenCodeDoc(t, data)
	var times []*openCodeTimeSpan
	for _, msg := range doc.Messages {
		for _, part := range msg.Content {
			if part.Type == openCodePartTool {
				times = append(times, part.Time)
			}
		}
	}
	return times
}

func openCodeRequireNoToolPart(t *testing.T, session OpenCodeSession) {
	t.Helper()
	for id := range openCodeToolParts(t, session) {
		t.Errorf("unexpected tool part %q", id)
	}
}

func zCodeAssistantParts(t *testing.T, session OpenCodeSession) []openCodePart {
	t.Helper()
	doc := decodeOpenCodeDoc(t, session.Data)
	for _, msg := range doc.Messages {
		if msg.Type == openCodeMessageAssistant {
			return msg.Content
		}
	}
	t.Fatalf("no assistant message in %s", session.Data)
	return nil
}

func rooCodeReasoningOnlyConversation(t *testing.T, trace string) Conversation {
	t.Helper()
	const taskID = "task-reasoning-only"
	root := t.TempDir()
	taskDir := filepath.Join(root, "tasks", taskID)
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		t.Fatalf("mkdir task dir: %v", err)
	}
	files := map[string]string{
		"history_item.json": `{"apiConfigName":"anthropic/claude-sonnet-4-5","id":"` + taskID + `","task":"Check the retry policy","ts":1777886100000,"workspace":"/tmp/ccc-opencode-roocode"}`,
		"ui_messages.json": `[{"say":"text","text":"Check the retry policy.","ts":1777886100000,"type":"say"},` +
			`{"say":"reasoning","text":` + jsonString(t, trace) + `,"ts":1777886101000,"type":"say"},` +
			`{"say":"text","text":"The cap is four attempts.","ts":1777886102000,"type":"say"}]`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(taskDir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", name, err)
		}
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentRooCode: {root}}
	conv, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: string(parser.AgentRooCode), ID: taskID})
	if err != nil {
		t.Fatalf("reading RooCode source: %v", err)
	}
	return conv
}

func zCodeMixedConversation(t *testing.T, assistantParts ...string) Conversation {
	t.Helper()
	const (
		sessionID = "session-mixed-rendering"
		at        = "2026-07-06T13:00:00Z"
		answered  = "2026-07-06T13:00:03Z"
	)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "db"), 0o755); err != nil {
		t.Fatalf("mkdir zcode db: %v", err)
	}
	database, err := sql.Open("sqlite3", filepath.Join(root, "db", parser.ZCodeDBName))
	if err != nil {
		t.Fatalf("open zcode db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if _, err := database.Exec(`
		CREATE TABLE session (id TEXT PRIMARY KEY NOT NULL, project_id TEXT, workspace_id TEXT,
			directory TEXT, title TEXT, time_created TEXT, time_updated TEXT);
		CREATE TABLE model_usage (session_id TEXT NOT NULL, turn_id TEXT, provider_id TEXT, model_id TEXT,
			status TEXT, input_tokens INTEGER, output_tokens INTEGER, reasoning_tokens INTEGER,
			cache_creation_input_tokens INTEGER, cache_read_input_tokens INTEGER,
			computed_total_tokens INTEGER, started_at TEXT, completed_at TEXT, duration_ms INTEGER,
			tool_call_count INTEGER);
		CREATE TABLE message (id TEXT PRIMARY KEY NOT NULL, session_id TEXT NOT NULL, time_created TEXT,
			data TEXT);
		CREATE TABLE part (id TEXT PRIMARY KEY NOT NULL, message_id TEXT NOT NULL, session_id TEXT NOT NULL,
			time_created TEXT, data TEXT);
	`); err != nil {
		t.Fatalf("creating zcode schema: %v", err)
	}
	write := func(query string, args ...any) {
		if _, err := database.Exec(query, args...); err != nil {
			t.Fatalf("zcode exec: %v", err)
		}
	}
	write(`INSERT INTO session VALUES (?, '', '', ?, ?, ?, ?)`, sessionID, "/tmp/ccc-opencode-zcode", "Mixed rendering", at, answered)
	write(`INSERT INTO message VALUES (?, ?, ?, ?)`, "msg-user", sessionID, at, `{"role":"user"}`)
	write(`INSERT INTO part VALUES (?, ?, ?, ?, ?)`, "part-user", "msg-user", sessionID, at, `{"type":"text","text":"Fix the login bug."}`)
	write(`INSERT INTO message VALUES (?, ?, ?, ?)`, "msg-assistant", sessionID, answered, `{"role":"assistant"}`)
	for i, part := range assistantParts {
		write(`INSERT INTO part VALUES (?, ?, ?, ?, ?)`, fmt.Sprintf("part-assistant-%02d", i), "msg-assistant", sessionID, answered, part)
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentZCode: {root}}
	conv, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: string(parser.AgentZCode), ID: sessionID})
	if err != nil {
		t.Fatalf("reading ZCode source: %v", err)
	}
	return conv
}
