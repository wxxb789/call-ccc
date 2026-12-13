package ccc

import (
	"fmt"
	"sort"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// The external summary body is the one summary input the transforms never saw, so it takes the same rules
// the stream used; the flags were answered before the read, so a recompile asks the same request.
func summaryRedactionMatcher(opts ContinueOptions) (*redactionMatcher, error) {
	if !redactionRequested(opts) {
		return nil, nil
	}
	settings, err := newRedactionSettings(opts)
	if err != nil {
		return nil, err
	}
	return newRedactionMatcher(settings), nil
}

func handlePositionIndex(handles []recordHandle) map[recordHandle]int {
	index := make(map[recordHandle]int, len(handles))
	for pos, handle := range handles {
		index[handle] = pos
	}
	return index
}

func summaryRequirements(selection *closedSelection, explicitSelect bool) map[int]string {
	requirements := map[int]string{}
	if !explicitSelect || selection == nil {
		return requirements
	}
	positionOf := handlePositionIndex(selection.binding.recordHandles())
	for _, record := range selection.records {
		if position, placed := positionOf[record.id]; placed {
			requirements[position] = requirementName(record.requirement)
		}
	}
	return requirements
}

// summaryLinePositions drops the records the read establishes off its own selected line. With no
// --select to name records explicitly, the unflagged conversion lowers the line and counts an off-line
// record as inactive_branch_records; carrying one into the summary's closed selection would instead ask
// a linear target to revive it (or refuse the whole run with ErrUnrepresentableSelection). Membership the
// read did not establish is kept: there the unflagged writer writes the record too. The dropped count is
// returned alongside the kept positions so writers report inactive_branch_records identically to the
// unflagged walk.
func summaryLinePositions(binding boundSource, positions []int) ([]int, int, error) {
	handles := binding.recordHandles()
	carried := make([]int, 0, len(positions))
	inactive := 0
	for _, position := range positions {
		if position < 0 || position >= len(handles) {
			return nil, 0, errBindingGap
		}
		if onLine, known := binding.onSourceLine(handles[position]); known && !onLine {
			inactive++
			continue
		}
		carried = append(carried, position)
	}
	return carried, inactive, nil
}

// summaryLinearInactivePositions drops records loweredLine marks off-line for linear targets and
// returns both inactive_branch_records and unresolved_source_parents counts to match unflagged walks.
func summaryLinearInactivePositions(
	stream Conversation, binding boundSource, positions []int,
) ([]int, int, int) {
	if len(stream.Messages) == 0 {
		return positions, 0, 0
	}
	handles := binding.recordHandles()
	line := loweredLine(stream.Messages, stream.Source.Provider)
	carried := make([]int, 0, len(positions))
	inactive := 0
	for _, position := range positions {
		if position >= 0 && position < len(handles) {
			if _, known := binding.onSourceLine(handles[position]); known {
				carried = append(carried, position)
				continue
			}
		}
		if position >= 0 && position < len(line.inactive) && line.inactive[position] {
			inactive++
			continue
		}
		carried = append(carried, position)
	}
	return carried, inactive, line.unresolved
}

// summaryDelivery is the target's own half of the summary's delivery rule: the record shapes its writer
// holds no target record for even when a summary's stream carries them. A route declares the shape; the
// writer's own withheld accounting states the omission under the category its unflagged walk states for
// the same record.
type summaryDelivery struct {
	// targeted says the stream is lowered into a target, so a record no writer holds is withheld; a
	// standalone summary lowers into no target and applies none of the target's half.
	targeted bool
	// withholdsReasoningOnly says the target's format records reasoning only as its provider's own
	// artifact: even an assistant reasoning-only row has no record there.
	withholdsReasoningOnly bool
	// reasoningOwnsTraces says a --reasoning request is about to transform every reasoning-only row
	// itself (drop omits it with an audit, note turns it into visible dialogue), so the delivery rule
	// hands them all over: withholding one here would hide it from the transform that owns it, and the
	// redaction pass would scan neither the trace nor its rewrite.
	reasoningOwnsTraces bool
}

// withholdsReasoning answers the delivery rule for a reasoning-only row: no target holds another role's
// trace, and only the routes that persist a plaintext trace hold an assistant row's.
func (d summaryDelivery) withholdsReasoning(message Message) bool {
	if !d.targeted || !reasoningOnlyRecord(message) || d.reasoningOwnsTraces {
		return false
	}
	return d.withholdsReasoningOnly || !assistantReasoningOnlyRecord(message)
}

// The seam's own delivery rule bounds what the carried set is: a record with nothing to hold is omitted
// (recordCarriesNothing, or a bookkeeping row's text no target holds) rather than lowered as an empty
// container or planned in for a refusal, so a summary never refuses a conversion the unsummarized run
// performs cleanly. A record every writer answers by writing nothing -- a sidechain turn, whose whole
// content is a subagent's, a reasoning-only row on a role no target holds a trace for, and an assistant
// one on a target that records reasoning only as its provider's artifact -- is withheld the same way,
// because planning it in asks the writer for target history it deliberately never writes. A bookkeeping
// row's text is an omission every writer states under its own category with no target record to write;
// those rows are answered beside the delivered set so the writer counts them rather than lose the count
// with the record.
func summaryDeliverablePositions(
	binding boundSource, handles []recordHandle, positions []int, delivery summaryDelivery,
) ([]int, []Message, error) {
	positionOf := handlePositionIndex(handles)
	// Fixed-point filter so linked-call survival checks only deliverable (non-withheld) calls: a
	// pure tool_result linked to a withheld call (e.g. sidechain) is withheld too.
	kept := make(map[int]bool, len(positions))
	bounds := make(map[int]boundRecord, len(positions))
	for _, position := range positions {
		bound, held := binding.record(handles[position])
		if !held {
			return nil, nil, errBindingGap
		}
		bounds[position] = bound
		kept[position] = true
	}
	withheldFlags := make(map[int]bool, len(positions))
	for changed := true; changed; {
		changed = false
		for _, position := range positions {
			if !kept[position] {
				continue
			}
			bound := bounds[position]
			if bound.message.IsSidechain || delivery.withholdsReasoning(bound.message) ||
				summaryCarriesOnlySuppressedText(bound.message) {
				kept[position] = false
				withheldFlags[position] = true
				changed = true
				continue
			}
			// Empty/whitespace compaction boundaries stay deliverable for summaries without altering
			// plain --select's D2 omission of empty containers.
			if bound.message.IsCompactBoundary {
				continue
			}
			linkedResult := false
			for _, result := range bound.results {
				facts, held := binding.result(result)
				if !held {
					return nil, nil, errBindingGap
				}
				if facts.Linked {
					if callPos, ok := positionOf[facts.Call.Record]; ok && kept[callPos] {
						linkedResult = true
						break
					}
				}
			}
			if recordCarriesNothing(bound.message, linkedResult) {
				kept[position] = false
				if delivery.targeted {
					withheldFlags[position] = true
				}
				changed = true
				continue
			}
			if delivery.withholdsNoTargetHistory(bound.message, linkedResult) {
				kept[position] = false
				withheldFlags[position] = true
				changed = true
				continue
			}
		}
	}
	delivered := make([]int, 0, len(positions))
	var withheld []Message
	for _, position := range positions {
		if kept[position] {
			delivered = append(delivered, position)
		} else if withheldFlags[position] {
			withheld = append(withheld, bounds[position].message)
		}
	}
	return delivered, withheld, nil
}

// withholdsNoTargetHistory answers whether a record that carries text or a trace would still produce no
// target item on this route (or trigger selectionDroppedText) without tool evidence: whitespace-only
// dialogue (except an assistant row with thinking on Pi/OMP/OpenCode, which still writes the thinking
// block), unresolved dialogue with no retained trace, or a non-user/non-assistant row without tool evidence.
func (d summaryDelivery) withholdsNoTargetHistory(message Message, linkedResult bool) bool {
	if !d.targeted || message.IsCompactBoundary || len(message.ToolCalls) > 0 || linkedResult {
		return false
	}
	role := parser.RoleType(message.Role)
	if role != parser.RoleUser && role != parser.RoleAssistant {
		return true
	}
	hasThinking := strings.TrimSpace(message.Thinking) != ""
	if role == parser.RoleAssistant && hasThinking && (d.reasoningOwnsTraces || !d.withholdsReasoningOnly) {
		return false
	}
	dialogue := dialogueOf(message)
	if dialogue.State == dialogueUnestablished {
		return true
	}
	if dialogue.Text != "" && strings.TrimSpace(dialogue.Text) == "" {
		return true
	}
	return false
}

// summaryCarriesOnlySuppressedText answers whether a record's whole content is bookkeeping text no target
// lowers: a system or other-role row's words have no target record (every writer counts them under its own
// system/other-role loss), and with no call, no result, no trace and no compaction boundary the unflagged
// conversion drops the record. Tool evidence keeps a row: the writers carry calls from such rows even
// while they suppress the text, so dropping one would lose recorded invocations.
func summaryCarriesOnlySuppressedText(message Message) bool {
	if len(message.ToolCalls) > 0 || len(message.ToolResults) > 0 || message.IsCompactBoundary ||
		strings.TrimSpace(message.Thinking) != "" {
		return false
	}
	if message.IsSystem {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(message.Role)) {
	case "user", "assistant":
		return false
	}
	return true
}

func checkSummaryRegions(regions []selectionRegion, space OrdinalSpace, spelled string) error {
	check := func(ordinal int) error {
		if ordinal >= space.Min && ordinal <= space.Max {
			return nil
		}
		return fmt.Errorf(
			"%w: --summary-regions names ordinal %d, which the read's own ordinals do not hold: the read "+
				"returned %d record(s) at ordinals %s", ErrBadSummary, ordinal, space.Records, spelled)
	}
	for _, region := range regions {
		if err := check(region.first); err != nil {
			return err
		}
		if !region.open {
			if err := check(region.last); err != nil {
				return err
			}
		}
	}
	return nil
}

func summaryRegions(
	stream Conversation, binding boundSource, handles []recordHandle, carried []int,
	settings summarySettings, strict bool,
) ([]int, []int, []int, error) {
	carriedSet := make(map[int]bool, len(carried))
	for _, position := range carried {
		carriedSet[position] = true
	}
	if settings.mode == SummaryModePrepend {
		var summarized []int
		for _, position := range carried {
			if !settings.regionsSet || regionsName(settings.regions, stream.Messages[position].Ordinal) {
				summarized = append(summarized, position)
			}
		}
		return summarized, carried, nil, nil
	}
	retained := make(map[int]bool, len(carried))
	for _, position := range carried {
		if !settings.regionsSet || regionsName(settings.regions, stream.Messages[position].Ordinal) {
			continue
		}
		retained[position] = true
	}
	tail := settings.keepRecent
	if tail > len(carried) {
		tail = len(carried)
	}
	for _, position := range carried[len(carried)-tail:] {
		retained[position] = true
	}
	var closurePulled []int
	positionOf := handlePositionIndex(handles)
	type unitPlace struct{ call, result int }
	var units []unitPlace
	for position, handle := range handles {
		if !carriedSet[position] {
			continue
		}
		bound, held := binding.record(handle)
		if !held {
			return nil, nil, nil, errBindingGap
		}
		for index := range bound.results {
			facts, held := binding.result(bound.results[index])
			if !held {
				return nil, nil, nil, errBindingGap
			}
			if !facts.Linked {
				continue
			}
			callPosition, placed := positionOf[facts.Call.Record]
			if !placed || !carriedSet[callPosition] {
				continue
			}
			units = append(units, unitPlace{call: callPosition, result: position})
		}
	}
	for changed := true; changed; {
		changed = false
		for _, unit := range units {
			if retained[unit.call] == retained[unit.result] {
				continue
			}
			pulled := unit.call
			if retained[pulled] {
				pulled = unit.result
			}
			if strict {
				return nil, nil, nil, summaryStrictSplitRefusal{
					callOrdinal:   stream.Messages[unit.call].Ordinal,
					resultOrdinal: stream.Messages[unit.result].Ordinal,
				}
			}
			retained[pulled] = true
			closurePulled = append(closurePulled, stream.Messages[pulled].Ordinal)
			changed = true
		}
	}
	closurePulled = canonicalOrdinals(closurePulled)
	var summarized, retainedPositions []int
	for _, position := range carried {
		if retained[position] {
			retainedPositions = append(retainedPositions, position)
		} else {
			summarized = append(summarized, position)
		}
	}
	return summarized, retainedPositions, closurePulled, nil
}

// canonicalOrdinals answers one ascending run-ready sequence: a caller reading retained_closure_regions
// sees ["2-3"], never a pull order.
func canonicalOrdinals(values []int) []int {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]int(nil), values...)
	sort.Ints(sorted)
	unique := sorted[:1]
	for _, value := range sorted[1:] {
		if value != unique[len(unique)-1] {
			unique = append(unique, value)
		}
	}
	return unique
}
