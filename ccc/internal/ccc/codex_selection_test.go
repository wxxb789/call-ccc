package ccc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func selectedRollout(t *testing.T, conversation Conversation, spec string) (closedSelection, SelectionReport, CodexRollout) {
	t.Helper()
	selection, report, err := selectFrom(conversation, spec, false)
	if err != nil {
		t.Fatalf("selecting %q: %v", spec, err)
	}
	rollout, err := ConvertSelectedToCodexRollout(selection, CodexTargetOptions{
		CLIVersion: "9.9.9",
		Provider:   "stub-provider",
		Now:        time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("lowering %q: %v", spec, err)
	}
	return selection, report, rollout
}

// TestCodexSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest is D1/D2/D4's ordinary arm: the
// writer lowers the closure's records in the read's order, the excluded record's own text is absent
// from the artifact, the per-record table accounts for every record the read surfaced, and the
// installed artifact reads back through the inherited Codex reader as exactly those items.
func TestCodexSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	if len(conversation.Messages) < 5 {
		t.Fatalf("the fixture read %d record(s): the test needs a tail to exclude", len(conversation.Messages))
	}
	for index, message := range conversation.Messages {
		if message.Ordinal != index {
			t.Fatalf("the fixture's record %d has ordinal %d: the test's spec assumes the read's 0..n-1",
				index, message.Ordinal)
		}
	}
	spec := "0-3"
	selection, report, rollout := selectedRollout(t, conversation, spec)
	if report.Included.Count != 4 {
		t.Errorf("included = %+v, want the four records the spec names", report.Included)
	}
	if len(selection.units) != 1 {
		t.Errorf("the selection closed %d unit(s), want the fixture's one call/result pair", len(selection.units))
	}

	if len(rollout.Dispositions) != len(conversation.Messages) {
		t.Fatalf("%d disposition row(s) for %d source record(s): the table does not account for every record",
			len(rollout.Dispositions), len(conversation.Messages))
	}
	for position, row := range rollout.Dispositions {
		if row.Position != position || row.Ordinal != conversation.Messages[position].Ordinal {
			t.Errorf("row %d = position %d/ordinal %d, want the read's own %d/%d", position,
				row.Position, row.Ordinal, position, conversation.Messages[position].Ordinal)
		}
		wantEmitted := position <= 3
		if wantEmitted {
			if row.Planned != "emit" || row.Disposition != "emitted" || row.Items == 0 {
				t.Errorf("row %d = %+v, want an emitted planned record with at least one item", position, row)
			}
		} else if row.Planned != "omit" || row.Disposition != "omitted" || row.Items != 0 {
			t.Errorf("row %d = %+v, want an omitted planned record with no item", position, row)
		}
	}

	excluded := conversation.Messages[4]
	excludedText := dialogueOf(excluded).Text
	if excludedText == "" {
		t.Fatalf("the excluded record at 4 carries no dialogue text: %+v", excluded)
	}
	if bytes.Contains(rollout.Data, []byte(excludedText)) {
		t.Errorf("the artifact holds the excluded record's text %q", excludedText)
	}
	if !bytes.Contains(rollout.Data, []byte(dialogueOf(conversation.Messages[0]).Text)) {
		t.Errorf("the artifact does not hold the selected prompt")
	}
	if rollout.Carried.Messages != 2 || rollout.Carried.ToolCalls != 1 || rollout.Carried.ToolResults != 1 {
		t.Errorf("carried = %+v, want two messages and one call/result pair", rollout.Carried)
	}

	home := t.TempDir()
	if _, _, err := InstallCodexRollout(rollout, home); err != nil {
		t.Fatalf("installing the selected artifact: %v", err)
	}
	verify, err := VerifyCodexRolloutStructure(context.Background(),
		filepath.Join(home, codexSessionsSubdir), rollout, fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the selected artifact back: %v", err)
	}
	if verify.State != VerificationStateVerified {
		t.Fatalf("the installed selected artifact did not verify: %+v", verify)
	}
	if verify.Selection == nil {
		t.Fatalf("the selected artifact's verification carries no plan check: %+v", verify)
	}
	if verify.Selection.Records != len(rollout.Dispositions) ||
		verify.Selection.Emitted != verify.Selection.PlannedEmit ||
		verify.Selection.Omitted != verify.Selection.PlannedOmit ||
		len(verify.Selection.Mismatched) != 0 {
		t.Errorf("the plan check = %+v, want every planned row matched by the artifact", verify.Selection)
	}
}

