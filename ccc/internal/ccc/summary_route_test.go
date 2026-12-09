package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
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

// TestSummaryWithheldRecordsAreCountedLikeTheUnflaggedRunOnEverySeamRoute pins the fidelity audit on the
// records the summary's delivery rule filters: no writer lowers their text, so only the writer's own
// count over the withheld set can keep its omission categories level with the unflagged conversion.
func TestSummaryWithheldRecordsAreCountedLikeTheUnflaggedRunOnEverySeamRoute(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true},
		Message{Ordinal: 1, Role: "system", Content: "bookkeeping text", Model: "claude-test-1"},
		Message{Ordinal: 2, Role: "tool", Content: "tool-role text"},
		Message{Ordinal: 3, Role: "narrator", Content: "vendor note"},
		Message{Ordinal: 4, Role: "system", IsSidechain: true, Content: "subagent note"},
		Message{Ordinal: 5, Role: "assistant", Dialogue: "hi", DialogueProjected: true},
	)
	categories := []string{
		"system_records", "tool_role_messages", "unclassified_role_messages", "sidechain_messages",
	}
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
				t.Fatalf("lowering the summary's selection: %v", err)
			}
			compared := append([]string(nil), categories...)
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

// TestSummaryHandoffFollowsTheLastCompactionBoundary pins that a resumed target rebuilds its model
// context from the last compaction boundary: the handoff record has to arrive after that boundary on the
// leaf's own branch, or the installed file carries a summary the resumed agent never reads.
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
