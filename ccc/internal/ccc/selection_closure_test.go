package ccc

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSelectCarriesTheCounterpartOfASeparatedPair(t *testing.T) {
	conv := selectionPairConversation()
	for _, arm := range []struct {
		spec      string
		selected  int
		necessity SelectionNecessity
	}{
		{"1", 1, SelectionNecessity{Ordinal: 2, PulledBy: 1}},
		{"2", 2, SelectionNecessity{Ordinal: 1, PulledBy: 2}},
	} {
		product, report, err := selectFrom(conv, arm.spec, false)
		if err != nil {
			t.Fatalf("select %q: %v", arm.spec, err)
		}
		if !reflect.DeepEqual(selectionCarriedOrdinals(product), []int{1, 2}) ||
			report.Included.Count != 1 || report.Included.Regions[0] != arm.spec ||
			report.NecessitiesAdded.Count != 1 || report.NecessitiesAdded.Added[0] != arm.necessity ||
			report.Excluded.Count != 1 || report.Excluded.Regions[0] != "0" {
			t.Fatalf("select %q: carried=%v report=%+v", arm.spec, selectionCarriedOrdinals(product), report)
		}
		callDec := selectionDecisionsOf(t, product, occurrenceCall, 1)
		resDec := selectionDecisionsOf(t, product, occurrenceResult, 2)
		if len(product.units) != 1 || len(callDec) != 1 || len(resDec) != 1 {
			t.Fatalf("select %q: units=%+v call=%+v res=%+v", arm.spec, product.units, callDec, resDec)
		}
		unit := product.units[0]
		if unit.call != (callOccurrence{Record: callDec[0].record, Call: callDec[0].call}) ||
			unit.result != resDec[0].result ||
			callDec[0].planned != planEmit || resDec[0].planned != planEmit ||
			!resDec[0].established.Linked || resDec[0].established.Status != "errored" || !resDec[0].established.StatusStated {
			t.Errorf("select %q: unit=%+v call=%+v res=%+v", arm.spec, unit, callDec[0], resDec[0])
		}
		gotReq := map[int]selectionRequirement{}
		for _, r := range product.records {
			gotReq[r.message.Ordinal] = r.requirement
		}
		wantReq := map[int]selectionRequirement{arm.selected: requirementSelected, arm.necessity.Ordinal: requirementCounterpart}
		if !reflect.DeepEqual(gotReq, wantReq) {
			t.Errorf("select %q: requirements=%+v want=%+v", arm.spec, gotReq, wantReq)
		}
	}
}

func TestSelectClosesAChainOfPairs(t *testing.T) {
	product, report, err := selectFrom(selectionChainConversation(), "0", false)
	if err != nil {
		t.Fatalf("select 0: %v", err)
	}
	wantAdded := []SelectionNecessity{{Ordinal: 1, PulledBy: 0}, {Ordinal: 2, PulledBy: 1}}
	if !reflect.DeepEqual(selectionCarriedOrdinals(product), []int{0, 1, 2}) ||
		report.NecessitiesAdded.Count != 2 || !reflect.DeepEqual(report.NecessitiesAdded.Added, wantAdded) ||
		len(product.units) != 2 {
		t.Fatalf("carried=%v added=%+v units=%+v", selectionCarriedOrdinals(product), report.NecessitiesAdded, product.units)
	}
	for _, unit := range product.units {
		if !slices.ContainsFunc(product.decisions, func(d selectionDecision) bool {
			return d.kind == occurrenceCall && d.record == unit.call.Record && d.call == unit.call.Call && d.planned == planEmit
		}) {
			t.Errorf("unit %+v missing emitted call decision", unit)
		}
	}
}

