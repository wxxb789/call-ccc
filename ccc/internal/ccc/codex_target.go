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

// CodexRollout is one converted target session in memory, ready to install.
type CodexRollout struct {
	SessionID    string                 `json:"session_id"`
	CLIVersion   string                 `json:"cli_version"`
	FileName     string                 `json:"file_name"`
	Directory    string                 `json:"directory"`
	Cwd          string                 `json:"cwd,omitempty"`
	StartedAt    time.Time              `json:"started_at,omitempty"`
	Data         []byte                 `json:"-"`
	Items        []TargetItem           `json:"-"`
	Carried      Carried                `json:"carried"`
	Losses       []Loss                 `json:"losses"`
	Dispositions []SelectionDisposition `json:"-"`
}

// CodexTargetOptions configures one Codex rollout conversion. SessionID and CLIVersion are normally
// left empty so the writer generates a fresh UUID v7 and uses the probed or pinned version.
type CodexTargetOptions struct {
	SessionID    string
	CLIVersion   string
	Now          time.Time
	Provider     string
	MaxToolNames int
	// FallbackCwd is the directory the rollout records when the source recorded none. It is what the
	// conversion itself observed (the directory it runs from), never a source fact: the loss row
	// session_cwd says so on the conversion that uses it.
	FallbackCwd string
}

func convertToCodexTarget(bound boundSource, in targetConvertInput) (convertedTarget, error) {
	conv := bound.snapshot()
	rollout, err := ConvertToCodexRollout(conv, CodexTargetOptions{
		CLIVersion:   in.CLIVersion,
		Provider:     in.Provider,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
		FallbackCwd:  in.FallbackCwd,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:        rollout.SessionID,
		FileName:  rollout.FileName,
		Directory: rollout.Directory,
		Cwd:       rollout.Cwd,
		StartedAt: rollout.StartedAt,
		Data:      rollout.Data,
		Carried:   rollout.Carried,
		Losses:    rollout.Losses,
		Raw:       rollout,
	}, nil
}

// ConvertToCodexRollout turns a Conversation into a Codex rollout JSONL session without writing to
// disk; installation is the caller's step (InstallCodexRollout).
func ConvertToCodexRollout(conv Conversation, opts CodexTargetOptions) (CodexRollout, error) {
	builder, startedAt, err := newCodexRolloutBuilder(conv, opts)
	if err != nil {
		return CodexRollout{}, err
	}
	builder.sessionMeta(startedAt)
	builder.writeConversation(conv)
	return builder.rollout(startedAt), nil
}

func newCodexRolloutBuilder(conv Conversation, opts CodexTargetOptions) (*codexRolloutBuilder, time.Time, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	if opts.MaxToolNames <= 0 {
		opts.MaxToolNames = defaultMaxToolNames
	}

	sessionID := opts.SessionID
	if sessionID == "" {
		generated, err := uuid.NewV7()
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("generating a target session id: %w", err)
		}
		sessionID = generated.String()
	}
	cliVersion := strings.TrimSpace(opts.CLIVersion)
	if cliVersion == "" {
		cliVersion = CodexFormatVersion
	}

	source := conv.Source
	cwd, cwdSubstituted := codexRolloutCwd(source.Cwd, opts.FallbackCwd)
	if cwd == "" {
		return nil, time.Time{}, fmt.Errorf(
			"%w: a Codex rollout's session metadata always records a working directory, and no source "+
				"or caller directory was supplied to record", ErrNoTargetCwd)
	}
	startedAt := source.FileModified.UTC()
	if startedAt.IsZero() {
		startedAt = now
	}
	if first := firstRecordedTime(conv.Messages); !first.IsZero() && first.Before(startedAt) {
		startedAt = first
	}

	builder := &codexRolloutBuilder{
		sessionID:      sessionID,
		cwd:            cwd,
		cwdSubstituted: cwdSubstituted,
		cliVersion:     cliVersion,
		clock:          newEntryClock(startedAt, time.RFC3339Nano),
		callOwners:     map[string]struct{}{},
		gitBranch:      source.GitBranch,
		gitRemote:      source.GitRemote,
		opts:           opts,
		sourceFidelity: conv.Fidelity,
	}
	// Disable HTML escaping so conversation text is stored verbatim rather than browser-escaped.
	builder.encoder = json.NewEncoder(&builder.buffer)
	builder.encoder.SetEscapeHTML(false)
	return builder, startedAt, nil
}

