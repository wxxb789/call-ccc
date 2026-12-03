package ccc

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func bindingAt(second int) time.Time {
	return time.Date(2026, 5, 5, 10, 0, second, 0, time.UTC)
}

func bindingUser(ordinal int, text, uuid, parent string, second int) Message {
	return Message{
		Ordinal: ordinal, Role: "user", Content: text, Dialogue: text, DialogueProjected: true,
		SourceUUID: uuid, SourceParentUUID: parent, Timestamp: bindingAt(second),
	}
}

func bindingAssistant(ordinal int, text, uuid, parent string, second int) Message {
	return Message{
		Ordinal: ordinal, Role: "assistant", Content: text, Dialogue: text, DialogueProjected: true,
		SourceUUID: uuid, SourceParentUUID: parent, Timestamp: bindingAt(second),
	}
}

// TestBindingCarriesEveryOccurrenceWithTheIdentityTheSourceRecorded pins the binding's totality: every
// recorded call and result occurrence has an entry of its own, keyed by its place, carrying the id the
// source recorded on it (empty where it recorded none) -- so a consumer can tell two occurrences apart
// even where the source gave them no id.
func TestBindingCarriesEveryOccurrenceWithTheIdentityTheSourceRecorded(t *testing.T) {
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "source", Cwd: "/work/project"},
		Messages: []Message{
			bindingUser(0, "start", "u1", "", 0),
			{
				Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
				SourceUUID: "a2", SourceParentUUID: "u1", Timestamp: bindingAt(1),
				ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Bash", InputJSON: `{"command":"true"}`}},
			},
			{
				Ordinal: 2, Role: "user", SourceUUID: "r3", SourceParentUUID: "a2",
				Timestamp:   bindingAt(2),
				ToolResults: []ToolResult{{ToolUseID: "toolu_a", ContentRaw: "ok"}},
			},
			{
				Ordinal: 3, Role: "assistant", Dialogue: "again", DialogueProjected: true,
				SourceUUID: "a4", SourceParentUUID: "a2", Timestamp: bindingAt(3),
				ToolCalls: []ToolCall{{Name: "Read"}, {Name: "Grep"}},
			},
			{
				Ordinal: 4, Role: "user", SourceUUID: "r5", SourceParentUUID: "a4",
				Timestamp:   bindingAt(4),
				ToolResults: []ToolResult{{ContentRaw: "unnamed"}},
			},
		},
	}
	binding := bindSource(conversation.Messages, conversation.Source.Provider)
	if len(binding.calls) != 3 || len(binding.results) != 2 {
		t.Fatalf("binding holds %d call(s) and %d result(s), want three calls and two results",
			len(binding.calls), len(binding.results))
	}
	for place, want := range map[callOccurrence]string{
		{message: 1, call: 0}: "toolu_a",
		{message: 3, call: 0}: "",
		{message: 3, call: 1}: "",
	} {
		entry, ok := binding.callAnswer(place)
		if !ok {
			t.Errorf("call %+v has no entry", place)
			continue
		}
		if entry.id != want {
			t.Errorf("call %+v records id %q, want %q", place, entry.id, want)
		}
	}
	for place, want := range map[resultOccurrence]string{
		{message: 2, result: 0}: "toolu_a",
		{message: 4, result: 0}: "",
	} {
		entry, ok := binding.resultAnswer(place)
		if !ok {
			t.Errorf("result %+v has no entry", place)
			continue
		}
		if entry.id != want {
			t.Errorf("result %+v records id %q, want %q", place, entry.id, want)
		}
	}
}

// TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames pins the read's own ownership link: a
// result's recorded ancestry decides first, the id's nearest earlier occurrence second, and an id whose
// only call stands after the result (or outside the read) is not a link at all.
func TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames(t *testing.T) {
	call := func(uuid, parent, id string, second int) Message {
		message := bindingAssistant(0, "call", uuid, parent, second)
		message.ToolCalls = []ToolCall{{ToolUseID: id, Name: "Bash"}}
		return message
	}
	result := func(uuid, parent, id string, second int) Message {
		message := bindingUser(0, "", uuid, parent, second)
		message.ToolResults = []ToolResult{{ToolUseID: id, ContentRaw: "ok"}}
		return message
	}
	messages := []Message{
		call("a1", "", "toolu_x", 0),
		call("a2", "a1", "toolu_x", 1),
		call("b3", "a1", "toolu_x", 2),
		result("r4", "a2", "toolu_x", 3),
		result("r5", "", "toolu_x", 4),
		result("r6", "a1", "toolu_later", 5),
		call("a7", "r6", "toolu_later", 6),
	}
	binding := bindSource(messages, "claude")
	for place, want := range map[resultOccurrence]callOccurrence{
		{message: 3, result: 0}: {message: 1, call: 0},
		{message: 4, result: 0}: {message: 2, call: 0},
	} {
		got, ok := binding.owner(place)
		if !ok {
			t.Errorf("result %+v has no owner, want the call its recorded ancestry or nearest id names", place)
			continue
		}
		if got != want {
			t.Errorf("result %+v pairs with %+v, want %+v", place, got, want)
		}
	}
	if owner, ok := binding.owner(resultOccurrence{message: 5, result: 0}); ok {
		t.Errorf("the result naming a call recorded after it pairs with %+v, want no owner", owner)
	}
}

// TestBindingCarriesAnIdlessResultAsUnknownNeverGuessed pins the deferral the seam carries instead of an
// inference: a result the source recorded with no id has no entry in the read's pairing however many
// calls stand open -- a writer's own reading for an unreduced document is its business, and the binding
// never turns it into the read's answer.
func TestBindingCarriesAnIdlessResultAsUnknownNeverGuessed(t *testing.T) {
	conversation := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "source", Cwd: "/work/project"},
		Messages: []Message{
			{
				Ordinal: 0, Role: "assistant", Dialogue: "one call", DialogueProjected: true,
				SourceUUID: "a1", Timestamp: bindingAt(0),
				ToolCalls: []ToolCall{{Name: "Bash"}},
			},
			{
				Ordinal: 1, Role: "user", SourceUUID: "r2", SourceParentUUID: "a1",
				Timestamp: bindingAt(1), ToolResults: []ToolResult{{ContentRaw: "ok"}},
			},
		},
	}
	binding := bindSource(conversation.Messages, conversation.Source.Provider)
	place := resultOccurrence{message: 1, result: 0}
	entry, ok := binding.resultAnswer(place)
	if !ok {
		t.Fatalf("the id-less result has no entry")
	}
	if entry.pairing != pairingUnknown {
		t.Errorf("the id-less result's pairing = %q, want %q", entry.pairing, pairingUnknown)
	}
	if owner, ok := binding.owner(place); ok {
		t.Errorf("the id-less result pairs with %+v, want no owner", owner)
	}
	if call, ok := binding.callAnswer(callOccurrence{message: 0, call: 0}); !ok ||
		call.finality != callFinalityUnknown {
		t.Errorf("the call the result could be inferred onto = %+v, want %s", call, callFinalityUnknown)
	}
}

// TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes pins the lifecycle answers, per occurrence:
// what the read established for each call before any cut — the last recorded outcome deciding, the
// archive's derived summary counting as the outcome only where the read pairs no result event with the
// call, an error word with no later outcome deciding `failed`, a word the vocabulary cannot classify (a
// refusal like `denied`) carried as not-established rather than guessed into a family, and the
// not-established shapes kept apart (progress alone is in-progress; a third-meaning word and no evidence
// at all are unknown) — and whether each recorded result's own status states an outcome rather than the
// progress a read streams while a call is still executing.
func TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes(t *testing.T) {
	call := func(uuid string, second int) Message {
		message := bindingAssistant(0, "call", uuid, "", second)
		message.ToolCalls = []ToolCall{{ToolUseID: "toolu_" + uuid, Name: "Bash"}}
		return message
	}
	summary := func(uuid string, second int) Message {
		message := call(uuid, second)
		message.ToolCalls[0].ResultContent = "from the archive"
		return message
	}
	result := func(uuid string, status string, second int) Message {
		message := bindingUser(0, "", uuid, "", second)
		message.ToolResults = []ToolResult{{ToolUseID: "toolu_" + uuid, Status: status, ContentRaw: "out"}}
		return message
	}
	messages := []Message{
		call("a", 0), result("a", "errored", 1), result("a", "completed", 2),
		call("b", 3), result("b", "running", 4), result("b", "completed", 5),
		call("c", 6), result("c", "running", 7),
		call("d", 8),
		call("e", 9), result("e", "cancelled", 10),
		summary("f", 11),
		summary("g", 12), result("g", "running", 13),
		call("h", 14), result("h", "errored", 15),
		call("i", 16), result("i", "denied", 17),
		call("j", 18), result("j", "", 19),
	}
	binding := bindSource(messages, "claude")
	for place, want := range map[resultOccurrence]bool{
		{message: 1, result: 0}:  true,
		{message: 2, result: 0}:  true,
		{message: 4, result: 0}:  false,
		{message: 5, result: 0}:  true,
		{message: 7, result: 0}:  false,
		{message: 10, result: 0}: true,
		{message: 13, result: 0}: false,
		{message: 15, result: 0}: true,
		{message: 17, result: 0}: true,
		{message: 19, result: 0}: true,
	} {
		answer, ok := binding.resultAnswer(place)
		if !ok {
			t.Errorf("result %+v has no entry", place)
			continue
		}
		if answer.statesOutcome != want {
			t.Errorf("result %+v statesOutcome = %v, want %v", place, answer.statesOutcome, want)
		}
	}
	for uuid, want := range map[string]callFinality{
		"a": callFinalityCompleted,
		"b": callFinalityCompleted,
		"c": callFinalityInProgress,
		"d": callFinalityUnknown,
		"e": callFinalityInterrupted,
		"f": callFinalityCompleted,
		"g": callFinalityInProgress,
		"h": callFinalityFailed,
		"i": callFinalityUnknown,
		"j": callFinalityCompleted,
	} {
		var place callOccurrence
		found := false
		for index, message := range messages {
			for callIndex, entry := range message.ToolCalls {
				if entry.ToolUseID == "toolu_"+uuid {
					place, found = callOccurrence{message: index, call: callIndex}, true
				}
			}
		}
		if !found {
			t.Fatalf("no call recorded under id toolu_%s", uuid)
		}
		answer, ok := binding.callAnswer(place)
		if !ok {
			t.Errorf("call %+v has no entry", place)
			continue
		}
		if answer.finality != want {
			t.Errorf("call toolu_%s finality = %q, want %q", uuid, answer.finality, want)
		}
	}
}

// TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut pins the line facts the reduced stream cannot
// re-answer: the walk from the read's last record, the inactive flag a record with an identity earns off
// it, the identity-less record that is never inactive, and the Pi-family projection step the walk takes
// and counts as its own.
func TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut(t *testing.T) {
	branching := Conversation{
		Source: SourceIdentity{Provider: "claude", SessionID: "source", Cwd: "/work/project"},
		Messages: []Message{
			bindingUser(0, "start", "u0", "", 0),
			bindingAssistant(1, "on the line", "a1", "u0", 1),
			bindingAssistant(2, "left branch", "b2", "u0", 2),
			bindingAssistant(3, "the last word", "a3", "a1", 3),
			{Ordinal: 4, Role: "assistant", Dialogue: "no identity", DialogueProjected: true,
				Timestamp: bindingAt(4)},
		},
	}
	binding := bindSource(branching.Messages, branching.Source.Provider)
	for index, want := range []bool{false, false, true, false, false} {
		if got := binding.recordInactive(index); got != want {
			t.Errorf("record %d inactive = %v, want %v", index, got, want)
		}
	}
	for index, want := range []bool{true, true, false, true, true} {
		if got := binding.recordHolds(index); got != want {
			t.Errorf("record %d holds = %v, want %v", index, got, want)
		}
	}
	if inactive, unresolved := binding.lineAnswers(); unresolved != 0 ||
		!reflect.DeepEqual(inactive, []bool{false, false, true, false, false}) {
		t.Errorf("line answers = %v unresolved=%d, want the abandoned branch off the line and no unresolved place",
			inactive, unresolved)
	}

	projected := Conversation{
		Source: SourceIdentity{Provider: "pi", SessionID: "source", Cwd: "/work/project"},
		Messages: []Message{
			{
				Ordinal: 0, Role: "assistant", Dialogue: "call", DialogueProjected: true,
				SourceUUID: "a", Timestamp: bindingAt(0),
				ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Bash"}},
			},
			{
				Ordinal: 1, Role: "user", SourceUUID: "r", SourceParentUUID: "a",
				Timestamp: bindingAt(1), ToolResults: []ToolResult{{ToolUseID: "toolu_a", ContentRaw: "ok"}},
			},
			bindingAssistant(2, "follows the result", "c", "a", 2),
		},
	}
	projectedBinding := bindSource(projected.Messages, projected.Source.Provider)
	if inactive, unresolved := projectedBinding.lineAnswers(); unresolved != 1 ||
		!reflect.DeepEqual(inactive, []bool{false, false, false}) {
		t.Errorf("projected line answers = %v unresolved=%d, want one counted projection step and no inactive record",
			inactive, unresolved)
	}
	if !projectedBinding.recordHolds(1) {
		t.Errorf("the tool result the projection step reaches is off the line")
	}
}

// TestTheCarriedBindingIsWhatTheWritersConsumeNotAFreshWalk pins the seam's discipline on every writer:
// where a document carries a binding, the writer's cross-record answer is the carried one -- a fresh walk
// over the same messages would answer the opposite -- so a reduction can never be re-read as if it were
// the read.
func TestTheCarriedBindingIsWhatTheWritersConsumeNotAFreshWalk(t *testing.T) {
	document := func() Conversation {
		return Conversation{
			Source: SourceIdentity{Provider: "claude", SessionID: "source", Cwd: "/work/project",
				FileModified: bindingAt(0)},
			Messages: []Message{
				bindingUser(0, "kept", "u1", "", 0),
				bindingAssistant(1, "off the carried line", "a2", "u1", 1),
			},
		}
	}
	poisoned := func() Conversation {
		conversation := document()
		conversation.binding = &SourceBinding{
			line: boundLine{
				holds:    []bool{true, false},
				inactive: []bool{false, true},
			},
		}
		return conversation
	}
	inactiveCount := func(losses []Loss) int {
		total := 0
		for _, loss := range losses {
			if loss.Category == "inactive_branch_records" {
				total += loss.Count
			}
		}
		return total
	}
	rollout, err := ConvertToCodexRollout(poisoned(), CodexTargetOptions{SessionID: "target", Now: bindingAt(0)})
	if err != nil {
		t.Fatalf("converting with the carried line: %v", err)
	}
	if bytes.Contains(rollout.Data, []byte("off the carried line")) {
		t.Errorf("the carried line marked the record off it and the rollout holds it:\n%s", rollout.Data)
	}
	if got := inactiveCount(rollout.Losses); got != 1 {
		t.Errorf("inactive_branch_records = %d, want 1", got)
	}
	control, err := ConvertToCodexRollout(document(), CodexTargetOptions{SessionID: "target", Now: bindingAt(0)})
	if err != nil {
		t.Fatalf("converting without a carried binding: %v", err)
	}
	if !bytes.Contains(control.Data, []byte("off the carried line")) {
		t.Errorf("the walk over the same messages reaches the record and the rollout leaves it out:\n%s",
			control.Data)
	}
	if got := inactiveCount(control.Losses); got != 0 {
		t.Errorf("the control counts inactive_branch_records = %d, want 0", got)
	}

	session, err := ConvertToOpenCodeSession(poisoned(), OpenCodeTargetOptions{SessionID: "target", Now: bindingAt(0)})
	if err != nil {
		t.Fatalf("converting to OpenCode with the carried line: %v", err)
	}
	if bytes.Contains(session.Data, []byte("off the carried line")) {
		t.Errorf("the OpenCode document holds a record the carried line leaves off it:\n%s", session.Data)
	}
	if got := inactiveCount(session.Losses); got != 1 {
		t.Errorf("OpenCode inactive_branch_records = %d, want 1", got)
	}

	for name, convert := range map[string]func(Conversation) error{
		"claude": func(conversation Conversation) error {
			_, err := ConvertToClaudeTranscript(conversation, ClaudeTargetOptions{SessionID: "target", Now: bindingAt(0)})
			return err
		},
		"pi": func(conversation Conversation) error {
			_, err := ConvertToPiSession(conversation, PiTargetOptions{SessionID: "target", Now: bindingAt(0)})
			return err
		},
		"omp": func(conversation Conversation) error {
			_, err := ConvertToOMPSession(conversation, OMPTargetOptions{SessionID: "target", Now: bindingAt(0)})
			return err
		},
	} {
		if err := convert(poisoned()); !errors.Is(err, ErrUnrepresentableLeaf) {
			t.Errorf("%s: error = %v, want ErrUnrepresentableLeaf from the carried line", name, err)
		}
		if err := convert(document()); err != nil {
			t.Errorf("%s: the same document without a carried binding: %v", name, err)
		}
	}
}