func TestSelectClosesAChainFromItsLastRecord(t *testing.T) {
	product, report, err := selectFrom(selectionChainConversation(), "2", false)
	if err != nil {
		t.Fatalf("select 2: %v", err)
	}
	wantAdded := []SelectionNecessity{{Ordinal: 0, PulledBy: 1}, {Ordinal: 1, PulledBy: 2}}
	if !reflect.DeepEqual(selectionCarriedOrdinals(product), []int{0, 1, 2}) ||
		report.NecessitiesAdded.Count != 2 || !reflect.DeepEqual(report.NecessitiesAdded.Added, wantAdded) {
		t.Fatalf("carried=%v added=%+v", selectionCarriedOrdinals(product), report.NecessitiesAdded)
	}
	handles := product.binding.recordHandles()
	first, _ := product.binding.record(handles[0])
	second, _ := product.binding.record(handles[1])
	third, _ := product.binding.record(handles[2])
	wantUnits := []closedUnit{
		{call: callOccurrence{Record: handles[0], Call: 0}, result: second.results[0]},
		{call: callOccurrence{Record: handles[1], Call: 0}, result: third.results[0]},
	}
	if len(product.units) != len(wantUnits) {
		t.Fatalf("units = %+v, want %+v", product.units, wantUnits)
	}
	for _, wu := range wantUnits {
		if !slices.Contains(product.units, wu) {
			t.Errorf("units %+v missing %+v", product.units, wu)
		}
	}
	if len(first.message.ToolCalls) != 1 || len(first.results) != 0 || product.records[0].requirement != requirementCounterpart {
		t.Errorf("first record shape/req mismatch: msg=%+v req=%v", first.message, product.records[0].requirement)
	}
}

func TestSelectRefusesASeparatedPairUnderStrictSelection(t *testing.T) {
	conv := selectionPairConversation()
	if _, _, err := selectFrom(conv, "1", false); err != nil {
		t.Fatalf("non-strict must close: %v", err)
	}
	for _, arm := range []struct {
		spec         string
		selectedCall bool
	}{
		{"1", true},
		{"2", false},
	} {
		product, report, err := selectFrom(conv, arm.spec, true)
		if !errors.Is(err, ErrStrictSelection) {
			t.Fatalf("Select(%q, strict) = %v, want ErrStrictSelection", arm.spec, err)
		}
		if len(product.records) != 0 || len(product.units) != 0 || len(product.decisions) != 0 ||
			report.Included.Count != 0 || report.NecessitiesAdded.Count != 0 {
			t.Errorf("strict refusal returned partial product/report: %+v %+v", product, report)
		}
		assertStrictSplit(t, arm.spec, err)
		var refusal strictSplitRefusal
		errors.As(err, &refusal)
		if refusal.selectedCall != arm.selectedCall || refusal.callOrdinal != 1 || refusal.resultOrdinal != 2 {
			t.Errorf("refusal = %+v", refusal)
		}
		for _, want := range []string{"ordinal 1", "ordinal 2", "name a region that holds both records"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal missing %q: %v", want, err)
			}
		}
	}
}

func TestSelectRefusesAResultThatPrecedesItsCall(t *testing.T) {
	conv := testConversation(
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
	}{
		{"0-3", false},
		{"1", false},
		{"2", false},
		{"1-2", true},
	} {
		product, report, err := selectFrom(conv, arm.spec, arm.strict)
		if !errors.Is(err, ErrUnrepresentableOrder) || errors.Is(err, ErrBadSelection) || errors.Is(err, ErrStrictSelection) {
			t.Fatalf("Select(%q, %v) = %v", arm.spec, arm.strict, err)
		}
		if len(product.records) != 0 || len(product.units) != 0 || len(product.decisions) != 0 || !reflect.DeepEqual(report, SelectionReport{}) {
			t.Errorf("order refusal returned partial state: %+v %+v", product, report)
		}
		refusal := assertReversedPairRefusal(t, err)
		if refusal.callOrdinal != 2 || refusal.resultOrdinal != 1 ||
			!strings.Contains(err.Error(), "ordinal 2") || !strings.Contains(err.Error(), "ordinal 1") {
			t.Errorf("refusal = %+v (%v)", refusal, err)
		}
	}
	if _, _, err := selectFrom(conv, "1", true); !errors.Is(err, ErrStrictSelection) {
		t.Errorf("Select(1, strict) = %v, want ErrStrictSelection", err)
	}
	for _, arm := range []struct {
		spec string
		want []int
	}{
		{"0", []int{0}},
		{"3", []int{3}},
		{"0,3", []int{0, 3}},
	} {
		product, _, err := selectFrom(conv, arm.spec, false)
		if err != nil || !reflect.DeepEqual(selectionCarriedOrdinals(product), arm.want) {
			t.Errorf("Select(%q) carried=%v err=%v", arm.spec, selectionCarriedOrdinals(product), err)
		}
	}
}

