package ccc

import (
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// convertSelectedToOpenCodeTarget is the OpenCode route's selection entry: the closed selection is the
// whole input, and the writer lowers its records and units into the harness's import document rather
// than walking a reduced copy of the document.
func convertSelectedToOpenCodeTarget(selection closedSelection, in targetConvertInput) (convertedTarget, error) {
	session, err := ConvertSelectedToOpenCodeSession(selection, OpenCodeTargetOptions{
		CLIVersion:     in.CLIVersion,
		Provider:       in.Provider,
		Model:          in.Model,
		ModelVariant:   in.ModelVariant,
		Agent:          in.Agent,
		ProviderDetail: in.ProviderDetail,
		Now:            in.Now,
		MaxToolNames:   in.MaxToolNames,
	})
	if err != nil {
		return convertedTarget{}, err
	}
	return convertedTarget{
		ID:           session.SessionID,
		Cwd:          session.Cwd,
		StartedAt:    session.StartedAt,
		Data:         session.Data,
		Carried:      session.Carried,
		Losses:       session.Losses,
		Raw:          session,
		Dispositions: session.Dispositions,
	}, nil
}

// ConvertSelectedToOpenCodeSession turns a closed selection into the harness's own import document. It
// writes no file; installation is the caller's step, which hands the document to the harness's own
// importer.
//
// The document is flat, so the selection is lowered record by record in the read's own order: only the
// closure's records write messages, and an omitted record writes nothing and keeps its disposition row.
// A call and its result cross together because the harness's tool part holds both in one member: the
// part is the call's single outcome slot, so a closed unit whose recorded result the importer cannot
// hold truthfully refuses the whole selection rather than publishing the call under an invented state.
func ConvertSelectedToOpenCodeSession(
	selection closedSelection, opts OpenCodeTargetOptions,
) (OpenCodeSession, error) {
	snapshot := selection.binding.snapshot()
	cwd := snapshot.Source.Cwd
	if strings.TrimSpace(cwd) == "" {
		return OpenCodeSession{}, fmt.Errorf("%w: the OpenCode importer records the session's working "+
			"directory and refuses a session whose directory is unknown", ErrNoTargetCwd)
	}
	sessionID := strings.TrimSpace(opts.SessionID)
	if sessionID == "" {
		id, err := openCodeFreshID(openCodeSessionIDPrefix)
		if err != nil {
			return OpenCodeSession{}, err
		}
		sessionID = id
	}
	converter := newOpenCodeConverter(snapshot, opts, sessionID, cwd)
	converter.selected = true
	if err := converter.convertSelected(selection); err != nil {
		return OpenCodeSession{}, err
	}
	return converter.session()
}

// openCodeSelectionCarrier names the record and own index of one carried result, because this writer
// reaches a result only through the record that holds it.
type openCodeSelectionCarrier struct {
	record recordHandle
	index  int
}

// convertSelected is the selected walk: the read's whole record stream is walked so every surfaced
// record keeps a disposition row, while only the closure's records write messages.
func (c *openCodeConverter) convertSelected(selection closedSelection) error {
	c.countWithheldRecords(selection.withheld)
	c.lossInactiveBranch += selection.inactiveBranch
	c.lossUnresolvedParent += selection.unresolvedParents
	c.lossUnpairedResults += selection.unpaired
	handles := selection.binding.recordHandles()
	if len(handles) != len(c.conv.Messages) || len(handles) != len(c.plan) {
		return errBindingGap
	}
	decisions := make(map[recordHandle]selectionDecision, len(handles))
	for _, decision := range selection.decisions {
		if decision.kind == occurrenceRecord {
			decisions[decision.record] = decision
		}
	}
	if len(decisions) != len(handles) {
		return errBindingGap
	}
	delivered := make(map[recordHandle]closedRecord, len(selection.records))
	for _, record := range selection.records {
		delivered[record.id] = record
	}
	plannedResults, err := c.planSelectedEvidence(selection, handles, delivered, decisions)
	if err != nil {
		return err
	}
	positions := make(map[recordHandle]int, len(handles))
	for position, handle := range handles {
		positions[handle] = position
	}

	rows := make([]SelectionDisposition, 0, len(handles))
	firstOrdinal := 0
	for position, handle := range handles {
		decision, decided := decisions[handle]
		if !decided {
			return errBindingGap
		}
		if position == 0 {
			firstOrdinal = decision.ordinal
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
			row.Disposition = "omitted"
			rows = append(rows, row)
			continue
		}
		row.PulledBy = record.pulledBy
		if err := openCodeSelectedMembershipRefusal(selection.binding, handle, decision.ordinal, position); err != nil {
			return err
		}
		bound, held := selection.binding.record(handle)
		if !held {
			return errBindingGap
		}
		c.itemPosition = position
		beforeItems := len(c.items)
		beforeLosses := c.losses()
		coalescedBefore, boundaryCallsBefore := c.lossCoalesced, c.lossCompactionCalls
		unpairedCallsBefore, emptyResultsBefore := c.lossUnpairedCalls, c.lossEmptyResults
		whitespaceResultsBefore, statusesBefore := c.lossWhitespaceRes, c.lossStatuses
		c.plannedResultsOnRecord = len(plannedResults[handle])
		writeErr := c.writeMessage(bound.message,
			distinctOpenCodePlan(c.plan[position].calls, &c.lossCoalesced))
		c.plannedResultsOnRecord = 0
		if writeErr != nil {
			return writeErr
		}
		recordItems := c.items[beforeItems:]
		afterLosses := c.losses()

		writtenCalls := 0
		for _, item := range recordItems {
			if item.Kind == ItemToolCall && item.SourcePosition == position {
				writtenCalls++
			}
		}
		accountedCalls := writtenCalls +
			(c.lossCoalesced - coalescedBefore) +
			(c.lossCompactionCalls - boundaryCallsBefore) +
			(c.lossUnpairedCalls - unpairedCallsBefore) +
			(c.lossEmptyResults - emptyResultsBefore) +
			(c.lossWhitespaceRes - whitespaceResultsBefore) +
			(c.lossStatuses - statusesBefore)
		if accountedCalls != len(bound.message.ToolCalls) {
			return c.selectionRefusal(decision, position, record.pulledBy, fmt.Sprintf(
				"the writer wrote or counted %d of the record's %d recorded call(s), so a recorded "+
					"invocation has no target part and no counted omission [%s]",
				accountedCalls, len(bound.message.ToolCalls),
				strings.Join(changedLossCategories(beforeLosses, afterLosses), ", ")))
		}
		row.Disposition = "emitted"
		row.Lost = narrowedCategories(beforeLosses, afterLosses)
		rows = append(rows, row)
	}
	// Every closed unit must have crossed: inside its call's part, or -- where the call's own record is a
	// compaction boundary -- counted by that message's evidence category. A unit neither written nor so
	// counted would leave a recorded result with no target evidence and no disclosed omission.
	for _, unit := range selection.units {
		if c.writtenUnitResults[unit.result] {
			continue
		}
		callRecord, carried := delivered[unit.call.Record]
		if !carried {
			return errBindingGap
		}
		if callRecord.message.IsCompactBoundary {
			continue
		}
		return c.selectionRefusal(decisions[callRecord.id], positions[callRecord.id],
			callRecord.pulledBy, "the harness's tool part holds one outcome slot per call, and the "+
				"writer wrote no part for the closure's recorded result: a result the target cannot "+
				"hold leaves its call with no outcome this build may state, so the closed unit cannot "+
				"cross whole")
	}
	// The item table is the plan check's own evidence, grouped by the source record each item belongs to.
	// A tool part lives inside the call's message, so a result read on a later record is attributed to that
	// later record: the part's two occurrences may stand on two records, and both rows are accounted.
	itemCounts := make(map[int]int, len(c.items))
	for _, item := range c.items {
		itemCounts[item.SourcePosition]++
	}
	for index := range rows {
		row := &rows[index]
		row.Items = itemCounts[row.Position]
		decision := decisions[handles[row.Position]]
		switch {
		case row.Planned == "emit" && row.Items == 0:
			return c.selectionRefusal(decision, row.Position, row.PulledBy,
				"the writer placed no message or item this conversion can account for the record by; a "+
					"delivered record must become target history, and a selected record with no truthful "+
					"evidence here refuses rather than vanish")
		case row.Planned == "omit" && row.Items != 0:
			return c.selectionRefusal(decision, row.Position, row.PulledBy,
				"the writer placed target evidence for a record the selection's plan omitted")
		}
	}
	if len(c.items) == 0 {
		return unrepresentableSelectionRefusal{
			route: "OpenCode", ordinal: firstOrdinal, position: 0, pulledBy: -1,
			reason: "no record the selection delivered has a truthful OpenCode message, so the " +
				"conversion refuses rather than install an empty session",
		}
	}
	if err := verifyItemsBelongToSelectionWithDialogue(selection, c.items,
		openCodeSelectedRecordDialogue); err != nil {
		return err
	}
	c.dispositions = rows
	return nil
}

// openCodeSelectedMembershipRefusal answers the seam's own membership question for one record: this
// target keeps one flat conversation with no parent relation to hang a branch on, so a record the read
// established off the source's line would become part of the history a resumed turn reads if it were
// written. A membership the read did not establish is not reconstructed here.
func openCodeSelectedMembershipRefusal(
	binding boundSource, handle recordHandle, ordinal, position int,
) error {
	onLine, known := binding.onSourceLine(handle)
	if !known || onLine {
		return nil
	}
	return fmt.Errorf("%w: the record at ordinal %d (position %d) is off the line the read established "+
		"for the source, and this target keeps one flat conversation: an OpenCode message written for it "+
		"would be part of the history a resumed turn reads, so the whole selection is refused",
		ErrUnrepresentableLeaf, ordinal, position)
}

// planSelectedEvidence builds the tool-evidence plan from the closure's units alone: a part is planned
// only where the selection closed a call with its recorded result, so a result the selection left behind
// can never become the outcome of a call that travelled. Calls the source itself left undischarged are
// planned without an outcome: the writer leaves them out and counts them, because the importer accepts no
// state for a call that has not finished.
func (c *openCodeConverter) planSelectedEvidence(
	selection closedSelection, handles []recordHandle, delivered map[recordHandle]closedRecord,
	decisions map[recordHandle]selectionDecision,
) (map[recordHandle][]resultHandle, error) {
	carrier := make(map[resultHandle]openCodeSelectionCarrier, len(selection.units))
	records := make(map[recordHandle]boundRecord, len(handles))
	positions := make(map[recordHandle]int, len(handles))
	for position, handle := range handles {
		bound, held := selection.binding.record(handle)
		if !held {
			return nil, errBindingGap
		}
		records[handle] = bound
		positions[handle] = position
		for index, result := range bound.results {
			carrier[result] = openCodeSelectionCarrier{record: handle, index: index}
		}
	}
	unitByCall := make(map[callOccurrence]closedUnit, len(selection.units))
	plannedResults := make(map[recordHandle][]resultHandle, len(selection.units))
	for _, unit := range selection.units {
		place, known := carrier[unit.result]
		if !known {
			return nil, errBindingGap
		}
		resultRecord, carried := delivered[place.record]
		if !carried {
			return nil, errBindingGap
		}
		callRecord, carried := delivered[unit.call.Record]
		if !carried {
			return nil, errBindingGap
		}
		refuse := func(reason string) error {
			return c.selectionRefusal(decisions[resultRecord.id], positions[resultRecord.id],
				resultRecord.pulledBy, reason)
		}
		callName := records[unit.call.Record].message.ToolCalls[unit.call.Call].ToolUseID
		callOrdinal := decisions[callRecord.id].ordinal
		if callRecord.message.IsCompactBoundary != resultRecord.message.IsCompactBoundary {
			return nil, refuse(fmt.Sprintf("the record's closed call/result unit has one side on a "+
				"compaction boundary (call ordinal %d of %q, result ordinal %d), which this format's "+
				"compaction message cannot carry: writing the other side alone would split a recorded "+
				"pair", callOrdinal, callName, decisions[resultRecord.id].ordinal))
		}
		if callRecord.message.IsCompactBoundary {
			// Both sides sit on a boundary, and the boundary message carries the summary and no tool part:
			// nothing is written, the message's own evidence category counts the call and its result, and
			// no outcome state is stated -- so the single-slot and writability rules below, which keep a
			// written part truthful, do not apply to this unit.
			plannedResults[place.record] = append(plannedResults[place.record], unit.result)
			continue
		}
		if _, repeated := unitByCall[unit.call]; repeated {
			return nil, refuse(fmt.Sprintf("the read recorded more than one result for call %q "+
				"(ordinal %d), and the harness's tool part holds one outcome slot per call: the "+
				"recorded results cannot all cross whole, so no one of them may be published as the "+
				"call's outcome [repeated_tool_results]", callName, callOrdinal))
		}
		facts, held := selection.binding.result(unit.result)
		if !held {
			return nil, errBindingGap
		}
		result := records[place.record].message.ToolResults[place.index]
		text, _ := resultText(result)
		switch {
		case !facts.Stated:
			return nil, refuse(fmt.Sprintf("the read holds no recorded status word for the result of "+
				"call %q (ordinal %d), and the importer's tool state must state an outcome: none is "+
				"invented for the recorded result", callName, callOrdinal))
		case !openCodeResultStatesAnOutcome(facts.Status):
			return nil, refuse(fmt.Sprintf("the read holds only a progress event (%q) for the result "+
				"of call %q (ordinal %d), not an outcome the importer may state "+
				"[nonterminal_tool_events]", facts.Status, callName, callOrdinal))
		case !openCodeResultStatesRepresentableOutcome(facts.Status):
			return nil, refuse(fmt.Sprintf("the recorded status word %q for call %q (ordinal %d) has "+
				"no state this importer may state truthfully [tool_result_statuses]",
				facts.Status, callName, callOrdinal))
		case strings.TrimSpace(text) == "":
			category := "empty_tool_results"
			if text != "" {
				category = "whitespace_only_tool_results"
			}
			return nil, refuse(fmt.Sprintf("the importer refuses a completed tool state whose content "+
				"holds no text, and the recorded result of call %q (ordinal %d) holds none this build "+
				"may write [%s]", callName, callOrdinal, category))
		}
		unitByCall[unit.call] = unit
		plannedResults[place.record] = append(plannedResults[place.record], unit.result)
	}

	c.reserveRecordedCallIDs()
	for position, handle := range handles {
		if _, carried := delivered[handle]; !carried {
			continue
		}
		bound := records[handle]
		for callIndex, call := range bound.message.ToolCalls {
			id := strings.TrimSpace(call.ToolUseID)
			madeID := false
			if id == "" {
				id = c.freshCallID(position, callIndex)
				madeID = true
			}
			entry := &openCodeCall{
				ID:          id,
				Name:        normalizedCallName(call),
				Source:      call,
				At:          bound.message.Timestamp,
				generatedID: madeID,
			}
			if unit, closed := unitByCall[callOccurrence{Record: handle, Call: callIndex}]; closed {
				place := carrier[unit.result]
				result := records[place.record].message.ToolResults[place.index]
				entry.ResultPosition = positions[place.record]
				entry.ResultHandle = unit.result
				entry.Result = &result
				// The part's own completion instant is the result's record where the read holds one;
				// the containing record's instant is the fallback the report counts, never presented as
				// the recorded one.
				entry.ResultAt = records[place.record].message.Timestamp
				if !result.Timestamp.IsZero() {
					entry.ResultAt = result.Timestamp
				} else {
					entry.resultCompletionFallback = true
				}
				entry.inferredResultID = strings.TrimSpace(result.ToolUseID) == ""
				entry.recordedEvents = true
			}
			c.plan[position].calls = append(c.plan[position].calls, entry)
		}
	}
	return plannedResults, nil
}

// distinctOpenCodePlan answers one selected record's planned calls with the later projections of an id
// the record already carried dropped: the inherited Codex reader expands one apply_patch into one call per
// file it names, every projection sharing the id, and the harness's part is keyed by that id. The dropped
// projection is counted, so the record's accounting still names every recorded call.
func distinctOpenCodePlan(calls []*openCodeCall, coalesced *int) []*openCodeCall {
	seen := make(map[string]struct{}, len(calls))
	kept := make([]*openCodeCall, 0, len(calls))
	for _, call := range calls {
		if id := strings.TrimSpace(call.ID); id != "" {
			if _, repeated := seen[id]; repeated {
				*coalesced++
				continue
			}
			seen[id] = struct{}{}
		}
		kept = append(kept, call)
	}
	return kept
}

// selectionRefusal names the closed record a lowering cannot carry: its ordinal, its position in the
// read and, where the closure pulled it in, the ordinal that required it.
func (c *openCodeConverter) selectionRefusal(
	decision selectionDecision, position, pulledBy int, reason string,
) error {
	return unrepresentableSelectionRefusal{
		route: "OpenCode", ordinal: decision.ordinal, position: position, pulledBy: pulledBy, reason: reason,
	}
}

// openCodeSelectedRecordDialogue answers the assistant item's text from the record it was lowered from,
// in the rendering this route's own read-back uses: the harness's reader joins a message's text part and
// its wrapped reasoning trace with line feeds, and the selected item is checked against that same
// rendering so a trace-bearing record is proved to be the record's own evidence rather than refused.
func openCodeSelectedRecordDialogue(message Message) string {
	parts := make([]openCodePart, 0, 2)
	if trace := message.Thinking; parser.RoleType(message.Role) == parser.RoleAssistant &&
		strings.TrimSpace(trace) != "" {
		parts = append(parts, openCodePart{Type: openCodePartReasoning, Text: trace})
	}
	if text := dialogueOf(message).Text; text != "" && strings.TrimSpace(text) != "" {
		parts = append(parts, openCodePart{Type: openCodePartText, Text: text})
	}
	return openCodePartsDialogue(parts)
}
