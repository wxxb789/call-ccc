package ccc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// openCodeSelectedConversation is the characterized Claude Code transcript's own shape, which is the read
// the closure is established over: the seam's facts exist for that read alone.
func openCodeSelectedConversation(messages ...Message) Conversation {
	for index := range messages {
		messages[index].Ordinal = index
	}
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "source-session", Cwd: "/work/project"},
		Messages: messages,
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
}

func selectedOpenCodeSession(
	t *testing.T, conversation Conversation, spec string,
) (closedSelection, SelectionReport, OpenCodeSession) {
	t.Helper()
	selection, report, err := selectFrom(conversation, spec, false)
	if err != nil {
		t.Fatalf("selecting %q: %v", spec, err)
	}
	session, err := ConvertSelectedToOpenCodeSession(selection, openCodeTargetTestOptions())
	if err != nil {
		t.Fatalf("lowering %q: %v", spec, err)
	}
	return selection, report, session
}

func openCodeSelectedDocument(t *testing.T, session OpenCodeSession) openCodeDocument {
	t.Helper()
	var document openCodeDocument
	if err := json.Unmarshal(session.Data, &document); err != nil {
		t.Fatalf("the document does not parse: %v\n%s", err, session.Data)
	}
	return document
}

func openCodeSelectedToolParts(t *testing.T, session OpenCodeSession) []openCodePart {
	t.Helper()
	var parts []openCodePart
	for _, message := range openCodeSelectedDocument(t, session).Messages {
		for _, part := range message.Content {
			if part.Type == openCodePartTool {
				parts = append(parts, part)
			}
		}
	}
	return parts
}

// TestOpenCodeSelectedConversionCarriesTheClosedRecordsIntoTheImportDocument is D1/D2 on this route,
// including the importer's own required members and the installed store's plan check.
func TestOpenCodeSelectedConversionCarriesTheClosedRecordsIntoTheImportDocument(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	selection, report, session := selectedOpenCodeSession(t, conversation, "0-1,4-7")
	if report.Included.Count != 6 {
		t.Errorf("included = %+v, want the six records the spec names", report.Included)
	}
	if len(selection.units) != 0 {
		t.Errorf("the selection closed %d unit(s), want none: the fixture's call's result records no outcome "+
			"word, and the selection leaves both behind", len(selection.units))
	}
	if len(session.Dispositions) != len(conversation.Messages) {
		t.Fatalf("%d disposition row(s) for %d source record(s): the table does not account for every record",
			len(session.Dispositions), len(conversation.Messages))
	}
	for position, row := range session.Dispositions {
		if row.Position != position || row.Ordinal != conversation.Messages[position].Ordinal {
			t.Errorf("row %d = position %d/ordinal %d, want the read's own %d/%d", position,
				row.Position, row.Ordinal, position, conversation.Messages[position].Ordinal)
		}
		if position == 0 || position == 1 || position >= 4 {
			if row.Planned != "emit" || row.Disposition != "emitted" || row.Items == 0 {
				t.Errorf("row %d = %+v, want an emitted planned record with at least one item", position, row)
			}
		} else if row.Planned != "omit" || row.Disposition != "omitted" || row.Items != 0 {
			t.Errorf("row %d = %+v, want an omitted planned record with no item", position, row)
		}
	}

	for _, excluded := range []string{"const MaxAttempts = 4", "Read: /home/user/code/example-api"} {
		if bytes.Contains(session.Data, []byte(excluded)) {
			t.Errorf("the document holds the excluded record's text %q", excluded)
		}
	}
	for _, kept := range []string{
		dialogueOf(conversation.Messages[0]).Text,
		dialogueOf(conversation.Messages[1]).Text,
		dialogueOf(conversation.Messages[4]).Text,
		dialogueOf(conversation.Messages[6]).Text,
		dialogueOf(conversation.Messages[7]).Text,
		"Summary: the retry policy caps attempts",
	} {
		if kept != "" && !bytes.Contains(session.Data, []byte(kept)) {
			t.Errorf("the document does not hold the selected evidence %q", kept)
		}
	}
	if session.Carried.ToolCalls != 0 || session.Carried.ToolResults != 0 || session.Carried.Messages != 6 {
		t.Errorf("carried = %+v, want the six dialogue/boundary messages and no tool pair", session.Carried)
	}
	document := openCodeSelectedDocument(t, session)
	for index, message := range document.Messages {
		if message.Type != openCodeMessageAssistant {
			continue
		}
		if message.Time.Completed == 0 {
			t.Errorf("assistant message %d carries no time.completed: %+v", index, message.Time)
		}
		if message.Time.Completed != message.Time.Created {
			t.Errorf("assistant message %d = created %d/completed %d, want the recorded instant on both",
				index, message.Time.Created, message.Time.Completed)
		}
		if message.Model == nil || strings.TrimSpace(message.Agent) == "" {
			t.Errorf("assistant message %d carries no agent/model member: %+v", index, message)
		}
	}

	home := filepath.Join(t.TempDir(), openCodeDataDirName)
	writeOpenCodeTestStore(t, openCodeDataDir(home), session)
	verify, err := VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), session,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the selected session back: %v", err)
	}
	if verify.State != VerificationStateVerified {
		t.Fatalf("the installed selected session did not verify: %+v", verify)
	}
	if verify.Selection == nil {
		t.Fatalf("the selected session's verification carries no plan check: %+v", verify)
	}
	if verify.Selection.Records != len(session.Dispositions) ||
		verify.Selection.Emitted != verify.Selection.PlannedEmit ||
		verify.Selection.Omitted != verify.Selection.PlannedOmit ||
		len(verify.Selection.Mismatched) != 0 {
		t.Errorf("the plan check = %+v, want every planned row matched by the artifact", verify.Selection)
	}
}

