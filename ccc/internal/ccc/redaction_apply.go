package ccc

import (
	"fmt"
	"strconv"
	"strings"
)

type redactionRun struct {
	outcome   redactionOutcome
	selection *closedSelection
	settings  redactionSettings
	report    RedactionReport
	losses    []Loss
	// implicit says no --select named the carried records, so the disposition rows answer the plan's own
	// requirement rather than a specification's.
	implicit        bool
	reasoningActive bool
}

type redactionOutcome struct {
	conversation  Conversation
	dispositions  []SelectionDisposition
	spans         []RedactionSpan
	redacted      []int
	eligible      []int
	preserved     []int
	notApplicable []int
	carriedCount  int
	thinking      bool
	// reasoningScanned counts the carried records whose trace survives --reasoning and therefore passed
	// through the same rules as dialogue.
	reasoningScanned int
}

type redactionPlan struct {
	matcher       *redactionMatcher
	read          Conversation
	binding       boundSource
	handles       []recordHandle
	carried       map[int]bool
	eligible      map[int]bool
	preserved     map[int]bool
	notApplicable []int
	reasoning     *reasoningSettings
}

func runRedaction(
	read Conversation, selection *closedSelection, opts ContinueOptions,
) (*redactionRun, error) {
	if !redactionRequested(opts) {
		return nil, nil
	}
	settings, err := newRedactionSettings(opts)
	if err != nil {
		return nil, err
	}
	matcher := newRedactionMatcher(settings)
	var reasoning *reasoningSettings
	if reasoningRequested(opts) {
		carried, err := newReasoningSettings(opts)
		if err != nil {
			return nil, err
		}
		reasoning = &carried
	}
	if !characterizedRead(read) {
		return nil, fmt.Errorf(
			"%w: redaction requires the established call↔result facts of a characterized source "+
				"read (the Claude Code transcript or the Codex rollout), and this run read %q from %q",
			ErrRedactionSourceUnsupported, read.Fidelity.ReadFrom, read.Source.Provider)
	}
	ordinals := recordOrdinals(read)
	space := ordinalSpaceOf(ordinals)
	spelled := strings.Join(spellOrdinalRuns(ordinals), ",")
	if space.Records == 0 && (settings.regionsSet || settings.preserveSet) {
		return nil, fmt.Errorf(
			"%w: the read returned no records, so --redact-regions and --redact-preserve have no "+
				"ordinal to name (the read's ordinal space is empty)", ErrBadRedaction)
	}
	if settings.regionsSet {
		if err := checkRedactionRegions(settings.regions, space, spelled, "--redact-regions"); err != nil {
			return nil, err
		}
	}
	if settings.preserveSet {
		if err := checkRedactionRegions(settings.preserve, space, spelled, "--redact-preserve"); err != nil {
			return nil, err
		}
	}

	var source *closedSelection
	var binding boundSource
	var positions []int
	var withheld []Message
	inactiveBranch, unresolvedParents := 0, 0
	if selection != nil {
		source = selection
		binding = selection.binding
		if positions, err = carriedPositions(binding, selection); err != nil {
			return nil, err
		}
	} else {
		// An unflagged conversion lowers the read's own line and omits what no target holds; carrying the
		// raw read into a closed selection would instead ask a writer to revive it (or refuse the whole
		// run), so the delivered set is the summary's own filtering, applied to the same read.
		route, routeErr := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
		if routeErr != nil {
			return nil, routeErr
		}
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
		positions, withheld, err = summaryDeliverablePositions(
			binding, binding.recordHandles(), positions,
			// A reasoning request owns the reasoning-only rows from here: dropping leaves them omitted
			// with an audit, and noting turns them into deliverable dialogue. Withholding them here
			// would hide them from that transform and state the omission under the writer's own count.
			summaryDelivery{targeted: true,
				withholdsReasoningOnly: route.WithholdsReasoningOnly && !reasoningRequested(opts)})
		if err != nil {
			return nil, err
		}
	}
	plan := newRedactionPlan(read, binding, positions, settings, matcher, reasoning)
	outcome, err := plan.apply()
	if err != nil {
		return nil, err
	}
	run := &redactionRun{
		outcome: outcome, settings: settings, implicit: selection == nil,
		reasoningActive: reasoning != nil,
	}
	if len(outcome.spans) == 0 {
		return run, nil
	}
	var product closedSelection
	if source != nil {
		// Redaction preserves record, call and result counts and order, so the original closure's own
		// pairing answers are re-bound over the redacted document rather than re-derived.
		product, err = rebindSelection(*source, outcome.conversation)
	} else {
		product, err = closeDeliveredStream(
			outcome.conversation, identityPositions(len(outcome.conversation.Messages)), positions, binding)
	}
	if err != nil {
		return nil, err
	}
	product.withheld = withheld
	product.inactiveBranch = inactiveBranch
	product.unresolvedParents = unresolvedParents
	run.selection = &product
	return run, nil
}

