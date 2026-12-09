package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

type summaryRouteCase struct {
	name   string
	ref    Ref
	target string
	source string
}

func summaryRouteCases() []summaryRouteCase {
	claudeSource := "claude/-home-user-code-compaction/" + claudeCompactionFixtureRef.ID + ".jsonl"
	cases := make([]summaryRouteCase, 0, 5)
	for _, target := range []string{TargetCodex, TargetPi, TargetOMP, TargetOpenCode} {
		cases = append(cases, summaryRouteCase{
			name: "claude-to-" + target, ref: claudeCompactionFixtureRef, target: target, source: claudeSource,
		})
	}
	return append(cases, summaryRouteCase{
		name: "codex-to-claude", ref: codexCompactionFixtureRef, target: TargetClaude,
		source: "codex/2026/05/08/rollout-2026-05-08T08-45-00-" + codexCompactionFixtureRef.ID + ".jsonl",
	})
}

func runSummaryRoute(
	t *testing.T, home string, item summaryRouteCase, mutate func(*ContinueOptions),
) (ContinueResult, []byte) {
	t.Helper()
	style := SummaryStyleEvidence
	options := ContinueOptions{
		Ref: item.ref, Target: item.target, Config: fixtureConfig(t), TargetHome: home,
		TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	}
	if mutate != nil {
		mutate(&options)
	}
	result, err := Continue(context.Background(), options)
	if err != nil {
		t.Fatalf("%s: continuing: %v", item.name, err)
	}
	if result.Installation.State != InstallationStateInstalled {
		t.Fatalf("%s: installation = %+v", item.name, result.Installation)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("%s: reading the installed session: %v", item.name, err)
	}
	return result, data
}

func TestSummaryLowersEverySeamRouteAndKeepsTheSourceIntact(t *testing.T) {
	stubOpenCodeImporter(t)
	digests := map[string]string{}
	replaceMode := SummaryModeReplace
	for _, item := range summaryRouteCases() {
		t.Run(item.name, func(t *testing.T) {
			sourcePath := fixturePath(t, item.source)
			before := hashFile(t, sourcePath)
			home := t.TempDir()
			prepend, prependBytes := runSummaryRoute(t, home, item, nil)
			replace, replaceBytes := runSummaryRoute(t, home, item, func(options *ContinueOptions) {
				options.SummaryMode = &replaceMode
			})
			for _, run := range []struct {
				label  string
				result ContinueResult
				bytes  []byte
			}{{"prepend", prepend, prependBytes}, {"replace", replace, replaceBytes}} {
				summary := run.result.Conversion.Summary
				if summary == nil {
					t.Fatalf("%s: no summary block", run.label)
				}
				if summary.Schema != SummarySchema || summary.Origin != SummaryOriginGenerated ||
					summary.Style != SummaryStyleEvidence {
					t.Errorf("%s: summary report = %+v", run.label, summary)
				}
				if len(summary.SourceRecordsSHA256) != 64 || len(summary.SummarySHA256) != 64 {
					t.Errorf("%s: digests are not full: %+v", run.label, summary)
				}
				if run.result.Verification.Structure.State != VerificationStateVerified {
					t.Errorf("%s: structure = %+v", run.label, run.result.Verification.Structure)
				}
				if run.result.Installation.SourceCheckState != SourceCheckUnchanged {
					t.Errorf("%s: source check = %q", run.label, run.result.Installation.SourceCheckState)
				}
				if !bytes.Contains(run.bytes, []byte("[ccc:summary schema=ccc-summary/v1")) {
					t.Errorf("%s: installed artifact carries no summary marker", run.label)
				}
				reconcileSummaryDispositions(t, run.result)
				if lossCount, disposition, ok := summaryLoss(run.result, summaryLossContextAdded); !ok ||
					disposition != DispositionCarriedWithCaveat || lossCount != 1 {
					t.Errorf("%s: summary_context_added = %d, %v", run.label, lossCount, ok)
				}
				if hashFile(t, sourcePath) != before {
					t.Errorf("%s: the source session changed", run.label)
				}
			}
			if prepend.Conversion.Summary.Mode != SummaryModePrepend ||
				len(prepend.Conversion.Summary.ReplacedRegions) != 0 {
				t.Errorf("prepend report = %+v", prepend.Conversion.Summary)
			}
			if replace.Conversion.Summary.Mode != SummaryModeReplace ||
				replace.Conversion.Summary.Totals.RecordsReplaced == 0 {
				t.Errorf("replace report = %+v", replace.Conversion.Summary)
			}
			if replaceCount, disposition, ok := summaryLoss(replace, summaryLossReplaced); !ok ||
				disposition != DispositionNarrowed ||
				replaceCount != replace.Conversion.Summary.Totals.RecordsReplaced {
				t.Errorf("summarized_records_replaced = %d, %v", replaceCount, ok)
			}
			if item.target != TargetClaude {
				digests[item.target] = prepend.Conversion.Summary.SourceRecordsSHA256 + ":" +
					prepend.Conversion.Summary.SummarySHA256
			}
		})
	}
	first := ""
	for target, digest := range digests {
		if first == "" {
			first = digest
			continue
		}
		if digest != first {
			t.Errorf("the %s route produced different summary digests than the others", target)
		}
	}
}

// Withheld bookkeeping, sidechain, and non-assistant trace-only rows must preserve unflagged loss counts.
func TestSummaryWithheldRecordsAreCountedLikeTheUnflaggedRunOnEverySeamRoute(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true},
		Message{Ordinal: 1, Role: "system", Content: "bookkeeping text", Model: "claude-test-1"},
		Message{Ordinal: 2, Role: "tool", Content: "tool-role text"},
		Message{Ordinal: 3, Role: "narrator", Content: "vendor note"},
		Message{Ordinal: 4, Role: "system", IsSidechain: true, Content: "subagent note"},
		Message{Ordinal: 5, Role: "assistant", Dialogue: "hi", DialogueProjected: true},
		Message{Ordinal: 6, Role: "user", Thinking: "the user row's trace", DialogueProjected: true},
		Message{Ordinal: 7, Role: "tool", Thinking: "the tool row's trace", DialogueProjected: true},
		Message{Ordinal: 8, Role: "system", Thinking: "the system row's trace", DialogueProjected: true},
		Message{Ordinal: 9, Role: "user", Content: " ", Thinking: "the blank-text row's trace"},
	)
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	for _, target := range []string{TargetCodex, TargetClaude, TargetPi, TargetOMP, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("resolving %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("converting without a summary: %v", err)
			}
			style := SummaryStyleBrief
			run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
			})
			if err != nil {
				t.Fatalf("summarizing: %v", err)
			}
			selected, err := route.ConvertSelected(*run.selection, in)
			if err != nil {
				t.Fatalf("lowering the summary's selection (want no ErrUnrepresentableSelection): %v", err)
			}
			compared := []string{
				"system_records", "tool_role_messages", "unclassified_role_messages",
				"sidechain_messages", "whitespace_only_dialogue",
			}
			if target == TargetCodex || target == TargetClaude {
				// No trace row exists in either format, so even the user role's trace is counted as
				// reasoning_text and its empty record as empty_user_messages.
				compared = append(compared, "reasoning_text", "empty_user_messages")
			} else {
				compared = append(compared, "non_assistant_reasoning")
			}
			if target == TargetClaude {
				compared = append(compared, "message_model_attribution")
			}
			for _, category := range compared {
				got := lossCount(t, selected.Losses, category)
				want := lossCount(t, unflagged.Losses, category)
				if want.Count == 0 {
					t.Errorf("the unflagged run states no %s omission, so the case proves nothing",
						category)
				}
				if got.Count != want.Count {
					t.Errorf("%s = %d with the summary, %d unflagged; the summary erased the omission",
						category, got.Count, want.Count)
				}
			}
		})
	}
}