// TestOpenCodeSelectedConversionWritesOnlyTheClosureResults pins the plan's omit half on this route.
func TestOpenCodeSelectedConversionWritesOnlyTheClosureResults(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "I will read it.", DialogueProjected: true,
			ToolCalls:   []ToolCall{openCodeTestCall("toolu_1", "Read", `{"file_path":"a"}`)},
			ToolResults: []ToolResult{openCodeTestResult("toolu_orphan", "completed", "an unlinked output")}},
	)
	_, report, session := selectedOpenCodeSession(t, conversation, "0")
	if report.UnpairedToolResults.Count != 1 {
		t.Errorf("unpaired_tool_results = %+v, want the one result the read links to no call",
			report.UnpairedToolResults)
	}
	if bytes.Contains(session.Data, []byte("an unlinked output")) {
		t.Errorf("the document holds the unpaired result's text:\n%s", session.Data)
	}
	if parts := openCodeSelectedToolParts(t, session); len(parts) != 0 {
		t.Errorf("the document holds %d tool part(s), want none: the call has no recorded outcome", len(parts))
	}
	openCodeRequireLoss(t, session, "unpaired_tool_calls", 1)
	if items := session.Items; len(items) != 1 || items[0].Kind != ItemAssistant {
		t.Errorf("the writer recorded %d item(s) (%+v), want the record's dialogue alone", len(items), items)
	}
}

