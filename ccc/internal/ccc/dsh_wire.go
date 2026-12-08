package ccc

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/klauspost/compress/zstd"
)

// DSHTargetFormat names DSH 0.1.2-alpha.4's version-0 Zstandard-compressed JSONL event log under
// `<home>/sessions/<project-key>/<encoded-id>/session.jsonl.zstd`.
const DSHTargetFormat = "deepseek-harness-session-jsonl-zstd"

// DSHFormatVersion is the DSH runtime verified against generation-0 logs when no binary can be
// probed (`target_session.cli_version_source = "writer-pin"`).
const DSHFormatVersion = "0.1.2-alpha.4"

// dshSessionFormatVersion pins emitted logs to generation 0 (the generation DSH 0.1.2-alpha.4
// writes and loads); the inherited reader also parses generations 1-4.
const dshSessionFormatVersion = 0

const (
	dshSessionFileName = "session.jsonl.zstd"
	dshUnknownToolName = "unknown_tool"
	dshUnrecordedModel = "unrecorded"
)

// ErrDSHRelativeCwd reports a source whose recorded working directory is not absolute.
var ErrDSHRelativeCwd = errors.New("the source records a relative working directory, which DeepSeek Harness cannot file a session under")

func dshAbsolutePath(path string) bool {
	if filepath.IsAbs(path) || strings.HasPrefix(path, `/`) || strings.HasPrefix(path, `\`) {
		return true
	}
	return len(path) >= 3 &&
		(path[0] >= 'A' && path[0] <= 'Z' || path[0] >= 'a' && path[0] <= 'z') &&
		path[1] == ':' && (path[2] == '/' || path[2] == '\\')
}

func dshSourceProvider(source SourceIdentity) string {
	if provider := strings.TrimSpace(source.Provider); provider != "" {
		return provider
	}
	if agent := strings.TrimSpace(source.Agent); agent != "" {
		return agent
	}
	return dshUnrecordedModel
}

// DSHProjectDir matches DSH's `projectKey` spelling: separator/colon runs collapse to "-", other
// UTF-16 code units outside [A-Za-z0-9._-] escape as ~XXXX, leading dashes trim (empty -> "root"),
// and the slug truncates to 251 bytes.
func DSHProjectDir(cwd string) string {
	var readable strings.Builder
	separatorRun := false
	for _, code := range utf16.Encode([]rune(cwd)) {
		ch := byte(code)
		if code < 128 && (ch == '/' || ch == '\\' || ch == ':') {
			if !separatorRun {
				readable.WriteByte('-')
			}
			separatorRun = true
			continue
		}
		if code < 128 && ch != '~' &&
			(ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' ||
				ch >= '0' && ch <= '9' || ch == '.' || ch == '_' || ch == '-') {
			readable.WriteByte(ch)
		} else {
			fmt.Fprintf(&readable, "~%04X", code)
		}
		separatorRun = false
	}
	slug := strings.TrimLeft(readable.String(), "-")
	if slug == "" {
		slug = "root"
	}
	if len(slug) > 251 {
		slug = slug[:251]
	}
	return "--" + slug + "--"
}

func dshEncodeSegment(raw string) string {
	if raw == "." {
		return "~002E"
	}
	if raw == ".." {
		return "~002E~002E"
	}
	var out strings.Builder
	for _, code := range utf16.Encode([]rune(raw)) {
		ch := byte(code)
		if code < 128 &&
			(ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' ||
				ch >= '0' && ch <= '9' || ch == '.' || ch == '_' || ch == '-') {
			out.WriteByte(ch)
		} else {
			fmt.Fprintf(&out, "~%04X", code)
		}
	}
	return out.String()
}

type dshLogHeader struct {
	Type            string `json:"type"`
	Version         int    `json:"version"`
	ID              string `json:"id"`
	CreatedAt       int64  `json:"createdAt"`
	Cwd             string `json:"cwd,omitempty"`
	DelegationDepth int    `json:"delegationDepth"`
}

type dshLogEvent struct {
	Type      string `json:"type"`
	Seq       int64  `json:"seq"`
	Time      int64  `json:"time"`
	Data      any    `json:"data"`
	SurfaceOp string `json:"surfaceOp,omitempty"`
}

type dshTurnStart struct {
	Turn int `json:"turn"`
}

type dshTurnEnd struct {
	Turn   int           `json:"turn"`
	Reason dshTurnReason `json:"reason"`
}

type dshTurnReason struct {
	Kind string `json:"kind"`
}

type dshTurnStep struct {
	Turn int `json:"turn"`
	Step int `json:"step"`
}

type dshUserSource struct {
	Kind string `json:"kind"`
}

type dshModelSource struct {
	Kind     string `json:"kind"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type dshToolSource struct {
	Kind   string `json:"kind"`
	CallID string `json:"callId"`
}

type dshBlock struct {
	Type       string     `json:"type"`
	Text       string     `json:"text,omitempty"`
	ID         string     `json:"id,omitempty"`
	Name       string     `json:"name,omitempty"`
	Arguments  string     `json:"arguments,omitempty"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	Content    []dshBlock `json:"content,omitempty"`
	IsError    bool       `json:"isError,omitempty"`
}

type dshUserMessage struct {
	ID      string        `json:"id"`
	Role    string        `json:"role"`
	Source  dshUserSource `json:"source"`
	Content []dshBlock    `json:"content"`
}

type dshAssistantMessageBody struct {
	ID      string         `json:"id"`
	Role    string         `json:"role"`
	Source  dshModelSource `json:"source"`
	Content []dshBlock     `json:"content"`
}

type dshAssistantMessage struct {
	Turn    int                     `json:"turn"`
	Step    int                     `json:"step"`
	Message dshAssistantMessageBody `json:"message"`
}

type dshToolMessage struct {
	ID      string        `json:"id"`
	Role    string        `json:"role"`
	Source  dshToolSource `json:"source"`
	Content []dshBlock    `json:"content"`
}

type dshToolResult struct {
	Turn    int            `json:"turn"`
	Step    int            `json:"step"`
	Message dshToolMessage `json:"message"`
}

type dshToolCall struct {
	Turn      int    `json:"turn"`
	Step      int    `json:"step"`
	CallID    string `json:"callId"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type dshClock struct {
	last        int64
	substituted int
}

func (c *dshClock) next(at time.Time) int64 {
	millis := at.UTC().UnixMilli()
	if at.IsZero() || millis < 0 {
		millis = c.last
	} else if millis < c.last {
		c.substituted++
		millis = c.last
	}
	c.last = millis
	return millis
}

// compress writes DSH's two-frame Zstandard layout: frame 1 holds only the header line (required by
// DSH's reader), and frame 2 holds all event lines.
func (b *dshSessionBuilder) compress(startedAt time.Time) ([]byte, error) {
	header := dshLogHeader{
		Type:            "session",
		Version:         dshSessionFormatVersion,
		ID:              b.sessionID,
		CreatedAt:       startedAt.UnixMilli(),
		Cwd:             b.cwd,
		DelegationDepth: 0,
	}
	encodedHeader, err := json.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("encoding the DeepSeek Harness header: %w", err)
	}
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true), zstd.WithEncoderConcurrency(1))
	if err != nil {
		return nil, fmt.Errorf("preparing the session log compressor: %w", err)
	}
	defer encoder.Close()
	headerFrame := encoder.EncodeAll(append(encodedHeader, '\n'), nil)
	var eventsFrame []byte
	if b.events.Len() > 0 {
		eventsFrame = encoder.EncodeAll(b.events.Bytes(), nil)
	}
	out := make([]byte, 0, len(headerFrame)+len(eventsFrame))
	out = append(out, headerFrame...)
	out = append(out, eventsFrame...)
	return out, nil
}
