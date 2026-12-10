package ccc

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// ErrBadSelection reports a selection specification this build refuses: one that is not a list of
// ordinal values and regions, one that names an ordinal below or above the range the read's own ordinal
// values span, or one that
// would carry no record at all. A bad selection is refused, never repaired: a spec silently read as
// something else would write a target session the caller did not ask for, and the caller's next move is
// to write a different spec, not to inspect the source.
var ErrBadSelection = errors.New("the selection cannot be honoured")

// ErrStrictSelection reports a selection that --strict-selection refuses: it would carry a recorded tool
// call without the recorded result that answers it, or a recorded result without its recorded call, and
// the caller asked for the refusal instead of the counterpart being carried. The refusal is a value
// (strictSplitRefusal) naming both occurrences and both ordinals; nothing is carried or written before it.
var ErrStrictSelection = errors.New(
	"the selection separates a recorded tool call from its recorded result")

// ErrUnrepresentableOrder reports a selection the closure refuses: a recorded result the read links to a
// call whose own record the read ordered after the result's. The carried records keep the read's own
// order, and no target can hold a result that stands before the call it answers (the Codex writer treats
// such an output as unpaired); moving the call up would leave the read's own order, and dropping either
// side would state something the read did not. The whole selection is refused by name -- both
// occurrences, both ordinals -- in both arms, before a product exists.
var ErrUnrepresentableOrder = errors.New(
	"the selection cannot be carried: the read orders a recorded result before the call it answers")

// OrdinalSpace is the space a specification is written against and a refusal names: the ordinal values
// the read itself supplied, which are the source's own numbering as the read preserved it rather than a
// position in the read (a reader that assigns a serial counter produces 0..n-1, while one that preserves
// a source field -- Shelley's `sequence_id` -- produces the source's own values, so 0 may name no record
// and the last record may sit above n-1). Contiguous is true when the values are min..max with no gap,
// counted over the distinct values the read supplied -- a repeated ordinal adds no width and hides no
// gap -- while Records stays the occurrence count; a nonzero Min or a gap is what makes a spec written by
// position select the wrong records, which is why the report states the space rather than leaving the
// caller to assume one.
type OrdinalSpace struct {
	Min        int  `json:"min"`
	Max        int  `json:"max"`
	Records    int  `json:"records"`
	Contiguous bool `json:"contiguous"`
}

// SelectionClass is one class of the selection's own accounting: how many pieces of evidence it holds
// and the ordinal values they sit at, spelled as regions with the specification's own grammar (a
// contiguous run as `a-b`, a lone value as `n`). The count is the class's own unit -- records for the
// included and excluded classes, calls for the undischarged one, result occurrences for the unpaired
// one -- and the regions name the ordinals of the records that unit sits on, so a record carrying two
// undischarged calls appears once.
type SelectionClass struct {
	Count   int      `json:"count"`
	Regions []string `json:"regions"`
}

// SelectionNecessity is one record a selection carried that the specification did not name: the ordinal
// of the record added, and the ordinal of the carried record whose recorded call or result first pulled
// it in (a chain's puller may itself be a counterpart -- the report names the pair that required the
// addition, which is what makes it inspectable: a caller can see that `--select 2` carried 3 because the
// call recorded at 2 and the result recorded at 3 are one recorded structure).
type SelectionNecessity struct {
	Ordinal  int `json:"ordinal"`
	PulledBy int `json:"pulled_by"`
}

// SelectionNecessities is the necessity class: the count of records added, and each addition with the
// ordinal that pulled it in, in the read's own order.
type SelectionNecessities struct {
	Count int                  `json:"count"`
	Added []SelectionNecessity `json:"added"`
}

