package ccc

import (
	"fmt"
	"strings"
)

type redactionRun struct {
	outcome   redactionOutcome
	selection *closedSelection
	settings  redactionSettings
	report    RedactionReport
	losses    []Loss
}

type redactionOutcome struct {
	conversation  Conversation
	dispositions  []SelectionDisposition
	spans         []RedactionSpan
	counts        map[string]int
	kindCounts    map[string]int
	recordSpans   map[int]int
	eligible      []int
	preserved     []int
	notApplicable []int
	carriedCount  int
	thinking      bool
}

type redactionPlan struct {
	settings      redactionSettings
	matcher       *redactionMatcher
	read          Conversation
	binding       boundSource
	handles       []recordHandle
	carried       map[int]bool
	eligible      map[int]bool
	preserved     map[int]bool
	notApplicable []int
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

	var implicitErr error
	var source *closedSelection
	var binding boundSource
	var positions []int
	if selection != nil {
		source = selection
		binding = selection.binding
		if positions, err = carriedPositions(binding, selection); err != nil {
			return nil, err
		}
	} else {
		var whole closedSelection
		whole, implicitErr = wholeReadSelection(read)
		if implicitErr == nil {
			source = &whole
			binding = whole.binding
			if positions, err = carriedPositions(binding, source); err != nil {
				return nil, err
			}
		} else {
			binding = keepAll(read)
			positions = allPositions(binding)
		}
	}
	plan := newRedactionPlan(read, binding, positions, settings, matcher)
	outcome, err := plan.apply()
	if err != nil {
		return nil, err
	}
	run := &redactionRun{outcome: outcome, settings: settings}
	if len(outcome.spans) == 0 {
		return run, nil
	}
	if source == nil {
		return nil, implicitErr
	}
	// Redaction preserves record, call and result counts and order, so the original closure's own
	// pairing answers are re-bound over the redacted document rather than re-derived.
	rebound, err := rebindSelection(*source, outcome.conversation)
	if err != nil {
		return nil, err
	}
	run.selection = &rebound
	return run, nil
}

func newRedactionPlan(
	read Conversation, binding boundSource, positions []int,
	settings redactionSettings, matcher *redactionMatcher,
) *redactionPlan {
	plan := &redactionPlan{
		settings:  settings,
		matcher:   matcher,
		read:      read,
		binding:   binding,
		handles:   binding.recordHandles(),
		carried:   make(map[int]bool, len(positions)),
		eligible:  make(map[int]bool, len(positions)),
		preserved: make(map[int]bool, len(positions)),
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
		if settings.regionsSet && regionsName(settings.regions, message.Ordinal) {
			plan.notApplicable = append(plan.notApplicable, message.Ordinal)
		}
	}
	return plan
}

func (plan *redactionPlan) apply() (redactionOutcome, error) {
	outcome := redactionOutcome{
		conversation: frozenConversation(plan.read),
		counts:       map[string]int{},
		kindCounts:   map[string]int{},
		recordSpans:  map[int]int{},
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
			outcome.recordSpans[position] = len(spans)
			row.Redaction = RedactionDispositionRedacted
			for _, span := range spans {
				outcome.counts[span.Category]++
				outcome.kindCounts[span.Kind]++
			}
		}
		rows[position] = row
	}
	outcome.dispositions = rows
	for position := range plan.eligible {
		outcome.eligible = append(outcome.eligible, plan.read.Messages[position].Ordinal)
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
				message.Ordinal, position, RedactionSpanDialogue, "", facts)...)
		}
	}
	bound, held := plan.binding.record(plan.handles[position])
	if !held {
		return Message{}, nil, errBindingGap
	}
	for index := range redacted.ToolCalls {
		if invocationUnit(bound, index).Call != index {
			// A later row of one invocation the read projected across several (a Codex multi-file
			// apply_patch): the writer coalesces the group to its head, so redacting a later copy would
			// add a duplicate audit row for bytes the target does not carry twice.
			continue
		}
		call := &redacted.ToolCalls[index]
		next, facts, changed := redactJSONText(call.InputJSON, plan.matcher)
		if !changed {
			continue
		}
		call.InputJSON = next
		spans = append(spans, redactionSpansFor(
			message.Ordinal, position, RedactionSpanToolInput, call.ToolUseID, facts)...)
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
		if blocks > 0 || text == "" || strings.TrimSpace(text) == "" {
			continue
		}
		next, matches, changed := redactJSONText(text, plan.matcher)
		if !changed {
			continue
		}
		spans = append(spans, redactionSpansFor(
			message.Ordinal, position, RedactionSpanToolResult, result.ToolUseID, matches)...)
		result.ContentRaw = next
		result.ContentDecoded = true
		result.ContentSize = len(next)
	}
	return redacted, spans, nil
}

