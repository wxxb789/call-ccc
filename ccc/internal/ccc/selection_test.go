package ccc

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

// selectionPairConversation is the smallest recorded invocation: a call on one record and the result
// that answers it on the next, with a recorded status. The provider is the characterized one and the
// provenance is the source's own, so the binding establishes the link.
func selectionPairConversation() Conversation {
	return testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
			SourceUUID: "c2",
			ToolCalls:  []ToolCall{{ToolUseID: "toolu_pair", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r3",
			ToolResults: []ToolResult{{ToolUseID: "toolu_pair", Status: "errored", ContentRaw: "boom"}}},
	)
}

func arbitraryConversationWithOrdinals(ordinals ...int) Conversation {
	messages := make([]Message, 0, len(ordinals))
	for index, ordinal := range ordinals {
		messages = append(messages, Message{
			Ordinal: ordinal, Role: "user", Dialogue: "record", DialogueProjected: true,
			SourceUUID: "record-" + string(rune('a'+index)),
		})
	}
	return testConversation(messages...)
}

func selectionCarriedOrdinals(product closedSelection) []int {
	ordinals := make([]int, 0, len(product.records))
	for _, record := range product.records {
		ordinals = append(ordinals, record.message.Ordinal)
	}
	return ordinals
}

func selectionDecisionsOf(t *testing.T, product closedSelection, kind occurrenceKind, ordinal int) []selectionDecision {
	t.Helper()
	var found []selectionDecision
	for _, decision := range product.decisions {
		if decision.kind == kind && decision.ordinal == ordinal {
			found = append(found, decision)
		}
	}
	return found
}

func selectionRecordDecision(t *testing.T, product closedSelection, ordinal int) selectionDecision {
	t.Helper()
	found := selectionDecisionsOf(t, product, occurrenceRecord, ordinal)
	if len(found) != 1 {
		t.Fatalf("the selection holds %d record decision(s) at ordinal %d, want 1: %+v",
			len(found), ordinal, product.decisions)
	}
	return found[0]
}