// SelectionReport is what one selection did to the read, in the classes the goal names: the space the
// spec was written against, the records it named that the selection delivers, the records it left
// behind, the counterparts carried because a recorded call and its recorded result are one structure,
// the calls the read establishes no answering result for, and the result occurrences the read links to
// no call (which are explicitly omitted rather than inferred into a pair). Included plus necessities are
// the delivered stream; included plus necessities plus excluded are exactly the records the read
// returned, so a caller can reconcile the three counts with the source block's own message count. A
// record the specification named whose plan holds nothing (no dialogue, no call and no linked result) is
// explicitly omitted rather than delivered as an empty container, and is counted in the excluded class:
// its own decision keeps the requirement the specification gave it beside the omission.
type SelectionReport struct {
	Spec   string       `json:"spec"`
	Strict bool         `json:"strict"`
	Space  OrdinalSpace `json:"ordinal_space"`
	// Included, Excluded, NecessitiesAdded, CallsUndischarged and UnpairedToolResults are the classes;
	// the regions in the record classes name ordinal values the read supplied, never the target's own
	// post-write numbering.
	Included            SelectionClass       `json:"included"`
	Excluded            SelectionClass       `json:"excluded"`
	NecessitiesAdded    SelectionNecessities `json:"necessities_added"`
	CallsUndischarged   SelectionClass       `json:"calls_undischarged"`
	UnpairedToolResults SelectionClass       `json:"unpaired_tool_results"`
}

type occurrenceKind uint8

const (
	occurrenceRecord occurrenceKind = iota + 1
	occurrenceCall
	occurrenceResult
)

// selectionRequirement is the second element of the carried decision: what the selection requires of the
// occurrence. It may legitimately differ from the plan -- an unlinked result on a selected record is
// required (the caller named its record) and omitted (the read's answers cannot close it) -- which is
// why the triple keeps the two apart.
type selectionRequirement uint8

const (
	// requirementNotRequired: the selection's carried set does not hold the occurrence's record.
	requirementNotRequired selectionRequirement = iota + 1
	// requirementSelected: the specification named the occurrence's record.
	requirementSelected
	// requirementCounterpart: the closure carried the occurrence's record because a recorded pair
	// required it beside a selected occurrence.
	requirementCounterpart
)

// selectionPlan is the third element: what the conversion plans for the occurrence -- to emit it (it
// crosses into the target in a closed unit) or to omit it (the selection leaves it behind, and the
// report counts it). A plan the conversion cannot honour is not a plan: where a required occurrence has
// no truthful representation the conversion refuses the whole selection by name (the strict arm here,
// the route's own writer in 0009d), and no closed stream is produced.
type selectionPlan uint8

const (
	planOmit selectionPlan = iota + 1
	planEmit
)

// establishedOccurrence is the first element: what the read established about the occurrence, copied
// from the binding once, before any reduction. Fields are meaningful per kind -- a record's identity and
// membership; a call's, from the record it travels on; a result's, from its own record beside its link
// and the lifecycle word its own status field states -- and the zero value is "the read stated nothing".
type establishedOccurrence struct {
	Identity     string
	Attributed   bool
	OnSourceLine bool
	OnLineKnown  bool
	Call         callOccurrence
	Linked       bool
	Status       string
	StatusStated bool
}

// selectionDecision is the seam's typed per-occurrence triple: what the read established about one
// occurrence, what the selection requires of it, and what the conversion plans for it. Exactly one
// decision exists per occurrence the read surfaced -- every record, every call on every record, every
// result.
type selectionDecision struct {
	kind        occurrenceKind
	record      recordHandle
	call        int
	result      resultHandle
	ordinal     int
	established establishedOccurrence
	required    selectionRequirement
	planned     selectionPlan
}

// closedRecord is one record the selection carries: the handle the read's binding minted for it, the
// read's own record value, and the requirement that carried it (with the ordinal that pulled a
// counterpart in, -1 for a record the specification named).
type closedRecord struct {
	id          recordHandle
	message     Message
	requirement selectionRequirement
	pulledBy    int
}

// closedUnit is one recorded invocation's closure: the obligation the selection resolved before any
// writer sees the stream, naming the call occurrence and the result occurrence -- both of them, by
// handles the read's binding minted -- rather than the records that contain them.
type closedUnit struct {
	call   callOccurrence
	result resultHandle
}

// closedSelection is the selector's product: the read's own binding -- the referent the handles below
// name -- the records it carries in the read's own order, one unit per recorded call/result link it
// closed, and one decision per source occurrence.
type closedSelection struct {
	binding   boundSource
	records   []closedRecord
	units     []closedUnit
	decisions []selectionDecision
	// withheld names the records the summary's delivery rule kept out of its stream because their whole
	// content has no target record. They are not records of this selection -- nothing is written for them
	// -- but the writer's own loss report is the conversion's account of every omission, so it states
	// these under the categories it states for the unflagged run's same records.
	withheld []Message
	// inactiveBranch and unresolvedParents carry active-line filter counts from the summary's branch
	// walk into writers so linear/tree loss accounting matches unflagged conversion.
	inactiveBranch    int
	unresolvedParents int
	// unpaired counts the result occurrences this selection carries with no link the read established:
	// a result whose call the read could not name, or whose call's record the summary replaced. The
	// writer counts them under its unpaired-result category rather than dropping them in silence. Both
	// fields are the zero value on every selection that is not a summary's.
	unpaired int
}

