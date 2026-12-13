package ccc

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

var summaryAllSeamTargets = []string{TargetCodex, TargetClaude, TargetPi, TargetOMP, TargetOpenCode}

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
		t.Fatalf("%s: reading installed session: %v", item.name, err)
	}
	return result, data
}

// convertSummaryPair runs both the unflagged conversion and the summarized lowering on target.
func convertSummaryPair(
	t *testing.T, target string, conv Conversation, opts ContinueOptions,
) (unflagged, selected convertedTarget, run *summaryRun) {
	t.Helper()
	route, err := targetRouteFor(target)
	if err != nil {
		t.Fatalf("route %q: %v", target, err)
	}
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	unflagged, err = convertWithBinding(route, conv, in)
	if err != nil {
		t.Fatalf("unflagged: %v", err)
	}
	if opts.Ref.Provider == "" {
		opts.Ref = Ref{Provider: "claude", ID: "source-session"}
	}
	opts.Target = target
	if opts.Summary == nil && opts.SummaryFile == nil {
		style := SummaryStyleBrief
		opts.Summary = &style
	}
	run, err = runSummary(conv, conv, nil, "", opts)
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	selected, err = route.ConvertSelected(*run.selection, in)
	if err != nil {
		t.Fatalf("ConvertSelected: %v", err)
	}
	return unflagged, selected, run
}

func assertLossParity(t *testing.T, selected, unflagged []Loss, requireNonZero bool, categories ...string) {
	t.Helper()
	for _, cat := range categories {
		got := lossCount(t, selected, cat)
		want := lossCount(t, unflagged, cat)
		if requireNonZero && want.Count == 0 {
			t.Errorf("unflagged %s = 0, case proves nothing", cat)
		}
		if got.Count != want.Count || got.Disposition != want.Disposition {
			t.Errorf("%s = %+v with summary, %+v unflagged", cat, got, want)
		}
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
		switch row.Summary {
		case SummaryDispositionSummarizedKept, SummaryDispositionSummarizedReplaced,
			SummaryDispositionRetained, SummaryDispositionOmitted:
			counts[row.Summary]++
		default:
			t.Errorf("row %d invalid summary disposition %q", row.Position, row.Summary)
		}
	}
	summary := result.Conversion.Summary
	if got := counts[SummaryDispositionSummarizedKept] + counts[SummaryDispositionSummarizedReplaced]; got != summary.Totals.RecordsSummarized {
		t.Errorf("summarized rows = %d, totals = %d", got, summary.Totals.RecordsSummarized)
	}
	if counts[SummaryDispositionRetained] != summary.Totals.RecordsRetained {
		t.Errorf("retained rows = %d, totals = %d", counts[SummaryDispositionRetained], summary.Totals.RecordsRetained)
	}
	if counts[SummaryDispositionSummarizedReplaced] != summary.Totals.RecordsReplaced {
		t.Errorf("replaced rows = %d, totals = %d", counts[SummaryDispositionSummarizedReplaced], summary.Totals.RecordsReplaced)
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
		if parsed, err := parseSelectionRegion(spell); err == nil && parsed.names(ordinal) {
			return true
		}
	}
	return false
}

func fixtureHasCrossRecordPair(t *testing.T, item summaryRouteCase) bool {
	t.Helper()
	conv, err := NewSourceReader(fixtureConfig(t)).Read(context.Background(), item.ref)
	if err != nil {
		t.Fatalf("%s: reading source: %v", item.name, err)
	}
	binding := keepAll(conv)
	handles := binding.recordHandles()
	posOf := make(map[recordHandle]int, len(handles))
	for i, h := range handles {
		posOf[h] = i
	}
	for pos, h := range handles {
		bound, ok := binding.record(h)
		if !ok {
			t.Fatalf("%s: binding gap", item.name)
		}
		for _, res := range bound.results {
			facts, ok := binding.result(res)
			if !ok {
				t.Fatalf("%s: binding gap", item.name)
			}
			if facts.Linked && posOf[facts.Call.Record] != pos {
				return true
			}
		}
	}
	return false
}

func summaryCompactionConversation() Conversation {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start the retry work", DialogueProjected: true, SourceUUID: "u0"},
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
	t.Fatalf("unexpected raw target %T", converted.Raw)
	return nil
}

type summaryTreeEntry struct {
	id, parent, line string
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
			t.Fatalf("%s non-JSON line: %v", target, err)
		}
		entry := summaryTreeEntry{id: fields.ID, line: line}
		if fields.ParentID != nil {
			entry.parent = *fields.ParentID
		}
		if target == TargetClaude {
			entry.id, entry.parent = fields.UUID, ""
			if fields.ParentUUID != nil {
				entry.parent = *fields.ParentUUID
			}
		}
		if entry.id != "" {
			entries = append(entries, entry)
		}
	}
	return entries
}

func summaryLeafChain(t *testing.T, entries []summaryTreeEntry) []summaryTreeEntry {
	t.Helper()
	if len(entries) == 0 {
		t.Fatal("empty session")
	}
	byID := make(map[string]summaryTreeEntry, len(entries))
	for _, e := range entries {
		byID[e.id] = e
	}
	chain := make([]summaryTreeEntry, 0, len(entries))
	entry := entries[len(entries)-1]
	for range len(entries) + 1 {
		chain = append(chain, entry)
		parent, ok := byID[entry.parent]
		if entry.parent == "" || !ok {
			break
		}
		entry = parent
	}
	return chain
}

func summaryEntryBoundary(target, line string) bool {
	if target == TargetClaude {
		return strings.Contains(line, `"subtype":"compact_boundary"`) || strings.Contains(line, `"isCompactSummary":true`)
	}
	return strings.Contains(line, `"type":"compaction"`)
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
