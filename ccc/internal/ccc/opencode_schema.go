package ccc

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// OpenCodeTargetFormat names the harness's own session import/export JSON document.
const OpenCodeTargetFormat = "opencode-import-document"

// OpenCodeFormatVersion is the OpenCode version this writer's document shape was verified against
// (`opencode --version` -> `opencode v2.2.5`).
const OpenCodeFormatVersion = "2.2.5"

const (
	openCodeDataDirName = "opencode"
	openCodeDBName      = "opencode.db"
)

const (
	openCodeSessionIDPrefix = "ses_"
	openCodeMessageIDPrefix = "msg_"
	openCodeIDTailLength    = 26
	openCodeIDAlphabet      = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

const (
	openCodeMessageUser       = "user"
	openCodeMessageAssistant  = "assistant"
	openCodeMessageCompaction = "compaction"
	openCodePartText          = "text"
	openCodePartReasoning     = "reasoning"
	openCodePartTool          = "tool"
	openCodeToolCompleted     = "completed"
	openCodeToolError         = "error"
	openCodeToolErrorType     = "tool.execution"
	openCodeCompactionReason  = "auto"
	openCodeCompactionStatus  = "completed"
	openCodeDefaultAgent      = "build"
)

// openCodeReasoningOpen/Close mirror agentsview internal/parser loadOpenCodeV2Messages so the
// writer and read-back comparison render reasoning parts identically.
const (
	openCodeReasoningOpen  = "[Thinking]\n"
	openCodeReasoningClose = "\n[/Thinking]"
)

type openCodeDocument struct {
	Info     openCodeSessionInfo `json:"info"`
	Messages []openCodeMessage   `json:"messages"`
}

// Members without `omitempty` are required by OpenCode 2.2.5's `session import`.
type openCodeSessionInfo struct {
	ID        string           `json:"id"`
	ProjectID string           `json:"projectID"`
	Model     *openCodeModel   `json:"model,omitempty"`
	Cost      float64          `json:"cost"`
	Tokens    openCodeTokens   `json:"tokens"`
	Time      openCodeTimeSpan `json:"time"`
	Title     string           `json:"title,omitempty"`
	Subpath   string           `json:"subpath,omitempty"`
	Outcome   string           `json:"outcome,omitempty"`
	Location  openCodeLocation `json:"location"`
}

type openCodeLocation struct {
	Directory string `json:"directory"`
}

type openCodeModel struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Variant    string `json:"variant,omitempty"`
}

type openCodeTokens struct {
	Input     int64              `json:"input"`
	Output    int64              `json:"output"`
	Reasoning int64              `json:"reasoning"`
	Cache     openCodeTokenCache `json:"cache"`
}

type openCodeTokenCache struct {
	Read  int64 `json:"read"`
	Write int64 `json:"write"`
}

type openCodeTimeSpan struct {
	Created   int64 `json:"created"`
	Updated   int64 `json:"updated,omitempty"`
	Ran       int64 `json:"ran,omitempty"`
	Completed int64 `json:"completed,omitempty"`
	Idle      int64 `json:"idle,omitempty"`
}

// Summary is a pointer because OpenCode's importer requires `"summary": ""` on compaction
// messages while omitting the field on other message types.
// Files is a pointer for the same reason: user messages emit `"files": []`, others omit it.
type openCodeMessage struct {
	ID      string           `json:"id"`
	Time    openCodeTimeSpan `json:"time"`
	Type    string           `json:"type"`
	Text    string           `json:"text,omitempty"`
	Files   *[]openCodeFile  `json:"files,omitempty"`
	Agent   string           `json:"agent,omitempty"`
	Model   *openCodeModel   `json:"model,omitempty"`
	Content []openCodePart   `json:"content,omitempty"`
	Finish  string           `json:"finish,omitempty"`
	Summary *string          `json:"summary,omitempty"`
	Status  string           `json:"status,omitempty"`
	Reason  string           `json:"reason,omitempty"`
}