// recordCarriesNothing answers whether a required record's plan leaves a writer nothing to hold: no
// recorded call, no result the read links to a call, no recorded reasoning trace and no dialogue text the
// one shared rule establishes (dialogueOf; an explicitly empty projection included, and exact, so
// whitespace bytes count as text that travels to the writer's own whitespace rule). A record with
// nothing to hold is explicitly omitted -- planned omit, its decision keeping the requirement the
// selection gave it, its ordinal counted in the report's excluded class -- because a plan that emitted
// it would hand a writer an empty container (D3): a record crosses the seam only where at least one of
// its own occurrences does. Recording a trace keeps the record required where the plan emits it on a
// target that holds a plaintext trace, and a linked result keeps it wherever the read answered the link.
func recordCarriesNothing(message Message, linkedResult bool) bool {
	if len(message.ToolCalls) > 0 || linkedResult {
		return false
	}
	if strings.TrimSpace(message.Thinking) != "" {
		return false
	}
	return dialogueOf(message).Text == ""
}

// reasoningOnlyRecord answers whether a record's whole content is one plaintext reasoning trace: no
// recorded call or result, a trace, and an empty dialogue the read answered. A compaction boundary is
// never one, whatever its fields carry: every writer handles the boundary first, so treating it as a
// trace-only row would withhold a record the writer does emit.
func reasoningOnlyRecord(message Message) bool {
	if message.IsCompactBoundary {
		return false
	}
	dialogue := dialogueOf(message)
	return len(message.ToolCalls) == 0 && len(message.ToolResults) == 0 &&
		strings.TrimSpace(message.Thinking) != "" && strings.TrimSpace(dialogue.Text) == "" &&
		dialogue.State != dialogueUnestablished
}

// assistantReasoningOnlyRecord narrows reasoningOnlyRecord to the role whose trace a target can hold as a
// block of the message that produced it (Pi, OMP and OpenCode): Codex and Claude keep no trace row at
// all, and no target has a shape for another role's trace.
func assistantReasoningOnlyRecord(message Message) bool {
	return reasoningOnlyRecord(message) && parser.RoleType(message.Role) == parser.RoleAssistant
}

// invocationUnit answers the call occurrence one recorded call row stands for: the row itself, or the
// first row of the group the reader projected one invocation into (a Codex multi-file apply_patch). The
// writer coalesces the same group, so a projection is never counted as a second call.
func invocationUnit(record boundRecord, call int) callOccurrence {
	if call >= 0 && call < len(record.callUnits) && record.callUnits[call].Record.occurrence != nil {
		return record.callUnits[call]
	}
	return callOccurrence{Record: record.id, Call: call}
}

// selectWasExplicit answers whether --select named the carried records. A closed selection minted by an
// earlier stage of the same run is the unflagged lowering's own, so a later stage reads that stage's
// document without treating its selection as a specification: no requirement column, no exclusion the
// caller never asked for, and the same losses the unflagged walk reports.
func selectWasExplicit(opts ContinueOptions) bool {
	return opts.Selection != nil
}

// implicitStream is the unflagged run's own delivered set, which every transform that runs without
// --select reproduces: the records the read's line carries, the ones a linear target lowers on that line,
// and none a target holds no record for. Every such transform composes this same set, so no stage's
// closure can depend on which stage ran before it and each reports the losses the unflagged walk reports.
type implicitStream struct {
	binding           boundSource
	positions         []int
	withheld          []Message
	inactiveBranch    int
	unresolvedParents int
}

