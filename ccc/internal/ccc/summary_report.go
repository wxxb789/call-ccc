package ccc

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