func redactionSpansFor(
	ordinal, position int, kind, toolUseID string, facts []redactionSpanFact,
) []RedactionSpan {
	spans := make([]RedactionSpan, 0, len(facts))
	for _, fact := range facts {
		spans = append(spans, RedactionSpan{
			Ordinal: ordinal, Position: position, Kind: kind, ToolUseID: toolUseID,
			Category: fact.category, RuleID: fact.ruleID, OriginalBytes: fact.originalBytes,
			ReplacementBytes: fact.replacementBytes, RedactedSHA256: fact.sha256, Marker: fact.marker,
		})
	}
	return spans
}

// finalize completes the audit once every producer has run: the external summary body is redacted
// after the stream transforms, and its spans belong in the same report and totals.
func (run *redactionRun) finalize(summarySpans []RedactionSpan) {
	spans := make([]RedactionSpan, 0, len(run.outcome.spans)+len(summarySpans))
	spans = append(spans, run.outcome.spans...)
	spans = append(spans, summarySpans...)
	counts := run.outcome.counts
	for _, span := range summarySpans {
		counts[span.Category]++
	}
	report := RedactionReport{
		Categories:          run.reportCategories(),
		CustomPatternCount:  len(run.settings.patterns),
		CustomPatternSHA256: run.patternDigests(),
		EligibleRegions:     redactionRegions(run.outcome.eligible),
		PreservedRegions:    compactionClass(run.outcome.preserved),
		CategoryCounts:      counts,
		RedactedSpans:       spans,
		AffectedOrdinals:    run.affectedOrdinals(),
		Totals: RedactionTotals{
			RecordsInspected: run.outcome.carriedCount,
			RecordsPreserved: len(run.outcome.preserved),
			RecordsRedacted:  len(run.outcome.recordSpans),
			SpansRedacted:    len(spans),
		},
	}
	if len(spans) == 0 {
		report.RedactedSpans = []RedactionSpan{}
	}
	for _, span := range spans {
		report.Totals.OriginalBytes += span.OriginalBytes
		report.Totals.ReplacementBytes += span.ReplacementBytes
	}
	report.Totals.RecordsUnchanged = report.Totals.RecordsInspected -
		report.Totals.RecordsPreserved - report.Totals.RecordsRedacted
	if report.Totals.RecordsUnchanged < 0 {
		report.Totals.RecordsUnchanged = 0
	}
	if len(run.outcome.notApplicable) > 0 {
		notApplicable := compactionClass(run.outcome.notApplicable)
		report.NotApplicable = &notApplicable
	}
	report.Detail = redactionDetail(len(spans), run.outcome.thinking)
	run.report = report
	run.losses = run.redactionLosses(len(summarySpans) > 0)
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

func (run *redactionRun) affectedOrdinals() []string {
	ordinals := make([]int, 0, len(run.outcome.recordSpans))
	for position := range run.outcome.recordSpans {
		ordinals = append(ordinals, run.outcome.conversation.Messages[position].Ordinal)
	}
	regions := spellOrdinalRuns(ordinals)
	if regions == nil {
		return []string{}
	}
	return regions
}

func redactionRegions(ordinals []int) []string {
	regions := spellOrdinalRuns(ordinals)
	if regions == nil {
		return []string{}
	}
	return regions
}

func redactionDetail(spans int, thinking bool) string {
	var parts []string
	if spans == 0 {
		parts = append(parts, "no span matched the active redaction rules; the conversion proceeds "+
			"with the ordinary identity lowering")
	}
	if thinking {
		parts = append(parts, "Message.Thinking carries persisted reasoning outside this increment's "+
			"scope and is left untouched")
	}
	return strings.Join(parts, "; ")
}

func (run *redactionRun) redactionLosses(summaryBody bool) []Loss {
	if len(run.outcome.spans) == 0 && !summaryBody {
		return nil
	}
	rows := []Loss{
		{
			Category: redactionLossDialogue, Disposition: DispositionNarrowed,
			Count: run.outcome.kindCounts[RedactionSpanDialogue],
			Detail: "these dialogue values carry a [ccc:redacted …] marker in place of the matched " +
				"bytes; each is audited in conversion.redaction by ordinal, rule and digest",
		},
		{
			Category: redactionLossResults, Disposition: DispositionNarrowed,
			Count: run.outcome.kindCounts[RedactionSpanToolResult],
			Detail: "these linked tool results carry a [ccc:redacted …] marker in place of the matched " +
				"bytes; the source session keeps its own bytes and each span is audited",
		},
		{
			Category: redactionLossToolInputs, Disposition: DispositionNarrowed,
			Count: run.outcome.kindCounts[RedactionSpanToolInput],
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
	return rows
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
	}
	return rows
}
