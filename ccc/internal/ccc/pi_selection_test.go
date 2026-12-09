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
)

func selectedPiSession(t *testing.T, conversation Conversation, spec string) (closedSelection, SelectionReport, PiSession) {
	t.Helper()
	selection, report, err := selectFrom(conversation, spec, false)
	if err != nil {
		t.Fatalf("selecting %q: %v", spec, err)
	}
	session, err := ConvertSelectedToPiSession(selection, PiTargetOptions{
		CLIVersion: "9.9.9",
		Now:        time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("lowering %q: %v", spec, err)
	}
	return selection, report, session
}

func craftedPiConversation(messages ...Message) Conversation {
	for index := range messages {
		messages[index].Ordinal = index
	}
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "source-session", Cwd: "/work/project"},
		Messages: messages,
		Fidelity: Fidelity{ReadFrom: transcriptRead},
	}
}

// piEntryFor answers the entry one written session holds for the message carrying text, and fails when
// no entry's payload holds it.
func piEntryFor(t *testing.T, data []byte, text string) piLine {
	t.Helper()
	for _, line := range decodePiSession(t, data) {
		if bytes.Contains(line.Message, []byte(text)) {
			return line
		}
	}
	t.Fatalf("no entry of the session carries %q:\n%s", text, data)
	return piLine{}
}

// piEntryText answers the dialogue one written session holds for the entry with id, or "" when no entry
// carries that id.
func piEntryText(t *testing.T, data []byte, id string) string {
	t.Helper()
	for _, line := range decodePiSession(t, data) {
		if line.ID == id {
			return string(line.Message)
		}
	}
	return ""
}

// piLossCount answers one loss category's count in a converted session.
func piLossCount(session PiSession, category string) int {
	for _, loss := range session.Losses {
		if loss.Category == category {
			return loss.Count
		}
	}
	return 0
}

// TestPiSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest is D1/D2/D4's ordinary arm on the Pi
// route: the writer lowers the closure's records into the family's own tree, the excluded record's text
// is absent from the artifact, the per-record table accounts for every record the read surfaced, and the
// installed artifact reads back through the inherited Pi reader as exactly those items -- with the plan
// check derived from the file.
func TestPiSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	if len(conversation.Messages) < 5 {
		t.Fatalf("the fixture read %d record(s): the test needs a tail to exclude", len(conversation.Messages))
	}
	selection, report, session := selectedPiSession(t, conversation, "0-3")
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
	// The bytes hold the result's text JSON-encoded, so the assertion names a newline-free slice of it.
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

	home := t.TempDir()
	if _, _, err := InstallPiSession(session, home); err != nil {
		t.Fatalf("installing the selected session: %v", err)
	}
	verify, err := VerifyPiSessionStructure(context.Background(),
		filepath.Join(home, piSessionsSubdir), session, fixtureConfig(t))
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

// TestPiSelectedConversionWritesOnlyTheClosureResults pins the plan's omit half: a result the read links
// to no call is the selection's own omission, counted by its report and never written by this route.
func TestPiSelectedConversionWritesOnlyTheClosureResults(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "assistant", Dialogue: "I will read it.", DialogueProjected: true,
			ToolCalls:   []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}},
			ToolResults: []ToolResult{{ToolUseID: "toolu_orphan", ContentRaw: "an unlinked output"}}},
	)
	_, report, session := selectedPiSession(t, conversation, "0")
	if report.UnpairedToolResults.Count != 1 {
		t.Errorf("unpaired_tool_results = %+v, want the one result the read links to no call", report.UnpairedToolResults)
	}
	if bytes.Contains(session.Data, []byte("an unlinked output")) {
		t.Errorf("the artifact holds the unpaired result's text:\n%s", session.Data)
	}
	if items := session.Items; len(items) != 2 {
		t.Errorf("the writer recorded %d item(s) (%+v), want the dialogue and the one call", len(items), items)
	}
}

