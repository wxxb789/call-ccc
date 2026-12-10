package ccc

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

const (
	SummaryModePrepend = "prepend"
	SummaryModeReplace = "replace"
)

const (
	summaryDefaultMaxBytes   = 4096
	summaryMinMaxBytes       = 256
	summaryMaxMaxBytes       = 65536
	summaryDefaultKeepRecent = 2
)

var (
	ErrBadSummary = errors.New("the summary request cannot be honoured")
	// ErrSummaryUnsupported is answered before any source is opened.
	ErrSummaryUnsupported = errors.New("summaries are not performed on this pair by this build")
	// ErrSummarySourceUnsupported is answered after the read: the command line was valid and this read
	// cannot supply the closure's facts.
	ErrSummarySourceUnsupported = errors.New("summaries are not performed on this read by this build")
	// ErrSummaryInputInvalid is answered after the read and before any target file exists.
	ErrSummaryInputInvalid = errors.New("the supplied summary file cannot be used")
)

func IsSummaryRefusal(err error) bool {
	return errors.Is(err, ErrBadSummary) || errors.Is(err, ErrSummaryUnsupported)
}

type summarySettings struct {
	style      string
	mode       string
	regions    []selectionRegion
	regionsSet bool
	keepRecent int
	maxBytes   int
	file       *string
}

func summaryRequested(opts ContinueOptions) bool {
	return opts.Summary != nil || opts.SummaryFile != nil || opts.SummaryMode != nil ||
		opts.SummaryRegions != nil || opts.SummaryKeepRecent != nil || opts.SummaryMaxBytes != nil
}

func summaryFlags(opts ContinueOptions) string {
	var supplied []string
	for _, flag := range []struct {
		name string
		set  bool
	}{
		{"--summary", opts.Summary != nil},
		{"--summary-file", opts.SummaryFile != nil},
		{"--summary-mode", opts.SummaryMode != nil},
		{"--summary-regions", opts.SummaryRegions != nil},
		{"--summary-keep-recent", opts.SummaryKeepRecent != nil},
		{"--summary-max-bytes", opts.SummaryMaxBytes != nil},
	} {
		if flag.set {
			supplied = append(supplied, flag.name)
		}
	}
	return strings.Join(supplied, ", ")
}

func CheckSummaryRequest(opts ContinueOptions) error {
	if !summaryRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	supplied := summaryFlags(opts)
	if !selectionPair(route, opts.Ref) {
		return fmt.Errorf("%w: %s is refused on this pair (this run reads %q and writes %q). "+
			"Summaries are performed on the pairs with a selection lowering (%s), and every other pair "+
			"is refused by name", ErrSummaryUnsupported, supplied, opts.Ref.Provider, route.Name,
			selectionPairSentence(selectionPairNames()))
	}
	_, err = newSummarySettings(opts)
	return err
}

func summaryStyleFlag(flag, value string) (string, error) {
	switch value {
	case SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions:
		return value, nil
	}
	return "", fmt.Errorf(
		"%w: %s names %q; the styles are %s, %s and %s (case-sensitive)",
		ErrBadSummary, flag, value, SummaryStyleBrief, SummaryStyleEvidence, SummaryStyleDecisions)
}

func summaryByteBudget(value int) (int, error) {
	if value < summaryMinMaxBytes || value > summaryMaxMaxBytes {
		return 0, fmt.Errorf(
			"%w: --summary-max-bytes names %d; the budget is between %d and %d bytes",
			ErrBadSummary, value, summaryMinMaxBytes, summaryMaxMaxBytes)
	}
	return value, nil
}

func newSummarySettings(opts ContinueOptions) (summarySettings, error) {
	settings := summarySettings{
		mode: SummaryModePrepend, keepRecent: summaryDefaultKeepRecent, maxBytes: summaryDefaultMaxBytes,
	}
	if opts.Summary != nil && opts.SummaryFile != nil {
		return summarySettings{}, fmt.Errorf(
			"%w: --summary and --summary-file name two different summaries; supply one",
			ErrBadSummary)
	}
	if opts.Summary == nil && opts.SummaryFile == nil {
		return summarySettings{}, fmt.Errorf(
			"%w: %s requires --summary or --summary-file: the other flags are that summary's settings",
			ErrBadSummary, summaryFlags(opts))
	}
	if opts.Summary != nil {
		style, err := summaryStyleFlag("--summary", *opts.Summary)
		if err != nil {
			return summarySettings{}, err
		}
		settings.style = style
	}
	if opts.SummaryFile != nil {
		if strings.TrimSpace(*opts.SummaryFile) == "" {
			return summarySettings{}, fmt.Errorf(
				"%w: --summary-file names no path; supply the file that holds the summary", ErrBadSummary)
		}
		settings.file = opts.SummaryFile
	}
	if opts.SummaryMode != nil {
		switch *opts.SummaryMode {
		case SummaryModePrepend, SummaryModeReplace:
			settings.mode = *opts.SummaryMode
		default:
			return summarySettings{}, fmt.Errorf(
				"%w: --summary-mode names %q; the modes are %s and %s (case-sensitive)",
				ErrBadSummary, *opts.SummaryMode, SummaryModePrepend, SummaryModeReplace)
		}
	}
	if opts.SummaryRegions != nil {
		regions, err := parseSummarySpec("--summary-regions", *opts.SummaryRegions)
		if err != nil {
			return summarySettings{}, err
		}
		settings.regions, settings.regionsSet = regions, true
	}
	if opts.SummaryKeepRecent != nil {
		if settings.mode != SummaryModeReplace {
			return summarySettings{}, fmt.Errorf(
				"%w: --summary-keep-recent is a setting of --summary-mode %s; it is refused under %s",
				ErrBadSummary, SummaryModeReplace, settings.mode)
		}
		if *opts.SummaryKeepRecent < 0 {
			return summarySettings{}, fmt.Errorf(
				"%w: --summary-keep-recent names %d; it is a count of carried records at or above 0",
				ErrBadSummary, *opts.SummaryKeepRecent)
		}
		settings.keepRecent = *opts.SummaryKeepRecent
	}
	if opts.SummaryMaxBytes != nil {
		budget, err := summaryByteBudget(*opts.SummaryMaxBytes)
		if err != nil {
			return summarySettings{}, err
		}
		settings.maxBytes = budget
	}
	return settings, nil
}