// TestSelectMatchesTheOrdinalValuesTheReadSupplied is D1's positive arm: the selection matches the
// ordinal values the read supplied -- including a space that does not start at 0 and one with gaps --
// never positions in the read and never the target's post-write numbering.
func TestSelectMatchesTheOrdinalValuesTheReadSupplied(t *testing.T) {
	zeroBased := arbitraryConversationWithOrdinals(0, 1, 2, 3, 4)
	product, report, err := selectFrom(zeroBased, "1-3", false)
	if err != nil {
		t.Fatalf("selecting 1-3 of a 0..4 space: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("carried ordinals = %v, want the spec's own values", got)
	}
	wantSpace := OrdinalSpace{Min: 0, Max: 4, Records: 5, Contiguous: true}
	if report.Space != wantSpace {
		t.Errorf("ordinal space = %+v, want %+v", report.Space, wantSpace)
	}
	if report.Included.Count != 3 || !reflect.DeepEqual(report.Included.Regions, []string{"1-3"}) {
		t.Errorf("included = %+v, want the three selected records at 1-3", report.Included)
	}
	if report.Excluded.Count != 2 || !reflect.DeepEqual(report.Excluded.Regions, []string{"0", "4"}) {
		t.Errorf("excluded = %+v, want the two records at 0 and 4", report.Excluded)
	}
	if report.NecessitiesAdded.Count != 0 || len(report.NecessitiesAdded.Added) != 0 {
		t.Errorf("necessities_added = %+v, want none for a pair-free read", report.NecessitiesAdded)
	}

	// Shelley's measured shape: the read preserved the source's own values 1..5, so a position-written
	// spec (`0`) names no record and its refusal states the space instead of reading it as "the first".
	shelley := arbitraryConversationWithOrdinals(1, 2, 3, 4, 5)
	product, report, err = selectFrom(shelley, "1-5", false)
	if err != nil {
		t.Fatalf("selecting 1-5 of a 1..5 space: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Errorf("carried ordinals = %v, want all five", got)
	}
	if report.Space.Min != 1 || report.Space.Max != 5 || !report.Space.Contiguous {
		t.Errorf("ordinal space = %+v, want 1..5 contiguous", report.Space)
	}
	for _, spec := range []string{"0", "0-"} {
		if _, _, err := selectFrom(shelley, spec, false); !errors.Is(err, ErrBadSelection) {
			t.Errorf("Select(%q) on a 1..5 space: err = %v, want ErrBadSelection", spec, err)
		} else if !strings.Contains(err.Error(), "ordinals 1-5") {
			t.Errorf("Select(%q)'s refusal does not name the space: %v", spec, err)
		}
	}

	// A gapped space: the values are the read's own, and a spec that names the hole refuses (below)
	// while one that spans it carries exactly the records the read holds.
	gapped := arbitraryConversationWithOrdinals(0, 2, 5)
	product, report, err = selectFrom(gapped, "0-5", false)
	if err != nil {
		t.Fatalf("selecting 0-5 of a 0,2,5 space: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{0, 2, 5}) {
		t.Errorf("carried ordinals = %v, want the three records the read holds", got)
	}
	if report.Space.Contiguous {
		t.Errorf("a gapped space is reported contiguous: %+v", report.Space)
	}

	// The specification's regions are a union: each region contributes its own values, and the open
	// region contributes every value from its first up. The expectations are literal, not re-derived
	// through the production parser, so a matcher that stays self-consistent cannot co-mutate them.
	for _, arm := range []struct {
		spec        string
		want        []int
		wantRegions []string
	}{
		{spec: "2,5", want: []int{2, 5}, wantRegions: []string{"2", "5"}},
		{spec: "2-", want: []int{2, 5}, wantRegions: []string{"2", "5"}},
		{spec: "0-", want: []int{0, 2, 5}, wantRegions: []string{"0", "2", "5"}},
	} {
		product, report, err := selectFrom(gapped, arm.spec, false)
		if err != nil {
			t.Fatalf("selecting %q of a 0,2,5 space: %v", arm.spec, err)
		}
		if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, arm.want) {
			t.Errorf("selecting %q carried ordinals %v, want %v", arm.spec, got, arm.want)
		}
		if report.Included.Count != len(arm.want) ||
			!reflect.DeepEqual(report.Included.Regions, arm.wantRegions) {
			t.Errorf("selecting %q: included = %+v, want %d record(s) as %v",
				arm.spec, report.Included, len(arm.want), arm.wantRegions)
		}
	}
}

// TestSelectRefusesABadSpecificationByName is D1's malformed arm: every ill-formed specification is
// refused with the core's own sentence (ErrBadSelection), and the refusal is the specification's own --
// it is answered for an empty read too, before the read is consulted.
func TestSelectRefusesABadSpecificationByName(t *testing.T) {
	conversation := arbitraryConversationWithOrdinals(0, 1, 2)
	cases := []struct {
		spec string
		want string
	}{
		{"", "the specification is empty"},
		{"   ", "the specification is empty"},
		{"1,,2", "empty region"},
		{"1,", "empty region"},
		{"x", "is not an ordinal value"},
		{"1-a", "is not an ordinal value"},
		{"1.5", "is not an ordinal value"},
		{"-1", "is not an ordinal value"},
		{"1-2-3", "is not a region"},
		{"5-3", "runs backwards"},
		{"1-3,3", "names each ordinal once"},
		{"1-2,2-4", "names each ordinal once"},
		{"2,1-3", "names each ordinal once"},
	}
	for _, testCase := range cases {
		_, _, err := selectFrom(conversation, testCase.spec, false)
		if !errors.Is(err, ErrBadSelection) {
			t.Errorf("Select(%q): err = %v, want ErrBadSelection", testCase.spec, err)
			continue
		}
		if errors.Is(err, ErrStrictSelection) {
			t.Errorf("Select(%q) answered the strict refusal for a malformed spec: %v", testCase.spec, err)
		}
		if !strings.Contains(err.Error(), testCase.want) {
			t.Errorf("Select(%q)'s refusal does not say %q: %v", testCase.spec, testCase.want, err)
		}
	}
	// The grammar is the specification's own: a malformed spec on a read with no records is answered as
	// the malformed spec, not as the empty read.
	if _, _, err := selectFrom(Conversation{}, "x", false); !errors.Is(err, ErrBadSelection) ||
		!strings.Contains(err.Error(), "is not an ordinal value") {
		t.Errorf("a malformed spec on an empty read: err = %v, want the grammar's own refusal", err)
	}
}

// TestSelectRefusesAnOrdinalOutsideTheReadsSpace is D1's second refusal: a literal ordinal below the
// minimum or above the maximum is refused naming the space the read produced.
func TestSelectRefusesAnOrdinalOutsideTheReadsSpace(t *testing.T) {
	conversation := arbitraryConversationWithOrdinals(0, 1, 2)
	for _, spec := range []string{"3", "9", "3-", "0-9", "-9"} {
		_, _, err := selectFrom(conversation, spec, false)
		if !errors.Is(err, ErrBadSelection) {
			t.Errorf("Select(%q): err = %v, want ErrBadSelection", spec, err)
			continue
		}
		want := "returned 3 record(s) at ordinals 0-2"
		if spec == "-9" {
			want = "is not an ordinal value"
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Select(%q)'s refusal does not say %q: %v", spec, want, err)
		}
	}
}

// TestSelectRefusesASpecThatSelectsNothing is D1's third refusal: a well-formed, in-space spec whose
// ordinals all fall in a gap is refused naming the same space, rather than carrying no record.
func TestSelectRefusesASpecThatSelectsNothing(t *testing.T) {
	conversation := arbitraryConversationWithOrdinals(0, 2, 5)
	for _, spec := range []string{"1", "3", "4"} {
		_, _, err := selectFrom(conversation, spec, false)
		if !errors.Is(err, ErrBadSelection) {
			t.Errorf("Select(%q): err = %v, want ErrBadSelection", spec, err)
			continue
		}
		if !strings.Contains(err.Error(), "no record would be carried") {
			t.Errorf("Select(%q)'s refusal does not say nothing would be carried: %v", spec, err)
		}
		if !strings.Contains(err.Error(), "0,2,5") {
			t.Errorf("Select(%q)'s refusal does not spell the space's own values: %v", spec, err)
		}
	}
}

func TestSelectRefusesAReadWithNoRecords(t *testing.T) {
	_, _, err := selectFrom(Conversation{}, "0", false)
	if !errors.Is(err, ErrBadSelection) || !strings.Contains(err.Error(), "no records") {
		t.Errorf("Select(0) on an empty read: err = %v, want the empty-read refusal", err)
	}
}

// TestOrdinalSpaceCountsDistinctValues pins the space's contiguity over the distinct ordinal values the
// read supplied: a repeated value adds no width and hides no gap, Records stays the occurrence count. The
// expectations are literal, so a rule that compares the width with the occurrences (which reports
// `0,1,2,2` gapped and `0,2,2` gapless) turns the whole-struct comparison red.
func TestOrdinalSpaceCountsDistinctValues(t *testing.T) {
	cases := []struct {
		name     string
		ordinals []int
		want     OrdinalSpace
	}{
		{name: "consecutive values", ordinals: []int{0, 1, 2},
			want: OrdinalSpace{Min: 0, Max: 2, Records: 3, Contiguous: true}},
		{name: "a nonzero base", ordinals: []int{1, 2, 3, 4, 5},
			want: OrdinalSpace{Min: 1, Max: 5, Records: 5, Contiguous: true}},
		{name: "a duplicate inside a gapless run", ordinals: []int{0, 1, 2, 2},
			want: OrdinalSpace{Min: 0, Max: 2, Records: 4, Contiguous: true}},
		{name: "a duplicate beside a gap", ordinals: []int{0, 2, 2},
			want: OrdinalSpace{Min: 0, Max: 2, Records: 3, Contiguous: false}},
		{name: "a gap", ordinals: []int{0, 2, 5},
			want: OrdinalSpace{Min: 0, Max: 5, Records: 3, Contiguous: false}},
		{name: "a single value", ordinals: []int{7},
			want: OrdinalSpace{Min: 7, Max: 7, Records: 1, Contiguous: true}},
		{name: "one repeated value", ordinals: []int{2, 2},
			want: OrdinalSpace{Min: 2, Max: 2, Records: 2, Contiguous: true}},
		{name: "no values", ordinals: nil, want: OrdinalSpace{}},
	}
	for _, testCase := range cases {
		if got := ordinalSpaceOf(testCase.ordinals); got != testCase.want {
			t.Errorf("%s: ordinalSpaceOf(%v) = %+v, want %+v",
				testCase.name, testCase.ordinals, got, testCase.want)
		}
	}
	// The report states the space of a read that carries a duplicate ordinal and a record beyond it: the
	// values are the read's own, and the duplicate hides no gap.
	product, report, err := selectFrom(arbitraryConversationWithOrdinals(0, 1, 2, 2, 4), "0-4", false)
	if err != nil {
		t.Fatalf("selecting a read with a duplicate ordinal: %v", err)
	}
	if report.Space != (OrdinalSpace{Min: 0, Max: 4, Records: 5, Contiguous: false}) {
		t.Errorf("the report's space = %+v, want the read's own values with the gap at 3", report.Space)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{0, 1, 2, 2, 4}) {
		t.Errorf("carried ordinals = %v, want every record the region names", got)
	}
}

// TestSelectCarriesTheCounterpartOfASeparatedPair is D2/D3's default arm: a selection that separates a
// recorded call from its recorded result carries the counterpart by default, named as a necessity with
// the ordinal that pulled it in, and the obligation names both occurrences -- the call occurrence and
// the result occurrence -- not the records that contain them.
func TestSelectCarriesTheCounterpartOfASeparatedPair(t *testing.T) {
	conversation := selectionPairConversation()
	for _, arm := range []struct {
		spec      string
		selected  int
		necessity SelectionNecessity
	}{
		{spec: "1", selected: 1, necessity: SelectionNecessity{Ordinal: 2, PulledBy: 1}},
		{spec: "2", selected: 2, necessity: SelectionNecessity{Ordinal: 1, PulledBy: 2}},
	} {
		product, report, err := selectFrom(conversation, arm.spec, false)
		if err != nil {
			t.Fatalf("selecting %q: %v", arm.spec, err)
		}
		if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{1, 2}) {
			t.Fatalf("selecting %q carried ordinals %v, want the pair's two records", arm.spec, got)
		}
		if report.Included.Count != 1 || report.Included.Regions[0] != arm.spec {
			t.Errorf("selecting %q: included = %+v, want only the named record", arm.spec, report.Included)
		}
		if report.NecessitiesAdded.Count != 1 || report.NecessitiesAdded.Added[0] != arm.necessity {
			t.Errorf("selecting %q: necessities_added = %+v, want %+v", arm.spec, report.NecessitiesAdded, arm.necessity)
		}
		if report.Excluded.Count != 1 || report.Excluded.Regions[0] != "0" {
			t.Errorf("selecting %q: excluded = %+v, want the record at 0", arm.spec, report.Excluded)
		}
		if len(product.units) != 1 {
			t.Fatalf("selecting %q: %d closed unit(s), want the pair's one: %+v", arm.spec, len(product.units), product.units)
		}
		unit := product.units[0]
		callDecision := selectionDecisionsOf(t, product, occurrenceCall, 1)
		resultDecision := selectionDecisionsOf(t, product, occurrenceResult, 2)
		if len(callDecision) != 1 || len(resultDecision) != 1 {
			t.Fatalf("selecting %q: decisions = %+v, want the call at 1 and the result at 2", arm.spec, product.decisions)
		}
		if unit.call != (callOccurrence{Record: callDecision[0].record, Call: callDecision[0].call}) {
			t.Errorf("selecting %q: the unit's call occurrence = %+v, want the call decision's own %+v",
				arm.spec, unit.call, callDecision[0])
		}
		if unit.result != resultDecision[0].result {
			t.Errorf("selecting %q: the unit's result occurrence = %+v, want the result decision's own %+v",
				arm.spec, unit.result, resultDecision[0].result)
		}
		if callDecision[0].planned != planEmit || resultDecision[0].planned != planEmit {
			t.Errorf("selecting %q: the pair's plans = (%v, %v), want both emitted",
				arm.spec, callDecision[0].planned, resultDecision[0].planned)
		}
		if result := resultDecision[0]; !result.established.Linked ||
			result.established.Status != "errored" || !result.established.StatusStated {
			t.Errorf("selecting %q: the result's established facts = %+v, want the read's own link and status",
				arm.spec, result.established)
		}
		carriedOnly := map[int]selectionRequirement{}
		for _, record := range product.records {
			carriedOnly[record.message.Ordinal] = record.requirement
		}
		wantRequirements := map[int]selectionRequirement{
			arm.selected: requirementSelected, arm.necessity.Ordinal: requirementCounterpart,
		}
		if !reflect.DeepEqual(carriedOnly, wantRequirements) {
			t.Errorf("selecting %q: carried requirements = %+v, want %+v", arm.spec, carriedOnly, wantRequirements)
		}
	}
}

// selectionChainConversation is a chain of two recorded pairs: the call at ordinal 0 is answered by the
// result at ordinal 1, whose record's own call is answered by the result at ordinal 2. Selecting either
// end of the chain carries all three records; an addition's puller is the carried record whose own pair
// required it.
func selectionChainConversation() Conversation {
	return testConversation(
		Message{Ordinal: 0, Role: "assistant", Dialogue: "first call", DialogueProjected: true,
			SourceUUID: "c1", ToolCalls: []ToolCall{{ToolUseID: "toolu_one", Name: "Bash"}}},
		Message{Ordinal: 1, Role: "user", SourceUUID: "r2",
			ToolCalls:   []ToolCall{{ToolUseID: "toolu_two", Name: "Bash"}},
			ToolResults: []ToolResult{{ToolUseID: "toolu_one", Status: "completed", ContentRaw: "one"}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r3",
			ToolResults: []ToolResult{{ToolUseID: "toolu_two", Status: "completed", ContentRaw: "two"}}},
	)
}

// TestSelectClosesAChainOfPairs is the closure's fixed point: a selected call pulls in the record that
// carries its result, which itself carries the next call, which pulls in the next result's record -- and
// each addition names the pair that required it (a chain's puller is the carried record whose own pair
// demanded it, not necessarily a record the specification named).
func TestSelectClosesAChainOfPairs(t *testing.T) {
	conversation := selectionChainConversation()
	product, report, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the chain's first record: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Fatalf("carried ordinals = %v, want the whole chain", got)
	}
	want := []SelectionNecessity{{Ordinal: 1, PulledBy: 0}, {Ordinal: 2, PulledBy: 1}}
	if report.NecessitiesAdded.Count != 2 || !reflect.DeepEqual(report.NecessitiesAdded.Added, want) {
		t.Errorf("necessities_added = %+v, want %+v", report.NecessitiesAdded, want)
	}
	if len(product.units) != 2 {
		t.Errorf("%d closed unit(s), want one per recorded pair: %+v", len(product.units), product.units)
	}
	for _, unit := range product.units {
		found := false
		for _, decision := range product.decisions {
			if decision.kind != occurrenceCall || decision.record != unit.call.Record || decision.call != unit.call.Call {
				continue
			}
			found = true
			if decision.planned != planEmit {
				t.Errorf("the unit %+v names a call whose decision is not emitted: %+v", unit, decision)
			}
		}
		if !found {
			t.Errorf("the unit %+v names a call with no decision", unit)
		}
	}
}

// TestSelectClosesAChainFromItsLastRecord is the fixed point read backwards, and the exact unit
// conservation: the last record is selected, so the additions propagate against the read's own order --
// a closure that swept the links once leaves the chain's first record behind -- and the units are
// compared as the exact (call occurrence, result occurrence) pairs the binding holds, including the pair
// both of whose records the specification named.
func TestSelectClosesAChainFromItsLastRecord(t *testing.T) {
	conversation := selectionChainConversation()
	product, report, err := selectFrom(conversation, "2", false)
	if err != nil {
		t.Fatalf("selecting the chain's last record: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Fatalf("carried ordinals = %v, want the whole chain", got)
	}
	want := []SelectionNecessity{{Ordinal: 0, PulledBy: 1}, {Ordinal: 1, PulledBy: 2}}
	if report.NecessitiesAdded.Count != 2 || !reflect.DeepEqual(report.NecessitiesAdded.Added, want) {
		t.Errorf("necessities_added = %+v, want %+v", report.NecessitiesAdded, want)
	}
	binding := product.binding
	handles := binding.recordHandles()
	if len(handles) != 3 {
		t.Fatalf("the binding holds %d record handle(s), want 3", len(handles))
	}
	first, _ := binding.record(handles[0])
	second, _ := binding.record(handles[1])
	third, _ := binding.record(handles[2])
	wantUnits := []closedUnit{
		{call: callOccurrence{Record: handles[0], Call: 0}, result: second.results[0]},
		{call: callOccurrence{Record: handles[1], Call: 0}, result: third.results[0]},
	}
	if len(product.units) != len(wantUnits) {
		t.Fatalf("%d closed unit(s), want the chain's %d: %+v", len(product.units), len(wantUnits), product.units)
	}
	for _, wantUnit := range wantUnits {
		found := false
		for _, unit := range product.units {
			if unit == wantUnit {
				found = true
			}
		}
		if !found {
			t.Errorf("the closed units %+v hold no unit for the recorded pair %+v", product.units, wantUnit)
		}
	}
	if len(first.message.ToolCalls) != 1 || len(first.results) != 0 {
		t.Fatalf("the arm's first record is not the shape it pins: %+v", first.message)
	}
	if got := product.records[0].requirement; got != requirementCounterpart {
		t.Errorf("the chain's first record's requirement = %v, want the counterpart an addition carries", got)
	}
}

// TestSelectRefusesASeparatedPairUnderStrictSelection is D4: the same valid selection is refused by name
// under strict instead of repaired -- the typed refusal names both occurrences (each by the handle the
// read minted) and both ordinals -- while the default arm of the same selection closes the pair.
func TestSelectRefusesASeparatedPairUnderStrictSelection(t *testing.T) {
	conversation := selectionPairConversation()
	if _, _, err := selectFrom(conversation, "1", false); err != nil {
		t.Fatalf("the default arm of the pair selection must close, not refuse: %v", err)
	}
	for _, arm := range []struct {
		spec          string
		selectedCall  bool
		callOrdinal   int
		resultOrdinal int
	}{
		{spec: "1", selectedCall: true, callOrdinal: 1, resultOrdinal: 2},
		{spec: "2", selectedCall: false, callOrdinal: 1, resultOrdinal: 2},
	} {
		product, report, err := selectFrom(conversation, arm.spec, true)
		if !errors.Is(err, ErrStrictSelection) {
			t.Fatalf("Select(%q, strict): err = %v, want ErrStrictSelection", arm.spec, err)
		}
		if len(product.records) != 0 || len(product.units) != 0 || len(product.decisions) != 0 ||
			report.Included.Count != 0 || report.NecessitiesAdded.Count != 0 {
			t.Errorf("Select(%q, strict) answered a product beside its refusal: %+v, %+v", arm.spec, product, report)
		}
		var refusal strictSplitRefusal
		if !errors.As(err, &refusal) {
			t.Fatalf("Select(%q, strict): err = %v, want the typed refusal naming both occurrences", arm.spec, err)
		}
		if refusal.selectedCall != arm.selectedCall {
			t.Errorf("Select(%q, strict): the refusal says selectedCall = %v", arm.spec, refusal.selectedCall)
		}
		if refusal.callOrdinal != arm.callOrdinal || refusal.resultOrdinal != arm.resultOrdinal {
			t.Errorf("Select(%q, strict): the refusal names ordinals (%d, %d), want (%d, %d)",
				arm.spec, refusal.callOrdinal, refusal.resultOrdinal, arm.callOrdinal, arm.resultOrdinal)
		}
		if refusal.call.Call != 0 || refusal.call.Record.occurrence == nil {
			t.Errorf("Select(%q, strict): the refusal's call occurrence = %+v, want the recorded call at index 0",
				arm.spec, refusal.call)
		}
		if refusal.result.occurrence == nil {
			t.Errorf("Select(%q, strict): the refusal's result occurrence is the zero handle", arm.spec)
		}
		// The refusal names the read's own pair: the occurrence it names for the result is the pass's own
		// result, and that pass links it to exactly the occurrence it names for the call.
		var linkedFacts resultFacts
		for _, handle := range refusal.source.recordHandles() {
			record, _ := refusal.source.record(handle)
			for _, resultHandle := range record.results {
				if resultHandle == refusal.result {
					linkedFacts, _ = refusal.source.result(resultHandle)
				}
			}
		}
		if linkedFacts.Call != refusal.call || !linkedFacts.Linked {
			t.Errorf("Select(%q, strict): the refusal names call %+v, the read links the result to %+v",
				arm.spec, refusal.call, linkedFacts)
		}
		if !strings.Contains(err.Error(), "ordinal 1") || !strings.Contains(err.Error(), "ordinal 2") ||
			!strings.Contains(err.Error(), "name a region that holds both records") {
			t.Errorf("Select(%q, strict)'s sentence does not name the pair and the remedy: %v", arm.spec, err)
		}
	}
}

// TestSelectRefusesAResultThatPrecedesItsCall is the adjacency refusal: the read's own order holds a
// linked result's record before its call's, so no stream that keeps the read's own order can hold the
// pair -- an output standing before the call it answers is exactly the adjacency no target holds -- and
// the whole selection is refused by name, in both arms, before a product exists. A selection that carries
// neither record is no conflict, and a strict split of such a pair answers the strict refusal first.
func TestSelectRefusesAResultThatPrecedesItsCall(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1"},
		Message{Ordinal: 1, Role: "user", SourceUUID: "r2",
			ToolResults: []ToolResult{{ToolUseID: "toolu_rev", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "calling", DialogueProjected: true, SourceUUID: "c3",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_rev", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "after", DialogueProjected: true, SourceUUID: "a4"},
	)
	for _, arm := range []struct {
		spec   string
		strict bool
		why    string
	}{
		{spec: "0-3", why: "the spec names the whole read"},
		{spec: "1", why: "the result's record pulls the call in"},
		{spec: "2", why: "the call's record pulls the result in"},
		{spec: "1-2", strict: true, why: "both records are named, so no side is split"},
	} {
		product, report, err := selectFrom(conversation, arm.spec, arm.strict)
		if !errors.Is(err, ErrUnrepresentableOrder) {
			t.Fatalf("Select(%q, strict=%v), %s: err = %v, want ErrUnrepresentableOrder",
				arm.spec, arm.strict, arm.why, err)
		}
		if errors.Is(err, ErrBadSelection) || errors.Is(err, ErrStrictSelection) {
			t.Errorf("Select(%q, strict=%v) answered a second sentinel: %v", arm.spec, arm.strict, err)
		}
		if len(product.records) != 0 || len(product.units) != 0 || len(product.decisions) != 0 ||
			!reflect.DeepEqual(report, SelectionReport{}) {
			t.Errorf("Select(%q, strict=%v) answered a product beside its refusal: %+v, %+v",
				arm.spec, arm.strict, product, report)
		}
		refusal := assertReversedPairRefusal(t, err)
		if refusal.callOrdinal != 2 || refusal.resultOrdinal != 1 {
			t.Errorf("Select(%q, strict=%v): the refusal names ordinals (%d, %d), want (2, 1)",
				arm.spec, arm.strict, refusal.callOrdinal, refusal.resultOrdinal)
		}
		if !strings.Contains(err.Error(), "ordinal 2") || !strings.Contains(err.Error(), "ordinal 1") {
			t.Errorf("Select(%q, strict=%v)'s sentence does not name the pair's ordinals: %v",
				arm.spec, arm.strict, err)
		}
	}
	if _, _, err := selectFrom(conversation, "1", true); !errors.Is(err, ErrStrictSelection) {
		t.Errorf("Select(1, strict): err = %v, want the strict split refusal for the pair the spec split", err)
	}
	for _, arm := range []struct {
		spec string
		want []int
	}{
		{spec: "0", want: []int{0}},
		{spec: "3", want: []int{3}},
		{spec: "0,3", want: []int{0, 3}},
	} {
		product, _, err := selectFrom(conversation, arm.spec, false)
		if err != nil {
			t.Fatalf("Select(%q), a selection that carries neither side of the reversed pair: %v",
				arm.spec, err)
		}
		if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, arm.want) {
			t.Errorf("Select(%q) carried ordinals %v, want %v", arm.spec, got, arm.want)
		}
	}
}

// TestSelectClosesAPairOnARecordWithNoAttributableIdentity is the 0009b handoff (Q-0009b-05): the read
// recorded the call's id on a record whose identity it did not attribute, and the closure obligation must
// still name this call -- the record's handle does, where a Message identity cannot. The result's record
// carries no identity either, so only the handles can name the pair.
func TestSelectClosesAPairOnARecordWithNoAttributableIdentity(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "toolu_named", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 2, Role: "user",
			ToolResults: []ToolResult{{ToolUseID: "toolu_named", Status: "completed", ContentRaw: "ok"}}},
	)
	if conversation.Messages[1].SourceUUID != "" || conversation.Messages[2].SourceUUID != "" {
		t.Fatalf("the arm is not the shape it pins: the pair's records carry identities")
	}
	binding := keepAll(conversation)
	if len(binding.records) != 3 {
		t.Fatalf("the binding holds %d record(s), want 3", len(binding.records))
	}
	if id, established := binding.occurrenceIdentity(binding.records[1].id); established {
		t.Fatalf("the call's record has an established identity %q although the read attributed none", id)
	}
	_, resultHandle := boundResultByID(t, binding, "toolu_named")
	facts, held := binding.result(resultHandle)
	if !held || !facts.Linked {
		t.Fatalf("the read established no link for the id it recorded on both sides: %+v (held %v)", facts, held)
	}
	if facts.Call != (callOccurrence{Record: binding.records[1].id, Call: 0}) {
		t.Fatalf("the link names %+v, want the call on the carrier's own handle", facts.Call)
	}

	product, report, err := selectFrom(conversation, "1", false)
	if err != nil {
		t.Fatalf("selecting the call's record: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("carried ordinals = %v, want the pair's two records", got)
	}
	if report.NecessitiesAdded.Count != 1 ||
		report.NecessitiesAdded.Added[0] != (SelectionNecessity{Ordinal: 2, PulledBy: 1}) {
		t.Errorf("necessities_added = %+v, want the result at 2 pulled in by 1", report.NecessitiesAdded)
	}
	resultDecision := selectionDecisionsOf(t, product, occurrenceResult, 2)
	if len(resultDecision) != 1 {
		t.Fatalf("%d result decision(s) at ordinal 2, want 1: %+v", len(resultDecision), product.decisions)
	}
	if len(product.units) != 1 || product.units[0].call.Record != product.binding.recordHandles()[1] ||
		product.units[0].call.Call != 0 || product.units[0].result != resultDecision[0].result {
		t.Errorf("the closed unit = %+v, want both occurrences named by their own handles", product.units)
	}
}

// TestSelectOmitsAnUnlinkedResultExplicitly is the goal's ID-less deferral: a result the read's own
// answers link to no call is explicitly omitted and counted -- no pairing is inferred from adjacency,
// order or id shape -- while its decision keeps the requirement the caller's spec gave the record beside
// the plan that omits it. A record whose own text still travels keeps travelling with the result omitted;
// a record whose result was its whole payload is an empty container and is explicitly omitted too, in the
// report's excluded class, rather than delivered with nothing to hold.
func TestSelectOmitsAnUnlinkedResultExplicitly(t *testing.T) {
	arms := []struct {
		name       string
		resultID   string
		carrier    Message
		wantRecord bool
	}{
		{
			name:     "a result naming no carried call, on a record the reader answered an empty projection for",
			resultID: "toolu_elsewhere",
			carrier:  Message{Ordinal: 1, Role: "user", SourceUUID: "r2", DialogueProjected: true},
		},
		{
			name:       "a result naming no carried call, on a record whose own text still travels",
			resultID:   "toolu_elsewhere",
			carrier:    Message{Ordinal: 1, Role: "user", SourceUUID: "r2", Dialogue: "the tool said so", DialogueProjected: true},
			wantRecord: true,
		},
		{
			name:     "a result with no recorded id, on a record with nothing else",
			resultID: "",
			carrier:  Message{Ordinal: 1, Role: "user", SourceUUID: "r2"},
		},
	}
	for _, arm := range arms {
		conversation := testConversation(
			Message{Ordinal: 0, Role: "assistant", Dialogue: "ran it", DialogueProjected: true, SourceUUID: "c1",
				ToolCalls: []ToolCall{{ToolUseID: "toolu_kept", Name: "Bash"}}},
			arm.carrier,
		)
		conversation.Messages[1].ToolResults = []ToolResult{{ToolUseID: arm.resultID, ContentRaw: "orphan text"}}
		product, report, err := selectFrom(conversation, "0-1", false)
		if err != nil {
			t.Fatalf("%s: selecting both records: %v", arm.name, err)
		}
		wantCarried := []int{0}
		if arm.wantRecord {
			wantCarried = []int{0, 1}
		}
		if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, wantCarried) {
			t.Fatalf("%s: carried ordinals = %v, want %v", arm.name, got, wantCarried)
		}
		recordDecision := selectionRecordDecision(t, product, 1)
		if recordDecision.required != requirementSelected {
			t.Errorf("%s: the carrier record's requirement = %v, want the spec's own",
				arm.name, recordDecision.required)
		}
		wantPlan := planOmit
		if arm.wantRecord {
			wantPlan = planEmit
		}
		if recordDecision.planned != wantPlan {
			t.Errorf("%s: the carrier record's plan = %v, want %v", arm.name, recordDecision.planned, wantPlan)
		}
		if !arm.wantRecord &&
			(report.Included.Count != 1 || !reflect.DeepEqual(report.Included.Regions, []string{"0"}) ||
				report.Excluded.Count != 1 || !reflect.DeepEqual(report.Excluded.Regions, []string{"1"})) {
			t.Errorf("%s: the empty container is not accounted: included = %+v, excluded = %+v",
				arm.name, report.Included, report.Excluded)
		}
		resultDecisions := selectionDecisionsOf(t, product, occurrenceResult, 1)
		if len(resultDecisions) != 1 {
			t.Fatalf("%s: %d result decision(s) at ordinal 1, want 1", arm.name, len(resultDecisions))
		}
		decision := resultDecisions[0]
		if decision.planned != planOmit {
			t.Errorf("%s: the unlinked result's plan = %v, want omitted", arm.name, decision.planned)
		}
		if decision.required != requirementSelected {
			t.Errorf("%s: the unlinked result's requirement = %v, want the spec's own (the caller named "+
				"the record, the read cannot close the occurrence)", arm.name, decision.required)
		}
		if decision.established.Linked || decision.established.Call != (callOccurrence{}) {
			t.Errorf("%s: the unlinked result's established facts claim a link: %+v", arm.name, decision.established)
		}
		if len(product.units) != 0 {
			t.Errorf("%s: the unlinked result formed %d unit(s)", arm.name, len(product.units))
		}
		if report.UnpairedToolResults.Count != 1 ||
			!reflect.DeepEqual(report.UnpairedToolResults.Regions, []string{"1"}) {
			t.Errorf("%s: unpaired_tool_results = %+v, want one at ordinal 1", arm.name, report.UnpairedToolResults)
		}
		if report.CallsUndischarged.Count != 1 ||
			!reflect.DeepEqual(report.CallsUndischarged.Regions, []string{"0"}) {
			t.Errorf("%s: calls_undischarged = %+v, want the call the read establishes no result for",
				arm.name, report.CallsUndischarged)
		}
	}
}

// TestRecordCarriesNothingPinsTheEmptyContainerShapes pins the predicate that decides whether a required
// record's plan holds anything at all: literal arms, so a clause dropped from the predicate -- the
// reasoning trace, the whitespace-is-bytes rule, the linked result -- turns the whole-output comparison
// red rather than moving both sides of the property check together.
func TestRecordCarriesNothingPinsTheEmptyContainerShapes(t *testing.T) {
	cases := []struct {
		name         string
		message      Message
		linkedResult bool
		want         bool
	}{
		{name: "a record with nothing at all", message: Message{}, want: true},
		{name: "the reader's explicitly empty projection beside an unlinked result",
			message: Message{DialogueProjected: true}, want: true},
		{name: "the record's own Content", message: Message{Content: "words"}, want: false},
		{name: "whitespace Content is bytes the record carries",
			message: Message{Content: "   "}, want: false},
		{name: "only a recorded reasoning trace",
			message: Message{Content: "[Thinking]\nstep\n[/Thinking]", ContentRendersThinking: true,
				Thinking: "step"}, want: false},
		{name: "a recorded call", message: Message{ToolCalls: []ToolCall{{ToolUseID: "toolu_1"}}}, want: false},
		{name: "dialogue text", message: Message{Dialogue: "said", DialogueProjected: true}, want: false},
		{name: "no dialogue of its own beside a result the read links to a call",
			message: Message{}, linkedResult: true, want: false},
		{name: "an empty compaction boundary stays an empty container for plain --select D2",
			message: Message{Role: "assistant", IsSystem: true, IsCompactBoundary: true}, want: true},
	}
	for _, testCase := range cases {
		if got := recordCarriesNothing(testCase.message, testCase.linkedResult); got != testCase.want {
			t.Errorf("%s: recordCarriesNothing = %v, want %v", testCase.name, got, testCase.want)
		}
	}
}

// TestSelectCountsUndischargedCallsAndKeepsThemOutOfUnits: a carried call with no linked result is the
// source's own undischarged state -- it is carried (planned emitted) and counted, and it forms no unit.
func TestSelectCountsUndischargedCallsAndKeepsThemOutOfUnits(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "assistant", Dialogue: "ran it", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_open", Name: "Bash"}}},
		Message{Ordinal: 1, Role: "user", Dialogue: "carried on", DialogueProjected: true, SourceUUID: "u2"},
	)
	product, report, err := selectFrom(conversation, "0-1", false)
	if err != nil {
		t.Fatalf("selecting both records: %v", err)
	}
	callDecisions := selectionDecisionsOf(t, product, occurrenceCall, 0)
	if len(callDecisions) != 1 || callDecisions[0].planned != planEmit {
		t.Fatalf("the undischarged call's decision = %+v, want it carried", callDecisions)
	}
	if len(product.units) != 0 {
		t.Errorf("the undischarged call formed %d unit(s)", len(product.units))
	}
	if report.CallsUndischarged.Count != 1 || !reflect.DeepEqual(report.CallsUndischarged.Regions, []string{"0"}) {
		t.Errorf("calls_undischarged = %+v, want one at ordinal 0", report.CallsUndischarged)
	}
	if report.UnpairedToolResults.Count != 0 {
		t.Errorf("unpaired_tool_results = %+v, want none", report.UnpairedToolResults)
	}
}

