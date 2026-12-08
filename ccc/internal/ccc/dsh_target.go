package ccc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/klauspost/compress/zstd"
	"go.kenn.io/agentsview/internal/parser"
)

// DSHTargetFormat names the on-disk format a DeepSeek Harness target session is written in: the
// version-0 JSONL event log the harness keeps under <home>/sessions/<project-key>/<encoded-id>/, whose
// records DSH Zstandard-compresses into `session.jsonl.zstd`. It is the format DSH 0.1.2-alpha.4
// itself writes and loads, and the one the inherited AgentsView DeepSeek Harness reader parses.
const DSHTargetFormat = "deepseek-harness-session-jsonl-zstd"

// DSHFormatVersion is the DSH runtime this writer's version-0 format was verified against. A session
// log records no harness version beyond its format version, so a probe that cannot say which binary
// answered reports this pin (target_session.cli_version_source = "writer-pin").
const DSHFormatVersion = "0.1.2-alpha.4"

// dshSessionFormatVersion is the generation every converted log carries. Released DSH generations are
// 0 through 4 (the inherited reader reads all five); this writer writes generation zero only, because
// that is the generation the tested runtime writes and loads, and a newer generation's event shapes are
// not this build's to invent.
const dshSessionFormatVersion = 0

const (
	dshSessionFileName = "session.jsonl.zstd"
	dshUnknownToolName = "unknown_tool"
	dshUnrecordedModel = "unrecorded"
)

// dshFormatLimits states what this target format cannot express at all, so a consumer reads them as
// capabilities of the pair rather than as this run's omissions.
func dshFormatLimits() []FormatLimit {
	return []FormatLimit{
		{
			Category: "resume_interface",
			Detail: "DSH 0.1.2-alpha.4 exposes native resume through its ACP stdio profile " +
				"(`dsh --profile acp`, then the `session/resume` request); no shipped profile accepts a " +
				"resume flag, so the printed command starts the server that owns the session and an ACP " +
				"client sends the session id. The load and resume verifications drive exactly that " +
				"protocol",
		},
		{
			Category: "request_header_context",
			Detail: "a DSH log records each request's header (system prompt, tool schemas and sampling " +
				"configuration) in its own `request/header` events. Those belong to the requests the " +
				"source harness made and cannot travel; the resumed turn appends the target home's own " +
				"header",
		},
		{
			Category: "message_model_attribution",
			Detail: "an assistant record's source names the route and model that produced that message, " +
				"as the read answered them; it is not a binding the harness restores. The resumed " +
				"turn's model comes from the target home's configuration, and a source message that " +
				"recorded no model is written with the placeholder `unrecorded` (counted under " +
				"model_attribution_absent)",
		},
		{
			Category: "replay",
			Detail: "carried tool calls and results are history: the harness does not replay them, and " +
				"a resumed turn is free to run its own tools",
		},
	}
}

// DSHTargetOptions configures one conversion. SessionID and CLIVersion are normally left empty: the
// identity must be fresh, and the version is probed or pinned by the caller.
// ErrDSHRelativeCwd reports a source whose recorded working directory is not absolute. The harness's
// session header and resume request both require one, so a log written from a relative spelling would
// be refused by the harness it is meant for.
var ErrDSHRelativeCwd = errors.New("the source records a relative working directory, which DeepSeek Harness cannot file a session under")