func parseSummarySpec(flag, spec string) ([]selectionRegion, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, fmt.Errorf(
			"%w: %s is present with an empty specification: name ordinal values and ranges, as "+
				"regions like 0-5,9,12-", ErrBadSummary, flag)
	}
	regions, err := parseSelectionSpec(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %s cannot be read: %v", ErrBadSummary, flag, err)
	}
	return regions, nil
}

type summaryStrictSplitRefusal struct {
	callOrdinal   int
	resultOrdinal int
}

func (e summaryStrictSplitRefusal) Error() string {
	return fmt.Sprintf(
		"%s: the call recorded at ordinal %d and the result recorded at ordinal %d that answers it would "+
			"land on opposite sides of the --summary-keep-recent / replaced boundary; --strict-selection "+
			"refuses a half-pair rather than pulling its counterpart into the retained tail",
		ErrStrictSelection, e.callOrdinal, e.resultOrdinal)
}

func (e summaryStrictSplitRefusal) Unwrap() error { return ErrStrictSelection }

type summaryRun struct {
	artifact        SummaryArtifact
	report          SummaryReport
	losses          []Loss
	conversation    Conversation
	selection       *closedSelection
	originPositions []int
	dispositions    map[int]string
	requirements    map[int]string
	redactionSpans  []RedactionSpan
}

func runSummary(
	read, stream Conversation, selection *closedSelection, boundarySHA string, opts ContinueOptions,
) (*summaryRun, error) {
	if !summaryRequested(opts) {
		return nil, nil
	}
	if !characterizedRead(read) {
		return nil, fmt.Errorf(
			"%w: a summary needs the established call↔result facts of a characterized source read "+
				"(the Claude Code transcript or the Codex rollout), and this run read %q from %q",
			ErrSummarySourceUnsupported, read.Fidelity.ReadFrom, read.Source.Provider)
	}
	var binding boundSource
	if selection != nil {
		binding = selection.binding
	} else {
		binding = keepAll(stream)
	}
	return runSummaryWithBinding(read, stream, binding, selection, boundarySHA, opts)
}

func runSummaryWithBinding(
	read, stream Conversation, binding boundSource, selection *closedSelection,
	boundarySHA string, opts ContinueOptions,
) (*summaryRun, error) {
	settings, err := newSummarySettings(opts)
	if err != nil {
		return nil, err
	}
	redactor, err := summaryRedactionMatcher(opts)
	if err != nil {
		return nil, err
	}
	var positions []int
	var inactiveBranch int
	var unresolvedParents int
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return nil, err
	}
	explicitSelect := selectWasExplicit(opts) && selection != nil
	if explicitSelect {
		if positions, err = carriedPositions(binding, selection); err != nil {
			return nil, err
		}
	} else {
		positions = allPositions(binding)
		if positions, inactiveBranch, err = summaryLinePositions(binding, positions); err != nil {
			return nil, err
		}
		if route.Name == TargetCodex || route.Name == TargetOpenCode {
			var linearInactive int
			positions, linearInactive, unresolvedParents = summaryLinearInactivePositions(stream, binding, positions)
			inactiveBranch += linearInactive
		}
	}
	handles := binding.recordHandles()
	carried := positions
	ordinals := recordOrdinals(stream)
	space := ordinalSpaceOf(ordinals)
	if settings.regionsSet {
		if len(stream.Messages) == 0 {
			return nil, fmt.Errorf(
				"%w: the read returned no records, so --summary-regions has no ordinal to name "+
					"(the read's ordinal space is empty)", ErrBadSummary)
		}
		if err := checkSummaryRegions(settings.regions, space,
			strings.Join(spellOrdinalRuns(ordinals), ",")); err != nil {
			return nil, err
		}
	}
	strict := opts.StrictSelection != nil && *opts.StrictSelection
	var withheld []Message
	if !explicitSelect {
		// Explicit --select already validated its deliverable set; only non-select summaries filter
		// target-inexpressible shapes so --select requirements are never silently dropped.
		positions, withheld, err = summaryDeliverablePositions(binding, handles, positions,
			summaryDelivery{targeted: true, withholdsReasoningOnly: route.WithholdsReasoningOnly})
		if err != nil {
			return nil, err
		}
	}
	summarized, retained, closurePulled, err := summaryRegions(
		stream, binding, handles, positions, settings, strict)
	if err != nil {
		return nil, err
	}
	artifact, span, err := newSummaryArtifact(stream, summarized, settings.style, SummaryOriginGenerated)
	if err != nil {
		return nil, err
	}
	if boundarySHA != "" {
		artifact.Source.BoundarySHA256 = boundarySHA
	}
	var external *summaryExternal
	if settings.file != nil {
		loaded, err := loadSummaryFile(*settings.file, settings.maxBytes, read)
		if err != nil {
			return nil, err
		}
		external = &loaded
		artifact.Origin = SummaryOriginExternalFile
		artifact.Style = loaded.style
	}
	body, truncated := "", false
	var redactionSpans []RedactionSpan
	if external != nil {
		body = summaryValidText(external.body)
		if redactor != nil {
			next, facts := redactor.redactText(body)
			body = next
			redactionSpans = redactionSpansFor(-1, -1, -1, RedactionSpanSummaryBody, "", facts)
		}
	} else {
		body, truncated = boundSummaryBody(renderSummaryBody(artifact, span), settings.maxBytes)
	}
	artifact.BodyMarkdown = body
	artifact.BodyBytes = len(body)
	artifact.BodySHA256 = fullSHA256(body)
	artifact.Truncated = truncated
	envelope := artifact.Envelope()

	combined, originPositions := buildSummaryStream(stream, retained, artifact)
	product, err := closeSummaryStream(combined, originPositions, binding)
	if err != nil {
		return nil, err
	}
	product.withheld = withheld
	product.inactiveBranch = inactiveBranch
	product.unresolvedParents = unresolvedParents
	report := summaryReport(artifact, settings, summarized, retained, closurePulled,
		ordinals, external)
	if settings.regionsSet && explicitSelect {
		var notApplicable []int
		carriedSet := make(map[int]bool, len(carried))
		for _, position := range carried {
			carriedSet[position] = true
		}
		for position, message := range stream.Messages {
			if !carriedSet[position] && regionsName(settings.regions, message.Ordinal) {
				notApplicable = append(notApplicable, message.Ordinal)
			}
		}
		if len(notApplicable) > 0 {
			class := compactionClass(notApplicable)
			report.NotApplicable = &class
		}
	}
	report.SummaryBytes = len(envelope)
	report.Totals.SummaryBytes = len(envelope)
	return &summaryRun{
		artifact: artifact, report: report, losses: summaryLosses(artifact, settings, summarized),
		conversation: combined, selection: &product, originPositions: originPositions,
		dispositions:   summaryDispositions(settings.mode, len(stream.Messages), summarized, retained),
		requirements:   summaryRequirements(selection, explicitSelect),
		redactionSpans: redactionSpans,
	}, nil
}