// TestSelectSpellsARepeatedOccurrenceOnce: a record carrying two undischarged calls (or two unpaired
// results) is counted as the class's own unit and spelled once at the ordinal those occurrences sit on.
func TestSelectSpellsARepeatedOccurrenceOnce(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "assistant", Dialogue: "two calls", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{
				{ToolUseID: "toolu_one", Name: "Bash"},
				{ToolUseID: "toolu_two", Name: "Bash"},
			}},
		Message{Ordinal: 1, Role: "user", SourceUUID: "r2",
			ToolResults: []ToolResult{
				{ToolUseID: "", ContentRaw: "one"},
				{ToolUseID: "", ContentRaw: "two"},
			}},
	)
	_, report, err := selectFrom(conversation, "0-1", false)
	if err != nil {
		t.Fatalf("selecting both records: %v", err)
	}
	if report.CallsUndischarged.Count != 2 ||
		!reflect.DeepEqual(report.CallsUndischarged.Regions, []string{"0"}) {
		t.Errorf("calls_undischarged = %+v, want two calls at ordinal 0, spelled once", report.CallsUndischarged)
	}
	if report.UnpairedToolResults.Count != 2 ||
		!reflect.DeepEqual(report.UnpairedToolResults.Regions, []string{"1"}) {
		t.Errorf("unpaired_tool_results = %+v, want two results at ordinal 1, spelled once", report.UnpairedToolResults)
	}
}