func TestSelectClosesAPairOnARecordWithNoAttributableIdentity(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "toolu_named", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 2, Role: "user",
			ToolResults: []ToolResult{{ToolUseID: "toolu_named", Status: "completed", ContentRaw: "ok"}}},
	)
	binding := keepAll(conv)
	if id, ok := binding.occurrenceIdentity(binding.records[1].id); ok {
		t.Fatalf("unexpected established identity %q", id)
	}
	_, resultHandle := boundResultByID(t, binding, "toolu_named")
	if facts, held := binding.result(resultHandle); !held || !facts.Linked || facts.Call != (callOccurrence{Record: binding.records[1].id, Call: 0}) {
		t.Fatalf("facts = %+v (held %v)", facts, held)
	}
	product, report, err := selectFrom(conv, "1", false)
	if err != nil {
		t.Fatalf("select 1: %v", err)
	}
	resDec := selectionDecisionsOf(t, product, occurrenceResult, 2)
	if !reflect.DeepEqual(selectionCarriedOrdinals(product), []int{1, 2}) ||
		report.NecessitiesAdded.Count != 1 || report.NecessitiesAdded.Added[0] != (SelectionNecessity{Ordinal: 2, PulledBy: 1}) ||
		len(resDec) != 1 || len(product.units) != 1 ||
		product.units[0] != (closedUnit{call: callOccurrence{Record: product.binding.recordHandles()[1], Call: 0}, result: resDec[0].result}) {
		t.Errorf("carried=%v added=%+v units=%+v", selectionCarriedOrdinals(product), report.NecessitiesAdded, product.units)
	}
}

func TestSelectOmitsAnUnlinkedResultExplicitly(t *testing.T) {
	for _, arm := range []struct {
		name       string
		resultID   string
		carrier    Message
		wantRecord bool
	}{
		{"unmatched id, empty projection", "toolu_elsewhere", Message{Ordinal: 1, Role: "user", SourceUUID: "r2", DialogueProjected: true}, false},
		{"unmatched id, with dialogue", "toolu_elsewhere", Message{Ordinal: 1, Role: "user", SourceUUID: "r2", Dialogue: "the tool said so", DialogueProjected: true}, true},
		{"empty id, no dialogue", "", Message{Ordinal: 1, Role: "user", SourceUUID: "r2"}, false},
	} {
		conv := testConversation(
			Message{Ordinal: 0, Role: "assistant", Dialogue: "ran it", DialogueProjected: true, SourceUUID: "c1",
				ToolCalls: []ToolCall{{ToolUseID: "toolu_kept", Name: "Bash"}}},
			arm.carrier,
		)
		conv.Messages[1].ToolResults = []ToolResult{{ToolUseID: arm.resultID, ContentRaw: "orphan text"}}
		product, report, err := selectFrom(conv, "0-1", false)
		if err != nil {
			t.Fatalf("%s: %v", arm.name, err)
		}
		wantCarried, wantPlan := []int{0}, planOmit
		if arm.wantRecord {
			wantCarried, wantPlan = []int{0, 1}, planEmit
		}
		if !reflect.DeepEqual(selectionCarriedOrdinals(product), wantCarried) {
			t.Fatalf("%s: carried=%v want=%v", arm.name, selectionCarriedOrdinals(product), wantCarried)
		}
		recDec := selectionRecordDecision(t, product, 1)
		if recDec.required != requirementSelected || recDec.planned != wantPlan {
			t.Errorf("%s: recDec=%+v", arm.name, recDec)
		}
		if !arm.wantRecord && (report.Included.Count != 1 || report.Excluded.Count != 1 || report.Excluded.Regions[0] != "1") {
			t.Errorf("%s: included=%+v excluded=%+v", arm.name, report.Included, report.Excluded)
		}
		resDecs := selectionDecisionsOf(t, product, occurrenceResult, 1)
		if len(resDecs) != 1 || resDecs[0].planned != planOmit || resDecs[0].required != requirementSelected ||
			resDecs[0].established.Linked || len(product.units) != 0 ||
			report.UnpairedToolResults.Count != 1 || !reflect.DeepEqual(report.UnpairedToolResults.Regions, []string{"1"}) ||
			report.CallsUndischarged.Count != 1 || !reflect.DeepEqual(report.CallsUndischarged.Regions, []string{"0"}) {
			t.Errorf("%s: resDecs=%+v units=%+v report=%+v", arm.name, resDecs, product.units, report)
		}
	}
}