// The external summary body is the one summary input the transforms never saw, so it takes the same rules
// the stream used; the flags were answered before the read, so a recompile asks the same request.
func summaryRedactionMatcher(opts ContinueOptions) (*redactionMatcher, error) {
	if !redactionRequested(opts) {
		return nil, nil
	}
	settings, err := newRedactionSettings(opts)
	if err != nil {
		return nil, err
	}
	return newRedactionMatcher(settings), nil
}

func summaryRequirements(selection *closedSelection, explicitSelect bool) map[int]string {
	requirements := map[int]string{}
	if !explicitSelect || selection == nil {
		return requirements
	}
	handles := selection.binding.recordHandles()
	positionOf := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		positionOf[handle] = index
	}
	for _, record := range selection.records {
		if position, placed := positionOf[record.id]; placed {
			requirements[position] = requirementName(record.requirement)
		}
	}
	return requirements
}

// summaryLinePositions drops the records the read establishes off its own selected line. With no
// --select to name records explicitly, the unflagged conversion lowers the line and counts an off-line
// record as inactive_branch_records; carrying one into the summary's closed selection would instead ask
// a linear target to revive it (or refuse the whole run with ErrUnrepresentableSelection). Membership the
// read did not establish is kept: there the unflagged writer writes the record too. The dropped count is
// returned alongside the kept positions so writers report inactive_branch_records identically to the
// unflagged walk.
func summaryLinePositions(binding boundSource, positions []int) ([]int, int, error) {
	handles := binding.recordHandles()
	carried := make([]int, 0, len(positions))
	inactive := 0
	for _, position := range positions {
		if position < 0 || position >= len(handles) {
			return nil, 0, errBindingGap
		}
		if onLine, known := binding.onSourceLine(handles[position]); known && !onLine {
			inactive++
			continue
		}
		carried = append(carried, position)
	}
	return carried, inactive, nil
}

// summaryLinearInactivePositions drops records loweredLine marks off-line for linear targets and
// returns both inactive_branch_records and unresolved_source_parents counts to match unflagged walks.
func summaryLinearInactivePositions(
	stream Conversation, binding boundSource, positions []int,
) ([]int, int, int) {
	if len(stream.Messages) == 0 {
		return positions, 0, 0
	}
	handles := binding.recordHandles()
	line := loweredLine(stream.Messages, stream.Source.Provider)
	carried := make([]int, 0, len(positions))
	inactive := 0
	for _, position := range positions {
		if position >= 0 && position < len(handles) {
			if _, known := binding.onSourceLine(handles[position]); known {
				carried = append(carried, position)
				continue
			}
		}
		if position >= 0 && position < len(line.inactive) && line.inactive[position] {
			inactive++
			continue
		}
		carried = append(carried, position)
	}
	return carried, inactive, line.unresolved
}