func implicitStreamOf(
	stream Conversation, route targetRoute, delivery summaryDelivery,
) (implicitStream, error) {
	implicit := implicitStream{binding: keepAll(stream)}
	positions := allPositions(implicit.binding)
	var err error
	if positions, implicit.inactiveBranch, err = summaryLinePositions(implicit.binding, positions); err != nil {
		return implicitStream{}, err
	}
	if route.Name == TargetCodex || route.Name == TargetOpenCode {
		var linear int
		positions, linear, implicit.unresolvedParents = summaryLinearInactivePositions(
			stream, implicit.binding, positions)
		implicit.inactiveBranch += linear
	}
	if positions, implicit.withheld, err = summaryDeliverablePositions(
		implicit.binding, implicit.binding.recordHandles(), positions, delivery); err != nil {
		return implicitStream{}, err
	}
	implicit.positions = positions
	return implicit, nil
}

// selectFrom applies one selection specification to a read conversation: it runs the keep-all pass over
// the document, resolves the specification against the ordinal values the read supplied, and answers the
// closed selection and its report, or a refusal. It is pure -- no I/O, no clock, no globals -- and
// matches ordinal values, never positions and never a target's post-write numbering.
//
// One recorded structure is carried whole or not at all; a split pair is refused by name under strict.
// A linked pair the read ordered result-before-call is refused by name in both arms: no stream that keeps
// the read's own order can hold it (ErrUnrepresentableOrder). A result the read links to no call is
// explicitly omitted and counted, never inferred into a pair, and a required record whose plan holds
// nothing (recordCarriesNothing) is explicitly omitted rather than delivered as an empty container; a
// carried call with no linked result is the source's own undischarged state and is counted.
func selectFrom(conversation Conversation, spec string, strict bool) (closedSelection, SelectionReport, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return closedSelection{}, SelectionReport{}, emptySelectionRefusal()
	}
	regions, err := parseSelectionSpec(trimmed)
	if err != nil {
		return closedSelection{}, SelectionReport{}, err
	}
	binding := keepAll(conversation)
	handles := binding.recordHandles()
	if len(handles) == 0 {
		return closedSelection{}, SelectionReport{}, fmt.Errorf(
			"%w: the read returned no records, so a specification has no ordinal to name", ErrBadSelection)
	}
	records := make([]boundRecord, len(handles))
	ordinals := make([]int, len(handles))
	recordIndex := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		record, held := binding.record(handle)
		if !held {
			return closedSelection{}, SelectionReport{}, errBindingGap
		}
		records[index] = record
		ordinals[index] = record.message.Ordinal
		recordIndex[handle] = index
	}
	space := ordinalSpaceOf(ordinals)
	spelled := strings.Join(spellOrdinalRuns(ordinals), ",")
	if err := checkSelectionRegions(regions, space, spelled); err != nil {
		return closedSelection{}, SelectionReport{}, err
	}

	selected := make([]bool, len(records))
	selectedCount := 0
	for index, ordinal := range ordinals {
		if regionsName(regions, ordinal) {
			selected[index] = true
			selectedCount++
		}
	}
	if selectedCount == 0 {
		return closedSelection{}, SelectionReport{}, fmt.Errorf(
			"%w: every ordinal the specification names falls between the read's own ordinal values "+
				"(%s), so no record would be carried", ErrBadSelection, spelled)
	}

	// The read's own links, gathered once from the binding in the read's own order (records first to
	// last, each record's results in their own order): the closure's obligations and the undischarged
	// count read this one gathering, so they cannot disagree about which call a result answers.
	type linkedResult struct {
		record int
		handle resultHandle
		facts  resultFacts
	}
	var linked []linkedResult
	linkedResultCarrier := make([]bool, len(records))
	for index := range records {
		for _, handle := range records[index].results {
			facts, held := binding.result(handle)
			if !held {
				return closedSelection{}, SelectionReport{}, errBindingGap
			}
			linked = append(linked, linkedResult{record: index, handle: handle, facts: facts})
			if facts.Linked {
				linkedResultCarrier[index] = true
			}
		}
	}
	callIndexOf := func(call callOccurrence) (int, bool) {
		index, ok := recordIndex[call.Record]
		return index, ok
	}

	if strict {
		for _, occurrence := range linked {
			if !occurrence.facts.Linked {
				continue
			}
			callIndex, ok := callIndexOf(occurrence.facts.Call)
			if !ok {
				return closedSelection{}, SelectionReport{}, errBindingGap
			}
			if selected[callIndex] == selected[occurrence.record] {
				continue
			}
			return closedSelection{}, SelectionReport{}, strictSplitRefusal{
				source:        binding,
				call:          occurrence.facts.Call,
				result:        occurrence.handle,
				callOrdinal:   ordinals[callIndex],
				resultOrdinal: ordinals[occurrence.record],
				selectedCall:  selected[callIndex],
			}
		}
	}

	required := append([]bool(nil), selected...)
	pulledBy := make([]int, len(records))
	for index := range pulledBy {
		pulledBy[index] = -1
	}
	for changed := true; changed; {
		changed = false
		for _, occurrence := range linked {
			if !occurrence.facts.Linked {
				continue
			}
			callIndex, ok := callIndexOf(occurrence.facts.Call)
			if !ok {
				return closedSelection{}, SelectionReport{}, errBindingGap
			}
			switch {
			case required[occurrence.record] && !required[callIndex]:
				required[callIndex] = true
				if pulledBy[callIndex] < 0 {
					pulledBy[callIndex] = ordinals[occurrence.record]
				}
				changed = true
			case required[callIndex] && !required[occurrence.record]:
				required[occurrence.record] = true
				if pulledBy[occurrence.record] < 0 {
					pulledBy[occurrence.record] = ordinals[callIndex]
				}
				changed = true
			}
		}
	}
	// A linked pair the read ordered result-before-call cannot cross as a unit: the carried records keep
	// the read's own order, and a result standing before its call is exactly the adjacency no target
	// holds. Both arms refuse the whole selection by name; moving the call up or dropping a side would
	// state something the read did not.
	for _, occurrence := range linked {
		if !occurrence.facts.Linked || !required[occurrence.record] {
			continue
		}
		callIndex, ok := callIndexOf(occurrence.facts.Call)
		if !ok {
			return closedSelection{}, SelectionReport{}, errBindingGap
		}
		if callIndex > occurrence.record {
			return closedSelection{}, SelectionReport{}, unrepresentableOrderRefusal{
				source:        binding,
				call:          occurrence.facts.Call,
				result:        occurrence.handle,
				callOrdinal:   ordinals[callIndex],
				resultOrdinal: ordinals[occurrence.record],
			}
		}
	}
	delivered := append([]bool(nil), required...)
	for index := range records {
		if delivered[index] && recordCarriesNothing(records[index].message, linkedResultCarrier[index]) {
			delivered[index] = false
		}
	}

	product := closedSelection{binding: binding}
	var includedOrdinals, excludedOrdinals []int
	var necessities []SelectionNecessity
	for index := range records {
		switch {
		case !delivered[index]:
			excludedOrdinals = append(excludedOrdinals, ordinals[index])
		case selected[index]:
			includedOrdinals = append(includedOrdinals, ordinals[index])
			product.records = append(product.records, closedRecord{
				id: records[index].id, message: records[index].message,
				requirement: requirementSelected, pulledBy: -1,
			})
		default:
			product.records = append(product.records, closedRecord{
				id: records[index].id, message: records[index].message,
				requirement: requirementCounterpart, pulledBy: pulledBy[index],
			})
			necessities = append(necessities, SelectionNecessity{
				Ordinal: ordinals[index], PulledBy: pulledBy[index],
			})
		}
	}
	for _, occurrence := range linked {
		if !occurrence.facts.Linked {
			continue
		}
		callIndex, ok := callIndexOf(occurrence.facts.Call)
		if !ok {
			return closedSelection{}, SelectionReport{}, errBindingGap
		}
		if delivered[occurrence.record] && delivered[callIndex] {
			product.units = append(product.units, closedUnit{
				call: occurrence.facts.Call, result: occurrence.handle,
			})
		}
	}

	answered := make(map[callOccurrence]bool)
	for _, occurrence := range linked {
		if occurrence.facts.Linked {
			answered[occurrence.facts.Call] = true
		}
	}
	var undischargedOrdinals, unpairedOrdinals []int
	undischargedCount, unpairedCount := 0, 0
	for index := range records {
		if !delivered[index] {
			continue
		}
		for callIndex := range records[index].message.ToolCalls {
			call := callOccurrence{Record: records[index].id, Call: callIndex}
			if unit := invocationUnit(records[index], callIndex); unit.Call != callIndex {
				// A later row of one invocation the reader projected into several (a multi-file
				// apply_patch), not a second call.
				continue
			}
			if !answered[call] {
				undischargedCount++
				undischargedOrdinals = append(undischargedOrdinals, ordinals[index])
			}
		}
	}
	for index := range records {
		recordEstablished := establishedOccurrence{
			Identity:     records[index].facts.Identity,
			Attributed:   records[index].facts.Attributed,
			OnSourceLine: records[index].facts.OnLine,
			OnLineKnown:  records[index].facts.OnLineKnown,
		}
		requirement := requirementNotRequired
		planned := planOmit
		if required[index] {
			if selected[index] {
				requirement = requirementSelected
			} else {
				requirement = requirementCounterpart
			}
		}
		if delivered[index] {
			planned = planEmit
		}
		product.decisions = append(product.decisions, selectionDecision{
			kind: occurrenceRecord, record: records[index].id, ordinal: ordinals[index],
			established: recordEstablished, required: requirement, planned: planned,
		})
		for callIndex := range records[index].message.ToolCalls {
			callPlan := planned
			if invocationUnit(records[index], callIndex).Call != callIndex {
				// A projection's later row is not its own call; the unit's head crosses.
				callPlan = planOmit
			}
			product.decisions = append(product.decisions, selectionDecision{
				kind: occurrenceCall, record: records[index].id, call: callIndex, ordinal: ordinals[index],
				established: recordEstablished, required: requirement, planned: callPlan,
			})
		}
		for _, handle := range records[index].results {
			facts, held := binding.result(handle)
			if !held {
				return closedSelection{}, SelectionReport{}, errBindingGap
			}
			resultEstablished := recordEstablished
			resultEstablished.Call, resultEstablished.Linked = facts.Call, facts.Linked
			resultEstablished.Status, resultEstablished.StatusStated = facts.Status, facts.Stated
			resultPlanned := planOmit
			if delivered[index] && facts.Linked {
				resultPlanned = planEmit
			}
			product.decisions = append(product.decisions, selectionDecision{
				kind: occurrenceResult, record: records[index].id, result: handle, ordinal: ordinals[index],
				established: resultEstablished, required: requirement, planned: resultPlanned,
			})
			if !facts.Linked && required[index] {
				unpairedCount++
				unpairedOrdinals = append(unpairedOrdinals, ordinals[index])
			}
		}
	}

	report := SelectionReport{
		Spec:   trimmed,
		Strict: strict,
		Space:  space,
		Included: SelectionClass{
			Count:   len(includedOrdinals),
			Regions: spellOrdinalRuns(includedOrdinals),
		},
		Excluded: SelectionClass{
			Count:   len(excludedOrdinals),
			Regions: spellOrdinalRuns(excludedOrdinals),
		},
		NecessitiesAdded: SelectionNecessities{Count: len(necessities), Added: necessities},
		CallsUndischarged: SelectionClass{
			Count:   undischargedCount,
			Regions: spellOrdinalRuns(undischargedOrdinals),
		},
		UnpairedToolResults: SelectionClass{
			Count:   unpairedCount,
			Regions: spellOrdinalRuns(unpairedOrdinals),
		},
	}
	return product, report, nil
}

