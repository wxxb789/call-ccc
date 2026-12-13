package ccc

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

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
				case errors.Is(err, ErrBadSelection) && !errors.Is(err, ErrStrictSelection):
					badRefusals++
				default:
					t.Fatalf("non-strict refused %q with unexpected %v", spec, err)
				}
				continue
			}
			selections++
			assertClosedSelection(t, spec, product, report)
			again, againReport, err := selectFrom(graph, spec, false)
			if err != nil || !reflect.DeepEqual(product, again) || !reflect.DeepEqual(report, againReport) {
				t.Fatalf("Select(%q) non-deterministic", spec)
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
					t.Fatalf("Select(%q, strict) unexpected %v", spec, strictErr)
				}
				continue
			}
			if !reflect.DeepEqual(product.records, strictProduct.records) ||
				!reflect.DeepEqual(product.units, strictProduct.units) ||
				!reflect.DeepEqual(product.decisions, strictProduct.decisions) {
				t.Fatalf("Select(%q, strict) differed without split", spec)
			}
		}
	}
	if selections < 500 || strictRefusals == 0 || orderRefusals == 0 || badRefusals == 0 {
		t.Errorf("vacuous counts: selections=%d strict=%d order=%d bad=%d", selections, strictRefusals, orderRefusals, badRefusals)
	}
	t.Logf("closure properties held over %d graphs × %d specs: %d ok, %d strict, %d order, %d bad",
		len(graphs), len(specs), selections, strictRefusals, orderRefusals, badRefusals)
}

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
							Message{Ordinal: base, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1"},
							Message{Ordinal: base + 1, Role: "assistant", Dialogue: "working", DialogueProjected: true, SourceUUID: "c2"},
							Message{Ordinal: base + 2, Role: "user", Dialogue: "outcome", DialogueProjected: true, SourceUUID: "r3"},
							Message{Ordinal: last, Role: "assistant", Dialogue: "after", DialogueProjected: true, SourceUUID: "d5"},
							Message{Ordinal: base + 5, Role: "user", SourceUUID: "s6",
								ToolResults: []ToolResult{{ToolUseID: "toolu_silent", ContentRaw: "no call names this"}}},
						)
						for _, id := range calls {
							graph.Messages[1].ToolCalls = append(graph.Messages[1].ToolCalls, ToolCall{ToolUseID: id, Name: "Bash", InputJSON: `{"command":"true"}`})
						}
						for _, id := range results {
							graph.Messages[2].ToolResults = append(graph.Messages[2].ToolResults, ToolResult{ToolUseID: id, Status: status, ContentRaw: "outcome text"})
						}
						if reversed {
							graph.Messages[1].ToolCalls, graph.Messages[2].ToolCalls = graph.Messages[2].ToolCalls, graph.Messages[1].ToolCalls
							graph.Messages[1].ToolResults, graph.Messages[2].ToolResults = graph.Messages[2].ToolResults, graph.Messages[1].ToolResults
						}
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