// TestPiSelectedConversionCarriesTheCounterpartOfASplitPair pins D3 on this route: a specification that
// names the call's record and not its result's carries the result as a disclosed counterpart (both
// records written, the necessity naming the ordinal that pulled it in), while the same selection under
// the strict arm is refused by name before anything is written.
func TestPiSelectedConversionCarriesTheCounterpartOfASplitPair(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Role: "user", ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the result"}}},
	)
	selection, report, session := selectedPiSession(t, conversation, "0")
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

// TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence pins the D1 refusal: a delivered record
// whose lowering places no evidence the plan can account for -- a subagent's turn this format omits --
// refuses the whole selection by name instead of installing a record the disposition table would
// misdescribe. A trace-only record is not that shape: its `thinking` block is the message the writer
// places, and the item ledger names it (ItemReasoning), so the selected lowering carries it.
func TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence(t *testing.T) {
	tooling := readFixtureConversation(t, claudeToolingFixtureRef)
	for _, arm := range []struct {
		name     string
		match    func(Message) bool
		category string
	}{
		{
			name:     "sidechain",
			match:    func(message Message) bool { return message.IsSidechain },
			category: "sidechain_messages",
		},
	} {
		t.Run(arm.name, func(t *testing.T) {
			ordinal := -1
			for _, message := range tooling.Messages {
				if arm.match(message) {
					ordinal = message.Ordinal
					break
				}
			}
			if ordinal < 0 {
				t.Fatalf("the fixture holds no %s record", arm.name)
			}
			selection, _, err := selectFrom(tooling, fmt.Sprintf("%d", ordinal), false)
			if err != nil {
				t.Fatalf("selecting the record: %v", err)
			}
			_, err = ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
			if !errors.Is(err, ErrUnrepresentableSelection) {
				t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
			}
			for _, want := range []string{arm.category, fmt.Sprintf("ordinal %d", ordinal)} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal %q does not name %q", err, want)
				}
			}
		})
	}
	t.Run("empty-container", func(t *testing.T) {
		conversation := craftedPiConversation(Message{Role: "user"})
		selection, report, err := selectFrom(conversation, "0", false)
		if err != nil {
			t.Fatalf("selecting the empty record: %v", err)
		}
		if len(selection.records) != 0 || report.Included.Count != 0 {
			t.Fatalf("the selection carried records: product %+v, report %+v", selection.records, report)
		}
		_, err = ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
		if !errors.Is(err, ErrUnrepresentableSelection) || !strings.Contains(err.Error(), "empty session") {
			t.Fatalf("error = %v, want the empty-session refusal", err)
		}
	})
}

// TestPiSelectedConversionCarriesATraceOnlyRecord pins the item ledger's trace evidence: a record whose
// whole content is one plaintext reasoning trace is written as the assistant message's `thinking` block,
// and that block is what the plan accounts for (ItemReasoning). The selected lowering therefore carries
// the record -- the target has a truthful message for it -- rather than refusing it as a record with no
// plan-checked evidence, and the installed session's read-back finds the trace as the block it was
// written as.
func TestPiSelectedConversionCarriesATraceOnlyRecord(t *testing.T) {
	tooling := readFixtureConversation(t, claudeToolingFixtureRef)
	trace, ordinal := "", -1
	for _, message := range tooling.Messages {
		if !message.IsSidechain && len(message.ToolCalls) == 0 && len(message.ToolResults) == 0 &&
			strings.TrimSpace(message.Thinking) != "" && dialogueOf(message).Text == "" {
			trace, ordinal = message.Thinking, message.Ordinal
			break
		}
	}
	if ordinal < 0 {
		t.Fatal("the fixture holds no trace-only record")
	}
	selection, _, err := selectFrom(tooling, fmt.Sprintf("%d", ordinal), false)
	if err != nil {
		t.Fatalf("selecting the record: %v", err)
	}
	session, err := ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("carrying the trace-only record: %v", err)
	}
	named := false
	for _, item := range session.Items {
		if item.Kind == ItemReasoning && item.Text == trace {
			named = true
		}
	}
	if !named {
		t.Errorf("no reasoning item names the record's own trace: %+v", session.Items)
	}
	for _, row := range session.Dispositions {
		if row.Ordinal != ordinal {
			continue
		}
		if row.Planned != "emit" || row.Disposition != "emitted" || row.Items == 0 {
			t.Errorf("the trace-only record's row = %+v, want an emitted row with its item counted", row)
		}
	}
	home := t.TempDir()
	if _, _, err := InstallPiSession(session, home); err != nil {
		t.Fatalf("installing the trace-only session: %v", err)
	}
	verify, err := VerifyPiSessionStructure(context.Background(),
		filepath.Join(home, piSessionsSubdir), session, fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the trace-only session back: %v", err)
	}
	if verify.State != VerificationStateVerified {
		t.Fatalf("the installed trace-only session did not verify: %+v", verify)
	}
}

// TestPiSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome is D6's first negative
// case on this route. The selected record keeps a call whose archive-derived ResultContent holds a
// progress event, while the record the read held that event on is omitted. With the carried disposition
// the summary is not published as the call's outcome (the call stays outstanding, counted by the
// selection); the second arm lowers the same *reduced* document through the unflagged writer, which has
// no seam to read and writes the summary as a completion -- the finding this route must not reproduce.
func TestPiSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome(t *testing.T) {
	progress := "still running: the read has not returned"
	callRecord := Message{
		Role: "assistant", Dialogue: "reading the file", DialogueProjected: true,
		ToolCalls: []ToolCall{{ToolUseID: "toolu_progress", Name: "Read", InputJSON: `{"file_path":"a"}`,
			ResultContent: progress, ResultContentSize: len(progress)}},
	}
	conversation := craftedPiConversation(
		callRecord,
		Message{Role: "user", ToolResults: []ToolResult{{ContentRaw: progress}}},
	)
	selection, report, session := selectedPiSession(t, conversation, "0-1")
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

	// The same reduced document -- the records the closure delivered, and nothing else -- through the
	// writer without the seam. Its only answer for the call is the archive's summary, which it writes as
	// the call's own completion: red without the carried disposition, and green above with it.
	reduced := craftReducedConversation(conversation, selection)
	unflagged, err := ConvertToPiSession(reduced, PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("converting the reduced document: %v", err)
	}
	if !bytes.Contains(unflagged.Data, []byte(progress)) {
		t.Fatalf("the unflagged writer over the reduced document does not write the summary: the case "+
			"would pass without the seam and detect nothing:\n%s", unflagged.Data)
	}
}

// craftReducedConversation is the document a writer without the seam would receive: exactly the records
// the closure delivered, in the read's own order.
func craftReducedConversation(conversation Conversation, selection closedSelection) Conversation {
	delivered := make(map[recordHandle]bool, len(selection.records))
	for _, record := range selection.records {
		delivered[record.id] = true
	}
	reduced := conversation
	reduced.Messages = nil
	for index, handle := range selection.binding.recordHandles() {
		if delivered[handle] {
			reduced.Messages = append(reduced.Messages, conversation.Messages[index])
		}
	}
	return reduced
}

// TestPiSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor is D6's second negative
// case on this route: a compaction boundary record that accounts for a call and the result it replaced.
// The writer publishes the boundary alone -- Pi's compaction entry has no field for either -- and counts
// both by its own category, which the record's disposition row repeats. The second arm lowers the same
// reduced document through the unflagged writer, where the same evidence vanishes with no count.
func TestPiSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor(t *testing.T) {
	boundary := Message{
		Role: "assistant", IsCompactBoundary: true, Content: "the retry work so far",
		ToolCalls:   []ToolCall{{ToolUseID: "toolu_boundary", Name: "Read", InputJSON: `{"file_path":"a"}`}},
		ToolResults: []ToolResult{{ToolUseID: "toolu_boundary", ContentRaw: "the replaced result"}},
	}
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true},
		boundary,
		Message{Role: "user", Dialogue: "after", DialogueProjected: true},
	)
	selection, _, session := selectedPiSession(t, conversation, "0-1")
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
	if len(session.Dispositions) < 2 {
		t.Fatalf("the disposition table holds %d row(s), want one per record", len(session.Dispositions))
	}
	boundaryRow := session.Dispositions[1]
	if !containsString(boundaryRow.Lost, "compaction_record_tool_evidence") {
		t.Errorf("the boundary's disposition row = %+v, want it to name the category that counts the evidence",
			boundaryRow)
	}

	reduced := craftReducedConversation(conversation, selection)
	unflagged, err := ConvertToPiSession(reduced, PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("converting the reduced document: %v", err)
	}
	if got := piLossCount(unflagged, "compaction_record_tool_evidence"); got != 0 {
		t.Errorf("the unflagged writer counts the boundary's evidence %d time(s): the case would pass "+
			"without the seam and detect nothing", got)
	}
}

// TestPiSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree pins D6's retained ancestry on this
// format's own surface: the child of a record the selection omits hangs off the place the unflagged
// writer gives that record, not off the entry before it on the reduced stream.
func TestPiSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true, SourceUUID: "a1",
			SourceParentUUID: "u0",
			ToolCalls:        []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Role: "user", SourceUUID: "r2", SourceParentUUID: "a1",
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: "the result"}}},
		Message{Role: "assistant", Dialogue: "dropped", DialogueProjected: true, SourceUUID: "b3",
			SourceParentUUID: "a1"},
		Message{Role: "assistant", Dialogue: "after", DialogueProjected: true, SourceUUID: "a4",
			SourceParentUUID: "b3"},
	)
	// The read resolved the branch, so every record it attributed is established on its selected line:
	// the sibling the omitted record's child replaces is the seam's own answer, not the writer's guess.
	conversation.Branch = &BranchRead{Resolved: true}
	_, _, session := selectedPiSession(t, conversation, "0-2,4")
	after := piEntryFor(t, session.Data, "after")
	if after.ParentID == nil {
		t.Fatalf("the entry written for the record after the omitted one has no parent:\n%s", session.Data)
	}
	if parent := piEntryText(t, session.Data, *after.ParentID); !strings.Contains(parent, "the call") {
		t.Errorf("the entry after the omitted record hangs off %q, want the omitted record's own resolved "+
			"parent (the assistant's call entry):\n%s", parent, session.Data)
	}
	if got := piLossCount(session, "unresolved_source_parents"); got != 0 {
		t.Errorf("unresolved_source_parents = %d, want the carried relations to resolve without an "+
			"invented place", got)
	}
}

// TestPiSelectedConversionChargesTheSameTreeRelationsAsTheUnflaggedWriter pins the unresolved-parent
// count's meaning on this route: the selected writer walks the read's whole record stream, so the
// relations it charges are the same ones the unflagged conversion of the same document charges. An
// omitted record whose own parent the read did not state is one of them, because its place is what a
// delivered descendant resolves against -- charging it is the tree's answer, not a reduced-stream
// invention, and the two conversions must not disagree about the document's shape.
func TestPiSelectedConversionChargesTheSameTreeRelationsAsTheUnflaggedWriter(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true},
		Message{Role: "assistant", Dialogue: "excluded", DialogueProjected: true, SourceUUID: "x1"},
	)
	_, _, session := selectedPiSession(t, conversation, "0")
	unflagged, err := ConvertToPiSession(conversation, PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("converting the whole document: %v", err)
	}
	if got, want := piLossCount(session, "unresolved_source_parents"),
		piLossCount(unflagged, "unresolved_source_parents"); got != want || got == 0 {
		t.Errorf("selected unresolved_source_parents = %d, the unflagged conversion says %d (want equal "+
			"and non-zero: the read stated no parent for an identity-bearing record)", got, want)
	}

	// A selection that omits a fully linked prefix: the retained stream starts at its first delivered
	// record, which is the source's order cut at the selection's start rather than an invented place, so
	// neither conversion charges a relation.
	chain := craftedPiConversation(
		Message{Role: "user", Dialogue: "one", DialogueProjected: true, SourceUUID: "c0"},
		Message{Role: "assistant", Dialogue: "two", DialogueProjected: true, SourceUUID: "c1",
			SourceParentUUID: "c0"},
		Message{Role: "user", Dialogue: "three", DialogueProjected: true, SourceUUID: "c2",
			SourceParentUUID: "c1"},
		Message{Role: "assistant", Dialogue: "four", DialogueProjected: true, SourceUUID: "c3",
			SourceParentUUID: "c2"},
	)
	_, _, window := selectedPiSession(t, chain, "2-3")
	whole, err := ConvertToPiSession(chain, PiTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("converting the whole chain: %v", err)
	}
	if got, want := piLossCount(window, "unresolved_source_parents"),
		piLossCount(whole, "unresolved_source_parents"); got != want || got != 0 {
		t.Errorf("a selection that omits a linked prefix reports unresolved_source_parents = %d, the "+
			"unflagged conversion says %d (want both 0: the retained stream starts at its first record)",
			got, want)
	}
}

// TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary pins both directions of the unit rule:
// a closed call/result pair with one side on a compaction boundary and the other outside it refuses
// before anything is written, whichever side the boundary holds.
func TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary(t *testing.T) {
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
			_, err = ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
			if !errors.Is(err, ErrUnrepresentableSelection) {
				t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
			}
			if !strings.Contains(err.Error(), "one side on a compaction boundary") {
				t.Errorf("the refusal %q does not name the boundary split", err)
			}
		})
	}
}

// TestPiSelectedConversionRefusesAClosedUnitWhoseResultHasNoOutput pins the unit's write half: a planned
// result the target holds no text for refuses the whole selection and names the writer's own category,
// rather than counting a result that never crossed.
func TestPiSelectedConversionRefusesAClosedUnitWhoseResultHasNoOutput(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Role: "user", ToolResults: []ToolResult{{ToolUseID: "toolu_1"}}},
	)
	selection, _, err := selectFrom(conversation, "0-1", false)
	if err != nil {
		t.Fatalf("selecting both records: %v", err)
	}
	_, err = ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "empty_tool_results") {
		t.Errorf("the refusal %q does not name the writer's category", err)
	}
}

// TestPiSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree pins the read-back gate: a plan row the
// installed file does not match turns the structure block red with the mismatched position, and introducing
// an item at a position the table does not name turns it red too -- while a matching artifact verifies.
func TestPiSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	_, _, session := selectedPiSession(t, conversation, "0-3")
	home := t.TempDir()
	if _, _, err := InstallPiSession(session, home); err != nil {
		t.Fatalf("installing the selected session: %v", err)
	}
	sessionsDir := filepath.Join(home, piSessionsSubdir)
	mutated := session
	mutated.Dispositions = append([]SelectionDisposition(nil), session.Dispositions...)
	mutated.Dispositions[2].Items++
	verify, err := VerifyPiSessionStructure(context.Background(), sessionsDir, mutated, fixtureConfig(t))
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
	verify, err = VerifyPiSessionStructure(context.Background(), sessionsDir, mutated, fixtureConfig(t))
	if err != nil {
		t.Fatalf("verifying the mutated items: %v", err)
	}
	if verify.Selection == nil || len(verify.Selection.Mismatched) == 0 {
		t.Errorf("an item attributed to an omitted position = %+v, want the plan check red", verify)
	}
}

