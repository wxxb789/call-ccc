package ccc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

// ompSelectedTargetOptions is the answer the OMP route's facts step gives on a home that resolves a model,
// pinned for the selected cases: the provider and model are the *target home's* own answers.
func ompSelectedTargetOptions() OMPTargetOptions {
	return OMPTargetOptions{
		CLIVersion:     "9.9.9",
		Now:            time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC),
		Provider:       "home-proxy",
		Model:          "home-model",
		ProviderDetail: "the harness resolved `home-proxy/home-model` for a new session of it",
	}
}

func selectedOMPSession(t *testing.T, conversation Conversation, spec string) (closedSelection, SelectionReport, PiSession) {
	t.Helper()
	selection, report, err := selectFrom(conversation, spec, false)
	if err != nil {
		t.Fatalf("selecting %q: %v", spec, err)
	}
	session, err := ConvertSelectedToOMPSession(selection, ompSelectedTargetOptions())
	if err != nil {
		t.Fatalf("lowering %q: %v", spec, err)
	}
	return selection, report, session
}

// ompSelectedAssistantRecords answers the assistant message entries of a selected artifact, and fails when
// any of them lacks the non-empty model and provider OMP's request builder reads.
func ompSelectedAssistantRecords(t *testing.T, data []byte) []ompEntry {
	t.Helper()
	var assistants []ompEntry
	for _, entry := range ompEntries(t, data) {
		if entry.Type != piEntryMessage || entry.Role != piRoleAssistant {
			continue
		}
		if strings.TrimSpace(entry.Model) == "" || strings.TrimSpace(entry.Provider) == "" {
			t.Fatalf("an assistant record carries no model/provider pair (model %q, provider %q): OMP's "+
				"request builder fails to build the next turn from one record without it:\n%s",
				entry.Model, entry.Provider, data)
		}
		assistants = append(assistants, entry)
	}
	return assistants
}