func TestSummaryReplacePullsAClosureCounterpartOnEverySeamRoute(t *testing.T) {
	stubOpenCodeImporter(t)
	replaceMode := SummaryModeReplace
	for _, item := range summaryRouteCases() {
		t.Run(item.name, func(t *testing.T) {
			home := t.TempDir()
			found := false
			for keep := 0; keep <= 8 && !found; keep++ {
				value := keep
				result, _ := runSummaryRoute(t, home, item, func(options *ContinueOptions) {
					options.SummaryMode = &replaceMode
					options.SummaryKeepRecent = &value
				})
				summary := result.Conversion.Summary
				if len(summary.RetainedClosureRegions) == 0 {
					continue
				}
				found = true
				for _, region := range summary.RetainedClosureRegions {
					parsed, err := parseSelectionRegion(region)
					if err != nil {
						t.Fatalf("closure region %q cannot be read: %v", region, err)
					}
					if !retainedRegionsName(summary.RetainedRegions, parsed.first) {
						t.Errorf("closure ordinal %d is not in retained regions %v",
							parsed.first, summary.RetainedRegions)
					}
				}
				if result.Verification.Structure.State != VerificationStateVerified {
					t.Errorf("closure run structure = %+v", result.Verification.Structure)
				}
				reconcileSummaryDispositions(t, result)
			}
			if found {
				return
			}
			if fixtureHasCrossRecordPair(t, item) {
				t.Error("no keep-recent count split a recorded call↔result pair")
			}
		})
	}
}

func reconcileSummaryDispositions(t *testing.T, result ContinueResult) {
	t.Helper()
	if result.Conversion.Summary == nil {
		t.Fatal("no summary report")
	}
	rows := result.Conversion.Dispositions
	if len(rows) != result.Source.Counts.Messages {
		t.Errorf("disposition rows = %d, want %d", len(rows), result.Source.Counts.Messages)
	}
	counts := map[string]int{}
	for _, row := range rows {
		if row.Summary == "" {
			t.Errorf("row %d has no summary disposition", row.Position)
			continue
		}
		switch row.Summary {
		case SummaryDispositionSummarizedKept, SummaryDispositionSummarizedReplaced,
			SummaryDispositionRetained, SummaryDispositionOmitted:
		default:
			t.Errorf("row %d names summary disposition %q", row.Position, row.Summary)
		}
		counts[row.Summary]++
	}
	summary := result.Conversion.Summary
	if counts[SummaryDispositionSummarizedKept]+counts[SummaryDispositionSummarizedReplaced] !=
		summary.Totals.RecordsSummarized {
		t.Errorf("summarized rows = %d, totals = %d",
			counts[SummaryDispositionSummarizedKept]+counts[SummaryDispositionSummarizedReplaced],
			summary.Totals.RecordsSummarized)
	}
	if counts[SummaryDispositionRetained] != summary.Totals.RecordsRetained {
		t.Errorf("retained rows = %d, totals = %d", counts[SummaryDispositionRetained],
			summary.Totals.RecordsRetained)
	}
	if counts[SummaryDispositionSummarizedReplaced] != summary.Totals.RecordsReplaced {
		t.Errorf("replaced rows = %d, totals = %d", counts[SummaryDispositionSummarizedReplaced],
			summary.Totals.RecordsReplaced)
	}
}

func summaryLoss(result ContinueResult, category string) (int, string, bool) {
	for _, loss := range result.Conversion.Losses {
		if loss.Category == category {
			return loss.Count, loss.Disposition, true
		}
	}
	return 0, "", false
}

func retainedRegionsName(regions []string, ordinal int) bool {
	for _, spell := range regions {
		parsed, err := parseSelectionRegion(spell)
		if err == nil && parsed.names(ordinal) {
			return true
		}
	}
	return false
}

func fixtureHasCrossRecordPair(t *testing.T, item summaryRouteCase) bool {
	t.Helper()
	reader := NewSourceReader(fixtureConfig(t))
	conversation, err := reader.Read(context.Background(), item.ref)
	if err != nil {
		t.Fatalf("%s: reading the source: %v", item.name, err)
	}
	binding := keepAll(conversation)
	handles := binding.recordHandles()
	positionOf := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		positionOf[handle] = index
	}
	for position, handle := range handles {
		bound, held := binding.record(handle)
		if !held {
			t.Fatalf("%s: binding gap", item.name)
		}
		for _, result := range bound.results {
			facts, held := binding.result(result)
			if !held {
				t.Fatalf("%s: binding gap", item.name)
			}
			if facts.Linked && positionOf[facts.Call.Record] != position {
				return true
			}
		}
	}
	return false
}

func TestSummaryComposesWithSelectionAndCompaction(t *testing.T) {
	selection := "0-"
	compact := CompactionPolicyLight
	result, _ := runSummaryRoute(t, t.TempDir(),
		summaryRouteCase{name: "claude-to-codex", ref: claudeCompactionFixtureRef, target: TargetCodex},
		func(options *ContinueOptions) {
			options.Selection = &selection
			options.Compact = &compact
		})
	if result.Conversion.Selection == nil || result.Conversion.Compaction == nil ||
		result.Conversion.Summary == nil {
		t.Fatalf("the three transforms did not all report: %+v", result.Conversion)
	}
	reconcileSummaryDispositions(t, result)
	for _, row := range result.Conversion.Dispositions {
		if row.Compaction == "" {
			t.Errorf("row %d lost its compaction disposition", row.Position)
		}
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v", result.Verification.Structure)
	}
}

func TestSummaryNamesNotApplicableRegionsWithoutRevivingThem(t *testing.T) {
	selection := "0-2"
	regions := "0-7"
	replaced := SummaryModePrepend
	result, data := runSummaryRoute(t, t.TempDir(),
		summaryRouteCase{name: "claude-to-codex", ref: claudeCompactionFixtureRef, target: TargetCodex},
		func(options *ContinueOptions) {
			options.Selection = &selection
			options.SummaryRegions = &regions
			options.SummaryMode = &replaced
		})
	summary := result.Conversion.Summary
	if summary.NotApplicable == nil || summary.NotApplicable.Count == 0 {
		t.Fatalf("not-applicable regions = %+v", summary.NotApplicable)
	}
	if !strings.Contains(string(data), "ordinals=0-3") {
		t.Errorf("summary record does not name its covered regions")
	}
	if strings.Contains(string(data), "Now name the file that holds the attempt limit") {
		t.Error("a --select-excluded record was revived in the target")
	}
}