// codexRolloutCwd answers the working directory a Codex rollout records: the source's own when the read
// recorded one, else the directory the conversion runs from. substituted says the value is the
// conversion's own observation rather than the source's, which is what session_cwd reports.
func codexRolloutCwd(sourceCwd, fallbackCwd string) (cwd string, substituted bool) {
	// Keep a recorded directory verbatim (trailing spaces can be part of a real directory name); trim
	// only to test presence.
	if strings.TrimSpace(sourceCwd) != "" {
		return sourceCwd, false
	}
	if strings.TrimSpace(fallbackCwd) != "" {
		return fallbackCwd, true
	}
	return "", false
}

func (b *codexRolloutBuilder) rollout(startedAt time.Time) CodexRollout {
	carried := b.carried
	carried.Bytes = b.buffer.Len()
	return CodexRollout{
		SessionID:    b.sessionID,
		CLIVersion:   b.cliVersion,
		FileName:     codexRolloutFileName(b.sessionID, startedAt),
		Directory:    codexRolloutDirectory(startedAt),
		Cwd:          b.cwd,
		StartedAt:    startedAt,
		Data:         bytes.Clone(b.buffer.Bytes()),
		Items:        b.items,
		Carried:      carried,
		Losses:       b.losses(),
		Dispositions: b.dispositions,
	}
}

type codexRolloutBuilder struct {
	buffer    bytes.Buffer
	encoder   *json.Encoder
	sessionID string
	cwd       string
	// cwdSubstituted marks cwd as the conversion's own directory rather than the source's.
	cwdSubstituted bool
	cliVersion     string
	clock          *entryClock
	opts           CodexTargetOptions
	gitBranch      string
	gitRemote      string

	items      []TargetItem
	carried    Carried
	callOwners map[string]struct{}
	// messageIndex keys generated call IDs so unassigned ordinals cannot collide.
	messageIndex int
	// recordPosition, selectionOmission, selectionDroppedText, and dispositions are used only by
	// selected conversions (codex_selection.go).
	recordPosition       int
	selectionOmission    string
	selectionDroppedText bool
	dispositions         []SelectionDisposition

	sourceFidelity Fidelity

	lossReasoning           int
	lossSidechain           int
	lossSystemRecords       int
	lossToolRoleMessages    int
	lossUnclassifiedRoles   int
	lossEmptyUserMessages   int
	lossWhitespaceDialogue  int
	lossNonDialogueText     int
	lossUnresolvedDialogue  int
	lossUnprojectedDialogue int
	lossUnpairedResults     int
	lossUnresolved          int
	lossOutcomes            int
	lossPreBoundary         int
	lossEmptyInputs         int
	lossGeneratedIDs        int
	// lossRepeatedToolIDs counts written calls whose id an earlier call already carried: the read can
	// answer one id on two records, and both are written under the id the source recorded.
	lossRepeatedToolIDs   int
	lossSubagentLinks     int
	lossResultFallbacks   int
	lossResultInstants    int
	lossResultSources     int
	lossEmptyResults      int
	lossWhitespaceResults int
	lossResultBlocks      int
	lossInactiveBranch    int
	lossUnresolvedParents int

	ledger

	sawBoundary bool
	turnOpen    bool
}

func (b *codexRolloutBuilder) write(record codexEnvelope) {
	b.encoder.Encode(record)
}

func (b *codexRolloutBuilder) sessionMeta(startedAt time.Time) {
	payload := codexSessionMetaPayload{
		ID:            b.sessionID,
		Timestamp:     startedAt.Format(time.RFC3339Nano),
		Cwd:           b.cwd,
		Originator:    codexOriginator,
		CLIVersion:    b.cliVersion,
		Source:        codexSourceCLI,
		ThreadSource:  codexThreadSourceUser,
		ModelProvider: strings.TrimSpace(b.opts.Provider),
	}
	if branch := strings.TrimSpace(b.gitBranch); branch != "" || strings.TrimSpace(b.gitRemote) != "" {
		payload.Git = &codexGit{Branch: branch, RepositoryURL: b.gitRemote}
	}
	b.write(codexEnvelope{
		Timestamp: b.clock.next(startedAt),
		Type:      codexRecordSessionMeta,
		Payload:   payload,
	})
}

func (b *codexRolloutBuilder) writeConversation(conv Conversation) {
	line := loweredLine(conv.Messages, conv.Source.Provider)
	b.lossUnresolvedParents = line.unresolved
	for index, message := range conv.Messages {
		b.messageIndex = index
		if line.inactive[index] {
			b.lossInactiveBranch++
			continue
		}
		b.writeMessage(message, nil)
	}
}