// TestOpenCodeSelectedConversionRefusesARecordWithNoPlanCheckedEvidence pins D1: a delivered record with
// no truthful message refuses the whole selection, and an all-empty selection refuses rather than install
// an empty session.
func TestOpenCodeSelectedConversionRefusesARecordWithNoPlanCheckedEvidence(t *testing.T) {
	callOnly := openCodeSelectedConversation(
		Message{Role: "assistant", ToolCalls: []ToolCall{openCodeTestCall("toolu_1", "Read", `{"file_path":"a"}`)}},
	)
	selection, _, err := selectFrom(callOnly, "0", false)
	if err != nil {
		t.Fatalf("selecting the call-only record: %v", err)
	}
	if _, err := ConvertSelectedToOpenCodeSession(selection, openCodeTargetTestOptions()); !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("lowering a call-only record = %v, want ErrUnrepresentableSelection: the target has no "+
			"state for a call with no outcome and the record places nothing else", err)
	}
	if err := convertSelectedForTest(callOnly, "0"); err == nil || !strings.Contains(err.Error(), "OpenCode") {
		t.Errorf("the refusal %v does not name the route", err)
	}

	empty := openCodeSelectedConversation(Message{Role: "user"})
	selection, report, err := selectFrom(empty, "0", false)
	if err != nil {
		t.Fatalf("selecting the empty record: %v", err)
	}
	if report.Excluded.Count != 1 {
		t.Fatalf("excluded = %+v, want the record the plan omits", report.Excluded)
	}
	if _, err := ConvertSelectedToOpenCodeSession(selection, openCodeTargetTestOptions()); !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("lowering an all-empty selection = %v, want ErrUnrepresentableSelection", err)
	}
}

// convertSelectedForTest runs the selection and lowering for a case that asserts on the returned error.
func convertSelectedForTest(conversation Conversation, spec string) error {
	selection, _, err := selectFrom(conversation, spec, false)
	if err != nil {
		return err
	}
	_, err = ConvertSelectedToOpenCodeSession(selection, openCodeTargetTestOptions())
	return err
}

// TestOpenCodeSelectedConversionRefusesASplitUnitOnACompactionBoundary pins both directions of the unit
// rule: a closed call/result pair cannot have one side on a boundary message and the other outside it.
func TestOpenCodeSelectedConversionRefusesASplitUnitOnACompactionBoundary(t *testing.T) {
	call := ToolCall{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}
	// The result states no outcome word: the split refusal is about the pair's two sides, and it must be
	// the one answered rather than a writability rule the boundary never asks for.
	result := ToolResult{ToolUseID: "toolu_1", ContentRaw: "the result"}
	for _, arm := range []struct {
		name     string
		messages []Message
	}{
		{
			name: "call-on-the-boundary",
			messages: []Message{
				{Role: "assistant", IsCompactBoundary: true, Content: "summary", ToolCalls: []ToolCall{call}},
				{Role: "user", ToolResults: []ToolResult{result}},
			},
		},
		{
			name: "result-on-the-boundary",
			messages: []Message{
				{Role: "assistant", Dialogue: "the call", DialogueProjected: true, ToolCalls: []ToolCall{call}},
				{Role: "assistant", IsCompactBoundary: true, Content: "summary", ToolResults: []ToolResult{result}},
			},
		},
	} {
		t.Run(arm.name, func(t *testing.T) {
			conversation := openCodeSelectedConversation(arm.messages...)
			err := convertSelectedForTest(conversation, "0-1")
			if !errors.Is(err, ErrUnrepresentableSelection) {
				t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
			}
			if !strings.Contains(err.Error(), "compaction") || !strings.Contains(err.Error(), "OpenCode") {
				t.Errorf("the refusal %q does not name the boundary and the route", err)
			}
			if !strings.Contains(err.Error(), "call ordinal 0") ||
				!strings.Contains(err.Error(), "result ordinal 1") {
				t.Errorf("the refusal %q does not name both occurrences of the pair", err)
			}
		})
	}
}

// TestOpenCodeSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree pins D2's read-back check: the plan
// the writer reports is checked against the installed store, so a mutated row or a misplaced item turns it
// red while the matching artifact verifies.
func TestOpenCodeSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	_, _, session := selectedOpenCodeSession(t, conversation, "0-1,4-7")
	home := filepath.Join(t.TempDir(), openCodeDataDirName)
	writeOpenCodeTestStore(t, openCodeDataDir(home), session)
	verify, err := VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), session,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the matching session back: %v", err)
	}
	if verify.State != VerificationStateVerified || verify.Selection == nil {
		t.Fatalf("the matching session did not verify: %+v", verify)
	}

	mutated := session
	mutated.Items = append([]TargetItem(nil), session.Items...)
	mutated.Items[0].SourcePosition = len(session.Dispositions) - 1
	verify, err = VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), mutated,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the mutated item back: %v", err)
	}
	if verify.State != VerificationStateNotVerified || verify.Selection == nil || len(verify.Selection.Mismatched) == 0 {
		t.Errorf("structure = %+v, want the plan check red with the mismatched position named", verify)
	}

	rows := append([]SelectionDisposition(nil), session.Dispositions...)
	rows[0].Items++
	mutated = session
	mutated.Dispositions = rows
	verify, err = VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), mutated,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the mutated row back: %v", err)
	}
	if verify.State != VerificationStateNotVerified || verify.Selection == nil || len(verify.Selection.Mismatched) == 0 {
		t.Errorf("structure = %+v, want the mutated disposition row red", verify)
	}
}

// TestOpenCodeSelectedConversionCarriesTheCounterpartOfASplitPair pins D3 on this route: the result's
// occurrence is carried into the call's tool part, and the result's own record row accounts for the item
// at the position the result was read on.
func TestOpenCodeSelectedConversionCarriesTheCounterpartOfASplitPair(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
			ToolCalls: []ToolCall{openCodeTestCall("toolu_1", "Read", `{"file_path":"a"}`)}},
		Message{Role: "user", ToolResults: []ToolResult{openCodeTestResult("toolu_1", "completed", "the result")}},
	)
	selection, report, session := selectedOpenCodeSession(t, conversation, "0")
	if report.NecessitiesAdded.Count != 1 ||
		report.NecessitiesAdded.Added[0].Ordinal != 1 || report.NecessitiesAdded.Added[0].PulledBy != 0 {
		t.Fatalf("necessities = %+v, want the result the call's record pulled in", report.NecessitiesAdded)
	}
	if len(selection.records) != 2 {
		t.Errorf("the selection carried %d record(s), want the named call and its counterpart", len(selection.records))
	}
	if !bytes.Contains(session.Data, []byte("the result")) {
		t.Errorf("the document does not hold the counterpart result:\n%s", session.Data)
	}
	parts := openCodeSelectedToolParts(t, session)
	if len(parts) != 1 || parts[0].State == nil || parts[0].State.Status != openCodeToolCompleted {
		t.Fatalf("tool parts = %+v, want the one completed part carrying the counterpart", parts)
	}
	found := false
	for _, item := range session.Items {
		if item.Kind == ItemToolResult && item.CallID == "toolu_1" && item.SourcePosition == 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("the result item is not attributed to the record it was read on: %+v", session.Items)
	}
	if rows := session.Dispositions; rows[1].Disposition != "emitted" || rows[1].Items != 1 {
		t.Errorf("the counterpart's row = %+v, want the result's own item accounted at its record", rows[1])
	}
	if _, _, err := selectFrom(conversation, "0", true); !errors.Is(err, ErrStrictSelection) {
		t.Errorf("the strict arm = %v, want the split pair refused by name", err)
	}
}

// TestOpenCodeSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome is D6(a)(b)(c):
// the harness's one outcome slot cannot hold a progress event. With the carried plan the closed unit
// refuses the whole selection; without the seam the same reduced document's writer leaves the call out
// and never publishes the progress text as the call's outcome.
func TestOpenCodeSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "spawning", DialogueProjected: true,
			ToolCalls: []ToolCall{openCodeTestCall("call_spawn", "spawn_agent", `{"agent_type":"awaiter"}`)}},
		Message{Role: "user", ToolResults: []ToolResult{
			openCodeTestResult("call_spawn", "running", "Still working"),
		}},
	)
	selection, _, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the call's record: %v", err)
	}
	_, err = ConvertSelectedToOpenCodeSession(selection, openCodeTargetTestOptions())
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("lowering the progress unit = %v, want ErrUnrepresentableSelection: the importer accepts "+
			"no running tool state", err)
	}
	if !strings.Contains(err.Error(), "progress event") || !strings.Contains(err.Error(), "nonterminal_tool_events") {
		t.Errorf("the refusal %q does not name the progress event and the writer's own category", err)
	}

	unflagged, err := ConvertToOpenCodeSession(conversation, openCodeTargetTestOptions())
	if err != nil {
		t.Fatalf("the unflagged writer over the same document: %v", err)
	}
	if bytes.Contains(unflagged.Data, []byte("Still working")) {
		t.Errorf("the unflagged document published the progress text as the call's outcome:\n%s", unflagged.Data)
	}
	if parts := openCodeSelectedToolParts(t, unflagged); len(parts) != 0 {
		t.Errorf("the unflagged document holds %d tool part(s) for a call with no outcome", len(parts))
	}
	openCodeRequireLoss(t, unflagged, "nonterminal_tool_events", 1)
	openCodeRequireLoss(t, unflagged, "unpaired_tool_calls", 1)
}

// TestOpenCodeSelectedConversionNeverPublishesAnUnknownOutcomeWordAsCompleted pins the other half of the
// slot rule: a recorded status word with a third meaning has no truthful state here, so the closed unit
// refuses instead of writing the call under `completed` or `error`.
func TestOpenCodeSelectedConversionNeverPublishesAnUnknownOutcomeWordAsCompleted(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "run it", DialogueProjected: true,
			ToolCalls: []ToolCall{openCodeTestCall("call_cancel", "Bash", `{"command":"sleep 5"}`)}},
		Message{Role: "user", ToolResults: []ToolResult{
			openCodeTestResult("call_cancel", "cancelled", "cancelled by the user"),
		}},
	)
	selection, _, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the call's record: %v", err)
	}
	_, err = ConvertSelectedToOpenCodeSession(selection, openCodeTargetTestOptions())
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("lowering the cancelled unit = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "no state this importer may state") || !strings.Contains(err.Error(), "tool_result_statuses") {
		t.Errorf("the refusal %q does not name the unstatable word and the writer's own category", err)
	}

	unflagged, err := ConvertToOpenCodeSession(conversation, openCodeTargetTestOptions())
	if err != nil {
		t.Fatalf("the unflagged writer over the same document: %v", err)
	}
	for _, part := range openCodeSelectedToolParts(t, unflagged) {
		if part.State != nil && (part.State.Status == openCodeToolCompleted || part.State.Status == openCodeToolError) {
			t.Errorf("the unflagged writer published the cancelled call as %q", part.State.Status)
		}
	}
	openCodeRequireLoss(t, unflagged, "tool_result_statuses", 1)
}

// TestOpenCodeSelectedConversionRefusesAUnitWithNoRecordedOutcome pins the seam's no-invention rule: the
// read holds no status word for the result, so the selected writer refuses the closed unit rather than
// publishing the call as completed; the unflagged writer over the same record defaults to completed, which
// is the answer this refusal exists to keep out of a selected conversion.
func TestOpenCodeSelectedConversionRefusesAUnitWithNoRecordedOutcome(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "run it", DialogueProjected: true,
			ToolCalls: []ToolCall{openCodeTestCall("call_unstated", "Bash", `{"command":"true"}`)}},
		Message{Role: "user", ToolResults: []ToolResult{
			openCodeTestResult("call_unstated", "", "the output"),
		}},
	)
	// Whichever occurrence the specification names, the closure obliges the pair and the refusal names
	// both occurrences.
	for _, arm := range []struct{ name, spec string }{{"call named", "0"}, {"result named", "1"}} {
		t.Run(arm.name, func(t *testing.T) {
			err := convertSelectedForTest(conversation, arm.spec)
			if !errors.Is(err, ErrUnrepresentableSelection) {
				t.Fatalf("lowering the unstated unit = %v, want ErrUnrepresentableSelection", err)
			}
			if !strings.Contains(err.Error(), "no recorded status word") {
				t.Errorf("the refusal %q does not name the missing outcome word", err)
			}
			if !strings.Contains(err.Error(), "ordinal 0") || !strings.Contains(err.Error(), "ordinal 1") {
				t.Errorf("the refusal %q does not name both occurrences of the unit", err)
			}
		})
	}

	unflagged, err := ConvertToOpenCodeSession(conversation, openCodeTargetTestOptions())
	if err != nil {
		t.Fatalf("the unflagged writer over the same document: %v", err)
	}
	parts := openCodeSelectedToolParts(t, unflagged)
	if len(parts) != 1 || parts[0].State == nil || parts[0].State.Status != openCodeToolCompleted {
		t.Errorf("tool parts = %+v, want the unflagged writer's default completed state", parts)
	}
}