// The table is composed over the rows the stages before the summary already reconciled: a column those
// stages wrote (compaction's) and a plan they answered survive the summary's own mark, because the summary
// states its column and the plan a replaced or omitted record answers, never what another stage
// established about the same record.
func summaryDispositionRows(
	incoming, writerRows []SelectionDisposition, run *summaryRun, read Conversation,
	compaction *compactionRun, explicitSelect bool,
) []SelectionDisposition {
	priorByPosition := make(map[int]SelectionDisposition, len(incoming))
	for _, row := range incoming {
		priorByPosition[row.Position] = row
	}
	if compaction != nil {
		for _, row := range compaction.outcome.dispositions {
			if _, carried := priorByPosition[row.Position]; !carried {
				priorByPosition[row.Position] = row
			}
		}
	}
	writerBySource := make(map[int]SelectionDisposition, len(writerRows))
	for _, row := range writerRows {
		if row.Position < 0 || row.Position >= len(run.originPositions) {
			continue
		}
		source := run.originPositions[row.Position]
		if source < 0 {
			continue
		}
		row.Position = source
		writerBySource[source] = row
	}
	rows := make([]SelectionDisposition, 0, len(read.Messages))
	for position, message := range read.Messages {
		row, placed := priorByPosition[position]
		if !placed {
			row = SelectionDisposition{
				Position: position, Ordinal: message.Ordinal, Requirement: "not-required",
				Planned: planName(planOmit), Disposition: "omitted", PulledBy: -1,
			}
		}
		if writer, ok := writerBySource[position]; ok {
			// The writer's own plan for the stream the summary lowered is this row's plan; the columns an
			// earlier stage wrote stay its own.
			compaction := row.Compaction
			row = writer
			row.Compaction = compaction
		}
		mark := run.dispositions[position]
		row.Summary = mark
		switch mark {
		case SummaryDispositionSummarizedReplaced, SummaryDispositionOmitted:
			row.Planned = planName(planOmit)
			row.Disposition = "omitted"
			row.Items = 0
			if requirement, ok := run.requirements[position]; ok {
				row.Requirement = requirement
			} else if row.Requirement == "" {
				row.Requirement = "not-required"
			}
		}
		if !explicitSelect {
			// No specification named these records: the writer's plan columns stand (Q-0010-06).
			row.Requirement = ""
		}
		rows = append(rows, row)
	}
	return rows
}

// summaryDelivery is the target's own half of the summary's delivery rule: the record shapes its writer
// holds no target record for even when a summary's stream carries them. A route declares the shape; the
// writer's own withheld accounting states the omission under the category its unflagged walk states for
// the same record.
type summaryDelivery struct {
	// targeted says the stream is lowered into a target, so a record no writer holds is withheld; a
	// standalone summary lowers into no target and applies none of the target's half.
	targeted bool
	// withholdsReasoningOnly says the target's format records reasoning only as its provider's own
	// artifact: even an assistant reasoning-only row has no record there.
	withholdsReasoningOnly bool
	// reasoningOwnsTraces says a --reasoning request is about to transform every reasoning-only row
	// itself (drop omits it with an audit, note turns it into visible dialogue), so the delivery rule
	// hands them all over: withholding one here would hide it from the transform that owns it, and the
	// redaction pass would scan neither the trace nor its rewrite.
	reasoningOwnsTraces bool
}

// withholdsReasoning answers the delivery rule for a reasoning-only row: no target holds another role's
// trace, and only the routes that persist a plaintext trace hold an assistant row's.
func (d summaryDelivery) withholdsReasoning(message Message) bool {
	if !d.targeted || !reasoningOnlyRecord(message) || d.reasoningOwnsTraces {
		return false
	}
	return d.withholdsReasoningOnly || !assistantReasoningOnlyRecord(message)
}

// The seam's own delivery rule bounds what the carried set is: a record with nothing to hold is omitted
// (recordCarriesNothing, or a bookkeeping row's text no target holds) rather than lowered as an empty
// container or planned in for a refusal, so a summary never refuses a conversion the unsummarized run
// performs cleanly. A record every writer answers by writing nothing -- a sidechain turn, whose whole
// content is a subagent's, a reasoning-only row on a role no target holds a trace for, and an assistant
// one on a target that records reasoning only as its provider's artifact -- is withheld the same way,
// because planning it in asks the writer for target history it deliberately never writes. A bookkeeping
// row's text is an omission every writer states under its own category with no target record to write;
// those rows are answered beside the delivered set so the writer counts them rather than lose the count
// with the record.
func summaryDeliverablePositions(
	binding boundSource, handles []recordHandle, positions []int, delivery summaryDelivery,
) ([]int, []Message, error) {
	positionOf := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		positionOf[handle] = index
	}
	// Fixed-point filter so linked-call survival checks only deliverable (non-withheld) calls: a
	// pure tool_result linked to a withheld call (e.g. sidechain) is withheld too.
	kept := make(map[int]bool, len(positions))
	bounds := make(map[int]boundRecord, len(positions))
	for _, position := range positions {
		bound, held := binding.record(handles[position])
		if !held {
			return nil, nil, errBindingGap
		}
		bounds[position] = bound
		kept[position] = true
	}
	withheldFlags := make(map[int]bool, len(positions))
	for changed := true; changed; {
		changed = false
		for _, position := range positions {
			if !kept[position] {
				continue
			}
			bound := bounds[position]
			if bound.message.IsSidechain || delivery.withholdsReasoning(bound.message) ||
				summaryCarriesOnlySuppressedText(bound.message) {
				kept[position] = false
				withheldFlags[position] = true
				changed = true
				continue
			}
			// Empty/whitespace compaction boundaries stay deliverable for summaries without altering
			// plain --select's D2 omission of empty containers.
			if bound.message.IsCompactBoundary {
				continue
			}
			linkedResult := false
			for _, result := range bound.results {
				facts, held := binding.result(result)
				if !held {
					return nil, nil, errBindingGap
				}
				if facts.Linked {
					if callPos, ok := positionOf[facts.Call.Record]; ok && kept[callPos] {
						linkedResult = true
						break
					}
				}
			}
			if recordCarriesNothing(bound.message, linkedResult) {
				kept[position] = false
				if delivery.targeted {
					withheldFlags[position] = true
				}
				changed = true
				continue
			}
			if delivery.withholdsNoTargetHistory(bound.message, linkedResult) {
				kept[position] = false
				withheldFlags[position] = true
				changed = true
				continue
			}
		}
	}
	delivered := make([]int, 0, len(positions))
	var withheld []Message
	for _, position := range positions {
		if kept[position] {
			delivered = append(delivered, position)
		} else if withheldFlags[position] {
			withheld = append(withheld, bounds[position].message)
		}
	}
	return delivered, withheld, nil
}