// TestOMPSelectedConversionCarriesTheClosedRecordsIntoOMPSOwnShape is D1/D2's ordinary arm on this route:
// OMP's own writer lowers the closure's records into the family's tree, its title slot and session model
// binding are the records OMP's format adds, the excluded record's text is absent, the per-record table
// accounts for every record the read surfaced, and the installed artifact verifies with the plan check.
func TestOMPSelectedConversionCarriesTheClosedRecordsIntoOMPSOwnShape(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	selection, report, session := selectedOMPSession(t, conversation, "0-3")
	if report.Included.Count != 4 {
		t.Errorf("included = %+v, want the four records the spec names", report.Included)
	}
	if len(selection.units) != 1 {
		t.Errorf("the selection closed %d unit(s), want the fixture's one call/result pair", len(selection.units))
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
		if position <= 3 {
			if row.Planned != "emit" || row.Disposition != "emitted" || row.Items == 0 {
				t.Errorf("row %d = %+v, want an emitted planned record with at least one item", position, row)
			}
		} else if row.Planned != "omit" || row.Disposition != "omitted" || row.Items != 0 {
			t.Errorf("row %d = %+v, want an omitted planned record with no item", position, row)
		}
	}

	excluded := dialogueOf(conversation.Messages[4]).Text
	if excluded == "" {
		t.Fatalf("the excluded record at 4 carries no dialogue text: %+v", conversation.Messages[4])
	}
	if bytes.Contains(session.Data, []byte(excluded)) {
		t.Errorf("the artifact holds the excluded record's text %q", excluded)
	}
	for _, kept := range []string{
		dialogueOf(conversation.Messages[0]).Text,
		dialogueOf(conversation.Messages[1]).Text,
		"const MaxAttempts = 4",
	} {
		if kept != "" && !bytes.Contains(session.Data, []byte(kept)) {
			t.Errorf("the artifact does not hold the selected evidence %q", kept)
		}
	}
	if session.Carried.ToolCalls != 1 || session.Carried.ToolResults != 1 {
		t.Errorf("carried = %+v, want the fixture's one call/result pair", session.Carried)
	}

	// OMP's own shape around the conversation: the 256-byte title slot, and a session-level model binding
	// the target answered -- the record OMP restores a session's model from.
	entries := ompEntries(t, session.Data)
	firstLine := string(session.Data)
	if index := strings.IndexByte(firstLine, '\n'); index >= 0 {
		firstLine = firstLine[:index+1]
	}
	if len(firstLine) != ompTitleSlotWidth || entries[0].Type != piEntryTitle {
		t.Errorf("the file opens with %d byte(s) of type %q, want OMP's own %d-byte title slot",
			len(firstLine), entries[0].Type, ompTitleSlotWidth)
	}
	provider, model, bound := ompSessionBinding(session.Data)
	if !bound || provider != "home-proxy" || model != "home-model" {
		t.Errorf("the session binding = %q/%q (bound %t), want the target home's own answer", provider, model, bound)
	}
	bindingID := ""
	for _, entry := range entries {
		if entry.Type == piEntryModelChange {
			bindingID = entry.ID
		}
	}
	if bindingID == "" || !ompWalkToRoot(t, entries)[bindingID] {
		t.Errorf("the model binding is off the walk the harness's loader makes from the file's last entry")
	}
	for _, assistant := range ompSelectedAssistantRecords(t, session.Data) {
		if assistant.Provider != "home-proxy" {
			t.Errorf("assistant record provider = %q, want the target home's own endpoint", assistant.Provider)
		}
	}

	home := t.TempDir()
	if _, _, err := InstallOMPSession(session, home); err != nil {
		t.Fatalf("installing the selected session: %v", err)
	}
	verify, err := VerifyOMPSessionStructure(context.Background(),
		filepath.Join(home, ompSessionsSubdir), session, fixtureConfig(t))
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

// TestOMPSelectedConversionWritesOnlyTheClosureResults pins the plan's omit half on this route: a result
// the read links to no call is counted by the selection and never written into a selected OMP session.
func TestOMPSelectedConversionWritesOnlyTheClosureResults(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "assistant", Dialogue: "I will read it.", DialogueProjected: true,
			ToolCalls:   []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}},
			ToolResults: []ToolResult{{ToolUseID: "toolu_orphan", ContentRaw: "an unlinked output"}}},
	)
	_, report, session := selectedOMPSession(t, conversation, "0")
	if report.UnpairedToolResults.Count != 1 {
		t.Errorf("unpaired_tool_results = %+v, want the one result the read links to no call", report.UnpairedToolResults)
	}
	if bytes.Contains(session.Data, []byte("an unlinked output")) {
		t.Errorf("the artifact holds the unpaired result's text:\n%s", session.Data)
	}
	if items := session.Items; len(items) != 2 {
		t.Errorf("the writer recorded %d item(s) (%+v), want the dialogue and the one call", len(items), items)
	}
	ompSelectedAssistantRecords(t, session.Data)
}

// TestOMPSelectedConversionCarriesTheCounterpartOfASplitPair pins D3 on this route: a specification that
// names the call's record and not its result's carries the result as a disclosed counterpart, while the
// same selection under the strict arm is refused by name before anything is written.
func TestOMPSelectedConversionCarriesTheCounterpartOfASplitPair(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Role: "user", ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the result"}}},
	)
	selection, report, session := selectedOMPSession(t, conversation, "0")
	if report.NecessitiesAdded.Count != 1 ||
		report.NecessitiesAdded.Added[0].Ordinal != 1 || report.NecessitiesAdded.Added[0].PulledBy != 0 {
		t.Fatalf("necessities = %+v, want the result the call's record pulled in", report.NecessitiesAdded)
	}
	if len(selection.records) != 2 {
		t.Errorf("the selection carried %d record(s), want the named call and its counterpart", len(selection.records))
	}
	if !bytes.Contains(session.Data, []byte("the result")) {
		t.Errorf("the artifact does not hold the counterpart result:\n%s", session.Data)
	}
	if session.Carried.ToolResults != 1 {
		t.Errorf("carried = %+v, want the counterpart result written", session.Carried)
	}
	if _, _, err := selectFrom(conversation, "0", true); !errors.Is(err, ErrStrictSelection) {
		t.Errorf("the strict arm = %v, want ErrStrictSelection before anything is written", err)
	}
}

