package ccc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PiFormatVersion is the Pi version this writer was verified against when no binary can be probed.
const PiFormatVersion = "1.5.2"

// PiSessionVersion is Pi's CURRENT_SESSION_VERSION (v3 tree linked by id/parentId).
const PiSessionVersion = 3

// PiTargetFormat names Pi's on-disk session JSONL format.
const PiTargetFormat = "pi-session-jsonl"

const piEntryTimestampLayout = "2006-01-02T15:04:05.000Z"

const (
	piEntrySession      = "session"
	piEntryMessage      = "message"
	piEntryCompaction   = "compaction"
	piRoleUser          = "user"
	piRoleAssistant     = "assistant"
	piRoleToolResult    = "toolResult"
	piBlockText         = "text"
	piBlockThinking     = "thinking"
	piBlockToolCall     = "toolCall"
	piStopEndTurn       = "stop"
	piStopToolUse       = "toolUse"
	piGeneratedCallBase = "ccc"
)

type piSessionHeader struct {
	Type      string `json:"type"`
	Version   int    `json:"version"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Cwd       string `json:"cwd"`
}

// piEntry uses custom marshaling so message and non-message payload entries emit only their own keys.
type piEntry struct {
	Type      string
	ID        string
	ParentID  *string
	Timestamp string
	message   *piMessage
	payload   any
}

// Usage is required on every assistant record: Pi's loader reads `message.usage.input` and crashes
// when Usage is absent, while accepting a zeroed usage object.
type piMessage struct {
	Role       string   `json:"role"`
	Content    any      `json:"content"`
	Model      string   `json:"model,omitempty"`
	Provider   string   `json:"provider,omitempty"`
	Usage      *piUsage `json:"usage,omitempty"`
	StopReason string   `json:"stopReason,omitempty"`
	ToolCallID string   `json:"toolCallId,omitempty"`
	ToolName   string   `json:"toolName,omitempty"`
	IsError    *bool    `json:"isError,omitempty"`
	Timestamp  int64    `json:"timestamp"`
}

type piUsage struct {
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cacheRead"`
	CacheWrite int     `json:"cacheWrite"`
	Reasoning  int     `json:"reasoning"`
	Total      int     `json:"totalTokens"`
	Cost       *piCost `json:"cost,omitempty"`
}

type piCost struct {
	Input        float64 `json:"input"`
	Output       float64 `json:"output"`
	CacheRead    float64 `json:"cacheRead"`
	CacheWrite   float64 `json:"cacheWrite"`
	Total        float64 `json:"total"`
	FromProvider bool    `json:"totalFromProvider"`
}

