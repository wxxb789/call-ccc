package ccc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

type piLine struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	ParentID  *string         `json:"parentId"`
	Timestamp string          `json:"timestamp"`
	Message   json.RawMessage `json:"message"`
	Summary   string          `json:"summary"`
}

func decodePiSession(t *testing.T, data []byte) []piLine {
	t.Helper()
	text := strings.TrimSpace(string(data))
	if text == "" {
		t.Fatal("the session is empty")
	}
	var lines []piLine
	for index, line := range strings.Split(text, "\n") {
		var decoded piLine
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("line %d is not a JSON object: %v", index+1, err)
		}
		if decoded.Type == "" {
			t.Fatalf("line %d carries no type: %s", index+1, line)
		}
		lines = append(lines, decoded)
	}
	return lines
}

func piEntryTexts(t *testing.T, lines []piLine) map[string]string {
	t.Helper()
	texts := map[string]string{}
	for _, line := range lines[1:] {
		if line.Type != "message" {
			continue
		}
		var message struct {
			Content json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(line.Message, &message); err != nil {
			t.Fatalf("decoding entry %s: %v", line.ID, err)
		}
		var text string
		if err := json.Unmarshal(message.Content, &text); err != nil {
			var blocks []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(message.Content, &blocks); err != nil {
				continue
			}
			var builder strings.Builder
			for _, block := range blocks {
				if block.Type != "text" || block.Text == "" {
					continue
				}
				if builder.Len() > 0 {
					builder.WriteString("\n")
				}
				builder.WriteString(block.Text)
			}
			text = builder.String()
		}
		texts[line.ID] = text
	}
	return texts
}

func piWalkIDs(t *testing.T, lines []piLine) map[string]bool {
	t.Helper()
	if len(lines) < 2 {
		t.Fatal("the session holds no entry")
	}
	byID := make(map[string]piLine, len(lines)-1)
	for _, line := range lines[1:] {
		byID[line.ID] = line
	}
	onPath := map[string]bool{}
	for cursor := lines[len(lines)-1].ID; cursor != ""; {
		line, ok := byID[cursor]
		if !ok || onPath[cursor] {
			break
		}
		onPath[cursor] = true
		if line.ParentID == nil {
			break
		}
		cursor = *line.ParentID
	}
	return onPath
}

func rawLine(t *testing.T, data []byte, id string) string {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.Contains(line, `"id":"`+id+`"`) {
			return line
		}
	}
	t.Fatalf("no entry with id %q in session", id)
	return ""
}

// parsedPiTree decodes a PiSession once and provides tree lookup/assertion helpers.
type parsedPiTree struct {
	session PiSession
	lines   []piLine
	texts   map[string]string
	ids     map[string]string
	onPath  map[string]bool
}

func parsePiTree(t *testing.T, conv Conversation) parsedPiTree {
	t.Helper()
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("ConvertToPiSession: %v", err)
	}
	return inspectPiSession(t, session)
}

func inspectPiSession(t *testing.T, session PiSession) parsedPiTree {
	t.Helper()
	lines := decodePiSession(t, session.Data)
	texts := piEntryTexts(t, lines)
	ids := make(map[string]string, len(texts))
	for id, text := range texts {
		if text != "" {
			ids[text] = id
		}
	}
	return parsedPiTree{
		session: session,
		lines:   lines,
		texts:   texts,
		ids:     ids,
		onPath:  piWalkIDs(t, lines),
	}
}

func (p parsedPiTree) parentIDOf(t *testing.T, text string) string {
	t.Helper()
	id, ok := p.ids[text]
	if !ok {
		t.Fatalf("no entry carries text %q:\n%s", text, p.session.Data)
	}
	for _, line := range p.lines[1:] {
		if line.ID == id {
			if line.ParentID == nil {
				return ""
			}
			return *line.ParentID
		}
	}
	t.Fatalf("no entry with id %q", id)
	return ""
}

func (p parsedPiTree) parentTextOf(t *testing.T, text string) string {
	t.Helper()
	return p.texts[p.parentIDOf(t, text)]
}

func (p parsedPiTree) requireOnPath(t *testing.T, wantOn bool, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if got := p.onPath[p.ids[text]]; got != wantOn {
			t.Errorf("%q onPath = %v, want %v", text, got, wantOn)
		}
	}
}

func piTestTime(second int) time.Time {
	return time.Date(2026, 5, 5, 10, 0, second, 0, time.UTC)
}

func piConv(provider string, msgs ...Message) Conversation {
	return Conversation{
		Source:   SourceIdentity{Provider: provider, SessionID: "source-session", Cwd: "/work/project"},
		Messages: msgs,
		Fidelity: Fidelity{ReadFrom: "source"},
	}
}

func piFixtureConversation() Conversation {
	return piConv("claude",
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Check the retry policy.",
			Dialogue: "Check the retry policy.", Timestamp: piTestTime(0)},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Content: "I will read it.",
			Dialogue: "I will read it.", Thinking: "Read the policy file first.",
			Model: "claude-sonnet-4-5", Timestamp: piTestTime(1)},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "[Read: /work/project/policy.go]",
			DialogueProjected: true, Model: "claude-sonnet-4-5", Timestamp: piTestTime(2),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read",
				InputJSON: `{"file_path":"/work/project/policy.go"}`}}},
		Message{Ordinal: 3, Role: string(parser.RoleUser), Timestamp: piTestTime(3),
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"const MaxAttempts = 4\n"`, ContentSize: 22}}},
	)
}
