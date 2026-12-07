package ccc

import (
	"errors"
	"fmt"
	"strings"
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
	line := loweredLine(conv.Messages, conv.Source.Provider)
	b.lossUnresolvedParents = line.unresolved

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
		if line.inactive[position] {
			return unrepresentableSelectionRefusal{
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the source's own line leaves the record inactive, and a linear rollout " +
					"carrying it would revive an abandoned branch as active history",
			}
		}

		b.recordOrdinal = decision.ordinal
		b.recordPosition = position
		b.messageIndex = position
		b.selectionOmission = ""
		before := len(b.items)
		beforeLosses := b.selectionLossCounts()
		b.writeMessage(record.message, &selectionRecordPlan{results: plannedResults[decision.record]})
		if b.selectionOmission != "" {
			return unrepresentableSelectionRefusal{
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: b.selectionOmission,
			}
		}
		items := len(b.items) - before
		if items == 0 {
			return unrepresentableSelectionRefusal{
				ordinal: decision.ordinal, position: position, pulledBy: record.pulledBy,
				reason: "the writer emitted no record for it (" +
					strings.Join(changedLossCategories(beforeLosses, b.selectionLossCounts()), ", ") + ")",
			}
		}
		row.Disposition = "emitted"
		row.Items = items
		rows = append(rows, row)
	}

	if err := b.verifyUnits(selection, carrier); err != nil {
		return err
	}
	b.dispositions = rows
	return nil
}

// verifyUnits proves each closed unit crossed whole: a call record and a result record carrying the
// same id. The writer already writes both sides, so a failure here is an internal gap rather than a
// source shape; it is refused the same way so no half-unit can be installed.
func (b *codexRolloutBuilder) verifyUnits(selection closedSelection, carrier map[resultHandle]struct {
	record recordHandle
	index  int
}) error {
	calls := make(map[string]int, len(b.items))
	results := make(map[string]int, len(b.items))
	for _, item := range b.items {
		switch item.Kind {
		case ItemToolCall:
			calls[item.CallID]++
		case ItemToolResult:
			results[item.CallID]++
		}
	}
	for _, unit := range selection.units {
		holder, held := selection.binding.record(unit.call.Record)
		if !held || unit.call.Call < 0 || unit.call.Call >= len(holder.message.ToolCalls) {
			return errBindingGap
		}
		place, held := carrier[unit.result]
		if !held {
			return errBindingGap
		}
		answered, held := selection.binding.record(place.record)
		if !held || place.index < 0 || place.index >= len(answered.message.ToolResults) {
			return errBindingGap
		}
		callID := strings.TrimSpace(holder.message.ToolCalls[unit.call.Call].ToolUseID)
		if callID == "" || calls[callID] == 0 || results[callID] == 0 {
			return unrepresentableSelectionRefusal{
				ordinal: holder.message.Ordinal, position: int(unit.call.Record.index), pulledBy: -1,
				reason: "the closure's call and result did not both cross into the target as one pair",
			}
		}
	}
	return nil
}

// selectionLossCounts is the writer's own accounting, by category, around one record's lowering: the
// refusal reason for a record that produced no target item is read from the categories that moved, so
// the sentence names the writer's actual rule rather than a second copy of its decision tree.
func (b *codexRolloutBuilder) selectionLossCounts() map[string]int {
	return map[string]int{
		"reasoning_text":                b.lossReasoning,
		"sidechain_messages":            b.lossSidechain,
		"system_records":                b.lossSystemRecords,
		"tool_role_messages":            b.lossToolRoleMessages,
		"unclassified_role_messages":    b.lossUnclassifiedRoles,
		"empty_user_messages":           b.lossEmptyUserMessages,
		"non_dialogue_content":          b.lossNonDialogueText,
		"unresolved_dialogue":           b.lossUnresolvedDialogue,
		"whitespace_only_dialogue":      b.lossWhitespaceDialogue,
		"empty_tool_results":            b.lossEmptyResults,
		"whitespace_only_tool_results":  b.lossWhitespaceResults,
		"inactive_branch_records":       b.lossInactiveBranch,
		"unpaired_tool_results":         b.lossUnpairedResults,
		"unrepresentable_result_blocks": b.lossResultBlocks,
	}
}

// changedLossCategories answers the categories whose counts moved between two snapshots, in a fixed
// order so a refusal's sentence is deterministic. A record that produced no item moved at least one,
// because every path that writes nothing also counts why.
func changedLossCategories(before, after map[string]int) []string {
	order := []string{
		"reasoning_text", "sidechain_messages", "system_records", "tool_role_messages",
		"unclassified_role_messages", "empty_user_messages", "non_dialogue_content",
		"unresolved_dialogue", "whitespace_only_dialogue", "empty_tool_results",
		"whitespace_only_tool_results", "inactive_branch_records", "unpaired_tool_results",
		"unrepresentable_result_blocks",
	}
	var changed []string
	for _, name := range order {
		if after[name] != before[name] {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return []string{"its planned evidence has no target record"}
	}
	return changed
}

// requirementName spells one decision's requirement in the report.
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

// planName spells one decision's plan in the report.
func planName(plan selectionPlan) string {
	if plan == planEmit {
		return "emit"
	}
	return "omit"
}