// TestKeepAllPassKeepsTheDocumentAndEveryRoutesBytes pins the keep-all pass's own decisions: it returns
// the document's messages unchanged with the binding materialised, and every route's writer produces the
// same normalized bytes, items, losses and carried counts for the document with the pass as for the
// document without it -- the writers' consumption of a carried binding is their lazy materialisation.
func TestKeepAllPassKeepsTheDocumentAndEveryRoutesBytes(t *testing.T) {
	documents := map[string]Conversation{
		"linear": {
			Source: SourceIdentity{Provider: "claude", SessionID: "source", Cwd: "/work/project",
				FileModified: bindingAt(0)},
			Messages: []Message{
				bindingUser(0, "start", "u1", "", 0),
				{
					Ordinal: 1, Role: "assistant", Dialogue: "running it", DialogueProjected: true,
					SourceUUID: "a2", SourceParentUUID: "u1", Timestamp: bindingAt(1),
					ToolCalls: []ToolCall{{ToolUseID: "toolu_a", Name: "Bash", InputJSON: `{"command":"true"}`}},
				},
				{
					Ordinal: 2, Role: "user", SourceUUID: "r3", SourceParentUUID: "a2",
					Timestamp:   bindingAt(2),
					ToolResults: []ToolResult{{ToolUseID: "toolu_a", ContentRaw: "ok"}},
				},
				bindingAssistant(3, "done", "a4", "r3", 3),
			},
		},
		"branching": {
			Source: SourceIdentity{Provider: "claude", SessionID: "source", Cwd: "/work/project",
				FileModified: bindingAt(0)},
			Messages: []Message{
				bindingUser(0, "start", "u0", "", 0),
				bindingAssistant(1, "on the line", "a1", "u0", 1),
				bindingAssistant(2, "left branch", "b2", "u0", 2),
				bindingAssistant(3, "the last word", "a3", "a1", 3),
			},
		},
	}
	converters := map[string]func(Conversation) ([]byte, []TargetItem, []Loss, Carried, error){
		"codex": func(conversation Conversation) ([]byte, []TargetItem, []Loss, Carried, error) {
			document, err := ConvertToCodexRollout(conversation, CodexTargetOptions{
				SessionID: "target", CLIVersion: "test", Now: bindingAt(0)})
			return document.Data, document.Items, document.Losses, document.Carried, err
		},
		"claude": func(conversation Conversation) ([]byte, []TargetItem, []Loss, Carried, error) {
			document, err := ConvertToClaudeTranscript(conversation, ClaudeTargetOptions{
				SessionID: "target", CLIVersion: "test", Now: bindingAt(0)})
			return document.Data, document.Items, document.Losses, document.Carried, err
		},
		"pi": func(conversation Conversation) ([]byte, []TargetItem, []Loss, Carried, error) {
			document, err := ConvertToPiSession(conversation, PiTargetOptions{
				SessionID: "target", CLIVersion: "test", Now: bindingAt(0)})
			return document.Data, document.Items, document.Losses, document.Carried, err
		},
		"omp": func(conversation Conversation) ([]byte, []TargetItem, []Loss, Carried, error) {
			document, err := ConvertToOMPSession(conversation, OMPTargetOptions{
				SessionID: "target", CLIVersion: "test", Now: bindingAt(0)})
			return document.Data, document.Items, document.Losses, document.Carried, err
		},
		"opencode": func(conversation Conversation) ([]byte, []TargetItem, []Loss, Carried, error) {
			document, err := ConvertToOpenCodeSession(conversation, OpenCodeTargetOptions{
				SessionID: "target", CLIVersion: "test", Now: bindingAt(0)})
			return document.Data, document.Items, document.Losses, document.Carried, err
		},
	}
	for documentName, document := range documents {
		passed := keepAllDocument(document)
		if passed.binding == nil {
			t.Fatalf("%s: the keep-all pass carries no binding", documentName)
		}
		if !reflect.DeepEqual(passed.Messages, document.Messages) ||
			!reflect.DeepEqual(passed.Source, document.Source) {
			t.Errorf("%s: the keep-all pass changed the document", documentName)
		}
		for routeName, convert := range converters {
			without, withoutItems, withoutLosses, withoutCarried, err := convert(document)
			if err != nil {
				t.Fatalf("%s/%s: converting the read document: %v", routeName, documentName, err)
			}
			with, withItems, withLosses, withCarried, err := convert(passed)
			if err != nil {
				t.Fatalf("%s/%s: converting the carried document: %v", routeName, documentName, err)
			}
			if normalizedTargetBytes(without) != normalizedTargetBytes(with) {
				t.Errorf("%s/%s: the pass moved the written bytes", routeName, documentName)
			}
			if !reflect.DeepEqual(withoutItems, withItems) {
				t.Errorf("%s/%s: the pass moved the item lines:\n%+v\n%+v",
					routeName, documentName, withoutItems, withItems)
			}
			if !reflect.DeepEqual(withoutLosses, withLosses) {
				t.Errorf("%s/%s: the pass moved the loss rows", routeName, documentName)
			}
			if withoutCarried != withCarried {
				t.Errorf("%s/%s: the pass moved the carried counts", routeName, documentName)
			}
		}
	}
}

