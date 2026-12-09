package ccc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

// ClaudeTargetOptions configures one Claude Code transcript conversion. SessionID and CLIVersion
// are normally left empty so the writer generates a fresh UUID v4 and uses the probed or pinned
// version.
type ClaudeTargetOptions struct {
	SessionID    string
	CLIVersion   string
	Now          time.Time
	MaxToolNames int
}

// ClaudeTranscript is one converted Claude Code target session in memory, ready to install.
type ClaudeTranscript struct {
	SessionID    string                 `json:"session_id"`
	CLIVersion   string                 `json:"cli_version"`
	FileName     string                 `json:"file_name"`
	Project      string                 `json:"project"`
	Directory    string                 `json:"directory"`
	Cwd          string                 `json:"cwd,omitempty"`
	StartedAt    time.Time              `json:"started_at,omitempty"`
	Data         []byte                 `json:"-"`
	Items        []TargetItem           `json:"-"`
	Carried      Carried                `json:"carried"`
	Losses       []Loss                 `json:"losses"`
	Dispositions []SelectionDisposition `json:"-"`
}

func convertToClaudeTarget(bound boundSource, in targetConvertInput) (convertedTarget, error) {
	conv := bound.snapshot()
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{
		CLIVersion:   in.CLIVersion,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:        transcript.SessionID,
		FileName:  transcript.FileName,
		Directory: transcript.Directory,
		Cwd:       transcript.Cwd,
		StartedAt: transcript.StartedAt,
		Data:      transcript.Data,
		Carried:   transcript.Carried,
		Losses:    transcript.Losses,
		Raw:       transcript,
	}, nil
}

// ConvertToClaudeTranscript turns a Conversation into a Claude Code transcript without writing to
// disk. Refuses ErrNoTargetCwd when the source recorded no working directory.
func ConvertToClaudeTranscript(conv Conversation, opts ClaudeTargetOptions) (ClaudeTranscript, error) {
	builder, identity, err := newClaudeTranscriptBuilder(conv, opts)
	if err != nil {
		return ClaudeTranscript{}, err
	}
	builder.writeConversation(conv)
	if err := selectedLeafRefusal(conv.Messages, builder.tree.lastOrigin.sourceID, conv.Source.Provider); err != nil {
		return ClaudeTranscript{}, err
	}
	return builder.transcript(identity)
}

type claudeTranscriptIdentity struct {
	sessionID  string
	cliVersion string
	cwd        string
	project    string
	startedAt  time.Time
}

func newClaudeTranscriptBuilder(
	conv Conversation, opts ClaudeTargetOptions,
) (*claudeTranscriptBuilder, claudeTranscriptIdentity, error) {
	// Keep cwd verbatim (trailing spaces can be part of a real directory name); trim only to test
	// presence.
	cwd := conv.Source.Cwd
	if strings.TrimSpace(cwd) == "" {
		return nil, claudeTranscriptIdentity{}, ErrNoTargetCwd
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
			return nil, claudeTranscriptIdentity{}, fmt.Errorf("generating a target session id: %w", err)
		}
		sessionID = generated
	}
	cliVersion := strings.TrimSpace(opts.CLIVersion)
	if cliVersion == "" {
		cliVersion = ClaudeFormatVersion
	}

	startedAt := conv.Source.FileModified.UTC()
	if startedAt.IsZero() {
		startedAt = now
	}
	if first := firstRecordedTime(conv.Messages); !first.IsZero() && first.Before(startedAt) {
		startedAt = first
	}

	builder := &claudeTranscriptBuilder{
		sessionID:      sessionID,
		cwd:            cwd,
		cliVersion:     cliVersion,
		clock:          newEntryClock(startedAt, time.RFC3339Nano),
		callOwners:     map[string]struct{}{},
		opts:           opts,
		sourceFidelity: conv.Fidelity,
		tree:           newSourceTree(conv.Source.Provider),
	}
	builder.encoder = json.NewEncoder(&builder.buffer)
	builder.encoder.SetEscapeHTML(false)
	return builder, claudeTranscriptIdentity{
		sessionID: sessionID, cliVersion: cliVersion, cwd: cwd,
		project: ClaudeProjectDir(cwd), startedAt: startedAt,
	}, nil
}