// TestOMPSelectedConversionRefusesARecordWithNoPlanCheckedEvidence pins the D1 refusal on this route: a
// delivered record whose lowering places no plan-checked evidence refuses the whole selection by name --
// OMP's own name in the refusal -- and an all-empty selection refuses rather than install an empty OMP
// session with a title slot and a binding around nothing.
func TestOMPSelectedConversionRefusesARecordWithNoPlanCheckedEvidence(t *testing.T) {
	tooling := readFixtureConversation(t, claudeToolingFixtureRef)
	ordinal := -1
	for _, message := range tooling.Messages {
		if message.IsSidechain {
			ordinal = message.Ordinal
			break
		}
	}
	if ordinal < 0 {
		t.Fatalf("the fixture holds no sidechain record")
	}
	selection, _, err := selectFrom(tooling, fmt.Sprintf("%d", ordinal), false)
	if err != nil {
		t.Fatalf("selecting the record: %v", err)
	}
	_, err = ConvertSelectedToOMPSession(selection, ompSelectedTargetOptions())
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	for _, want := range []string{"OMP", "sidechain_messages", fmt.Sprintf("ordinal %d", ordinal)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not name %q", err, want)
		}
	}

	conversation := craftedPiConversation(Message{Role: "user"})
	selection, report, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the empty record: %v", err)
	}
	if len(selection.records) != 0 || report.Included.Count != 0 {
		t.Fatalf("the selection carried records: product %+v, report %+v", selection.records, report)
	}
	_, err = ConvertSelectedToOMPSession(selection, ompSelectedTargetOptions())
	if !errors.Is(err, ErrUnrepresentableSelection) || !strings.Contains(err.Error(), "empty session") {
		t.Fatalf("error = %v, want the empty-session refusal", err)
	}
	if !strings.Contains(err.Error(), "OMP record") {
		t.Errorf("the empty-session refusal %q does not name the route", err)
	}
}

// TestOMPSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome is D6's first negative
// case on this route. The selected record keeps a call whose archive-derived ResultContent holds a progress
// event, while the record the read held that event on is omitted. With the carried plan the summary is not
// written (the call stays outstanding, counted by the selection); the second arm lowers the same *reduced*
// document through the unflagged writer, which has no seam to read and publishes the summary as the call's
// completion. Every assistant record the selected artifact holds still states the target's own provider.
func TestOMPSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome(t *testing.T) {
	progress := "still running: the read has not returned"
	callRecord := Message{
		Role: "assistant", Dialogue: "reading the file", DialogueProjected: true,
		Model: "claude-sonnet-4-5",
		ToolCalls: []ToolCall{{ToolUseID: "toolu_progress", Name: "Read", InputJSON: `{"file_path":"a"}`,
			ResultContent: progress, ResultContentSize: len(progress)}},
	}
	conversation := craftedPiConversation(
		callRecord,
		Message{Role: "user", ToolResults: []ToolResult{{ContentRaw: progress}}},
	)
	selection, report, session := selectedOMPSession(t, conversation, "0-1")
	if report.CallsUndischarged.Count != 1 {
		t.Errorf("calls_undischarged = %+v, want the call the selection left outstanding",
			report.CallsUndischarged)
	}
	if report.UnpairedToolResults.Count != 1 {
		t.Errorf("unpaired_tool_results = %+v, want the progress event the read links to no call",
			report.UnpairedToolResults)
	}
	if bytes.Contains(session.Data, []byte(progress)) {
		t.Errorf("the selected artifact publishes the omitted progress event as an outcome:\n%s", session.Data)
	}
	for _, item := range session.Items {
		if item.Kind == ItemToolResult {
			t.Errorf("the selected artifact holds a result item for the call: %+v", item)
		}
	}
	ompSelectedAssistantRecords(t, session.Data)

	reduced := craftReducedConversation(conversation, selection)
	unflagged, err := ConvertToOMPSession(reduced, ompSelectedTargetOptions())
	if err != nil {
		t.Fatalf("converting the reduced document: %v", err)
	}
	if !bytes.Contains(unflagged.Data, []byte(progress)) {
		t.Fatalf("the unflagged writer over the reduced document does not write the summary: the case "+
			"would pass without the seam and detect nothing:\n%s", unflagged.Data)
	}
}

// TestOMPSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor is D6's second negative
// case on this route: a compaction boundary record that accounts for a call and the result it replaced.
// The writer publishes the boundary alone -- OMP's compaction entry, like Pi's, has no field for either --
// and counts both by the writer's own category, which the record's disposition row repeats. The second arm
// lowers the same reduced document through the unflagged writer, where the same evidence vanishes with no
// count. The delivered assistant record beside the boundary keeps OMP's model/provider requirement.
func TestOMPSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor(t *testing.T) {
	boundary := Message{
		Role: "assistant", IsCompactBoundary: true, Content: "the retry work so far",
		ToolCalls:   []ToolCall{{ToolUseID: "toolu_boundary", Name: "Read", InputJSON: `{"file_path":"a"}`}},
		ToolResults: []ToolResult{{ToolUseID: "toolu_boundary", ContentRaw: "the replaced result"}},
	}
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true},
		Message{Role: "assistant", Dialogue: "an answer", DialogueProjected: true, Model: "claude-sonnet-4-5"},
		boundary,
		Message{Role: "user", Dialogue: "after the boundary", DialogueProjected: true},
	)
	selection, _, session := selectedOMPSession(t, conversation, "0-3")
	if got := piLossCount(session, "compaction_record_tool_evidence"); got != 2 {
		t.Errorf("compaction_record_tool_evidence = %d, want the boundary's call and result counted", got)
	}
	if !bytes.Contains(session.Data, []byte("the retry work so far")) {
		t.Errorf("the artifact does not hold the boundary's summary:\n%s", session.Data)
	}
	for _, vanished := range []string{"toolu_boundary", "the replaced result"} {
		if bytes.Contains(session.Data, []byte(vanished)) {
			t.Errorf("the artifact holds the boundary's tool evidence %q", vanished)
		}
	}
	boundaryRow := session.Dispositions[2]
	if boundaryRow.Disposition != "emitted" ||
		!containsString(boundaryRow.Lost, "compaction_record_tool_evidence") {
		t.Errorf("the boundary's disposition row = %+v, want it emitted and naming the category that counts "+
			"the evidence", boundaryRow)
	}
	assistants := ompSelectedAssistantRecords(t, session.Data)
	if len(assistants) != 1 || assistants[0].Model != "claude-sonnet-4-5" {
		t.Errorf("assistant records = %+v, want the one answer carrying the model the source recorded", assistants)
	}
	entries := ompEntries(t, session.Data)
	var postBoundary ompEntry
	binding := ""
	for _, entry := range entries {
		switch {
		case entry.Type == piEntryModelChange:
			binding = entry.ID
		case entry.Text == "after the boundary":
			postBoundary = entry
		}
	}
	if postBoundary.ParentID == nil || *postBoundary.ParentID == binding {
		t.Errorf("the post-boundary message hangs off %v, want the compaction entry the writer published",
			postBoundary.ParentID)
	}
	if binding == "" || !ompWalkToRoot(t, entries)[binding] {
		t.Errorf("the model binding is off the walk the harness's loader makes from the file's last entry")
	}

	reduced := craftReducedConversation(conversation, selection)
	unflagged, err := ConvertToOMPSession(reduced, ompSelectedTargetOptions())
	if err != nil {
		t.Fatalf("converting the reduced document: %v", err)
	}
	if got := piLossCount(unflagged, "compaction_record_tool_evidence"); got != 0 {
		t.Errorf("the unflagged writer counts the boundary's evidence %d time(s): the case would pass "+
			"without the seam and detect nothing", got)
	}
}

// TestOMPSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree pins D6's retained ancestry on this
// format: the child of a record the selection omits hangs off the place the unflagged writer gives that
// record -- never off the entry before it on the reduced stream -- and the walk still reaches OMP's model
// binding from the file's last entry.
func TestOMPSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true, SourceUUID: "a1",
			SourceParentUUID: "u0", Model: "claude-sonnet-4-5",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Role: "user", SourceUUID: "r2", SourceParentUUID: "a1",
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the result"}}},
		Message{Role: "assistant", Dialogue: "dropped", DialogueProjected: true, SourceUUID: "b3",
			SourceParentUUID: "a1", Model: "claude-sonnet-4-5"},
		Message{Role: "assistant", Dialogue: "after", DialogueProjected: true, SourceUUID: "a4",
			SourceParentUUID: "b3", Model: "claude-sonnet-4-5"},
	)
	conversation.Branch = &BranchRead{Resolved: true}
	_, _, session := selectedOMPSession(t, conversation, "0-2,4")
	entries := ompEntries(t, session.Data)
	byID := map[string]ompEntry{}
	for _, entry := range entries {
		byID[entry.ID] = entry
	}
	var after ompEntry
	for _, entry := range entries {
		if entry.Text == "after" {
			after = entry
		}
	}
	if after.ParentID == nil {
		t.Fatalf("the entry written for the record after the omitted one has no parent:\n%s", session.Data)
	}
	if parent := byID[*after.ParentID]; !strings.Contains(parent.Text, "the call") {
		t.Errorf("the entry after the omitted record hangs off %+v, want the omitted record's own resolved "+
			"parent (the assistant's call entry):\n%s", parent, session.Data)
	}
	if got := piLossCount(session, "unresolved_source_parents"); got != 0 {
		t.Errorf("unresolved_source_parents = %d, want the carried relations to resolve without an "+
			"invented place", got)
	}
	reached := ompWalkToRoot(t, entries)
	binding := ""
	for _, entry := range entries {
		if entry.Type == piEntryModelChange {
			binding = entry.ID
		}
	}
	if binding == "" || !reached[binding] {
		t.Errorf("the model binding is off the walk the harness's loader makes from the file's last entry")
	}
}

// TestOMPSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk pins D6's pre-cut membership on this
// format: the selection able to end on a record the unflagged line walk leaves off the source's line
// succeeds from the read's own branch verdict, while the unflagged rule over the same read would have
// refused -- and a read establishing the record off the line refuses the selection.
func TestOMPSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Role: "assistant", Dialogue: "on the line", DialogueProjected: true, SourceUUID: "a1",
			SourceParentUUID: "u0", Model: "claude-sonnet-4-5"},
		Message{Role: "assistant", Dialogue: "the abandoned branch", DialogueProjected: true,
			SourceUUID: "b2", SourceParentUUID: "u0", Model: "claude-sonnet-4-5"},
		Message{Role: "assistant", Dialogue: "the last word", DialogueProjected: true, SourceUUID: "a3",
			SourceParentUUID: "a1", Model: "claude-sonnet-4-5"},
	)
	conversation.Branch = &BranchRead{Resolved: true}
	if err := selectedLeafRefusal(conversation.Messages, "b2", conversation.Source.Provider); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("the unflagged line walk over the same read = %v, want it to leave the branch off the "+
			"line: the case would not discriminate the two answers", err)
	}
	_, _, session := selectedOMPSession(t, conversation, "0,2")
	entries := ompEntries(t, session.Data)
	if last := entries[len(entries)-1]; last.Text != "the abandoned branch" {
		t.Fatalf("the selection's last entry is not the record it ended on:\n%s", session.Data)
	}

	refusal := stubOffLineBinding{identity: "b2"}
	handle := refusal.recordHandles()[0]
	if err := leafMembershipRefusal(refusal, handle, 2, 2); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Errorf("a read establishing the record off its line = %v, want ErrUnrepresentableLeaf", err)
	}
}