func assertClosedSelection(t *testing.T, spec string, product closedSelection, report SelectionReport) {
	t.Helper()
	binding := product.binding
	if binding == nil {
		t.Fatal("selection missing binding")
	}
	handles := binding.recordHandles()
	indexOf := make(map[recordHandle]int, len(handles))
	for i, h := range handles {
		indexOf[h] = i
	}
	recordOf := make(map[resultHandle]recordHandle)
	recordDecs := make(map[recordHandle]selectionDecision, len(handles))
	callDecs := make(map[callOccurrence]selectionDecision)
	resultDecs := make(map[resultHandle]selectionDecision)
	totalCalls, totalResults := 0, 0
	type linkedPair struct {
		call   callOccurrence
		result resultHandle
	}
	var pairs []linkedPair
	for _, h := range handles {
		rec, _ := binding.record(h)
		totalCalls += len(rec.message.ToolCalls)
		totalResults += len(rec.results)
		for _, rh := range rec.results {
			recordOf[rh] = h
			if facts, _ := binding.result(rh); facts.Linked {
				pairs = append(pairs, linkedPair{call: facts.Call, result: rh})
			}
		}
	}
	for _, d := range product.decisions {
		switch d.kind {
		case occurrenceRecord:
			if _, dup := recordDecs[d.record]; dup {
				t.Fatalf("duplicate record decision: %+v", d)
			}
			recordDecs[d.record] = d
		case occurrenceCall:
			occ := callOccurrence{Record: d.record, Call: d.call}
			if _, dup := callDecs[occ]; dup {
				t.Fatalf("duplicate call decision: %+v", d)
			}
			callDecs[occ] = d
		case occurrenceResult:
			if _, dup := resultDecs[d.result]; dup {
				t.Fatalf("duplicate result decision: %+v", d)
			}
			resultDecs[d.result] = d
		}
	}
	if len(recordDecs) != len(handles) || len(callDecs) != totalCalls || len(resultDecs) != totalResults {
		t.Fatalf("decision counts (%d,%d,%d) != (%d,%d,%d)", len(recordDecs), len(callDecs), len(resultDecs), len(handles), totalCalls, totalResults)
	}
	for _, d := range product.decisions {
		rec, held := binding.record(d.record)
		if !held {
			t.Fatalf("decision names unknown record: %+v", d)
		}
		want := establishedOccurrence{
			Identity: rec.facts.Identity, Attributed: rec.facts.Attributed,
			OnSourceLine: rec.facts.OnLine, OnLineKnown: rec.facts.OnLineKnown,
		}
		if d.kind == occurrenceResult {
			facts, held := binding.result(d.result)
			if !held {
				t.Fatalf("result decision names unknown result: %+v", d)
			}
			want.Call, want.Linked, want.Status, want.StatusStated = facts.Call, facts.Linked, facts.Status, facts.Stated
		}
		if d.established != want {
			t.Errorf("%v established=%+v want=%+v", d.kind, d.established, want)
		}
		if d.kind != occurrenceRecord && d.required != recordDecs[d.record].required {
			t.Errorf("%v required=%v carrier=%v", d.kind, d.required, recordDecs[d.record].required)
		}
	}
	carried := make(map[recordHandle]bool, len(product.records))
	counterparts := map[recordHandle]bool{}
	carriedOrdinals := map[int]bool{}
	pos := 0
	for _, rec := range product.records {
		carried[rec.id] = true
		carriedOrdinals[rec.message.Ordinal] = true
		if rec.requirement == requirementCounterpart {
			counterparts[rec.id] = true
		}
		if bound, held := binding.record(rec.id); !held || !reflect.DeepEqual(rec.message, bound.message) {
			t.Errorf("carried record mismatch: %+v", rec.message)
		}
		if rec.message.Ordinal != recordDecs[rec.id].ordinal || recordDecs[rec.id].planned != planEmit {
			t.Errorf("carried record decision mismatch: %+v", recordDecs[rec.id])
		}
		found := false
		for pos < len(handles) {
			match := handles[pos] == rec.id
			pos++
			if match {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("carried record %+v out of source order", rec.id)
		}
	}

	isRecordEmpty := func(h recordHandle) bool {
		rec, _ := binding.record(h)
		if len(rec.message.ToolCalls) > 0 || strings.TrimSpace(rec.message.Thinking) != "" || dialogueOf(rec.message).Text != "" {
			return false
		}
		for _, rh := range rec.results {
			if facts, _ := binding.result(rh); facts.Linked {
				return false
			}
		}
		return true
	}

	included, necessities, excluded := 0, 0, 0
	requiredRecords := map[recordHandle]bool{}
	for h, d := range recordDecs {
		if (d.planned == planEmit) != carried[h] {
			t.Errorf("record %+v delivered=%v planned=%v", h, carried[h], d.planned)
		}
		if d.required == requirementSelected && !specNames(t, spec, d.ordinal) {
			t.Errorf("selected ordinal %d not named by %q", d.ordinal, spec)
		}
		if d.required == requirementNotRequired {
			if specNames(t, spec, d.ordinal) || carried[h] {
				t.Errorf("unrequired record %+v inconsistent with spec %q / carried=%v", d, spec, carried[h])
			}
		} else {
			requiredRecords[h] = true
			if carried[h] != !isRecordEmpty(h) {
				t.Errorf("required record emptiness mismatch: carried=%v %+v", carried[h], d)
			}
		}
		switch {
		case d.required == requirementSelected && carried[h]:
			included++
		case d.required == requirementCounterpart:
			necessities++
		default:
			excluded++
		}
	}

	// P1 & P2: closure and unit conservation.
	wantUnits := map[closedUnit]int{}
	for _, pair := range pairs {
		rc := recordOf[pair.result]
		if carried[pair.call.Record] != carried[rc] {
			t.Errorf("split pair %+v", pair)
		}
		if (resultDecs[pair.result].planned == planEmit) != (callDecs[pair.call].planned == planEmit) {
			t.Errorf("mismatched plan on pair %+v", pair)
		}
		if carried[pair.call.Record] && carried[rc] {
			wantUnits[closedUnit{call: pair.call, result: pair.result}]++
		}
	}
	gotUnits := map[closedUnit]int{}
	for _, u := range product.units {
		gotUnits[u]++
		if callDecs[u.call].planned != planEmit || resultDecs[u.result].planned != planEmit ||
			!carried[u.call.Record] || !carried[recordOf[u.result]] || indexOf[u.call.Record] > indexOf[recordOf[u.result]] {
			t.Errorf("invalid closed unit %+v", u)
		}
		delete(counterparts, u.call.Record)
		delete(counterparts, recordOf[u.result])
	}
	if len(counterparts) > 0 || !reflect.DeepEqual(gotUnits, wantUnits) {
		t.Errorf("counterparts=%v gotUnits=%+v wantUnits=%+v", counterparts, gotUnits, wantUnits)
	}

	// P3 & P4: adjacency validity and exact disposition conservation.
	for h, d := range resultDecs {
		if d.established.Linked {
			facts, _ := binding.result(h)
			rec, _ := binding.record(d.established.Call.Record)
			if d.established.Call != facts.Call || d.established.Call.Call < 0 || d.established.Call.Call >= len(rec.message.ToolCalls) {
				t.Fatalf("invalid carried link %+v", d.established.Call)
			}
		} else if d.planned == planEmit {
			t.Errorf("emitted unlinked result %+v", d)
		}
	}
	if report.Space.Records != len(handles) ||
		included != report.Included.Count || necessities != report.NecessitiesAdded.Count || excluded != report.Excluded.Count ||
		report.Included.Count+report.Excluded.Count+report.NecessitiesAdded.Count != len(handles) {
		t.Errorf("report counts mismatch: %+v vs (%d,%d,%d)", report, included, necessities, excluded)
	}
	for _, n := range report.NecessitiesAdded.Added {
		if !carriedOrdinals[n.PulledBy] {
			t.Errorf("necessity pulled by uncarried ordinal %d", n.PulledBy)
		}
	}
	answeredCalls := map[callOccurrence]bool{}
	for _, pair := range pairs {
		answeredCalls[pair.call] = true
	}
	undischarged, unpaired := 0, 0
	for occ, d := range callDecs {
		if d.planned == planEmit && !answeredCalls[occ] {
			undischarged++
		}
	}
	for h, d := range resultDecs {
		if d.planned == planOmit && requiredRecords[recordOf[h]] && !d.established.Linked {
			unpaired++
		}
	}
	if undischarged != report.CallsUndischarged.Count || unpaired != report.UnpairedToolResults.Count {
		t.Errorf("undischarged=%d/%d unpaired=%d/%d", undischarged, report.CallsUndischarged.Count, unpaired, report.UnpairedToolResults.Count)
	}
}

func assertLinkedRefusalPair(t *testing.T, binding boundSource, call callOccurrence, result resultHandle) {
	t.Helper()
	if binding == nil {
		t.Fatal("refusal missing binding")
	}
	rec, held := binding.record(call.Record)
	if !held || call.Call < 0 || call.Call >= len(rec.message.ToolCalls) {
		t.Fatalf("invalid refusal call %+v", call)
	}
	if facts, held := binding.result(result); !held || !facts.Linked || facts.Call != call {
		t.Fatalf("refusal link mismatch: %+v vs %+v", facts, call)
	}
}

func assertStrictSplit(t *testing.T, spec string, err error) {
	t.Helper()
	var refusal strictSplitRefusal
	if !errors.As(err, &refusal) {
		t.Fatalf("not strictSplitRefusal: %v", err)
	}
	assertLinkedRefusalPair(t, refusal.source, refusal.call, refusal.result)
	selCall, selRes := specNames(t, spec, refusal.callOrdinal), specNames(t, spec, refusal.resultOrdinal)
	if selCall == selRes || refusal.selectedCall != selCall {
		t.Fatalf("strict split mismatch: %+v (%v, %v)", refusal, selCall, selRes)
	}
}

func assertReversedPairRefusal(t *testing.T, err error) unrepresentableOrderRefusal {
	t.Helper()
	var refusal unrepresentableOrderRefusal
	if !errors.As(err, &refusal) {
		t.Fatalf("not unrepresentableOrderRefusal: %v", err)
	}
	assertLinkedRefusalPair(t, refusal.source, refusal.call, refusal.result)
	callIdx, resIdx := -1, -1
	for i, h := range refusal.source.recordHandles() {
		if h == refusal.call.Record {
			callIdx = i
		}
		carrier, _ := refusal.source.record(h)
		for _, rh := range carrier.results {
			if rh == refusal.result {
				resIdx = i
			}
		}
	}
	if callIdx < 0 || resIdx < 0 || resIdx >= callIdx {
		t.Fatalf("not reversed: call=%d result=%d", callIdx, resIdx)
	}
	return refusal
}

func specNames(t *testing.T, spec string, ordinal int) bool {
	t.Helper()
	regions, err := parseSelectionSpec(spec)
	if err != nil {
		t.Fatalf("parseSelectionSpec(%q): %v", spec, err)
	}
	return regionsName(regions, ordinal)
}
