package ccc

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func selectionPairConversation() Conversation {
	return testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u1"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true, SourceUUID: "c2",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_pair", Name: "Bash", InputJSON: `{"command":"true"}`}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r3",
			ToolResults: []ToolResult{{ToolUseID: "toolu_pair", Status: "errored", ContentRaw: "boom"}}},
	)
}

func selectionChainConversation() Conversation {
	return testConversation(
		Message{Ordinal: 0, Role: "assistant", Dialogue: "first call", DialogueProjected: true, SourceUUID: "c1",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_one", Name: "Bash"}}},
		Message{Ordinal: 1, Role: "user", SourceUUID: "r2",
			ToolCalls:   []ToolCall{{ToolUseID: "toolu_two", Name: "Bash"}},
			ToolResults: []ToolResult{{ToolUseID: "toolu_one", Status: "completed", ContentRaw: "one"}}},
		Message{Ordinal: 2, Role: "user", SourceUUID: "r3",
			ToolResults: []ToolResult{{ToolUseID: "toolu_two", Status: "completed", ContentRaw: "two"}}},
	)
}

func arbitraryConversationWithOrdinals(ordinals ...int) Conversation {
	messages := make([]Message, 0, len(ordinals))
	for i, ordinal := range ordinals {
		messages = append(messages, Message{
			Ordinal: ordinal, Role: "user", Dialogue: "record", DialogueProjected: true,
			SourceUUID: "record-" + string(rune('a'+i)),
		})
	}
	return testConversation(messages...)
}

func selectionCarriedOrdinals(product closedSelection) []int {
	ordinals := make([]int, 0, len(product.records))
	for _, r := range product.records {
		ordinals = append(ordinals, r.message.Ordinal)
	}
	return ordinals
}

func selectionDecisionsOf(t *testing.T, product closedSelection, kind occurrenceKind, ordinal int) []selectionDecision {
	t.Helper()
	var found []selectionDecision
	for _, d := range product.decisions {
		if d.kind == kind && d.ordinal == ordinal {
			found = append(found, d)
		}
	}
	return found
}

func selectionRecordDecision(t *testing.T, product closedSelection, ordinal int) selectionDecision {
	t.Helper()
	found := selectionDecisionsOf(t, product, occurrenceRecord, ordinal)
	if len(found) != 1 {
		t.Fatalf("%d record decisions at ordinal %d, want 1", len(found), ordinal)
	}
	return found[0]
}

func TestSelectMatchesTheOrdinalValuesTheReadSupplied(t *testing.T) {
	product, report, err := selectFrom(arbitraryConversationWithOrdinals(0, 1, 2, 3, 4), "1-3", false)
	if err != nil {
		t.Fatalf("select 1-3: %v", err)
	}
	if got := selectionCarriedOrdinals(product); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("carried = %v, want [1 2 3]", got)
	}
	if report.Space != (OrdinalSpace{Min: 0, Max: 4, Records: 5, Contiguous: true}) ||
		report.Included.Count != 3 || !reflect.DeepEqual(report.Included.Regions, []string{"1-3"}) ||
		report.Excluded.Count != 2 || !reflect.DeepEqual(report.Excluded.Regions, []string{"0", "4"}) ||
		report.NecessitiesAdded.Count != 0 || len(report.NecessitiesAdded.Added) != 0 {
		t.Errorf("report = %+v", report)
	}

	shelley := arbitraryConversationWithOrdinals(1, 2, 3, 4, 5)
	product, report, err = selectFrom(shelley, "1-5", false)
	if err != nil || !reflect.DeepEqual(selectionCarriedOrdinals(product), []int{1, 2, 3, 4, 5}) ||
		report.Space != (OrdinalSpace{Min: 1, Max: 5, Records: 5, Contiguous: true}) {
		t.Fatalf("shelley 1-5 err=%v report=%+v", err, report)
	}
	for _, spec := range []string{"0", "0-"} {
		if _, _, err := selectFrom(shelley, spec, false); !errors.Is(err, ErrBadSelection) || !strings.Contains(err.Error(), "ordinals 1-5") {
			t.Errorf("Select(%q) on 1..5 = %v", spec, err)
		}
	}

	gapped := arbitraryConversationWithOrdinals(0, 2, 5)
	product, report, err = selectFrom(gapped, "0-5", false)
	if err != nil || !reflect.DeepEqual(selectionCarriedOrdinals(product), []int{0, 2, 5}) || report.Space.Contiguous {
		t.Fatalf("gapped 0-5 err=%v space=%+v", err, report.Space)
	}
	for _, arm := range []struct {
		spec        string
		want        []int
		wantRegions []string
	}{
		{"2,5", []int{2, 5}, []string{"2", "5"}},
		{"2-", []int{2, 5}, []string{"2", "5"}},
		{"0-", []int{0, 2, 5}, []string{"0", "2", "5"}},
	} {
		product, report, err := selectFrom(gapped, arm.spec, false)
		if err != nil {
			t.Fatalf("select %q: %v", arm.spec, err)
		}
		if !reflect.DeepEqual(selectionCarriedOrdinals(product), arm.want) ||
			report.Included.Count != len(arm.want) || !reflect.DeepEqual(report.Included.Regions, arm.wantRegions) {
			t.Errorf("select %q: carried=%v included=%+v", arm.spec, selectionCarriedOrdinals(product), report.Included)
		}
	}
}