// withholdsNoTargetHistory answers whether a record that carries text or a trace would still produce no
// target item on this route (or trigger selectionDroppedText) without tool evidence: whitespace-only
// dialogue (except an assistant row with thinking on Pi/OMP/OpenCode, which still writes the thinking
// block), unresolved dialogue with no retained trace, or a non-user/non-assistant row without tool evidence.
func (d summaryDelivery) withholdsNoTargetHistory(message Message, linkedResult bool) bool {
	if !d.targeted || message.IsCompactBoundary || len(message.ToolCalls) > 0 || linkedResult {
		return false
	}
	role := parser.RoleType(message.Role)
	if role != parser.RoleUser && role != parser.RoleAssistant {
		return true
	}
	hasThinking := strings.TrimSpace(message.Thinking) != ""
	if role == parser.RoleAssistant && hasThinking && (d.reasoningOwnsTraces || !d.withholdsReasoningOnly) {
		return false
	}
	dialogue := dialogueOf(message)
	if dialogue.State == dialogueUnestablished {
		return true
	}
	if dialogue.Text != "" && strings.TrimSpace(dialogue.Text) == "" {
		return true
	}
	return false
}

// summaryCarriesOnlySuppressedText answers whether a record's whole content is bookkeeping text no target
// lowers: a system or other-role row's words have no target record (every writer counts them under its own
// system/other-role loss), and with no call, no result, no trace and no compaction boundary the unflagged
// conversion drops the record. Tool evidence keeps a row: the writers carry calls from such rows even
// while they suppress the text, so dropping one would lose recorded invocations.
func summaryCarriesOnlySuppressedText(message Message) bool {
	if len(message.ToolCalls) > 0 || len(message.ToolResults) > 0 || message.IsCompactBoundary ||
		strings.TrimSpace(message.Thinking) != "" {
		return false
	}
	if message.IsSystem {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(message.Role)) {
	case "user", "assistant":
		return false
	}
	return true
}

func checkSummaryRegions(regions []selectionRegion, space OrdinalSpace, spelled string) error {
	check := func(ordinal int) error {
		if ordinal >= space.Min && ordinal <= space.Max {
			return nil
		}
		return fmt.Errorf(
			"%w: --summary-regions names ordinal %d, which the read's own ordinals do not hold: the read "+
				"returned %d record(s) at ordinals %s", ErrBadSummary, ordinal, space.Records, spelled)
	}
	for _, region := range regions {
		if err := check(region.first); err != nil {
			return err
		}
		if !region.open {
			if err := check(region.last); err != nil {
				return err
			}
		}
	}
	return nil
}

func summaryRegions(
	stream Conversation, binding boundSource, handles []recordHandle, carried []int,
	settings summarySettings, strict bool,
) ([]int, []int, []int, error) {
	carriedSet := make(map[int]bool, len(carried))
	for _, position := range carried {
		carriedSet[position] = true
	}
	if settings.mode == SummaryModePrepend {
		var summarized []int
		for _, position := range carried {
			if !settings.regionsSet || regionsName(settings.regions, stream.Messages[position].Ordinal) {
				summarized = append(summarized, position)
			}
		}
		return summarized, carried, nil, nil
	}
	retained := make(map[int]bool, len(carried))
	for _, position := range carried {
		if !settings.regionsSet || regionsName(settings.regions, stream.Messages[position].Ordinal) {
			continue
		}
		retained[position] = true
	}
	tail := settings.keepRecent
	if tail > len(carried) {
		tail = len(carried)
	}
	for _, position := range carried[len(carried)-tail:] {
		retained[position] = true
	}
	var closurePulled []int
	positionOf := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		positionOf[handle] = index
	}
	type unitPlace struct{ call, result int }
	var units []unitPlace
	for position, handle := range handles {
		if !carriedSet[position] {
			continue
		}
		bound, held := binding.record(handle)
		if !held {
			return nil, nil, nil, errBindingGap
		}
		for index := range bound.results {
			facts, held := binding.result(bound.results[index])
			if !held {
				return nil, nil, nil, errBindingGap
			}
			if !facts.Linked {
				continue
			}
			callPosition, placed := positionOf[facts.Call.Record]
			if !placed || !carriedSet[callPosition] {
				continue
			}
			units = append(units, unitPlace{call: callPosition, result: position})
		}
	}
	for changed := true; changed; {
		changed = false
		for _, unit := range units {
			if retained[unit.call] == retained[unit.result] {
				continue
			}
			pulled := unit.call
			if retained[pulled] {
				pulled = unit.result
			}
			if strict {
				return nil, nil, nil, summaryStrictSplitRefusal{
					callOrdinal:   stream.Messages[unit.call].Ordinal,
					resultOrdinal: stream.Messages[unit.result].Ordinal,
				}
			}
			retained[pulled] = true
			closurePulled = append(closurePulled, stream.Messages[pulled].Ordinal)
			changed = true
		}
	}
	closurePulled = canonicalOrdinals(closurePulled)
	var summarized, retainedPositions []int
	for _, position := range carried {
		if retained[position] {
			retainedPositions = append(retainedPositions, position)
		} else {
			summarized = append(summarized, position)
		}
	}
	return summarized, retainedPositions, closurePulled, nil
}