type openCodeFile struct {
	Name string `json:"name,omitempty"`
	MIME string `json:"mime,omitempty"`
	Data string `json:"data,omitempty"`
}

type openCodePart struct {
	Type  string             `json:"type"`
	ID    string             `json:"id,omitempty"`
	Name  string             `json:"name,omitempty"`
	Text  string             `json:"text,omitempty"`
	State *openCodeToolState `json:"state,omitempty"`
	Time  *openCodeTimeSpan  `json:"time,omitempty"`
}

type openCodeToolState struct {
	Status  string            `json:"status"`
	Input   json.RawMessage   `json:"input"`
	Content []openCodeBlock   `json:"content,omitempty"`
	Error   *openCodeToolFail `json:"error,omitempty"`
}

type openCodeBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type openCodeToolFail struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// openCodeClock keeps message `created` timestamps monotonic while tracking the document's
// highest instant (`lastInstant`) separately so a tool part's completion never raises a later
// message's `created` floor.
type openCodeClock struct {
	lastMessage int64
	lastInstant int64
}

func (c *openCodeClock) next(at time.Time) (int64, bool) {
	millis := at.UTC().UnixMilli()
	substituted := !at.IsZero() && millis < c.lastMessage
	if at.IsZero() || millis < c.lastMessage {
		millis = c.lastMessage
	}
	c.lastMessage = millis
	if millis > c.lastInstant {
		c.lastInstant = millis
	}
	return millis, substituted
}

func (c *openCodeClock) span(floor int64, resultAt time.Time) (int64, int64) {
	created := floor
	completed := resultAt.UTC().UnixMilli()
	if resultAt.IsZero() || completed < created {
		completed = created
	}
	if completed > c.lastInstant {
		c.lastInstant = completed
	}
	return created, completed
}

// firstMessageTime returns the first non-zero message timestamp in document order (not the
// minimum across messages) so `info.time.created` aligns with the monotonic message clock.
func firstMessageTime(messages []Message) time.Time {
	for _, message := range messages {
		if !message.Timestamp.IsZero() {
			return message.Timestamp
		}
	}
	return time.Time{}
}

func openCodeResultStatesAnOutcome(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "pending", "streaming", "started", "in_progress":
		return false
	default:
		return true
	}
}

func openCodeResultStatesRepresentableOutcome(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "completed", "errored", "error", "failed", "failure":
		return true
	default:
		return false
	}
}

func openCodePartOutcome(state string) string {
	if state == openCodeToolError {
		return "errored"
	}
	return "completed"
}

func openCodeInputObject(raw string) (json.RawMessage, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" && json.Valid([]byte(trimmed)) && strings.HasPrefix(trimmed, "{") {
		return json.RawMessage(trimmed), true
	}
	return json.RawMessage("{}"), false
}

func openCodePartsDialogue(parts []openCodePart) string {
	var texts []string
	for _, part := range parts {
		switch part.Type {
		case openCodePartText:
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		case openCodePartReasoning:
			if part.Text != "" {
				texts = append(texts, openCodeReasoningOpen+part.Text+openCodeReasoningClose)
			}
		}
	}
	return strings.Join(texts, "\n")
}

func openCodeFreshID(prefix string) (string, error) {
	raw := make([]byte, openCodeIDTailLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating a target session identity: %w", err)
	}
	tail := make([]byte, openCodeIDTailLength)
	for index, value := range raw {
		tail[index] = openCodeIDAlphabet[int(value)%len(openCodeIDAlphabet)]
	}
	return prefix + string(tail), nil
}

func openCodeCallID(messageIndex, callIndex int) string {
	return fmt.Sprintf("call_%d_%d", messageIndex, callIndex)
}

func openCodeDocumentShape(data []byte) error {
	var document openCodeDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("%w: %v", ErrOpenCodeDocumentShape, err)
	}
	return nil
}

var ErrOpenCodeDocumentShape = errors.New("the installed document is not an OpenCode import document")