func (b *claudeTranscriptBuilder) transcript(identity claudeTranscriptIdentity) (ClaudeTranscript, error) {
	if b.uuidErr != nil {
		return ClaudeTranscript{}, b.uuidErr
	}
	carried := b.carried
	carried.Bytes = b.buffer.Len()
	return ClaudeTranscript{
		SessionID:  identity.sessionID,
		CLIVersion: identity.cliVersion,
		FileName:   identity.sessionID + ".jsonl",
		Project:    identity.project,
		Directory:  identity.project,
		Cwd:        identity.cwd,
		StartedAt:  identity.startedAt,
		Data:       bytes.Clone(b.buffer.Bytes()),
		Items:      b.items,
		Carried:    carried,
		Losses:     b.losses(),
	}, nil
}

type claudeTranscriptBuilder struct {
	buffer         bytes.Buffer
	encoder        *json.Encoder
	sessionID      string
	cwd            string
	cliVersion     string
	clock          *entryClock
	opts           ClaudeTargetOptions
	items          []TargetItem
	carried        Carried
	callOwners     map[string]struct{}
	messageIDs     map[int]string
	messageIndex   int
	uuidErr        error
	sourceFidelity Fidelity

	lossReasoning              int
	lossSidechain              int
	lossSystemRecords          int
	lossEmptySummary           int
	lossToolRoleMessages       int
	lossUnclassifiedRoles      int
	lossEmptyUserMessages      int
	lossEmptyAssistantMessages int
	lossWhitespaceDialogue     int
	lossNonDialogueText        int
	lossUnresolvedDialogue     int
	lossUnprojectedDialogue    int
	lossUnpairedResults        int
	lossUnresolved             int
	lossStatuses               int
	lossPreBoundary            int
	lossEmptyInputs            int
	lossGeneratedIDs           int
	lossCoalescedProjections   int
	lossSubagentLinks          int
	lossResultFallbacks        int
	lossResultInstants         int
	lossResultSources          int
	lossEmptyResults           int
	lossWhitespaceResults      int
	lossResultBlocks           int
	lossModels                 int

	ledger

	sawBoundary          bool
	selected             bool
	lossInactiveBranch   int
	selectionDroppedText bool
	tree                 sourceTree
}

func (b *claudeTranscriptBuilder) write(record claudeRecord) {
	if record.ParentUUID == nil {
		record.ParentUUID = b.tree.entryParent()
	}
	b.encoder.Encode(record)
	if record.UUID != "" {
		b.tree.wrote(record.UUID)
	}
}

func (b *claudeTranscriptBuilder) writeConversation(conv Conversation) {
	for index, message := range conv.Messages {
		b.messageIndex = index
		b.writeMessage(message, nil)
	}
}

// countWithheldRecords states the omission writeMessage would have counted for a record the summary's
// delivery rule kept out of the writer's stream: the record's own text has no record in this target, and
// the conversion's loss report names it exactly as the unflagged run names the same record.
func (b *claudeTranscriptBuilder) countWithheldRecords(messages []Message) {
	for _, message := range messages {
		if message.IsSidechain {
			b.lossSidechain++
			continue
		}
		if message.IsSystem {
			b.lossSystemRecords++
			b.lossUnpairedResults += len(message.ToolResults)
			continue
		}
		if assistantReasoningOnlyRecord(message) {
			b.lossReasoning++
			continue
		}
		if strings.TrimSpace(message.Thinking) != "" {
			b.lossReasoning++
		}
		if strings.TrimSpace(message.Model) != "" {
			b.lossModels++
		}
		role := parser.RoleType(message.Role)
		if role != parser.RoleUser && role != parser.RoleAssistant {
			switch role {
			case parser.RoleTool:
				b.lossToolRoleMessages++
			case parser.RoleSystem:
				b.lossSystemRecords++
			default:
				b.lossUnclassifiedRoles++
			}
			b.lossUnpairedResults += len(message.ToolResults)
			continue
		}
		dialogue := dialogueOf(message)
		if dialogueLossOf(dialogue) == dialogueLossUnresolved {
			b.lossUnresolvedDialogue++
			b.lossUnpairedResults += len(message.ToolResults)
			continue
		}
		if dialogueLossOf(dialogue) == dialogueLossUnprojected {
			b.lossUnprojectedDialogue++
		}
		switch text := dialogue.Text; {
		case text != "" && strings.TrimSpace(text) == "":
			b.lossWhitespaceDialogue++
		case text == "" && role == parser.RoleAssistant && len(message.ToolResults) == 0 && len(message.ToolCalls) == 0:
			b.lossEmptyAssistantMessages++
		case text == "" && role == parser.RoleUser && len(message.ToolResults) == 0 && len(message.ToolCalls) == 0:
			if strings.TrimSpace(message.Content) == "" {
				b.lossEmptyUserMessages++
			} else {
				b.lossNonDialogueText++
			}
		}
		b.lossUnpairedResults += len(message.ToolResults)
	}
}