func summaryCompactionConversation() Conversation {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start the retry work", DialogueProjected: true,
			SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "the retry policy allows four attempts",
			DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", IsSystem: true, IsCompactBoundary: true,
			Content: "compacted: the retry work so far", SourceUUID: "b2", SourceParentUUID: "a1"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "after the compaction", DialogueProjected: true,
			SourceUUID: "a3", SourceParentUUID: "b2"},
		Message{Ordinal: 4, Role: "user", Dialogue: "keep going", DialogueProjected: true,
			SourceUUID: "u4", SourceParentUUID: "a3"},
	)
	read.Source.Cwd = "/work/example"
	return read
}

// Resumed targets rebuild context from the last compaction boundary, so the handoff must follow it on the leaf branch.
func TestSummaryHandoffFollowsTheLastCompactionBoundary(t *testing.T) {
	read := summaryCompactionConversation()
	arms := []struct {
		name string
		mode string
		keep int
	}{
		{name: SummaryModePrepend},
		{name: SummaryModeReplace, mode: SummaryModeReplace, keep: 3},
	}
	for _, target := range []string{TargetCodex, TargetClaude, TargetPi, TargetOMP, TargetOpenCode} {
		for _, arm := range arms {
			t.Run(target+"-"+arm.name, func(t *testing.T) {
				style := SummaryStyleBrief
				options := ContinueOptions{
					Ref:     Ref{Provider: read.Source.Provider, ID: read.Source.SessionID},
					Target:  target,
					Summary: &style,
				}
				if arm.mode != "" {
					mode, keep := arm.mode, arm.keep
					options.SummaryMode, options.SummaryKeepRecent = &mode, &keep
				}
				run, err := runSummary(read, read, nil, "", options)
				if err != nil {
					t.Fatalf("summarizing (%s): %v", arm.name, err)
				}
				boundary, handoff := -1, -1
				for index, message := range run.conversation.Messages {
					if message.IsCompactBoundary {
						boundary = index
					}
					if message.Ordinal < 0 {
						handoff = index
					}
				}
				if boundary < 0 {
					t.Fatalf("the retained stream dropped the compaction boundary")
				}
				if handoff <= boundary {
					t.Fatalf("the handoff sits at %d, ahead of the boundary at %d", handoff, boundary)
				}
				if handoff+1 < len(run.conversation.Messages) {
					next := run.conversation.Messages[handoff+1]
					if want := run.conversation.Messages[handoff].SourceUUID; next.SourceParentUUID != want {
						t.Errorf("the record after the handoff names parent %q, want the handoff %q",
							next.SourceParentUUID, want)
					}
				}
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("resolving %q: %v", target, err)
				}
				converted, err := route.ConvertSelected(*run.selection,
					targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)})
				if err != nil {
					t.Fatalf("lowering the summary: %v", err)
				}
				items := summaryTargetItems(t, converted)
				boundaryItem, handoffItem := -1, -1
				for index, item := range items {
					switch {
					case item.Kind == ItemCompactionBoundary:
						boundaryItem = index
					case item.Kind == ItemUser && strings.Contains(item.Text, "[ccc:summary schema="):
						handoffItem = index
					}
				}
				if boundaryItem < 0 || handoffItem < 0 {
					t.Fatalf("the target holds boundary at %d and handoff at %d", boundaryItem, handoffItem)
				}
				if handoffItem < boundaryItem {
					t.Errorf("the handoff item at %d arrives ahead of the boundary item at %d",
						handoffItem, boundaryItem)
				}
				if target == TargetCodex || target == TargetOpenCode {
					return
				}
				chain := summaryLeafChain(t, summaryTreeEntries(t, target, converted.Data))
				leafHandoff, leafBoundary := -1, -1
				for index, entry := range chain {
					if leafHandoff < 0 && strings.Contains(entry.line, "[ccc:summary schema=") {
						leafHandoff = index
					}
					if summaryEntryBoundary(target, entry.line) {
						leafBoundary = index
					}
				}
				if leafHandoff < 0 || leafBoundary < 0 {
					t.Fatalf("the leaf's own chain holds handoff at %d and boundary at %d",
						leafHandoff, leafBoundary)
				}
				if leafHandoff > leafBoundary {
					t.Errorf("the leaf's chain reads boundary %d then handoff %d; a resume keeps only the "+
						"handoff's successors", leafBoundary, leafHandoff)
				}
			})
		}
	}
}

func summaryTargetItems(t *testing.T, converted convertedTarget) []TargetItem {
	t.Helper()
	switch raw := converted.Raw.(type) {
	case CodexRollout:
		return raw.Items
	case ClaudeTranscript:
		return raw.Items
	case PiSession:
		return raw.Items
	case OpenCodeSession:
		return raw.Items
	}
	t.Fatalf("the route answered %T, which holds no target items", converted.Raw)
	return nil
}

type summaryTreeEntry struct {
	id     string
	parent string
	line   string
}