// TestOMPSelectedConversionRefusesARecordTheTargetTreeCannotPlace pins the target-side reachability check
// on this route: a delivered record whose read stated no source line, and whose final entry the loader's
// walk from the last entry cannot reach, refuses the whole selection before installation.
func TestOMPSelectedConversionRefusesARecordTheTargetTreeCannotPlace(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "root", DialogueProjected: true, SourceUUID: "r0"},
		Message{Role: "assistant", Dialogue: "side branch", DialogueProjected: true,
			SourceUUID: "s1", SourceParentUUID: "r0", Model: "claude-sonnet-4-5"},
		Message{Role: "assistant", Dialogue: "on the resumed line", DialogueProjected: true,
			SourceUUID: "o2", SourceParentUUID: "r0", Model: "claude-sonnet-4-5"},
		Message{Role: "user", Dialogue: "tail", DialogueProjected: true,
			SourceUUID: "t3", SourceParentUUID: "o2"},
	)
	selection, _, err := selectFrom(conversation, "0-3", false)
	if err != nil {
		t.Fatalf("selecting every record: %v", err)
	}
	_, err = ConvertSelectedToOMPSession(selection, ompSelectedTargetOptions())
	if !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("error = %v, want ErrUnrepresentableLeaf", err)
	}
	if !strings.Contains(err.Error(), "off the walk") {
		t.Errorf("the refusal %q does not name the place the entry stands", err)
	}
}

// TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary pins both directions of the unit rule:
// a closed call/result pair with one side on a compaction boundary and the other outside it refuses before
// anything is written, whichever side the boundary holds.
func TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary(t *testing.T) {
	call := ToolCall{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}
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
			conversation := craftedPiConversation(arm.messages...)
			selection, _, err := selectFrom(conversation, "0-1", false)
			if err != nil {
				t.Fatalf("selecting both records: %v", err)
			}
			_, err = ConvertSelectedToOMPSession(selection, ompSelectedTargetOptions())
			if !errors.Is(err, ErrUnrepresentableSelection) {
				t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
			}
			if !strings.Contains(err.Error(), "one side on a compaction boundary") ||
				!strings.Contains(err.Error(), "OMP") {
				t.Errorf("the refusal %q does not name the boundary split on this route", err)
			}
		})
	}
}