func (b *claudeTranscriptBuilder) writeMessage(message Message, plan *selectionRecordPlan) {
	b.tree.startRecord(message.SourceUUID, message.SourceParentUUID)
	defer b.tree.endRecord()
	if message.IsSidechain {
		b.lossSidechain++
		return
	}
	if message.IsCompactBoundary {
		b.lossPreBoundary = b.carried.Messages
		b.sawBoundary = true
		b.write(claudeRecord{
			Type:      claudeTypeSystem,
			UUID:      b.newUUID(),
			Timestamp: b.clock.next(message.Timestamp),
			Cwd:       b.cwd,
			SessionID: b.sessionID,
			Version:   b.cliVersion,
			Subtype:   claudeSubtypeCompactBoundary,
		})
		b.write(claudeRecord{
			IsSidechain:      false,
			Type:             claudeTypeUser,
			UUID:             b.newUUID(),
			Timestamp:        b.clock.next(message.Timestamp),
			Cwd:              b.cwd,
			SessionID:        b.sessionID,
			Version:          b.cliVersion,
			UserType:         claudeUserTypeExternal,
			IsCompactSummary: true,
			Message:          &claudeMessage{Role: claudeTypeUser, Content: claudeTextContent(message.Content)},
		})
		b.carried.CompactionBoundaries++
		if strings.TrimSpace(message.Content) == "" {
			b.lossEmptySummary++
		}
		b.items = append(b.items, TargetItem{Kind: ItemCompactionBoundary, Text: message.Content})
		return
	}
	if message.IsSystem {
		b.lossSystemRecords++
		if plan != nil && (message.Content != "" || dialogueOf(message).Text != "") {
			b.selectionDroppedText = true
		}
		b.writeToolEvidence(message, plan)
		return
	}
	dialogue := dialogueOf(message)
	if assistantReasoningOnlyRecord(message) {
		b.lossReasoning++
		return
	}
	if strings.TrimSpace(message.Thinking) != "" {
		b.lossReasoning++
	}
	if strings.TrimSpace(message.Model) != "" {
		b.lossModels++
	}

	role := parser.RoleType(message.Role)
	if role != parser.RoleUser && role != parser.RoleAssistant {
		switch role {
		case parser.RoleTool:
			b.lossToolRoleMessages++
		case parser.RoleSystem:
			b.lossSystemRecords++
		default:
			b.lossUnclassifiedRoles++
		}
		if plan != nil && (message.Content != "" || dialogue.Text != "") {
			b.selectionDroppedText = true
		}
		if len(message.ToolCalls) == 0 && len(message.ToolResults) == 0 {
			return
		}
	} else if dialogueLossOf(dialogue) == dialogueLossUnresolved {
		b.lossUnresolvedDialogue++
		if plan != nil {
			b.selectionDroppedText = true
		}
	} else {
		if dialogueLossOf(dialogue) == dialogueLossUnprojected {
			b.lossUnprojectedDialogue++
		}
		switch text := dialogue.Text; {
		case text != "" && strings.TrimSpace(text) == "":
			b.lossWhitespaceDialogue++
			if plan != nil {
				b.selectionDroppedText = true
			}
		case text != "" && role == parser.RoleUser:
			b.userRecord(text, message.Timestamp)
		case text != "":
			b.assistantRecord(text, message.Timestamp)
		case role == parser.RoleAssistant && len(message.ToolResults) == 0 && len(message.ToolCalls) == 0:
			b.lossEmptyAssistantMessages++
			return
		case role == parser.RoleUser && len(message.ToolResults) == 0 && len(message.ToolCalls) == 0:
			if strings.TrimSpace(message.Content) == "" {
				b.lossEmptyUserMessages++
			} else {
				b.lossNonDialogueText++
				if plan != nil {
					b.selectionDroppedText = true
				}
			}
			return
		}
	}

	b.writeToolEvidence(message, plan)
}

