package ccc

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func selectedClaudeTranscript(
	t *testing.T, selection closedSelection,
) ClaudeTranscript {
	t.Helper()
	transcript, err := ConvertSelectedToClaudeTranscript(selection, ClaudeTargetOptions{
		CLIVersion: "9.9.9",
		Now:        time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("lowering the selected records: %v", err)
	}
	return transcript
}

// claudeRecordUUID answers the uuid of the one record whose text block holds want, and the record.
func claudeRecordUUID(t *testing.T, data []byte, want string) (string, map[string]any) {
	t.Helper()
	for _, record := range decodeTranscript(t, ClaudeTranscript{Data: data}) {
		for _, block := range recordBlocks(record) {
			if block["type"] == "text" && block["text"] == want {
				id, _ := record["uuid"].(string)
				return id, record
			}
			if block["type"] == "tool_result" && block["content"] == want {
				id, _ := record["uuid"].(string)
				return id, record
			}
		}
	}
	t.Fatalf("no record carries the text %q:\n%s", want, data)
	return "", nil
}

// TestClaudeSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest is D1/D2/D4's ordinary arm on
// the source-direction route: a Codex rollout is the read, the writer lowers the closure's records into
// the Claude Code transcript, the excluded record's text is absent, the per-record table accounts for
// every read record, and the installed artifact reads back through the inherited Claude reader with its
// plan check derived from the file.
func TestClaudeSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest(t *testing.T) {
	conversation := readFixtureConversation(t, codexFixtureRef)
	if len(conversation.Messages) < 6 {
		t.Fatalf("the Codex fixture read %d record(s): the case needs a tail to exclude",
			len(conversation.Messages))
	}
	for index, message := range conversation.Messages {
		if message.Ordinal != index {
			t.Fatalf("the fixture's record %d has ordinal %d: the case's spec assumes the read's 0..n-1",
				index, message.Ordinal)
		}
	}
	selection, report, err := selectFrom(conversation, "0-2", false)
	if err != nil {
		t.Fatalf("selecting the first exchange: %v", err)
	}
	if report.Included.Count != 3 || len(selection.units) != 1 {
		t.Fatalf("included = %+v, units = %d: want the three named records and the fixture's one "+
			"call/result pair", report.Included, len(selection.units))
	}
	transcript := selectedClaudeTranscript(t, selection)

	if len(transcript.Dispositions) != len(conversation.Messages) {
		t.Fatalf("%d disposition row(s) for %d source record(s)", len(transcript.Dispositions),
			len(conversation.Messages))
	}
	for position, row := range transcript.Dispositions {
		if row.Position != position || row.Ordinal != conversation.Messages[position].Ordinal {
			t.Errorf("row %d = position %d/ordinal %d, want the read's own %d/%d", position,
				row.Position, row.Ordinal, position, conversation.Messages[position].Ordinal)
		}
		if position <= 2 {
			if row.Planned != "emit" || row.Disposition != "emitted" || row.Items == 0 {
				t.Errorf("row %d = %+v, want an emitted planned record with items", position, row)
			}
		} else if row.Planned != "omit" || row.Disposition != "omitted" || row.Items != 0 {
			t.Errorf("row %d = %+v, want an omitted planned record with no item", position, row)
		}
	}
	excluded := dialogueOf(conversation.Messages[4]).Text
	if excluded == "" {
		t.Fatalf("the excluded record at 4 carries no dialogue: %+v", conversation.Messages[4])
	}
	if bytes.Contains(transcript.Data, []byte(excluded)) {
		t.Errorf("the transcript holds the excluded record's text %q", excluded)
	}
	if !bytes.Contains(transcript.Data, []byte(dialogueOf(conversation.Messages[0]).Text)) {
		t.Error("the transcript does not hold the selected prompt")
	}
	if transcript.Carried.ToolCalls != 1 || transcript.Carried.ToolResults != 1 ||
		transcript.Carried.Messages != 2 {
		t.Errorf("carried = %+v, want two dialogue messages and the fixture's call/result pair",
			transcript.Carried)
	}

	home := t.TempDir()
	if _, _, err := InstallClaudeTranscript(transcript, home); err != nil {
		t.Fatalf("installing the selected transcript: %v", err)
	}
	verification, err := VerifyClaudeTranscriptStructure(context.Background(),
		filepath.Join(home, claudeProjectsSubdir), transcript, fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the selected transcript back: %v", err)
	}
	if verification.State != VerificationStateVerified {
		t.Fatalf("the selected artifact did not verify: %+v", verification)
	}
	if verification.Selection == nil {
		t.Fatalf("the selected artifact's verification carries no plan check: %+v", verification)
	}
	if verification.Selection.Records != len(transcript.Dispositions) ||
		verification.Selection.Emitted != verification.Selection.PlannedEmit ||
		verification.Selection.Omitted != verification.Selection.PlannedOmit ||
		len(verification.Selection.Mismatched) != 0 {
		t.Errorf("the plan check = %+v, want every planned row matched by the artifact",
			verification.Selection)
	}
}

// TestClaudeSelectedPlanCheckTurnsRedWhenTheDispositionsAndTheFileDisagree pins D2's plan check on this
// route: the structural read-back derives it from the items the round-trip comparison verified against
// the installed transcript, so a disposition table or an item position the file does not match turns the
// verdict red and names the records, while the unchanged artifact verifies.
func TestClaudeSelectedPlanCheckTurnsRedWhenTheDispositionsAndTheFileDisagree(t *testing.T) {
	conversation := readFixtureConversation(t, codexFixtureRef)
	selection, _, err := selectFrom(conversation, "0-2", false)
	if err != nil {
		t.Fatalf("selecting the first exchange: %v", err)
	}
	transcript := selectedClaudeTranscript(t, selection)
	home := t.TempDir()
	if _, _, err := InstallClaudeTranscript(transcript, home); err != nil {
		t.Fatalf("installing the transcript: %v", err)
	}
	projects := filepath.Join(home, claudeProjectsSubdir)
	verify := func(mutate func(*ClaudeTranscript)) StructureVerification {
		t.Helper()
		mutated := transcript
		mutated.Dispositions = append([]SelectionDisposition(nil), transcript.Dispositions...)
		mutated.Items = append([]TargetItem(nil), transcript.Items...)
		mutate(&mutated)
		verification, err := VerifyClaudeTranscriptStructure(context.Background(), projects, mutated,
			fixtureConfig(t))
		if err != nil {
			t.Fatalf("verifying the mutated document: %v", err)
		}
		return verification
	}
	unchanged := verify(func(*ClaudeTranscript) {})
	if unchanged.State != VerificationStateVerified || unchanged.Selection == nil {
		t.Fatalf("the unchanged artifact did not verify with its plan check: %+v", unchanged)
	}
	rowMutated := verify(func(mutated *ClaudeTranscript) { mutated.Dispositions[1].Items++ })
	if rowMutated.State != VerificationStateNotVerified || rowMutated.Selection == nil ||
		!containsInt(rowMutated.Selection.Mismatched, 1) {
		t.Errorf("a disposition row the file does not match verified as %+v, want a mismatch at 1",
			rowMutated)
	}
	itemMutated := verify(func(mutated *ClaudeTranscript) { mutated.Items[0].SourcePosition = 5 })
	if itemMutated.State != VerificationStateNotVerified || itemMutated.Selection == nil ||
		!containsInt(itemMutated.Selection.Mismatched, 5) {
		t.Errorf("an item attributed to an uncarried position verified as %+v, want a mismatch at 5",
			itemMutated)
	}
}

// containsInt reports whether values holds want.
func containsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// TestClaudeSelectedConversionPairsTheCodexProjectionGroupAsTheReadDid pins D6(a) at the occurrence the
// read records: the inherited Codex reader projects one multi-file apply_patch into one call row per file
// it names on one record, and folds the output onto that record. The seam links the output to the
// invocation that record holds (one unit), so the selected conversion writes one call and one result and
// counts the coalesced projection; a read whose facts are not carried leaves the output unpaired and the
// rows counted as two undischarged calls.
func TestClaudeSelectedConversionPairsTheCodexProjectionGroupAsTheReadDid(t *testing.T) {
	const callID = "call_patch_projection"
	const output = "Success. Updated config.go and policy.go"
	at := func(second int) time.Time { return time.Date(2026, 5, 6, 10, 30, second, 0, time.UTC) }
	source := func(readFrom string) Conversation {
		conversation := testConversation(
			Message{Ordinal: 0, Role: "assistant", Content: "the patch", Dialogue: "the patch",
				DialogueProjected: true, Timestamp: at(2),
				ToolCalls: []ToolCall{
					{ToolUseID: callID, Name: "apply_patch", InputJSON: `{"patch":"config.go policy.go"}`},
					{ToolUseID: callID, Name: "apply_patch", InputJSON: `{"patch":"config.go policy.go"}`},
				},
				ToolResults: []ToolResult{{ToolUseID: callID, ContentRaw: output,
					ContentSize: len(output)}}},
			Message{Ordinal: 1, Role: "assistant", Content: "done", Dialogue: "done",
				DialogueProjected: true, Timestamp: at(3)},
		)
		conversation.Source.Provider = codexProvider
		conversation.Fidelity = Fidelity{ReadFrom: readFrom}
		return conversation
	}

	selection, report, err := selectFrom(source(transcriptRead), "0-", false)
	if err != nil {
		t.Fatalf("selecting the projected call: %v", err)
	}
	if report.UnpairedToolResults.Count != 0 || report.CallsUndischarged.Count != 0 {
		t.Errorf("unpaired/undischarged = %+v/%+v, want the read's one invocation discharged",
			report.UnpairedToolResults, report.CallsUndischarged)
	}
	if len(selection.units) != 1 {
		t.Fatalf("the closure holds %d unit(s), want the read's one invocation", len(selection.units))
	}
	for _, decision := range selection.decisions {
		if decision.kind == occurrenceCall && decision.call == 1 && decision.planned != planOmit {
			t.Errorf("the projected second row's plan = %v, want omit: the unit's head is the one call",
				decision.planned)
		}
	}
	transcript := selectedClaudeTranscript(t, selection)
	if transcript.Carried.ToolCalls != 1 || transcript.Carried.ToolResults != 1 {
		t.Errorf("carried = %+v, want one call and its recorded output", transcript.Carried)
	}
	if loss := lossCount(t, transcript.Losses, "coalesced_tool_call_projections"); loss.Count != 1 {
		t.Errorf("coalesced_tool_call_projections = %+v, want the one projected row the writer coalesces",
			loss)
	}
	if !bytes.Contains(transcript.Data, []byte(output)) {
		t.Errorf("the transcript lost the recorded output:\n%s", transcript.Data)
	}

	// The negative arm: the same records read without the dialect's facts -- an archive projection states
	// no link here -- leave the output unpaired, so the result the read recorded is omitted.
	unpairedSelection, unpairedReport, err := selectFrom(source(archiveRead), "0-", false)
	if err != nil {
		t.Fatalf("selecting the uncharacterized read: %v", err)
	}
	if unpairedReport.UnpairedToolResults.Count != 1 || unpairedReport.CallsUndischarged.Count != 2 {
		t.Errorf("unpaired/undischarged = %+v/%+v, want the uncharacterized read's two rows and no link",
			unpairedReport.UnpairedToolResults, unpairedReport.CallsUndischarged)
	}
	unpaired := selectedClaudeTranscript(t, unpairedSelection)
	if bytes.Contains(unpaired.Data, []byte(output)) {
		t.Errorf("the uncharacterized read wrote the output it could not pair:\n%s", unpaired.Data)
	}

	// The committed Codex rollout carries the same shape through the carried reader: one apply_patch
	// touching two files, which the reader projects into two call rows on one record, with the output
	// folded onto that record. The seam must pair it as the read did, on the real bytes.
	patch := readFixtureConversation(t, codexPatchFixtureRef)
	rows, resultRows := 0, 0
	for _, message := range patch.Messages {
		rows += len(message.ToolCalls)
		resultRows += len(message.ToolResults)
	}
	if rows != 2 || resultRows != 1 {
		t.Fatalf("the patch fixture reads %d call row(s) and %d result(s): the case needs the reader's "+
			"two-row projection with its folded output", rows, resultRows)
	}
	patchSelection, patchReport, err := selectFrom(patch, "0-", false)
	if err != nil {
		t.Fatalf("selecting the patch fixture: %v", err)
	}
	if patchReport.UnpairedToolResults.Count != 0 || patchReport.CallsUndischarged.Count != 0 ||
		len(patchSelection.units) != 1 {
		t.Errorf("unpaired/undischarged/units = %+v/%+v/%d, want the read's one invocation discharged",
			patchReport.UnpairedToolResults, patchReport.CallsUndischarged, len(patchSelection.units))
	}
	patchTranscript := selectedClaudeTranscript(t, patchSelection)
	if patchTranscript.Carried.ToolCalls != 1 || patchTranscript.Carried.ToolResults != 1 {
		t.Errorf("the patch fixture's transcript carried %+v, want one call and its output",
			patchTranscript.Carried)
	}
}

// TestClaudeSelectedConversionPairsAResultWhoseAncestryTheWindowLeftOut pins D6(a)(e) on the ancestry
// shape: a result record whose recorded parent chain steps through a record the window excludes still
// pairs with the call the read answered, the call crosses as the counterpart the closure names, and the
// result's entry hangs off the call's record -- never off the entry before it on the reduced stream. The
// same records without the carried pairing have no unit, so the result vanishes and the conversion
// refuses rather than publish a half pair.
func TestClaudeSelectedConversionPairsAResultWhoseAncestryTheWindowLeftOut(t *testing.T) {
	const resultText = "the answered call's own output"
	at := func(second int) time.Time { return time.Date(2026, 5, 6, 10, 30, second, 0, time.UTC) }
	source := func(readFrom string) Conversation {
		conversation := testConversation(
			Message{Ordinal: 0, Role: "assistant", Content: "the call", Dialogue: "the call",
				DialogueProjected: true, SourceUUID: "a0", Timestamp: at(1),
				ToolCalls: []ToolCall{{ToolUseID: "call_x", Name: "shell",
					InputJSON: `{"command":"true"}`}}},
			// The step the window excludes: the result's recorded ancestry runs through it.
			Message{Ordinal: 1, Role: "assistant", Content: "the step", Dialogue: "the step",
				DialogueProjected: true, SourceUUID: "c1", SourceParentUUID: "a0", Timestamp: at(2)},
			Message{Ordinal: 2, Role: "user", SourceUUID: "d2", SourceParentUUID: "c1",
				Timestamp: at(3),
				ToolResults: []ToolResult{{ToolUseID: "call_x", ContentRaw: resultText,
					ContentSize: len(resultText)}}},
			Message{Ordinal: 3, Role: "assistant", Content: "after", Dialogue: "after",
				DialogueProjected: true, SourceUUID: "e3", SourceParentUUID: "d2", Timestamp: at(4)},
		)
		conversation.Source.Provider = codexProvider
		conversation.Fidelity = Fidelity{ReadFrom: readFrom}
		return conversation
	}

	selection, report, err := selectFrom(source(transcriptRead), "2", false)
	if err != nil {
		t.Fatalf("selecting the result record: %v", err)
	}
	if report.UnpairedToolResults.Count != 0 || len(selection.units) != 1 {
		t.Fatalf("unpaired = %+v, units = %d: want the read's pairing carried", report.UnpairedToolResults,
			len(selection.units))
	}
	if report.NecessitiesAdded.Count != 1 || report.NecessitiesAdded.Added[0] !=
		(SelectionNecessity{Ordinal: 0, PulledBy: 2}) {
		t.Errorf("necessities = %+v, want the call at ordinal 0 pulled in by the result at 2",
			report.NecessitiesAdded)
	}
	transcript := selectedClaudeTranscript(t, selection)
	if !bytes.Contains(transcript.Data, []byte(resultText)) {
		t.Fatalf("the transcript lost the result the read paired:\n%s", transcript.Data)
	}
	callUUID := ""
	for _, record := range decodeTranscript(t, transcript) {
		for _, block := range recordBlocks(record) {
			if block["type"] == "tool_use" && block["id"] == "call_x" {
				callUUID, _ = record["uuid"].(string)
			}
		}
	}
	if callUUID == "" {
		t.Fatalf("the transcript holds no tool_use for the carried call:\n%s", transcript.Data)
	}
	_, resultRecord := claudeRecordUUID(t, transcript.Data, resultText)
	if got := resultRecord["parentUuid"]; got != callUUID {
		t.Errorf("the result record hangs off %v, want the call's record %q: the read's pairing, not "+
			"the entry before it on the reduced stream", got, callUUID)
	}

	// The negative arm: without the carried pairing the same spec has no unit, the result is the
	// selection's unpaired omission, and the delivered record holds nothing the target can write.
	unpairedSelection, unpairedReport, err := selectFrom(source(archiveRead), "2", false)
	if err != nil {
		t.Fatalf("selecting the uncharacterized read: %v", err)
	}
	if unpairedReport.UnpairedToolResults.Count != 1 {
		t.Errorf("unpaired = %+v, want the uncharacterized read's one result", unpairedReport.UnpairedToolResults)
	}
	if _, err := ConvertSelectedToClaudeTranscript(unpairedSelection, ClaudeTargetOptions{
		CLIVersion: "9.9.9",
	}); !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("lowering the uncharacterized arm = %v, want ErrUnrepresentableSelection", err)
	}
}

