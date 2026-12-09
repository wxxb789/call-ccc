package ccc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"go.kenn.io/agentsview/internal/parser"
)

// PiTargetOptions configures one Pi-family conversion. SessionID and CLIVersion are normally left
// empty so the writer mints a fresh identity and uses the probed or pinned version.
type PiTargetOptions struct {
	SessionID    string
	CLIVersion   string
	Now          time.Time
	MaxToolNames int
}

// PiSession is one converted Pi-family session in memory, ready for InstallPiSession or
// InstallOMPSession.
type PiSession struct {
	SessionID    string
	FileName     string
	Directory    string
	Cwd          string
	StartedAt    time.Time
	CLIVersion   string
	Data         []byte
	Carried      Carried
	Losses       []Loss
	Items        []TargetItem
	Dispositions []SelectionDisposition
	Model        string
}

// piFamilyShape configures what OMP writes around the shared Pi v3 conversation tree. Its zero
// value is Pi's shape.
type piFamilyShape struct {
	Name                   string
	titleSlot              bool
	assistantProvider      string
	assistantModelFallback string
	sessionBinding         string
	sessionBindingDetail   string
}

type piFamilyConversion struct {
	PinVersion string
	ProjectDir func(cwd string) string
	Shape      piFamilyShape
	RouteName  string
}