// TestSelectCarriesTheReadsOwnFactsPerOccurrence is D2's first element: the carried decision's
// `established` is the binding's own answer for the occurrence -- identity and membership for records
// and the calls they carry, the link and the recorded lifecycle word for the result -- copied once,
// never re-derived.
func TestSelectCarriesTheReadsOwnFactsPerOccurrence(t *testing.T) {
	conversation := selectionPairConversation()
	conversation.Branch = &BranchRead{Resolved: true}
	product, _, err := selectFrom(conversation, "0-", false)
	if err != nil {
		t.Fatalf("selecting the whole read: %v", err)
	}
	for ordinal, want := range map[int]string{0: "u1", 1: "c2", 2: "r3"} {
		decision := selectionRecordDecision(t, product, ordinal)
		if !decision.established.Attributed || decision.established.Identity != want {
			t.Errorf("record %d's established identity = (%q, %v), want (%q, true)",
				ordinal, decision.established.Identity, decision.established.Attributed, want)
		}
		if !decision.established.OnLineKnown || !decision.established.OnSourceLine {
			t.Errorf("record %d's established membership = (%v, %v), want the resolved read's on-line answer",
				ordinal, decision.established.OnSourceLine, decision.established.OnLineKnown)
		}
		if bound, held := product.binding.occurrenceIdentity(decision.record); !held || bound != want {
			t.Errorf("record %d's decision names handle %+v, whose binding answer is (%q, %v), want %q",
				ordinal, decision.record, bound, held, want)
		}
	}
	carrier := selectionRecordDecision(t, product, 1)
	callDecisions := selectionDecisionsOf(t, product, occurrenceCall, 1)
	if len(callDecisions) != 1 {
		t.Fatalf("%d call decision(s) at ordinal 1, want 1", len(callDecisions))
	}
	call := callDecisions[0]
	if call.call != 0 || call.record != carrier.record {
		t.Errorf("the call decision names call %d on %+v, want call 0 on the carrier record %+v",
			call.call, call.record, carrier.record)
	}
	identity, attributed := product.binding.occurrenceIdentity(carrier.record)
	onLine, onLineKnown := product.binding.onSourceLine(carrier.record)
	wantCallEstablished := establishedOccurrence{
		Identity: identity, Attributed: attributed,
		OnSourceLine: onLine, OnLineKnown: onLineKnown,
	}
	if call.established != wantCallEstablished {
		t.Errorf("the call decision's established facts = %+v, its carrier record's binding facts = %+v",
			call.established, wantCallEstablished)
	}
	resultDecisions := selectionDecisionsOf(t, product, occurrenceResult, 2)
	if len(resultDecisions) != 1 {
		t.Fatalf("%d result decision(s) at ordinal 2, want 1", len(resultDecisions))
	}
	result := resultDecisions[0].established
	if !result.Linked || result.Call != (callOccurrence{Record: selectionRecordDecision(t, product, 1).record, Call: 0}) {
		t.Errorf("the result's established link = %+v, want the call on record 1's handle", result)
	}
	if !result.StatusStated || result.Status != "errored" {
		t.Errorf("the result's established lifecycle = (%q, %v), want the recorded word and that it was stated",
			result.Status, result.StatusStated)
	}
	if result.Identity != "r3" || !result.Attributed {
		t.Errorf("the result's carrier identity = (%q, %v), want the read's own", result.Identity, result.Attributed)
	}
}