func summaryTreeEntries(t *testing.T, target string, data []byte) []summaryTreeEntry {
	t.Helper()
	var entries []summaryTreeEntry
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var fields struct {
			ID         string  `json:"id"`
			ParentID   *string `json:"parentId"`
			UUID       string  `json:"uuid"`
			ParentUUID *string `json:"parentUuid"`
		}
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			t.Fatalf("the installed %s session holds a line that is not a JSON record: %v", target, err)
		}
		entry := summaryTreeEntry{id: fields.ID, line: line}
		if fields.ParentID != nil {
			entry.parent = *fields.ParentID
		}
		if target == TargetClaude {
			entry.id = fields.UUID
			entry.parent = ""
			if fields.ParentUUID != nil {
				entry.parent = *fields.ParentUUID
			}
		}
		if entry.id == "" {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func summaryLeafChain(t *testing.T, entries []summaryTreeEntry) []summaryTreeEntry {
	t.Helper()
	if len(entries) == 0 {
		t.Fatal("the installed session holds no entry")
	}
	byID := make(map[string]summaryTreeEntry, len(entries))
	for _, entry := range entries {
		byID[entry.id] = entry
	}
	chain := make([]summaryTreeEntry, 0, len(entries))
	entry := entries[len(entries)-1]
	for steps := 0; steps <= len(entries); steps++ {
		chain = append(chain, entry)
		parent, held := byID[entry.parent]
		if entry.parent == "" || !held {
			break
		}
		entry = parent
	}
	return chain
}

func summaryEntryBoundary(target, line string) bool {
	if target == TargetClaude {
		return strings.Contains(line, `"subtype":"compact_boundary"`) ||
			strings.Contains(line, `"isCompactSummary":true`)
	}
	return strings.Contains(line, `"type":"compaction"`)
}

// Claude drops plaintext reasoning, so Codex reasoning-only rows must be withheld instead of aborting conversion.
func TestSummaryKeepsAReasoningOnlyCodexRowOutOfClaudesRequiredStream(t *testing.T) {
	const trace = "The budget constant is the one to cite."
	fixture := fixturePath(t, filepath.Join("codex", "2026", "05", "08",
		"rollout-2026-05-08T08-45-00-"+codexCompactionFixtureRef.ID+".jsonl"))
	destination := filepath.Join("2026", "05", "08",
		"rollout-2026-05-08T08-45-00-"+codexCompactionFixtureRef.ID+".jsonl")
	cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentCodex, fixture, destination)
	appendGrowth(t, sourcePath, "codex-reasoning-only.jsonl")

	conversation, err := NewSourceReader(cfg).Read(context.Background(), codexCompactionFixtureRef)
	if err != nil {
		t.Fatalf("reading the grown rollout: %v", err)
	}
	reasoningRows := 0
	for _, message := range conversation.Messages {
		if message.DialogueProjected && message.Dialogue == "" && len(message.ToolCalls) == 0 &&
			len(message.ToolResults) == 0 && strings.TrimSpace(message.Thinking) == trace {
			reasoningRows++
		}
	}
	if reasoningRows != 1 {
		t.Fatalf("the grown rollout holds %d reasoning-only row(s) carrying %q, want 1",
			reasoningRows, trace)
	}

	handoff := filepath.Join(t.TempDir(), "handoff.md")
	handoffBody := "Resume the retry work: four attempts, 120 seconds per session.\n"
	if err := os.WriteFile(handoff, []byte(handoffBody), 0o600); err != nil {
		t.Fatalf("writing the handoff file: %v", err)
	}
	home, _ := claudeTargetHome(t)
	run := func(t *testing.T, name string, mutate func(*ContinueOptions)) (ContinueResult, []byte) {
		t.Helper()
		options := ContinueOptions{
			Ref: codexCompactionFixtureRef, Target: TargetClaude, Config: cfg, TargetHome: home,
			TargetBinary: missingTargetBinary, Verify: VerifyNone,
		}
		if mutate != nil {
			mutate(&options)
		}
		result, err := Continue(context.Background(), options)
		if err != nil {
			t.Fatalf("%s: continuing into Claude Code: %v", name, err)
		}
		data, err := os.ReadFile(result.TargetSession.Path)
		if err != nil {
			t.Fatalf("%s: reading the installed transcript: %v", name, err)
		}
		return result, data
	}
	unflagged, unflaggedData := run(t, "unflagged", nil)
	unflaggedLoss := lossCount(t, unflagged.Conversion.Losses, "reasoning_text")
	if unflaggedLoss.Count != 1 || unflaggedLoss.Disposition != DispositionOmitted {
		t.Fatalf("the unflagged conversion states reasoning_text = %+v, want one omission", unflaggedLoss)
	}
	if bytes.Contains(unflaggedData, []byte(trace)) {
		t.Error("the unflagged Claude transcript holds the source's plaintext trace")
	}

	style := SummaryStyleBrief
	variants := []struct {
		name      string
		wantTerms []string
		mutate    func(*ContinueOptions)
	}{
		{"summary", nil, func(options *ContinueOptions) { options.Summary = &style }},
		{"summary-file", []string{"Resume the retry work", "four attempts"}, func(options *ContinueOptions) {
			options.SummaryFile = &handoff
		}},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			result, data := run(t, variant.name, variant.mutate)
			if result.Conversion.State != ConversionStateConverted || result.Conversion.Summary == nil {
				t.Fatalf("conversion = %+v, want a converted summary run", result.Conversion)
			}
			loss := lossCount(t, result.Conversion.Losses, "reasoning_text")
			if loss.Count != unflaggedLoss.Count || loss.Disposition != unflaggedLoss.Disposition {
				t.Errorf("reasoning_text = %+v with the summary, %+v unflagged", loss, unflaggedLoss)
			}
			if result.Verification.Structure.State != VerificationStateVerified {
				t.Errorf("structure = %+v", result.Verification.Structure)
			}
			if !bytes.Contains(data, []byte("[ccc:summary schema=")) {
				t.Error("the installed transcript carries no summary record")
			}
			for _, term := range variant.wantTerms {
				if !bytes.Contains(data, []byte(term)) {
					t.Errorf("the installed transcript does not hold the supplied handoff's %q", term)
				}
			}
			if bytes.Contains(data, []byte(trace)) {
				t.Error("the installed transcript holds the source's plaintext trace")
			}
			reconcileSummaryDispositions(t, result)
		})
	}
}

// Reasoning-only rows lower only on trace-persisting targets (Pi/OMP/OpenCode); sidechains are withheld on every route.
func TestSummaryCarriesReasoningOnlyAndSidechainRowsOnEverySeamRoute(t *testing.T) {
	const (
		trace     = "The budget constant is the one to cite."
		subagent  = "The subagent's own turn."
		carriesIt = "the document holds the trace"
	)
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "Which constant holds the budget?",
			DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Thinking: trace, DialogueProjected: true,
			SourceUUID: "a1", SourceParentUUID: "u0"},
		// A subagent turn the read surfaces without a recorded relation: the unflagged line walk cannot
		// place it off the line, so the writer counts it as the sidechain omission it is.
		Message{Ordinal: 2, Role: "assistant", IsSidechain: true, Dialogue: subagent,
			DialogueProjected: true},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "SessionBudgetSeconds, in budget.go.",
			DialogueProjected: true, SourceUUID: "a3", SourceParentUUID: "a1"},
	)
	carriesTrace := map[string]bool{TargetPi: true, TargetOMP: true, TargetOpenCode: true}
	style := SummaryStyleBrief
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	for _, target := range []string{TargetCodex, TargetPi, TargetOMP, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("resolving %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("converting without a summary: %v", err)
			}
			run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
			})
			if err != nil {
				t.Fatalf("summarizing: %v", err)
			}
			selected, err := route.ConvertSelected(*run.selection, in)
			if err != nil {
				t.Fatalf("lowering the summary's selection: %v", err)
			}
			for _, category := range []string{"reasoning_text", "sidechain_messages"} {
				got := lossCount(t, selected.Losses, category)
				want := lossCount(t, unflagged.Losses, category)
				if want.Count != 1 {
					t.Fatalf("the unflagged run states %s = %d, so the case proves nothing",
						category, want.Count)
				}
				if got.Count != want.Count || got.Disposition != want.Disposition {
					t.Errorf("%s = %+v with the summary, %+v unflagged", category, got, want)
				}
			}
			if holds := bytes.Contains(selected.Data, []byte(trace)); holds != carriesTrace[target] {
				t.Errorf("%s = %v on this route, want %v", carriesIt, holds, carriesTrace[target])
			}
			if bytes.Contains(selected.Data, []byte(subagent)) {
				t.Error("the target document holds the subagent's own turn")
			}
			items := summaryTargetItems(t, selected)
			if len(items) == 0 {
				t.Fatal("the summary lowered no target item at all")
			}
			reasoned := false
			for _, item := range items {
				if item.Kind == ItemReasoning || (item.Kind == ItemAssistant &&
					strings.Contains(item.Text, trace)) {
					reasoned = true
				}
			}
			if reasoned != carriesTrace[target] {
				t.Errorf("the item table names the trace = %v, want %v", reasoned, carriesTrace[target])
			}
		})
	}
}

