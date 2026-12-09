package ccc

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

// OpenCodeSession is one converted target session in memory, ready for InstallOpenCodeSession.
// There is no FileName because OpenCode sessions live as rows inside `opencode.db`.
type OpenCodeSession struct {
	SessionID    string                 `json:"session_id"`
	CLIVersion   string                 `json:"cli_version"`
	Cwd          string                 `json:"cwd,omitempty"`
	StartedAt    time.Time              `json:"started_at,omitempty"`
	Data         []byte                 `json:"-"`
	Items        []TargetItem           `json:"-"`
	Carried      Carried                `json:"carried"`
	Losses       []Loss                 `json:"losses"`
	Dispositions []SelectionDisposition `json:"-"`
}

// OpenCodeTargetOptions configures one conversion to OpenCode. Provider, Model, and Agent are the
// target home's own probed answers, never the source's.
type OpenCodeTargetOptions struct {
	CLIVersion     string
	SessionID      string
	Provider       string
	Model          string
	ModelVariant   string
	Agent          string
	ProviderDetail string
	Now            time.Time
	MaxToolNames   int
}

func convertToOpenCodeTarget(bound boundSource, in targetConvertInput) (convertedTarget, error) {
	conv := bound.snapshot()
	session, err := ConvertToOpenCodeSession(conv, OpenCodeTargetOptions{
		CLIVersion:     in.CLIVersion,
		Provider:       in.Provider,
		Model:          in.Model,
		ModelVariant:   in.ModelVariant,
		Agent:          in.Agent,
		ProviderDetail: in.ProviderDetail,
		Now:            in.Now,
		MaxToolNames:   in.MaxToolNames,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:        session.SessionID,
		Cwd:       session.Cwd,
		StartedAt: session.StartedAt,
		Data:      session.Data,
		Carried:   session.Carried,
		Losses:    session.Losses,
		Raw:       session,
	}, nil
}

// ConvertToOpenCodeSession turns a Conversation into OpenCode's import document without writing to
// disk. Refuses ErrNoTargetCwd when the source recorded no working directory, because the importer
// requires `--directory`.
func ConvertToOpenCodeSession(conv Conversation, opts OpenCodeTargetOptions) (OpenCodeSession, error) {
	// Keep conv.Source.Cwd verbatim: paths may have leading/trailing spaces; trim only to test emptiness.
	cwd := conv.Source.Cwd
	if strings.TrimSpace(cwd) == "" {
		return OpenCodeSession{}, fmt.Errorf("%w: the OpenCode importer records the session's working "+
			"directory and refuses a session whose directory is unknown", ErrNoTargetCwd)
	}
	sessionID := strings.TrimSpace(opts.SessionID)
	if sessionID == "" {
		id, err := openCodeFreshID(openCodeSessionIDPrefix)
		if err != nil {
			return OpenCodeSession{}, err
		}
		sessionID = id
	}
	converter := newOpenCodeConverter(conv, opts, sessionID, cwd)
	if err := converter.convert(); err != nil {
		return OpenCodeSession{}, err
	}
	return converter.session()
}

type openCodeCall struct {
	ID                       string
	Name                     string
	ResultPosition           int
	ResultHandle             resultHandle
	Source                   ToolCall
	At                       time.Time
	Result                   *ToolResult
	ResultAt                 time.Time
	recordedEvents           bool
	inferredResultID         bool
	resultCompletionFallback bool
	generatedID              bool
}

type openCodePlan struct {
	calls []*openCodeCall
}

type openCodeConverter struct {
	conv      Conversation
	opts      OpenCodeTargetOptions
	sessionID string
	cwd       string

	document               openCodeDocument
	items                  []TargetItem
	carried                Carried
	selected               bool
	plannedResultsOnRecord int
	itemPosition           int
	dispositions           []SelectionDisposition
	writtenUnitResults     map[resultHandle]bool

	plan        []openCodePlan
	calls       map[string]*openCodeCall
	usedCallIDs map[string]struct{}
	clock       openCodeClock
	ledger

	lossCoalesced                   int
	lossInactiveBranch              int
	lossUnresolvedParent            int
	lossSidechain                   int
	lossSystemRecords               int
	lossToolRoles                   int
	lossUnclassified                int
	lossEmptyUser                   int
	lossEmptyAssistant              int
	lossNonDialogue                 int
	lossWhitespace                  int
	lossUnresolvedDialogue          int
	lossUnprojectedDialogue         int
	lossReasoning                   int
	lossNonAssistantReasoning       int
	lossUnpairedCalls               int
	lossUnpairedResults             int
	lossRepeatedResults             int
	lossNonterminal                 int
	lossEmptyResults                int
	lossWhitespaceRes               int
	lossResultBlocks                int
	lossUnresolved                  int
	lossStatuses                    int
	lossSubagentLinks               int
	lossResultSources               int
	lossEmptyInputs                 int
	lossGeneratedIDs                int
	lossResultCompletionFallbacks   int
	lossResultCompletionAdjustments int
	lossSubstitutedRecordInstants   int
	lossSyntheticCalls              int
	lossPreBoundary                 int
	lossEmptySummaries              int
	lossMessageModels               int
	lossModelFromTarget             int
	lossModelUnnamed                int
	lossGeneratedAgent              int
	lossCompactionReason            int
	lossCompletion                  int
	lossCompactionCalls             int
	lossCompactionResults           int
	sawBoundary                     bool
}

func newOpenCodeConverter(
	conv Conversation, opts OpenCodeTargetOptions, sessionID, cwd string,
) *openCodeConverter {
	start := opts.Now.UTC()
	if start.IsZero() {
		start = time.Now().UTC()
	}
	if first := firstMessageTime(conv.Messages); !first.IsZero() {
		start = first.UTC()
	}
	converter := &openCodeConverter{
		conv:      conv,
		opts:      opts,
		sessionID: sessionID,
		cwd:       cwd,
		calls:     map[string]*openCodeCall{},
		ledger:    ledger{pendingCalls: map[string]struct{}{}},
		plan:      make([]openCodePlan, len(conv.Messages)),
	}
	converter.clock.lastMessage = start.UnixMilli()
	converter.clock.lastInstant = start.UnixMilli()
	converter.document = openCodeDocument{
		Info: openCodeSessionInfo{
			ID:        sessionID,
			ProjectID: "", // required by importer and overwritten from --directory
			Cost:      0,
			Tokens:    openCodeTokens{},
			Time:      openCodeTimeSpan{Created: start.UnixMilli(), Updated: start.UnixMilli()},
			Location:  openCodeLocation{Directory: cwd},
		},
	}
	if model := converter.sessionModel(); model != nil {
		converter.document.Info.Model = model
	}
	return converter
}

func (c *openCodeConverter) sessionModel() *openCodeModel {
	provider := strings.TrimSpace(c.opts.Provider)
	model := strings.TrimSpace(c.opts.Model)
	if provider == "" || model == "" {
		return nil
	}
	return &openCodeModel{ID: model, ProviderID: provider, Variant: strings.TrimSpace(c.opts.ModelVariant)}
}

func (c *openCodeConverter) convert() error {
	line := loweredLine(c.conv.Messages, c.conv.Source.Provider)
	c.lossUnresolvedParent = line.unresolved
	c.planToolEvidence(line.inactive)
	return c.writeConversation(line.inactive)
}

func (c *openCodeConverter) planToolEvidence(inactive []bool) {
	c.reserveRecordedCallIDs()
	for index, message := range c.conv.Messages {
		if inactive[index] || message.IsSidechain {
			continue
		}
		calls := distinctCalls(message, func(_ int, call ToolCall) ToolCall { return call }, &c.lossCoalesced)
		for _, call := range calls {
			id := strings.TrimSpace(call.ToolUseID)
			madeID := false
			if id == "" {
				id = c.freshCallID(index, len(c.plan[index].calls))
				madeID = true
			}
			entry := &openCodeCall{
				ID: id, Name: call.Name, Source: call, At: message.Timestamp, generatedID: madeID,
			}
			c.plan[index].calls = append(c.plan[index].calls, entry)
			c.calls[id] = entry
			c.ledger.pendingCalls[id] = struct{}{}
		}
		for _, result := range message.ToolResults {
			if !openCodeResultStatesAnOutcome(result.Status) {
				// Progress events must not consume pendingCalls, but mark recordedEvents so an archive's
				// derived summary of that progress text is not promoted to an outcome below.
				if entry, ok := c.calls[c.callNamedByResult(result)]; ok {
					entry.recordedEvents = true
				}
				c.lossNonterminal++
				continue
			}
			id := strings.TrimSpace(result.ToolUseID)
			inferred := false
			if id == "" {
				sole, ok := c.solePendingCall()
				if !ok {
					c.lossUnpairedResults++
					continue
				}
				id = sole
				inferred = true
			}
			entry, ok := c.calls[id]
			if !ok {
				c.lossUnpairedResults++
				continue
			}
			if entry.Result != nil {
				c.lossRepeatedResults++
				continue
			}
			stored := result
			entry.Result = &stored
			entry.ResultAt = message.Timestamp
			if !result.Timestamp.IsZero() {
				entry.ResultAt = result.Timestamp
			} else {
				entry.resultCompletionFallback = true
			}
			entry.inferredResultID = inferred
			delete(c.ledger.pendingCalls, id)
		}
	}
	for _, plan := range c.plan {
		for _, entry := range plan.calls {
			if entry.Result != nil || entry.recordedEvents {
				continue
			}
			result, ok := derivedResultSummary(entry.Source, entry.ID)
			if !ok {
				continue
			}
			entry.Result = &result
			entry.ResultAt = entry.At
			entry.resultCompletionFallback = true
		}
	}
}

func (c *openCodeConverter) callNamedByResult(result ToolResult) string {
	if id := strings.TrimSpace(result.ToolUseID); id != "" {
		return id
	}
	id, _ := c.solePendingCall()
	return id
}

func (c *openCodeConverter) writeConversation(inactive []bool) error {
	for index, message := range c.conv.Messages {
		if inactive[index] {
			c.lossInactiveBranch++
			continue
		}
		if err := c.writeMessage(message, c.plan[index].calls); err != nil {
			return err
		}
	}
	return nil
}

// countWithheldRecords states the omission writeMessage would have counted for a record the summary's
// delivery rule kept out of the writer's stream: the record's own text has no record in this target, and
// the conversion's loss report names it exactly as the unflagged run names the same record.
func (c *openCodeConverter) countWithheldRecords(messages []Message) {
	for _, message := range messages {
		if message.IsSidechain {
			c.lossSidechain++
			continue
		}
		if message.IsSystem {
			c.lossSystemRecords++
			c.countWithheldResults(message.ToolResults)
			continue
		}
		role := parser.RoleType(message.Role)
		reasoning := strings.TrimSpace(message.Thinking) != ""
		if role != parser.RoleUser && role != parser.RoleAssistant {
			switch role {
			case parser.RoleTool:
				c.lossToolRoles++
			case parser.RoleSystem:
				c.lossSystemRecords++
			default:
				c.lossUnclassified++
			}
			if reasoning {
				c.lossNonAssistantReasoning++
			}
			c.countWithheldResults(message.ToolResults)
			continue
		}
		if reasoning {
			if role == parser.RoleAssistant {
				c.lossReasoning++
			} else {
				c.lossNonAssistantReasoning++
			}
		}
		dialogue := dialogueOf(message)
		text := dialogue.Text
		if dialogueLossOf(dialogue) == dialogueLossUnresolved {
			c.lossUnresolvedDialogue++
		} else if dialogueLossOf(dialogue) == dialogueLossUnprojected {
			c.lossUnprojectedDialogue++
		}
		if role == parser.RoleUser {
			switch {
			case text != "" && strings.TrimSpace(text) == "":
				c.lossWhitespace++
			case text == "" && !reasoning:
				if strings.TrimSpace(message.Content) == "" {
					c.lossEmptyUser++
				} else {
					c.lossNonDialogue++
				}
			}
			c.countWithheldResults(message.ToolResults)
			continue
		}
		if text != "" && strings.TrimSpace(text) == "" {
			c.lossWhitespace++
		} else if !reasoning && text == "" {
			c.lossEmptyAssistant++
		}
		c.countWithheldResults(message.ToolResults)
	}
}

func (c *openCodeConverter) countWithheldResults(results []ToolResult) {
	for _, result := range results {
		if !openCodeResultStatesAnOutcome(result.Status) {
			c.lossNonterminal++
		} else {
			c.lossUnpairedResults++
		}
	}
}

func (c *openCodeConverter) writeMessage(message Message, calls []*openCodeCall) error {
	if message.IsSidechain {
		c.lossSidechain++
		return nil
	}
	if message.IsCompactBoundary {
		return c.writeCompaction(message, calls)
	}
	if message.IsSystem {
		c.lossSystemRecords++
		return c.writeSynthesizedToolEvidence(calls, message.Timestamp)
	}
	role := parser.RoleType(message.Role)
	reasoning := strings.TrimSpace(message.Thinking) != ""
	if role != parser.RoleUser && role != parser.RoleAssistant {
		switch role {
		case parser.RoleTool:
			c.lossToolRoles++
		case parser.RoleSystem:
			c.lossSystemRecords++
		default:
			c.lossUnclassified++
		}
		if reasoning {
			c.lossNonAssistantReasoning++
		}
		return c.writeSynthesizedToolEvidence(calls, message.Timestamp)
	}
	if reasoning {
		if role == parser.RoleAssistant {
			c.lossReasoning++
		} else {
			c.lossNonAssistantReasoning++
		}
	}
	dialogue := dialogueOf(message)
	text := dialogue.Text
	if dialogueLossOf(dialogue) == dialogueLossUnresolved {
		c.lossUnresolvedDialogue++
	} else if dialogueLossOf(dialogue) == dialogueLossUnprojected {
		c.lossUnprojectedDialogue++
	}
	if role == parser.RoleUser {
		switch {
		case text != "" && strings.TrimSpace(text) == "":
			c.lossWhitespace++
			return c.writeSynthesizedToolEvidence(calls, message.Timestamp)
		case text != "":
			if err := c.writeUserMessage(text, message.Timestamp); err != nil {
				return err
			}
			return c.writeSynthesizedToolEvidence(calls, message.Timestamp)
		case len(calls) == 0 && !reasoning && c.plannedResultsOnRecord == 0:
			if strings.TrimSpace(message.Content) == "" {
				c.lossEmptyUser++
			} else {
				c.lossNonDialogue++
			}
			return nil
		default:
			return c.writeSynthesizedToolEvidence(calls, message.Timestamp)
		}
	}
	return c.writeAssistantMessage(message, text, calls, false)
}

func (c *openCodeConverter) writeUserMessage(text string, at time.Time) error {
	id, err := openCodeFreshID(openCodeMessageIDPrefix)
	if err != nil {
		return err
	}
	files := []openCodeFile{}
	created, substituted := c.clock.next(at)
	if substituted {
		c.lossSubstitutedRecordInstants++
	}
	c.document.Messages = append(c.document.Messages, openCodeMessage{
		ID:    id,
		Time:  openCodeTimeSpan{Created: created},
		Type:  openCodeMessageUser,
		Text:  text,
		Files: &files,
	})
	c.items = append(c.items, TargetItem{Kind: ItemUser, Text: text, SourcePosition: c.itemPosition})
	c.carried.Messages++
	c.carried.UserMessages++
	c.carried.Turns++
	return nil
}

func (c *openCodeConverter) writeAssistantMessage(
	message Message, text string, calls []*openCodeCall, synthesized bool,
) error {
	// Reserve the message's own created instant before emitting tool parts so a later result
	// timestamp cannot become the message's start; roll back both if the message is empty.
	reservedMessage, reservedInstant := c.clock.lastMessage, c.clock.lastInstant
	created, substituted := c.clock.next(message.Timestamp)
	parts := make([]openCodePart, 0, len(calls)+2)
	whitespaceDialogue := false
	if trace := message.Thinking; strings.TrimSpace(trace) != "" {
		parts = append(parts, openCodePart{Type: openCodePartReasoning, Text: trace})
	}
	switch {
	case text != "" && strings.TrimSpace(text) == "":
		c.lossWhitespace++
		whitespaceDialogue = true
	case text != "":
		parts = append(parts, openCodePart{Type: openCodePartText, Text: text})
	}
	for _, call := range calls {
		part, ok, err := c.toolPart(call, created)
		if err != nil {
			return err
		}
		if ok {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		// Release clock reservations when no part was written so empty records never advance the floor.
		c.clock.lastMessage, c.clock.lastInstant = reservedMessage, reservedInstant
		if synthesized || whitespaceDialogue {
			return nil
		}
		c.lossEmptyAssistant++
		return nil
	}
	id, err := openCodeFreshID(openCodeMessageIDPrefix)
	if err != nil {
		return err
	}
	// OpenCode 2.2.5 silently drops assistant messages lacking time.completed.
	span := openCodeTimeSpan{Created: created, Completed: created}
	c.document.Messages = append(c.document.Messages, openCodeMessage{
		ID:      id,
		Time:    span,
		Type:    openCodeMessageAssistant,
		Agent:   c.agent(),
		Model:   c.messageModel(message),
		Content: parts,
	})
	if synthesized {
		c.lossSyntheticCalls++
	}
	c.lossCompletion++
	if substituted {
		c.lossSubstitutedRecordInstants++
	}
	c.carried.Messages++
	c.carried.AssistantMessages++
	if dialogue := openCodePartsDialogue(parts); strings.TrimSpace(dialogue) != "" {
		c.items = append(c.items, TargetItem{
			Kind: ItemAssistant, Text: dialogue, SourcePosition: c.itemPosition,
		})
	}
	return nil
}

func (c *openCodeConverter) writeSynthesizedToolEvidence(calls []*openCodeCall, at time.Time) error {
	if len(calls) == 0 {
		return nil
	}
	return c.writeAssistantMessage(Message{Timestamp: at}, "", calls, true)
}

func (c *openCodeConverter) writeCompaction(message Message, calls []*openCodeCall) error {
	if strings.TrimSpace(message.Content) == "" {
		c.lossEmptySummaries++
	}
	id, err := openCodeFreshID(openCodeMessageIDPrefix)
	if err != nil {
		return err
	}
	c.lossPreBoundary = c.carried.Messages
	c.sawBoundary = true
	c.lossCompactionReason++
	if c.selected {
		c.lossCompactionCalls += len(calls)
		c.lossCompactionResults += c.plannedResultsOnRecord
	}
	summary := message.Content
	created, substituted := c.clock.next(message.Timestamp)
	if substituted {
		c.lossSubstitutedRecordInstants++
	}
	c.document.Messages = append(c.document.Messages, openCodeMessage{
		ID:      id,
		Time:    openCodeTimeSpan{Created: created},
		Type:    openCodeMessageCompaction,
		Summary: &summary,
		Status:  openCodeCompactionStatus,
		Reason:  openCodeCompactionReason,
	})
	c.items = append(c.items, TargetItem{
		Kind: ItemCompactionBoundary, Text: message.Content, SourcePosition: c.itemPosition,
	})
	c.carried.Messages++
	c.carried.CompactionBoundaries++
	return nil
}

func (c *openCodeConverter) toolPart(call *openCodeCall, floor int64) (openCodePart, bool, error) {
	if call.Result == nil {
		c.lossUnpairedCalls++
		return openCodePart{}, false, nil
	}
	text, blocks := resultText(*call.Result)
	c.lossResultBlocks += blocks
	if strings.TrimSpace(text) == "" {
		if text == "" {
			c.lossEmptyResults++
		} else {
			c.lossWhitespaceRes++
		}
		return openCodePart{}, false, nil
	}
	input, ok := openCodeInputObject(call.Source.InputJSON)
	var state *openCodeToolState
	switch status := strings.ToLower(strings.TrimSpace(call.Result.Status)); status {
	case "errored", "error", "failed", "failure":
		state = &openCodeToolState{
			Status: openCodeToolError,
			Input:  input,
			Error:  &openCodeToolFail{Type: openCodeToolErrorType, Message: text},
		}
	case "", openCodeToolCompleted:
		state = &openCodeToolState{
			Status:  openCodeToolCompleted,
			Input:   input,
			Content: []openCodeBlock{{Type: openCodePartText, Text: text}},
		}
	default:
		c.lossStatuses++
		return openCodePart{}, false, nil
	}
	// Count carried-with-caveat metrics only past omission guards above.
	if !ok {
		c.lossEmptyInputs++
	}
	if call.Result.PersistedOutputUnresolved {
		c.lossUnresolved++
	}
	if strings.TrimSpace(call.Result.Source) != "" {
		c.lossResultSources++
	}
	if call.generatedID || call.inferredResultID {
		c.lossGeneratedIDs++
	}
	if strings.TrimSpace(call.Source.SubagentSessionID) != "" {
		c.lossSubagentLinks++
	}
	if call.resultCompletionFallback {
		c.lossResultCompletionFallbacks++
	}
	if name := strings.TrimSpace(call.Source.Name); name != "" {
		c.noteToolName(name)
	}
	c.carried.ToolCalls++
	c.carried.ToolResults++
	c.items = append(c.items,
		TargetItem{Kind: ItemToolCall, CallID: call.ID, ToolName: call.Name, InputJSON: string(input),
			SourcePosition: c.itemPosition},
		TargetItem{Kind: ItemToolResult, CallID: call.ID, Text: text,
			Status: openCodePartOutcome(state.Status), SourcePosition: c.selectedResultPosition(call)},
	)
	created, completed := c.clock.span(floor, call.ResultAt)
	// Counted alongside (not mutually exclusive with) result_completion_fallbacks when a fallback
	// timestamp itself precedes created and must be clamped up.
	if at := call.ResultAt.UTC().UnixMilli(); !call.ResultAt.IsZero() && at < created {
		c.lossResultCompletionAdjustments++
	}
	if c.selected && call.ResultHandle != (resultHandle{}) {
		if c.writtenUnitResults == nil {
			c.writtenUnitResults = make(map[resultHandle]bool)
		}
		c.writtenUnitResults[call.ResultHandle] = true
	}
	return openCodePart{
		Type:  openCodePartTool,
		ID:    call.ID,
		Name:  call.Name,
		State: state,
		Time:  &openCodeTimeSpan{Created: created, Completed: completed},
	}, true, nil
}

func (c *openCodeConverter) selectedResultPosition(call *openCodeCall) int {
	if c.selected {
		return call.ResultPosition
	}
	return c.itemPosition
}

func (c *openCodeConverter) agent() string {
	if agent := strings.TrimSpace(c.opts.Agent); agent != "" {
		return agent
	}
	c.lossGeneratedAgent++
	return openCodeDefaultAgent
}

func (c *openCodeConverter) messageModel(message Message) *openCodeModel {
	provider := strings.TrimSpace(c.opts.Provider)
	model := strings.TrimSpace(message.Model)
	c.lossMessageModels++
	if model == "" {
		if model = strings.TrimSpace(c.opts.Model); model != "" {
			c.lossModelFromTarget++
		} else {
			c.lossModelUnnamed++
		}
	}
	return &openCodeModel{ID: model, ProviderID: provider}
}

func (c *openCodeConverter) session() (OpenCodeSession, error) {
	if c.clock.lastInstant > c.document.Info.Time.Updated {
		c.document.Info.Time.Updated = c.clock.lastInstant
	}
	data, err := json.Marshal(c.document)
	if err != nil {
		return OpenCodeSession{}, fmt.Errorf("encoding the OpenCode import document: %w", err)
	}
	c.carried.Bytes = len(data)
	loss := c.losses()
	return OpenCodeSession{
		SessionID:    c.sessionID,
		CLIVersion:   c.opts.CLIVersion,
		Cwd:          c.cwd,
		StartedAt:    time.UnixMilli(c.document.Info.Time.Created).UTC(),
		Data:         data,
		Items:        c.items,
		Carried:      c.carried,
		Losses:       loss,
		Dispositions: c.dispositions,
	}, nil
}

// reserveRecordedCallIDs reserves every recorded call/result ID (including inactive records) so a
// minted ID can never alias a recorded call or steal an unpaired result.
func (c *openCodeConverter) reserveRecordedCallIDs() {
	c.usedCallIDs = make(map[string]struct{})
	for _, message := range c.conv.Messages {
		for _, call := range message.ToolCalls {
			if id := strings.TrimSpace(call.ToolUseID); id != "" {
				c.usedCallIDs[id] = struct{}{}
			}
		}
		for _, result := range message.ToolResults {
			if id := strings.TrimSpace(result.ToolUseID); id != "" {
				c.usedCallIDs[id] = struct{}{}
			}
		}
	}
}

func (c *openCodeConverter) freshCallID(messageIndex, callIndex int) string {
	base := openCodeCallID(messageIndex, callIndex)
	id := base
	for suffix := 1; ; suffix++ {
		if _, taken := c.usedCallIDs[id]; !taken {
			break
		}
		id = fmt.Sprintf("%s_%d", base, suffix)
	}
	c.usedCallIDs[id] = struct{}{}
	return id
}
