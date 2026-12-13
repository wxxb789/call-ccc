package ccc

import (
	"encoding/json"
	"strings"
	"testing"
)

type rolloutLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

func decodeRollout(t *testing.T, data []byte) []rolloutLine {
	t.Helper()
	text := strings.TrimSpace(string(data))
	if text == "" {
		t.Fatal("rollout is empty")
	}
	var lines []rolloutLine
	for i, line := range strings.Split(text, "\n") {
		var decoded rolloutLine
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("line %d is not JSON: %v", i+1, err)
		}
		if decoded.Type == "" || decoded.Timestamp == "" {
			t.Fatalf("line %d missing type or timestamp: %s", i+1, line)
		}
		lines = append(lines, decoded)
	}
	return lines
}

func payloadField(t *testing.T, line rolloutLine, field string) string {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(line.Payload, &payload); err != nil {
		t.Fatalf("decoding %s payload: %v", line.Type, err)
	}
	value, _ := payload[field].(string)
	return value
}

func lossCount(t *testing.T, losses []Loss, category string) Loss {
	t.Helper()
	for _, loss := range losses {
		if loss.Category == category {
			return loss
		}
	}
	t.Fatalf("report missing category %q", category)
	return Loss{}
}

func testConversation(messages ...Message) Conversation {
	return Conversation{
		Source: SourceIdentity{
			Provider:    "claude",
			SessionID:   "source-session",
			SourcePath:  "/source/session.jsonl",
			Cwd:         "/work/project",
			GitBranch:   "main",
			GitRemote:   "https://example.invalid/project.git",
			Fingerprint: "fingerprint",
		},
		Messages: messages,
		Fidelity: Fidelity{ReadFrom: "source"},
	}
}

func testOptions() CodexTargetOptions {
	return CodexTargetOptions{SessionID: "01a1e000-0000-7000-8000-000000000001"}
}

func convertCodexForTest(t *testing.T, conv Conversation, opts ...CodexTargetOptions) CodexRollout {
	t.Helper()
	opt := testOptions()
	if len(opts) > 0 {
		opt = opts[0]
	}
	rollout, err := ConvertToCodexRollout(conv, opt)
	if err != nil {
		t.Fatalf("converting to Codex rollout: %v", err)
	}
	return rollout
}

func rolloutOutputs(t *testing.T, data []byte) [][2]string {
	t.Helper()
	var out [][2]string
	for _, line := range decodeRollout(t, data) {
		if payloadField(t, line, "type") == codexItemFunctionOutput {
			out = append(out, [2]string{payloadField(t, line, "call_id"), payloadField(t, line, "output")})
		}
	}
	return out
}
