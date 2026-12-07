package ccc

import (
	"errors"
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// ErrUnrepresentableSelection reports a closed selection the Codex route refuses before installation:
// at least one occurrence the selection requires has no truthful record in this target, or a closed
// call↔result unit did not cross whole. The refusals are values naming the record and, for a counterpart,
// the ordinal that pulled it in; nothing has been installed when one is answered.
var ErrUnrepresentableSelection = errors.New("the selection cannot be carried by the Codex route")

// unrepresentableSelectionRefusal is ErrUnrepresentableSelection as a value: the record occurrence the
// lowering could not carry (its ordinal and position in the read), the ordinal that pulled it in as a
// counterpart (-1 when the specification named it), and the writer's own reason.
type unrepresentableSelectionRefusal struct {
	ordinal  int
	position int
	pulledBy int
	reason   string
}

func (e unrepresentableSelectionRefusal) Error() string {
	origin := "the specification named it"
	if e.pulledBy >= 0 {
		origin = fmt.Sprintf("the closure pulled it in as the counterpart of ordinal %d", e.pulledBy)
	}
	return fmt.Sprintf("%s: the record at ordinal %d (position %d; %s) has no truthful Codex record: "+
		"%s; the whole selection is refused before installation", ErrUnrepresentableSelection,
		e.ordinal, e.position, origin, e.reason)
}

func (e unrepresentableSelectionRefusal) Unwrap() error { return ErrUnrepresentableSelection }

// selectionRecordPlan is one selected record's own lowering answer: which of the record's results the
// closure closed with a call, by the record's ToolResults index. A nil plan is the unflagged writer.
type selectionRecordPlan struct {
	results map[int]bool
}

// convertSelectedToCodexTarget is the Codex route's selection entry: the closed selection is the whole
// input, and the writer lowers its records and units rather than walking a second copy of the document.
func convertSelectedToCodexTarget(selection closedSelection, in targetConvertInput) (convertedTarget, error) {
	rollout, err := ConvertSelectedToCodexRollout(selection, CodexTargetOptions{
		CLIVersion:   in.CLIVersion,
		Provider:     in.Provider,
		Now:          in.Now,
		MaxToolNames: in.MaxToolNames,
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
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: b.selectionOmission,
			}
		}
		if b.selectionDroppedText {
			return unrepresentableSelectionRefusal{
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the target has no truthful record for the record's own text; the text is " +
					"system/other-role, unestablished, non-dialogue or whitespace-only evidence that the " +
					"Codex format cannot carry",
			}
		}
		calls, results := countRecordItems(recordItems)
		if calls != len(record.message.ToolCalls) {
			return unrepresentableSelectionRefusal{
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer emitted %d of the record's %d recorded call(s)",
					calls, len(record.message.ToolCalls)),
			}
		}
		if planned := countPlannedResults(plannedResults[decision.record]); results != planned {
			return unrepresentableSelectionRefusal{
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: fmt.Sprintf("the writer emitted %d of the closure's %d planned result(s)",
					results, planned),
			}
		}
		if len(recordItems) == 0 {
			return unrepresentableSelectionRefusal{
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

func countRecordItems(items []TargetItem) (calls, results int) {
	for _, item := range items {
		switch item.Kind {
		case ItemToolCall:
			calls++
		case ItemToolResult:
			results++
		}
	}
	return calls, results
}

func countPlannedResults(plan map[int]bool) int {
	count := 0
	for _, planned := range plan {
		if planned {
			count++
		}
	}
	return count
}

// verifyItemsBelongToSelection checks every written item against the closure's own records and units,
// not against the writer's labels alone: the item's attributed position must name a carried record, and
// its value must be an occurrence that record actually holds (dialogue text, a recorded call, a closed
// result, or the record's compaction summary). An item the selection did not plan -- an unpaired result,
// an item attributed to an omitted record, a value the source never recorded -- refuses the selection.
func verifyItemsBelongToSelection(selection closedSelection, items []TargetItem) error {
	byPosition := make(map[int]closedRecord, len(selection.records))
	units := make(map[resultHandle]bool, len(selection.units))
	for _, unit := range selection.units {
		units[unit.result] = true
	}
	callCounts := make(map[int]map[string]int, len(selection.records))
	resultCounts := make(map[int]map[string]int, len(selection.records))
	var dialogueSeen, boundarySeen map[int]bool
	for _, record := range selection.records {
		position := int(record.id.index)
		byPosition[position] = record
		calls := make(map[string]int, len(record.message.ToolCalls))
		for _, call := range record.message.ToolCalls {
			calls[normalizedCallName(call)+"\x00"+normalizedCallInput(call)]++
		}
		callCounts[position] = calls
		bound, held := selection.binding.record(record.id)
		if !held {
			return errBindingGap
		}
		results := make(map[string]int, len(bound.results))
		for index, handle := range bound.results {
			if !units[handle] {
				continue
			}
			text, _ := resultText(bound.message.ToolResults[index])
			results[strings.TrimSpace(bound.message.ToolResults[index].ToolUseID)+"\x00"+text]++
		}
		resultCounts[position] = results
	}
	consume := func(counts map[int]map[string]int, position int, key, kind string) error {
		if counts[position][key] == 0 {
			return fmt.Errorf("%w: the target document holds a %s item at position %d that the carried "+
				"record does not hold (or holds fewer times)", ErrUnrepresentableSelection, kind, position)
		}
		counts[position][key]--
		return nil
	}
	for _, item := range items {
		record, carried := byPosition[item.SourcePosition]
		if !carried {
			return fmt.Errorf("%w: the target document holds a %s item attributed to record position %d, "+
				"which the selection did not carry", ErrUnrepresentableSelection, item.Kind, item.SourcePosition)
		}
		switch item.Kind {
		case ItemUser, ItemAssistant:
			if dialogueSeen[item.SourcePosition] {
				return fmt.Errorf("%w: the target document holds more than one dialogue item at record "+
					"position %d", ErrUnrepresentableSelection, item.SourcePosition)
			}
			if dialogueSeen == nil {
				dialogueSeen = make(map[int]bool)
			}
			dialogueSeen[item.SourcePosition] = true
			role := parser.RoleType(record.message.Role)
			if (item.Kind == ItemUser) != (role == parser.RoleUser) ||
				(item.Kind == ItemAssistant) != (role == parser.RoleAssistant) {
				return fmt.Errorf("%w: the target document holds a %s item at position %d for a record "+
					"whose role is %q", ErrUnrepresentableSelection, item.Kind, item.SourcePosition,
					record.message.Role)
			}
			if dialogueOf(record.message).Text != item.Text {
				return fmt.Errorf("%w: the target document holds a %s item at position %d whose text is "+
					"not the record's dialogue", ErrUnrepresentableSelection, item.Kind, item.SourcePosition)
			}
		case ItemToolCall:
			if err := consume(callCounts, item.SourcePosition,
				item.ToolName+"\x00"+item.InputJSON, "tool call"); err != nil {
				return err
			}
		case ItemToolResult:
			if err := consume(resultCounts, item.SourcePosition,
				item.CallID+"\x00"+item.Text, "tool result"); err != nil {
				return err
			}
		case ItemCompactionBoundary:
			if boundarySeen[item.SourcePosition] {
				return fmt.Errorf("%w: the target document holds more than one compaction boundary at "+
					"record position %d", ErrUnrepresentableSelection, item.SourcePosition)
			}
			if boundarySeen == nil {
				boundarySeen = make(map[int]bool)
			}
			boundarySeen[item.SourcePosition] = true
			if !record.message.IsCompactBoundary || record.message.Content != item.Text {
				return fmt.Errorf("%w: the target document holds a compaction boundary at position %d that "+
					"the record did not record", ErrUnrepresentableSelection, item.SourcePosition)
			}
		default:
			return fmt.Errorf("%w: the target document holds an item kind %q the selection does not plan",
				ErrUnrepresentableSelection, item.Kind)
		}
	}
	return nil
}

// normalizedCallName and normalizedCallInput spell a recorded call the way the writer does, so the
// membership check compares the same words the target holds.
func normalizedCallName(call ToolCall) string {
	name := strings.TrimSpace(call.Name)
	if name == "" {
		return "unknown_tool"
	}
	return name
}

func normalizedCallInput(call ToolCall) string {
	input := strings.TrimSpace(call.InputJSON)
	if input == "" {
		return "{}"
	}
	return input
}

// changedLossCategories answers the writer categories whose counts moved between two loss reports,
// in the writer's own fixed order. The reports come from losses(), so a category the writer adds is
// compared without a second hand-kept list.
func changedLossCategories(before, after []Loss) []string {
	counts := make(map[string]int, len(before))
	for _, loss := range before {
		counts[loss.Category] = loss.Count
	}
	var changed []string
	for _, loss := range after {
		if loss.Count != counts[loss.Category] {
			changed = append(changed, loss.Category)
		}
	}
	if len(changed) == 0 {
		return []string{"its planned evidence has no target record"}
	}
	return changed
}

// narrowedCategories answers the categories a delivered record's lowering narrowed, for the
// disposition table: "emitted" alone would hide a record whose declared format limit left evidence
// behind (this target's plaintext reasoning, a result's unpaired status), and those categories are the
// report's own answer rather than a second list.
func narrowedCategories(before, after []Loss) []string {
	counts := make(map[string]int, len(before))
	for _, loss := range before {
		counts[loss.Category] = loss.Count
	}
	var names []string
	for _, loss := range after {
		if loss.Count != counts[loss.Category] {
			names = append(names, loss.Category)
		}
	}
	return names
}

func requirementName(requirement selectionRequirement) string {
	switch requirement {
	case requirementSelected:
		return "selected"
	case requirementCounterpart:
		return "counterpart"
	default:
		return "not-required"
	}
}

func planName(plan selectionPlan) string {
	if plan == planEmit {
		return "emit"
	}
	return "omit"
}
