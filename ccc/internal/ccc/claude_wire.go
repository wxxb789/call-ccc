package ccc

import (
	"bytes"
	"encoding/json"
	"strings"
)

// ClaudeFormatVersion is the Claude Code version this writer's transcript format was verified
// against when no target binary can be probed (`target_session.cli_version_source = "writer-pin"`).
const ClaudeFormatVersion = "2.1.326"

// ClaudeTargetFormat names the on-disk transcript JSONL format under
// `<config>/projects/<project-dir>/<session-id>.jsonl`.
const ClaudeTargetFormat = "claude-code-transcript-jsonl"

// claudeRecord field order is fixed so identical documents produce identical bytes.
type claudeRecord struct {
	ParentUUID  *string        `json:"parentUuid"`
	IsSidechain bool           `json:"isSidechain"`
	Type        string         `json:"type"`
	UUID        string         `json:"uuid"`
	Timestamp   string         `json:"timestamp"`
	Cwd         string         `json:"cwd,omitempty"`
	SessionID   string         `json:"sessionId"`
	Version     string         `json:"version"`
	UserType    string         `json:"userType,omitempty"`
	Message     *claudeMessage `json:"message,omitempty"`
	// Subtype + IsCompactSummary together trigger history truncation on Claude Code 2.1.326; the
	// summary flag alone does not truncate model-visible history.
	Subtype          string `json:"subtype,omitempty"`
	IsCompactSummary bool   `json:"isCompactSummary,omitempty"`
}

// Model is deliberately absent: neither the source model nor a target model produced this session.
type claudeMessage struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type,omitempty"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

const (
	claudeTypeUser      = "user"
	claudeTypeAssistant = "assistant"
	claudeTypeSystem    = "system"

	claudeBlockText       = "text"
	claudeBlockToolUse    = "tool_use"
	claudeBlockToolResult = "tool_result"

	claudeSubtypeCompactBoundary = "compact_boundary"
	claudeUserTypeExternal       = "external"
	claudeGeneratedCallPrefix    = "toolu_ccc_"
)

type claudeContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// ClaudeProjectDir matches Claude Code 2.1.326's session directory spelling: every rune outside
// [A-Za-z0-9] becomes "-", preserving ASCII case.
func ClaudeProjectDir(cwd string) string {
	var b strings.Builder
	for _, r := range cwd {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func claudeTextContent(text string) json.RawMessage {
	if text == "" {
		return json.RawMessage(`""`)
	}
	encoded, err := json.Marshal(text)
	if err != nil {
		return json.RawMessage(`""`)
	}
	return encoded
}

func claudeBlocksContent(blocks []claudeContentBlock) json.RawMessage {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(blocks); err != nil {
		return json.RawMessage("[]")
	}
	return json.RawMessage(bytes.TrimRight(buf.Bytes(), "\n"))
}