func TestSelectRefusesABadSpecificationByName(t *testing.T) {
	conv := arbitraryConversationWithOrdinals(0, 1, 2)
	for _, tc := range []struct{ spec, want string }{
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
	} {
		_, _, err := selectFrom(conv, tc.spec, false)
		if !errors.Is(err, ErrBadSelection) || errors.Is(err, ErrStrictSelection) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Select(%q) = %v, want ErrBadSelection containing %q", tc.spec, err, tc.want)
		}
	}
	if _, _, err := selectFrom(Conversation{}, "x", false); !errors.Is(err, ErrBadSelection) || !strings.Contains(err.Error(), "is not an ordinal value") {
		t.Errorf("empty read bad spec err = %v", err)
	}
}

func TestSelectRefusesAnOrdinalOutsideTheReadsSpace(t *testing.T) {
	conv := arbitraryConversationWithOrdinals(0, 1, 2)
	for _, tc := range []struct{ spec, want string }{
		{"3", "returned 3 record(s) at ordinals 0-2"},
		{"9", "returned 3 record(s) at ordinals 0-2"},
		{"3-", "returned 3 record(s) at ordinals 0-2"},
		{"0-9", "returned 3 record(s) at ordinals 0-2"},
		{"-9", "is not an ordinal value"},
	} {
		if _, _, err := selectFrom(conv, tc.spec, false); !errors.Is(err, ErrBadSelection) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Select(%q) = %v, want ErrBadSelection containing %q", tc.spec, err, tc.want)
		}
	}
}

func TestSelectRefusesASpecThatSelectsNothing(t *testing.T) {
	conv := arbitraryConversationWithOrdinals(0, 2, 5)
	for _, spec := range []string{"1", "3", "4"} {
		_, _, err := selectFrom(conv, spec, false)
		if !errors.Is(err, ErrBadSelection) || !strings.Contains(err.Error(), "no record would be carried") || !strings.Contains(err.Error(), "0,2,5") {
			t.Errorf("Select(%q) = %v", spec, err)
		}
	}
}

func TestSelectRefusesAReadWithNoRecords(t *testing.T) {
	if _, _, err := selectFrom(Conversation{}, "0", false); !errors.Is(err, ErrBadSelection) || !strings.Contains(err.Error(), "no records") {
		t.Errorf("Select(0) on empty read = %v", err)
	}
}

func TestOrdinalSpaceCountsDistinctValues(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ordinals []int
		want     OrdinalSpace
	}{
		{"consecutive", []int{0, 1, 2}, OrdinalSpace{Min: 0, Max: 2, Records: 3, Contiguous: true}},
		{"nonzero base", []int{1, 2, 3, 4, 5}, OrdinalSpace{Min: 1, Max: 5, Records: 5, Contiguous: true}},
		{"duplicate in run", []int{0, 1, 2, 2}, OrdinalSpace{Min: 0, Max: 2, Records: 4, Contiguous: true}},
		{"duplicate beside gap", []int{0, 2, 2}, OrdinalSpace{Min: 0, Max: 2, Records: 3, Contiguous: false}},
		{"gap", []int{0, 2, 5}, OrdinalSpace{Min: 0, Max: 5, Records: 3, Contiguous: false}},
		{"single", []int{7}, OrdinalSpace{Min: 7, Max: 7, Records: 1, Contiguous: true}},
		{"repeated single", []int{2, 2}, OrdinalSpace{Min: 2, Max: 2, Records: 2, Contiguous: true}},
		{"empty", nil, OrdinalSpace{}},
	} {
		if got := ordinalSpaceOf(tc.ordinals); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
	product, report, err := selectFrom(arbitraryConversationWithOrdinals(0, 1, 2, 2, 4), "0-4", false)
	if err != nil {
		t.Fatalf("select duplicate-ordinal read: %v", err)
	}
	if report.Space != (OrdinalSpace{Min: 0, Max: 4, Records: 5, Contiguous: false}) ||
		!reflect.DeepEqual(selectionCarriedOrdinals(product), []int{0, 1, 2, 2, 4}) {
		t.Errorf("space=%+v carried=%v", report.Space, selectionCarriedOrdinals(product))
	}
}

func TestRecordCarriesNothingPinsTheEmptyContainerShapes(t *testing.T) {
	for _, tc := range []struct {
		name         string
		message      Message
		linkedResult bool
		want         bool
	}{
		{"empty", Message{}, false, true},
		{"empty projection beside unlinked result", Message{DialogueProjected: true}, false, true},
		{"content", Message{Content: "words"}, false, false},
		{"whitespace content", Message{Content: "   "}, false, false},
		{"only reasoning trace", Message{Content: "[Thinking]\nstep\n[/Thinking]", ContentRendersThinking: true, Thinking: "step"}, false, false},
		{"recorded call", Message{ToolCalls: []ToolCall{{ToolUseID: "toolu_1"}}}, false, false},
		{"dialogue text", Message{Dialogue: "said", DialogueProjected: true}, false, false},
		{"linked result", Message{}, true, false},
		{"empty compaction boundary (plain select D2)", Message{Role: "assistant", IsSystem: true, IsCompactBoundary: true}, false, true},
	} {
		if got := recordCarriesNothing(tc.message, tc.linkedResult); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