// TestSelectClosurePropertiesOverSmallEventGraphs is D3: closure is proved by property over small event
// graphs, not by example. The catalogue is deterministic and spans the shapes the closure reasons about:
// call sets and result sets over a small id alphabet (empty, duplicated and shared ids included), a
// recorded status, two providers, ordinal bases 0 and 1, a gap and a duplicate ordinal, every branch
// verdict, and both payload orders (the result's record before its call's in half the catalogue). For
// every successful selection the properties below are asserted from the product and the binding alone --
// the read's own answers, never a re-walk of the reduced stream -- and the strict arm is asserted beside
// it. Floors on the counts keep the check from passing vacuously.
func TestSelectClosurePropertiesOverSmallEventGraphs(t *testing.T) {
	graphs := smallEventGraphs()
	specs := []string{"0-", "0", "1", "2", "1-2", "0-1", "3", "4"}
	selections, strictRefusals, orderRefusals, badRefusals := 0, 0, 0, 0
	for _, graph := range graphs {
		for _, spec := range specs {
			product, report, err := selectFrom(graph, spec, false)
			if err != nil {
				switch {
				case errors.Is(err, ErrUnrepresentableOrder):
					orderRefusals++
					assertReversedPairRefusal(t, err)
				case errors.Is(err, ErrBadSelection) && !errors.Is(err, ErrStrictSelection) &&
					!errors.Is(err, ErrUnrepresentableOrder):
					badRefusals++
				default:
					t.Fatalf("the non-strict arm refused %q with %v: only a bad specification or a reversed pair may refuse here",
						spec, err)
				}
				continue
			}
			selections++
			assertClosedSelection(t, spec, product, report)
			again, againReport, err := selectFrom(graph, spec, false)
			if err != nil || !reflect.DeepEqual(product, again) || !reflect.DeepEqual(report, againReport) {
				t.Fatalf("Select(%q) is not deterministic: (%v, %v) vs (%v, %v)", spec, product, report, again, againReport)
			}
			strictProduct, _, strictErr := selectFrom(graph, spec, true)
			if strictErr != nil {
				switch {
				case errors.Is(strictErr, ErrStrictSelection):
					strictRefusals++
					assertStrictSplit(t, spec, strictErr)
				case errors.Is(strictErr, ErrUnrepresentableOrder):
					orderRefusals++
					assertReversedPairRefusal(t, strictErr)
				default:
					t.Fatalf("Select(%q, strict) refused with %v: want the strict or the order refusal",
						spec, strictErr)
				}
				continue
			}
			if !reflect.DeepEqual(product.records, strictProduct.records) ||
				!reflect.DeepEqual(product.units, strictProduct.units) ||
				!reflect.DeepEqual(product.decisions, strictProduct.decisions) {
				t.Fatalf("Select(%q, strict) carried a different stream although no pair was split: %+v vs %+v",
					spec, product, strictProduct)
			}
		}
	}
	if selections < 500 {
		t.Errorf("the catalogue produced %d successful selection(s), so the properties stand over too few shapes",
			selections)
	}
	if strictRefusals == 0 {
		t.Errorf("no strict arm refused over %d graph(s): the strict half of the check is vacuous", len(graphs))
	}
	if orderRefusals == 0 {
		t.Errorf("no reversed pair was refused over %d graph(s): the order half of the check is vacuous", len(graphs))
	}
	if badRefusals == 0 {
		t.Errorf("no specification was refused over %d graph(s): the refusal half of the check is vacuous", len(graphs))
	}
	t.Logf("closure properties held over %d graph(s) × %d spec(s): %d successful selection(s), %d strict refusal(s), %d order refusal(s), %d bad-spec refusal(s)",
		len(graphs), len(specs), selections, strictRefusals, orderRefusals, badRefusals)
}

