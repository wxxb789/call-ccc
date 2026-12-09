package ccc

import (
	"fmt"
	"strings"
)

func convertSelectedToClaudeTarget(selection closedSelection, in targetConvertInput) (convertedTarget, error) {
	transcript, err := ConvertSelectedToClaudeTranscript(selection, ClaudeTargetOptions{
		CLIVersion:   in.CLIVersion,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:           transcript.SessionID,
		FileName:     transcript.FileName,
		Directory:    transcript.Directory,
		Cwd:          transcript.Cwd,
		StartedAt:    transcript.StartedAt,
		Data:         transcript.Data,
		Carried:      transcript.Carried,
		Losses:       transcript.Losses,
		Raw:          transcript,
		Dispositions: transcript.Dispositions,
	}, nil
}

// ConvertSelectedToClaudeTranscript turns a closed selection into a Claude Code transcript. It writes no
// file; installation is the caller's step. Omitted records keep their place for their children, and a
// record the read establishes off the source's line is omitted and counted rather than chained under a
// compaction boundary's synthesized summary.
func ConvertSelectedToClaudeTranscript(
	selection closedSelection, opts ClaudeTargetOptions,
) (ClaudeTranscript, error) {
	conv := selection.binding.snapshot()
	builder, identity, err := newClaudeTranscriptBuilder(conv, opts)
	if err != nil {
		return ClaudeTranscript{}, err
	}
	builder.selected = true
	dispositions, err := builder.writeClosedSelection(selection)
	if err != nil {
		return ClaudeTranscript{}, err
	}
	transcript, err := builder.transcript(identity)
	if err != nil {
		return ClaudeTranscript{}, err
	}
	transcript.Dispositions = dispositions
	return transcript, nil
}

func (b *claudeTranscriptBuilder) writeClosedSelection(
	selection closedSelection,
) ([]SelectionDisposition, error) {
	b.countWithheldRecords(selection.withheld)
	b.lossInactiveBranch += selection.inactiveBranch
	b.lossUnpairedResults += selection.unpaired
	delivered := make(map[recordHandle]closedRecord, len(selection.records))
	for _, record := range selection.records {
		delivered[record.id] = record
	}
	handles := selection.binding.recordHandles()
	decisions := make(map[recordHandle]selectionDecision, len(handles))
	for _, decision := range selection.decisions {
		if decision.kind == occurrenceRecord {
			decisions[decision.record] = decision
		}
	}
	if len(decisions) != len(handles) {
		return nil, errBindingGap
	}
	positionOf := make(map[recordHandle]int, len(handles))
	offLine := make(map[recordHandle]bool, len(handles))
	for position, handle := range handles {
		positionOf[handle] = position
		if onLine, known := selection.binding.onSourceLine(handle); known && !onLine {
			offLine[handle] = true
		}
	}
	// A first record omitted by plan or by off-line membership is the stream's prefix: its child's
	// relation is the source's own cut, not an invented parent.
	b.tree.truncatedPrefix = len(handles) > 0 &&
		(decisions[handles[0]].planned == planOmit || offLine[handles[0]])

	carrier := make(map[resultHandle]struct {
		record recordHandle
		index  int
	}, len(selection.units))
	plannedResults := make(map[recordHandle]map[int]bool, len(selection.units))
	bounds := make([]boundRecord, len(handles))
	for position, handle := range handles {
		bound, held := selection.binding.record(handle)
		if !held {
			return nil, errBindingGap
		}
		bounds[position] = bound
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
			return nil, errBindingGap
		}
		if plannedResults[place.record] == nil {
			plannedResults[place.record] = make(map[int]bool)
		}
		plannedResults[place.record][place.index] = true
	}
	// One side on the line, the other off: either writes half a pair or revives the abandoned branch.
	for _, unit := range selection.units {
		place, known := carrier[unit.result]
		if !known {
			return nil, errBindingGap
		}
		callRecord, carried := delivered[unit.call.Record]
		if !carried {
			return nil, errBindingGap
		}
		resultRecord, carried := delivered[place.record]
		if !carried {
			return nil, errBindingGap
		}
		if offLine[unit.call.Record] == offLine[place.record] {
			continue
		}
		return nil, unrepresentableSelectionRefusal{
			route:   "Claude Code",
			ordinal: callRecord.message.Ordinal, position: positionOf[unit.call.Record],
			pulledBy: callRecord.pulledBy,
			reason: fmt.Sprintf("the closed call/result unit is split by the read's own line: the call's "+
				"record is %s the line and the result's record at ordinal %d is %s it, so neither side "+
				"can cross truthfully -- writing the on-line side would publish half a recorded pair, "+
				"and writing the off-line side would revive the branch the source's conversation left",
				lineSide(offLine[unit.call.Record]), resultRecord.message.Ordinal,
				lineSide(offLine[place.record])),
		}
	}

	rows := make([]SelectionDisposition, 0, len(handles))
	for position, handle := range handles {
		bound := bounds[position]
		decision, decided := decisions[handle]
		if !decided {
			return nil, errBindingGap
		}
		row := SelectionDisposition{
			Position:    position,
			Ordinal:     decision.ordinal,
			Requirement: requirementName(decision.required),
			Planned:     planName(decision.planned),
			PulledBy:    -1,
		}
		record, carried := delivered[handle]
		if !carried {
			b.tree.startRecord(bound.message.SourceUUID, bound.message.SourceParentUUID)
			b.tree.endRecord()
			row.Disposition = "omitted"
			rows = append(rows, row)
			continue
		}
		row.PulledBy = record.pulledBy
		if offLine[handle] {
			// Keep its place for children, write nothing: no branch may be re-parented onto a
			// synthesized boundary node.
			b.tree.startRecord(bound.message.SourceUUID, bound.message.SourceParentUUID)
			b.tree.endRecord()
			b.lossInactiveBranch++
			row.Planned = planName(planOmit)
			row.Disposition = "omitted"
			row.Lost = []string{"inactive_branch_records"}
			rows = append(rows, row)
			continue
		}

		b.messageIndex = position
		b.selectionDroppedText = false
		beforeItems := len(b.items)
		beforeLosses := b.losses()
		coalescedBefore := b.lossCoalescedProjections
		b.writeMessage(bound.message, &selectionRecordPlan{results: plannedResults[handle]})
		recordItems := b.items[beforeItems:]
		for index := range recordItems {
			recordItems[index].SourcePosition = position
		}
		if b.selectionDroppedText {
			return nil, unrepresentableSelectionRefusal{
				route:   "Claude Code",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the target has no truthful record for the record's own text; the text is " +
					"system/other-role, unestablished, non-dialogue or whitespace-only evidence that this " +
					"transcript cannot carry",
			}
		}
		writtenCalls, writtenResults := countRecordItems(recordItems)
		accountedCalls := writtenCalls + (b.lossCoalescedProjections - coalescedBefore)
		if accountedCalls != len(bound.message.ToolCalls) {
			return nil, unrepresentableSelectionRefusal{
				route:   "Claude Code",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer wrote or counted %d of the record's %d recorded "+
					"call(s), so a recorded invocation has no target record and no counted omission [%s]",
					accountedCalls, len(bound.message.ToolCalls),
					strings.Join(changedLossCategories(beforeLosses, b.losses()), ", ")),
			}
		}
		if planned := countPlannedResults(plannedResults[handle]); writtenResults != planned {
			return nil, unrepresentableSelectionRefusal{
				route:   "Claude Code",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer wrote %d of the closure's %d planned result(s), so a "+
					"closed unit did not cross whole [%s]", writtenResults, planned,
					strings.Join(changedLossCategories(beforeLosses, b.losses()), ", ")),
			}
		}
		if len(recordItems) == 0 {
			return nil, unrepresentableSelectionRefusal{
				route:   "Claude Code",
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the writer placed no record the conversion can account for it by (" +
					strings.Join(changedLossCategories(beforeLosses, b.losses()), ", ") + "); a " +
					"delivered record must become target history, and this format's evidence for it is " +
					"not a separately plan-checked item",
			}
		}
		row.Disposition = "emitted"
		row.Items = len(recordItems)
		row.Lost = narrowedCategories(beforeLosses, b.losses())
		rows = append(rows, row)
	}

	if len(b.items) == 0 {
		ordinal := 0
		firstDelivered := -1
		for position, handle := range handles {
			if _, carried := delivered[handle]; carried {
				firstDelivered = position
				break
			}
		}
		switch {
		case firstDelivered >= 0:
			ordinal = decisions[handles[firstDelivered]].ordinal
		case len(handles) > 0:
			ordinal = decisions[handles[0]].ordinal
		}
		return nil, unrepresentableSelectionRefusal{
			route:   "Claude Code",
			ordinal: ordinal, position: max(firstDelivered, 0), pulledBy: -1,
			reason: "no record the selection delivered has a truthful Claude Code record, so the " +
				"conversion refuses rather than install an empty session",
		}
	}
	if err := verifyItemsBelongToSelection(selection, b.items); err != nil {
		return nil, err
	}
	return rows, nil
}

func lineSide(off bool) string {
	if off {
		return "off"
	}
	return "on"
}