func convertToPiTarget(bound boundSource, in targetConvertInput) (convertedTarget, error) {
	conv := bound.snapshot()
	session, err := ConvertToPiSession(conv, PiTargetOptions{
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

// ConvertToPiSession turns a Conversation into a Pi v3 session without writing to disk. Refuses
// ErrNoTargetCwd when the source recorded no working directory.
func ConvertToPiSession(conv Conversation, opts PiTargetOptions) (PiSession, error) {
	return convertToPiFamilySession(conv, opts, piFamilyConversion{
		PinVersion: PiFormatVersion,
		ProjectDir: PiProjectDir,
		RouteName:  "Pi",
	})
}

func convertToPiFamilySession(conv Conversation, opts PiTargetOptions, family piFamilyConversion) (PiSession, error) {
	identity, err := newPiSessionIdentity(conv, opts, family)
	if err != nil {
		return PiSession{}, err
	}
	builder := newPiSessionBuilder(conv, identity, opts, family)
	builder.writePreamble()
	builder.writeConversation(conv)
	if builder.idErr != nil {
		return PiSession{}, builder.idErr
	}
	if err := selectedLeafRefusal(conv.Messages, builder.tree.lastOrigin.sourceID, conv.Source.Provider); err != nil {
		return PiSession{}, err
	}
	return builder.session(family, conv), nil
}

type piSessionIdentity struct {
	ID         string
	CLIVersion string
	StartedAt  time.Time
}

func newPiSessionIdentity(conv Conversation, opts PiTargetOptions, family piFamilyConversion) (piSessionIdentity, error) {
	if strings.TrimSpace(conv.Source.Cwd) == "" {
		return piSessionIdentity{}, ErrNoTargetCwd
	}
	sessionID := strings.TrimSpace(opts.SessionID)
	if sessionID == "" {
		generated, err := uuid.NewV7()
		if err != nil {
			return piSessionIdentity{}, fmt.Errorf("generating the session id: %w", err)
		}
		sessionID = generated.String()
	}
	cliVersion := strings.TrimSpace(opts.CLIVersion)
	if cliVersion == "" {
		cliVersion = family.PinVersion
	}
	startedAt := firstRecordedTime(conv.Messages)
	if startedAt.IsZero() {
		startedAt = opts.Now.UTC()
	}
	if startedAt.IsZero() {
		startedAt = time.Unix(0, 0).UTC()
	}
	return piSessionIdentity{ID: sessionID, CLIVersion: cliVersion, StartedAt: startedAt}, nil
}

func newPiSessionBuilder(
	conv Conversation, identity piSessionIdentity, opts PiTargetOptions, family piFamilyConversion,
) *piSessionBuilder {
	return &piSessionBuilder{
		sessionID:       identity.ID,
		cwd:             conv.Source.Cwd,
		cliVersion:      identity.CLIVersion,
		shape:           family.Shape,
		opts:            opts,
		clock:           newEntryClock(identity.StartedAt, piEntryTimestampLayout),
		headerTimestamp: identity.StartedAt.UTC().Format(piEntryTimestampLayout),
		startedAt:       identity.StartedAt,
		callNames:       map[string]string{},
		ledger:          ledger{pendingCalls: map[string]struct{}{}},
		sourceFidelity:  conv.Fidelity,
		tree:            newSourceTree(conv.Source.Provider),
	}
}

func (b *piSessionBuilder) session(family piFamilyConversion, conv Conversation) PiSession {
	return PiSession{
		SessionID:    b.sessionID,
		FileName:     piSessionFileName(b.sessionID, b.startedAt),
		Directory:    family.ProjectDir(conv.Source.Cwd),
		Cwd:          conv.Source.Cwd,
		StartedAt:    b.startedAt,
		CLIVersion:   b.cliVersion,
		Data:         b.bytes(),
		Carried:      b.carried,
		Losses:       b.losses(),
		Items:        b.items,
		Dispositions: b.dispositions,
		Model:        b.lastModel,
	}
}

type piSessionBuilder struct {
	buffer     bytes.Buffer
	sessionID  string
	cwd        string
	cliVersion string
	clock      *entryClock
	shape      piFamilyShape
	opts       PiTargetOptions
	carried    Carried
	items      []TargetItem
	idErr      error
	callNames  map[string]string
	ledger
	lastModel      string
	sourceFidelity Fidelity
	tree           sourceTree

	writtenMessages           int
	lossReasoning             int
	lossNonAssistantReasoning int
	lossSidechain             int
	lossSystemRecords         int
	lossToolRoles             int
	lossUnclassified          int
	lossEmptyUser             int
	lossEmptyAssistant        int
	lossNonDialogue           int
	lossWhitespace            int
	lossUnresolvedDialogue    int
	lossUnprojectedDialogue   int
	lossUnpaired              int
	lossEmptyResults          int
	lossWhitespaceRes         int
	lossResultFallbacks       int
	lossResultInstants        int
	lossResultSources         int
	lossResultBlocks          int
	lossUnresolved            int
	lossStatuses              int
	lossEmptyInputs           int
	lossGeneratedIDs          int
	lossCoalesced             int
	lossSubagentLinks         int
	lossModels                int
	lossModelFallbacks        int
	lossTitleSlot             int
	lossSessionBinding        int
	lossCarriedCallEntries    int
	lossUnrecordedUsage       int
	lossPreBoundary           int
	lossEmptySummary          int
	sawBoundary               bool
	headerTimestamp           string
	startedAt                 time.Time

	itemPosition          int
	selected              bool
	lossCompactionCalls   int
	lossCompactionResults int
	lossInactiveBranch    int
	dispositions          []SelectionDisposition
	entryIDs              []piWrittenEntry
}

type piWrittenEntry struct {
	ID     string
	Parent *string
}

// writePreamble writes OMP's session-level model_change entry before the conversation and registers
// it as sourceTree.preamble so the loader's walk from the leaf reaches it.
func (b *piSessionBuilder) writePreamble() {
	binding := strings.TrimSpace(b.shape.sessionBinding)
	if binding == "" {
		return
	}
	entry := piEntry{
		Type:      piEntryModelChange,
		ID:        b.newEntryID(),
		Timestamp: b.headerTimestamp,
		payload:   piModelChange{Model: binding},
	}
	encoded, err := json.Marshal(entry)
	if err != nil {
		if b.idErr == nil {
			b.idErr = fmt.Errorf("encoding the %s record: %w", piEntryModelChange, err)
		}
		return
	}
	b.buffer.Write(encoded)
	b.buffer.WriteByte('\n')
	b.lossSessionBinding++
	b.tree.preamble(entry.ID)
}

func (b *piSessionBuilder) bytes() []byte {
	var session bytes.Buffer
	if b.shape.titleSlot {
		session.Write(piTitleSlotLine(b.headerTimestamp))
		b.lossTitleSlot++
	}
	header := piSessionHeader{
		Type:      piEntrySession,
		Version:   PiSessionVersion,
		ID:        b.sessionID,
		Timestamp: b.headerTimestamp,
		Cwd:       b.cwd,
	}
	encoded, err := json.Marshal(header)
	if err != nil {
		return nil
	}
	session.Write(encoded)
	session.WriteByte('\n')
	session.Write(b.buffer.Bytes())
	b.carried.Bytes = session.Len()
	return session.Bytes()
}

func (b *piSessionBuilder) writeConversation(conv Conversation) {
	for _, message := range conv.Messages {
		b.writeMessage(message, nil)
	}
}

func (b *piSessionBuilder) write(entry piEntry) {
	if entry.ID == "" {
		entry.ID = b.newEntryID()
	}
	if entry.ParentID == nil {
		entry.ParentID = b.tree.entryParent()
	}
	b.entryIDs = append(b.entryIDs, piWrittenEntry{ID: entry.ID, Parent: entry.ParentID})
	encoded, err := json.Marshal(entry)
	if err != nil {
		if b.idErr == nil {
			b.idErr = fmt.Errorf("encoding a %s entry: %w", entry.Type, err)
		}
		return
	}
	b.buffer.Write(encoded)
	b.buffer.WriteByte('\n')
	b.tree.wrote(entry.ID)
}

// newEntryID uses UUIDv4 (not v7): two entries written in the same millisecond must not share
// their first 8 hex characters and collapse the tree.
func (b *piSessionBuilder) newEntryID() string {
	generated, err := uuid.NewRandom()
	if err != nil {
		if b.idErr == nil {
			b.idErr = fmt.Errorf("generating an entry id: %w", err)
		}
		return "00000000"
	}
	return strings.ReplaceAll(generated.String(), "-", "")[:8]
}

// countWithheldRecords states the omission writeMessage would have counted for a record the summary's
// delivery rule kept out of the writer's stream: the record's own text has no record in this target, and
// the conversion's loss report names it exactly as the unflagged run names the same record.
func (b *piSessionBuilder) countWithheldRecords(messages []Message) {
	for _, message := range messages {
		if message.IsSidechain {
			b.lossSidechain++
			continue
		}
		if message.IsSystem {
			b.lossSystemRecords++
			b.lossUnpaired += len(message.ToolResults)
			continue
		}
		role := parser.RoleType(message.Role)
		if role != parser.RoleUser && role != parser.RoleAssistant {
			switch role {
			case parser.RoleTool:
				b.lossToolRoles++
			case parser.RoleSystem:
				b.lossSystemRecords++
			default:
				b.lossUnclassified++
			}
			if strings.TrimSpace(message.Thinking) != "" {
				b.lossNonAssistantReasoning++
			}
			b.lossUnpaired += len(message.ToolResults)
			continue
		}
		dialogue := dialogueOf(message)
		text := dialogue.Text
		if dialogueLossOf(dialogue) == dialogueLossUnresolved {
			b.lossUnresolvedDialogue++
		} else if dialogueLossOf(dialogue) == dialogueLossUnprojected {
			b.lossUnprojectedDialogue++
		}
		hasThinking := strings.TrimSpace(message.Thinking) != ""
		if hasThinking {
			if role == parser.RoleAssistant {
				b.lossReasoning++
			} else {
				b.lossNonAssistantReasoning++
			}
		}
		switch {
		case strings.TrimSpace(text) == "" && !hasThinking && len(message.ToolResults) == 0 && len(message.ToolCalls) == 0:
			if role == parser.RoleAssistant {
				b.lossEmptyAssistant++
			} else if strings.TrimSpace(message.Content) == "" {
				b.lossEmptyUser++
			} else {
				b.lossNonDialogue++
			}
		case text != "" && strings.TrimSpace(text) == "":
			b.lossWhitespace++
		}
		b.lossUnpaired += len(message.ToolResults)
	}
}

func (b *piSessionBuilder) writeMessage(message Message, plan *selectionRecordPlan) {
	// Register before any early return so descendants of omitted records re-chain to the nearest
	// written ancestor rather than breaking the tree.
	b.tree.startRecord(message.SourceUUID, message.SourceParentUUID)
	defer b.tree.endRecord()
	if message.IsSidechain {
		b.lossSidechain++
		return
	}
	if message.IsCompactBoundary {
		b.writeCompaction(message, plan)
		return
	}
	if message.IsSystem {
		b.lossSystemRecords++
		b.writeCarriedCalls(message, b.distinctCalls(message), plan)
		return
	}
	role := parser.RoleType(message.Role)
	if role != parser.RoleUser && role != parser.RoleAssistant {
		switch role {
		case parser.RoleTool:
			b.lossToolRoles++
		case parser.RoleSystem:
			b.lossSystemRecords++
		default:
			b.lossUnclassified++
		}
		if strings.TrimSpace(message.Thinking) != "" {
			b.lossNonAssistantReasoning++
		}
		b.writeCarriedCalls(message, b.distinctCalls(message), plan)
		return
	}
	dialogue := dialogueOf(message)
	text := dialogue.Text
	if dialogueLossOf(dialogue) == dialogueLossUnresolved {
		b.lossUnresolvedDialogue++
	} else if dialogueLossOf(dialogue) == dialogueLossUnprojected {
		b.lossUnprojectedDialogue++
	}
	calls := b.distinctCalls(message)
	hasThinking := strings.TrimSpace(message.Thinking) != ""
	if hasThinking {
		if role == parser.RoleAssistant {
			b.lossReasoning++
		} else {
			b.lossNonAssistantReasoning++
		}
	}
	switch {
	case strings.TrimSpace(text) == "" && !hasThinking && len(message.ToolResults) == 0 && len(message.ToolCalls) == 0:
		if role == parser.RoleAssistant {
			b.lossEmptyAssistant++
		} else if strings.TrimSpace(message.Content) == "" {
			b.lossEmptyUser++
		} else {
			b.lossNonDialogue++
		}
		return
	case text != "" && strings.TrimSpace(text) == "":
		// Drop whitespace-only dialogue (Pi's reader drops it), but keep any assistant thinking trace.
		b.lossWhitespace++
		if role == parser.RoleAssistant && hasThinking {
			b.writeAssistantMessage("", message, calls)
			b.writeToolEvidence(message, calls, plan)
			return
		}
		b.writeCarriedCalls(message, calls, plan)
		return
	}
	if role == parser.RoleUser {
		if text != "" {
			b.writeUserMessage(text, message.Timestamp)
		}
		if len(calls) > 0 {
			b.writeCarriedCalls(message, calls, plan)
			return
		}
		b.writeToolEvidence(message, calls, plan)
		return
	}
	b.writeAssistantMessage(text, message, calls)
	b.writeToolEvidence(message, calls, plan)
}

func (b *piSessionBuilder) writeUserMessage(text string, at time.Time) {
	b.write(piEntry{
		Type:      piEntryMessage,
		Timestamp: b.clock.next(at),
		message: &piMessage{
			Role:      piRoleUser,
			Content:   text,
			Timestamp: piMessageMillis(at),
		},
	})
	b.writtenMessages++
	b.carried.Messages++
	b.carried.UserMessages++
	b.items = append(b.items, TargetItem{Kind: ItemUser, Text: text, SourcePosition: b.itemPosition})
}

func (b *piSessionBuilder) writeAssistantMessage(text string, message Message, calls []piProjectedCall) {
	blocks := make([]piContentBlock, 0, 2+len(calls))
	if thinking := strings.TrimSpace(message.Thinking); thinking != "" {
		blocks = append(blocks, piContentBlock{Type: piBlockThinking, Thinking: message.Thinking})
	}
	if text != "" {
		blocks = append(blocks, piContentBlock{Type: piBlockText, Text: text})
	}
	for _, entry := range calls {
		blocks = append(blocks, b.callBlock(entry.index, entry.call))
	}
	b.write(piEntry{
		Type:      piEntryMessage,
		Timestamp: b.clock.next(message.Timestamp),
		message: &piMessage{
			Role:       piRoleAssistant,
			Content:    blocks,
			Model:      b.entryModel(message),
			Provider:   b.shape.assistantProvider,
			Usage:      b.usageFor(),
			StopReason: b.stopReasonFor(calls),
			Timestamp:  piMessageMillis(message.Timestamp),
		},
	})
	b.writtenMessages++
	b.carried.Messages++
	b.carried.AssistantMessages++
	if text != "" {
		b.items = append(b.items, TargetItem{Kind: ItemAssistant, Text: text, SourcePosition: b.itemPosition})
	}
	if strings.TrimSpace(message.Thinking) != "" {
		b.items = append(b.items, TargetItem{
			Kind: ItemReasoning, Text: message.Thinking, SourcePosition: b.itemPosition,
		})
	}
}

func (b *piSessionBuilder) modelField(message Message) string {
	model := strings.TrimSpace(message.Model)
	if model == "" {
		return ""
	}
	b.lastModel = model
	b.lossModels++
	return model
}

func (b *piSessionBuilder) entryModel(message Message) string {
	model := b.modelField(message)
	if model != "" || b.shape.assistantModelFallback == "" {
		return model
	}
	b.lossModelFallbacks++
	return b.shape.assistantModelFallback
}

func (b *piSessionBuilder) stopReasonFor(calls []piProjectedCall) string {
	if len(calls) > 0 {
		return piStopToolUse
	}
	return piStopEndTurn
}

func (b *piSessionBuilder) usageFor() *piUsage {
	b.lossUnrecordedUsage++
	return &piUsage{Cost: &piCost{}}
}

func (b *piSessionBuilder) writeCompaction(message Message, plan *selectionRecordPlan) {
	b.lossPreBoundary = b.carried.Messages
	b.sawBoundary = true
	if plan != nil {
		b.lossCompactionCalls += len(message.ToolCalls)
		b.lossCompactionResults += countPlannedResults(plan.results)
	}
	id := b.newEntryID()
	if strings.TrimSpace(message.Content) == "" {
		b.lossEmptySummary++
	}
	b.write(piEntry{
		Type:      piEntryCompaction,
		ID:        id,
		Timestamp: b.clock.next(message.Timestamp),
		payload: piCompaction{
			Summary:          message.Content,
			FirstKeptEntryID: id, // retain-none compaction: source records no kept entry range
		},
	})
	b.carried.CompactionBoundaries++
	b.items = append(b.items, TargetItem{
		Kind: ItemCompactionBoundary, Text: message.Content, SourcePosition: b.itemPosition,
	})
}

func (b *piSessionBuilder) writeCarriedCalls(
	message Message, calls []piProjectedCall, plan *selectionRecordPlan,
) {
	if len(calls) == 0 {
		b.writeToolEvidence(message, calls, plan)
		return
	}
	blocks := make([]piContentBlock, 0, len(calls))
	for _, entry := range calls {
		blocks = append(blocks, b.callBlock(entry.index, entry.call))
	}
	b.write(piEntry{
		Type:      piEntryMessage,
		Timestamp: b.clock.next(message.Timestamp),
		message: &piMessage{
			Role:       piRoleAssistant,
			Content:    blocks,
			Model:      b.entryModel(message),
			Provider:   b.shape.assistantProvider,
			Usage:      b.usageFor(),
			StopReason: piStopToolUse,
			Timestamp:  piMessageMillis(message.Timestamp),
		},
	})
	b.writtenMessages++
	b.carried.Messages++
	b.carried.AssistantMessages++
	b.lossCarriedCallEntries++
	b.writeToolEvidence(message, calls, plan)
}

func (b *piSessionBuilder) writeToolEvidence(
	message Message, calls []piProjectedCall, plan *selectionRecordPlan,
) {
	for index, result := range message.ToolResults {
		if plan != nil && !plan.results[index] {
			continue
		}
		b.writeToolResult(result, message.Timestamp, toolResultCarrierRecord(message))
	}
	if plan != nil {
		// Never substitute archive-derived summaries on selected runs when the event was omitted.
		return
	}
	for _, entry := range calls {
		call := entry.call
		result, ok := derivedResultSummary(call, call.ToolUseID)
		if !ok {
			continue
		}
		if callHasRecordedResult(message.ToolResults, call.ToolUseID) {
			continue
		}
		b.writeToolResult(result, message.Timestamp, toolResultCarrierRecord(message))
	}
}

type piProjectedCall struct {
	index int
	call  ToolCall
}

func (b *piSessionBuilder) distinctCalls(message Message) []piProjectedCall {
	return distinctCalls(message, func(index int, call ToolCall) piProjectedCall {
		return piProjectedCall{index: index, call: call}
	}, &b.lossCoalesced)
}

func (b *piSessionBuilder) callBlock(index int, call ToolCall) piContentBlock {
	callID := strings.TrimSpace(call.ToolUseID)
	if callID == "" {
		// Key by walk position (writtenMessages) rather than message.Ordinal, which callers may leave 0.
		callID = fmt.Sprintf("%s%d_%d", piGeneratedCallBase, b.writtenMessages, index)
		b.lossGeneratedIDs++
	}
	name := strings.TrimSpace(call.Name)
	if name == "" {
		name = "unknown_tool"
	}
	b.noteToolName(name)
	arguments := compactJSON(call.InputJSON)
	if arguments == "" {
		arguments = "{}"
		b.lossEmptyInputs++
	}
	if strings.TrimSpace(call.SubagentSessionID) != "" {
		b.lossSubagentLinks++
	}
	b.callNames[callID] = name
	b.pendingCalls[callID] = struct{}{}
	b.carried.ToolCalls++
	b.items = append(b.items, TargetItem{
		Kind: ItemToolCall, CallID: callID, ToolName: name, InputJSON: arguments,
		SourcePosition: b.itemPosition,
	})
	return piContentBlock{Type: piBlockToolCall, ID: callID, Name: name, Arguments: json.RawMessage(arguments)}
}

func (b *piSessionBuilder) writeToolResult(result ToolResult, at time.Time, carrierRecord string) bool {
	callID := strings.TrimSpace(result.ToolUseID)
	resultIDInferred := false
	if callID == "" {
		pending, ok := b.solePendingCall()
		if !ok {
			b.lossUnpaired++
			return false
		}
		callID = pending
		resultIDInferred = true
	} else if _, ok := b.callNames[callID]; !ok {
		b.lossUnpaired++
		return false
	}
	delete(b.pendingCalls, callID)
	text, blocks := resultText(result)
	b.lossResultBlocks += blocks
	if strings.TrimSpace(text) == "" {
		if text == "" {
			b.lossEmptyResults++
		} else {
			b.lossWhitespaceRes++
		}
		return false
	}
	if resultIDInferred {
		b.lossGeneratedIDs++
	}
	if result.PersistedOutputUnresolved {
		b.lossUnresolved++
	}
	if result.Timestamp.IsZero() {
		b.lossResultFallbacks++
	} else if !result.Timestamp.Equal(at) {
		b.lossResultInstants++
	}
	if strings.TrimSpace(result.Source) != "" {
		b.lossResultSources++
	}
	message := &piMessage{
		Role:       piRoleToolResult,
		Content:    []piContentBlock{{Type: piBlockText, Text: text}},
		ToolCallID: callID,
		ToolName:   b.callNames[callID],
		Timestamp:  piMessageMillis(at),
	}
	if strings.TrimSpace(result.Status) != "" {
		switch status := strings.ToLower(strings.TrimSpace(result.Status)); status {
		case "errored", "error", "failed", "failure":
			isError := true
			message.IsError = &isError
		default:
			b.lossStatuses++
		}
	}
	b.tree.markToolResult(carrierRecord)
	b.write(piEntry{
		Type:      piEntryMessage,
		Timestamp: b.clock.next(at),
		message:   message,
	})
	b.carried.ToolResults++
	b.items = append(b.items, TargetItem{
		Kind: ItemToolResult, CallID: callID, Text: text, SourcePosition: b.itemPosition,
	})
	return true
}