// TestCodexSelectedConversionRefusesARecordWithNoTruthfulRepresentation is D1's refusal arm: a selected
// record the target cannot hold truthfully refuses the whole selection before installation, naming the
// record and the writer's own category, instead of emitting nothing and counting a loss.
func TestCodexSelectedConversionRefusesARecordWithNoTruthfulRepresentation(t *testing.T) {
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
		{
			name: "reasoning-only",
			match: func(message Message) bool {
				return len(message.ToolCalls) == 0 && len(message.ToolResults) == 0 &&
					strings.TrimSpace(message.Thinking) != "" && dialogueOf(message).Text == ""
			},
			category: "reasoning_text",
		},
	} {
		t.Run(arm.name, func(t *testing.T) {
			conversation := readFixtureConversation(t, claudeToolingFixtureRef)
			ordinal := -1
			for _, message := range conversation.Messages {
				if arm.match(message) {
					ordinal = message.Ordinal
					break
				}
			}
			if ordinal < 0 {
				t.Fatalf("the tooling fixture has no %s record", arm.name)
			}
			selection, _, err := selectFrom(conversation, fmt.Sprintf("%d", ordinal), false)
			if err != nil {
				t.Fatalf("selecting the %s record: %v", arm.name, err)
			}
			_, err = ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
			if !errors.Is(err, ErrUnrepresentableSelection) {
				t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
			}
			for _, want := range []string{fmt.Sprintf("ordinal %d", ordinal), arm.category, "refused"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal %q does not name %q", err, want)
				}
			}
		})
	}
}

// TestCodexSelectedConversionRefusesAClosedUnitWhoseResultCannotBeWritten pins the second half of D1:
// a record produces at least one item, but a closed unit's required result has no output text the
// target's field can hold, so the whole selection is refused rather than a half-unit installed.
func TestCodexSelectedConversionRefusesAClosedUnitWhoseResultCannotBeWritten(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "go"},
			{Ordinal: 1, Role: "assistant",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", InputJSON: `{"file":"x"}`}}},
			{Ordinal: 2, Role: "user",
				ToolResults: []ToolResult{{ToolUseID: "call_1", ContentDecoded: true}}},
		},
	}
	selection, report, err := selectFrom(conversation, "1", false)
	if err != nil {
		t.Fatalf("selecting the pair: %v", err)
	}
	if report.NecessitiesAdded.Count != 1 || len(selection.units) != 1 {
		t.Fatalf("the closure did not carry the pair: report %+v, units %+v", report, selection.units)
	}
	_, err = ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "output text") || !strings.Contains(err.Error(), "ordinal 2") {
		t.Errorf("the refusal does not name the result's record and the missing output: %q", err)
	}
}

// TestCodexSelectedConversionWritesOnlyTheClosure'sResults pins the plan's omit half: a result the
// read links to no call is counted by the selection and is not written into a selected artifact, even
// when its carrier record crosses for a linked result beside it.
func TestCodexSelectedConversionWritesOnlyTheClosureResults(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "go"},
			{Ordinal: 1, Role: "assistant",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read", InputJSON: `{"file":"x"}`}}},
			{Ordinal: 2, Role: "user",
				ToolResults: []ToolResult{
					{ToolUseID: "call_1", ContentRaw: "closed-output", ContentDecoded: true},
					{ToolUseID: "orphan", ContentRaw: "orphan-output", ContentDecoded: true},
				}},
		},
	}
	selection, report, err := selectFrom(conversation, "1", false)
	if err != nil {
		t.Fatalf("selecting the pair: %v", err)
	}
	if report.UnpairedToolResults.Count != 1 {
		t.Fatalf("unpaired results = %+v, want the one the read links to no call", report.UnpairedToolResults)
	}
	rollout, err := ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("lowering the pair: %v", err)
	}
	var results []TargetItem
	for _, item := range rollout.Items {
		if item.Kind == ItemToolResult {
			results = append(results, item)
		}
	}
	if len(results) != 1 || results[0].CallID != "call_1" || results[0].Text != "closed-output" {
		t.Errorf("written results = %+v, want only the closure's call_1 output", results)
	}
	if bytes.Contains(rollout.Data, []byte("orphan-output")) {
		t.Errorf("the artifact holds the unpaired result's text")
	}
}