// smallEventGraphs is the deterministic catalogue the property check runs over. Every graph is five
// records with a recorded identity, ordinal base 0 or 1, a gap after the pair, and an occasional
// duplicate ordinal (two records sharing one value); the id sets, status, provider and branch verdict
// vary across it, half the graphs carry the pair in the reversed payload order (the result's record
// before the call's) so the order refusal and the adjacency property have inputs, and the last record is
// an empty container an arm that selects it must see omitted. Empty ids never link, a duplicated id
// refuses to link, and an id naming no carried call leaves the result unlinked -- all three shapes are in
// the catalogue.
func smallEventGraphs() []Conversation {
	callSets := [][]string{nil, {"c1"}, {"c1", "c2"}, {"c1", "c1"}, {""}}
	resultSets := [][]string{nil, {"c1"}, {"c2"}, {"c1", "c2"}, {""}, {"c1", "c1"}}
	statuses := []string{"", "completed", "errored"}
	providers := []string{claudeCodeProvider, string(parser.AgentPi)}
	branches := []*BranchRead{nil, {Resolved: true}, {Resolved: false}, {Resolved: true, Joined: true}}
	var graphs []Conversation
	for _, calls := range callSets {
		for _, results := range resultSets {
			for _, status := range statuses {
				for _, base := range []int{0, 1} {
					for _, reversed := range []bool{false, true} {
						last := base + 4
						if len(graphs)%3 == 0 {
							last = base + 2
						}
						graph := testConversation(
							Message{Ordinal: base, Role: "user", Dialogue: "start", DialogueProjected: true,
								SourceUUID: "u1"},
							Message{Ordinal: base + 1, Role: "assistant", Dialogue: "working",
								DialogueProjected: true, SourceUUID: "c2"},
							Message{Ordinal: base + 2, Role: "user", Dialogue: "outcome",
								DialogueProjected: true, SourceUUID: "r3"},
							Message{Ordinal: last, Role: "assistant", Dialogue: "after",
								DialogueProjected: true, SourceUUID: "d5"},
							// The empty container: no dialogue, no call, and the one result names no call in
							// the catalogue, so every graph an arm selects it in exercises the explicit
							// omission the P2 property must see (the id `toolu_silent` is carried by no
							// call set).
							Message{Ordinal: base + 5, Role: "user", SourceUUID: "s6",
								ToolResults: []ToolResult{{ToolUseID: "toolu_silent", ContentRaw: "no call names this"}}},
						)
						for _, id := range calls {
							graph.Messages[1].ToolCalls = append(graph.Messages[1].ToolCalls,
								ToolCall{ToolUseID: id, Name: "Bash", InputJSON: `{"command":"true"}`})
						}
						for _, id := range results {
							graph.Messages[2].ToolResults = append(graph.Messages[2].ToolResults,
								ToolResult{ToolUseID: id, Status: status, ContentRaw: "outcome text"})
						}
						if reversed {
							graph.Messages[1].ToolCalls, graph.Messages[2].ToolCalls =
								graph.Messages[2].ToolCalls, graph.Messages[1].ToolCalls
							graph.Messages[1].ToolResults, graph.Messages[2].ToolResults =
								graph.Messages[2].ToolResults, graph.Messages[1].ToolResults
						}
						// The provider and branch verdict are chosen by the combination's own index, not the
						// graph's: with the graph index the reversed variants would inherit the other
						// provider, and half the catalogue would establish no link at all.
						graph.Source.Provider = providers[(len(graphs)/2)%len(providers)]
						graph.Branch = branches[(len(graphs)/2)%len(branches)]
						graphs = append(graphs, graph)
					}
				}
			}
		}
	}
	return graphs
}