// offLineBinding wraps one bound source and answers the read's membership for one record: the one seam
// question the source-direction omission asks. It models the state the synthetic case needs -- a read
// that states the record off its own line -- without adding a per-dialect inference to the binding.
type offLineBinding struct {
	boundSource
	handle recordHandle
}

func (b offLineBinding) onSourceLine(id recordHandle) (bool, bool) {
	if id == b.handle {
		return false, true
	}
	return b.boundSource.onSourceLine(id)
}

// TestClaudeSelectedConversionOmitsAnOffPathBranchRatherThanReparentItOntoTheBoundary pins D6(f) on the
// source-direction route: a delivered record the read establishes off its own line is omitted and counted
// under `inactive_branch_records`, and the record is never written as a child of the compaction boundary's
// synthesized summary entry. The records are held fixed: the only difference between the arms is the
// carried membership answer. Without it the record is written, and its `parentUuid` is the summary
// record's uuid -- the branch revived as post-compaction history.
//
// The shape is synthetic and declared: the carried Codex reader surfaces no per-record identity or
// branch verdict, so a Codex read cannot state this membership. The negative case exercises the lowering's
// contract exactly as 0018's synthetic boundary shape and 0020's flat-target refusal do.
func TestClaudeSelectedConversionOmitsAnOffPathBranchRatherThanReparentItOntoTheBoundary(t *testing.T) {
	at := func(second int) time.Time { return time.Date(2026, 5, 6, 10, 30, second, 0, time.UTC) }
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start",
			DialogueProjected: true, SourceUUID: "u0", Timestamp: at(0)},
		Message{Ordinal: 1, Role: "assistant", IsSystem: true, IsCompactBoundary: true,
			Content: "summary of the work", SourceUUID: "k1", SourceParentUUID: "u0", Timestamp: at(1)},
		Message{Ordinal: 2, Role: "assistant", Content: "the line continues",
			Dialogue: "the line continues", DialogueProjected: true, SourceUUID: "u2",
			SourceParentUUID: "k1", Timestamp: at(2)},
		// The branch the source's conversation left: its fork point is the boundary inside the window.
		Message{Ordinal: 3, Role: "assistant", Content: "the abandoned branch",
			Dialogue: "the abandoned branch", DialogueProjected: true, SourceUUID: "b3",
			SourceParentUUID: "k1", Timestamp: at(3)},
		Message{Ordinal: 4, Role: "assistant", Content: "the last word",
			Dialogue: "the last word", DialogueProjected: true, SourceUUID: "u4",
			SourceParentUUID: "k1", Timestamp: at(4)},
	)
	conversation.Source.Provider = codexProvider
	conversation.Fidelity = Fidelity{ReadFrom: transcriptRead}
	conversation.Branch = &BranchRead{Resolved: true}

	selection, _, err := selectFrom(conversation, "1,3", false)
	if err != nil {
		t.Fatalf("selecting the boundary and the branch: %v", err)
	}
	if len(selection.records) != 2 {
		t.Fatalf("the closure delivered %d record(s), want the two named", len(selection.records))
	}
	offLine := offLineBinding{boundSource: selection.binding, handle: selection.binding.recordHandles()[3]}
	selection.binding = offLine
	green := selectedClaudeTranscript(t, selection)
	if loss := lossCount(t, green.Losses, "inactive_branch_records"); loss.Count != 1 {
		t.Errorf("inactive_branch_records = %+v, want the one off-line record omitted", loss)
	}
	if bytes.Contains(green.Data, []byte("the abandoned branch")) {
		t.Errorf("the transcript holds the off-line record:\n%s", green.Data)
	}
	row := green.Dispositions[3]
	if row.Planned != "omit" || row.Disposition != "omitted" || row.Items != 0 ||
		len(row.Lost) != 1 || row.Lost[0] != "inactive_branch_records" {
		t.Errorf("row 3 = %+v, want a planned omit naming inactive_branch_records", row)
	}
	if !bytes.Contains(green.Data, []byte("summary of the work")) {
		t.Error("the transcript does not hold the boundary it carried")
	}

	// The negative arm: the same records and spec, with the binding's membership answer not carried. The
	// record is written, and the entry its source relation names is the boundary's summary record.
	redSelection, _, err := selectFrom(conversation, "1,3", false)
	if err != nil {
		t.Fatalf("selecting the same window without the carried membership: %v", err)
	}
	red := selectedClaudeTranscript(t, redSelection)
	if loss := lossCount(t, red.Losses, "inactive_branch_records"); loss.Count != 0 {
		t.Errorf("inactive_branch_records = %+v, want none without the carried answer", loss)
	}
	_, abandoned := claudeRecordUUID(t, red.Data, "the abandoned branch")
	summaryUUID := ""
	for _, record := range decodeTranscript(t, red) {
		if summary, _ := record["isCompactSummary"].(bool); summary {
			summaryUUID, _ = record["uuid"].(string)
		}
	}
	if summaryUUID == "" {
		t.Fatalf("the conversion wrote no summary record, so the negative case cannot name its node:\n%s",
			red.Data)
	}
	if got := abandoned["parentUuid"]; got != summaryUUID {
		t.Errorf("the abandoned record hangs off %v, want the synthesized summary %q: the omitted "+
			"branch is re-parented onto the boundary node", got, summaryUUID)
	}
}