// TestSelectionStructureTurnsRedWhenThePlanAndTheArtifactDisagree proves D2's plan check on the
// artifact it judges: a row the plan emitted must hold an item, and a row it omitted must hold none.
// The mutation edits only the plan, so the round-trip comparison still passes and only the selection
// block can report the disagreement.
func TestSelectionStructureTurnsRedWhenThePlanAndTheArtifactDisagree(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	_, _, rollout := selectedRollout(t, conversation, "0-3")
	home := t.TempDir()
	if _, _, err := InstallCodexRollout(rollout, home); err != nil {
		t.Fatalf("installing the selected artifact: %v", err)
	}
	sessions := filepath.Join(home, codexSessionsSubdir)
	verified, err := VerifyCodexRolloutStructure(context.Background(), sessions, rollout, fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the artifact back: %v", err)
	}
	if verified.State != VerificationStateVerified {
		t.Fatalf("the unmutated selected artifact did not verify: %+v", verified)
	}

	mutated := rollout
	mutated.Dispositions = append([]SelectionDisposition(nil), rollout.Dispositions...)
	mutated.Dispositions[0].Planned = "omit"
	plan, mismatched := selectionPlanCheck(mutated.Items, mutated.Dispositions)
	if len(mismatched) == 0 {
		t.Fatalf("the mutated plan matched every row: %+v", plan)
	}
	verification, err := VerifyCodexRolloutStructure(context.Background(), sessions, mutated, fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the artifact back against the mutated plan: %v", err)
	}
	if verification.State != VerificationStateNotVerified {
		t.Errorf("the mutated plan verified: %+v", verification)
	}
	if !strings.Contains(verification.Detail, "planned dispositions") {
		t.Errorf("the failure does not name the plan check: %q", verification.Detail)
	}
	if verification.Selection == nil || len(verification.Selection.Mismatched) == 0 {
		t.Errorf("the plan check did not report the mismatched position: %+v", verification.Selection)
	}

	broken := t.TempDir()
	brokenPath, _, err := InstallCodexRollout(rollout, broken)
	if err != nil {
		t.Fatalf("installing the broken arm: %v", err)
	}
	data, err := os.ReadFile(brokenPath)
	if err != nil {
		t.Fatalf("reading the installed arm: %v", err)
	}
	corrupted := bytes.ReplaceAll(data, []byte("I will read the retry policy first."),
		[]byte("a different answer"))
	if bytes.Equal(corrupted, data) {
		t.Fatalf("the installed arm does not hold the text the corruption replaces")
	}
	if err := os.WriteFile(brokenPath, corrupted, 0o600); err != nil {
		t.Fatalf("corrupting the installed arm: %v", err)
	}
	brokenVerification, err := VerifyCodexRolloutStructure(context.Background(),
		filepath.Join(broken, codexSessionsSubdir), rollout, fixtureConfig(t))
	if err != nil {
		t.Fatalf("reading the broken arm: %v", err)
	}
	if brokenVerification.State != VerificationStateNotVerified {
		t.Errorf("the broken arm verified: %+v", brokenVerification)
	}
	if brokenVerification.Selection != nil {
		t.Errorf("a failed read-back still answered a plan check: %+v", brokenVerification.Selection)
	}
}