var errBindingGap = errors.New("the read's binding did not answer its own occurrence")

// strictSplitRefusal is ErrStrictSelection as a value: the pair the strict arm refuses, named by both
// occurrences -- the call occurrence (the handle the pass minted for its carrier, and the call's index)
// and the result occurrence (its own handle), both resolvable against the pass the refusal carries --
// beside the ordinals the refusal's sentence quotes. Both occurrences are named because the pair, not
// either record, is what the strict arm refuses: "this record produced history" cannot prove "this pair
// survived".
type strictSplitRefusal struct {
	source        boundSource
	call          callOccurrence
	result        resultHandle
	callOrdinal   int
	resultOrdinal int
	selectedCall  bool
}

func (e strictSplitRefusal) Error() string {
	side := "the call is selected and the result that answers it is not"
	if !e.selectedCall {
		side = "the result is selected and the call that answers it is not"
	}
	return fmt.Sprintf(
		"%s: %s: the tool call recorded at ordinal %d and the result recorded at ordinal %d that "+
			"answers it are one recorded structure, and --strict-selection refuses the pair rather than "+
			"carrying the counterpart; name a region that holds both records, or drop --strict-selection",
		ErrStrictSelection, side, e.callOrdinal, e.resultOrdinal)
}

func (e strictSplitRefusal) Unwrap() error { return ErrStrictSelection }