// TestClaudeSelectedConversionTreatsAnOffLineFirstRecordAsTheStreamsPrefix pins the relation a child of
// the first delivered record takes when that record is omitted off-line: the written stream starts after
// it, so the child's place is the source's own cut at its start, not a parent this conversion invented.
func TestClaudeSelectedConversionTreatsAnOffLineFirstRecordAsTheStreamsPrefix(t *testing.T) {
	at := func(second int) time.Time { return time.Date(2026, 5, 6, 10, 30, second, 0, time.UTC) }
	conversation := testConversation(
		Message{Ordinal: 0, Role: "assistant", Content: "the first branch", Dialogue: "the first branch",
			DialogueProjected: true, SourceUUID: "a0", Timestamp: at(0)},
		Message{Ordinal: 1, Role: "user", Content: "the continuation", Dialogue: "the continuation",
			DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "a0", Timestamp: at(1)},
	)
	conversation.Source.Provider = codexProvider
	conversation.Fidelity = Fidelity{ReadFrom: transcriptRead}
	selection, _, err := selectFrom(conversation, "0-1", false)
	if err != nil {
		t.Fatalf("selecting the two records: %v", err)
	}
	selection.binding = offLineBinding{boundSource: selection.binding,
		handle: selection.binding.recordHandles()[0]}
	transcript := selectedClaudeTranscript(t, selection)
	if loss := lossCount(t, transcript.Losses, "unresolved_source_parents"); loss.Count != 0 {
		t.Errorf("unresolved_source_parents = %+v, want none: the child's parent is the omitted prefix",
			loss)
	}
	if !bytes.Contains(transcript.Data, []byte("the continuation")) {
		t.Errorf("the child record was not written:\n%s", transcript.Data)
	}
}

