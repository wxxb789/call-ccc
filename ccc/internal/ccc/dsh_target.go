package ccc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

type DSHTargetOptions struct {
	SessionID    string
	CLIVersion   string
	Now          time.Time
	MaxToolNames int
}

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

// ConvertToDSHSession turns a Conversation into a DSH version-0 session log without writing to
// disk. Refuses ErrNoTargetCwd or ErrDSHRelativeCwd when the source working directory is unusable.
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
		ledger:         ledger{pendingCalls: map[string]struct{}{}},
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

type dshToolResultPlan struct {
	text     string
	writable bool
}

type dshResultLocation struct {
	message int
	result  int
}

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

	plans       [][]dshToolResultPlan
	firstByCall map[string]dshResultLocation
	startIndex  int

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

// planResults pre-scans post-boundary active records so calls without a reachable writable result
// are omitted before any step opens.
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
			if !called || callIndex > index || !dshResultReachesStep(messages, inactive, callIndex, index) {
				continue
			}
			if _, seen := b.firstByCall[id]; !seen {
				b.firstByCall[id] = dshResultLocation{message: index, result: resultIndex}
			}
		}
	}
}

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
	// Results land before this record's dialogue so they stay inside the step that made the call.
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
	calls := b.writableCalls(message)
	// Result-only assistant records finish the open step instead of opening a new model step.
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

func (b *dshSessionBuilder) writableCalls(message Message) []dshCallEntry {
	projected := distinctCalls(message, func(_ int, call ToolCall) ToolCall {
		return call
	}, &b.lossCoalesced)
	entries := make([]dshCallEntry, 0, len(projected))
	for _, call := range projected {
		callID := strings.TrimSpace(call.ToolUseID)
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
		name := strings.TrimSpace(call.Name)
		if name == "" {
			name = dshUnknownToolName
		}
		b.noteToolName(name)
		if strings.TrimSpace(call.SubagentSessionID) != "" {
			b.lossSubagentLinks++
		}
		arguments := compactJSON(call.InputJSON)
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