// countWithheldRecords states the omission writeMessage would have counted for a record the summary's
// delivery rule kept out of the writer's stream: the record's own text has no record in this target, and
// the conversion's loss report names it exactly as the unflagged run names the same record.
func (b *codexRolloutBuilder) countWithheldRecords(messages []Message) {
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

func (b *codexRolloutBuilder) writeMessage(message Message, plan *selectionRecordPlan) {
	if message.IsSidechain {
		// Exclude sidechains before IsCompactBoundary: a subagent's compact marker must not
		// replace the main conversation's model-visible history.
		b.lossSidechain++
		return
	}
	if message.IsCompactBoundary {
		b.lossPreBoundary = b.carried.Messages
		b.sawBoundary = true
		b.write(codexEnvelope{
			Timestamp: b.clock.next(message.Timestamp),
			Type:      codexRecordCompacted,
			Payload:   codexCompactedPayload{Message: message.Content},
		})
		b.carried.CompactionBoundaries++
		b.items = append(b.items, TargetItem{
			Kind: ItemCompactionBoundary, Text: message.Content,
			SourcePosition: b.recordPosition,
		})
		return
	}
	if message.IsSystem {
		// Suppress provider bookkeeping text while still carrying promoted tool evidence.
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
			// The inherited Codex reader drops whitespace-only messages in handleResponseItem.
			b.lossWhitespaceDialogue++
			if plan != nil {
				b.selectionDroppedText = true
			}
		case text != "" && role == parser.RoleUser:
			b.startTurn(message.Timestamp)
			b.messageItem(ItemUser, codexRoleUser, codexContentInputText, text, message.Timestamp)
		case text != "":
			b.messageItem(ItemAssistant, codexRoleAssistant, codexContentOutputText, text, message.Timestamp)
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

func (b *codexRolloutBuilder) writeToolEvidence(message Message, plan *selectionRecordPlan) {
	for index, call := range message.ToolCalls {
		b.toolCall(index, call, message.Timestamp)
	}
	for index, result := range message.ToolResults {
		if plan != nil && !plan.results[index] {
			continue
		}
		b.toolResult(result, message.Timestamp, plan)
	}
	if plan != nil {
		return
	}
	// Carry the archive's derived ResultContent summary only when the call has no recorded result.
	for _, call := range message.ToolCalls {
		result, ok := derivedResultSummary(call, call.ToolUseID)
		if !ok {
			continue
		}
		if callHasRecordedResult(message.ToolResults, call.ToolUseID) {
			continue
		}
		b.toolResult(result, message.Timestamp, nil)
	}
}

func (b *codexRolloutBuilder) startTurn(at time.Time) {
	id, err := uuid.NewV7()
	turnID := ""
	if err == nil {
		turnID = id.String()
	} else {
		turnID = fmt.Sprintf("%s%08x", codexGeneratedTurnPrefix, b.carried.Turns)
	}
	b.write(codexEnvelope{
		Timestamp: b.clock.next(at),
		Type:      codexRecordTurnContext,
		Payload:   codexTurnContextPayload{TurnID: turnID, Cwd: b.cwd},
	})
	b.carried.Turns++
	b.turnOpen = true
}

func (b *codexRolloutBuilder) messageItem(kind TargetItemKind, role, contentType, text string, at time.Time) {
	if !b.turnOpen {
		b.startTurn(at)
	}
	if role == codexRoleUser {
		b.write(codexEnvelope{
			Timestamp: b.clock.next(at),
			Type:      codexRecordResponseItem,
			Payload: codexMessagePayload{
				Type:    codexItemMessage,
				Role:    role,
				Content: []codexContent{{Type: contentType, Text: text}},
			},
		})
		b.write(codexEnvelope{
			Timestamp: b.clock.next(at),
			Type:      codexRecordEventMsg,
			Payload: codexUserMessagePayload{
				Type:         codexEventUserMessage,
				Message:      text,
				Images:       []any{},
				LocalImages:  []any{},
				TextElements: []any{},
			},
		})
	} else {
		// Codex emits the agent's event_msg before its response_item.
		b.write(codexEnvelope{
			Timestamp: b.clock.next(at),
			Type:      codexRecordEventMsg,
			Payload:   codexAgentMessagePayload{Type: codexEventAgentMessage, Message: text},
		})
		b.write(codexEnvelope{
			Timestamp: b.clock.next(at),
			Type:      codexRecordResponseItem,
			Payload: codexMessagePayload{
				Type:    codexItemMessage,
				Role:    role,
				Content: []codexContent{{Type: contentType, Text: text}},
			},
		})
	}
	b.carried.Messages++
	if kind == ItemUser {
		b.carried.UserMessages++
	} else {
		b.carried.AssistantMessages++
	}
	b.items = append(b.items, TargetItem{
		Kind: kind, Text: text, SourcePosition: b.recordPosition,
	})
}

func (b *codexRolloutBuilder) toolCall(index int, call ToolCall, at time.Time) {
	if !b.turnOpen {
		b.startTurn(at)
	}
	callID := strings.TrimSpace(call.ToolUseID)
	if callID == "" {
		callID = fmt.Sprintf("%s%d_%d", codexGeneratedCallPrefix, b.messageIndex, index)
		b.lossGeneratedIDs++
	}
	input := strings.TrimSpace(call.InputJSON)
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
	b.write(codexEnvelope{
		Timestamp: b.clock.next(at),
		Type:      codexRecordResponseItem,
		Payload: codexFunctionCallPayload{
			Type:      codexItemFunctionCall,
			Name:      name,
			Arguments: input,
			CallID:    callID,
		},
	})
	if _, written := b.callOwners[callID]; written {
		b.lossRepeatedToolIDs++
	}
	b.callOwners[callID] = struct{}{}
	if b.pendingCalls == nil {
		b.pendingCalls = map[string]struct{}{}
	}
	b.pendingCalls[callID] = struct{}{}
	b.carried.ToolCalls++
	b.items = append(b.items, TargetItem{
		Kind: ItemToolCall, CallID: callID, ToolName: name, InputJSON: input,
		SourcePosition: b.recordPosition,
	})
}

func (b *codexRolloutBuilder) toolResult(result ToolResult, at time.Time, plan *selectionRecordPlan) {
	callID := strings.TrimSpace(result.ToolUseID)
	resultIDInferred := false
	if callID == "" {
		pending, ok := b.solePendingCall()
		if !ok {
			b.lossUnpairedResults++
			b.noteSelectionOmission(plan, "the recorded result names no call this conversion wrote, "+
				"so no function_call_output can answer it")
			return
		}
		callID = pending
		resultIDInferred = true
	} else if _, ok := b.callOwners[callID]; !ok {
		b.lossUnpairedResults++
		b.noteSelectionOmission(plan, "the recorded result names a call this conversion did not "+
			"write, so no function_call_output can answer it")
		return
	}
	// Retire the call before representability checks so a later id-less result cannot pair with it.
	delete(b.pendingCalls, callID)
	text, blocks := resultText(result)
	b.lossResultBlocks += blocks
	if strings.TrimSpace(text) == "" {
		if text == "" {
			b.lossEmptyResults++
			b.noteSelectionOmission(plan, "the recorded result holds no output text, and an empty "+
				"function_call_output would read as an empty tool output")
		} else {
			// The inherited Codex reader trims function_call_output and drops whitespace-only text.
			b.lossWhitespaceResults++
			b.noteSelectionOmission(plan, "the recorded result's output is whitespace only, which the "+
				"target's own reader reads as no result at all")
		}
		return
	}
	// Count carried-with-caveat metrics only after omission guards pass.
	if resultIDInferred {
		b.lossGeneratedIDs++
	}
	if result.PersistedOutputUnresolved {
		b.lossUnresolved++
	}
	if strings.TrimSpace(result.Status) != "" {
		b.lossOutcomes++
	}
	if result.Timestamp.IsZero() {
		b.lossResultFallbacks++
	} else if !result.Timestamp.Equal(at) {
		b.lossResultInstants++
	}
	if strings.TrimSpace(result.Source) != "" {
		b.lossResultSources++
	}
	b.write(codexEnvelope{
		Timestamp: b.clock.next(at),
		Type:      codexRecordResponseItem,
		Payload: codexFunctionCallOutputPayload{
			Type:   codexItemFunctionOutput,
			CallID: callID,
			Output: text,
		},
	})
	b.carried.ToolResults++
	b.items = append(b.items, TargetItem{
		Kind: ItemToolResult, CallID: callID, Text: text,
		SourcePosition: b.recordPosition,
	})
}

func (b *codexRolloutBuilder) noteSelectionOmission(plan *selectionRecordPlan, reason string) {
	if plan != nil && b.selectionOmission == "" {
		b.selectionOmission = reason
	}
}