// TestClaudeSelectedConversionRefusesAUnitSplitByTheReadsLine pins the closure's pre-walk answer for a
// call and its result on opposite sides of the read's own line: neither side can cross truthfully, so
// the conversion refuses by name before writing rather than publish half a pair or revive the branch.
func TestClaudeSelectedConversionRefusesAUnitSplitByTheReadsLine(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "assistant", Content: "call", Dialogue: "call",
			DialogueProjected: true, SourceUUID: "a0",
			ToolCalls: []ToolCall{{ToolUseID: "toolu_split", Name: "Read"}}},
		Message{Ordinal: 1, Role: "user", SourceUUID: "r1",
			ToolResults: []ToolResult{{ToolUseID: "toolu_split", ContentRaw: "out", ContentSize: 3}}},
	)
	conversation.Source.Provider = codexProvider
	conversation.Fidelity = Fidelity{ReadFrom: transcriptRead}
	selection, _, err := selectFrom(conversation, "0-1", false)
	if err != nil {
		t.Fatalf("selecting the split unit: %v", err)
	}
	selection.binding = offLineBinding{boundSource: selection.binding,
		handle: selection.binding.recordHandles()[1]}
	_, err = ConvertSelectedToClaudeTranscript(selection, ClaudeTargetOptions{
		CLIVersion: "9.9.9",
		Now:        time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC),
	})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("the split unit's conversion error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "split by the read's own line") {
		t.Errorf("the refusal does not name the split: %v", err)
	}
}