// assertClosedSelection asserts D3's properties over one successful selection, computed from the
// product (and the binding the product's handles name), never from a second walk of the closure's own
// output.
func assertClosedSelection(t *testing.T, spec string, product closedSelection, report SelectionReport) {
	t.Helper()
	binding := product.binding
	if binding == nil {
		t.Fatal("a successful selection carries no binding, so its occurrences name nothing")
	}
	handles := binding.recordHandles()
	indexOf := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		indexOf[handle] = index
	}
	recordOf := make(map[resultHandle]recordHandle)
	recordDecisions := make(map[recordHandle]selectionDecision)
	callDecisions := make(map[callOccurrence]selectionDecision)
	resultDecisions := make(map[resultHandle]selectionDecision)
	totalCalls, totalResults := 0, 0
	for _, handle := range handles {
		record, _ := binding.record(handle)
		totalCalls += len(record.message.ToolCalls)
		totalResults += len(record.results)
		for _, resultHandle := range record.results {
			recordOf[resultHandle] = handle
		}
	}
	for _, decision := range product.decisions {
		switch decision.kind {
		case occurrenceRecord:
			if _, duplicate := recordDecisions[decision.record]; duplicate {
				t.Fatalf("two record decisions for one occurrence: %+v", decision)
			}
			recordDecisions[decision.record] = decision
		case occurrenceCall:
			occurrence := callOccurrence{Record: decision.record, Call: decision.call}
			if _, duplicate := callDecisions[occurrence]; duplicate {
				t.Fatalf("two call decisions for one occurrence: %+v", decision)
			}
			callDecisions[occurrence] = decision
		case occurrenceResult:
			if _, duplicate := resultDecisions[decision.result]; duplicate {
				t.Fatalf("two result decisions for one occurrence: %+v", decision)
			}
			resultDecisions[decision.result] = decision
		}
	}
	if len(recordDecisions) != len(handles) || len(callDecisions) != totalCalls || len(resultDecisions) != totalResults {
		t.Fatalf("the decisions are not one per source occurrence: %d/%d records, %d/%d calls, %d/%d results",
			len(recordDecisions), len(handles), len(callDecisions), totalCalls, len(resultDecisions), totalResults)
	}
	for _, decision := range product.decisions {
		record, held := binding.record(decision.record)
		if !held {
			t.Fatalf("a decision names a record the read does not hold: %+v", decision)
		}
		want := establishedOccurrence{
			Identity:     record.facts.Identity,
			Attributed:   record.facts.Attributed,
			OnSourceLine: record.facts.OnLine,
			OnLineKnown:  record.facts.OnLineKnown,
		}
		if decision.kind == occurrenceResult {
			facts, held := binding.result(decision.result)
			if !held {
				t.Fatalf("a result decision names a result the read does not hold: %+v", decision)
			}
			want.Call, want.Linked = facts.Call, facts.Linked
			want.Status, want.StatusStated = facts.Status, facts.Stated
		}
		if decision.established != want {
			t.Errorf("a %v decision's established facts = %+v, the binding's own answer = %+v",
				decision.kind, decision.established, want)
		}
		if decision.kind != occurrenceRecord {
			carrier, known := recordDecisions[decision.record]
			if !known || decision.required != carrier.required {
				t.Errorf("a %v decision's requirement = %v, its carrier record's = %v",
					decision.kind, decision.required, carrier.required)
			}
		}
	}
	carried := make(map[recordHandle]bool)
	for _, record := range product.records {
		carried[record.id] = true
		if record.message.Ordinal != recordDecisions[record.id].ordinal {
			t.Errorf("carried record %+v answers ordinal %d, the read's own value is %d",
				record.id, recordDecisions[record.id].ordinal, record.message.Ordinal)
		}
		if recordDecisions[record.id].planned != planEmit {
			t.Errorf("a carried record's own decision is not emitted: %+v", recordDecisions[record.id])
		}
	}
	// The emptiness rule restated from the binding's own record and result answers, independently of the
	// production predicate: a required record is delivered exactly when it holds something -- a call, a
	// linked result, a dialogue text or a trace -- and a required record that holds nothing is omitted
	// rather than delivered as an empty container.
	requiresRecordEmpty := func(handle recordHandle) bool {
		record, _ := binding.record(handle)
		if len(record.message.ToolCalls) > 0 {
			return false
		}
		for _, resultHandle := range record.results {
			if facts, _ := binding.result(resultHandle); facts.Linked {
				return false
			}
		}
		if strings.TrimSpace(record.message.Thinking) != "" {
			return false
		}
		return dialogueOf(record.message).Text == ""
	}
	for handle, decision := range recordDecisions {
		delivered := carried[handle]
		if (decision.planned == planEmit) != delivered {
			t.Errorf("record %+v is delivered %v but planned %v", handle, delivered, decision.planned)
		}
		if decision.required == requirementNotRequired {
			if delivered {
				t.Errorf("a delivered record is required by nothing: %+v", decision)
			}
			continue
		}
		empty := requiresRecordEmpty(handle)
		if delivered != !empty {
			t.Errorf("a required record holds nothing %v and is delivered %v: %+v", empty, delivered, decision)
		}
	}

	// The read's own links, gathered from the binding -- the expectation the product is checked against.
	type linkedPair struct {
		call   callOccurrence
		result resultHandle
	}
	var pairs []linkedPair
	for _, handle := range handles {
		record, _ := binding.record(handle)
		for _, resultHandle := range record.results {
			facts, _ := binding.result(resultHandle)
			if facts.Linked {
				pairs = append(pairs, linkedPair{call: facts.Call, result: resultHandle})
			}
		}
	}

	// P1: no orphan call or output half.
	for _, pair := range pairs {
		resultCarrier := recordOf[pair.result]
		if carried[pair.call.Record] != carried[resultCarrier] {
			t.Errorf("the read's pair %+v is split by the closure: call carried %v, result carried %v",
				pair, carried[pair.call.Record], carried[resultCarrier])
		}
		if resultDecisions[pair.result].planned == planEmit && callDecisions[pair.call].planned != planEmit {
			t.Errorf("an emitted result's call is not emitted: %+v", pair)
		}
	}
	for occurrence, decision := range callDecisions {
		if decision.planned != planEmit {
			continue
		}
		for _, pair := range pairs {
			if pair.call == occurrence && resultDecisions[pair.result].planned != planEmit {
				t.Errorf("a carried call's linked result is omitted: %+v", pair)
			}
		}
	}

	// P2: no empty container -- every carried record is the read's own record, every unit names two
	// emitted occurrences, every counterpart is named by a unit, and every linked pair whose two records
	// are delivered has its unit -- compared as exact (call occurrence, result handle) pairs, so a unit
	// omitted for a pair both of whose records the specification named is red.
	for _, record := range product.records {
		bound, held := binding.record(record.id)
		if !held || !reflect.DeepEqual(record.message, bound.message) {
			t.Errorf("a carried record is not the read's own value: %+v", record.message)
		}
	}
	counterparts := map[recordHandle]bool{}
	for _, record := range product.records {
		if record.requirement == requirementCounterpart {
			counterparts[record.id] = true
		}
	}
	for _, unit := range product.units {
		if callDecisions[unit.call].planned != planEmit || resultDecisions[unit.result].planned != planEmit {
			t.Errorf("a closed unit holds an omitted occurrence: %+v", unit)
		}
		if !carried[unit.call.Record] || !carried[recordOf[unit.result]] {
			t.Errorf("a closed unit's occurrence record is not carried: %+v", unit)
		}
		callIndex, callHeld := indexOf[unit.call.Record]
		resultIndex, resultHeld := indexOf[recordOf[unit.result]]
		if !callHeld || !resultHeld {
			t.Fatalf("a closed unit names an occurrence the read does not hold: %+v", unit)
		}
		if callIndex > resultIndex {
			t.Errorf("a closed unit pairs a result whose record precedes its call: %+v", unit)
		}
		delete(counterparts, unit.call.Record)
		delete(counterparts, recordOf[unit.result])
	}
	for handle := range counterparts {
		if decision, ok := recordDecisions[handle]; ok && decision.required == requirementCounterpart {
			t.Errorf("a counterpart record is named by no closed unit: %+v", handle)
		}
	}
	wantUnits := map[closedUnit]int{}
	for _, pair := range pairs {
		if carried[pair.call.Record] && carried[recordOf[pair.result]] {
			wantUnits[closedUnit{call: pair.call, result: pair.result}]++
		}
	}
	gotUnits := map[closedUnit]int{}
	for _, unit := range product.units {
		gotUnits[unit]++
	}
	for unit, want := range wantUnits {
		if gotUnits[unit] != want {
			t.Errorf("the selection holds %d unit(s) for the read's linked pair %+v, want %d",
				gotUnits[unit], unit, want)
		}
	}
	for unit := range gotUnits {
		if wantUnits[unit] == 0 {
			t.Errorf("a closed unit names a pair the read did not link or the selection does not deliver: %+v", unit)
		}
	}

	// P3: no illegal adjacency -- a result's named call is the read's own link, the occurrence exists on
	// its record at its own index, and the carried records keep the read's own order.
	for handle, decision := range resultDecisions {
		if !decision.established.Linked {
			continue
		}
		facts, _ := binding.result(handle)
		if decision.established.Call != facts.Call {
			t.Errorf("a result's carried link %+v is not the read's own %+v", decision.established.Call, facts.Call)
		}
		callIndex, ok := indexOf[decision.established.Call.Record]
		if !ok {
			t.Fatalf("a carried link names a record the read does not hold: %+v", decision.established.Call)
		}
		record, _ := binding.record(handles[callIndex])
		if decision.established.Call.Call < 0 || decision.established.Call.Call >= len(record.message.ToolCalls) {
			t.Fatalf("a carried link names call index %d of a record with %d call(s)",
				decision.established.Call.Call, len(record.message.ToolCalls))
		}
	}
	position := 0
	for _, record := range product.records {
		found := false
		for position < len(handles) {
			if handles[position] == record.id {
				found = true
				position++
				break
			}
			position++
		}
		if !found {
			t.Errorf("the carried records are not the read's own order: %+v is out of order", record.id)
			break
		}
	}

	// P4: exact conservation of source item dispositions.
	if report.Space.Records != len(handles) {
		t.Errorf("the report's space holds %d record(s), the read %d", report.Space.Records, len(handles))
	}
	included, necessities, excluded := 0, 0, 0
	requiredRecords := map[recordHandle]bool{}
	for handle, decision := range recordDecisions {
		if decision.required == requirementSelected && !specNames(t, spec, decision.ordinal) {
			t.Errorf("a record is required as selected at ordinal %d, which the spec does not name",
				decision.ordinal)
		}
		if decision.required == requirementNotRequired && specNames(t, spec, decision.ordinal) {
			t.Errorf("the spec names ordinal %d, whose record is not selected as such", decision.ordinal)
		}
		if decision.required != requirementNotRequired {
			requiredRecords[handle] = true
		}
		switch {
		case decision.required == requirementSelected && carried[handle]:
			included++
		case decision.required == requirementCounterpart:
			necessities++
		default:
			excluded++
		}
	}
	if included != report.Included.Count || necessities != report.NecessitiesAdded.Count ||
		excluded != report.Excluded.Count {
		t.Errorf("the report's classes (%d, %d, %d) do not reconcile with the decisions (%d, %d, %d)",
			report.Included.Count, report.NecessitiesAdded.Count, report.Excluded.Count,
			included, necessities, excluded)
	}
	if report.Included.Count+report.Excluded.Count+report.NecessitiesAdded.Count != len(handles) {
		t.Errorf("included + excluded + necessities = %d, the read holds %d record(s)",
			report.Included.Count+report.Excluded.Count+report.NecessitiesAdded.Count, len(handles))
	}
	carriedOrdinals := map[int]bool{}
	for _, record := range product.records {
		carriedOrdinals[record.message.Ordinal] = true
	}
	for _, necessity := range report.NecessitiesAdded.Added {
		if !carriedOrdinals[necessity.PulledBy] {
			t.Errorf("a necessity says ordinal %d pulled it in, which the selection does not carry", necessity.PulledBy)
		}
	}
	undischarged, unpaired := 0, 0
	for occurrence, decision := range callDecisions {
		if decision.planned != planEmit {
			continue
		}
		answered := false
		for _, pair := range pairs {
			if pair.call == occurrence {
				answered = true
			}
		}
		if !answered {
			undischarged++
		}
	}
	for handle, decision := range resultDecisions {
		if decision.planned == planOmit && requiredRecords[recordOf[handle]] && !decision.established.Linked {
			unpaired++
		}
		if decision.planned == planEmit && !decision.established.Linked {
			t.Errorf("an emitted result carries no established link: %+v", decision)
		}
	}
	if undischarged != report.CallsUndischarged.Count {
		t.Errorf("calls_undischarged = %d, the decisions hold %d emitted call(s) with no linked result",
			report.CallsUndischarged.Count, undischarged)
	}
	if unpaired != report.UnpairedToolResults.Count {
		t.Errorf("unpaired_tool_results = %d, the decisions hold %d omitted unlinked result(s)",
			report.UnpairedToolResults.Count, unpaired)
	}
}

