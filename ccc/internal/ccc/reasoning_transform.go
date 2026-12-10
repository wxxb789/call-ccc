package ccc

import (
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

type reasoningRun struct {
	outcome   reasoningOutcome
	selection *closedSelection
	report    ReasoningReport
	losses    []Loss
	implicit  bool
	ordinals  []int
}

type reasoningOutcome struct {
	conversation  Conversation
	traces        []ReasoningTraceAudit
	marks         map[int]string
	omitted       map[int]bool
	eligible      []int
	preserved     []int
	notApplicable []int
	affected      []int
	carriedCount  int
	modified      int
}

type reasoningPlan struct {
	settings  reasoningSettings
	read      Conversation
	binding   boundSource
	handles   []recordHandle
	carried   map[int]bool
	preserved map[int]bool
	eligible  map[int]bool
	provider  string
}

func runReasoning(
	read Conversation, selection *closedSelection, opts ContinueOptions,
) (*reasoningRun, error) {
	if !reasoningRequested(opts) {
		return nil, nil
	}
	settings, err := newReasoningSettings(opts)
	if err != nil {
		return nil, err
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return nil, err
	}
	if !characterizedRead(read) {
		return nil, fmt.Errorf(
			"%w: reasoning-trace handling requires the established facts of a characterized source "+
				"read (the Claude Code transcript or the Codex rollout), and this run read %q from %q",
			ErrReasoningSourceUnsupported, read.Fidelity.ReadFrom, read.Source.Provider)
	}
	ordinals := recordOrdinals(read)
	space := ordinalSpaceOf(ordinals)
	spelled := strings.Join(spellOrdinalRuns(ordinals), ",")
	if space.Records == 0 && (settings.regionsSet || settings.preserveSet) {
		return nil, fmt.Errorf(
			"%w: the read returned no records, so --reasoning-regions and --reasoning-preserve have "+
				"no ordinal to name (the read's ordinal space is empty)", ErrBadReasoning)
	}
	if settings.regionsSet {
		if err := checkReasoningRegions(settings.regions, space, spelled, "--reasoning-regions"); err != nil {
			return nil, err
		}
	}
	if settings.preserveSet {
		if err := checkReasoningRegions(settings.preserve, space, spelled, "--reasoning-preserve"); err != nil {
			return nil, err
		}
	}

	var binding boundSource
	var positions []int
	var withheld []Message
	inactiveBranch, unresolvedParents := 0, 0
	if selection != nil {
		binding = selection.binding
		if positions, err = carriedPositions(binding, selection); err != nil {
			return nil, err
		}
	} else {
		// The unflagged conversion's own filters bound what an implicit request may touch; carrying the
		// raw read into a closed selection would instead ask a writer to revive what it deliberately
		// omits.
		binding = keepAll(read)
		positions = allPositions(binding)
		if positions, inactiveBranch, err = summaryLinePositions(binding, positions); err != nil {
			return nil, err
		}
		if route.Name == TargetCodex || route.Name == TargetOpenCode {
			var linearInactive int
			positions, linearInactive, unresolvedParents = summaryLinearInactivePositions(
				read, binding, positions)
			inactiveBranch += linearInactive
		}
	}
	plan := newReasoningPlan(read, binding, positions, settings)
	outcome, err := plan.apply()
	if err != nil {
		return nil, err
	}
	run := &reasoningRun{outcome: outcome, implicit: selection == nil, ordinals: ordinals}
	run.report, run.losses = reasoningAudit(outcome, settings, reasoningTargetNative(route))
	if outcome.modified == 0 {
		return run, nil
	}

	live := make([]int, 0, len(positions))
	for _, position := range positions {
		if !outcome.omitted[position] {
			live = append(live, position)
		}
	}
	if len(live) == 0 {
		return nil, fmt.Errorf(
			"%w: dropping the persisted reasoning traces emptied every delivered record; the "+
				"conversion refuses rather than install an empty session", ErrUnrepresentableSelection)
	}
	delivered := live
	if selection == nil {
		next := keepAll(outcome.conversation)
		handles := next.recordHandles()
		if err := carrySourceFacts(&next, handles,
			identityPositions(len(outcome.conversation.Messages)), binding); err != nil {
			return nil, err
		}
		delivered, withheld, err = summaryDeliverablePositions(next, handles, live,
			summaryDelivery{targeted: true, withholdsReasoningOnly: route.WithholdsReasoningOnly})
		if err != nil {
			return nil, err
		}
		if len(delivered) == 0 {
			return nil, fmt.Errorf(
				"%w: after the reasoning transform no delivered record has a truthful target record; "+
					"the conversion refuses rather than install an empty session",
				ErrUnrepresentableSelection)
		}
	}

	var product closedSelection
	if selection != nil && len(outcome.omitted) == 0 {
		// The rewrite preserves record, call and result counts and order, so the original closure's own
		// pairing answers are re-bound rather than re-derived.
		product, err = rebindSelection(*selection, outcome.conversation)
	} else {
		product, err = closeDeliveredStream(
			outcome.conversation, identityPositions(len(outcome.conversation.Messages)), delivered,
			binding)
	}
	if err != nil {
		return nil, err
	}
	if selection != nil {
		applyReasoningRequirements(&product, *selection)
		product.withheld = selection.withheld
		product.inactiveBranch = selection.inactiveBranch
		product.unresolvedParents = selection.unresolvedParents
		product.unpaired = selection.unpaired
	} else {
		product.withheld = withheld
		product.inactiveBranch = inactiveBranch
		product.unresolvedParents = unresolvedParents
	}
	run.selection = &product
	return run, nil
}

func newReasoningPlan(
	read Conversation, binding boundSource, positions []int, settings reasoningSettings,
) *reasoningPlan {
	plan := &reasoningPlan{
		settings:  settings,
		read:      read,
		binding:   binding,
		handles:   binding.recordHandles(),
		carried:   make(map[int]bool, len(positions)),
		preserved: make(map[int]bool, len(positions)),
		eligible:  make(map[int]bool, len(positions)),
		provider:  read.Source.Provider,
	}
	for _, position := range positions {
		plan.carried[position] = true
	}
	for _, position := range positions {
		message := read.Messages[position]
		if settings.preserveSet && regionsName(settings.preserve, message.Ordinal) {
			plan.preserved[position] = true
			continue
		}
		if settings.regionsSet && !regionsName(settings.regions, message.Ordinal) {
			continue
		}
		plan.eligible[position] = true
	}
	return plan
}

func (plan *reasoningPlan) apply() (reasoningOutcome, error) {
	outcome := reasoningOutcome{
		conversation: frozenConversation(plan.read),
		carriedCount: len(plan.carried),
		marks:        make(map[int]string, len(plan.read.Messages)),
		omitted:      make(map[int]bool),
	}
	for position, message := range plan.read.Messages {
		if !plan.carried[position] {
			if strings.TrimSpace(message.Thinking) != "" {
				outcome.marks[position] = ReasoningDispositionOmitted
			}
			continue
		}
		if strings.TrimSpace(message.Thinking) == "" {
			// A carried record with no trace still has a disposition: its reasoning state is unchanged.
			outcome.marks[position] = ReasoningActionUnchanged
			continue
		}
		bound, held := plan.binding.record(plan.handles[position])
		if !held {
			return reasoningOutcome{}, errBindingGap
		}
		linkedResult := false
		for _, result := range bound.results {
			facts, held := plan.binding.result(result)
			if !held {
				return reasoningOutcome{}, errBindingGap
			}
			linkedResult = linkedResult || facts.Linked
		}
		next, action, truncated, omitted := plan.transform(position, message, linkedResult)
		outcome.conversation.Messages[position] = next
		audit := newReasoningAudit(position, message, next, action, truncated, omitted)
		outcome.traces = append(outcome.traces, audit)
		outcome.marks[position] = reasoningMark(action)
		if omitted {
			outcome.omitted[position] = true
			outcome.affected = append(outcome.affected, message.Ordinal)
		}
		switch action {
		case ReasoningActionDropped, ReasoningActionExcerpted, ReasoningActionNoted:
			outcome.modified++
			if !omitted {
				outcome.affected = append(outcome.affected, message.Ordinal)
			}
		}
	}
	for position := range plan.read.Messages {
		if plan.eligible[position] {
			outcome.eligible = append(outcome.eligible, plan.read.Messages[position].Ordinal)
		}
		if plan.preserved[position] {
			outcome.preserved = append(outcome.preserved, plan.read.Messages[position].Ordinal)
		}
		if !plan.carried[position] {
			message := plan.read.Messages[position]
			named := (plan.settings.regionsSet && regionsName(plan.settings.regions, message.Ordinal)) ||
				(plan.settings.preserveSet && regionsName(plan.settings.preserve, message.Ordinal))
			if named {
				outcome.notApplicable = append(outcome.notApplicable, message.Ordinal)
			}
		}
	}
	return outcome, nil
}

func (plan *reasoningPlan) transform(
	position int, message Message, linkedResult bool,
) (Message, string, bool, bool) {
	if plan.preserved[position] {
		return message, ReasoningActionPreserved, false, false
	}
	if !plan.eligible[position] {
		if plan.settings.mode != ReasoningModePreserve {
			return message, ReasoningActionUnchanged, false, false
		}
		cleared := reasoningCleared(message)
		return cleared, ReasoningActionDropped, false,
			reasoningEmptied(message, cleared, linkedResult)
	}
	if message.IsCompactBoundary {
		if plan.settings.mode != ReasoningModeDrop {
			return message, ReasoningActionSkippedCompactBoundary, false, false
		}
		return reasoningCleared(message), ReasoningActionDropped, false, false
	}
	if parser.RoleType(message.Role) != parser.RoleAssistant {
		if plan.settings.mode != ReasoningModeDrop {
			return message, ReasoningActionSkippedNonAssistant, false, false
		}
		cleared := reasoningCleared(message)
		return cleared, ReasoningActionDropped, false,
			reasoningEmptied(message, cleared, linkedResult)
	}
	switch plan.settings.mode {
	case ReasoningModeDrop:
		cleared := reasoningCleared(message)
		return cleared, ReasoningActionDropped, false,
			reasoningEmptied(message, cleared, linkedResult)
	case ReasoningModePreserve:
		return message, ReasoningActionPreserved, false, false
	case ReasoningModeExcerpt:
		return plan.excerpt(message)
	default:
		return plan.note(message)
	}
}

func (plan *reasoningPlan) excerpt(message Message) (Message, string, bool, bool) {
	valid := strings.ToValidUTF8(message.Thinking, "\uFFFD")
	if len(valid) <= plan.settings.maxBytes {
		return message, ReasoningActionUnchanged, false, false
	}
	excerpted := frozenRecord(message)
	excerpted.Thinking = reasoningHeader(
		ReasoningModeExcerpt, plan.provider, message.Ordinal, len(message.Thinking),
		fullSHA256(message.Thinking)) + "\n" + reasoningExcerptBody(valid, plan.settings.maxBytes)
	return excerpted, ReasoningActionExcerpted, true, false
}

func (plan *reasoningPlan) note(message Message) (Message, string, bool, bool) {
	dialogue := dialogueOf(message)
	if dialogue.State == dialogueUnestablished {
		return message, ReasoningActionSkippedUnresolved, false, false
	}
	body, truncated := reasoningNoteBody(message.Thinking, plan.settings)
	envelope := reasoningHeader(
		ReasoningModeNote, plan.provider, message.Ordinal, len(message.Thinking),
		fullSHA256(message.Thinking)) + "\n" + body + "\n" + reasoningNoteClosingDelimiter
	next := frozenRecord(message)
	next.Thinking = ""
	if reasoningOnlyRecord(message) {
		next.Dialogue = envelope
		next.DialogueProjected = true
	} else {
		applyDialogueText(&next, envelope+"\n\n"+dialogue.Text)
	}
	return next, ReasoningActionNoted, truncated, false
}

func reasoningCleared(message Message) Message {
	cleared := frozenRecord(message)
	cleared.Thinking = ""
	dialogue := dialogueOf(message)
	// The record's only content was the reader's rendering of its own trace: with the trace gone,
	// publishing Content as dialogue would state the dropped bytes as the model's words.
	if dialogue.Text == "" && (dialogue.State == dialogueRenderingOnly ||
		(dialogue.State == dialogueUnestablished &&
			len(message.ToolCalls) == 0 && len(message.ToolResults) == 0)) {
		cleared.Dialogue = ""
		cleared.DialogueProjected = true
	}
	return cleared
}

func reasoningEmptied(original, cleared Message, linkedResult bool) bool {
	return !original.IsCompactBoundary && recordCarriesNothing(cleared, linkedResult)
}

func reasoningExcerptBody(text string, limit int) string {
	// The separator is part of the budget too, so the emitted body never exceeds what the caller named.
	if limit <= len(reasoningExcerptSeparator) {
		return reasoningExcerptSeparator
	}
	head := compactionHeadBudget(limit - len(reasoningExcerptSeparator))
	return utf8Prefix(text, head) + reasoningExcerptSeparator +
		utf8Suffix(text, limit-len(reasoningExcerptSeparator)-head)
}

func reasoningNoteBody(thinking string, settings reasoningSettings) (string, bool) {
	valid := strings.ToValidUTF8(thinking, "\uFFFD")
	if !settings.maxBytesSet || len(valid) <= settings.maxBytes {
		return valid, false
	}
	return reasoningExcerptBody(valid, settings.maxBytes), true
}

func reasoningHeader(mode, provider string, ordinal, originalBytes int, digest string) string {
	return fmt.Sprintf("[ccc:reasoning mode=%s source=%s ordinal=%d orig_bytes=%d sha256=%s]",
		mode, provider, ordinal, originalBytes, digest[:8])
}

func newReasoningAudit(
	position int, original, next Message, action string, truncated, omitted bool,
) ReasoningTraceAudit {
	audit := ReasoningTraceAudit{
		Ordinal:        original.Ordinal,
		Position:       position,
		Role:           original.Role,
		ReasoningOnly:  assistantReasoningOnlyRecord(original),
		Action:         action,
		RecordOmitted:  omitted,
		Truncated:      truncated,
		OriginalBytes:  len(original.Thinking),
		OriginalSHA256: fullSHA256(original.Thinking),
	}
	switch action {
	case ReasoningActionDropped:
		return audit
	case ReasoningActionNoted:
		audit.OutputBytes = len(next.Dialogue)
		if next.Dialogue == "" {
			audit.OutputBytes = len(next.Content)
			audit.OutputSHA256 = fullSHA256(next.Content)
			return audit
		}
		audit.OutputSHA256 = fullSHA256(next.Dialogue)
	default:
		audit.OutputBytes = len(next.Thinking)
		if audit.OutputBytes > 0 {
			audit.OutputSHA256 = fullSHA256(next.Thinking)
		}
	}
	return audit
}

func reasoningMark(action string) string {
	switch action {
	case ReasoningActionDropped, ReasoningActionPreserved, ReasoningActionExcerpted,
		ReasoningActionNoted, ReasoningActionUnchanged:
		return action
	case ReasoningActionSkippedNonAssistant, ReasoningActionSkippedCompactBoundary,
		ReasoningActionSkippedUnresolved:
		return ReasoningDispositionSkipped
	default:
		return ""
	}
}

func applyReasoningRequirements(product *closedSelection, original closedSelection) {
	positionOf := make(map[recordHandle]int, len(original.binding.recordHandles()))
	for index, handle := range original.binding.recordHandles() {
		positionOf[handle] = index
	}
	required := make(map[int]selectionRequirement, len(original.records))
	pulledBy := make(map[int]int, len(original.records))
	for _, record := range original.records {
		if position, placed := positionOf[record.id]; placed {
			required[position] = record.requirement
			pulledBy[position] = record.pulledBy
		}
	}
	productPosition := make(map[recordHandle]int, len(product.binding.recordHandles()))
	for index, handle := range product.binding.recordHandles() {
		productPosition[handle] = index
	}
	for index := range product.records {
		position, placed := productPosition[product.records[index].id]
		if !placed {
			continue
		}
		if requirement, ok := required[position]; ok {
			product.records[index].requirement = requirement
		}
		if pulled, ok := pulledBy[position]; ok {
			product.records[index].pulledBy = pulled
		}
	}
	for index := range product.decisions {
		if product.decisions[index].kind != occurrenceRecord {
			continue
		}
		position, placed := productPosition[product.decisions[index].record]
		if !placed {
			continue
		}
		if requirement, ok := required[position]; ok {
			product.decisions[index].required = requirement
		}
	}
}

func (run *reasoningRun) dispositionsWithReasoning(
	writerRows []SelectionDisposition,
) []SelectionDisposition {
	if len(writerRows) == 0 {
		rows := make([]SelectionDisposition, len(run.ordinals))
		for position, ordinal := range run.ordinals {
			rows[position] = SelectionDisposition{
				Position: position, Ordinal: ordinal, PulledBy: -1,
				Planned: compactionPlanKept, Disposition: compactionDispositionKept,
				Reasoning: run.outcome.marks[position],
			}
		}
		return rows
	}
	rows := make([]SelectionDisposition, len(writerRows))
	copy(rows, writerRows)
	for index := range rows {
		rows[index].Reasoning = run.outcome.marks[rows[index].Position]
		if run.implicit {
			// No specification named these records: the writer's plan columns stand (Q-0010-06).
			rows[index].Requirement = ""
		}
	}
	return rows
}