// unrepresentableOrderRefusal is ErrUnrepresentableOrder as a value: the pair the closure refuses, named
// by both occurrences -- the call occurrence (the handle the pass minted for its carrier, and the call's
// index) and the result occurrence (its own handle), both resolvable against the pass the refusal
// carries -- beside the ordinals the refusal's sentence quotes.
type unrepresentableOrderRefusal struct {
	source        boundSource
	call          callOccurrence
	result        resultHandle
	callOrdinal   int
	resultOrdinal int
}

func (e unrepresentableOrderRefusal) Error() string {
	return fmt.Sprintf(
		"%s: the tool call recorded at ordinal %d and the result recorded at ordinal %d that answers it "+
			"are one recorded structure, and the read's own order holds the result's record before the "+
			"call's: no stream that keeps the read's own order can hold the pair, so the whole selection "+
			"is refused; name a region that carries neither record",
		ErrUnrepresentableOrder, e.callOrdinal, e.resultOrdinal)
}

func (e unrepresentableOrderRefusal) Unwrap() error { return ErrUnrepresentableOrder }

// emptySelectionRefusal words the refusal for an empty specification: the flag's presence with nothing
// to act on is a request the caller has to complete, not the flag's absence.
func emptySelectionRefusal() error {
	return fmt.Errorf(
		"%w: the specification is empty: name the ordinal values to carry, as regions like 0-5,9,12-",
		ErrBadSelection)
}