// Claude emits one JSONL record per content block sharing a single message.id; both its loader and
// the carried reader reconstruct records with the same message.id into one assistant turn.
func (b *claudeTranscriptBuilder) assistantRecord(text string, at time.Time) {
	b.write(claudeRecord{
		IsSidechain: false,
		Type:        claudeTypeAssistant,
		UUID:        b.newUUID(),
		Timestamp:   b.clock.next(at),
		Cwd:         b.cwd,
		SessionID:   b.sessionID,
		Version:     b.cliVersion,
		UserType:    claudeUserTypeExternal,
		Message: &claudeMessage{
			ID:      b.messageID(),
			Type:    "message",
			Role:    claudeTypeAssistant,
			Content: claudeBlocksContent([]claudeContentBlock{{Type: claudeBlockText, Text: text}}),
		},
	})
	b.carried.Messages++
	b.carried.AssistantMessages++
	b.items = append(b.items, TargetItem{Kind: ItemAssistant, Text: text})
}

func (b *claudeTranscriptBuilder) messageID() string {
	if id, ok := b.messageIDs[b.messageIndex]; ok {
		return id
	}
	id := "msg_ccc_" + strings.ReplaceAll(b.newUUID(), "-", "")
	if b.messageIDs == nil {
		b.messageIDs = map[int]string{}
	}
	b.messageIDs[b.messageIndex] = id
	return id
}

func (b *claudeTranscriptBuilder) userRecord(text string, at time.Time) {
	b.write(claudeRecord{
		IsSidechain: false,
		Type:        claudeTypeUser,
		UUID:        b.newUUID(),
		Timestamp:   b.clock.next(at),
		Cwd:         b.cwd,
		SessionID:   b.sessionID,
		Version:     b.cliVersion,
		UserType:    claudeUserTypeExternal,
		Message:     &claudeMessage{Role: claudeTypeUser, Content: claudeTextContent(text)},
	})
	b.carried.Messages++
	b.carried.UserMessages++
	b.items = append(b.items, TargetItem{Kind: ItemUser, Text: text})
}

func (b *claudeTranscriptBuilder) writeToolEvidence(message Message, plan *selectionRecordPlan) {
	calls := b.distinctCalls(message)
	pending := make([]claudeContentBlock, 0, len(message.ToolResults)+len(calls))
	carrier := toolResultCarrierRecord(message)
	for _, entry := range calls {
		b.toolCall(entry.index, entry.call, message.Timestamp)
	}
	for index, result := range message.ToolResults {
		if plan != nil && !plan.results[index] {
			continue
		}
		block, ok := b.toolResult(result, message.Timestamp)
		if ok {
			pending = append(pending, block)
		}
	}
	if plan == nil {
		for _, entry := range calls {
			call := entry.call
			result, ok := derivedResultSummary(call, call.ToolUseID)
			if !ok {
				continue
			}
			if callHasRecordedResult(message.ToolResults, call.ToolUseID) {
				continue
			}
			block, ok := b.toolResult(result, message.Timestamp)
			if ok {
				pending = append(pending, block)
			}
		}
	}
	if len(pending) > 0 {
		b.tree.markToolResult(carrier)
		b.write(claudeRecord{
			IsSidechain: false,
			Type:        claudeTypeUser,
			UUID:        b.newUUID(),
			Timestamp:   b.clock.next(message.Timestamp),
			Cwd:         b.cwd,
			SessionID:   b.sessionID,
			Version:     b.cliVersion,
			UserType:    claudeUserTypeExternal,
			Message:     &claudeMessage{Role: claudeTypeUser, Content: claudeBlocksContent(pending)},
		})
	}
}