var (
	mintedUUID      = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	mintedHex32     = regexp.MustCompile(`[0-9a-f]{32}`)
	mintedHex8      = regexp.MustCompile(`\b[0-9a-f]{8}\b`)
	mintedHarnessID = regexp.MustCompile(`\b(ses|msg|prt)_[A-Za-z0-9]{8,}`)
)

// normalizedTargetBytes folds the identities a conversion mints for itself, so two conversions of one
// document can be compared byte for byte without the minted ids differing run to run.
func normalizedTargetBytes(data []byte) string {
	normalized := mintedUUID.ReplaceAllString(string(data), "<uuid>")
	normalized = mintedHex32.ReplaceAllString(normalized, "<hex32>")
	normalized = mintedHex8.ReplaceAllString(normalized, "<hex8>")
	return mintedHarnessID.ReplaceAllString(normalized, "<harness-id>")
}

// TestAReadCarriesTheMaterialisedBinding pins the materialisation point: both read paths hand on the
// document with the binding taken over it, so a conversion's consumers read the read's own answers
// instead of re-deriving them.
func TestAReadCarriesTheMaterialisedBinding(t *testing.T) {
	fromSource := readFixtureConversation(t, claudeFixtureRef)
	if fromSource.binding == nil {
		t.Fatalf("a source read carries no binding")
	}
	cfg := fixtureConfig(t)
	source := fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	_, archivePath := ingestFile(t, cfg, source)
	archive, err := OpenArchive(t.Context(), archivePath)
	if err != nil {
		t.Fatalf("opening the archive: %v", err)
	}
	defer archive.Close()
	fromArchive, err := archive.Read(t.Context(), claudeFixtureRef)
	if err != nil {
		t.Fatalf("reading the archived session: %v", err)
	}
	if fromArchive.binding == nil {
		t.Fatalf("an archive read carries no binding")
	}
	if fromArchive.Fidelity.ReadFrom != "archive" || fromSource.Fidelity.ReadFrom != "source" {
		t.Fatalf("the reads report %q and %q, want an archive read and a source read",
			fromArchive.Fidelity.ReadFrom, fromSource.Fidelity.ReadFrom)
	}
}