// TestCodexSelectedConversionRefusesARecordWhoseTextCannotBeCarried is D1's text arm: a record that
// produces tool evidence but whose own text has no truthful Codex record is refused, not emitted with
// the text silently dropped.
func TestCodexSelectedConversionRefusesARecordWhoseTextCannotBeCarried(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "system", Content: "a system reminder",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read"}}},
		},
	}
	selection, _, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the system record: %v", err)
	}
	_, err = ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "own text") || !strings.Contains(err.Error(), "ordinal 0") {
		t.Errorf("the refusal does not name the record and its dropped text: %q", err)
	}
}

// TestCodexSelectedConversionRefusesACallTheWriterSkips pins the per-record call count: a compaction
// boundary is written as the target's compacted record and the unflagged writer does not walk its tool
// evidence, so a selected boundary carrying a call is refused rather than losing the call silently.
func TestCodexSelectedConversionRefusesACallTheWriterSkips(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", IsCompactBoundary: true, Content: "a summary",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read"}}},
		},
	}
	selection, _, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the boundary record: %v", err)
	}
	_, err = ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "recorded call") {
		t.Errorf("the refusal does not name the skipped call: %q", err)
	}
}

// TestCodexSelectedConversionRefusesAnEmptySelection pins the no-third-outcome rule at the artifact's
// own level: a selection whose every record is an empty container delivers nothing, and the conversion
// refuses rather than install a session with no history.
func TestCodexSelectedConversionRefusesAnEmptySelection(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{{Ordinal: 0, Role: "user"}},
	}
	selection, report, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the empty record: %v", err)
	}
	if len(selection.records) != 0 || report.Included.Count != 0 {
		t.Fatalf("the selection carried records: product %+v, report %+v", selection.records, report)
	}
	_, err = ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if !errors.Is(err, ErrUnrepresentableSelection) {
		t.Fatalf("error = %v, want ErrUnrepresentableSelection", err)
	}
	if !strings.Contains(err.Error(), "empty session") {
		t.Errorf("the refusal does not say why nothing is installed: %q", err)
	}
}

// TestCodexSelectedConversionCanonicalisesOneArgumentObject guards the check's spelling rule: the Codex
// writer holds the record's own bytes for an argument object while this route's Pi sibling compacts it,
// so a faithful record whose JSON carries insignificant whitespace must be accepted on both routes
// rather than refused for a spelling difference.
func TestCodexSelectedConversionCanonicalisesOneArgumentObject(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", Dialogue: "the call", DialogueProjected: true,
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read",
					InputJSON: `{ "file_path": "a" }`}}},
		},
	}
	selection, _, err := selectFrom(conversation, "0", false)
	if err != nil {
		t.Fatalf("selecting the call record: %v", err)
	}
	rollout, err := ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("lowering a faithful record whose argument object carries whitespace: %v", err)
	}
	if rollout.Carried.ToolCalls != 1 {
		t.Errorf("carried = %+v, want the recorded call", rollout.Carried)
	}
}

