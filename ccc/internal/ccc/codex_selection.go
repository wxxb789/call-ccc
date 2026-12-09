package ccc

import (
	"fmt"
	"strings"
)

// convertSelectedToCodexTarget is the Codex route's selection entry: the closed selection is the whole
// input, and the writer lowers its records and units rather than walking a second copy of the document.
func convertSelectedToCodexTarget(selection closedSelection, in targetConvertInput) (convertedTarget, error) {
	rollout, err := ConvertSelectedToCodexRollout(selection, CodexTargetOptions{
		CLIVersion:   in.CLIVersion,
		Provider:     in.Provider,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
		FallbackCwd:  in.FallbackCwd,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:           rollout.SessionID,
		FileName:     rollout.FileName,
		Directory:    rollout.Directory,
		Cwd:          rollout.Cwd,
		StartedAt:    rollout.StartedAt,
		Data:         rollout.Data,
		Carried:      rollout.Carried,
		Losses:       rollout.Losses,
		Raw:          rollout,
		Dispositions: rollout.Dispositions,
	}, nil
}

// ConvertSelectedToCodexRollout turns a closed selection into a Codex rollout: one envelope per written
// occurrence, the closure's own pairing, and the per-record table the conversion reports. It writes no
// file; installation is the caller's step.
func ConvertSelectedToCodexRollout(selection closedSelection, opts CodexTargetOptions) (CodexRollout, error) {
	conv := selection.binding.snapshot()
	builder, startedAt, err := newCodexRolloutBuilder(conv, opts)
	if err != nil {
		return CodexRollout{}, err
	}
	builder.sessionMeta(startedAt)
	if err := builder.writeClosedSelection(selection, conv); err != nil {
		return CodexRollout{}, err
	}
	rollout := builder.rollout(startedAt)
	rollout.Dispositions = builder.dispositions
	return rollout, nil
}

// writeClosedSelection lowers each record the closure delivered and answers the refusal where the target
// cannot hold a required occurrence truthfully. It is the stateless homomorphism the increment asks for:
// the input is the selection's own closed records and units, the output is the target's records, and the
// only state read is the binding the selection carries.
func (b *codexRolloutBuilder) writeClosedSelection(selection closedSelection, conv Conversation) error {
	b.countWithheldRecords(selection.withheld)
	b.lossInactiveBranch += selection.inactiveBranch
	b.lossUnresolvedParents += selection.unresolvedParents
	b.lossUnpairedResults += selection.unpaired
	delivered := make(map[recordHandle]closedRecord, len(selection.records))
	for _, record := range selection.records {
		delivered[record.id] = record
	}

	// Every carried result is one of the closure's units. The walk needs the record that holds it and the
	// result's own index on that record, because the writer reaches a result only through its carrier.
	carrier := make(map[resultHandle]struct {
		record recordHandle
		index  int
	}, len(selection.units))
	plannedResults := make(map[recordHandle]map[int]bool, len(selection.units))
	handles := selection.binding.recordHandles()
	for _, handle := range handles {
		bound, held := selection.binding.record(handle)
		if !held {
			return errBindingGap
		}
		for index, result := range bound.results {
			carrier[result] = struct {
				record recordHandle
				index  int
			}{record: handle, index: index}
		}
	}
	for _, unit := range selection.units {
		place, ok := carrier[unit.result]
		if !ok {
			return errBindingGap
		}
		if plannedResults[place.record] == nil {
			plannedResults[place.record] = make(map[int]bool)
		}
		plannedResults[place.record][place.index] = true
	}

	records := make([]selectionDecision, 0, len(conv.Messages))
	for _, decision := range selection.decisions {
		if decision.kind == occurrenceRecord {
			records = append(records, decision)
		}
	}
	if len(records) != len(conv.Messages) {
		return errBindingGap
	}

	rows := make([]SelectionDisposition, 0, len(records))
	for position, decision := range records {
		row := SelectionDisposition{
			Position:    position,
			Ordinal:     decision.ordinal,
			Requirement: requirementName(decision.required),
			Planned:     planName(decision.planned),
			PulledBy:    -1,
		}
		record, carried := delivered[decision.record]
		if !carried {
			row.Disposition = "omitted"
			rows = append(rows, row)
			continue
		}
		row.PulledBy = record.pulledBy
		if onLine, known := selection.binding.onSourceLine(decision.record); known && !onLine {
			return unrepresentableSelectionRefusal{
				route:   "Codex",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the read established that the selection's own line leaves the record inactive, " +
					"and a linear rollout carrying it would revive an abandoned branch as active history",
			}
		}

		b.recordPosition = position
		b.messageIndex = position
		b.selectionOmission = ""
		b.selectionDroppedText = false
		before := len(b.items)
		beforeLosses := b.losses()
		b.writeMessage(record.message, &selectionRecordPlan{results: plannedResults[decision.record]})
		afterLosses := b.losses()
		recordItems := b.items[before:]
		if b.selectionOmission != "" {
			return unrepresentableSelectionRefusal{
				route:   "Codex",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: b.selectionOmission,
			}
		}
		if b.selectionDroppedText {
			return unrepresentableSelectionRefusal{
				route:   "Codex",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the target has no truthful record for the record's own text; the text is " +
					"system/other-role, unestablished, non-dialogue or whitespace-only evidence that the " +
					"Codex format cannot carry",
			}
		}
		calls, results := countRecordItems(recordItems)
		if calls != len(record.message.ToolCalls) {
			return unrepresentableSelectionRefusal{
				route:   "Codex",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer emitted %d of the record's %d recorded call(s)",
					calls, len(record.message.ToolCalls)),
			}
		}
		if planned := countPlannedResults(plannedResults[decision.record]); results != planned {
			return unrepresentableSelectionRefusal{
				route:   "Codex",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer emitted %d of the closure's %d planned result(s)",
					results, planned),
			}
		}
		if len(recordItems) == 0 {
			return unrepresentableSelectionRefusal{
				route:   "Codex",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the writer emitted no record for it (" +
					strings.Join(changedLossCategories(beforeLosses, afterLosses), ", ") + ")",
			}
		}
		row.Disposition = "emitted"
		row.Items = len(recordItems)
		row.Lost = narrowedCategories(beforeLosses, afterLosses)
		rows = append(rows, row)
	}

	if len(b.items) == 0 {
		return unrepresentableSelectionRefusal{
			route:   "Codex",
			ordinal: records[0].ordinal, position: 0, pulledBy: -1,
			reason: "no record the selection delivered has a truthful Codex record, so the conversion " +
				"refuses rather than install an empty session",
		}
	}
	if err := verifyItemsBelongToSelection(selection, b.items); err != nil {
		return err
	}
	b.dispositions = rows
	return nil
}