// countingSourceReads wraps a reader and counts the reads asked of it: the pair gate's promise is that a
// refused run never opens the source, and the reader itself is where that is observable -- a read a
// buggy run discarded would leave no trace in the run's error.
type countingSourceReads struct {
	inner SourceReads
	calls int
}

func (r *countingSourceReads) Read(ctx context.Context, ref Ref) (Conversation, error) {
	r.calls++
	if r.inner == nil {
		return Conversation{}, errors.New("the source must not be opened for a refused pair")
	}
	return r.inner.Read(ctx, ref)
}

// TestSelectionFlagsOnAnotherPairAreRefusedBeforeAnyRead pins the pair gate at the core: a selection
// request on a pair this build does not accept one on is refused by name -- the request never reaching
// the source, asserted as zero reader calls -- while a request that names nothing is refused before the
// pair gate is even asked.
func TestSelectionFlagsOnAnotherPairAreRefusedBeforeAnyRead(t *testing.T) {
	for _, testCase := range []struct {
		name string
		ref  Ref
		to   string
		opts ContinueOptions
		want error
	}{
		{
			name: "a non-reference source with the reference target",
			ref:  Ref{Provider: "pi", ID: "01a1c335-7098-71c2-a91b-b5295c0464f5"},
			to:   TargetCodex,
			opts: ContinueOptions{Selection: "0-2", SelectionSupplied: true},
			want: ErrSelectionUnsupportedPair,
		},
		{
			name: "the reference source with another target",
			ref:  Ref{Provider: "claude", ID: claudeFixtureRef.ID},
			to:   TargetPi,
			opts: ContinueOptions{Selection: "0-2", SelectionSupplied: true},
			want: ErrSelectionUnsupportedPair,
		},
		{
			name: "the strict arm on another pair",
			ref:  Ref{Provider: "claude", ID: claudeFixtureRef.ID},
			to:   TargetPi,
			opts: ContinueOptions{Selection: "0-2", SelectionSupplied: true, StrictSelection: true,
				StrictSelectionSupplied: true},
			want: ErrSelectionUnsupportedPair,
		},
		{
			name: "a supplied specification that names nothing",
			ref:  Ref{Provider: "claude", ID: claudeFixtureRef.ID},
			to:   TargetCodex,
			opts: ContinueOptions{Selection: "", SelectionSupplied: true},
			want: ErrBadSelection,
		},
		{
			name: "the strict arm alone, spelled false",
			ref:  Ref{Provider: "claude", ID: claudeFixtureRef.ID},
			to:   TargetCodex,
			opts: ContinueOptions{StrictSelection: false, StrictSelectionSupplied: true},
			want: ErrBadSelection,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			reader := &countingSourceReads{}
			opts := testCase.opts
			opts.Ref, opts.Target, opts.Reader = testCase.ref, testCase.to, reader
			_, err := Continue(t.Context(), opts)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("error = %v, want %v", err, testCase.want)
			}
			if reader.calls != 0 {
				t.Errorf("the refused run read the source %d time(s): the refusal must be answered "+
					"before the source is opened", reader.calls)
			}
		})
	}
}

