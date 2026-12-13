package ccc

import (
	"errors"
	"fmt"
	"strings"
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