func newRedactionPlan(
	read Conversation, binding boundSource, positions []int,
	settings redactionSettings, matcher *redactionMatcher, reasoning *reasoningSettings,
) *redactionPlan {
	plan := &redactionPlan{
		matcher:   matcher,
		read:      read,
		binding:   binding,
		handles:   binding.recordHandles(),
		carried:   make(map[int]bool, len(positions)),
		eligible:  make(map[int]bool, len(positions)),
		preserved: make(map[int]bool, len(positions)),
		reasoning: reasoning,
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
	for position, message := range read.Messages {
		if plan.carried[position] {
			continue
		}
		named := (settings.regionsSet && regionsName(settings.regions, message.Ordinal)) ||
			(settings.preserveSet && regionsName(settings.preserve, message.Ordinal))
		if named {
			plan.notApplicable = append(plan.notApplicable, message.Ordinal)
		}
	}
	return plan
}

func (plan *redactionPlan) apply() (redactionOutcome, error) {
	outcome := redactionOutcome{
		conversation: frozenConversation(plan.read),
		carriedCount: len(plan.carried),
	}
	rows := make([]SelectionDisposition, len(plan.read.Messages))
	for position, message := range plan.read.Messages {
		row := SelectionDisposition{
			Position: position, Ordinal: message.Ordinal, PulledBy: -1,
			Planned: compactionPlanKept, Disposition: compactionDispositionKept,
		}
		switch {
		case !plan.carried[position]:
			row.Redaction = RedactionDispositionOmitted
		case plan.preserved[position]:
			row.Redaction = RedactionDispositionPreserved
			outcome.preserved = append(outcome.preserved, message.Ordinal)
		case !plan.eligible[position]:
			row.Redaction = RedactionDispositionUnchanged
		default:
			if plan.reasoning != nil && !plan.reasoning.dropsTrace(message) &&
				strings.TrimSpace(message.Thinking) != "" {
				outcome.reasoningScanned++
			}
			record, spans, err := plan.redactRecord(position, message)
			if err != nil {
				return redactionOutcome{}, err
			}
			if len(spans) == 0 {
				row.Redaction = RedactionDispositionUnchanged
				break
			}
			outcome.conversation.Messages[position] = record
			outcome.spans = append(outcome.spans, spans...)
			outcome.redacted = append(outcome.redacted, message.Ordinal)
			row.Redaction = RedactionDispositionRedacted
		}
		rows[position] = row
	}
	outcome.dispositions = rows
	for position := range plan.read.Messages {
		if plan.eligible[position] {
			outcome.eligible = append(outcome.eligible, plan.read.Messages[position].Ordinal)
		}
	}
	for position := range plan.carried {
		if strings.TrimSpace(plan.read.Messages[position].Thinking) != "" {
			outcome.thinking = true
		}
	}
	outcome.notApplicable = plan.notApplicable
	return outcome, nil
}

func (plan *redactionPlan) redactRecord(
	position int, message Message,
) (Message, []RedactionSpan, error) {
	redacted := frozenRecord(message)
	var spans []RedactionSpan
	if text, writable := dialogueWritableText(redacted); writable {
		next, facts := plan.matcher.redactText(text)
		if len(facts) > 0 {
			applyDialogueText(&redacted, next)
			spans = append(spans, redactionSpansFor(
				message.Ordinal, position, -1, RedactionSpanDialogue, "", facts)...)
		}
	}
	if plan.reasoning != nil && !plan.reasoning.dropsTrace(message) {
		next, facts := plan.matcher.redactText(redacted.Thinking)
		if len(facts) > 0 {
			redacted.Thinking = next
			spans = append(spans, redactionSpansFor(
				message.Ordinal, position, -1, RedactionSpanReasoning, "", facts)...)
		}
	}
	bound, held := plan.binding.record(plan.handles[position])
	if !held {
		return Message{}, nil, errBindingGap
	}
	written := make(map[int]string, len(redacted.ToolCalls))
	for index := range redacted.ToolCalls {
		call := &redacted.ToolCalls[index]
		// The path is the call's own evidence and never part of the argument object, so a target's
		// summary of it is redacted exactly where the call is.
		path, pathFacts := plan.matcher.redactText(call.FilePath)
		if len(pathFacts) > 0 {
			call.FilePath = path
			spans = append(spans, redactionSpansFor(
				message.Ordinal, position, index, RedactionSpanToolInput, call.ToolUseID, pathFacts)...)
		}
		if unit := invocationUnit(bound, index); unit.Call != index {
			// A later row of one invocation the read projected across several (a Codex multi-file
			// apply_patch): the writer coalesces the group to its head, so the row carries the head's
			// rewritten input while the unit's spans stay counted once.
			if head, applied := written[unit.Call]; applied {
				call.InputJSON = head
			}
			continue
		}
		next, facts, err := redactJSONText(call.InputJSON, plan.matcher)
		if err != nil {
			return Message{}, nil, err
		}
		written[index] = next
		if len(facts) == 0 {
			continue
		}
		call.InputJSON = next
		spans = append(spans, redactionSpansFor(
			message.Ordinal, position, index, RedactionSpanToolInput, call.ToolUseID, facts)...)
	}
	for index := range redacted.ToolResults {
		result := &redacted.ToolResults[index]
		if result.PersistedOutputUnresolved {
			// The content is the placeholder naming a side file, not the tool's output.
			continue
		}
		facts, held := plan.binding.result(bound.results[index])
		if !held {
			return Message{}, nil, errBindingGap
		}
		if !facts.Linked {
			continue
		}
		text, blocks := resultText(*result)
		if blocks > 0 {
			// A mixed text + image payload holds text no target reads as its content: the text blocks are
			// rewritten in place and every block that is not text stays byte-identical.
			next, matches, err := redactResultBlocks(result.ContentRaw, plan.matcher)
			if err != nil {
				return Message{}, nil, err
			}
			if len(matches) == 0 {
				continue
			}
			spans = append(spans, redactionSpansFor(
				message.Ordinal, position, index, RedactionSpanToolResult, result.ToolUseID, matches)...)
			result.ContentRaw = next
			result.ContentDecoded = false
			result.ContentSize = len(next)
			continue
		}
		if text == "" || strings.TrimSpace(text) == "" {
			continue
		}
		next, matches, err := redactJSONText(text, plan.matcher)
		if err != nil {
			return Message{}, nil, err
		}
		if len(matches) == 0 {
			continue
		}
		spans = append(spans, redactionSpansFor(
			message.Ordinal, position, index, RedactionSpanToolResult, result.ToolUseID, matches)...)
		result.ContentRaw = next
		result.ContentDecoded = true
		result.ContentSize = len(next)
	}
	return redacted, spans, nil
}

func redactionSpansFor(
	ordinal, position, slot int, kind, toolUseID string, facts []redactionSpanFact,
) []RedactionSpan {
	spans := make([]RedactionSpan, 0, len(facts))
	for _, fact := range facts {
		spans = append(spans, RedactionSpan{
			Ordinal: ordinal, Position: position, slot: slot, Kind: kind, ToolUseID: toolUseID,
			Category: fact.category, RuleID: fact.ruleID, OriginalBytes: fact.originalBytes,
			ReplacementBytes: fact.replacementBytes, RedactedSHA256: fact.sha256, Marker: fact.marker,
		})
	}
	return spans
}

// finalize completes the audit once every producer has run: the external summary body is redacted
// after the stream transforms, and its spans belong in the same report and totals.
func (run *redactionRun) finalize(summarySpans []RedactionSpan, identityFallback bool) {
	spans := make([]RedactionSpan, 0, len(run.outcome.spans)+len(summarySpans))
	spans = append(spans, run.outcome.spans...)
	spans = append(spans, summarySpans...)
	counts := map[string]int{}
	totals := RedactionTotals{
		RecordsInspected: run.outcome.carriedCount,
		RecordsPreserved: len(run.outcome.preserved),
		RecordsRedacted:  len(run.outcome.redacted),
		SpansRedacted:    len(spans),
	}
	for _, span := range spans {
		counts[span.Category]++
		totals.OriginalBytes += span.OriginalBytes
		totals.ReplacementBytes += span.ReplacementBytes
	}
	totals.RecordsUnchanged = totals.RecordsInspected - totals.RecordsPreserved - totals.RecordsRedacted
	run.report = RedactionReport{
		Categories:          run.reportCategories(),
		CustomPatternCount:  len(run.settings.patterns),
		CustomPatternSHA256: run.patternDigests(),
		EligibleRegions:     emptyIfNil(spellOrdinalRuns(run.outcome.eligible)),
		PreservedRegions:    compactionClass(run.outcome.preserved),
		CategoryCounts:      counts,
		RedactedSpans:       spans,
		AffectedOrdinals:    emptyIfNil(spellOrdinalRuns(run.outcome.redacted)),
		Totals:              totals,
		Detail: redactionDetail(len(spans), run.outcome.thinking, run.reasoningActive,
			run.outcome.reasoningScanned, identityFallback),
	}
	if len(run.outcome.notApplicable) > 0 {
		notApplicable := compactionClass(run.outcome.notApplicable)
		run.report.NotApplicable = &notApplicable
	}
	run.losses = redactionLosses(spans, len(summarySpans) > 0)
}

func (run *redactionRun) reportCategories() []string {
	categories := make([]string, 0, len(run.settings.categories)+1)
	categories = append(categories, run.settings.categories...)
	if len(run.settings.patterns) > 0 {
		categories = append(categories, RedactionCategoryCustom)
	}
	return categories
}

func (run *redactionRun) patternDigests() []string {
	digests := make([]string, 0, len(run.settings.patterns))
	for _, pattern := range run.settings.patterns {
		digests = append(digests, pattern.sha256)
	}
	return digests
}

func redactionDetail(spans int, thinking, reasoningActive bool, reasoningScanned int,
	identityFallback bool,
) string {
	var parts []string
	if spans == 0 {
		note := "no span matched the active redaction rules"
		if identityFallback {
			note += "; the conversion proceeds with the ordinary identity lowering"
		}
		parts = append(parts, note)
	}
	if reasoningActive {
		if reasoningScanned > 0 {
			parts = append(parts, fmt.Sprintf("%d persisted reasoning trace(s) that survive --reasoning "+
				"were scanned under the same rules before the reasoning transform; each rewritten trace "+
				"is audited under kind %s", reasoningScanned, RedactionSpanReasoning))
		} else {
			parts = append(parts, "no persisted reasoning trace survives the --reasoning request on "+
				"this run, so none was scanned")
		}
	} else if thinking {
		parts = append(parts, "Message.Thinking carries persisted reasoning outside this increment's "+
			"scope and is left untouched")
	}
	return strings.Join(parts, "; ")
}

func redactionLosses(spans []RedactionSpan, summaryBody bool) []Loss {
	if len(spans) == 0 {
		// Nothing was rewritten, so three zero-count rows would claim a measurement the empty span set
		// contradicts.
		return nil
	}
	// A row counts the bodies one kind of rewrite reached, not the spans: two matched values in one
	// dialogue are one redacted body.
	modified := map[string]map[string]bool{}
	for _, span := range spans {
		// The occurrence slot, not the tool id: two id-less calls on one record are two bodies, and a
		// record's path and its argument object are two bodies of the same call.
		key := strconv.Itoa(span.Position) + ":" + strconv.Itoa(span.slot)
		if modified[span.Kind] == nil {
			modified[span.Kind] = map[string]bool{}
		}
		modified[span.Kind][key] = true
	}
	rows := []Loss{
		{
			Category: redactionLossDialogue, Disposition: DispositionNarrowed,
			Count: len(modified[RedactionSpanDialogue]),
			Detail: "these dialogue values carry a [ccc:redacted …] marker in place of the matched " +
				"bytes; each is audited in conversion.redaction by ordinal, rule and digest",
		},
		{
			Category: redactionLossResults, Disposition: DispositionNarrowed,
			Count: len(modified[RedactionSpanToolResult]),
			Detail: "these linked tool results carry a [ccc:redacted …] marker in place of the matched " +
				"bytes; the source session keeps its own bytes and each span is audited",
		},
		{
			Category: redactionLossToolInputs, Disposition: DispositionNarrowed,
			Count: len(modified[RedactionSpanToolInput]),
			Detail: "these tool-call inputs were rewritten where they hold a matched span, keeping " +
				"valid JSON; each span is audited rather than the argument object",
		},
	}
	if summaryBody {
		rows = append(rows, Loss{
			Category: redactionLossSummary, Disposition: DispositionNarrowed, Count: 1,
			Detail: "the external summary body was passed through the active rules before its " +
				"[ccc:summary …] envelope was emitted; each span is audited under kind summary_body",
		})
	}
	if reasoning := redactedReasoningBodies(spans); reasoning > 0 {
		rows = append(rows, Loss{
			Category: redactionLossReasoning, Disposition: DispositionNarrowed, Count: reasoning,
			Detail: "these persisted reasoning traces were passed through the active rules before " +
				"--reasoning transformed them, so no matched plaintext reaches an excerpt, note, " +
				"compaction or summary; each span is audited under kind reasoning_trace",
		})
	}
	return rows
}

func redactedReasoningBodies(spans []RedactionSpan) int {
	bodies := map[int]bool{}
	for _, span := range spans {
		if span.Kind == RedactionSpanReasoning {
			bodies[span.Position] = true
		}
	}
	return len(bodies)
}

func (run *redactionRun) dispositionsWithRedaction(
	writerRows []SelectionDisposition,
) []SelectionDisposition {
	if len(writerRows) == 0 {
		return run.outcome.dispositions
	}
	marks := make(map[int]string, len(run.outcome.dispositions))
	for _, row := range run.outcome.dispositions {
		marks[row.Position] = row.Redaction
	}
	rows := make([]SelectionDisposition, len(writerRows))
	copy(rows, writerRows)
	for index := range rows {
		rows[index].Redaction = marks[rows[index].Position]
		if run.implicit {
			// No specification named these records: the writer's plan columns stand (Q-0010-06).
			rows[index].Requirement = ""
		}
	}
	return rows
}