// Compaction boundaries carrying a trace must stay deliverable on routes that withhold reasoning-only rows.
func TestSummaryKeepsACompactionBoundaryThatCarriesATrace(t *testing.T) {
	const digest = "The session compacted after the budget review."
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true},
		Message{Ordinal: 1, IsCompactBoundary: true, Content: digest,
			Thinking: "a trace the boundary record carries", DialogueProjected: true},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "hi", DialogueProjected: true},
	)
	style := SummaryStyleBrief
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	for _, target := range []string{TargetCodex, TargetClaude} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("resolving %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("converting without a summary: %v", err)
			}
			run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
			})
			if err != nil {
				t.Fatalf("summarizing: %v", err)
			}
			for _, message := range run.selection.withheld {
				if message.IsCompactBoundary {
					t.Fatalf("the delivery rule withheld the compaction boundary at ordinal %d",
						message.Ordinal)
				}
			}
			selected, err := route.ConvertSelected(*run.selection, in)
			if err != nil {
				t.Fatalf("lowering the summary's selection: %v", err)
			}
			found := false
			for _, item := range summaryTargetItems(t, selected) {
				if item.Kind == ItemCompactionBoundary && item.Text == digest {
					found = true
				}
			}
			if !found {
				t.Errorf("the target document carries no compaction boundary holding %q", digest)
			}
			got := lossCount(t, selected.Losses, "reasoning_text")
			want := lossCount(t, unflagged.Losses, "reasoning_text")
			if got.Count != want.Count || got.Disposition != want.Disposition {
				t.Errorf("reasoning_text = %+v with the summary, %+v unflagged: the boundary's trace was "+
					"counted as a withheld trace", got, want)
			}
		})
	}
}

// Standalone `ccc summarize` has no target delivery filter, whereas targeted Codex summaries withhold reasoning-only rows.
func TestSummarizeSourceStaysTargetIndependentForATargetInexpressibleRow(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "Which constant holds the budget?",
			DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", Thinking: "The budget constant is the one to cite.",
			DialogueProjected: true},
	)
	read.Source.SourcePath = ""
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref:    Ref{Provider: "claude", ID: "source-session"},
		Reader: &summaryFakeReader{conversation: read}, Style: SummaryStyleBrief,
	})
	if err != nil {
		t.Fatalf("summarizing the source on its own: %v", err)
	}
	if artifact.Coverage.RecordCount != len(read.Messages) {
		t.Errorf("standalone coverage = %d, want every %d record the read carries",
			artifact.Coverage.RecordCount, len(read.Messages))
	}
	style := SummaryStyleBrief
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Summary: &style,
	})
	if err != nil {
		t.Fatalf("summarizing into Codex: %v", err)
	}
	if run.artifact.Coverage.RecordCount != 1 {
		t.Errorf("the Codex run's coverage = %d, want the one record its writer has a record for",
			run.artifact.Coverage.RecordCount)
	}
}

// Empty compaction boundaries stay deliverable for summaries across every seam route while
// plain --select keeps D2 empty-container omission.
func TestSummaryPreservesEmptyCompactionBoundaryAndLossParity(t *testing.T) {
	t.Run("codex-to-claude-end-to-end", func(t *testing.T) {
		sourceRoot := t.TempDir()
		const sessionID = "0c8e5f21-0000-4000-8000-00000000cafe"
		relative := filepath.Join("2026", "05", "04", "rollout-2026-05-04T09-15-00-"+sessionID+".jsonl")
		path := filepath.Join(sourceRoot, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("creating source dir: %v", err)
		}
		lines := []string{
			`{"timestamp":"2026-05-04T09:15:00Z","type":"session_meta","payload":{"cwd":"/home/user/code/example-api","id":"` + sessionID + `","originator":"codex_cli_rs"}}`,
			`{"timestamp":"2026-05-04T09:15:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"before boundary"}]}}`,
			`{"timestamp":"2026-05-04T09:16:00Z","type":"compacted","payload":{"message":"   "}}`,
			`{"timestamp":"2026-05-04T09:16:10Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"after boundary"}]}}`,
		}
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatalf("writing rollout: %v", err)
		}
		cfg := fixtureConfig(t)
		dirs := make(map[parser.AgentType][]string, len(cfg.AgentDirs)+1)
		for agent, roots := range cfg.AgentDirs {
			dirs[agent] = roots
		}
		dirs[parser.AgentCodex] = []string{sourceRoot}
		cfg.AgentDirs = dirs

		handoff := filepath.Join(t.TempDir(), "handoff.md")
		if err := os.WriteFile(handoff, []byte("External handoff after empty compaction.\n"), 0o600); err != nil {
			t.Fatalf("writing handoff: %v", err)
		}
		home, _ := claudeTargetHome(t)
		run := func(name string, mutate func(*ContinueOptions)) (ContinueResult, []byte) {
			opts := ContinueOptions{
				Ref: Ref{Provider: "codex", ID: sessionID}, Target: TargetClaude, Config: cfg,
				TargetHome: home, TargetBinary: missingTargetBinary, Verify: VerifyNone,
			}
			if mutate != nil {
				mutate(&opts)
			}
			res, err := Continue(context.Background(), opts)
			if err != nil {
				t.Fatalf("%s: continuing: %v", name, err)
			}
			data, err := os.ReadFile(res.TargetSession.Path)
			if err != nil {
				t.Fatalf("%s: reading transcript: %v", name, err)
			}
			return res, data
		}

		unflagged, _ := run("unflagged", nil)
		wantLoss := lossCount(t, unflagged.Conversion.Losses, "empty_compaction_summary")
		if wantLoss.Count != 1 || unflagged.Conversion.Carried.CompactionBoundaries != 1 {
			t.Fatalf("unflagged baseline failed: carried=%+v loss=%+v",
				unflagged.Conversion.Carried, wantLoss)
		}

		style := SummaryStyleBrief
		replaceMode := SummaryModeReplace
		keep := 2
		for _, arm := range []struct {
			name   string
			mutate func(*ContinueOptions)
		}{
			{"summary-prepend", func(o *ContinueOptions) { o.Summary = &style }},
			{"summary-replace", func(o *ContinueOptions) {
				o.Summary = &style
				o.SummaryMode = &replaceMode
				o.SummaryKeepRecent = &keep
			}},
			{"summary-file", func(o *ContinueOptions) { o.SummaryFile = &handoff }},
		} {
			t.Run(arm.name, func(t *testing.T) {
				res, data := run(arm.name, arm.mutate)
				if res.Conversion.Carried.CompactionBoundaries != 1 {
					t.Errorf("carried boundaries = %d, want 1", res.Conversion.Carried.CompactionBoundaries)
				}
				gotLoss := lossCount(t, res.Conversion.Losses, "empty_compaction_summary")
				if gotLoss.Count != wantLoss.Count || gotLoss.Disposition != wantLoss.Disposition {
					t.Errorf("empty_compaction_summary = %+v, want %+v", gotLoss, wantLoss)
				}
				if !strings.Contains(string(data), `"subtype":"compact_boundary"`) ||
					!strings.Contains(string(data), `"isCompactSummary":true`) {
					t.Errorf("installed Claude transcript lacks compaction boundary pair:\n%s", data)
				}
				if res.Verification.Structure.State != VerificationStateVerified {
					t.Errorf("structure = %+v", res.Verification.Structure)
				}
				reconcileSummaryDispositions(t, res)
			})
		}
	})

	t.Run("all-seam-routes", func(t *testing.T) {
		conversation := testConversation(
			Message{Ordinal: 0, Role: "user", Dialogue: "before", DialogueProjected: true, SourceUUID: "u0"},
			Message{Ordinal: 1, Role: "assistant", IsSystem: true, IsCompactBoundary: true,
				Content: "", SourceUUID: "b1", SourceParentUUID: "u0"},
			Message{Ordinal: 2, Role: "assistant", Dialogue: "after", DialogueProjected: true,
				SourceUUID: "a2", SourceParentUUID: "b1"},
		)
		style := SummaryStyleBrief
		in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
		for _, target := range []string{TargetCodex, TargetClaude, TargetPi, TargetOMP, TargetOpenCode} {
			t.Run(target, func(t *testing.T) {
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("route %q: %v", target, err)
				}
				unflagged, err := convertWithBinding(route, conversation, in)
				if err != nil {
					t.Fatalf("unflagged: %v", err)
				}
				run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
					Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
				})
				if err != nil {
					t.Fatalf("runSummary: %v", err)
				}
				selected, err := route.ConvertSelected(*run.selection, in)
				if err != nil {
					t.Fatalf("ConvertSelected: %v", err)
				}
				if selected.Carried.CompactionBoundaries != unflagged.Carried.CompactionBoundaries ||
					selected.Carried.CompactionBoundaries != 1 {
					t.Errorf("boundaries = %d, unflagged = %d, want 1",
						selected.Carried.CompactionBoundaries, unflagged.Carried.CompactionBoundaries)
				}
				if target != TargetCodex {
					got := lossCount(t, selected.Losses, "empty_compaction_summary")
					want := lossCount(t, unflagged.Losses, "empty_compaction_summary")
					if got.Count != want.Count || want.Count != 1 {
						t.Errorf("empty_compaction_summary = %+v, unflagged = %+v", got, want)
					}
				}
			})
		}
	})

	t.Run("plain-select-preserves-D2-empty-boundary-omission", func(t *testing.T) {
		conversation := testConversation(
			Message{Ordinal: 0, Role: "user", Dialogue: "before", DialogueProjected: true, SourceUUID: "u0"},
			Message{Ordinal: 1, Role: "assistant", IsSystem: true, IsCompactBoundary: true,
				Content: "", DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "u0"},
			Message{Ordinal: 2, Role: "assistant", Dialogue: "after", DialogueProjected: true,
				SourceUUID: "a2", SourceParentUUID: "b1"},
		)
		selection, report, err := selectFrom(conversation, "0-2", false)
		if err != nil {
			t.Fatalf("selectFrom: %v", err)
		}
		if report.Included.Count != 2 || report.Excluded.Count != 1 {
			t.Fatalf("report = %+v, want 2 included and empty boundary excluded (D2)", report)
		}
		for _, rec := range selection.records {
			if rec.message.IsCompactBoundary {
				t.Errorf("plain --select emitted empty compaction boundary ordinal %d", rec.message.Ordinal)
			}
		}
	})
}