// dshAbsolutePath is the harness header's own absolute-path rule: a native absolute path, a POSIX
// root-relative spelling, or a Windows drive letter followed by a slash or backslash.
func dshAbsolutePath(path string) bool {
	if filepath.IsAbs(path) || strings.HasPrefix(path, `/`) || strings.HasPrefix(path, `\`) {
		return true
	}
	return len(path) >= 3 &&
		(path[0] >= 'A' && path[0] <= 'Z' || path[0] >= 'a' && path[0] <= 'z') &&
		path[1] == ':' && (path[2] == '/' || path[2] == '\\')
}

type DSHTargetOptions struct {
	// SessionID is the target session's identity: the log's header id and its own directory. Empty
	// means "generate a fresh UUID v4", which is what the harness's own sessions are named.
	SessionID string
	// CLIVersion is the harness version the report names.
	CLIVersion string
	// Now is the conversion instant, used for identities and for a source that recorded no times.
	Now time.Time
	// MaxToolNames bounds how many distinct tool names the report spells out.
	MaxToolNames int
}

// DSHSessionLog is one converted target session, in memory and ready to install. Data is the exact
// byte string the harness reads (Zstandard frames), and Items is what the writer placed in it, for the
// structural read-back.
type DSHSessionLog struct {
	SessionID  string       `json:"session_id"`
	CLIVersion string       `json:"cli_version"`
	FileName   string       `json:"file_name"`
	Directory  string       `json:"directory"`
	Cwd        string       `json:"cwd,omitempty"`
	StartedAt  time.Time    `json:"started_at,omitempty"`
	Data       []byte       `json:"-"`
	Items      []TargetItem `json:"-"`
	Carried    Carried      `json:"carried"`
	Losses     []Loss       `json:"losses"`
}

// convertToDSHTarget is this route's conversion entry.
func convertToDSHTarget(bound boundSource, in targetConvertInput) (convertedTarget, error) {
	conv := bound.snapshot()
	session, err := ConvertToDSHSession(conv, DSHTargetOptions{
		CLIVersion:   in.CLIVersion,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:        session.SessionID,
		FileName:  session.FileName,
		Directory: session.Directory,
		Cwd:       session.Cwd,
		StartedAt: session.StartedAt,
		Data:      session.Data,
		Carried:   session.Carried,
		Losses:    session.Losses,
		Raw:       session,
	}, nil
}

// ConvertToDSHSession turns a Conversation into a DSH version-0 session log: a fresh identity, the
// harness's own turn and step envelope, one user or assistant message per source record the format can
// express, and each tool call beside the recorded result in the step that made it. It writes no file;
// installation is the caller's step (InstallDSHSession).
//
// The source's recorded working directory is required: DSH files a session under a directory spelled
// from that path and its resume request has to name it, so a session written without one could not be
// resumed from where it was installed.
func ConvertToDSHSession(conv Conversation, opts DSHTargetOptions) (DSHSessionLog, error) {
	cwd := conv.Source.Cwd
	if strings.TrimSpace(cwd) == "" {
		return DSHSessionLog{}, ErrNoTargetCwd
	}
	if !dshAbsolutePath(cwd) {
		return DSHSessionLog{}, fmt.Errorf("%w: %q", ErrDSHRelativeCwd, cwd)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	if opts.MaxToolNames <= 0 {
		opts.MaxToolNames = defaultMaxToolNames
	}
	sessionID := strings.TrimSpace(opts.SessionID)
	if sessionID == "" {
		generated, err := newUUIDV4()
		if err != nil {
			return DSHSessionLog{}, fmt.Errorf("generating a target session id: %w", err)
		}
		sessionID = generated
	}
	cliVersion := strings.TrimSpace(opts.CLIVersion)
	if cliVersion == "" {
		cliVersion = DSHFormatVersion
	}
	startedAt := conv.Source.FileModified.UTC()
	if startedAt.IsZero() || startedAt.UnixMilli() < 0 {
		startedAt = now
	}
	if first := firstRecordedTime(conv.Messages); !first.IsZero() && first.Before(startedAt) {
		startedAt = first
	}
	if startedAt.UnixMilli() < 0 {
		startedAt = now
	}
	builder := &dshSessionBuilder{
		sessionID:      sessionID,
		cwd:            cwd,
		cliVersion:     cliVersion,
		provider:       dshSourceProvider(conv.Source),
		clock:          &dshClock{last: startedAt.UnixMilli()},
		sourceFidelity: conv.Fidelity,
		opts:           opts,
		writtenCalls:   map[string]struct{}{},
		writtenResults: map[string]struct{}{},
		pendingCalls:   map[string]struct{}{},
		nextTurn:       1,
		nextStep:       1,
	}
	builder.encoder = json.NewEncoder(&builder.events)
	builder.encoder.SetEscapeHTML(false)
	builder.writeConversation(conv)
	if builder.err != nil {
		return DSHSessionLog{}, builder.err
	}
	data, err := builder.compress(startedAt)
	if err != nil {
		return DSHSessionLog{}, err
	}
	carried := builder.carried
	carried.Bytes = len(data)
	return DSHSessionLog{
		SessionID:  sessionID,
		CLIVersion: cliVersion,
		FileName:   dshSessionFileName,
		Directory:  DSHProjectDir(cwd) + "/" + dshEncodeSegment(sessionID),
		Cwd:        cwd,
		StartedAt:  startedAt,
		Data:       data,
		Items:      builder.items,
		Carried:    carried,
		Losses:     builder.losses(),
	}, nil
}

// dshSourceProvider is the provider label a converted message's provenance names: the read's own
// provider identity, never an endpoint this build invented. DSH's message source answers which route
// produced the words; the model the resumed turn runs under comes from the target home's configuration.
func dshSourceProvider(source SourceIdentity) string {
	if provider := strings.TrimSpace(source.Provider); provider != "" {
		return provider
	}
	if agent := strings.TrimSpace(source.Agent); agent != "" {
		return agent
	}
	return dshUnrecordedModel
}

// DSHProjectDir spells a working directory the way DSH files its sessions: separators and drive colons
// collapse into one dash, code units outside [A-Za-z0-9._-] are escaped as ~XXXX over UTF-16 code units,
// the leading dashes are dropped (an empty slug reads "root"), and the slug is bounded to 251 bytes.
// The rule is DSH's own (`projectKey` in its session-persistence-jsonl package), restated because the
// inherited reader only decodes this directory and a writer has to produce it.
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

// dshEncodeSegment spells one session id as a single safe path segment the way DSH does: [A-Za-z0-9._-]
// stay literal and every other UTF-16 code unit becomes ~XXXX; "." and ".." are escaped whole.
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

// dshLogHeader is the first line of a version-0 log. Field order is this struct's order.
type dshLogHeader struct {
	Type            string `json:"type"`
	Version         int    `json:"version"`
	ID              string `json:"id"`
	CreatedAt       int64  `json:"createdAt"`
	Cwd             string `json:"cwd,omitempty"`
	DelegationDepth int    `json:"delegationDepth"`
}

// dshLogEvent is one event line's envelope. surfaceOp is written only on the three surface kinds.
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

// dshBlock is one content block. Text, a tool call and a tool result are one shape each, so a block
// never carries another kind's members.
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

// dshClock hands out the millisecond instants DSH records, never going backwards: a source whose
// records are unordered would otherwise write a log whose times contradict its own order.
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

// dshToolResultPlan is what the pre-pass established about one recorded result: the text this writer
// would write, and whether that text is evidence at all.
type dshToolResultPlan struct {
	text     string
	writable bool
}

type dshResultLocation struct {
	message int
	result  int
}

// dshSessionBuilder accumulates the log's events and the report while it walks the document.
type dshSessionBuilder struct {
	events     bytes.Buffer
	encoder    *json.Encoder
	sessionID  string
	cwd        string
	cliVersion string
	provider   string
	clock      *dshClock
	opts       DSHTargetOptions

	seq              int64
	openTurn         int
	openStep         int
	nextTurn         int
	nextStep         int
	turnHasAssistant bool
	stepHasAssistant bool

	items   []TargetItem
	carried Carried
	ledger
	writtenCalls   map[string]struct{}
	writtenResults map[string]struct{}

	// plans holds what the pre-pass answered for each record's results; firstByCall names the first
	// record a call's result was read on, which decides whether the call is written at all.
	plans       [][]dshToolResultPlan
	firstByCall map[string]dshResultLocation
	// startIndex is the first record this conversion writes: a source compaction boundary makes the
	// records before it inactive history the target must not revive.
	startIndex int

	err            error
	sourceFidelity Fidelity

	lossReasoning         int
	lossSidechain         int
	lossSystem            int
	lossToolRole          int
	lossUnclassified      int
	lossEmptyUser         int
	lossEmptyAssistant    int
	lossWhitespace        int
	lossNonDialogue       int
	lossUnpairedResults   int
	lossUnpairedCalls     int
	lossEmptyResults      int
	lossWhitespaceResult  int
	lossResultBlocks      int
	lossUnresolvedResult  int
	lossStatuses          int
	lossEmptyInputs       int
	lossGeneratedIDs      int
	lossCoalesced         int
	lossSubagentLinks     int
	lossResultSources     int
	lossResultFallbacks   int
	lossResultInstants    int
	lossModels            int
	lossPreBoundary       int
	lossBoundaries        int
	lossInactiveBranch    int
	lossUnresolvedParents int
	lossEmptySummary      int
	lossUnrepresentable   int
	lossUnresolved        int
	lossUnprojected       int
}

func (b *dshSessionBuilder) writeConversation(conv Conversation) {
	line := loweredLine(conv.Messages, conv.Source.Provider)
	b.lossUnresolvedParents = line.unresolved
	b.planResults(conv.Messages, line.inactive)
	for index, message := range conv.Messages {
		if index < b.startIndex {
			continue
		}
		if line.inactive[index] {
			b.lossInactiveBranch++
			continue
		}
		b.writeMessage(index, message)
	}
	b.closeTurn()
}

// planResults answers, before anything is written, which calls have a result this format can hold,
// where each result was read, and whether the result can still reach the step the call opened. A call
// is written only when its outcome has writable text on a record the walk will write: a resumed
// history must not open a tool call no result answers, inventing one is forbidden, and a result the
// source's own relations place off the active line is not this call's outcome.
func (b *dshSessionBuilder) planResults(messages []Message, inactive []bool) {
	b.plans = make([][]dshToolResultPlan, len(messages))
	b.firstByCall = map[string]dshResultLocation{}
	lastBoundary := -1
	for index, message := range messages {
		if inactive[index] || message.IsSidechain {
			continue
		}
		if message.IsCompactBoundary {
			lastBoundary = index
			b.lossBoundaries++
		}
	}
	if lastBoundary >= 0 {
		b.startIndex = lastBoundary + 1
		if strings.TrimSpace(messages[lastBoundary].Content) == "" {
			b.lossEmptySummary++
		}
	}
	callFirst := map[string]int{}
	for index, message := range messages {
		if index < b.startIndex || inactive[index] || message.IsSidechain {
			continue
		}
		for _, call := range message.ToolCalls {
			id := strings.TrimSpace(call.ToolUseID)
			if id == "" {
				continue
			}
			if _, seen := callFirst[id]; !seen {
				callFirst[id] = index
			}
		}
	}
	for index, message := range messages {
		if index < b.startIndex {
			if !inactive[index] && !message.IsSidechain && !message.IsCompactBoundary {
				b.lossPreBoundary++
			}
			continue
		}
		if inactive[index] || message.IsSidechain {
			continue
		}
		b.plans[index] = make([]dshToolResultPlan, len(message.ToolResults))
		for resultIndex, result := range message.ToolResults {
			text, blocks := resultText(result)
			b.lossResultBlocks += blocks
			if result.PersistedOutputUnresolved {
				text = ""
			}
			plan := dshToolResultPlan{text: text, writable: strings.TrimSpace(text) != ""}
			b.plans[index][resultIndex] = plan
			id := strings.TrimSpace(result.ToolUseID)
			if id == "" || !plan.writable {
				continue
			}
			callIndex, called := callFirst[id]
			if !called || callIndex >= index || !dshResultReachesStep(messages, inactive, callIndex, index) {
				continue
			}
			if _, seen := b.firstByCall[id]; !seen {
				b.firstByCall[id] = dshResultLocation{message: index, result: resultIndex}
			}
		}
	}
}

// dshResultReachesStep reports whether a result on resultIndex is still written into the step the call
// on callIndex opened. The walk closes a step when a later model output arrives, and a user message
// with dialogue closes the turn after its own results are placed; a record in between that would close
// the step makes the result unrepresentable here, not a dangling call.
func dshResultReachesStep(messages []Message, inactive []bool, callIndex, resultIndex int) bool {
	for index := callIndex + 1; index < resultIndex; index++ {
		if inactive[index] || messages[index].IsSidechain {
			continue
		}
		message := messages[index]
		if message.IsSystem {
			continue
		}
		switch parser.RoleType(message.Role) {
		case parser.RoleAssistant:
			return false
		case parser.RoleUser:
			if strings.TrimSpace(dialogueOf(message).Text) != "" {
				return false
			}
		}
	}
	if resultIndex > callIndex && resultIndex < len(messages) && !inactive[resultIndex] && !messages[resultIndex].IsSystem {
		carrier := messages[resultIndex]
		if parser.RoleType(carrier.Role) == parser.RoleAssistant &&
			(strings.TrimSpace(dialogueOf(carrier).Text) != "" || len(carrier.ToolCalls) > 0) {
			return false
		}
	}
	return true
}

func (b *dshSessionBuilder) writeMessage(index int, message Message) {
	if message.IsSidechain {
		b.lossSidechain++
		return
	}
	role := parser.RoleType(message.Role)
	dialogue := dialogueOf(message)
	if role == parser.RoleAssistant && !message.IsSystem {
		b.writeAssistant(index, message, dialogue)
		return
	}
	// Results travel before this record's own dialogue: the harness's surface keeps a step's results
	// in the step that made the calls.
	b.writeResults(index, message)
	if message.IsSystem {
		if dialogue.Text != "" || message.Content != "" {
			b.lossSystem++
		}
		if len(message.ToolCalls) > 0 {
			b.lossUnrepresentable += len(message.ToolCalls)
		}
		return
	}
	if role != parser.RoleUser {
		if role == parser.RoleTool {
			b.lossToolRole++
		} else {
			b.lossUnclassified++
		}
		if len(message.ToolCalls) > 0 {
			b.lossUnrepresentable += len(message.ToolCalls)
		}
		return
	}
	if len(message.ToolResults) == 0 && len(message.ToolCalls) == 0 &&
		strings.TrimSpace(message.Thinking) != "" && strings.TrimSpace(dialogue.Text) == "" &&
		dialogue.State != dialogueUnestablished {
		b.lossReasoning++
		return
	}
	if strings.TrimSpace(message.Thinking) != "" {
		b.lossReasoning++
	}
	switch dialogueLossOf(dialogue) {
	case dialogueLossUnresolved:
		b.lossUnresolved++
		return
	case dialogueLossUnprojected:
		b.lossUnprojected++
	}
	text := dialogue.Text
	if text != "" && strings.TrimSpace(text) == "" {
		b.lossWhitespace++
		return
	}
	if text != "" {
		b.userMessage(text, message.Timestamp)
		return
	}
	if len(message.ToolResults) > 0 {
		return
	}
	if strings.TrimSpace(message.Content) == "" {
		b.lossEmptyUser++
		return
	}
	b.lossNonDialogue++
}

// writeAssistant writes one source model output as one DSH step: each assistant record is one model
// call, which is what a step is.
func (b *dshSessionBuilder) writeAssistant(index int, message Message, dialogue recordDialogue) {
	if strings.TrimSpace(message.Thinking) != "" {
		b.lossReasoning++
	}
	text := dialogue.Text
	switch dialogueLossOf(dialogue) {
	case dialogueLossUnresolved:
		b.lossUnresolved++
		text = ""
	case dialogueLossUnprojected:
		b.lossUnprojected++
	}
	if text != "" && strings.TrimSpace(text) == "" {
		b.lossWhitespace++
		text = ""
	}
	if len(message.ToolResults) == 0 && len(message.ToolCalls) == 0 && text == "" &&
		dialogueLossOf(dialogue) != dialogueLossUnresolved {
		b.lossEmptyAssistant++
		return
	}
	calls := b.writableCalls(index, message)
	// A record that carries only results is the next half of the open step, not a new model output:
	// write into the step that made the calls before any close, or the call would stay unanswered.
	if text == "" && len(calls) == 0 && len(message.ToolResults) > 0 {
		b.writeResults(index, message)
		if len(b.pendingCalls) == 0 {
			b.closeStep()
		}
		return
	}
	if text == "" && len(calls) == 0 && len(message.ToolResults) == 0 {
		if dialogueLossOf(dialogue) != dialogueLossUnresolved {
			b.lossEmptyAssistant++
		}
		return
	}
	if b.stepHasAssistant {
		b.closeStep()
	}
	b.ensureStep()
	blocks := make([]dshBlock, 0, 1+len(calls))
	if text != "" {
		blocks = append(blocks, dshBlock{Type: "text", Text: text})
	}
	for _, entry := range calls {
		blocks = append(blocks, dshBlock{
			Type: "tool-call", ID: entry.callID, Name: entry.name, Arguments: entry.arguments,
		})
	}
	if len(blocks) == 0 {
		b.lossEmptyAssistant++
		return
	}
	if strings.TrimSpace(message.Model) == "" {
		b.lossModels++
	}
	b.writeEvent("assistant/message", b.clock.next(message.Timestamp), true, dshAssistantMessage{
		Turn: b.openTurn,
		Step: b.openStep,
		Message: dshAssistantMessageBody{
			ID:      b.newUUID(),
			Role:    "assistant",
			Source:  dshModelSource{Kind: "model", Provider: b.provider, Model: b.modelOf(message)},
			Content: blocks,
		},
	})
	b.carried.Messages++
	b.carried.AssistantMessages++
	if text != "" {
		b.items = append(b.items, TargetItem{Kind: ItemAssistant, Text: text})
	}
	b.turnHasAssistant = true
	b.stepHasAssistant = true
	for _, entry := range calls {
		b.writeEvent("tool/call", b.clock.next(message.Timestamp), false, dshToolCall{
			Turn: b.openTurn, Step: b.openStep, CallID: entry.callID,
			Name: entry.name, Arguments: entry.arguments,
		})
		b.pendingCalls[entry.callID] = struct{}{}
		b.carried.ToolCalls++
		b.items = append(b.items, TargetItem{
			Kind: ItemToolCall, CallID: entry.callID, ToolName: entry.name, InputJSON: entry.arguments,
		})
	}
	b.writeResults(index, message)
	if len(b.pendingCalls) == 0 {
		b.closeStep()
	}
}

// writeResults places the results a record carries into the step that made their calls. A result with
// no pending call is counted and never given a call it did not have.
func (b *dshSessionBuilder) writeResults(index int, message Message) {
	for resultIndex, result := range message.ToolResults {
		id := strings.TrimSpace(result.ToolUseID)
		if id == "" {
			pending, ok := b.solePendingCall()
			if !ok {
				b.lossUnpairedResults++
				continue
			}
			id = pending
		}
		plan := b.plans[index][resultIndex]
		if !plan.writable {
			switch {
			case result.PersistedOutputUnresolved:
				b.lossUnresolvedResult++
			case plan.text == "":
				b.lossEmptyResults++
			default:
				b.lossWhitespaceResult++
			}
			continue
		}
		if location, first := b.firstByCall[id]; first && location.message != index {
			b.lossUnpairedResults++
			continue
		}
		b.writeResult(id, result, plan.text, message.Timestamp)
	}
}

func (b *dshSessionBuilder) writeResult(callID string, result ToolResult, text string, at time.Time) {
	if b.openStep == 0 {
		b.lossUnpairedResults++
		return
	}
	if _, pending := b.pendingCalls[callID]; !pending {
		b.lossUnpairedResults++
		return
	}
	if _, done := b.writtenResults[callID]; done {
		b.lossUnpairedResults++
		return
	}
	if strings.TrimSpace(result.Source) != "" {
		b.lossResultSources++
	}
	if result.Timestamp.IsZero() {
		b.lossResultFallbacks++
	} else if !result.Timestamp.Equal(at) {
		b.lossResultInstants++
	}
	block := dshBlock{Type: "tool-result", ToolCallID: callID, Content: []dshBlock{{Type: "text", Text: text}}}
	if status := strings.ToLower(strings.TrimSpace(result.Status)); status != "" {
		switch status {
		case "errored", "error", "failed", "failure":
			block.IsError = true
		default:
			b.lossStatuses++
		}
	}
	b.writeEvent("tool/result", b.clock.next(at), true, dshToolResult{
		Turn: b.openTurn, Step: b.openStep,
		Message: dshToolMessage{
			ID: b.newUUID(), Role: "user",
			Source:  dshToolSource{Kind: "tool", CallID: callID},
			Content: []dshBlock{block},
		},
	})
	delete(b.pendingCalls, callID)
	b.writtenResults[callID] = struct{}{}
	b.carried.ToolResults++
	b.items = append(b.items, TargetItem{Kind: ItemToolResult, CallID: callID, Text: text})
}

type dshCallEntry struct {
	callID    string
	name      string
	arguments string
}

// writableCalls answers the calls of one record this writer will place, in the record's order: a call
// whose recorded result has no writable text is omitted and counted, rather than opening a call the
// resumed provider would see unanswered.
func (b *dshSessionBuilder) writableCalls(index int, message Message) []dshCallEntry {
	projected := distinctCalls(message, func(callIndex int, call ToolCall) struct {
		index int
		call  ToolCall
	} {
		return struct {
			index int
			call  ToolCall
		}{index: callIndex, call: call}
	}, &b.lossCoalesced)
	entries := make([]dshCallEntry, 0, len(projected))
	for _, entry := range projected {
		callID := strings.TrimSpace(entry.call.ToolUseID)
		if callID == "" {
			b.lossUnpairedCalls++
			continue
		}
		if _, written := b.writtenCalls[callID]; written {
			b.lossCoalesced++
			continue
		}
		location, paired := b.firstByCall[callID]
		if !paired || !b.plans[location.message][location.result].writable {
			b.lossUnpairedCalls++
			continue
		}
		name := strings.TrimSpace(entry.call.Name)
		if name == "" {
			name = dshUnknownToolName
		}
		b.noteToolName(name)
		if strings.TrimSpace(entry.call.SubagentSessionID) != "" {
			b.lossSubagentLinks++
		}
		arguments := compactJSON(entry.call.InputJSON)
		if arguments == "" {
			arguments = "{}"
			b.lossEmptyInputs++
		}
		b.writtenCalls[callID] = struct{}{}
		entries = append(entries, dshCallEntry{callID: callID, name: name, arguments: arguments})
	}
	return entries
}

func (b *dshSessionBuilder) userMessage(text string, at time.Time) {
	if b.openTurn != 0 && b.turnHasAssistant {
		b.closeTurn()
	}
	b.ensureStep()
	b.writeEvent("user/message", b.clock.next(at), true, dshUserMessage{
		ID:      b.newUUID(),
		Role:    "user",
		Source:  dshUserSource{Kind: "user"},
		Content: []dshBlock{{Type: "text", Text: text}},
	})
	b.carried.Messages++
	b.carried.UserMessages++
	b.items = append(b.items, TargetItem{Kind: ItemUser, Text: text})
}

func (b *dshSessionBuilder) modelOf(message Message) string {
	if model := strings.TrimSpace(message.Model); model != "" {
		return model
	}
	return dshUnrecordedModel
}

func (b *dshSessionBuilder) ensureTurn() {
	if b.openTurn != 0 {
		return
	}
	b.openTurn = b.nextTurn
	b.nextTurn++
	b.nextStep = 1
	b.turnHasAssistant = false
	b.writeEvent("turn/start", b.clock.next(time.Time{}), false, dshTurnStart{Turn: b.openTurn})
}

func (b *dshSessionBuilder) ensureStep() {
	if b.openStep != 0 {
		return
	}
	b.ensureTurn()
	b.openStep = b.nextStep
	b.nextStep++
	b.stepHasAssistant = false
	b.writeEvent("step/start", b.clock.next(time.Time{}), false, dshTurnStep{Turn: b.openTurn, Step: b.openStep})
}

func (b *dshSessionBuilder) closeStep() {
	if b.openStep == 0 {
		return
	}
	if len(b.pendingCalls) > 0 {
		b.lossUnpairedCalls += len(b.pendingCalls)
		clear(b.pendingCalls)
	}
	b.writeEvent("step/end", b.clock.next(time.Time{}), false, dshTurnStep{Turn: b.openTurn, Step: b.openStep})
	b.openStep = 0
	b.stepHasAssistant = false
}

func (b *dshSessionBuilder) closeTurn() {
	b.closeStep()
	if b.openTurn == 0 {
		return
	}
	b.writeEvent("turn/end", b.clock.next(time.Time{}), false, dshTurnEnd{
		Turn: b.openTurn, Reason: dshTurnReason{Kind: "completed"},
	})
	b.carried.Turns++
	b.openTurn = 0
}

// writeEvent appends one event line. DSH's surface operations are the string "append" for ordinary
// messages; log-only events carry none.
func (b *dshSessionBuilder) writeEvent(kind string, at int64, surface bool, data any) {
	event := dshLogEvent{Type: kind, Seq: b.seq, Time: at, Data: data}
	if surface {
		event.SurfaceOp = "append"
	}
	b.seq++
	if err := b.encoder.Encode(event); err != nil && b.err == nil {
		b.err = fmt.Errorf("encoding the DeepSeek Harness event log: %w", err)
	}
}

func (b *dshSessionBuilder) newUUID() string {
	generated, err := newUUIDV4()
	if err != nil {
		if b.err == nil {
			b.err = fmt.Errorf("generating a record id: %w", err)
		}
		return "00000000-0000-4000-8000-000000000000"
	}
	return generated
}

// compress answers the target's physical log: a first Zstandard frame holding exactly the header line,
// then one frame holding the event lines. DSH's own reader requires the header alone in the first frame.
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

func (b *dshSessionBuilder) losses() []Loss {
	toolDetail := toolVocabularyDetail(b.toolNameOrder, b.opts.MaxToolNames, "argument strings")
	preBoundaryDetail := "no compaction boundary was carried"
	if b.lossBoundaries > 0 {
		preBoundaryDetail = "the source recorded a compaction boundary, which DSH expresses by replacing " +
			"ranges of its own surface; this writer does not synthesize that replacement, so records " +
			"before the last boundary are not written and the resumed session starts at the first " +
			"record the boundary left active. Reviving them as ordinary history would present " +
			"deliberately inactive records as the conversation the source resumes"
	}
	losses := []Loss{
		{
			Category: "reasoning_text", Disposition: DispositionOmitted, Count: b.lossReasoning,
			Detail: "the target records reasoning as its provider's own trace; writing the source's " +
				"persisted reasoning as a DSH reasoning block would present it as the target provider's " +
				"own artifact",
		},
		{
			Category: "sidechain_messages", Disposition: DispositionOmitted, Count: b.lossSidechain,
			Detail: "a subagent's turn recorded in the same transcript; the target has no subagent " +
				"attribution for a flat message, and writing it as the conversation's own turn would " +
				"state that the main agent said it",
		},
		{
			Category: "inactive_branch_records", Disposition: DispositionOmitted, Count: b.lossInactiveBranch,
			Detail: "the source's own relations record these turns as a branch the conversation left: " +
				"no later record descends from them, so the source's own loader does not build context " +
				"from them. This target's log is one linear sequence with no parent relation, and a " +
				"record written into it becomes part of the conversation a resumed turn reads, so the " +
				"branch is omitted rather than revived as active history; it remains in the source " +
				"session and can be converted on demand like any other history",
		},
		{
			Category: "unresolved_source_parents", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossUnresolvedParents,
			Detail: "a relation the read could not place exactly, so a record's place on this line is " +
				"this conversion's reading (a parent the read does not hold, a result's descendant " +
				"resolved to its visible ancestor, or a record with an identity and no parent); each " +
				"such record is still written, and the count names that its own place is not the one " +
				"this line was built from",
		},
		{
			Category: "system_records", Disposition: DispositionOmitted, Count: b.lossSystem,
			Detail: "the target's system and developer messages are its own; a provider's bookkeeping " +
				"text is not written as either. Tool evidence on such a record travels as the tool " +
				"events it is",
		},
		{
			Category: "tool_role_messages", Disposition: DispositionOmitted, Count: b.lossToolRole,
			Detail: "a record whose own role is tool has no dialogue shape here; its results are " +
				"written as the tool-result events they are",
		},
		{
			Category: "unclassified_role_messages", Disposition: DispositionOmitted, Count: b.lossUnclassified,
			Detail: "the source wrote a role this format has no message for",
		},
		{
			Category: "empty_user_messages", Disposition: DispositionOmitted, Count: b.lossEmptyUser,
			Detail: "a user record with no dialogue and no tool evidence has no message to write",
		},
		{
			Category: "empty_assistant_messages", Disposition: DispositionOmitted, Count: b.lossEmptyAssistant,
			Detail: "an assistant record with no dialogue and no writable tool call has no message",
		},
		{
			Category: "whitespace_only_dialogue", Disposition: DispositionOmitted, Count: b.lossWhitespace,
			Detail: "text that is only whitespace reads as no message to the target's own reader",
		},
		{
			Category: "non_dialogue_content", Disposition: DispositionOmitted, Count: b.lossNonDialogue,
			Detail: "a user record whose text the source itself classified as not dialogue; writing it " +
				"as the user's turn would state that the user said the tool's words",
		},
		{
			Category: "unrepresentable_record_content", Disposition: DispositionOmitted,
			Count: b.lossUnrepresentable,
			Detail: "tool calls or dialogue recorded on a record that has no assistant message in this " +
				"format; they are omitted rather than attributed to a role that did not write them",
		},
		{
			Category: "unpaired_tool_results", Disposition: DispositionOmitted, Count: b.lossUnpairedResults,
			Detail: "a result with no call pending in the open step: DSH records a result inside the " +
				"step that made the call, and inventing the call would fabricate an invocation",
		},
		{
			Category: "unpaired_tool_calls", Disposition: DispositionOmitted, Count: b.lossUnpairedCalls,
			Detail: "a recorded call whose result has no writable text (or no result) is omitted: " +
				"writing it would open a tool call the resumed provider sees unanswered, and writing a " +
				"result would fabricate an output",
		},
		{
			Category: "empty_tool_results", Disposition: DispositionOmitted, Count: b.lossEmptyResults,
			Detail: "a result recorded with no output text; the call it answered is counted under " +
				"unpaired_tool_calls",
		},
		{
			Category: "whitespace_only_tool_results", Disposition: DispositionOmitted,
			Count:  b.lossWhitespaceResult,
			Detail: "output text that is only whitespace is carried as no text",
		},
		{
			Category: "unrepresentable_result_blocks", Disposition: DispositionOmitted,
			Count:  b.lossResultBlocks,
			Detail: "content blocks in a result the target's text channel cannot carry",
		},
		{
			Category: "unresolved_tool_outputs", Disposition: DispositionOmitted,
			Count: b.lossUnresolvedResult,
			Detail: "the source reader could not read the result's persisted output, so its placeholder " +
				"is not presented as the tool's output",
		},
		{
			Category: "tool_result_statuses", Disposition: DispositionOmitted, Count: b.lossStatuses,
			Detail: "DSH's tool-result block has an error flag and no status word; a status with no " +
				"error meaning is omitted while the output text travels",
		},
		{
			Category: "empty_tool_inputs", Disposition: DispositionCarriedWithCaveat, Count: b.lossEmptyInputs,
			Detail: "a call recorded without an input object is written with an empty object so its " +
				"identity and pairing survive",
		},
		{
			Category: "coalesced_tool_call_projections", Disposition: DispositionOmitted,
			Count: b.lossCoalesced,
			Detail: "the source read recorded one call more than once (a projected multi-file call); " +
				"the target keeps one call per id",
		},
		{
			Category: "subagent_session_links", Disposition: DispositionOmitted, Count: b.lossSubagentLinks,
			Detail: "the target's call record has no field for a child session id",
		},
		{
			Category: "tool_result_sources", Disposition: DispositionOmitted, Count: b.lossResultSources,
			Detail: "the read's label for the native record that carried a result's text has no field here",
		},
		{
			Category: "result_record_instants", Disposition: DispositionOmitted, Count: b.lossResultInstants,
			Detail: "a result's own recorded instant is not what the log holds: the tool-result event is " +
				"stamped with the containing record's instant, and the two are counted apart",
		},
		{
			Category: "result_completion_fallbacks", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossResultFallbacks,
			Detail: "a result record carried no instant of its own, so the containing record's instant " +
				"is what the log stamps on it",
		},
		{
			Category: "substituted_record_instants", Disposition: DispositionCarriedWithCaveat, Count: b.clock.substituted,
			Detail: substitutedRecordInstantsDetail(),
		},
		{
			Category: "tool_name_vocabulary", Disposition: DispositionCarriedWithCaveat,
			Count: len(b.toolNameOrder), Detail: toolDetail,
		},
		{
			Category: "model_attribution_absent", Disposition: DispositionCarriedWithCaveat,
			Count: b.lossModels,
			Detail: "the source recorded no model on these assistant records; DSH's message source " +
				"requires one, so the placeholder " + dshUnrecordedModel + " is written and this count " +
				"names it. It is not a model id and no turn runs under it: the resumed turn's model " +
				"comes from the target home's own configuration",
		},
		{
			Category: "pre_compaction_history", Disposition: DispositionOmitted, Count: b.lossPreBoundary,
			Detail: preBoundaryDetail,
		},
		{
			Category: "compaction_boundaries", Disposition: DispositionOmitted, Count: b.lossBoundaries,
			Detail: "DSH records compaction as a surface replacement plus its own compaction events; " +
				"this writer does not synthesize that pair, so the boundary record itself is omitted " +
				"and counted here",
		},
		{
			Category: "empty_compaction_summary", Disposition: DispositionOmitted, Count: b.lossEmptySummary,
			Detail: "the omitted boundary carried no summary text",
		},
		{
			Category: "malformed_source_lines", Disposition: DispositionOmitted,
			Count:  b.sourceFidelity.MalformedLines,
			Detail: malformedLinesLossDetail(b.sourceFidelity),
		},
		{
			Category: "summary_transcript", Disposition: DispositionCarriedWithCaveat,
			Count:  flagCount(b.sourceFidelity.TranscriptFidelity == parser.TranscriptFidelitySummary),
			Detail: summaryTranscriptLossDetail(b.sourceFidelity),
		},
		{
			Category: "source_needs_retry", Disposition: DispositionCarriedWithCaveat,
			Count:  flagCount(b.sourceFidelity.NeedsRetry),
			Detail: needsRetryLossDetail(b.sourceFidelity),
		},
	}
	losses = append(losses, dialogueLossRows(b.lossUnresolved, b.lossUnprojected,
		"the text is not written, this count is not a claim that the record wrote none, and this "+
			"target's reasoning block is its provider's own artifact, so a trace the record carries is "+
			"omitted with it (reasoning_text)")...)
	return losses
}
