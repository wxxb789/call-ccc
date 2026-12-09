package ccc

import (
	"fmt"
	"strings"
)

// convertSelectedToPiTarget is the Pi route's selection entry: the closed selection is the whole input,
// and the writer lowers its records and units rather than walking a reduced copy of the document.
func convertSelectedToPiTarget(selection closedSelection, in targetConvertInput) (convertedTarget, error) {
	session, err := ConvertSelectedToPiSession(selection, PiTargetOptions{
		CLIVersion:   in.CLIVersion,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:           session.SessionID,
		FileName:     session.FileName,
		Directory:    session.Directory,
		Cwd:          session.Cwd,
		StartedAt:    session.StartedAt,
		Data:         session.Data,
		Carried:      session.Carried,
		Losses:       session.Losses,
		Raw:          session,
		Dispositions: session.Dispositions,
	}, nil
}

// ConvertSelectedToPiSession turns a closed selection into a Pi session: the closure's own records in the
// read's order, the results its units closed, and the per-record table the conversion reports. It writes
// no file; installation is the caller's step.
//
// The tree is the source's own: every record the read surfaced is walked -- the records the selection
// omits register their place and write nothing -- so each delivered entry hangs off the entry of the
// record the source named as its parent, resolved through the records this conversion did write. A
// record the selection omits therefore keeps the place the unflagged writer gives it, and a child never
// falls back to the entry before it on the reduced stream.
func ConvertSelectedToPiSession(selection closedSelection, opts PiTargetOptions) (PiSession, error) {
	return convertSelectedToFamilySession(selection, opts, piFamilyConversion{
		PinVersion: PiFormatVersion,
		ProjectDir: PiProjectDir,
		RouteName:  "Pi",
	})
}

// convertSelectedToFamilySession is the one lowering both family routes run: the route's own family
// conversion decides the records around the conversation, and the shared walk lowers its records.
func convertSelectedToFamilySession(
	selection closedSelection, opts PiTargetOptions, family piFamilyConversion,
) (PiSession, error) {
	conv := selection.binding.snapshot()
	identity, err := newPiSessionIdentity(conv, opts, family)
	if err != nil {
		return PiSession{}, err
	}
	builder := newPiSessionBuilder(conv, identity, opts, family)
	builder.selected = true
	builder.writePreamble()
	if _, _, err := builder.writeClosedSelection(selection, family.RouteName); err != nil {
		return PiSession{}, err
	}
	if builder.idErr != nil {
		return PiSession{}, builder.idErr
	}
	return builder.session(family, conv), nil
}

// leafMembershipRefusal answers the seam's own membership question for one record: a record the read
// established as off the source's own line must not become the entry the target's loader walks from, so
// the resumed session would continue a branch the source's conversation left. The record is named by the
// handle the pass minted for it. A membership the read did not establish is not reconstructed here; the
// target-side reachability check in writeClosedSelection covers what the artifact itself can show.
func leafMembershipRefusal(binding boundSource, handle recordHandle, ordinal, position int) error {
	onLine, known := binding.onSourceLine(handle)
	if !known || onLine {
		return nil
	}
	return fmt.Errorf("%w: the record at ordinal %d (position %d), which the last entry stands for, is "+
		"off the line the read established for the source, so a resumed session would continue a branch "+
		"the source's conversation left", ErrUnrepresentableLeaf, ordinal, position)
}

// writeClosedSelection lowers each record the closure delivered and answers the refusal where the target
// cannot hold a required occurrence truthfully. The read's own document is walked in full -- the omitted
// records are the places their children and relatives resolve against -- while only the closure's records
// produce entries, so the tree is the source's and the selection is the seam's. It answers the record
// handle whose entry was written last, and whether any entry was written at all.
func (b *piSessionBuilder) writeClosedSelection(
	selection closedSelection, route string,
) (recordHandle, bool, error) {
	var lastWritten recordHandle
	wroteAnything := false
	b.countWithheldRecords(selection.withheld)
	b.lossInactiveBranch += selection.inactiveBranch
	b.lossUnpaired += selection.unpaired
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
		return lastWritten, wroteAnything, errBindingGap
	}
	// The selection may omit the beginning of the read; a relation the first written entry then names to
	// a record the read holds but the write did not reach is the source's own order cut at its start.
	b.tree.truncatedPrefix = len(handles) > 0 && decisions[handles[0]].planned == planOmit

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
			return lastWritten, wroteAnything, errBindingGap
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
			return lastWritten, wroteAnything, errBindingGap
		}
		if plannedResults[place.record] == nil {
			plannedResults[place.record] = make(map[int]bool)
		}
		plannedResults[place.record][place.index] = true
	}

	positionOf := make(map[recordHandle]int, len(handles))
	for position, handle := range handles {
		positionOf[handle] = position
	}
	// A closed unit with one side on a compaction boundary and the other outside it cannot cross: the
	// boundary entry holds neither side, so writing the other one alone would split a recorded pair. The
	// check runs before anything is written, so the refusal is the same in both directions.
	for _, unit := range selection.units {
		callRecord, carried := delivered[unit.call.Record]
		if !carried {
			return lastWritten, wroteAnything, errBindingGap
		}
		place, known := carrier[unit.result]
		if !known {
			return lastWritten, wroteAnything, errBindingGap
		}
		resultRecord, carried := delivered[place.record]
		if !carried {
			return lastWritten, wroteAnything, errBindingGap
		}
		if callRecord.message.IsCompactBoundary == resultRecord.message.IsCompactBoundary {
			continue
		}
		return lastWritten, wroteAnything, unrepresentableSelectionRefusal{
			route:   route,
			ordinal: callRecord.message.Ordinal, position: positionOf[unit.call.Record],
			pulledBy: callRecord.pulledBy,
			reason: "the record's closed call/result unit has one side on a compaction boundary, " +
				"which this format's compaction entry cannot carry: writing the other side alone " +
				"would split a recorded pair",
		}
	}

	firstOrdinal := 0
	ordinalOf := make(map[recordHandle]int, len(handles))
	finalEntry := make(map[recordHandle]string, len(handles))
	rows := make([]SelectionDisposition, 0, len(handles))
	for position, handle := range handles {
		bound := bounds[position]
		decision, decided := decisions[handle]
		if !decided {
			return lastWritten, wroteAnything, errBindingGap
		}
		if position == 0 {
			firstOrdinal = decision.ordinal
		}
		ordinalOf[handle] = decision.ordinal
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
			// child resolves against (the unflagged walk registers the same place when it walks it).
			b.tree.startRecord(bound.message.SourceUUID, bound.message.SourceParentUUID)
			b.tree.endRecord()
			row.Disposition = "omitted"
			rows = append(rows, row)
			continue
		}
		row.PulledBy = record.pulledBy

		b.itemPosition = position
		beforeEntries := len(b.entryIDs)
		beforeItems := len(b.items)
		beforeLosses := b.losses()
		coalescedBefore, boundaryCallsBefore := b.lossCoalesced, b.lossCompactionCalls
		boundaryResultsBefore := b.lossCompactionResults
		b.writeMessage(bound.message, &selectionRecordPlan{results: plannedResults[handle]})
		recordItems := b.items[beforeItems:]
		afterLosses := b.losses()
		if len(b.entryIDs) > beforeEntries {
			lastWritten, wroteAnything = handle, true
			finalEntry[handle] = b.entryIDs[len(b.entryIDs)-1].ID
		}

		writtenCalls, writtenResults := countRecordItems(recordItems)
		accountedCalls := writtenCalls + (b.lossCoalesced - coalescedBefore) +
			(b.lossCompactionCalls - boundaryCallsBefore)
		if accountedCalls != len(bound.message.ToolCalls) {
			return lastWritten, wroteAnything, unrepresentableSelectionRefusal{
				route:   route,
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer wrote or counted %d of the record's %d recorded "+
					"call(s), so a recorded invocation has no target record and no counted omission [%s]",
					accountedCalls, len(bound.message.ToolCalls),
					strings.Join(changedLossCategories(beforeLosses, afterLosses), ", ")),
			}
		}
		planned := countPlannedResults(plannedResults[handle])
		accountedResults := writtenResults + (b.lossCompactionResults - boundaryResultsBefore)
		if accountedResults != planned {
			return lastWritten, wroteAnything, unrepresentableSelectionRefusal{
				route:   route,
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer wrote or counted %d of the closure's %d planned "+
					"result(s), so a closed unit did not cross whole [%s]", accountedResults, planned,
					strings.Join(changedLossCategories(beforeLosses, afterLosses), ", ")),
			}
		}
		if len(recordItems) == 0 {
			return lastWritten, wroteAnything, unrepresentableSelectionRefusal{
				route:   route,
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the writer placed no record the conversion can account for it by (" +
					strings.Join(changedLossCategories(beforeLosses, afterLosses), ", ") + "); a " +
					"delivered record must become target history, and this format's evidence for it " +
					"is not a separately plan-checked item",
			}
		}
		row.Disposition = "emitted"
		row.Items = len(recordItems)
		row.Lost = narrowedCategories(beforeLosses, afterLosses)
		rows = append(rows, row)
	}

	if len(b.items) == 0 {
		return lastWritten, wroteAnything, unrepresentableSelectionRefusal{
			route:   route,
			ordinal: firstOrdinal, position: 0, pulledBy: -1,
			reason: fmt.Sprintf("no record the selection delivered has a truthful %s record, so the "+
				"conversion refuses rather than install an empty session", route),
		}
	}
	// The entry written last is where the target's own loader starts walking. Two questions are asked of
	// it, and neither reconstructs the source's membership from the unflagged line walk:
	//
	//   - a record the read established off the source's own line must not be that leaf (the seam's own
	//     answer, when it has one);
	//   - a delivered record whose membership the read did not establish must be on the history the
	//     target's loader will actually read, walked here over the bytes this conversion wrote. The read
	//     surfaced the record and said nothing about its line; leaving it in the file but out of the
	//     resumed history would report it `emitted` while the session continues without it.
	if wroteAnything {
		position := positionOf[lastWritten]
		if err := leafMembershipRefusal(selection.binding, lastWritten, ordinalOf[lastWritten], position); err != nil {
			return lastWritten, wroteAnything, err
		}
	}
	if err := b.selectedReachabilityRefusal(selection, ordinalOf, positionOf, finalEntry); err != nil {
		return lastWritten, wroteAnything, err
	}
	if err := verifyItemsBelongToSelection(selection, b.items); err != nil {
		return lastWritten, wroteAnything, err
	}
	b.dispositions = rows
	return lastWritten, wroteAnything, nil
}