// selectionRegion is one parsed region of a specification: a closed range of ordinal values (First..Last,
// both inclusive) or an open one (First and every higher ordinal the read holds).
type selectionRegion struct {
	first int
	open  bool
	last  int
}

func (r selectionRegion) names(ordinal int) bool {
	if ordinal < r.first {
		return false
	}
	return r.open || ordinal <= r.last
}

// overlaps answers whether two regions name a common ordinal value. An open region names every ordinal
// at or above its first, so it overlaps a region at or above its own first in turn -- a test on the
// regions themselves, not on the ordinals a read happens to hold, because `1-3,3` names 3 twice whether
// or not the read recorded an ordinal 3.
func (r selectionRegion) overlaps(other selectionRegion) bool {
	high := func(region selectionRegion) int {
		if region.open {
			return math.MaxInt
		}
		return region.last
	}
	return r.first <= high(other) && other.first <= high(r)
}

// spell writes one region with the specification's own grammar: `n`, `n-m` or `n-`.
func (r selectionRegion) spell() string {
	switch {
	case r.open:
		return strconv.Itoa(r.first) + "-"
	case r.first == r.last:
		return strconv.Itoa(r.first)
	default:
		return strconv.Itoa(r.first) + "-" + strconv.Itoa(r.last)
	}
}

// parseSelectionSpec reads one specification: regions separated by commas, each an ordinal value, a
// closed range `n-m` or an open one `n-`. It is the whole grammar -- no density, no turn shorthand, no
// content selection -- and every refusal is ErrBadSelection in the words a caller can act on. The
// duplicate-region refusal is part of this step because it is a property of the specification's own
// regions and of nothing the read holds, so the same sentence is answered whether or not a source can be
// read at all, rather than masked as a source failure.
func parseSelectionSpec(spec string) ([]selectionRegion, error) {
	var regions []selectionRegion
	for _, token := range strings.Split(spec, ",") {
		text := strings.TrimSpace(token)
		if text == "" {
			return nil, fmt.Errorf(
				"%w: the specification %q holds an empty region; regions are ordinal values and ranges "+
					"separated by commas (for example 0-5,9,12-)", ErrBadSelection, spec)
		}
		region, err := parseSelectionRegion(text)
		if err != nil {
			return nil, err
		}
		for _, previous := range regions {
			if region.overlaps(previous) {
				return nil, fmt.Errorf(
					"%w: the region %q names an ordinal the region %q already names; a specification "+
						"names each ordinal once", ErrBadSelection, region.spell(), previous.spell())
			}
		}
		regions = append(regions, region)
	}
	return regions, nil
}

