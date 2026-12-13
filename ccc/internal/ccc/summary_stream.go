package ccc

import (
	"fmt"
	"strings"
)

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
	sourcePosition := handlePositionIndex(sourceHandles)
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
