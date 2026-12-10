package ccc

// Compaction preserves record, call and result counts and order, so a gap here is the binding refusing its
// own occurrence rather than a shape the transform produced.
func rebindSelection(original closedSelection, compacted Conversation) (closedSelection, error) {
	next := keepAll(compacted)
	oldHandles := original.binding.recordHandles()
	newHandles := next.recordHandles()
	if len(oldHandles) != len(newHandles) {
		return closedSelection{}, errBindingGap
	}
	positionOf := make(map[recordHandle]int, len(oldHandles))
	for index, handle := range oldHandles {
		positionOf[handle] = index
	}
	type resultPlace struct{ position, index int }
	resultPlaces := make(map[resultHandle]resultPlace)
	oldResults := make([][]resultHandle, len(oldHandles))
	for position, handle := range oldHandles {
		bound, held := original.binding.record(handle)
		if !held {
			return closedSelection{}, errBindingGap
		}
		oldResults[position] = bound.results
		for index, result := range bound.results {
			resultPlaces[result] = resultPlace{position: position, index: index}
		}
	}
	bounds := make([]boundRecord, len(newHandles))
	for position, handle := range newHandles {
		bound, held := next.record(handle)
		if !held {
			return closedSelection{}, errBindingGap
		}
		if len(bound.results) != len(oldResults[position]) {
			return closedSelection{}, errBindingGap
		}
		bounds[position] = bound
	}
	remapRecord := func(handle recordHandle) (recordHandle, error) {
		position, placed := positionOf[handle]
		if !placed {
			return recordHandle{}, errBindingGap
		}
		return newHandles[position], nil
	}
	remapResult := func(handle resultHandle) (resultHandle, error) {
		place, placed := resultPlaces[handle]
		if !placed || place.index >= len(bounds[place.position].results) {
			return resultHandle{}, errBindingGap
		}
		return bounds[place.position].results[place.index], nil
	}
	// The rewrite preserves record, call and result counts and order, so the omissions the original
	// selection already states are true of the document it is re-bound over: dropping them would report
	// a loss count of zero for a class the unflagged conversion reports.
	product := closedSelection{
		binding:           next,
		withheld:          original.withheld,
		inactiveBranch:    original.inactiveBranch,
		unresolvedParents: original.unresolvedParents,
		unpaired:          original.unpaired,
	}
	product.records = make([]closedRecord, 0, len(original.records))
	for _, record := range original.records {
		position, placed := positionOf[record.id]
		if !placed {
			return closedSelection{}, errBindingGap
		}
		product.records = append(product.records, closedRecord{
			id:          newHandles[position],
			message:     bounds[position].message,
			requirement: record.requirement,
			pulledBy:    record.pulledBy,
		})
	}
	product.units = make([]closedUnit, 0, len(original.units))
	for _, unit := range original.units {
		callRecord, err := remapRecord(unit.call.Record)
		if err != nil {
			return closedSelection{}, err
		}
		result, err := remapResult(unit.result)
		if err != nil {
			return closedSelection{}, err
		}
		product.units = append(product.units, closedUnit{
			call:   callOccurrence{Record: callRecord, Call: unit.call.Call},
			result: result,
		})
	}
	product.decisions = make([]selectionDecision, 0, len(original.decisions))
	for _, decision := range original.decisions {
		next := decision
		record, err := remapRecord(decision.record)
		if err != nil {
			return closedSelection{}, err
		}
		next.record = record
		if decision.kind == occurrenceResult {
			result, err := remapResult(decision.result)
			if err != nil {
				return closedSelection{}, err
			}
			next.result = result
		}
		if decision.established.Call.Record.occurrence != nil {
			carrier, err := remapRecord(decision.established.Call.Record)
			if err != nil {
				return closedSelection{}, err
			}
			next.established.Call.Record = carrier
		}
		product.decisions = append(product.decisions, next)
	}
	return product, nil
}