// selectedReachabilityRefusal walks the entries this conversion wrote from the entry written last and
// asks, for every delivered record whose membership on the source's line the read did not establish,
// whether its final entry is on that walk. A record off the walk would be in the file and absent from the
// history the target's own loader rebuilds -- a selected record reported `emitted` that the resumed
// session never continues from. The walk is over this conversion's own bytes (the parent it chained each
// entry to), so it neither re-derives the source's membership nor treats the unflagged line walk as fact.
func (b *piSessionBuilder) selectedReachabilityRefusal(
	selection closedSelection, ordinalOf map[recordHandle]int,
	positionOf map[recordHandle]int, finalEntry map[recordHandle]string,
) error {
	if len(b.entryIDs) == 0 {
		return nil
	}
	parent := make(map[string]*string, len(b.entryIDs))
	for _, entry := range b.entryIDs {
		parent[entry.ID] = entry.Parent
	}
	reachable := make(map[string]bool, len(b.entryIDs))
	for id := b.entryIDs[len(b.entryIDs)-1].ID; id != "" && !reachable[id]; {
		reachable[id] = true
		next, held := parent[id]
		if !held || next == nil {
			break
		}
		id = *next
	}
	for _, handle := range selection.binding.recordHandles() {
		id, delivered := finalEntry[handle]
		if !delivered || reachable[id] {
			continue
		}
		if _, known := selection.binding.onSourceLine(handle); known {
			continue
		}
		return fmt.Errorf("%w: the record at ordinal %d (position %d) stands on no line the read "+
			"established, and the entry this conversion wrote for it is off the walk the target's own "+
			"loader starts at its last entry: the record would be in the file and absent from the resumed "+
			"history, so the selection is refused rather than reported as carried into a session that "+
			"does not continue from it", ErrUnrepresentableLeaf, ordinalOf[handle], positionOf[handle])
	}
	return nil
}