// Off-line branch records dropped by summary line filtering carry into inactive_branch_records.
func TestSummaryReportsInactiveBranchRecordsParity(t *testing.T) {
	branched := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "root prompt", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "abandoned branch reply", DialogueProjected: true,
			SourceUUID: "b1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "user", Dialogue: "abandoned branch follow-up", DialogueProjected: true,
			SourceUUID: "b2", SourceParentUUID: "b1"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "active reply", DialogueProjected: true,
			SourceUUID: "a3", SourceParentUUID: "u0"},
		Message{Ordinal: 4, Role: "user", Dialogue: "active follow-up", DialogueProjected: true,
			SourceUUID: "u4", SourceParentUUID: "a3"},
	)
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	style := SummaryStyleBrief
	replaceMode := SummaryModeReplace
	keep := 2

	t.Run("binding-established-off-line-records", func(t *testing.T) {
		baseBinding := keepAll(branched)
		handles := baseBinding.recordHandles()
		offLine := multiOffLineBinding{
			boundSource: baseBinding,
			off:         map[recordHandle]bool{handles[1]: true, handles[2]: true},
		}
		for _, target := range []string{TargetCodex, TargetClaude, TargetPi, TargetOMP, TargetOpenCode} {
			t.Run(target, func(t *testing.T) {
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("route %q: %v", target, err)
				}
				for _, mode := range []string{SummaryModePrepend, SummaryModeReplace} {
					opts := ContinueOptions{
						Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
					}
					if mode == SummaryModeReplace {
						opts.SummaryMode = &replaceMode
						opts.SummaryKeepRecent = &keep
					}
					run, err := runSummaryWithBinding(branched, branched, offLine, nil, "", opts)
					if err != nil {
						t.Fatalf("%s: runSummaryWithBinding: %v", mode, err)
					}
					selected, err := route.ConvertSelected(*run.selection, in)
					if err != nil {
						t.Fatalf("%s: ConvertSelected: %v", mode, err)
					}
					got := lossCount(t, selected.Losses, "inactive_branch_records")
					if got.Count != 2 || got.Disposition != DispositionOmitted {
						t.Errorf("%s: inactive_branch_records = %+v, want 2 omitted", mode, got)
					}
					if bytes.Contains(selected.Data, []byte("abandoned branch")) {
						t.Errorf("%s: target output leaked off-line branch text", mode)
					}
				}
			})
		}
	})

	t.Run("unestablished-membership-linear-routes", func(t *testing.T) {
		for _, target := range []string{TargetCodex, TargetOpenCode} {
			t.Run(target, func(t *testing.T) {
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("route %q: %v", target, err)
				}
				unflagged, err := convertWithBinding(route, branched, in)
				if err != nil {
					t.Fatalf("unflagged: %v", err)
				}
				want := lossCount(t, unflagged.Losses, "inactive_branch_records")
				if want.Count != 2 {
					t.Fatalf("unflagged inactive_branch_records = %+v, want 2", want)
				}
				handoff := filepath.Join(t.TempDir(), "handoff.md")
				if err := os.WriteFile(handoff, []byte("Handoff for branched session.\n"), 0o600); err != nil {
					t.Fatalf("writing handoff: %v", err)
				}
				for _, arm := range []struct {
					name string
					opts ContinueOptions
				}{
					{"summary-prepend", ContinueOptions{
						Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
					}},
					{"summary-replace", ContinueOptions{
						Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
						SummaryMode: &replaceMode, SummaryKeepRecent: &keep,
					}},
					{"summary-file", ContinueOptions{
						Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, SummaryFile: &handoff,
					}},
				} {
					run, err := runSummary(branched, branched, nil, "", arm.opts)
					if err != nil {
						t.Fatalf("%s: runSummary: %v", arm.name, err)
					}
					selected, err := route.ConvertSelected(*run.selection, in)
					if err != nil {
						t.Fatalf("%s: ConvertSelected: %v", arm.name, err)
					}
					got := lossCount(t, selected.Losses, "inactive_branch_records")
					if got.Count != want.Count || got.Disposition != want.Disposition {
						t.Errorf("%s: inactive_branch_records = %+v, unflagged = %+v", arm.name, got, want)
					}
					if bytes.Contains(selected.Data, []byte("abandoned branch")) {
						t.Errorf("%s: target output leaked off-line branch text", arm.name)
					}
				}
			})
		}
	})
}