// TestOpenCodeSelectedConversionRefusesTwoResultsForOneCall pins the single-outcome-slot rule on the plan
// side: two results the read links to one call cannot both be written, so the selection refuses by name
// instead of silently choosing one.
func TestOpenCodeSelectedConversionRefusesTwoResultsForOneCall(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "run it", DialogueProjected: true,
			ToolCalls: []ToolCall{openCodeTestCall("call_twice", "Bash", `{"command":"true"}`)}},
		Message{Role: "user", ToolResults: []ToolResult{
			openCodeTestResult("call_twice", "completed", "the first outcome"),
			openCodeTestResult("call_twice", "completed", "the second outcome"),
		}},
	)
	err := convertSelectedForTest(conversation, "0")
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("lowering two results for one call = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "more than one result") || !strings.Contains(err.Error(), "repeated_tool_results") {
		t.Errorf("the refusal %q does not name the repeated result and the writer's own category", err)
	}
}

// TestOpenCodeSelectedRoundTripReadsThePartsOutcomeWord pins the read-back status comparison: a store whose
// part states the other outcome fails verification even when its text is unchanged.
func TestOpenCodeSelectedRoundTripReadsThePartsOutcomeWord(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
			ToolCalls: []ToolCall{openCodeTestCall("toolu_1", "Read", `{"file_path":"a"}`)}},
		Message{Role: "user", ToolResults: []ToolResult{openCodeTestResult("toolu_1", "completed", "the result")}},
	)
	_, _, session := selectedOpenCodeSession(t, conversation, "0")
	home := filepath.Join(t.TempDir(), openCodeDataDirName)
	writeOpenCodeTestStore(t, openCodeDataDir(home), session)
	verify, err := VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), session,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the matching session back: %v", err)
	}
	if verify.State != VerificationStateVerified {
		t.Fatalf("the matching session did not verify: %+v", verify)
	}

	database, err := sql.Open("sqlite3", openCodeStorePath(home))
	if err != nil {
		t.Fatalf("opening the store: %v", err)
	}
	defer database.Close()
	id, message := openCodeStoreMessage(t, database, openCodeMessageAssistant)
	changed := false
	for index := range message.Content {
		part := &message.Content[index]
		if part.Type != openCodePartTool || part.ID != "toolu_1" || part.State == nil {
			continue
		}
		part.State.Status = openCodeToolError
		part.State.Content = nil
		part.State.Error = &openCodeToolFail{Type: openCodeToolErrorType, Message: "the result"}
		changed = true
	}
	if !changed {
		t.Fatal("the store holds no part for the call this case is about")
	}
	writeOpenCodeStoreMessage(t, database, id, message)
	verify, err = VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), session,
		fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the edited session back: %v", err)
	}
	if verify.State != VerificationStateNotVerified {
		t.Errorf("structure = %+v, want the changed outcome word to fail the read-back", verify)
	}
	if !strings.Contains(verify.Detail, `outcome "completed"`) ||
		!strings.Contains(verify.Detail, `outcome "errored"`) {
		t.Errorf("the detail %q does not name the outcome words that differed beside the text's digest",
			verify.Detail)
	}
}