// TestOMPSelectedConversionStatesTheTargetsOwnModelAndProviderOnEveryAssistantRecord pins the OMP-only
// clause: the format's requirement that every assistant record carry a non-empty `model` and `provider`
// is satisfied by the target's own projection (the answers the route asked of the harness) rather than by
// stamping the source's session label onto records the source did not write. Every assistant entry --
// a source answer's own entry and the entry the writer synthesizes for a carried call alike -- states the
// target home's provider; the model is the source's where the record recorded one (the format's field
// means who produced the words) and the target home's configured id where it recorded none. The two
// control arms are what make the case discriminate: the same selection through Pi's family shape writes
// no provider at all, and an OMP conversion with no target answer writes none either -- so a passing case
// cannot come from imported values.
func TestOMPSelectedConversionStatesTheTargetsOwnModelAndProviderOnEveryAssistantRecord(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "run it", DialogueProjected: true},
		Message{Role: "assistant", Dialogue: "the answer", DialogueProjected: true, Model: "claude-sonnet-4-5"},
		// A record whose own role has no assistant entry in this format: the writer synthesizes one for
		// the call it carries, and that entry's model/provider must still be the target's own projection.
		Message{Role: string(parser.RoleTool),
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
	)
	selection, _, err := selectFrom(conversation, "0-2", false)
	if err != nil {
		t.Fatalf("selecting every record: %v", err)
	}
	session, err := ConvertSelectedToOMPSession(selection, ompSelectedTargetOptions())
	if err != nil {
		t.Fatalf("lowering the selection: %v", err)
	}
	assistants := ompSelectedAssistantRecords(t, session.Data)
	if len(assistants) != 2 {
		t.Fatalf("%d assistant record(s), want the source answer's entry and the carried-call entry", len(assistants))
	}
	models := map[string]bool{}
	for _, assistant := range assistants {
		if assistant.Provider != "home-proxy" {
			t.Errorf("assistant record provider = %q, want the target home's own endpoint (`home-proxy`)",
				assistant.Provider)
		}
		models[assistant.Model] = true
	}
	if !models["claude-sonnet-4-5"] {
		t.Errorf("assistant models = %v, want the model the source's own record stated", models)
	}
	if !models["home-model"] {
		t.Errorf("assistant models = %v, want the target home's configured id on the record the source "+
			"left model-less", models)
	}
	if bytes.Contains(session.Data, []byte(`"provider":"claude"`)) {
		t.Errorf("the artifact stamps the source's own provider label onto a record the source did not "+
			"write:\n%s", session.Data)
	}

	pi, err := ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("lowering through the Pi family: %v", err)
	}
	for _, entry := range ompEntries(t, pi.Data) {
		if entry.Role == piRoleAssistant && entry.Provider != "" {
			t.Errorf("Pi's family shape wrote provider %q: the control arm must not satisfy OMP's "+
				"requirement, or the case would not discriminate the two routes", entry.Provider)
		}
	}

	unanswered := ompSelectedTargetOptions()
	unanswered.Provider, unanswered.Model = "", ""
	bare, err := ConvertSelectedToOMPSession(selection, unanswered)
	if err != nil {
		t.Fatalf("lowering with no target answer: %v", err)
	}
	for _, entry := range ompEntries(t, bare.Data) {
		if entry.Role == piRoleAssistant && entry.Provider != "" {
			t.Errorf("a conversion with no target answer wrote provider %q: the requirement is met by the "+
				"target's projection, not by a value the writer could import", entry.Provider)
		}
	}
	if _, _, bound := ompSessionBinding(bare.Data); bound {
		t.Errorf("a conversion with no target answer wrote a session model binding")
	}
}

// TestOMPSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree pins the verifier half OMP now shares:
// a plan row the installed file does not match turns the structure block red with the mismatched position,
// while a matching artifact verifies.
func TestOMPSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	_, _, session := selectedOMPSession(t, conversation, "0-3")
	home := t.TempDir()
	if _, _, err := InstallOMPSession(session, home); err != nil {
		t.Fatalf("installing the selected session: %v", err)
	}
	sessionsDir := filepath.Join(home, ompSessionsSubdir)
	verify, err := VerifyOMPSessionStructure(context.Background(), sessionsDir, session, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the installed session: %v", err)
	}
	if verify.State != VerificationStateVerified || verify.Selection == nil ||
		len(verify.Selection.Mismatched) != 0 {
		t.Fatalf("the matching artifact = %+v, want it verified with every planned row matched", verify)
	}

	mutated := session
	mutated.Dispositions = append([]SelectionDisposition(nil), session.Dispositions...)
	mutated.Dispositions[2].Items++
	verify, err = VerifyOMPSessionStructure(context.Background(), sessionsDir, mutated, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the mutated plan: %v", err)
	}
	if verify.State != VerificationStateNotVerified || verify.Selection == nil ||
		len(verify.Selection.Mismatched) == 0 {
		t.Errorf("a plan row the file does not match = %+v, want the plan check red with its position", verify)
	}

	mutated = session
	mutated.Items = append([]TargetItem(nil), session.Items...)
	mutated.Items[0].SourcePosition = len(session.Dispositions) - 1
	verify, err = VerifyOMPSessionStructure(context.Background(), sessionsDir, mutated, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the mutated items: %v", err)
	}
	if verify.Selection == nil || len(verify.Selection.Mismatched) == 0 {
		t.Errorf("an item attributed to an omitted position = %+v, want the plan check red", verify)
	}

	// An unflagged conversion carries no disposition table, so the plan check is a no-op rather than an
	// empty (and therefore failed) selection: the default path's verification is unchanged.
	unflagged := readFixtureConversation(t, claudeFixtureRef)
	session, err = ConvertToOMPSession(unflagged, ompSelectedTargetOptions())
	if err != nil {
		t.Fatalf("converting without a selection: %v", err)
	}
	if _, _, err := InstallOMPSession(session, home); err != nil {
		t.Fatalf("installing the unflagged session: %v", err)
	}
	verify, err = VerifyOMPSessionStructure(context.Background(), sessionsDir, session, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the unflagged session: %v", err)
	}
	if verify.State != VerificationStateVerified || verify.Selection != nil {
		t.Errorf("the unflagged artifact = %+v, want it verified with no plan check", verify)
	}
}

// TestOMPSelectedConversionStartsTheRetainedStreamAtTheBinding pins the prefix cut on this route: a
// selection whose first record is omitted, over a read whose first record names itself (the cycle a
// source may record), starts the retained stream at the place the writer resolved -- OMP's own
// model_change entry -- without charging the relation as invented, exactly as Pi's route does. The
// preamble is not a source record written before the stream, so the truncated-prefix rule must key on
// "no entry written" rather than "no place to hang off"; keying on the latter made OMP charge one
// unresolved relation here while Pi charged none.
func TestOMPSelectedConversionStartsTheRetainedStreamAtTheBinding(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", SourceUUID: "u0", SourceParentUUID: "u0"},
		Message{Role: "assistant", Dialogue: "kept", DialogueProjected: true, SourceUUID: "a1",
			SourceParentUUID: "u0", Model: "claude-sonnet-4-5"},
	)
	_, _, session := selectedOMPSession(t, conversation, "1")
	if got := piLossCount(session, "unresolved_source_parents"); got != 0 {
		t.Errorf("unresolved_source_parents = %d, want the truncated prefix to start at the resolved place "+
			"rather than charge an invented relation", got)
	}
	pi, err := ConvertSelectedToPiSession(mustSelect(t, conversation, "1"), PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("lowering the same selection through the Pi route: %v", err)
	}
	if got := piLossCount(pi, "unresolved_source_parents"); got != 0 {
		t.Errorf("the Pi route charges %d unresolved relation(s) for the same document: the two routes "+
			"would not agree on the prefix cut", got)
	}
	entries := ompEntries(t, session.Data)
	binding := ""
	var kept ompEntry
	for _, entry := range entries {
		switch {
		case entry.Type == piEntryModelChange:
			binding = entry.ID
		case entry.Text == "kept":
			kept = entry
		}
	}
	if binding == "" || kept.ParentID == nil || *kept.ParentID != binding {
		t.Errorf("the first retained entry = %+v, want it chained to the model_change binding %q",
			kept, binding)
	}
	if binding == "" || !ompWalkToRoot(t, entries)[binding] {
		t.Errorf("the model binding is off the walk the harness's loader makes from the file's last entry")
	}
}

func mustSelect(t *testing.T, conversation Conversation, spec string) closedSelection {
	t.Helper()
	selection, _, err := selectFrom(conversation, spec, false)
	if err != nil {
		t.Fatalf("selecting %q: %v", spec, err)
	}
	return selection
}