// assertStrictSplit asserts that one strict refusal is the read's own split pair: both occurrences exist
// in the pass the refusal carries, one side of the read's link is spec-selected and the other is not.
func assertStrictSplit(t *testing.T, spec string, err error) {
	t.Helper()
	var refusal strictSplitRefusal
	if !errors.As(err, &refusal) {
		t.Fatalf("the strict refusal is not the typed pair: %v", err)
	}
	if refusal.source == nil {
		t.Fatal("the strict refusal carries no pass, so its occurrences name nothing")
	}
	binding := refusal.source
	record, held := binding.record(refusal.call.Record)
	if !held {
		t.Fatalf("the strict refusal names a call on a record the read does not hold: %+v", refusal.call)
	}
	if refusal.call.Call < 0 || refusal.call.Call >= len(record.message.ToolCalls) {
		t.Fatalf("the strict refusal names call index %d of a record with %d call(s)",
			refusal.call.Call, len(record.message.ToolCalls))
	}
	facts, held := binding.result(refusal.result)
	if !held || !facts.Linked || facts.Call != refusal.call {
		t.Fatalf("the strict refusal does not name the read's own linked pair: %+v vs %+v", facts, refusal.call)
	}
	selectedCall := specNames(t, spec, refusal.callOrdinal)
	selectedResult := specNames(t, spec, refusal.resultOrdinal)
	if selectedCall == selectedResult {
		t.Fatalf("the strict arm refused a pair the specification did not split: %+v (%v, %v)",
			refusal, selectedCall, selectedResult)
	}
	if refusal.selectedCall != selectedCall {
		t.Fatalf("the strict refusal says selectedCall = %v, the spec names the call %v", refusal.selectedCall, selectedCall)
	}
}

// assertReversedPairRefusal asserts that one order refusal is the read's own reversed pair: both
// occurrences exist in the pass the refusal carries, the read links the result to exactly the named call,
// and the result's record stands before the call's in the pass's own order.
func assertReversedPairRefusal(t *testing.T, err error) unrepresentableOrderRefusal {
	t.Helper()
	var refusal unrepresentableOrderRefusal
	if !errors.As(err, &refusal) {
		t.Fatalf("the order refusal is not the typed pair: %v", err)
	}
	if refusal.source == nil {
		t.Fatal("the order refusal carries no pass, so its occurrences name nothing")
	}
	binding := refusal.source
	record, held := binding.record(refusal.call.Record)
	if !held {
		t.Fatalf("the order refusal names a call on a record the read does not hold: %+v", refusal.call)
	}
	if refusal.call.Call < 0 || refusal.call.Call >= len(record.message.ToolCalls) {
		t.Fatalf("the order refusal names call index %d of a record with %d call(s)",
			refusal.call.Call, len(record.message.ToolCalls))
	}
	facts, held := binding.result(refusal.result)
	if !held || !facts.Linked || facts.Call != refusal.call {
		t.Fatalf("the order refusal does not name the read's own linked pair: %+v vs %+v", facts, refusal.call)
	}
	callIndex, resultIndex := -1, -1
	for index, handle := range binding.recordHandles() {
		if handle == refusal.call.Record {
			callIndex = index
		}
		carrier, _ := binding.record(handle)
		for _, resultHandle := range carrier.results {
			if resultHandle == refusal.result {
				resultIndex = index
			}
		}
	}
	if callIndex < 0 || resultIndex < 0 || resultIndex >= callIndex {
		t.Fatalf("the order refusal does not name a result whose record precedes its call: call record %d, result record %d",
			callIndex, resultIndex)
	}
	return refusal
}

// specNames reparses the specification and answers whether it names one ordinal value.
func specNames(t *testing.T, spec string, ordinal int) bool {
	t.Helper()
	regions, err := parseSelectionSpec(spec)
	if err != nil {
		t.Fatalf("the property check's own spec %q is malformed: %v", spec, err)
	}
	return regionsName(regions, ordinal)
}
