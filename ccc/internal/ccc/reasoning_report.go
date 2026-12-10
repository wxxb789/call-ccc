package ccc

func reasoningAudit(
	outcome reasoningOutcome, settings reasoningSettings, native bool,
) (ReasoningReport, []Loss) {
	totals := ReasoningTotals{
		RecordsInspected: outcome.carriedCount,
		TracesFound:      len(outcome.traces),
	}
	for _, trace := range outcome.traces {
		totals.OriginalBytes += trace.OriginalBytes
		totals.OutputBytes += trace.OutputBytes
		switch trace.Action {
		case ReasoningActionDropped:
			totals.TracesDropped++
		case ReasoningActionPreserved:
			totals.TracesPreserved++
		case ReasoningActionExcerpted:
			totals.TracesExcerpted++
		case ReasoningActionNoted:
			totals.TracesNoted++
		case ReasoningActionUnchanged:
			totals.TracesUnchanged++
		default:
			totals.TracesSkipped++
		}
		if trace.RecordOmitted {
			totals.ReasoningOnlyOmitted++
		}
	}
	traces := outcome.traces
	if traces == nil {
		traces = []ReasoningTraceAudit{}
	}
	report := ReasoningReport{
		Mode:                  settings.mode,
		MaxBytes:              settings.maxBytes,
		TargetNativeReasoning: native,
		EligibleRegions:       emptyIfNil(spellOrdinalRuns(outcome.eligible)),
		PreservedRegions:      compactionClass(outcome.preserved),
		AffectedOrdinals:      emptyIfNil(spellOrdinalRuns(outcome.affected)),
		Traces:                traces,
		Totals:                totals,
		Detail:                reasoningDetail(totals),
	}
	if len(outcome.notApplicable) > 0 {
		class := compactionClass(outcome.notApplicable)
		report.NotApplicable = &class
	}
	return report, reasoningLosses(outcome.traces, totals)
}

func reasoningDetail(totals ReasoningTotals) string {
	if totals.TracesFound == 0 {
		return "no carried record holds a readable persisted reasoning trace; the inherited reader " +
			"surfaces no text for encrypted or signature-only traces, so the conversion proceeds with " +
			"the ordinary identity lowering"
	}
	if !totals.modified() {
		return "no persisted reasoning trace was modified; eligible traces were preserved verbatim, " +
			"protected, or already within --reasoning-max-bytes, and the conversion lowers them unchanged"
	}
	return ""
}

func (totals ReasoningTotals) modified() bool {
	return totals.TracesDropped > 0 || totals.TracesExcerpted > 0 || totals.TracesNoted > 0
}

func reasoningLosses(traces []ReasoningTraceAudit, totals ReasoningTotals) []Loss {
	var rows []Loss
	if totals.TracesDropped > 0 {
		rows = append(rows, Loss{
			Category: reasoningLossDropped, Disposition: DispositionOmitted,
			Count: totals.TracesDropped,
			Detail: "these persisted reasoning traces were cleared before lowering, so the target holds " +
				"no reasoning block or dialogue note for them; each is audited by ordinal in " +
				"conversion.reasoning",
		})
	}
	// The goal's own count: a trace bounded by --reasoning excerpt, and one truncated under
	// --reasoning note --reasoning-max-bytes, are the same narrowing.
	bounded := totals.TracesExcerpted
	for _, trace := range traces {
		if trace.Action == ReasoningActionNoted && trace.Truncated {
			bounded++
		}
	}
	if bounded > 0 {
		rows = append(rows, Loss{
			Category: reasoningLossExcerpt, Disposition: DispositionNarrowed,
			Count: bounded,
			Detail: "these persisted reasoning traces are deterministic excerpts within " +
				"--reasoning-max-bytes (an excerpt, or a note body bounded by the same budget), not the " +
				"source's own bytes; each is audited by ordinal with its truncated flag",
		})
	}
	if totals.TracesNoted > 0 {
		rows = append(rows, Loss{
			Category: reasoningLossDemoted, Disposition: DispositionCarriedWithCaveat,
			Count: totals.TracesNoted,
			Detail: "these persisted reasoning traces were moved into visible assistant dialogue inside " +
				"[ccc:reasoning mode=note …] envelopes; the text is historical reasoning carried as " +
				"ordinary dialogue, never as native target reasoning",
		})
	}
	return rows
}