func parseSelectionRegion(token string) (selectionRegion, error) {
	parts := strings.Split(token, "-")
	switch len(parts) {
	case 1:
		value, err := selectionOrdinal(token)
		if err != nil {
			return selectionRegion{}, err
		}
		return selectionRegion{first: value, last: value}, nil
	case 2:
		first, err := selectionOrdinal(parts[0])
		if err != nil {
			return selectionRegion{}, err
		}
		if strings.TrimSpace(parts[1]) == "" {
			return selectionRegion{first: first, open: true}, nil
		}
		last, err := selectionOrdinal(parts[1])
		if err != nil {
			return selectionRegion{}, err
		}
		if last < first {
			return selectionRegion{}, fmt.Errorf(
				"%w: the region %q runs backwards: a region's first ordinal has to be at or below its "+
					"last", ErrBadSelection, token)
		}
		return selectionRegion{first: first, last: last}, nil
	default:
		return selectionRegion{}, fmt.Errorf(
			"%w: %q is not a region: a region is an ordinal value, a closed range n-m or an open range "+
				"n-", ErrBadSelection, token)
	}
}

func selectionOrdinal(text string) (int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.Trim(trimmed, "0123456789") != "" {
		return 0, fmt.Errorf(
			"%w: %q is not an ordinal value: a specification names the read's own ordinal values, which "+
				"are whole numbers, as values and ranges (for example 0-5,9,12-)", ErrBadSelection, text)
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("%w: %q is not an ordinal value this build can read (%v)",
			ErrBadSelection, text, err)
	}
	return value, nil
}

// checkSelectionRegions refuses a specification against the space the read produced: a region's named
// ordinal values have to lie inside the range the space spans (Min..Max) -- both ends of a closed range,
// an open range's own first. A value inside that range the read recorded no record at is the read's own,
// and a region spanning it is honoured over the records it names. An open region carries no upper number,
// so its own first is what is checked: `n-` is fine whenever n is within the space and selects from n
// through the highest ordinal present, while `0-` on a space of 1..5 is refused naming the space rather
// than read as "from the beginning". spelled is the space's own ordinal values as regions, which a
// refusal quotes instead of a min..max range that would claim values the read never recorded.
func checkSelectionRegions(regions []selectionRegion, space OrdinalSpace, spelled string) error {
	for _, region := range regions {
		if err := checkSelectionOrdinal(region.first, space, spelled); err != nil {
			return err
		}
		if !region.open {
			if err := checkSelectionOrdinal(region.last, space, spelled); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkSelectionOrdinal refuses one ordinal value below the space's minimum or above its maximum, naming
// the space.
func checkSelectionOrdinal(ordinal int, space OrdinalSpace, spelled string) error {
	if ordinal >= space.Min && ordinal <= space.Max {
		return nil
	}
	return fmt.Errorf(
		"%w: the selection names ordinal %d, which the read's own ordinals do not hold: the read "+
			"returned %d record(s) at ordinals %s, and a specification names values from that space",
		ErrBadSelection, ordinal, space.Records, spelled)
}

func regionsName(regions []selectionRegion, ordinal int) bool {
	for _, region := range regions {
		if region.names(ordinal) {
			return true
		}
	}
	return false
}

func ordinalSpaceOf(ordinals []int) OrdinalSpace {
	space := OrdinalSpace{Records: len(ordinals)}
	if len(ordinals) == 0 {
		return space
	}
	space.Min = ordinals[0]
	space.Max = ordinals[0]
	for _, ordinal := range ordinals {
		if ordinal < space.Min {
			space.Min = ordinal
		}
		if ordinal > space.Max {
			space.Max = ordinal
		}
	}
	sorted := append([]int(nil), ordinals...)
	sort.Ints(sorted)
	distinct := 0
	for index, value := range sorted {
		if index == 0 || value != sorted[index-1] {
			distinct++
		}
	}
	space.Contiguous = space.Max-space.Min+1 == distinct
	return space
}

// spellOrdinalRuns writes ordinal values as regions with the specification's own grammar, sorted and
// deduplicated by construction: a contiguous run becomes `a-b` and a lone value `n`.
func spellOrdinalRuns(values []int) []string {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]int(nil), values...)
	sort.Ints(sorted)
	regions := []string{}
	start, end := sorted[0], sorted[0]
	flush := func() {
		if start == end {
			regions = append(regions, strconv.Itoa(start))
			return
		}
		regions = append(regions, strconv.Itoa(start)+"-"+strconv.Itoa(end))
	}
	for _, value := range sorted[1:] {
		if value == end || value == end+1 {
			end = value
			continue
		}
		flush()
		start, end = value, value
	}
	flush()
	return regions
}