// TestPiSelectedConversionRefusesAResumedHistoryThatDropsASelectedRecord pins the target-side half of
// the leaf rule: when the read establishes no line (a linear parse), a delivered record whose entry is off
// the walk the target's loader starts at would be in the file but absent from the resumed history, so the
// selection refuses rather than report it carried. The control keeps every record on that walk.
func TestPiSelectedConversionRefusesAResumedHistoryThatDropsASelectedRecord(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Role: "assistant", Dialogue: "on the line", DialogueProjected: true, SourceUUID: "a1",
			SourceParentUUID: "u0"},
		Message{Role: "assistant", Dialogue: "the abandoned branch", DialogueProjected: true,
			SourceUUID: "b2", SourceParentUUID: "u0"},
		Message{Role: "assistant", Dialogue: "the last word", DialogueProjected: true, SourceUUID: "a3",
			SourceParentUUID: "a1"},
	)
	selection, _, err := selectFrom(conversation, "0-2", false)
	if err != nil {
		t.Fatalf("selecting the window: %v", err)
	}
	_, err = ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("error = %v, want ErrUnrepresentableLeaf for a resumed history that drops ordinal 1", err)
	}
	if !strings.Contains(err.Error(), "ordinal 1") {
		t.Errorf("the refusal %q does not name the record the resumed history would drop", err)
	}

	control, _, controlSession := selectedPiSession(t, conversation, "0,1,3")
	if len(control.records) != 3 {
		t.Fatalf("the control carried %d record(s), want the three on one path", len(control.records))
	}
	last := decodePiSession(t, controlSession.Data)
	if len(last) == 0 || !bytes.Contains(last[len(last)-1].Message, []byte("the last word")) {
		t.Fatalf("the control's last entry is not the record the read ended at:\n%s", controlSession.Data)
	}
}

// TestPiSelectedConversionCountsARepeatedCallProjectionOnce pins the accounting against the writer's own
// coalescing rule: a record the read projected twice for one call (the same id) has one invocation, and
// the per-record call count must charge the coalesced projection once, not twice.
// TestPiSelectedConversionRefusesARecordTheTargetTreeCannotPlace pins the target-side reachability check:
// a delivered record whose read stated no source line, and whose final entry the loader's walk from the
// last entry does not reach, is refused rather than reported as carried into a history the resumed
// session never continues from. The source here is linear (a branch written before the tail), which the
// read answers no line for.
func TestPiSelectedConversionRefusesARecordTheTargetTreeCannotPlace(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "root", DialogueProjected: true, SourceUUID: "r0"},
		Message{Role: "assistant", Dialogue: "side branch", DialogueProjected: true,
			SourceUUID: "s1", SourceParentUUID: "r0"},
		Message{Role: "assistant", Dialogue: "on the resumed line", DialogueProjected: true,
			SourceUUID: "o2", SourceParentUUID: "r0"},
		Message{Role: "user", Dialogue: "tail", DialogueProjected: true,
			SourceUUID: "t3", SourceParentUUID: "o2"},
	)
	selection, _, err := selectFrom(conversation, "0-3", false)
	if err != nil {
		t.Fatalf("selecting every record: %v", err)
	}
	_, err = ConvertSelectedToPiSession(selection, PiTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("error = %v, want ErrUnrepresentableLeaf", err)
	}
	if !strings.Contains(err.Error(), "off the walk") {
		t.Errorf("the refusal %q does not name the place the entry stands", err)
	}
}

func TestPiSelectedConversionCountsARepeatedCallProjectionOnce(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "run it", DialogueProjected: true,
			ToolCalls: []ToolCall{
				{ToolUseID: "toolu_dup", Name: "Bash", InputJSON: `{"command":"true"}`},
				{ToolUseID: "toolu_dup", Name: "Bash", InputJSON: `{"command":"true"}`},
			}},
	)
	_, _, session := selectedPiSession(t, conversation, "0")
	if session.Carried.ToolCalls != 1 {
		t.Errorf("carried = %+v, want the one recorded invocation", session.Carried)
	}
	if got := piLossCount(session, "coalesced_tool_call_projections"); got != 1 {
		t.Errorf("coalesced_tool_call_projections = %d, want the second projection counted once", got)
	}
}

