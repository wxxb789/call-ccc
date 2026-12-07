package ccc

import (
	"fmt"
	"strings"
)

// convertSelectedToClaudeTarget is the Claude Code route's selection entry: the closed selection is the
// whole input, and the writer lowers its records and units rather than walking a second copy of the
// document.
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

// ConvertSelectedToClaudeTranscript turns a closed selection into a Claude Code transcript: the closure's
// own records in the read's order, the results its units closed, and the per-record table the conversion
// reports. It writes no file; installation is the caller's step.
//
// The read's whole record stream is walked -- the records the selection omits register their place and
// write nothing -- so each delivered entry hangs off the entry of the record the source named as its
// parent, resolved through the records this conversion did write. A record the read established off the
// source's own line is omitted and counted rather than chained onto the place its raw relation resolves to:
// that place may be a compaction boundary's synthesized summary record, and writing the abandoned branch
// under it would present the branch as post-compaction history.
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

// writeClosedSelection lowers each record the closure delivered and answers the refusal where the target
// cannot hold a required occurrence truthfully. The read's own document is walked in full -- the omitted
// records are the places their children and relatives resolve against -- while only the closure's records
// produce entries.
func (b *claudeTranscriptBuilder) writeClosedSelection(
	selection closedSelection,
) ([]SelectionDisposition, error) {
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
	// The selection may omit the beginning of the read; a relation the first written entry then names to
	// a record the read holds but the write did not reach is the source's own order cut at its start.
	// The first delivered record the read places off-line is omitted here too, so it is also a prefix the
	// written stream starts after: its child's relation is not an invented one.
	b.tree.truncatedPrefix = len(handles) > 0 &&
		(decisions[handles[0]].planned == planOmit || offLine[handles[0]])

	// Every carried result is one of the closure's units. The walk needs the record that holds it and the
	// result's own index on that record, because the writer reaches a result only through its carrier.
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
	// A closed unit whose two sides fall on opposite sides of the read's own line cannot cross: the
	// on-line side cannot be written without its recorded counterpart, and writing the off-line side
	// would revive the branch the source's conversation left. Refuse the whole selection by name rather
	// than publish half a pair or a branch.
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
			// An omitted record writes nothing, and its place in the source's tree is what a delivered
			// child resolves against.
			b.tree.startRecord(bound.message.SourceUUID, bound.message.SourceParentUUID)
			b.tree.endRecord()
			row.Disposition = "omitted"
			rows = append(rows, row)
			continue
		}
		row.PulledBy = record.pulledBy
		if offLine[handle] {
			// The read established this record off its own selected line. The route's answer is the
			// omission the source-direction increment names: the record keeps no entry and no parent
			// edge, so a branch that forked inside the window cannot be re-parented onto a synthesized
			// boundary node.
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

// lineSide spells one membership answer for a refusal's sentence.
func lineSide(off bool) string {
	if off {
		return "off"
	}
	return "on"
}