// TestOpenCodeSelectedConversionDoesNotReadAUserTraceAsDialogue pins the item check's role rule: a user
// record's trace is not written (non_assistant_reasoning), so the dialogue the item is checked against is
// the record's text alone.
func TestOpenCodeSelectedConversionDoesNotReadAUserTraceAsDialogue(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "user", Dialogue: "a user turn", DialogueProjected: true, Thinking: "a user trace"},
	)
	_, _, session := selectedOpenCodeSession(t, conversation, "0")
	openCodeRequireLoss(t, session, "non_assistant_reasoning", 1)
	if len(session.Items) != 1 || session.Items[0].Kind != ItemUser || session.Items[0].Text != "a user turn" {
		t.Errorf("items = %+v, want the user's text alone", session.Items)
	}
}

// TestOpenCodeSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor pins D6(d): the
// boundary message cannot hold a call, so a selected conversion counts what it accounts for by its own
// category and repeats the category in the record's disposition row; the unflagged writer over the same
// document reports no such category.
func TestOpenCodeSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor(t *testing.T) {
	// Both a stated outcome and a result that states none: the boundary writes no tool part, so no part's
	// state has to be truthful and the unit is counted either way.
	for _, arm := range []struct {
		name   string
		status string
	}{{name: "stated", status: "completed"}, {name: "unstated", status: ""}} {
		t.Run(arm.name, func(t *testing.T) {
			conversation := openCodeSelectedConversation(
				Message{Role: "assistant", IsCompactBoundary: true, Content: "summary",
					ToolCalls:   []ToolCall{openCodeTestCall("call_b", "Read", `{"file_path":"a"}`)},
					ToolResults: []ToolResult{openCodeTestResult("call_b", arm.status, "the result")}},
			)
			_, _, session := selectedOpenCodeSession(t, conversation, "0")
			openCodeRequireLoss(t, session, "compaction_record_tool_evidence", 2)
			if parts := openCodeSelectedToolParts(t, session); len(parts) != 0 {
				t.Errorf("the boundary message holds %d tool part(s), want none", len(parts))
			}
			if row := session.Dispositions[0]; row.Disposition != "emitted" || row.Items != 1 ||
				!containsString(row.Lost, "compaction_record_tool_evidence") {
				t.Errorf("row = %+v, want the boundary's own item and the category it accounts for", row)
			}
			document := openCodeSelectedDocument(t, session)
			if len(document.Messages) != 1 || document.Messages[0].Type != openCodeMessageCompaction {
				t.Errorf("document messages = %+v, want the one compaction message", document.Messages)
			}
			unflagged, err := ConvertToOpenCodeSession(conversation, openCodeTargetTestOptions())
			if err != nil {
				t.Fatalf("the unflagged writer over the same document: %v", err)
			}
			if count, reported := openCodeLossCount(unflagged, "compaction_record_tool_evidence"); reported || count != 0 {
				t.Errorf("the unflagged report names compaction_record_tool_evidence (%d, reported %t): "+
					"the category is a selected conversion's own accounting", count, reported)
			}
		})
	}
}

