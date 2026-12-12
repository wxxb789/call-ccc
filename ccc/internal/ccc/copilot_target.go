package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
	"go.yaml.in/yaml/v3"
)

// CopilotSession is one converted Copilot CLI session in memory, ready to install.
type CopilotSession struct {
	SessionID  string       `json:"session_id"`
	CLIVersion string       `json:"cli_version"`
	FileName   string       `json:"file_name"`
	Directory  string       `json:"directory"`
	Cwd        string       `json:"cwd,omitempty"`
	StartedAt  time.Time    `json:"started_at,omitempty"`
	Data       []byte       `json:"-"`
	Workspace  []byte       `json:"-"`
	Items      []TargetItem `json:"-"`
	Carried    Carried      `json:"carried"`
	Losses     []Loss       `json:"losses"`
}

// CopilotTargetOptions configures one Copilot CLI conversion. SessionID and CLIVersion are normally
// left empty so the writer mints a fresh UUID and uses the probed or pinned version.
type CopilotTargetOptions struct {
	SessionID    string
	CLIVersion   string
	Now          time.Time
	MaxToolNames int
}

func convertToCopilotTarget(bound boundSource, in targetConvertInput) (convertedTarget, error) {
	conv := bound.snapshot()
	session, err := ConvertToCopilotSession(conv, CopilotTargetOptions{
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

// copilotRoute is goal 0015's target: a GitHub Copilot CLI 1.0.125 session directory, installed under
// the harness's own session-state root, verified through its own ACP loader and one real resume turn.
func copilotRoute() targetRoute {
	return targetRoute{
		Name:          TargetCopilot,
		Format:        CopilotTargetFormat,
		HomeEnv:       copilotHomeEnv,
		BinaryDefault: CopilotBinaryDefault,
		PinVersion:    CopilotFormatVersion,
		FormatLimits:  copilotFormatLimits(),
		ResolveHome:   ResolveCopilotHome,
		Probe:         ProbeCopilotBinary,
		Facts:         copilotFacts,
		DryRunWarnings: func(targetFacts, harnessProbe) []string {
			return nil
		},
		Convert: convertToCopilotTarget,
		Install: func(_ context.Context, session convertedTarget, in targetInstallInput) (string, string, error) {
			return InstallCopilotSession(session.Raw.(CopilotSession), in.Home)
		},
		// The harness's own discovery root: it reads `<home>/session-state/<id>/events.jsonl`.
		StructureRoot: func(home string) string { return home },
		ReadBack: func(ctx context.Context, root string, session convertedTarget, cfg config.Config) (StructureVerification, error) {
			return VerifyCopilotSessionStructure(ctx, root, session.Raw.(CopilotSession), cfg)
		},
		Load: func(ctx context.Context, in targetVerificationInput) LoadVerification {
			return VerifyCopilotLoad(ctx, CopilotLoadOptions{
				Home: in.Home, Binary: in.Binary, SessionID: in.SessionID, Cwd: in.Cwd,
				Directory: in.Directory, Installed: in.Path,
				Timeout: in.Timeout, Stderr: in.Stderr,
			})
		},
		Resume: func(ctx context.Context, in targetVerificationInput) ResumeVerification {
			return VerifyCopilotResume(ctx, CopilotResumeOptions{
				Home: in.Home, Binary: in.Binary, SessionID: in.SessionID, Cwd: in.Cwd,
				SessionPath: in.Path, Prompt: in.Prompt, Timeout: in.Timeout, Stderr: in.Stderr,
			})
		},
		Invocation: func(session convertedTarget, in targetInvocationInput) targetInvocation {
			binary := invocationBinary(in.Binary, in.Probe)
			arguments, _ := copilotResumeArguments(session.ID, "")
			_, execArguments := copilotResumeArguments(session.ID, resumePromptPlaceholder)
			return targetInvocation{
				Arguments:     append([]string{binary}, arguments...),
				ExecArguments: append([]string{binary}, execArguments...),
				Environment:   map[string]string{copilotHomeEnv: in.Home},
				WorkingDir:    session.Cwd,
			}
		},
		Fields: func(session convertedTarget, facts targetFacts) targetFacts {
			facts.CLIVersion = session.Raw.(CopilotSession).CLIVersion
			return facts
		},
		StructureMethod:       structureMethodCopilot,
		StructureMethodDryRun: structureMethodCopilotDryRun,
		LoadMethod:            loadMethodCopilot,
		ResumeMethod:          resumeMethodCopilot,
		StructureReader:       structureReaderCopilot,
	}
}

// copilotFacts records which version the records are written as. No provider binding is written: an
// assistant record carries the source's model as attribution where the read recorded one, and the
// resumed turn's provider and model come from the target home's configuration.
func copilotFacts(_ context.Context, in targetFactsInput) targetFacts {
	facts := targetFacts{CLIVersion: CopilotFormatVersion, CLIVersionSource: "writer-pin"}
	if in.Probe.Version != "" {
		facts.CLIVersion = in.Probe.Version
		facts.CLIVersionSource = "probe"
	}
	facts.ProviderSource = "unrecorded"
	facts.ProviderDetail = "no provider binding is recorded: an assistant record carries the model the " +
		"read recorded for that message, never a target endpoint; the resumed turn's provider and " +
		"model come from the target home's own configuration"
	return facts
}

// ConvertToCopilotSession turns a Conversation into the two files GitHub Copilot CLI 1.0.125 reads
// from one session directory, without writing to disk. The source's working directory is required: a
// session records one and `--resume` reports the recorded directory it cannot enter.
func ConvertToCopilotSession(conv Conversation, opts CopilotTargetOptions) (CopilotSession, error) {
	if strings.TrimSpace(conv.Source.Cwd) == "" {
		return CopilotSession{}, ErrNoTargetCwd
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
			return CopilotSession{}, fmt.Errorf("generating a target session id: %w", err)
		}
		sessionID = generated
	}
	cliVersion := strings.TrimSpace(opts.CLIVersion)
	if cliVersion == "" {
		cliVersion = CopilotFormatVersion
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
	builder := &copilotSessionBuilder{
		sessionID:      sessionID,
		cwd:            conv.Source.Cwd,
		branch:         conv.Source.GitBranch,
		cliVersion:     cliVersion,
		startedAt:      startedAt,
		updatedAt:      startedAt,
		clock:          newEntryClock(startedAt, copilotInstantLayout),
		opts:           opts,
		sourceFidelity: conv.Fidelity,
		writtenResults: map[string]struct{}{},
	}
	builder.encoder = json.NewEncoder(&builder.events)
	builder.encoder.SetEscapeHTML(false)
	builder.writeConversation(conv.Messages, conv.Source.Provider)
	if builder.err != nil {
		return CopilotSession{}, fmt.Errorf("writing the session's event log: %w", builder.err)
	}
	carried := builder.carried
	carried.Bytes = builder.events.Len()
	workspace, err := copilotWorkspaceBytes(copilotWorkspace{
		ID: sessionID, Cwd: conv.Source.Cwd, ClientName: "ccc", LastClientName: "ccc",
		CreatedAt: startedAt, UpdatedAt: builder.updatedAt,
	})
	if err != nil {
		return CopilotSession{}, fmt.Errorf("rendering the session's workspace metadata: %w", err)
	}
	return CopilotSession{
		SessionID:  sessionID,
		CLIVersion: cliVersion,
		FileName:   copilotEventsFileName,
		Directory:  sessionID,
		Cwd:        conv.Source.Cwd,
		StartedAt:  startedAt,
		Data:       bytes.Clone(builder.events.Bytes()),
		Workspace:  workspace,
		Items:      builder.items,
		Carried:    carried,
		Losses:     builder.losses(),
	}, nil
}

// copilotResult is one planned tool completion: the recorded output, the boolean the target's
// completion record requires, and the source record position that produced it. A derived completion
// (no source result record) stays with its call; every recorded result is emitted when its own source
// record is written.
type copilotResult struct {
	text    string
	success bool
	at      time.Time
	record  int
	derived bool
}

type copilotSessionBuilder struct {
	events         bytes.Buffer
	encoder        *json.Encoder
	sessionID      string
	cwd            string
	branch         string
	cliVersion     string
	startedAt      time.Time
	updatedAt      time.Time
	clock          *entryClock
	opts           CopilotTargetOptions
	sourceFidelity Fidelity

	parentID *string
	items    []TargetItem
	carried  Carried
	ledger

	writtenResults map[string]struct{}
	startIndex     int
	err            error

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
	lossRepeatedResults   int
	lossUnpairedCalls     int
	lossEmptyResults      int
	lossWhitespaceResult  int
	lossResultBlocks      int
	lossPreCallResults    int
	lossUnresolvedResult  int
	lossStatuses          int
	lossEmptyInputs       int
	lossCoalesced         int
	lossRepeatedToolIDs   int
	lossSubagentLinks     int
	lossResultSources     int
	lossModels            int
	lossStartInstants     int
	lossPreBoundary       int
	lossBoundaries        int
	lossEmptySummary      int
	lossInactiveBranch    int
	lossUnresolvedParents int
	lossUnrepresentable   int
	lossUnresolved        int
	lossUnprojected       int
}

func (b *copilotSessionBuilder) writeConversation(messages []Message, provider string) {
	line := loweredLine(messages, provider)
	b.lossUnresolvedParents = line.unresolved
	plans := b.planResults(messages, line.inactive)
	b.writeSessionStart()
	for index, message := range messages {
		if line.inactive[index] {
			b.lossInactiveBranch++
			continue
		}
		if message.IsSidechain {
			b.lossSidechain++
			continue
		}
		if message.IsCompactBoundary {
			b.lossBoundaries++
			if strings.TrimSpace(message.Content) == "" {
				b.lossEmptySummary++
			}
			continue
		}
		if index < b.startIndex {
			b.lossPreBoundary++
			continue
		}
		b.writeMessage(message, plans)
		b.writeCompletions(index, message, plans)
	}
}

// planResults scans the records the writer will walk so a call is written only when the read holds a
// terminal, writable outcome for it: the target's completion record carries the boolean success the
// source's own outcome word establishes.
func (b *copilotSessionBuilder) planResults(messages []Message, inactive []bool) map[string]copilotResult {
	plans := map[string]copilotResult{}
	callAt := map[string]int{}
	resultsSeen := map[string]struct{}{}
	lastBoundary := -1
	for index, message := range messages {
		if inactive[index] || message.IsSidechain {
			continue
		}
		if message.IsCompactBoundary {
			lastBoundary = index
		}
	}
	if lastBoundary >= 0 {
		b.startIndex = lastBoundary + 1
	}
	for index, message := range messages {
		if index < b.startIndex || inactive[index] || message.IsSidechain {
			continue
		}
		for _, call := range message.ToolCalls {
			id := strings.TrimSpace(call.ToolUseID)
			if id == "" {
				continue
			}
			if _, recorded := callAt[id]; !recorded {
				callAt[id] = index
			}
		}
	}
	for index, message := range messages {
		if index < b.startIndex || inactive[index] || message.IsSidechain {
			continue
		}
		for _, result := range message.ToolResults {
			id := strings.TrimSpace(result.ToolUseID)
			text, blocks := resultText(result)
			blocks = copilotNonTextResultBlocks(result, text, blocks)
			b.lossResultBlocks += blocks
			if result.PersistedOutputUnresolved {
				text = ""
				b.lossUnresolvedResult++
			}
			if id == "" {
				b.lossUnpairedResults++
				continue
			}
			resultsSeen[id] = struct{}{}
			if callIndex, called := callAt[id]; called && index < callIndex {
				// The source read holds this outcome before its call. A completion written after the
				// call would present an order the source never recorded, and one written before it
				// would be an orphan event; neither is the harness's own sequence.
				b.lossPreCallResults++
				continue
			}
			if strings.TrimSpace(text) == "" {
				if text == "" {
					b.lossEmptyResults++
				} else {
					b.lossWhitespaceResult++
				}
				continue
			}
			if _, planned := plans[id]; planned {
				b.lossRepeatedResults++
				continue
			}
			success, representable := copilotResultSuccess(result.Status)
			if !representable {
				b.lossStatuses++
				continue
			}
			if strings.TrimSpace(result.Source) != "" {
				b.lossResultSources++
			}
			plans[id] = copilotResult{
				text: text, success: success, at: resultInstant(result, message), record: index,
			}
		}
	}
	for index, message := range messages {
		if index < b.startIndex || inactive[index] || message.IsSidechain {
			continue
		}
		for _, call := range message.ToolCalls {
			id := strings.TrimSpace(call.ToolUseID)
			if id == "" {
				continue
			}
			if _, recorded := resultsSeen[id]; recorded {
				continue
			}
			if _, planned := plans[id]; planned {
				continue
			}
			derived, ok := derivedResultSummary(call, id)
			if !ok {
				continue
			}
			text, blocks := resultText(derived)
			blocks = copilotNonTextResultBlocks(derived, text, blocks)
			b.lossResultBlocks += blocks
			if strings.TrimSpace(text) == "" {
				b.lossEmptyResults++
				continue
			}
			plans[id] = copilotResult{
				text: text, success: true, at: message.Timestamp, record: index, derived: true,
			}
		}
	}
	for id := range plans {
		if _, called := callAt[id]; !called {
			delete(plans, id)
			b.lossUnpairedResults++
		}
	}
	return plans
}

// copilotNonTextResultBlocks counts a non-string result shape the text channel cannot represent. The
// shared result reader answers no text for a JSON object, number or non-empty array, and the blocks
// helper only counts an array of block objects; without this, such a result would be reported as
// "empty" while its bytes were silently dropped.
func copilotNonTextResultBlocks(result ToolResult, text string, blocks int) int {
	if blocks > 0 || text != "" || result.ContentDecoded {
		return blocks
	}
	var value any
	if err := json.Unmarshal([]byte(strings.TrimSpace(result.ContentRaw)), &value); err != nil {
		return blocks
	}
	switch typed := value.(type) {
	case nil, string:
		return blocks
	case []any:
		if len(typed) == 0 {
			return blocks
		}
		return blocks + len(typed)
	case map[string]any:
		if len(typed) == 0 {
			return blocks
		}
	}
	return blocks + 1
}

// resultInstant is the instant a completion record is stamped with: the result's own recorded instant
// where the read holds one, else the containing record's.
func resultInstant(result ToolResult, message Message) time.Time {
	if !result.Timestamp.IsZero() {
		return result.Timestamp
	}
	return message.Timestamp
}

// copilotResultSuccess reads the outcome word a result recorded. An empty word is the source's own
// "no error recorded" answer and is written as the target's completed execution, the same reading the
// unflagged OpenCode writer takes; a word with no success or error meaning is not representable.
func copilotResultSuccess(status string) (success, representable bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "completed", "complete", "success", "succeeded", "ok", "done":
		return true, true
	case "errored", "error", "failed", "failure", "cancelled", "canceled", "denied":
		return false, true
	default:
		return false, false
	}
}

func (b *copilotSessionBuilder) writeSessionStart() {
	b.write(b.startedAt, copilotSessionStart{
		SessionID:       b.sessionID,
		Version:         copilotRecordVersion,
		Producer:        copilotProducer,
		CopilotVersion:  b.cliVersion,
		StartTime:       b.startedAt.Format(copilotInstantLayout),
		Context:         copilotStartContext{Cwd: b.cwd, Branch: b.branch},
		RemoteSteerable: false,
		AlreadyInUse:    false,
	})
}

func (b *copilotSessionBuilder) writeMessage(message Message, plans map[string]copilotResult) {
	role := parser.RoleType(message.Role)
	if strings.TrimSpace(message.Thinking) != "" {
		b.lossReasoning++
	}
	dialogue := dialogueOf(message)
	dialogueLoss := dialogueLossOf(dialogue)
	switch dialogueLoss {
	case dialogueLossUnresolved:
		b.lossUnresolved++
	case dialogueLossUnprojected:
		b.lossUnprojected++
	}
	text := dialogue.Text
	if text != "" && strings.TrimSpace(text) == "" {
		b.lossWhitespace++
		text = ""
	}
	switch role {
	case parser.RoleUser:
		b.writeUserMessage(message, text)
	case parser.RoleAssistant:
		b.writeAssistantMessage(message, text, dialogueLoss, plans)
	default:
		if message.IsSystem {
			b.lossSystem++
		} else if role == parser.RoleTool {
			b.lossToolRole++
		} else {
			b.lossUnclassified++
		}
		if len(message.ToolCalls) > 0 {
			b.lossUnrepresentable += len(message.ToolCalls)
		}
	}
}

func (b *copilotSessionBuilder) writeUserMessage(message Message, text string) {
	if len(message.ToolCalls) > 0 {
		b.lossUnrepresentable += len(message.ToolCalls)
	}
	if text != "" {
		b.write(message.Timestamp, copilotUserMessage{Content: text})
		b.carried.Messages++
		b.carried.UserMessages++
		b.carried.Turns++
		b.items = append(b.items, TargetItem{Kind: ItemUser, Text: text})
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

func (b *copilotSessionBuilder) writeAssistantMessage(
	message Message, text string, dialogueLoss dialogueLoss, plans map[string]copilotResult,
) {
	calls := distinctCalls(message, func(index int, call ToolCall) ToolCall {
		return call
	}, &b.lossCoalesced)
	writable := make([]ToolCall, 0, len(calls))
	for _, call := range calls {
		id := strings.TrimSpace(call.ToolUseID)
		if id == "" {
			b.lossUnpairedCalls++
			continue
		}
		if _, planned := plans[id]; !planned {
			b.lossUnpairedCalls++
			continue
		}
		if _, written := b.writtenResults[id]; written {
			b.lossRepeatedToolIDs++
			continue
		}
		writable = append(writable, call)
	}
	if text == "" && len(writable) == 0 {
		if dialogueLoss != dialogueLossUnresolved {
			b.lossEmptyAssistant++
		}
		return
	}
	requests := make([]copilotToolRequest, 0, len(writable))
	for _, call := range writable {
		id := strings.TrimSpace(call.ToolUseID)
		name := strings.TrimSpace(call.Name)
		if name == "" {
			name = "unknown_tool"
		}
		b.noteToolName(name)
		if strings.TrimSpace(call.SubagentSessionID) != "" {
			b.lossSubagentLinks++
		}
		input, ok := copilotArguments(call.InputJSON)
		if !ok {
			b.lossEmptyInputs++
		}
		requests = append(requests, copilotToolRequest{
			ToolCallID: id, Name: name, Arguments: input, Type: "function",
		})
	}
	if strings.TrimSpace(message.Model) == "" {
		b.lossModels++
	}
	b.write(message.Timestamp, copilotAssistantMessage{
		MessageID:    b.newUUID(),
		Model:        strings.TrimSpace(message.Model),
		Content:      text,
		ToolRequests: requests,
	})
	b.carried.Messages++
	b.carried.AssistantMessages++
	if text != "" {
		b.items = append(b.items, TargetItem{Kind: ItemAssistant, Text: text})
	}
	for _, request := range requests {
		b.carried.ToolCalls++
		b.items = append(b.items, TargetItem{
			Kind: ItemToolCall, CallID: request.ToolCallID, ToolName: request.Name,
			InputJSON: string(request.Arguments),
		})
	}
	for _, request := range requests {
		b.write(message.Timestamp, copilotToolExecutionStart{
			ToolCallID: request.ToolCallID,
			ToolName:   request.Name,
			Arguments:  request.Arguments,
		})
		b.lossStartInstants++
	}
	for _, request := range requests {
		plan := plans[request.ToolCallID]
		if plan.derived {
			b.writeCompletion(request.ToolCallID, plan)
		}
	}
}

// writeCompletions emits the completions a writable source record answered, in that record's own
// result order. A parallel call's completion therefore sits where its result sat, not beside the
// call, so results that arrive in the other order and dialogue between a call and its result keep the
// source's sequence. A derived completion has no result record and was already written beside its call.
func (b *copilotSessionBuilder) writeCompletions(
	index int, message Message, plans map[string]copilotResult,
) {
	for _, result := range message.ToolResults {
		id := strings.TrimSpace(result.ToolUseID)
		plan, planned := plans[id]
		if !planned || plan.derived || plan.record != index {
			continue
		}
		b.writeCompletion(id, plan)
	}
}

func (b *copilotSessionBuilder) writeCompletion(id string, plan copilotResult) {
	if _, written := b.writtenResults[id]; written {
		return
	}
	status := "completed"
	if !plan.success {
		status = "errored"
	}
	b.write(plan.at, copilotToolExecutionComplete{
		ToolCallID: id,
		Success:    plan.success,
		Result:     copilotToolExecutionResult{Content: plan.text},
	})
	b.writtenResults[id] = struct{}{}
	b.carried.ToolResults++
	b.items = append(b.items, TargetItem{
		Kind: ItemToolResult, CallID: id, Text: plan.text, Status: status,
	})
}

func (b *copilotSessionBuilder) write(at time.Time, data any) string {
	id, err := newUUIDV4()
	if err != nil {
		id = fmt.Sprintf("%s-%d", b.sessionID, len(b.items))
	}
	event := copilotEvent{
		Type:      copilotTypeOf(data),
		Data:      data,
		ID:        id,
		Timestamp: b.clock.next(at),
		ParentID:  b.parentID,
	}
	parent := id
	b.parentID = &parent
	if err := b.encoder.Encode(event); err != nil && b.err == nil {
		b.err = err
	}
	b.updatedAt = b.clock.last
	return id
}

func (b *copilotSessionBuilder) newUUID() string {
	id, err := newUUIDV4()
	if err != nil {
		return fmt.Sprintf("%s-message-%d", b.sessionID, b.carried.Messages)
	}
	return id
}

// copilotArguments is the JSON value an event's `arguments` member carries: the source's own input
// object, compacted to the bytes the encoder writes, because the structural read-back compares the
// value the file holds rather than its source spelling.
func copilotArguments(input string) (json.RawMessage, bool) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || !json.Valid([]byte(trimmed)) {
		return nil, false
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(trimmed)); err != nil {
		return nil, false
	}
	return json.RawMessage(compact.Bytes()), true
}

func copilotTypeOf(data any) string {
	switch data.(type) {
	case copilotSessionStart:
		return copilotSessionStartRecord
	case copilotUserMessage:
		return copilotUserMessageRecord
	case copilotAssistantMessage:
		return copilotAssistantMessageRecord
	case copilotToolExecutionStart:
		return copilotToolStartRecord
	case copilotToolExecutionComplete:
		return copilotToolExecutionDone
	default:
		return "unknown"
	}
}

// copilotWorkspaceDocument is the YAML shape of the metadata file beside a session's event log. The
// scalars are strings so the instants keep the spelling observed on 1.0.125 rather than a marshaler's
// own time format.
type copilotWorkspaceDocument struct {
	ID             string `yaml:"id"`
	Cwd            string `yaml:"cwd"`
	ClientName     string `yaml:"client_name"`
	LastClientName string `yaml:"last_client_name"`
	SummaryCount   int    `yaml:"summary_count"`
	ForkCount      int    `yaml:"fork_count"`
	CreatedAt      string `yaml:"created_at"`
	UpdatedAt      string `yaml:"updated_at"`
}

// copilotWorkspaceBytes renders the metadata document beside the event log through the YAML
// serializer, so an id, client name or directory holding a colon, quote, hash or newline stays one
// scalar instead of changing the document's shape. A zero instant names the document's own creation
// time: the scratch copy the load check builds has no source instant, and year 1 is not one.
func copilotWorkspaceBytes(workspace copilotWorkspace) ([]byte, error) {
	createdAt := workspace.CreatedAt.UTC()
	if workspace.CreatedAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	updatedAt := workspace.UpdatedAt.UTC()
	if workspace.UpdatedAt.IsZero() {
		updatedAt = createdAt
	}
	encoded, err := yaml.Marshal(copilotWorkspaceDocument{
		ID:             workspace.ID,
		Cwd:            workspace.Cwd,
		ClientName:     workspace.ClientName,
		LastClientName: workspace.LastClientName,
		SummaryCount:   workspace.SummaryCount,
		ForkCount:      workspace.ForkCount,
		CreatedAt:      createdAt.Format(copilotInstantLayout),
		UpdatedAt:      updatedAt.Format(copilotInstantLayout),
	})
	if err != nil {
		return nil, err
	}
	return encoded, nil
}
