package ccc

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

// ErrNoTargetCwd reports a source session whose read recorded no working directory. Targets that
// resolve session IDs via cwd-derived project directories refuse conversion before writing, and so does
// the Codex writer when no caller directory stands in: a rollout's session metadata always records one,
// and Codex's own loader reads a metadata record without it as no session metadata at all.
var ErrNoTargetCwd = errors.New("the source session records no working directory")

// Conversion dispositions reported on every Loss row.
const (
	DispositionOmitted           = "omitted"
	DispositionCarriedWithCaveat = "carried-with-caveat"
	DispositionNarrowed          = "narrowed"
)

// Loss is one category of source evidence a conversion did not carry unchanged.
type Loss struct {
	Category    string `json:"category"`
	Disposition string `json:"disposition"`
	Count       int    `json:"count"`
	Detail      string `json:"detail"`
}

// Carried counts the evidence the writer put into the target.
type Carried struct {
	Messages             int `json:"messages"`
	UserMessages         int `json:"user_messages"`
	AssistantMessages    int `json:"assistant_messages"`
	ToolCalls            int `json:"tool_calls"`
	ToolResults          int `json:"tool_results"`
	CompactionBoundaries int `json:"compaction_boundaries"`
	Turns                int `json:"turns"`
	Bytes                int `json:"bytes"`
}

// TargetItemKind names one piece of evidence as it was written into the target for round-trip
// verification.
type TargetItemKind string

const (
	ItemUser               TargetItemKind = "user_message"
	ItemAssistant          TargetItemKind = "assistant_message"
	ItemToolCall           TargetItemKind = "tool_call"
	ItemToolResult         TargetItemKind = "tool_result"
	ItemCompactionBoundary TargetItemKind = "compaction_boundary"
	// ItemReasoning is one plaintext reasoning trace a target persists as its own renderable block (Pi's
	// and OMP's `thinking` block). It is the evidence for a record whose whole content is that trace,
	// which the dialogue kinds cannot state, and the round-trip comparison reads it back from the trace
	// the inherited reader projects from the installed message.
	ItemReasoning TargetItemKind = "reasoning_trace"
)

// TargetItem is one written piece of evidence verified during structural read-back.
type TargetItem struct {
	Kind           TargetItemKind `json:"kind"`
	Text           string         `json:"text,omitempty"`
	CallID         string         `json:"call_id,omitempty"`
	ToolName       string         `json:"tool_name,omitempty"`
	InputJSON      string         `json:"input_json,omitempty"`
	Status         string         `json:"-"`
	SourcePosition int            `json:"-"`
}

const defaultMaxToolNames = 12

// entryClock emits monotonic formatted timestamps and counts records whose recorded instant had to
// be clamped forward to the previous written timestamp.
type entryClock struct {
	last        time.Time
	layout      string
	substituted int
}

func newEntryClock(start time.Time, layout string) *entryClock {
	return &entryClock{last: start.UTC(), layout: layout}
}

func (c *entryClock) next(at time.Time) string {
	at = at.UTC()
	if at.IsZero() {
		at = c.last
	} else if at.Before(c.last) {
		c.substituted++
		at = c.last
	}
	c.last = at
	return at.Format(c.layout)
}

func substitutedRecordInstantsDetail() string {
	return "the read recorded an instant for each of these records, and the document does not hold " +
		"it: the target orders its records by the timestamp it writes, so a record whose own instant " +
		"precedes the instant already written is stamped with the previous written record's instant " +
		"instead -- an instant the read recorded for a record, never one this build invented -- and " +
		"the record's own instant is in the source session alone. The count is per written timestamp, " +
		"not per source record: a record the writer stamps as several entries (a turn context, a " +
		"response item and a view event for one message) carries the substituted instant on each of " +
		"them, and each of those written timestamps is counted"
}

// ledger tracks outstanding calls (for id-less result pairing) and distinct tool names in order.
type ledger struct {
	pendingCalls     map[string]struct{}
	foreignToolNames map[string]struct{}
	toolNameOrder    []string
}

func (l *ledger) solePendingCall() (string, bool) {
	if len(l.pendingCalls) != 1 {
		return "", false
	}
	for callID := range l.pendingCalls {
		return callID, true
	}
	return "", false
}

func (l *ledger) noteToolName(name string) {
	if l.foreignToolNames == nil {
		l.foreignToolNames = map[string]struct{}{}
	}
	if _, ok := l.foreignToolNames[name]; ok {
		return
	}
	l.foreignToolNames[name] = struct{}{}
	l.toolNameOrder = append(l.toolNameOrder, name)
}

// distinctCalls coalesces repeated non-empty call IDs within one message (such as Codex's per-file
// apply_patch projections) while leaving id-less calls distinct.
func distinctCalls[C any](message Message, project func(index int, call ToolCall) C, coalesced *int) []C {
	calls := make([]C, 0, len(message.ToolCalls))
	seen := make(map[string]struct{}, len(message.ToolCalls))
	for index, call := range message.ToolCalls {
		id := strings.TrimSpace(call.ToolUseID)
		if id != "" {
			if _, ok := seen[id]; ok {
				*coalesced++
				continue
			}
			seen[id] = struct{}{}
		}
		calls = append(calls, project(index, call))
	}
	return calls
}