type multiOffLineBinding struct {
	boundSource
	off map[recordHandle]bool
}

func (b multiOffLineBinding) onSourceLine(id recordHandle) (bool, bool) {
	if b.off[id] {
		return false, true
	}
	return b.boundSource.onSourceLine(id)
}

// Withheld empty, whitespace, unresolved, and orphan-result rows keep 5-route unflagged loss parity.
func TestSummaryWithheldEmptyWhitespaceAndUnresolvedRecordsParity(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true},
		Message{Ordinal: 1, Role: "user", DialogueProjected: true},
		Message{Ordinal: 2, Role: "user", Content: "tool rendering only", DialogueProjected: true},
		Message{Ordinal: 3, Role: "assistant", DialogueProjected: true},
		Message{Ordinal: 4, Role: "user", Dialogue: "   ", DialogueProjected: true},
		Message{Ordinal: 5, Role: "assistant", Dialogue: "\t\n", DialogueProjected: true},
		Message{Ordinal: 6, Role: "assistant", Content: "[Thinking]\ntrace\n[/Thinking]\nwords",
			ContentRendersThinking: true, Thinking: "trace"},
		Message{Ordinal: 7, Role: "user", DialogueProjected: true, ToolResults: []ToolResult{
			{ToolUseID: "orphan-call", Status: "completed", ContentRaw: "orphan output"},
		}},
		Message{Ordinal: 8, Role: "user", Dialogue: "   ", DialogueProjected: true, Thinking: "user trace"},
		Message{Ordinal: 9, Role: "user", Content: "[Thinking]\nu\n[/Thinking]\nwords",
			ContentRendersThinking: true, Thinking: "u"},
		Message{Ordinal: 10, Role: "assistant", Dialogue: "   ", DialogueProjected: true, Thinking: "a-ws-trace"},
		Message{Ordinal: 11, Role: "assistant", Dialogue: "done", DialogueProjected: true},
	)
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	style := SummaryStyleBrief
	replaceMode := SummaryModeReplace
	keep := 2
	handoff := filepath.Join(t.TempDir(), "handoff.md")
	if err := os.WriteFile(handoff, []byte("External handoff.\n"), 0o600); err != nil {
		t.Fatalf("writing handoff: %v", err)
	}
	for _, target := range []string{TargetCodex, TargetClaude, TargetPi, TargetOMP, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("route %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("unflagged: %v", err)
			}
			categories := []string{
				"empty_user_messages",
				"non_dialogue_content",
				"whitespace_only_dialogue",
				"unresolved_dialogue",
				"unpaired_tool_results",
				"reasoning_text",
			}
			if target != TargetCodex {
				categories = append(categories, "empty_assistant_messages")
			}
			for _, arm := range []struct {
				name        string
				opts        ContinueOptions
				checkParity bool
			}{
				{"prepend", ContinueOptions{
					Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
				}, true},
				{"replace", ContinueOptions{
					Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
					SummaryMode: &replaceMode, SummaryKeepRecent: &keep,
				}, false},
				{"summary-file", ContinueOptions{
					Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, SummaryFile: &handoff,
				}, true},
			} {
				t.Run(arm.name, func(t *testing.T) {
					run, err := runSummary(conversation, conversation, nil, "", arm.opts)
					if err != nil {
						t.Fatalf("runSummary: %v", err)
					}
					selected, err := route.ConvertSelected(*run.selection, in)
					if err != nil {
						t.Fatalf("ConvertSelected: %v", err)
					}
					if !arm.checkParity {
						return
					}
					for _, category := range categories {
						got := lossCount(t, selected.Losses, category)
						want := lossCount(t, unflagged.Losses, category)
						if want.Count == 0 {
							t.Errorf("unflagged %s = 0, case proves nothing", category)
						}
						if got.Count != want.Count || got.Disposition != want.Disposition {
							t.Errorf("%s = %+v with summary, %+v unflagged", category, got, want)
						}
					}
				})
			}
		})
	}
}

// Off-line calls removed by linear active-line filtering must not keep on-line pure tool_result rows.
func TestSummaryLinearActiveLineFilterWithholdsOrphanedToolResultRow(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "root", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "abandoned call", DialogueProjected: true,
			SourceUUID: "b1", SourceParentUUID: "u0",
			ToolCalls: []ToolCall{{ToolUseID: "call-off", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "active branch", DialogueProjected: true,
			SourceUUID: "a2", SourceParentUUID: "u0"},
		Message{Ordinal: 3, Role: "user", DialogueProjected: true, SourceUUID: "r3", SourceParentUUID: "a2",
			ToolResults: []ToolResult{{ToolUseID: "call-off", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 4, Role: "assistant", Dialogue: "done", DialogueProjected: true,
			SourceUUID: "a4", SourceParentUUID: "r3"},
	)
	style := SummaryStyleBrief
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	for _, target := range []string{TargetCodex, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("route %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("unflagged: %v", err)
			}
			run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
			})
			if err != nil {
				t.Fatalf("runSummary: %v", err)
			}
			selected, err := route.ConvertSelected(*run.selection, in)
			if err != nil {
				t.Fatalf("ConvertSelected: %v", err)
			}
			for _, category := range []string{"inactive_branch_records", "unpaired_tool_results"} {
				got := lossCount(t, selected.Losses, category)
				want := lossCount(t, unflagged.Losses, category)
				if want.Count == 0 {
					t.Fatalf("unflagged %s = 0, case proves nothing", category)
				}
				if got.Count != want.Count || got.Disposition != want.Disposition {
					t.Errorf("%s = %+v with summary, %+v unflagged", category, got, want)
				}
			}
		})
	}
}

// Explicit --select + prepend preserves required whitespace+orphan-result rows rather than dropping them.
func TestSummaryPrependRespectsExplicitSelectWhitespaceOrphanRow(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "user", Dialogue: "   ", DialogueProjected: true,
			SourceUUID: "w1", SourceParentUUID: "u0",
			ToolResults: []ToolResult{{ToolUseID: "orphan-1", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "end", DialogueProjected: true,
			SourceUUID: "a2", SourceParentUUID: "w1"},
	)
	spec := "0-2"
	selection, _, err := selectFrom(conversation, spec, false)
	if err != nil {
		t.Fatalf("selectFrom: %v", err)
	}
	if len(selection.records) != 3 {
		t.Fatalf("selection records = %d, want 3 (whitespace+orphan row is required)", len(selection.records))
	}
	style := SummaryStyleBrief
	run, err := runSummary(conversation, conversation, &selection, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Selection: &spec, Summary: &style,
	})
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	kept := false
	for _, origin := range run.originPositions {
		if origin == 1 {
			kept = true
		}
	}
	if !kept {
		t.Errorf("originPositions = %v, want required ordinal 1 preserved for writer validation", run.originPositions)
	}
	if len(run.selection.withheld) != 0 {
		t.Errorf("withheld = %d, want 0 under explicit --select", len(run.selection.withheld))
	}
	route, err := targetRouteFor(TargetCodex)
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if _, err := route.ConvertSelected(*run.selection, targetConvertInput{
		CLIVersion: "probe", Now: keepAllProbeAt(0),
	}); !errors.Is(err, ErrUnrepresentableSelection) {
		t.Errorf("ConvertSelected err = %v, want ErrUnrepresentableSelection matching plain --select", err)
	}
}