// TestPiSelectedConversionAcceptsANonObjectArgumentInput pins the item check's spelling rule for an input
// that is not a JSON object: Pi's block carries an argument object, so the writer substitutes the empty
// object and counts it, and the membership check must not refuse the faithful record for that substitution.
func TestPiSelectedConversionAcceptsANonObjectArgumentInput(t *testing.T) {
	for _, input := range []string{`[1,2]`, `"a string"`, `not json`} {
		t.Run(input, func(t *testing.T) {
			conversation := craftedPiConversation(
				Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
					ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: input}}},
			)
			_, _, session := selectedPiSession(t, conversation, "0")
			if got := piLossCount(session, "empty_tool_inputs"); got != 1 {
				t.Errorf("empty_tool_inputs = %d, want the substituted object counted", got)
			}
		})
	}
}

// TestPiSelectedItemCheckRefusesAForeignCallID pins the id half of the item check: an item whose call id
// the carried record did not write is refused even when its name and argument object match.
func TestPiSelectedItemCheckRefusesAForeignCallID(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "assistant", Dialogue: "the call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
	)
	selection, _, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the call record: %v", err)
	}
	if err := verifyItemsBelongToSelection(selection, []TargetItem{
		{Kind: ItemToolCall, CallID: "toolu_other", ToolName: "Read", InputJSON: `{"file_path":"a"}`},
	}); err == nil {
		t.Errorf("an item whose call id the record did not write was accepted")
	}
}

// TestPiSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk pins D6's pre-cut membership on this
// format's own surface (the file's last entry is the leaf its loader walks from). The first arm's
// selection ends on a record the unflagged line walk leaves off the source's line while the read's own
// branch verdict establishes it on that line: the selected conversion succeeds from the seam's answer,
// and the unflagged rule over the same read would have refused, so the two answers cannot be confused.
// The second arm pins the refusal itself: a read that establishes a record off the line refuses a
// selection ending there.
func TestPiSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk(t *testing.T) {
	conversation := craftedPiConversation(
		Message{Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Role: "assistant", Dialogue: "on the line", DialogueProjected: true, SourceUUID: "a1",
			SourceParentUUID: "u0"},
		Message{Role: "assistant", Dialogue: "the abandoned branch", DialogueProjected: true,
			SourceUUID: "b2", SourceParentUUID: "u0"},
		Message{Role: "assistant", Dialogue: "the last word", DialogueProjected: true, SourceUUID: "a3",
			SourceParentUUID: "a1"},
	)
	conversation.Branch = &BranchRead{Resolved: true}
	if err := selectedLeafRefusal(conversation.Messages, "b2", conversation.Source.Provider); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("the unflagged line walk over the same read = %v, want it to leave the branch off the "+
			"line: the case would not discriminate the two answers", err)
	}
	_, _, session := selectedPiSession(t, conversation, "0,2")
	last := decodePiSession(t, session.Data)
	if len(last) == 0 || !bytes.Contains(last[len(last)-1].Message, []byte("the abandoned branch")) {
		t.Fatalf("the selection's last entry is not the record it ended on:\n%s", session.Data)
	}

	refusal := stubOffLineBinding{identity: "b2"}
	handle := refusal.recordHandles()[0]
	if err := leafMembershipRefusal(refusal, handle, 2, 2); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Errorf("a read establishing the record off its line = %v, want ErrUnrepresentableLeaf", err)
	}
}

// stubOffLineBinding answers the one seam question the leaf rule asks: the read established the record
// off the source's own line.
type stubOffLineBinding struct {
	identity string
}

func (s stubOffLineBinding) recordHandles() []recordHandle { return []recordHandle{{}} }
func (s stubOffLineBinding) snapshot() Conversation        { return Conversation{} }
func (s stubOffLineBinding) record(recordHandle) (boundRecord, bool) {
	return boundRecord{}, false
}
func (s stubOffLineBinding) occurrenceIdentity(recordHandle) (string, bool) {
	return s.identity, true
}
func (s stubOffLineBinding) onSourceLine(recordHandle) (bool, bool) { return false, true }
func (s stubOffLineBinding) result(resultHandle) (resultFacts, bool) {
	return resultFacts{}, false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