func firstRecordedTime(messages []Message) time.Time {
	var first time.Time
	for _, message := range messages {
		if message.Timestamp.IsZero() {
			continue
		}
		if first.IsZero() || message.Timestamp.Before(first) {
			first = message.Timestamp
		}
	}
	return first.UTC()
}

func newUUIDV4() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

// derivedResultSummary exposes the archive's derived ResultContent summary as a ToolResult only
// when the call has no recorded result of its own.
func derivedResultSummary(call ToolCall, toolUseID string) (ToolResult, bool) {
	if strings.TrimSpace(call.ResultContent) == "" && call.ResultContentSize == 0 {
		return ToolResult{}, false
	}
	return ToolResult{
		ToolUseID:      toolUseID,
		ContentRaw:     call.ResultContent,
		ContentSize:    call.ResultContentSize,
		ContentDecoded: true,
	}, true
}

func callHasRecordedResult(results []ToolResult, callID string) bool {
	for _, result := range results {
		if result.ToolUseID == callID {
			return true
		}
	}
	return false
}

// resultText extracts carryable output text from a tool result and counts content blocks that the
// text channel cannot represent. Already-decoded results pass through verbatim so JSON string
// outputs keep their quotes.
func resultText(result ToolResult) (string, int) {
	if result.ContentDecoded {
		return result.ContentRaw, 0
	}
	blocks := unrepresentedResultBlocks(result.ContentRaw)
	if decoded := parser.DecodeContent(result.ContentRaw); decoded != "" {
		return decoded, blocks
	}
	if json.Valid([]byte(result.ContentRaw)) {
		return "", blocks
	}
	return result.ContentRaw, 0
}

func unrepresentedResultBlocks(raw string) int {
	var blocks []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil || blocks == nil {
		return 0
	}
	count := 0
	for _, block := range blocks {
		carried, holds := false, false
		for name, value := range block {
			if isJSONEmpty(value) {
				continue
			}
			switch strings.ToLower(name) {
			case "type", "cache_control":
			case "text", "result":
				carried = true
			default:
				holds = true
			}
		}
		if holds && !carried {
			count++
		}
	}
	return count
}

func isJSONEmpty(value json.RawMessage) bool {
	switch strings.TrimSpace(string(value)) {
	case "", "null", `""`, "[]", "{}":
		return true
	}
	return false
}

// compactJSON returns the compacted form of a JSON object, or "" for non-object or invalid JSON.
func compactJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed[0] != '{' || !json.Valid([]byte(trimmed)) {
		return ""
	}
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, []byte(trimmed)); err != nil {
		return ""
	}
	return buffer.String()
}

func flagCount(set bool) int {
	if set {
		return 1
	}
	return 0
}

func toolVocabularyDetail(order []string, maxNames int, inputWord string) string {
	names := append([]string(nil), order...)
	sort.Strings(names)
	if len(names) == 0 {
		return "no tool call was carried"
	}
	shown := names
	if len(shown) > maxNames {
		shown = shown[:maxNames]
	}
	return fmt.Sprintf(
		"tool calls keep the source's own tool names and recorded %s (%s%s); the target's own tool set "+
			"may not include them, and a resumed turn answers from them as history rather than replaying "+
			"them",
		inputWord, strings.Join(shown, ", "), moreNames(len(names)-len(shown)))
}

func malformedLinesLossDetail(fidelity Fidelity) string {
	detail := "every source line this read produced a message for was readable"
	if fidelity.MalformedLines > 0 {
		detail = "the provider's reader skipped these source line(s) as unreadable (invalid JSON, or a " +
			"line the reader would not read), so no message in this conversation stands for them and no " +
			"record here can carry what it could not read"
		if fidelity.Truncated {
			detail += "; the source file's last line was still being written when it was read (the " +
				"fidelity block's truncated flag), and it is one of them"
		}
	}
	return detail
}

func summaryTranscriptLossDetail(fidelity Fidelity) string {
	if fidelity.TranscriptFidelity == parser.TranscriptFidelitySummary {
		return "the provider classified this read as a summary transcript: the conversation carried here " +
			"is a degraded fallback standing in for a transcript the provider could not read in full, not " +
			"the session's recorded transcript"
	}
	return "the provider's own classification says this read is the session's recorded transcript"
}

func needsRetryLossDetail(fidelity Fidelity) string {
	if !fidelity.NeedsRetry {
		return "the provider's own classification says this read is current for its data version"
	}
	reason := ""
	if fidelity.RetryReason != "" {
		reason = " (" + fidelity.RetryReason + ")"
	}
	return "the provider classified this read as needing a retry" + reason + ": it returned the messages " +
		"it could read, which may not be the session's complete recorded history"
}

func moreNames(more int) string {
	if more <= 0 {
		return ""
	}
	return fmt.Sprintf(", +%d more", more)
}
