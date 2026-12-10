package ccc

import (
	"fmt"
	"strings"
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
	if settings.regionsSet || settings.preserveSet {
		space := ordinalSpaceOf(ordinals)
		if space.Records == 0 {
			return nil, fmt.Errorf(
				"%w: the read returned no records, so --reasoning-regions and --reasoning-preserve have "+
					"no ordinal to name (the read's ordinal space is empty)", ErrBadReasoning)
		}
		spelled := strings.Join(spellOrdinalRuns(ordinals), ",")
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
	}

	var binding boundSource
	var positions []int
	var withheld []Message
	inactiveBranch, unresolvedParents := 0, 0
	explicitSelect := selectWasExplicit(opts) && selection != nil
	if explicitSelect {
		binding = selection.binding
		if positions, err = carriedPositions(binding, selection); err != nil {
			return nil, err
		}
	} else {
		// The unflagged conversion's own filters bound an implicit request before any trace is read: a
		// record it withholds (a sidechain turn) or leaves off a linear target's line is not this
		// transform's to rewrite or audit, and the losses the writer reports for it stay the unflagged
		// walk's own. A closed selection minted over the raw read would instead revive what the writer
		// deliberately omits.
		implicit, streamErr := implicitStreamOf(read, route, summaryDelivery{
			targeted:            true,
			reasoningOwnsTraces: true,
		})
		if streamErr != nil {
			return nil, streamErr
		}
		binding, positions = implicit.binding, implicit.positions
		withheld = implicit.withheld
		inactiveBranch, unresolvedParents = implicit.inactiveBranch, implicit.unresolvedParents
	}
	plan := newReasoningPlan(read, binding, positions, settings)
	outcome, err := plan.apply()
	if err != nil {
		return nil, err
	}
	run := &reasoningRun{outcome: outcome, implicit: !explicitSelect, ordinals: ordinals}
	run.report, run.losses = reasoningAudit(outcome, settings, !route.WithholdsReasoningOnly)
	// A request that rewrote no trace over a selection an earlier stage minted (redaction's) still owes the
	// target's delivery rule: that stage handed every reasoning-only row to this request, and a target that
	// keeps no row for one refuses the closure unless the row is withheld here.
	if !run.report.Totals.modified() && (explicitSelect || selection == nil) {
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
	if !explicitSelect {
		next := keepAll(outcome.conversation)
		handles := next.recordHandles()
		if err := carrySourceFacts(&next, handles,
			identityPositions(len(outcome.conversation.Messages)), binding); err != nil {
			return nil, err
		}
		// A record a trace drop emptied is withheld here, exactly as the unflagged walk withholds a record
		// with nothing to hold, so the writer states its omission under the category it states for that
		// record's shape.
		var emptied []Message
		delivered, emptied, err = summaryDeliverablePositions(next, handles, live,
			summaryDelivery{targeted: true, withholdsReasoningOnly: route.WithholdsReasoningOnly})
		if err != nil {
			return nil, err
		}
		withheld = append(withheld, emptied...)
		if len(delivered) == 0 {
			return nil, fmt.Errorf(
				"%w: after the reasoning transform no delivered record has a truthful target record; "+
					"the conversion refuses rather than install an empty session",
				ErrUnrepresentableSelection)
		}
	}

	var product closedSelection
	if explicitSelect && len(outcome.omitted) == 0 {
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
	if explicitSelect {
		applyReasoningRequirements(&product, *selection)
		product.withheld = selection.withheld
		product.inactiveBranch = selection.inactiveBranch
		product.unresolvedParents = selection.unresolvedParents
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
		if plan.eligible[position] {
			outcome.eligible = append(outcome.eligible, message.Ordinal)
		}
		if plan.preserved[position] {
			outcome.preserved = append(outcome.preserved, message.Ordinal)
		}
		if !plan.carried[position] {
			if (plan.settings.regionsSet && regionsName(plan.settings.regions, message.Ordinal)) ||
				(plan.settings.preserveSet && regionsName(plan.settings.preserve, message.Ordinal)) {
				outcome.notApplicable = append(outcome.notApplicable, message.Ordinal)
			}
			// An excluded record is omitted whatever it carries, as the redaction and compaction columns
			// state it: the table answers every record a selection left out.
			outcome.marks[position] = ReasoningDispositionOmitted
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
		result := plan.transform(message, linkedResult)
		outcome.conversation.Messages[position] = result.message
		outcome.traces = append(outcome.traces, newReasoningAudit(position, message, result))
		outcome.marks[position] = reasoningMark(result.action)
		// Only drop empties a record, so an omitted row is always a dropped one.
		switch result.action {
		case ReasoningActionDropped, ReasoningActionExcerpted, ReasoningActionNoted:
			if result.omitted {
				outcome.omitted[position] = true
			}
			outcome.affected = append(outcome.affected, message.Ordinal)
		}
	}
	return outcome, nil
}

// reasoningTransform is one record's own answer: the record the writer receives, the action the audit
// states, and the text that action produced (the trace it kept, the excerpt it wrote, or the note
// envelope), which is what output_bytes and output_sha256 describe.
type reasoningTransform struct {
	message   Message
	action    string
	output    string
	truncated bool
	omitted   bool
}

func (plan *reasoningPlan) transform(message Message, linkedResult bool) reasoningTransform {
	switch action := plan.settings.traceAction(message); action {
	case ReasoningActionDropped:
		cleared := reasoningCleared(message)
		return reasoningTransform{message: cleared, action: action,
			omitted: reasoningEmptied(message, cleared, linkedResult)}
	case ReasoningActionExcerpted:
		return plan.excerpt(message)
	case ReasoningActionNoted:
		return plan.note(message)
	default:
		return reasoningTransform{message: message, action: action, output: message.Thinking}
	}
}

func (plan *reasoningPlan) excerpt(message Message) reasoningTransform {
	valid := reasoningValidText(message.Thinking)
	if len(valid) <= plan.settings.maxBytes {
		if valid == message.Thinking {
			return reasoningTransform{message: message, action: ReasoningActionUnchanged,
				output: message.Thinking}
		}
		// The budget bound nothing, but the trace holds bytes no target can read as text: the sanitized
		// trace is the one written, so the row is the mode's own rewrite rather than an identity pass.
		sanitized := frozenRecord(message)
		sanitized.Thinking = valid
		return reasoningTransform{message: sanitized, action: ReasoningActionExcerpted, output: valid}
	}
	excerpted := frozenRecord(message)
	excerpted.Thinking = reasoningHeader(
		ReasoningModeExcerpt, plan.provider, message.Ordinal, len(message.Thinking),
		fullSHA256(message.Thinking)) + "\n" + reasoningExcerptBody(valid, plan.settings.maxBytes)
	return reasoningTransform{message: excerpted, action: ReasoningActionExcerpted,
		output: excerpted.Thinking, truncated: true}
}

func (plan *reasoningPlan) note(message Message) reasoningTransform {
	dialogue := dialogueOf(message)
	if dialogue.State == dialogueUnestablished {
		return reasoningTransform{message: message, action: ReasoningActionSkippedUnresolved,
			output: message.Thinking}
	}
	body, truncated := reasoningNoteBody(message.Thinking, plan.settings)
	envelope := reasoningHeader(
		ReasoningModeNote, plan.provider, message.Ordinal, len(message.Thinking),
		fullSHA256(message.Thinking)) + "\n" + body + "\n" + reasoningNoteClosingDelimiter
	next := frozenRecord(message)
	next.Thinking = ""
	switch {
	case reasoningOnlyRecord(message), dialogue.State == dialogueRenderingOnly:
		// Content held the trace or the reader's rendering of it and nothing else, so the envelope is the
		// record's whole dialogue, and the transform establishes it rather than leaving the read's silence.
		next.Dialogue = envelope
		next.DialogueProjected = true
	default:
		applyDialogueText(&next, reasoningNoted(dialogue, envelope))
	}
	return reasoningTransform{message: next, action: ReasoningActionNoted, output: envelope,
		truncated: truncated}
}

// reasoningNoted places the envelope before established dialogue; whitespace the read recorded as the
// record's own bytes is not dialogue any writer lowers, so the envelope stands alone rather than
// trailing a separator no text follows.
func reasoningNoted(dialogue recordDialogue, envelope string) string {
	if strings.TrimSpace(dialogue.Text) == "" {
		return envelope
	}
	return envelope + "\n\n" + dialogue.Text
}

func reasoningCleared(message Message) Message {
	cleared := frozenRecord(message)
	cleared.Thinking = ""
	dialogue := dialogueOf(message)
	switch {
	case dialogue.Text == "" && dialogue.State == dialogueRenderingOnly:
		// The record's only content was the reader's rendering of its own trace: with the trace gone,
		// publishing Content as dialogue would state the dropped bytes as the model's words, and the read
		// answered that the record carries no dialogue.
		cleared.Dialogue = ""
		cleared.DialogueProjected = true
	case dialogue.State == dialogueUnestablished && message.ContentRendersThinking:
		// The rendering stays in Content with no trace to hold it. The record keeps the answer the read
		// gave -- no text established, unresolved_dialogue counted -- instead of publishing those bytes as
		// the model's words.
		cleared.ContentRendersClearedThinking = true
	}
	return cleared
}

func reasoningValidText(text string) string {
	return strings.ToValidUTF8(text, "\uFFFD")
}

func reasoningEmptied(original, cleared Message, linkedResult bool) bool {
	return !original.IsCompactBoundary && recordCarriesNothing(cleared, linkedResult)
}

func reasoningExcerptBody(text string, limit int) string {
	// A budget that cannot hold the separator is spent on the head alone: the body stays within what the
	// caller named instead of emitting a separator it had no room for.
	if limit <= len(reasoningExcerptSeparator) {
		return utf8Prefix(text, limit)
	}
	// The separator is part of the budget too, so the emitted body never exceeds what the caller named.
	head := compactionHeadBudget(limit - len(reasoningExcerptSeparator))
	return utf8Prefix(text, head) + reasoningExcerptSeparator +
		utf8Suffix(text, limit-len(reasoningExcerptSeparator)-head)
}

func reasoningNoteBody(thinking string, settings reasoningSettings) (string, bool) {
	valid := reasoningValidText(thinking)
	if !settings.maxBytesSet || len(valid) <= settings.maxBytes {
		return valid, false
	}
	return reasoningExcerptBody(valid, settings.maxBytes), true
}

func reasoningHeader(mode, provider string, ordinal, originalBytes int, digest string) string {
	return fmt.Sprintf("[ccc:reasoning mode=%s source=%s ordinal=%d orig_bytes=%d sha256=%s]",
		mode, provider, ordinal, originalBytes, digest[:8])
}

func newReasoningAudit(position int, original Message, result reasoningTransform) ReasoningTraceAudit {
	audit := ReasoningTraceAudit{
		Ordinal:        original.Ordinal,
		Position:       position,
		Role:           original.Role,
		ReasoningOnly:  assistantReasoningOnlyRecord(original),
		Action:         result.action,
		RecordOmitted:  result.omitted,
		Truncated:      result.truncated,
		OriginalBytes:  len(original.Thinking),
		OriginalSHA256: fullSHA256(original.Thinking),
	}
	if result.action == ReasoningActionDropped {
		return audit
	}
	audit.OutputBytes = len(result.output)
	if audit.OutputBytes > 0 {
		audit.OutputSHA256 = fullSHA256(result.output)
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