// Implicit --compact + --summary without --select still filters off-line branches and reports losses.
func TestSummaryWithImplicitCompactionFiltersInactiveBranches(t *testing.T) {
	longBody := strings.Repeat("detailed payload text ", 80)
	branched := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: longBody, DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "abandoned branch reply", DialogueProjected: true,
			SourceUUID: "b1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "active reply", DialogueProjected: true,
			SourceUUID: "a2", SourceParentUUID: "u0"},
		Message{Ordinal: 3, Role: "user", Dialogue: "active follow-up", DialogueProjected: true,
			SourceUUID: "u3", SourceParentUUID: "a2"},
	)
	path := filepath.Join(t.TempDir(), "branched.jsonl")
	if err := os.WriteFile(path, []byte("probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	branched.Source.SourcePath = path
	compact := CompactionPolicyDense
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: branched},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Compact: &compact, Summary: &style,
	})
	if err != nil {
		t.Fatalf("Continue with --compact + --summary: %v", err)
	}
	if result.Conversion.Compaction == nil || result.Conversion.Compaction.Totals.RecordsCompacted == 0 {
		t.Fatalf("compaction = %+v, want implicit compaction to produce a rebound selection", result.Conversion.Compaction)
	}
	got := lossCount(t, result.Conversion.Losses, "inactive_branch_records")
	if got.Count != 1 || got.Disposition != DispositionOmitted {
		t.Errorf("inactive_branch_records = %+v, want 1 omitted", got)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading target rollout: %v", err)
	}
	if bytes.Contains(data, []byte("abandoned branch reply")) {
		t.Error("target rollout leaked abandoned branch text")
	}
	reconcileSummaryDispositions(t, result)
}

// Prepend-mode records withheld from target emission report omitted, never summarized_kept.
func TestSummaryWithheldUnresolvedRowDispositionIsOmittedNotSummarizedKept(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Content: "[Thinking]\ntrace\n[/Thinking]\nwords",
			ContentRendersThinking: true, Thinking: "trace", SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "done", DialogueProjected: true,
			SourceUUID: "a2", SourceParentUUID: "a1"},
	)
	path := filepath.Join(t.TempDir(), "unresolved.jsonl")
	if err := os.WriteFile(path, []byte("probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conversation.Source.SourcePath = path
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: conversation},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Summary: &style,
	})
	if err != nil {
		t.Fatalf("Continue: %v", err)
	}
	if got := result.Conversion.Dispositions[1].Summary; got != SummaryDispositionOmitted {
		t.Errorf("withheld unresolved row summary disposition = %q, want %q", got, SummaryDispositionOmitted)
	}
	if got := result.Conversion.Dispositions[1].Disposition; got != "omitted" {
		t.Errorf("withheld unresolved row writer disposition = %q, want omitted", got)
	}
	if got := result.Conversion.Dispositions[0].Summary; got != SummaryDispositionSummarizedKept {
		t.Errorf("kept row 0 summary disposition = %q, want %q", got, SummaryDispositionSummarizedKept)
	}
	if result.Conversion.Summary.Totals.RecordsSummarized != 2 {
		t.Errorf("records_summarized = %d, want 2", result.Conversion.Summary.Totals.RecordsSummarized)
	}
	reconcileSummaryDispositions(t, result)
}

// Sidechain calls withheld by summary delivery must also withhold on-line pure tool_result rows.
func TestSummarySidechainCallWithholdsLinkedPureToolResultRow(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", IsSidechain: true, Dialogue: "subagent call",
			DialogueProjected: true,
			ToolCalls:         []ToolCall{{ToolUseID: "call-side", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "user", DialogueProjected: true, SourceUUID: "r2", SourceParentUUID: "u0",
			ToolResults: []ToolResult{{ToolUseID: "call-side", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "done", DialogueProjected: true,
			SourceUUID: "a3", SourceParentUUID: "r2"},
	)
	style := SummaryStyleBrief
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	for _, target := range []string{TargetCodex, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("route %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("unflagged: %v", err)
			}
			run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
			})
			if err != nil {
				t.Fatalf("runSummary: %v", err)
			}
			selected, err := route.ConvertSelected(*run.selection, in)
			if err != nil {
				t.Fatalf("ConvertSelected: %v", err)
			}
			for _, category := range []string{"sidechain_messages", "unpaired_tool_results"} {
				got := lossCount(t, selected.Losses, category)
				want := lossCount(t, unflagged.Losses, category)
				if want.Count == 0 {
					t.Fatalf("unflagged %s = 0, case proves nothing", category)
				}
				if got.Count != want.Count || got.Disposition != want.Disposition {
					t.Errorf("%s = %+v with summary, %+v unflagged", category, got, want)
				}
			}
		})
	}
}

// Legacy branch filtering on linear routes preserves unresolved_source_parents loss accounting.
func TestSummaryLinearLegacyBranchWalkPreservesUnresolvedSourceParents(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "first", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "detached", DialogueProjected: true,
			SourceUUID: "a1", SourceParentUUID: "missing-parent-uuid"},
		Message{Ordinal: 2, Role: "user", Dialogue: "follow-up", DialogueProjected: true,
			SourceUUID: "u2", SourceParentUUID: "a1"},
	)
	style := SummaryStyleBrief
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	for _, target := range []string{TargetCodex, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			route, err := targetRouteFor(target)
			if err != nil {
				t.Fatalf("route %q: %v", target, err)
			}
			unflagged, err := convertWithBinding(route, conversation, in)
			if err != nil {
				t.Fatalf("unflagged: %v", err)
			}
			want := lossCount(t, unflagged.Losses, "unresolved_source_parents")
			if want.Count == 0 {
				t.Fatal("unflagged unresolved_source_parents = 0, case proves nothing")
			}
			run, err := runSummary(conversation, conversation, nil, "", ContinueOptions{
				Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style,
			})
			if err != nil {
				t.Fatalf("runSummary: %v", err)
			}
			selected, err := route.ConvertSelected(*run.selection, in)
			if err != nil {
				t.Fatalf("ConvertSelected: %v", err)
			}
			got := lossCount(t, selected.Losses, "unresolved_source_parents")
			if got.Count != want.Count || got.Disposition != want.Disposition {
				t.Errorf("unresolved_source_parents = %+v with summary, %+v unflagged", got, want)
			}
		})
	}
}