func summaryDispositions(
	mode string, records int, summarized, retained []int,
) map[int]string {
	marks := make(map[int]string, records)
	for position := range records {
		marks[position] = SummaryDispositionOmitted
	}
	for _, position := range summarized {
		if mode == SummaryModeReplace {
			marks[position] = SummaryDispositionSummarizedReplaced
		} else {
			marks[position] = SummaryDispositionSummarizedKept
		}
	}
	for _, position := range retained {
		if marks[position] == SummaryDispositionOmitted {
			marks[position] = SummaryDispositionRetained
		}
	}
	return marks
}

// canonicalOrdinals answers one ascending run-ready sequence: a caller reading retained_closure_regions
// sees ["2-3"], never a pull order.
func canonicalOrdinals(values []int) []int {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]int(nil), values...)
	sort.Ints(sorted)
	unique := sorted[:1]
	for _, value := range sorted[1:] {
		if value != unique[len(unique)-1] {
			unique = append(unique, value)
		}
	}
	return unique
}

func summaryLosses(artifact SummaryArtifact, settings summarySettings, summarized []int) []Loss {
	losses := []Loss{{
		Category: summaryLossContextAdded, Disposition: DispositionCarriedWithCaveat, Count: 1,
		Detail: "a synthetic [ccc:summary …] handoff record was added to the target session; its text " +
			"is a deterministic extraction (or an explicitly supplied file), never original source " +
			"history, and conversion.summary records its provenance",
	}}
	if settings.mode == SummaryModeReplace && len(summarized) > 0 {
		losses = append(losses, Loss{
			Category: summaryLossReplaced, Disposition: DispositionNarrowed, Count: len(summarized),
			Detail: "these source records were replaced by the single summary record in the target " +
				"session; the source keeps its own bytes and conversion.summary names the regions",
		})
	}
	if artifact.Truncated {
		losses = append(losses, Loss{
			Category: summaryLossTruncated, Disposition: DispositionNarrowed, Count: 1,
			Detail: "the generated summary body exceeded --summary-max-bytes and was bounded at a " +
				"UTF-8 rune boundary; the artifact states truncated=true",
		})
	}
	return losses
}

// A target that resumes a compacted conversation continues from its last compaction boundary, so a
// handoff placed ahead of that boundary stays in the installed file and never reaches the resumed model's
// context. The summary record therefore follows the last boundary a writer emits, and the record carrying
// the last kept record's line past that boundary hangs off it. A stream with no such boundary keeps the
// handoff opening every record, so the first kept root hangs off it: otherwise a tree target's loader
// walks a branch that does not include the handoff, or counts a parent the conversion chose.
func buildSummaryStream(
	stream Conversation, retained []int, artifact SummaryArtifact,
) (Conversation, []int) {
	keptParent := make(map[string]bool, len(retained))
	for _, position := range retained {
		if id := strings.TrimSpace(stream.Messages[position].SourceUUID); id != "" {
			keptParent[id] = true
		}
	}
	sourcePosition := make(map[string]int, len(stream.Messages))
	for position, message := range stream.Messages {
		if id := strings.TrimSpace(message.SourceUUID); id != "" {
			sourcePosition[id] = position
		}
	}
	summaryUUID := "ccc-summary-" + prefix8(artifact.Coverage.SourceRecordsSHA256)
	for suffix := 2; ; suffix++ {
		if _, taken := sourcePosition[summaryUUID]; !taken {
			break
		}
		summaryUUID = fmt.Sprintf("ccc-summary-%s-%d", prefix8(artifact.Coverage.SourceRecordsSHA256), suffix)
	}
	insert, boundary, spliced := summaryHandoffPlace(stream, retained)
	summaryParent := ""
	if boundary >= 0 {
		summaryParent = strings.TrimSpace(stream.Messages[retained[boundary]].SourceUUID)
	}
	summary := Message{
		Ordinal: -1, Role: "user", Dialogue: artifact.Envelope(), DialogueProjected: true,
		SourceUUID: summaryUUID, SourceParentUUID: summaryParent,
	}
	combined := Conversation{
		Source: stream.Source, Fidelity: stream.Fidelity, Branch: stream.Branch,
		Messages: make([]Message, 0, len(retained)+1),
	}
	origin := make([]int, 0, len(retained)+1)
	appendSummary := func() {
		combined.Messages = append(combined.Messages, summary)
		origin = append(origin, -1)
	}
	for index, position := range retained {
		if index == insert {
			appendSummary()
		}
		message := stream.Messages[position]
		switch {
		case spliced && index == insert:
			message.SourceParentUUID = summaryUUID
		case insert == 0 && index == 0:
			parent := strings.TrimSpace(message.SourceParentUUID)
			if parent == "" {
				message.SourceParentUUID = summaryUUID
			} else if _, known := sourcePosition[parent]; known && !keptParent[parent] {
				message.SourceParentUUID = summaryUUID
			}
		}
		combined.Messages = append(combined.Messages, message)
		origin = append(origin, position)
	}
	if insert == len(retained) {
		appendSummary()
	}
	return combined, origin
}