type projectedCall struct {
	index int
	call  ToolCall
}

func (b *claudeTranscriptBuilder) distinctCalls(message Message) []projectedCall {
	return distinctCalls(message, func(index int, call ToolCall) projectedCall {
		return projectedCall{index: index, call: call}
	}, &b.lossCoalescedProjections)
}

func (b *claudeTranscriptBuilder) toolCall(index int, call ToolCall, at time.Time) {
	callID := strings.TrimSpace(call.ToolUseID)
	if callID == "" {
		callID = fmt.Sprintf("%s%d_%d", claudeGeneratedCallPrefix, b.messageIndex, index)
		b.lossGeneratedIDs++
	}
	input := compactJSON(call.InputJSON)
	if input == "" {
		input = "{}"
		b.lossEmptyInputs++
	}
	name := strings.TrimSpace(call.Name)
	if name == "" {
		name = "unknown_tool"
	}
	b.noteToolName(name)
	if strings.TrimSpace(call.SubagentSessionID) != "" {
		b.lossSubagentLinks++
	}
	b.write(claudeRecord{
		IsSidechain: false,
		Type:        claudeTypeAssistant,
		UUID:        b.newUUID(),
		Timestamp:   b.clock.next(at),
		Cwd:         b.cwd,
		SessionID:   b.sessionID,
		Version:     b.cliVersion,
		UserType:    claudeUserTypeExternal,
		Message: &claudeMessage{
			ID:   b.messageID(),
			Type: "message",
			Role: claudeTypeAssistant,
			Content: claudeBlocksContent([]claudeContentBlock{{
				Type:  claudeBlockToolUse,
				ID:    callID,
				Name:  name,
				Input: json.RawMessage(input),
			}}),
		},
	})
	b.callOwners[callID] = struct{}{}
	if b.pendingCalls == nil {
		b.pendingCalls = map[string]struct{}{}
	}
	b.pendingCalls[callID] = struct{}{}
	b.carried.ToolCalls++
	b.items = append(b.items, TargetItem{Kind: ItemToolCall, CallID: callID, ToolName: name, InputJSON: input})
}

func (b *claudeTranscriptBuilder) toolResult(result ToolResult, at time.Time) (claudeContentBlock, bool) {
	callID := strings.TrimSpace(result.ToolUseID)
	resultIDInferred := false
	if callID == "" {
		pending, ok := b.solePendingCall()
		if !ok {
			b.lossUnpairedResults++
			return claudeContentBlock{}, false
		}
		callID = pending
		resultIDInferred = true
	} else if _, ok := b.callOwners[callID]; !ok {
		b.lossUnpairedResults++
		return claudeContentBlock{}, false
	}
	delete(b.pendingCalls, callID)
	text, blocks := resultText(result)
	b.lossResultBlocks += blocks
	if strings.TrimSpace(text) == "" {
		if text == "" {
			b.lossEmptyResults++
		} else {
			b.lossWhitespaceResults++
		}
		return claudeContentBlock{}, false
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
	block := claudeContentBlock{Type: claudeBlockToolResult, ToolUseID: callID, Content: text}
	if status := strings.ToLower(strings.TrimSpace(result.Status)); status != "" {
		switch status {
		case "errored", "error", "failed", "failure":
			block.IsError = true
		default:
			b.lossStatuses++
		}
	}
	b.carried.ToolResults++
	b.items = append(b.items, TargetItem{Kind: ItemToolResult, CallID: callID, Text: text})
	return block, true
}

func (b *claudeTranscriptBuilder) newUUID() string {
	generated, err := newUUIDV4()
	if err != nil {
		b.uuidErr = fmt.Errorf("generating a record id: %w", err)
		return "00000000-0000-4000-8000-000000000000"
	}
	return generated
}