// TestOpenCodeSelectedConversionStatesTimeCompletedOnEveryAssistantMessage pins the importer's own
// required member on the selected path: every assistant message, a source answer's and the writer's
// synthesized carried-call message alike, states `time.completed`.
func TestOpenCodeSelectedConversionStatesTimeCompletedOnEveryAssistantMessage(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conversation := openCodeSelectedConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true, Timestamp: at},
		Message{Role: "assistant", Dialogue: "an answer", DialogueProjected: true, Timestamp: at.Add(time.Second)},
		Message{Role: "system", Timestamp: at.Add(2 * time.Second),
			ToolCalls:   []ToolCall{openCodeTestCall("call_s", "Read", `{"file_path":"a"}`)},
			ToolResults: []ToolResult{openCodeTestResult("call_s", "completed", "read")}},
		Message{Role: "assistant", Dialogue: "reasoning only", Thinking: "a trace", Timestamp: at.Add(3 * time.Second)},
	)
	_, _, session := selectedOpenCodeSession(t, conversation, "0-3")
	document := openCodeSelectedDocument(t, session)
	assistants := 0
	for index, message := range document.Messages {
		if message.Type != openCodeMessageAssistant {
			continue
		}
		assistants++
		if message.Time.Completed == 0 || message.Time.Completed != message.Time.Created {
			t.Errorf("assistant message %d = created %d/completed %d, want the recorded instant on both",
				index, message.Time.Created, message.Time.Completed)
		}
	}
	if assistants != 3 {
		t.Errorf("%d assistant message(s), want the source answer, the synthesized tool message and the "+
			"reasoning-only record", assistants)
	}
	rows := session.Dispositions
	if rows[2].Disposition != "emitted" || rows[2].Items == 0 {
		t.Errorf("the system record's carried tool evidence row = %+v, want the synthesized message counted",
			rows[2])
	}
}

// TestOpenCodeSelectedMembershipRefusalTakesTheSeamNotTheLineWalk pins D6(f): a record the read
// established off the source's line has no place in this flat conversation, so the seam's own answer
// refuses the whole selection rather than activating the branch.
func TestOpenCodeSelectedMembershipRefusalTakesTheSeamNotTheLineWalk(t *testing.T) {
	refusal := stubOffLineBinding{identity: "b2"}
	handle := refusal.recordHandles()[0]
	if err := openCodeSelectedMembershipRefusal(refusal, handle, 2, 2); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Errorf("a read establishing the record off its line = %v, want ErrUnrepresentableLeaf", err)
	}
	if err := openCodeSelectedMembershipRefusal(stubOnLineBinding{}, handle, 2, 2); err != nil {
		t.Errorf("a read establishing the record on its line = %v, want no refusal", err)
	}
	if err := openCodeSelectedMembershipRefusal(stubUnknownLineBinding{}, handle, 2, 2); err != nil {
		t.Errorf("a read stating no membership = %v, want no inference", err)
	}
}

// stubOnLineBinding and stubUnknownLineBinding answer the two other membership states the seam can hold.
type stubOnLineBinding struct{ stubOffLineBinding }

func (stubOnLineBinding) onSourceLine(recordHandle) (bool, bool) { return true, true }

type stubUnknownLineBinding struct{ stubOffLineBinding }

func (stubUnknownLineBinding) onSourceLine(recordHandle) (bool, bool) { return false, false }

// TestOpenCodeSelectedConversionKeepsTheRecordsOwnOrder pins the flat walk's order: the document's
// messages follow the read's own record order, and an omitted record writes nothing between its
// neighbours.
func TestOpenCodeSelectedConversionKeepsTheRecordsOwnOrder(t *testing.T) {
	conversation := openCodeSelectedConversation(
		Message{Role: "user", Dialogue: "first", DialogueProjected: true},
		Message{Role: "assistant", Dialogue: "off the selection", DialogueProjected: true},
		Message{Role: "user", Dialogue: "last", DialogueProjected: true},
	)
	_, _, session := selectedOpenCodeSession(t, conversation, "0,2")
	var spoken []string
	for _, message := range openCodeSelectedDocument(t, session).Messages {
		if message.Type == openCodeMessageUser {
			spoken = append(spoken, message.Text)
		}
	}
	if len(spoken) != 2 || spoken[0] != "first" || spoken[1] != "last" {
		t.Errorf("the document's user messages = %v, want the two selected records in the read's order", spoken)
	}
	if rows := session.Dispositions; rows[1].Planned != "omit" || rows[1].Disposition != "omitted" {
		t.Errorf("the omitted middle record's row = %+v", rows[1])
	}
}