// summaryHandoffPlace answers where the handoff record sits among the retained positions: immediately
// after the last compaction boundary a writer emits, or ahead of every record when the retained stream
// holds none. The record that carries the last kept record's own line through such a boundary is spliced
// onto the handoff (spliced), because a tree target resumes that record's branch; the splice keeps every
// on-line ancestor of the leaf where it was, and a boundary off that line is left as a plain file-order
// predecessor so no kept record changes branch.
func summaryHandoffPlace(stream Conversation, retained []int) (insert, boundary int, spliced bool) {
	if len(retained) == 0 {
		return 0, -1, false
	}
	boundary = -1
	for index, position := range retained {
		message := stream.Messages[position]
		if message.IsCompactBoundary && !message.IsSidechain {
			boundary = index
		}
	}
	if boundary < 0 {
		return 0, -1, false
	}
	line := loweredLine(stream.Messages[:retained[len(retained)-1]+1], stream.Source.Provider)
	if line.inactive[retained[boundary]] {
		return boundary + 1, boundary, false
	}
	for index := boundary + 1; index < len(retained); index++ {
		if !line.inactive[retained[index]] {
			return index, boundary, true
		}
	}
	return len(retained), boundary, false
}

// closeSummaryStream closes the summary's own document from the source binding's own answers. The pass
// over the reduced stream is a fresh pass -- it mints this document's handles and reads its own records
// -- but every fact it answers about a kept record is the source's, copied by carrySourceFacts: a result
// answers the link the read established, or none. Re-deriving those answers from the reduced stream would
// let a call the summary replaced stop competing for a result's id and turn a pairing the read could not
// establish into an established link, which no writer may then publish.
func closeSummaryStream(
	combined Conversation, origin []int, source boundSource,
) (closedSelection, error) {
	return closeDeliveredStream(combined, origin, identityPositions(len(combined.Messages)), source)
}

// closeDeliveredStream closes the records a caller delivers over the document it is about to write. Every
// record of that document keeps a decision -- a writer requires one per handle -- while only the delivered
// positions become carried records and units. Origin answers, per document position, the source record
// whose facts the read established: the identity for a rewrite that keeps every record, the summary's own
// mapping for the stream it reduced.
func closeDeliveredStream(
	stream Conversation, origin, delivered []int, source boundSource,
) (closedSelection, error) {
	binding := keepAll(stream)
	handles := binding.recordHandles()
	if len(origin) != len(handles) {
		return closedSelection{}, errBindingGap
	}
	if err := carrySourceFacts(&binding, handles, origin, source); err != nil {
		return closedSelection{}, err
	}
	bounds := make([]boundRecord, len(handles))
	positionOf := make(map[recordHandle]int, len(handles))
	ordinalOf := make(map[recordHandle]int, len(handles))
	carried := make([]bool, len(handles))
	for _, position := range delivered {
		if position < 0 || position >= len(handles) {
			return closedSelection{}, errBindingGap
		}
		carried[position] = true
	}
	for index, handle := range handles {
		bound, held := binding.record(handle)
		if !held {
			return closedSelection{}, errBindingGap
		}
		bounds[index] = bound
		positionOf[handle] = index
		ordinalOf[handle] = bound.message.Ordinal
	}
	product := closedSelection{binding: binding}
	product.records = make([]closedRecord, 0, len(delivered))
	for index, bound := range bounds {
		if !carried[index] {
			continue
		}
		product.records = append(product.records, closedRecord{
			id: handles[index], message: bound.message, requirement: requirementSelected, pulledBy: -1,
		})
	}
	for index, bound := range bounds {
		requirement, planned := requirementNotRequired, planOmit
		if carried[index] {
			requirement, planned = requirementSelected, planEmit
		}
		product.decisions = append(product.decisions, selectionDecision{
			kind: occurrenceRecord, record: handles[index], ordinal: bound.message.Ordinal,
			required: requirement, planned: planned,
		})
		for callIndex := range bound.message.ToolCalls {
			callPlan := planned
			if invocationUnit(bound, callIndex).Call != callIndex {
				callPlan = planOmit
			}
			product.decisions = append(product.decisions, selectionDecision{
				kind: occurrenceCall, record: handles[index], call: callIndex, ordinal: bound.message.Ordinal,
				required: requirement, planned: callPlan,
			})
		}
		for _, result := range bound.results {
			facts, held := binding.result(result)
			if !held {
				return closedSelection{}, errBindingGap
			}
			resultPlan := planOmit
			if carried[index] && facts.Linked {
				callPosition, placed := positionOf[facts.Call.Record]
				if !placed || callPosition > index {
					return closedSelection{}, fmt.Errorf(
						"%w: the tool call recorded at ordinal %d and the result recorded at ordinal %d "+
							"that answers it would be carried with the result first",
						ErrUnrepresentableOrder, ordinalOf[facts.Call.Record], bound.message.Ordinal)
				}
				if carried[callPosition] {
					resultPlan = planEmit
				}
			}
			product.decisions = append(product.decisions, selectionDecision{
				kind: occurrenceResult, record: handles[index], result: result,
				ordinal: bound.message.Ordinal, required: requirement, planned: resultPlan,
			})
		}
	}
	for index, bound := range bounds {
		for _, result := range bound.results {
			facts, held := binding.result(result)
			if !held {
				return closedSelection{}, errBindingGap
			}
			if facts.Linked {
				if callPosition, placed := positionOf[facts.Call.Record]; carried[index] && placed &&
					carried[callPosition] {
					product.units = append(product.units, closedUnit{call: facts.Call, result: result})
				}
				continue
			}
			if carried[index] {
				product.unpaired++
			}
		}
	}
	return product, nil
}