type piContentBlock struct {
	Type      string          `json:"type"`
	Thinking  string          `json:"thinking,omitempty"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type piCompaction struct {
	Summary          string  `json:"summary"`
	FirstKeptEntryID string  `json:"firstKeptEntryId"`
	SystemMessage    *string `json:"systemMessage"` // emitted as explicit null
}

func (c piCompaction) MarshalJSON() ([]byte, error) {
	return orderedJSON{write: func(object *jsonObject) error {
		if err := object.field("summary", c.Summary); err != nil {
			return err
		}
		if err := object.field("firstKeptEntryId", c.FirstKeptEntryID); err != nil {
			return err
		}
		return object.field("systemMessage", nil)
	}}.MarshalJSON()
}

// jsonObject writes JSON members in insertion order (unlike encoding/json maps) and supports
// splicing a nested object's members into the parent object.
type jsonObject struct {
	buffer bytes.Buffer
	count  int
}

func (o *jsonObject) open() {
	o.buffer.WriteByte('{')
	o.count = 0
}

func (o *jsonObject) close() {
	o.buffer.WriteByte('}')
}

func (o *jsonObject) field(name string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return o.raw(name, encoded)
}

func (o *jsonObject) raw(name string, encoded []byte) error {
	if o.count > 0 {
		o.buffer.WriteByte(',')
	}
	o.count++
	nameJSON, err := json.Marshal(name)
	if err != nil {
		return err
	}
	o.buffer.Write(nameJSON)
	o.buffer.WriteByte(':')
	o.buffer.Write(encoded)
	return nil
}

func (o *jsonObject) merge(encoded []byte) error {
	trimmed := bytes.TrimSpace(encoded)
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return fmt.Errorf("a record payload encoded as %s, which is not a JSON object", trimmed)
	}
	members := bytes.TrimSpace(trimmed[1 : len(trimmed)-1])
	if len(members) == 0 {
		return nil
	}
	if o.count > 0 {
		o.buffer.WriteByte(',')
	}
	o.buffer.Write(members)
	o.count++
	return nil
}

func (o *jsonObject) bytes() []byte {
	return o.buffer.Bytes()
}

type orderedJSON struct {
	write func(*jsonObject) error
}

func (m orderedJSON) MarshalJSON() ([]byte, error) {
	var object jsonObject
	object.open()
	if m.write != nil {
		if err := m.write(&object); err != nil {
			return nil, err
		}
	}
	object.close()
	return object.bytes(), nil
}

func (e piEntry) MarshalJSON() ([]byte, error) {
	return orderedJSON{write: func(object *jsonObject) error {
		if err := object.field("type", e.Type); err != nil {
			return err
		}
		if err := object.field("id", e.ID); err != nil {
			return err
		}
		// Root entries emit an explicit `"parentId": null`.
		parent := []byte("null")
		if e.ParentID != nil {
			encoded, err := json.Marshal(*e.ParentID)
			if err != nil {
				return err
			}
			parent = encoded
		}
		if err := object.raw("parentId", parent); err != nil {
			return err
		}
		if err := object.field("timestamp", e.Timestamp); err != nil {
			return err
		}
		if e.message != nil {
			if err := object.field("message", *e.message); err != nil {
				return err
			}
		}
		if e.payload != nil {
			encoded, err := json.Marshal(e.payload)
			if err != nil {
				return err
			}
			if err := object.merge(encoded); err != nil {
				return err
			}
		}
		return nil
	}}.MarshalJSON()
}

func (m piMessage) MarshalJSON() ([]byte, error) {
	return orderedJSON{write: func(object *jsonObject) error {
		if err := object.field("role", m.Role); err != nil {
			return err
		}
		if err := object.field("content", m.Content); err != nil {
			return err
		}
		for _, field := range []struct {
			name  string
			value any
		}{
			{name: "model", value: m.Model},
			{name: "provider", value: m.Provider},
			{name: "usage", value: m.Usage},
			{name: "stopReason", value: m.StopReason},
			{name: "toolCallId", value: m.ToolCallID},
			{name: "toolName", value: m.ToolName},
			{name: "isError", value: m.IsError},
		} {
			if isZeroField(field.value) {
				continue
			}
			if err := object.field(field.name, field.value); err != nil {
				return err
			}
		}
		return object.field("timestamp", m.Timestamp)
	}}.MarshalJSON()
}

func isZeroField(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == ""
	case *piUsage:
		return typed == nil
	case *bool:
		return typed == nil
	}
	return value == nil
}

func piSessionFileName(sessionID string, at time.Time) string {
	stamp := at.UTC().Format(time.RFC3339)
	stamp = strings.NewReplacer(":", "-", ".", "-").Replace(stamp)
	return fmt.Sprintf("%s_%s.jsonl", stamp, sessionID)
}

// PiProjectDir spells a working directory to match Pi's getDefaultSessionDirPath.
func PiProjectDir(cwd string) string {
	trimmed := strings.TrimLeft(cwd, `/\`)
	trimmed = strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(trimmed)
	return "--" + trimmed + "--"
}

func piMessageMillis(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.UTC().UnixMilli()
}