// TestClaudeSelectedConversionRefusesARecordWhoseTextCannotBeCarried is D1's refusal arm: a delivered
// record whose own text has no truthful record here refuses the whole selection before installation,
// naming the record and the target, rather than writing its tool evidence while its words vanish.
func TestClaudeSelectedConversionRefusesARecordWhoseTextCannotBeCarried(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "start", Dialogue: "start",
			DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", IsSystem: true, Content: "a system notice",
			Dialogue: "a system notice"},
		Message{Ordinal: 2, Role: "assistant", Content: "the answer", Dialogue: "the answer",
			DialogueProjected: true},
	)
	conversation.Source.Provider = codexProvider
	conversation.Fidelity = Fidelity{ReadFrom: transcriptRead}
	selection, _, err := selectFrom(conversation, "0-2", false)
	if err != nil {
		t.Fatalf("selecting the records: %v", err)
	}
	_, err = ConvertSelectedToClaudeTranscript(selection, ClaudeTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "Claude Code") || !strings.Contains(err.Error(), "ordinal 1") {
		t.Errorf("the refusal %q does not name the target and the record", err)
	}
}

// TestClaudeSelectedConversionRefusesAClosedUnitOnACompactionBoundary pins the boundary's own limit on
// this route: the transcript's compaction pair carries the summary and no tool evidence, so a closed
// call/result unit recorded on a boundary record has no truthful place here. The whole selection refuses
// by name rather than publish the boundary while the unit it accounts for vanishes.
func TestClaudeSelectedConversionRefusesAClosedUnitOnACompactionBoundary(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "assistant", IsSystem: true, IsCompactBoundary: true,
			Content: "summary of the work",
			ToolCalls: []ToolCall{{ToolUseID: "call_boundary", Name: "shell",
				InputJSON: `{"command":"true"}`}},
			ToolResults: []ToolResult{{ToolUseID: "call_boundary", ContentRaw: "done",
				ContentSize: 4}}},
		Message{Ordinal: 1, Role: "assistant", Content: "after", Dialogue: "after",
			DialogueProjected: true},
	)
	conversation.Source.Provider = codexProvider
	conversation.Fidelity = Fidelity{ReadFrom: transcriptRead}
	selection, _, err := selectFrom(conversation, "0-", false)
	if err != nil {
		t.Fatalf("selecting the boundary record: %v", err)
	}
	if len(selection.units) != 1 {
		t.Fatalf("the closure holds %d unit(s), want the boundary record's one pair", len(selection.units))
	}
	_, err = ConvertSelectedToClaudeTranscript(selection, ClaudeTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection for the boundary's tool evidence", err)
	}
	if !strings.Contains(err.Error(), "recorded call") {
		t.Errorf("the refusal %q does not name the recorded invocation the boundary cannot hold", err)
	}
}

// TestCharacterizedReadAcceptsTheCodexRollout pins the provenance boundary the pair gate and the closure
// share: the Codex rollout's own read is characterized from goal 0021, while an archive projection of it
// and every other dialect stay unestablished.
func TestCharacterizedReadAcceptsTheCodexRollout(t *testing.T) {
	read := func(provider, readFrom string) Conversation {
		return Conversation{
			Source:   SourceIdentity{Provider: provider},
			Fidelity: Fidelity{ReadFrom: readFrom},
		}
	}
	if !characterizedRead(read(codexProvider, transcriptRead)) {
		t.Error("the Codex rollout's own read is not characterized")
	}
	if characterizedRead(read(codexProvider, archiveRead)) {
		t.Error("an archive projection of a Codex session is characterized")
	}
	if characterizedRead(read("pi", transcriptRead)) {
		t.Error("an uncharacterized provider's read is characterized")
	}
}