// TestSelectionRequestedOnTheReferencePairRunsTheKeepAllPass pins the gate's other arm: the reference
// pair accepts the request -- with and without the strict arm, which is refused without a selection on
// every other pair -- the read happens (once), the conversion runs, and the report states what the pass
// did: every record carried, nothing excluded, with the boundary claiming no record offsets for a reader
// whose provider declarations this build cannot ask.
func TestSelectionRequestedOnTheReferencePairRunsTheKeepAllPass(t *testing.T) {
	cfg := fixtureConfig(t)
	run := func(opts ContinueOptions) (ContinueResult, *countingSourceReads, error) {
		reader := &countingSourceReads{inner: NewSourceReader(cfg)}
		opts.Ref, opts.Target, opts.Config, opts.Reader = claudeFixtureRef, TargetCodex, cfg, reader
		opts.TargetHome, opts.TargetBinary = t.TempDir(), "ccc-no-such-target-harness"
		opts.DryRun, opts.Now = true, bindingAt(0)
		result, err := Continue(t.Context(), opts)
		return result, reader, err
	}
	plain, _, err := run(ContinueOptions{})
	if err != nil {
		t.Fatalf("continuing without a selection: %v", err)
	}
	if warningsContain(plain.Warnings, "keep-all pass") {
		t.Errorf("a run without a selection states the keep-all pass: %q", plain.Warnings)
	}
	for _, testCase := range []struct {
		name  string
		flags ContinueOptions
	}{
		{
			name:  "the request alone",
			flags: ContinueOptions{Selection: "0-2", SelectionSupplied: true},
		},
		{
			name: "the request with the strict arm",
			flags: ContinueOptions{Selection: "0-2", SelectionSupplied: true,
				StrictSelection: true, StrictSelectionSupplied: true},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			result, reader, err := run(testCase.flags)
			if err != nil {
				t.Fatalf("continuing the reference pair with a selection: %v", err)
			}
			if reader.calls != 1 {
				t.Errorf("the run read the source %d time(s), want exactly one", reader.calls)
			}
			if result.Conversion.State != ConversionStateConverted {
				t.Errorf("conversion state = %q, want %q", result.Conversion.State, ConversionStateConverted)
			}
			if !warningsContain(result.Warnings, "keep-all pass") ||
				!warningsContain(result.Warnings, `"0-2"`) {
				t.Errorf("the report does not state the keep-all pass and the specification: %q", result.Warnings)
			}
			if plain.Conversion.Carried != result.Conversion.Carried {
				t.Errorf("the kept-all conversion carried %+v while the unflagged one carried %+v",
					result.Conversion.Carried, plain.Conversion.Carried)
			}
			if result.Source == nil || result.Source.Boundary == nil {
				t.Fatalf("the report carries no source boundary")
			}
			if result.Source.Boundary.RecordOffsets != SourceBoundaryRecordsNotClaimed ||
				result.Source.Boundary.RecordOffsetsDetail != recordOffsetsNotDeclared {
				t.Errorf("boundary record offsets = %q (%s), want %q (%s) for a reader whose provider "+
					"declarations this build cannot ask",
					result.Source.Boundary.RecordOffsets, result.Source.Boundary.RecordOffsetsDetail,
					SourceBoundaryRecordsNotClaimed, recordOffsetsNotDeclared)
			}
		})
	}
}

// TestAnOpaqueReaderWithoutAConfigCompletesItFromDisk pins the conservative arm of resolveContinueConfig:
// a reader that is not this build's own *SourceReader cannot answer the configuration it was built with,
// so the run's configuration is loaded from disk instead of the caller's zero value being read as one.
func TestAnOpaqueReaderWithoutAConfigCompletesItFromDisk(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "agentsview")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGENTSVIEW_DATA_DIR", dataDir)
	reader := &countingSourceReads{}
	cfg, got, err := resolveContinueConfig(ContinueOptions{Reader: reader})
	if err != nil {
		t.Fatalf("resolving the configuration for an opaque reader with no Config: %v", err)
	}
	if got != SourceReads(reader) {
		t.Errorf("the reader = %T, want the caller's own reader kept", got)
	}
	if cfg.DataDir != dataDir {
		t.Errorf("DataDir = %q, want the loaded configuration's %q", cfg.DataDir, dataDir)
	}
}

func warningsContain(warnings []string, substring string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, substring) {
			return true
		}
	}
	return false
}