// TestCodexSelectedItemsMustBelongToTheSelection pins the independent item check: an item attributed to
// an omitted record, or one whose value the carried record does not hold, is refused even when the
// writer's own counts agree.
func TestCodexSelectedItemsMustBelongToTheSelection(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	selection, _, _ := selectedRollout(t, conversation, "0-3")
	if err := verifyItemsBelongToSelection(selection, []TargetItem{
		{Kind: ItemUser, Text: "anything", SourcePosition: len(conversation.Messages) - 1},
	}); err == nil {
		t.Errorf("an item attributed to an omitted record was accepted")
	}
	if err := verifyItemsBelongToSelection(selection, []TargetItem{
		{Kind: ItemUser, Text: "not the record's dialogue", SourcePosition: 0},
	}); err == nil {
		t.Errorf("an item whose text the carried record does not hold was accepted")
	}
	if err := verifyItemsBelongToSelection(selection, []TargetItem{
		{Kind: ItemAssistant, Text: dialogueOf(conversation.Messages[0]).Text, SourcePosition: 0},
	}); err == nil {
		t.Errorf("an assistant item for a user record's dialogue was accepted")
	}
	if err := verifyItemsBelongToSelection(selection, []TargetItem{
		{Kind: ItemToolResult, CallID: "call_1", Text: "an orphan", SourcePosition: 3},
	}); err == nil {
		t.Errorf("an unplanned result was accepted")
	}

	unpaired := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "go"},
			{Ordinal: 1, Role: "assistant",
				ToolCalls: []ToolCall{{ToolUseID: "call_1", Name: "Read"}}},
			{Ordinal: 2, Role: "user",
				ToolResults: []ToolResult{
					{ToolUseID: "call_1", ContentRaw: "closed-output", ContentDecoded: true},
					{ToolUseID: "orphan", ContentRaw: "orphan-output", ContentDecoded: true},
				}},
		},
	}
	unpairedSelection, _, err := selectFrom(unpaired, "1", false)
	if err != nil {
		t.Fatalf("selecting the pair: %v", err)
	}
	if err := verifyItemsBelongToSelection(unpairedSelection, []TargetItem{
		{Kind: ItemToolResult, CallID: "orphan", Text: "orphan-output", SourcePosition: 2},
	}); err == nil {
		t.Errorf("an unpaired result on a carried record was accepted as a unit result")
	}

	twoCalls := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant",
				ToolCalls: []ToolCall{
					{ToolUseID: "call_a", Name: "Read", InputJSON: `{"file":"a"}`},
					{ToolUseID: "call_b", Name: "Read", InputJSON: `{"file":"b"}`},
				}},
			{Ordinal: 1, Role: "user",
				ToolResults: []ToolResult{
					{ToolUseID: "call_a", ContentRaw: "a-output", ContentDecoded: true},
					{ToolUseID: "call_b", ContentRaw: "b-output", ContentDecoded: true},
				}},
		},
	}
	twoCallSelection, _, err := selectFrom(twoCalls, "0", false)
	if err != nil {
		t.Fatalf("selecting the two-call pair: %v", err)
	}
	callA := TargetItem{Kind: ItemToolCall, CallID: "call_a", ToolName: "Read",
		InputJSON: `{"file":"a"}`, SourcePosition: 0}
	if err := verifyItemsBelongToSelection(twoCallSelection, []TargetItem{callA, callA}); err == nil {
		t.Errorf("a duplicated call substituted for the second recorded call was accepted")
	}
	resultA := TargetItem{Kind: ItemToolResult, CallID: "call_a", Text: "a-output", SourcePosition: 1}
	if err := verifyItemsBelongToSelection(twoCallSelection, []TargetItem{resultA, resultA}); err == nil {
		t.Errorf("a duplicated result substituted for the second closed result was accepted")
	}
}

// TestTheEngineRefusesASelectionOverAnArchiveRead pins the read-dependent refusal: the closure's facts
// exist only for the characterized transcript read, so an archive projection is refused after the read
// and before anything is written.
func TestTheEngineRefusesASelectionOverAnArchiveRead(t *testing.T) {
	reads := &archiveCoreReads{}
	spec := "0"
	home := t.TempDir()
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:          Ref{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID},
		Target:       TargetCodex,
		Selection:    &spec,
		Reader:       reads,
		Config:       fixtureConfig(t),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
	})
	if !errors.Is(err, ErrSelectionSourceUnsupported) {
		t.Fatalf("error = %v, want ErrSelectionSourceUnsupported", err)
	}
	if IsSelectionRefusal(err) {
		t.Errorf("a read-dependent refusal was classified as a usage error")
	}
	files, walkErr := os.ReadDir(home)
	if walkErr != nil {
		t.Fatalf("reading the target home: %v", walkErr)
	}
	if len(files) != 0 {
		t.Errorf("the refused run wrote %d entr(ies) under the target home", len(files))
	}
}

// archiveCoreReads answers one archive projection of the characterized source.
type archiveCoreReads struct{}