func TestSelectCountsUndischargedCallsAndKeepsThemOutOfUnits(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "assistant", Dialogue: "ran it", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_open", Name: "Bash"}}},
		Message{Ordinal: 1, Role: "user", Dialogue: "carried on", DialogueProjected: true, SourceUUID: "u2"},
	)
	product, report, err := selectFrom(conv, "0-1", false)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	callDecs := selectionDecisionsOf(t, product, occurrenceCall, 0)
	if len(callDecs) != 1 || callDecs[0].planned != planEmit || len(product.units) != 0 ||
		report.CallsUndischarged.Count != 1 || !reflect.DeepEqual(report.CallsUndischarged.Regions, []string{"0"}) ||
		report.UnpairedToolResults.Count != 0 {
		t.Errorf("callDecs=%+v units=%+v report=%+v", callDecs, product.units, report)
	}
}

func TestSelectSpellsARepeatedOccurrenceOnce(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "assistant", Dialogue: "two calls", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_one", Name: "Bash"}, {ToolUseID: "toolu_two", Name: "Bash"}}},
		Message{Ordinal: 1, Role: "user", SourceUUID: "r2",
			ToolResults: []ToolResult{{ContentRaw: "one"}, {ContentRaw: "two"}}},
	)
	_, report, err := selectFrom(conv, "0-1", false)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if report.CallsUndischarged.Count != 2 || !reflect.DeepEqual(report.CallsUndischarged.Regions, []string{"0"}) ||
		report.UnpairedToolResults.Count != 2 || !reflect.DeepEqual(report.UnpairedToolResults.Regions, []string{"1"}) {
		t.Errorf("report = %+v", report)
	}
}

func TestSelectCarriesTheReadsOwnFactsPerOccurrence(t *testing.T) {
	conv := selectionPairConversation()
	conv.Branch = &BranchRead{Resolved: true}
	product, _, err := selectFrom(conv, "0-", false)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	for ordinal, want := range map[int]string{0: "u1", 1: "c2", 2: "r3"} {
		dec := selectionRecordDecision(t, product, ordinal)
		if !dec.established.Attributed || dec.established.Identity != want || !dec.established.OnLineKnown || !dec.established.OnSourceLine {
			t.Errorf("record %d established = %+v", ordinal, dec.established)
		}
		if bound, held := product.binding.occurrenceIdentity(dec.record); !held || bound != want {
			t.Errorf("binding identity(%d) = (%q, %v), want %q", ordinal, bound, held, want)
		}
	}
	carrier := selectionRecordDecision(t, product, 1)
	callDecs := selectionDecisionsOf(t, product, occurrenceCall, 1)
	if len(callDecs) != 1 || callDecs[0].call != 0 || callDecs[0].record != carrier.record {
		t.Fatalf("callDecs = %+v", callDecs)
	}
	id, attr := product.binding.occurrenceIdentity(carrier.record)
	onLine, known := product.binding.onSourceLine(carrier.record)
	if callDecs[0].established != (establishedOccurrence{Identity: id, Attributed: attr, OnSourceLine: onLine, OnLineKnown: known}) {
		t.Errorf("call established = %+v", callDecs[0].established)
	}
	resDecs := selectionDecisionsOf(t, product, occurrenceResult, 2)
	if len(resDecs) != 1 {
		t.Fatalf("resDecs = %+v", resDecs)
	}
	res := resDecs[0].established
	if !res.Linked || res.Call != (callOccurrence{Record: carrier.record, Call: 0}) ||
		!res.StatusStated || res.Status != "errored" || res.Identity != "r3" || !res.Attributed {
		t.Errorf("result established = %+v", res)
	}
}