// carrySourceFacts overwrites one pass's answers over the summary stream with the source binding's own.
// A kept record answers the identity and the membership the read established for it, never more; a result
// answers its own lifecycle word and the call the read linked it to, where that call's record is kept
// too, and no link otherwise; the synthetic summary record answers no source fact at all. A fact the read
// never established stays unestablished here rather than being re-derived from the records that survived.
func carrySourceFacts(
	binding *sourceBinding, handles []recordHandle, origin []int, source boundSource,
) error {
	sourceHandles := source.recordHandles()
	sourcePosition := make(map[recordHandle]int, len(sourceHandles))
	for index, handle := range sourceHandles {
		sourcePosition[handle] = index
	}
	kept := make(map[int]int, len(origin))
	for index, position := range origin {
		if position >= 0 {
			kept[position] = index
		}
	}
	for index, handle := range handles {
		bound, held := binding.record(handle)
		if !held {
			return errBindingGap
		}
		position := origin[index]
		if position < 0 {
			binding.records[index].facts = recordFacts{}
			continue
		}
		if position >= len(sourceHandles) {
			return errBindingGap
		}
		keptSource, held := source.record(sourceHandles[position])
		if !held || len(keptSource.message.ToolCalls) != len(bound.message.ToolCalls) ||
			len(keptSource.message.ToolResults) != len(bound.message.ToolResults) ||
			len(keptSource.results) != len(bound.results) {
			return errBindingGap
		}
		binding.records[index].facts = keptSource.facts
		for resultIndex, result := range bound.results {
			facts, held := source.result(keptSource.results[resultIndex])
			if !held {
				return errBindingGap
			}
			answer := resultFacts{Status: facts.Status, Stated: facts.Stated}
			if facts.Linked {
				if callPosition, placed := sourcePosition[facts.Call.Record]; placed {
					if carried, retained := kept[callPosition]; retained &&
						facts.Call.Call < len(binding.records[carried].message.ToolCalls) {
						answer.Call = callOccurrence{Record: handles[carried], Call: facts.Call.Call}
						answer.Linked = true
					}
				}
			}
			binding.results[result.index].facts = answer
		}
	}
	return nil
}

func summaryReport(
	artifact SummaryArtifact, settings summarySettings, summarized, retained, closure []int,
	ordinals []int, external *summaryExternal,
) SummaryReport {
	summarizedSet := make(map[int]bool, len(summarized))
	for _, position := range summarized {
		summarizedSet[position] = true
	}
	retainedOrdinals := make([]int, 0, len(retained))
	for _, position := range retained {
		if !summarizedSet[position] {
			retainedOrdinals = append(retainedOrdinals, ordinals[position])
		}
	}
	replaced := []string{}
	replacedCount := 0
	if settings.mode == SummaryModeReplace {
		replaced = emptyIfNil(spellOrdinalRuns(sourceOrdinals(ordinals, summarized)))
		replacedCount = len(summarized)
	}
	keepRecent := 0
	if settings.mode == SummaryModeReplace {
		keepRecent = settings.keepRecent
	}
	report := SummaryReport{
		Schema:                 SummarySchema,
		Origin:                 artifact.Origin,
		Style:                  artifact.Style,
		Mode:                   settings.mode,
		MaxBytes:               settings.maxBytes,
		KeepRecent:             keepRecent,
		SummarizedRegions:      emptyIfNil(artifact.Coverage.SummarizedRegions),
		ReplacedRegions:        replaced,
		RetainedRegions:        emptyIfNil(spellOrdinalRuns(retainedOrdinals)),
		RetainedClosureRegions: emptyIfNil(spellOrdinalRuns(closure)),
		SourceRecordsSHA256:    artifact.Coverage.SourceRecordsSHA256,
		SummarySHA256:          artifact.BodySHA256,
		Truncated:              artifact.Truncated,
		Totals: SummaryTotals{
			RecordsSummarized: len(summarized),
			RecordsReplaced:   replacedCount,
			RecordsRetained:   len(retainedOrdinals),
		},
	}
	if external != nil {
		report.InputFile = external.inputFile
		report.Detail = "an external summary supplied as " + external.inputFile +
			" was carried verbatim; it is not a deterministic extraction of the source"
	}
	if len(summarized) == 0 && report.Detail == "" {
		report.Detail = summaryEmptyDetail(settings, retained, ordinals)
	}
	return report
}

// summaryEmptyDetail names why a run summarized nothing: the read, the seam's delivery rule, the named
// regions and the retained set answer different questions, and naming the wrong one misreports the audit.
func summaryEmptyDetail(
	settings summarySettings, retained, ordinals []int,
) string {
	switch {
	case len(ordinals) == 0:
		return "the read returned no records; the summary record states that emptiness"
	case len(retained) == 0:
		return "every record the read surfaced was excluded before the summary (by --select, or because " +
			"it carries nothing the target can hold); the summary record states the empty span"
	case settings.regionsSet && summaryKeptANamedRegion(settings.regions, retained, ordinals):
		return "every carried record the named --summary-regions cover stayed verbatim in the retained " +
			"set; the summary record states the empty span"
	case settings.regionsSet:
		return "no carried record lies in the named --summary-regions; the summary record states the " +
			"empty span"
	default:
		return "no carried record was eligible outside the retained tail; the summary record states " +
			"the empty span"
	}
}

func summaryKeptANamedRegion(regions []selectionRegion, retained, ordinals []int) bool {
	for _, position := range retained {
		if regionsName(regions, ordinals[position]) {
			return true
		}
	}
	return false
}

func sourceOrdinals(ordinals []int, positions []int) []int {
	values := make([]int, 0, len(positions))
	for _, position := range positions {
		values = append(values, ordinals[position])
	}
	return values
}