func (archiveCoreReads) Read(context.Context, Ref) (Conversation, error) {
	return Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: claudeFixtureRef.ID},
		Fidelity: Fidelity{ReadFrom: archiveRead},
		Messages: []Message{{Ordinal: 0, Role: "user", Content: "from the archive"}},
	}, nil
}

// TestSelectedConversionReportAccountsForEverySourceRecord is D4's end-to-end arm: a dry run converts
// and reads the selected artifact back offline, and its report carries the selection's classes, the
// per-record table for every record the read surfaced, and the structural plan check on the artifact.
func TestSelectedConversionReportAccountsForEverySourceRecord(t *testing.T) {
	conversation := readFixtureConversation(t, claudeFixtureRef)
	spec := "0-3"
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          claudeFixtureRef,
		Target:       TargetCodex,
		Selection:    &spec,
		Config:       fixtureConfig(t),
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
		DryRun:       true,
		Verify:       VerifyNone,
	})
	if err != nil {
		t.Fatalf("the selected dry run failed: %v", err)
	}
	if result.Conversion.State != ConversionStateConverted {
		t.Fatalf("conversion state = %q, want %q", result.Conversion.State, ConversionStateConverted)
	}
	if result.Conversion.Selection == nil {
		t.Fatalf("the report carries no selection block: %+v", result.Conversion)
	}
	if got := result.Conversion.Selection.Included.Count; got != 4 {
		t.Errorf("included count = %d, want the four named records", got)
	}
	if len(result.Conversion.Dispositions) != len(conversation.Messages) {
		t.Errorf("%d disposition row(s) for %d source record(s)", len(result.Conversion.Dispositions),
			len(conversation.Messages))
	}
	for position, row := range result.Conversion.Dispositions {
		if row.Position != position {
			t.Errorf("row %d names position %d", position, row.Position)
		}
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("the selected artifact did not verify offline: %+v", result.Verification.Structure)
	}
	if result.Verification.Structure.Selection == nil {
		t.Fatalf("the structure block carries no plan check: %+v", result.Verification.Structure)
	}
	if result.Verification.Structure.Selection.Records != len(result.Conversion.Dispositions) {
		t.Errorf("the plan check counted %d record(s), the report %d",
			result.Verification.Structure.Selection.Records, len(result.Conversion.Dispositions))
	}
}

// TestCodexSelectedConversionUsesBoundMembershipNotTheLineWalk pins the 0009b boundary: a linear
// fallback leaves membership unestablished, and the selected lowering must not reconstruct an inactive
// sibling from the projected parent graph (the unflagged line walk) and refuse a record the read
// surfaced. The earlier sibling is selected and must be emitted.
func TestCodexSelectedConversionUsesBoundMembershipNotTheLineWalk(t *testing.T) {
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, Cwd: "/work/project"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Branch:   &BranchRead{Resolved: false},
		Messages: []Message{
			{Ordinal: 0, Role: "user", Content: "root", SourceUUID: "root"},
			{Ordinal: 1, Role: "assistant", Content: "earlier", SourceUUID: "b", SourceParentUUID: "root"},
			{Ordinal: 2, Role: "assistant", Content: "later", SourceUUID: "c", SourceParentUUID: "root"},
		},
	}
	selection, _, err := selectFrom(conversation, "1", false)
	if err != nil {
		t.Fatalf("selecting the earlier sibling: %v", err)
	}
	rollout, err := ConvertSelectedToCodexRollout(selection, CodexTargetOptions{CLIVersion: "9.9.9"})
	if err != nil {
		t.Fatalf("the selected lowering reconstructed an inactive sibling: %v", err)
	}
	if rollout.Carried.Messages != 1 {
		t.Errorf("carried %d message(s), want the one selected record", rollout.Carried.Messages)
	}
	if len(rollout.Dispositions) != 3 || rollout.Dispositions[1].Disposition != "emitted" {
		t.Errorf("dispositions = %+v, want the selected record at position 1 emitted", rollout.Dispositions)
	}
}
