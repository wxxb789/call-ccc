package ccc

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// ErrUnrepresentableSelection reports a closed selection a target route refuses before installation: at
// least one occurrence the selection requires has no truthful record in that target, or a closed
// call↔result unit could not cross whole. The refusals are values naming the route, the record and, for
// a counterpart, the ordinal that pulled it in; nothing has been installed when one is answered.
var ErrUnrepresentableSelection = errors.New("the selection cannot be carried by this route")

// unrepresentableSelectionRefusal is ErrUnrepresentableSelection as a value: the route that refused, the
// record occurrence the lowering could not carry (its ordinal and position in the read), the ordinal that
// pulled it in as a counterpart (-1 when the specification named it), and the writer's own reason.
type unrepresentableSelectionRefusal struct {
	route    string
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
	return fmt.Sprintf("%s: the record at ordinal %d (position %d; %s) has no truthful %s record: "+
		"%s; the whole selection is refused before installation", ErrUnrepresentableSelection,
		e.ordinal, e.position, origin, e.route, e.reason)
}

func (e unrepresentableSelectionRefusal) Unwrap() error { return ErrUnrepresentableSelection }

// selectionRecordPlan is one selected record's own lowering answer: which of the record's results the
// closure closed with a call, by the record's ToolResults index. A nil plan is the unflagged writer.
type selectionRecordPlan struct {
	results map[int]bool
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
// result, the record's reasoning trace, or the record's compaction summary). An item the selection did not
// plan -- an unpaired result, an item attributed to an omitted record, a value the source never recorded
// -- refuses the selection. Both writing routes share it, so neither can pass an item the other would
// refuse.
func verifyItemsBelongToSelection(selection closedSelection, items []TargetItem) error {
	return verifyItemsBelongToSelectionWithDialogue(selection, items,
		func(message Message) string { return dialogueOf(message).Text })
}

// verifyItemsBelongToSelectionWithDialogue is the same check with the route's own rendering of one
// record's dialogue text: OpenCode's read-back joins a message's text part and its wrapped reasoning trace
// with line feeds, so the assistant item it writes is that rendering rather than the source's projection
// alone.
func verifyItemsBelongToSelectionWithDialogue(
	selection closedSelection, items []TargetItem, dialogue func(Message) string,
) error {
	byPosition := make(map[int]closedRecord, len(selection.records))
	units := make(map[resultHandle]bool, len(selection.units))
	for _, unit := range selection.units {
		units[unit.result] = true
	}
	positionOf := make(map[recordHandle]int, len(selection.records))
	for position, handle := range selection.binding.recordHandles() {
		positionOf[handle] = position
	}
	callCounts := make(map[int]map[string]int, len(selection.records))
	resultCounts := make(map[int]map[string]int, len(selection.records))
	dialogueSeen := make(map[int]bool, len(selection.records))
	reasoningSeen := make(map[int]bool, len(selection.records))
	boundarySeen := make(map[int]bool, len(selection.records))
	for _, record := range selection.records {
		position, placed := positionOf[record.id]
		if !placed {
			return errBindingGap
		}
		byPosition[position] = record
		calls := make(map[string]int, len(record.message.ToolCalls))
		for _, call := range record.message.ToolCalls {
			name := normalizedCallName(call)
			id := strings.TrimSpace(call.ToolUseID)
			for _, input := range recordCallInputs(call.InputJSON) {
				calls[callEvidenceKey(name, input, id)]++
			}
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
			dialogueSeen[item.SourcePosition] = true
			role := parser.RoleType(record.message.Role)
			if (item.Kind == ItemUser) != (role == parser.RoleUser) ||
				(item.Kind == ItemAssistant) != (role == parser.RoleAssistant) {
				return fmt.Errorf("%w: the target document holds a %s item at position %d for a record "+
					"whose role is %q", ErrUnrepresentableSelection, item.Kind, item.SourcePosition,
					record.message.Role)
			}
			if dialogue(record.message) != item.Text {
				return fmt.Errorf("%w: the target document holds a %s item at position %d whose text is "+
					"not the record's dialogue", ErrUnrepresentableSelection, item.Kind, item.SourcePosition)
			}
		case ItemToolCall:
			key := callEvidenceKey(item.ToolName, canonicalCallInput(item.InputJSON), item.CallID)
			if counts := callCounts[item.SourcePosition]; counts != nil && counts[key] > 0 {
				counts[key]--
				continue
			}
			// A call the source recorded no id for carries the writer's own generated id, which the
			// record cannot confirm; its name and argument object still must.
			anonymous := callEvidenceKey(item.ToolName, canonicalCallInput(item.InputJSON), "")
			if err := consume(callCounts, item.SourcePosition, anonymous, "tool call"); err != nil {
				return err
			}
		case ItemReasoning:
			if reasoningSeen[item.SourcePosition] {
				return fmt.Errorf("%w: the target document holds more than one reasoning trace at record "+
					"position %d", ErrUnrepresentableSelection, item.SourcePosition)
			}
			reasoningSeen[item.SourcePosition] = true
			if parser.RoleType(record.message.Role) != parser.RoleAssistant ||
				record.message.Thinking != item.Text {
				return fmt.Errorf("%w: the target document holds a reasoning trace at position %d that is "+
					"not the trace the record's assistant message carries", ErrUnrepresentableSelection,
					item.SourcePosition)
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

// normalizedCallName and normalizedCallInput spell a recorded call the way the writers do, so the
// membership check compares the same words the target holds.
func normalizedCallName(call ToolCall) string {
	name := strings.TrimSpace(call.Name)
	if name == "" {
		return "unknown_tool"
	}
	return name
}

func normalizedCallInput(call ToolCall) string {
	return canonicalCallInput(call.InputJSON)
}

// canonicalCallInput spells one recorded argument input the way the writers hold it: a JSON object's own
// bytes with no insignificant whitespace, and any other input's trimmed bytes. The routes disagree about
// the first spelling -- Codex writes the record's bytes, Pi and Claude write them compacted -- so
// comparing spellings would refuse a faithful record whose JSON happens to carry a space. An empty input
// is the empty object every writer substitutes for it.
func canonicalCallInput(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "{}"
	}
	if compact := compactJSON(trimmed); compact != "" {
		return compact
	}
	return trimmed
}

// recordCallInputs answers every spelling a record's call can be held under: its canonical input and,
// where the recorded input is not a JSON object, the empty object the object-requiring writers substitute
// for it. The substitution loses the input, so the writers count it (empty_tool_inputs); the item check
// accepts the substituted object for that record rather than refusing a faithful conversion.
func recordCallInputs(raw string) []string {
	canonical := canonicalCallInput(raw)
	if compactJSON(raw) != "" || canonical == "{}" {
		return []string{canonical}
	}
	return []string{canonical, "{}"}
}

// callEvidenceKey names one call item's evidence: its tool name, its canonical argument object and,
// where the source recorded one, the call's own id. A call without a recorded id is keyed with the empty
// id; the writer mints one for it, and the record cannot confirm a generated value.
func callEvidenceKey(name, input, id string) string {
	return name + "\x00" + input + "\x00" + id
}

// changedLossCategories answers the writer categories whose counts moved between two loss reports,
// in the writer's own fixed order. The reports come from losses(), so a category the writer adds is
// compared without a second hand-kept list.
func changedLossCategories(before, after []Loss) []string {
	if changed := narrowedCategories(before, after); len(changed) > 0 {
		return changed
	}
	return []string{"its planned evidence has no target record"}
}

// narrowedCategories answers the categories a delivered record's lowering narrowed, for the
// disposition table: "emitted" alone would hide a record whose declared format limit left evidence
// behind (a target's plaintext reasoning, a result's unpaired status), and those categories are the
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

// applySelectionPlanCheck answers one verified selected artifact's plan check and records it in the
// verification block: both writing routes run it after their own round-trip comparison verified the
// installed file holds the written items, so the plan is checked against the artifact and not only
// against the writer's own labels.
func applySelectionPlanCheck(
	verification *StructureVerification, items []TargetItem, dispositions []SelectionDisposition,
) {
	if len(dispositions) == 0 || verification.State != VerificationStateVerified {
		return
	}
	selection, mismatched := selectionPlanCheck(items, dispositions)
	selection.Mismatched = mismatched
	verification.Selection = &selection
	if len(mismatched) > 0 {
		verification.State = VerificationStateNotVerified
		verification.Detail = "the installed session does not match the selection's planned dispositions: " +
			"the plan and the file disagree at record position(s) " + joinPositions(mismatched)
	}
}

// selectionPlanCheck answers one selected artifact's plan check from the items the writer attributed to
// each source record position -- ordinals may repeat in a source's own numbering, so the position is
// what names one record: every row the plan emitted must hold the number of items it names, and every
// row it omitted must hold none. The caller runs it only after its route's round-trip comparison
// verified those items are what the installed file holds, so the row counts are evidence about the
// installed artifact rather than the writer's claim about itself.
func selectionPlanCheck(items []TargetItem, dispositions []SelectionDisposition) (SelectionStructure, []int) {
	counts := make(map[int]int, len(items))
	for _, item := range items {
		counts[item.SourcePosition]++
	}
	selection := SelectionStructure{Records: len(dispositions)}
	planned := make(map[int]bool, len(dispositions))
	var mismatched []int
	for _, row := range dispositions {
		planned[row.Position] = true
		switch row.Planned {
		case "emit":
			selection.PlannedEmit++
			if row.Items > 0 && counts[row.Position] == row.Items {
				selection.Emitted++
			} else {
				mismatched = append(mismatched, row.Position)
			}
		case "omit":
			selection.PlannedOmit++
			if row.Items == 0 && counts[row.Position] == 0 {
				selection.Omitted++
			} else {
				mismatched = append(mismatched, row.Position)
			}
		default:
			mismatched = append(mismatched, row.Position)
		}
	}
	for position := range counts {
		if !planned[position] {
			mismatched = append(mismatched, position)
		}
	}
	sort.Ints(mismatched)
	return selection, mismatched
}
