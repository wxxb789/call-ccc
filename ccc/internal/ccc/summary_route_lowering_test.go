package ccc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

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
			replace, replaceBytes := runSummaryRoute(t, home, item, func(opts *ContinueOptions) {
				opts.SummaryMode = &replaceMode
			})
			for _, run := range []struct {
				label  string
				result ContinueResult
				bytes  []byte
			}{{"prepend", prepend, prependBytes}, {"replace", replace, replaceBytes}} {
				s := run.result.Conversion.Summary
				if s == nil || s.Schema != SummarySchema || s.Origin != SummaryOriginGenerated ||
					s.Style != SummaryStyleEvidence || len(s.SourceRecordsSHA256) != 64 || len(s.SummarySHA256) != 64 {
					t.Fatalf("%s: summary report = %+v", run.label, s)
				}
				if run.result.Verification.Structure.State != VerificationStateVerified ||
					run.result.Installation.SourceCheckState != SourceCheckUnchanged {
					t.Errorf("%s: structure=%+v sourceCheck=%q", run.label, run.result.Verification.Structure, run.result.Installation.SourceCheckState)
				}
				if !bytes.Contains(run.bytes, []byte("[ccc:summary schema=ccc-summary/v1")) {
					t.Errorf("%s: missing summary marker", run.label)
				}
				reconcileSummaryDispositions(t, run.result)
				if n, disp, ok := summaryLoss(run.result, summaryLossContextAdded); !ok || disp != DispositionCarriedWithCaveat || n != 1 {
					t.Errorf("%s: summary_context_added = %d/%q/%v", run.label, n, disp, ok)
				}
				if hashFile(t, sourcePath) != before {
					t.Errorf("%s: source modified", run.label)
				}
			}
			if prepend.Conversion.Summary.Mode != SummaryModePrepend || len(prepend.Conversion.Summary.ReplacedRegions) != 0 {
				t.Errorf("prepend report = %+v", prepend.Conversion.Summary)
			}
			if replace.Conversion.Summary.Mode != SummaryModeReplace || replace.Conversion.Summary.Totals.RecordsReplaced == 0 {
				t.Errorf("replace report = %+v", replace.Conversion.Summary)
			}
			if n, disp, ok := summaryLoss(replace, summaryLossReplaced); !ok || disp != DispositionNarrowed || n != replace.Conversion.Summary.Totals.RecordsReplaced {
				t.Errorf("summarized_records_replaced = %d/%q/%v", n, disp, ok)
			}
			if item.target != TargetClaude {
				digests[item.target] = prepend.Conversion.Summary.SourceRecordsSHA256 + ":" + prepend.Conversion.Summary.SummarySHA256
			}
		})
	}
	first := ""
	for target, digest := range digests {
		if first == "" {
			first = digest
		} else if digest != first {
			t.Errorf("%s produced different summary digests", target)
		}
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
				result, _ := runSummaryRoute(t, home, item, func(opts *ContinueOptions) {
					opts.SummaryMode = &replaceMode
					opts.SummaryKeepRecent = &value
				})
				s := result.Conversion.Summary
				if len(s.RetainedClosureRegions) == 0 {
					continue
				}
				found = true
				for _, region := range s.RetainedClosureRegions {
					parsed, err := parseSelectionRegion(region)
					if err != nil {
						t.Fatalf("parseSelectionRegion(%q): %v", region, err)
					}
					if !retainedRegionsName(s.RetainedRegions, parsed.first) {
						t.Errorf("closure ordinal %d not in retained %v", parsed.first, s.RetainedRegions)
					}
				}
				if result.Verification.Structure.State != VerificationStateVerified {
					t.Errorf("structure = %+v", result.Verification.Structure)
				}
				reconcileSummaryDispositions(t, result)
			}
			if !found && fixtureHasCrossRecordPair(t, item) {
				t.Error("no keep-recent count split a call/result pair")
			}
		})
	}
}

func TestSummaryComposesWithSelectionAndCompaction(t *testing.T) {
	selection, compact := "0-", CompactionPolicyLight
	result, _ := runSummaryRoute(t, t.TempDir(),
		summaryRouteCase{name: "claude-to-codex", ref: claudeCompactionFixtureRef, target: TargetCodex},
		func(opts *ContinueOptions) {
			opts.Selection = &selection
			opts.Compact = &compact
		})
	if result.Conversion.Selection == nil || result.Conversion.Compaction == nil || result.Conversion.Summary == nil {
		t.Fatalf("missing transform report: %+v", result.Conversion)
	}
	reconcileSummaryDispositions(t, result)
	for _, row := range result.Conversion.Dispositions {
		if row.Compaction == "" {
			t.Errorf("row %d missing compaction disposition", row.Position)
		}
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v", result.Verification.Structure)
	}
}

func TestSummaryNamesNotApplicableRegionsWithoutRevivingThem(t *testing.T) {
	selection, regions, mode := "0-2", "0-7", SummaryModePrepend
	result, data := runSummaryRoute(t, t.TempDir(),
		summaryRouteCase{name: "claude-to-codex", ref: claudeCompactionFixtureRef, target: TargetCodex},
		func(opts *ContinueOptions) {
			opts.Selection = &selection
			opts.SummaryRegions = &regions
			opts.SummaryMode = &mode
		})
	if s := result.Conversion.Summary; s.NotApplicable == nil || s.NotApplicable.Count == 0 {
		t.Fatalf("not-applicable = %+v", s.NotApplicable)
	}
	if !strings.Contains(string(data), "ordinals=0-3") {
		t.Errorf("summary record missing covered regions")
	}
	if strings.Contains(string(data), "Now name the file that holds the attempt limit") {
		t.Error("excluded record revived in target")
	}
}

func TestSummaryHandoffFollowsTheLastCompactionBoundary(t *testing.T) {
	read := summaryCompactionConversation()
	arms := []struct {
		name, mode string
		keep       int
	}{
		{name: SummaryModePrepend},
		{name: SummaryModeReplace, mode: SummaryModeReplace, keep: 3},
	}
	for _, target := range summaryAllSeamTargets {
		for _, arm := range arms {
			t.Run(target+"-"+arm.name, func(t *testing.T) {
				style := SummaryStyleBrief
				opts := ContinueOptions{
					Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: target, Summary: &style,
				}
				if arm.mode != "" {
					mode, keep := arm.mode, arm.keep
					opts.SummaryMode, opts.SummaryKeepRecent = &mode, &keep
				}
				run, err := runSummary(read, read, nil, "", opts)
				if err != nil {
					t.Fatalf("runSummary: %v", err)
				}
				boundary, handoff := -1, -1
				for i, msg := range run.conversation.Messages {
					if msg.IsCompactBoundary {
						boundary = i
					}
					if msg.Ordinal < 0 {
						handoff = i
					}
				}
				if boundary < 0 || handoff <= boundary {
					t.Fatalf("boundary=%d handoff=%d", boundary, handoff)
				}
				if handoff+1 < len(run.conversation.Messages) {
					if next := run.conversation.Messages[handoff+1]; next.SourceParentUUID != run.conversation.Messages[handoff].SourceUUID {
						t.Errorf("next parent = %q, want handoff %q", next.SourceParentUUID, run.conversation.Messages[handoff].SourceUUID)
					}
				}
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("route %q: %v", target, err)
				}
				converted, err := route.ConvertSelected(*run.selection, targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)})
				if err != nil {
					t.Fatalf("ConvertSelected: %v", err)
				}
				boundaryItem, handoffItem := -1, -1
				for i, item := range summaryTargetItems(t, converted) {
					switch {
					case item.Kind == ItemCompactionBoundary:
						boundaryItem = i
					case item.Kind == ItemUser && strings.Contains(item.Text, "[ccc:summary schema="):
						handoffItem = i
					}
				}
				if boundaryItem < 0 || handoffItem < 0 || handoffItem < boundaryItem {
					t.Fatalf("boundaryItem=%d handoffItem=%d", boundaryItem, handoffItem)
				}
				if target == TargetCodex || target == TargetOpenCode {
					return
				}
				chain := summaryLeafChain(t, summaryTreeEntries(t, target, converted.Data))
				leafHandoff, leafBoundary := -1, -1
				for i, entry := range chain {
					if leafHandoff < 0 && strings.Contains(entry.line, "[ccc:summary schema=") {
						leafHandoff = i
					}
					if summaryEntryBoundary(target, entry.line) {
						leafBoundary = i
					}
				}
				if leafHandoff < 0 || leafBoundary < 0 || leafHandoff > leafBoundary {
					t.Fatalf("leaf chain handoff=%d boundary=%d", leafHandoff, leafBoundary)
				}
			})
		}
	}
}

func TestSummaryKeepsAReasoningOnlyCodexRowOutOfClaudesRequiredStream(t *testing.T) {
	const trace = "The budget constant is the one to cite."
	dest := filepath.Join("2026", "05", "08", "rollout-2026-05-08T08-45-00-"+codexCompactionFixtureRef.ID+".jsonl")
	cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentCodex, fixturePath(t, filepath.Join("codex", dest)), dest)
	appendGrowth(t, sourcePath, "codex-reasoning-only.jsonl")

	conv, err := NewSourceReader(cfg).Read(context.Background(), codexCompactionFixtureRef)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	reasoningRows := 0
	for _, msg := range conv.Messages {
		if msg.DialogueProjected && msg.Dialogue == "" && len(msg.ToolCalls) == 0 &&
			len(msg.ToolResults) == 0 && strings.TrimSpace(msg.Thinking) == trace {
			reasoningRows++
		}
	}
	if reasoningRows != 1 {
		t.Fatalf("reasoning-only rows = %d, want 1", reasoningRows)
	}

	handoff := filepath.Join(t.TempDir(), "handoff.md")
	mustWriteTestFile(t, handoff, []byte("Resume the retry work: four attempts, 120 seconds per session.\n"))
	home, _ := claudeTargetHome(t)
	run := func(t *testing.T, name string, mutate func(*ContinueOptions)) (ContinueResult, []byte) {
		t.Helper()
		opts := ContinueOptions{
			Ref: codexCompactionFixtureRef, Target: TargetClaude, Config: cfg, TargetHome: home,
			TargetBinary: missingTargetBinary, Verify: VerifyNone,
		}
		if mutate != nil {
			mutate(&opts)
		}
		res, err := Continue(context.Background(), opts)
		if err != nil {
			t.Fatalf("%s: Continue: %v", name, err)
		}
		data, err := os.ReadFile(res.TargetSession.Path)
		if err != nil {
			t.Fatalf("%s: read transcript: %v", name, err)
		}
		return res, data
	}
	unflagged, unflaggedData := run(t, "unflagged", nil)
	unflaggedLoss := lossCount(t, unflagged.Conversion.Losses, "reasoning_text")
	if unflaggedLoss.Count != 1 || unflaggedLoss.Disposition != DispositionOmitted {
		t.Fatalf("unflagged reasoning_text = %+v", unflaggedLoss)
	}
	if bytes.Contains(unflaggedData, []byte(trace)) {
		t.Error("unflagged Claude transcript leaked trace")
	}

	style := SummaryStyleBrief
	for _, variant := range []struct {
		name      string
		wantTerms []string
		mutate    func(*ContinueOptions)
	}{
		{"summary", nil, func(o *ContinueOptions) { o.Summary = &style }},
		{"summary-file", []string{"Resume the retry work", "four attempts"}, func(o *ContinueOptions) { o.SummaryFile = &handoff }},
	} {
		t.Run(variant.name, func(t *testing.T) {
			res, data := run(t, variant.name, variant.mutate)
			if res.Conversion.State != ConversionStateConverted || res.Conversion.Summary == nil ||
				res.Verification.Structure.State != VerificationStateVerified {
				t.Fatalf("unexpected result: conv=%+v ver=%+v", res.Conversion, res.Verification.Structure)
			}
			if loss := lossCount(t, res.Conversion.Losses, "reasoning_text"); loss.Count != unflaggedLoss.Count || loss.Disposition != unflaggedLoss.Disposition {
				t.Errorf("reasoning_text = %+v, want %+v", loss, unflaggedLoss)
			}
			if !bytes.Contains(data, []byte("[ccc:summary schema=")) || bytes.Contains(data, []byte(trace)) {
				t.Errorf("unexpected transcript content")
			}
			for _, term := range variant.wantTerms {
				if !bytes.Contains(data, []byte(term)) {
					t.Errorf("transcript missing %q", term)
				}
			}
			reconcileSummaryDispositions(t, res)
		})
	}
}

func TestSummaryCarriesReasoningOnlyAndSidechainRowsOnEverySeamRoute(t *testing.T) {
	const (
		trace    = "The budget constant is the one to cite."
		subagent = "The subagent's own turn."
	)
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "Which constant holds the budget?", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Thinking: trace, DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", IsSidechain: true, Dialogue: subagent, DialogueProjected: true},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "SessionBudgetSeconds, in budget.go.", DialogueProjected: true, SourceUUID: "a3", SourceParentUUID: "a1"},
	)
	carriesTrace := map[string]bool{TargetPi: true, TargetOMP: true, TargetOpenCode: true}
	for _, target := range []string{TargetCodex, TargetPi, TargetOMP, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			unflagged, selected, _ := convertSummaryPair(t, target, conv, ContinueOptions{})
			assertLossParity(t, selected.Losses, unflagged.Losses, true, "reasoning_text", "sidechain_messages")
			if got := bytes.Contains(selected.Data, []byte(trace)); got != carriesTrace[target] {
				t.Errorf("contains trace = %v, want %v", got, carriesTrace[target])
			}
			if bytes.Contains(selected.Data, []byte(subagent)) {
				t.Error("target leaked subagent turn")
			}
			items := summaryTargetItems(t, selected)
			if len(items) == 0 {
				t.Fatal("no target items")
			}
			reasoned := false
			for _, item := range items {
				if item.Kind == ItemReasoning || (item.Kind == ItemAssistant && strings.Contains(item.Text, trace)) {
					reasoned = true
				}
			}
			if reasoned != carriesTrace[target] {
				t.Errorf("reasoned item = %v, want %v", reasoned, carriesTrace[target])
			}
		})
	}
}

func TestSummaryKeepsACompactionBoundaryThatCarriesATrace(t *testing.T) {
	const digest = "The session compacted after the budget review."
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "hello", DialogueProjected: true},
		Message{Ordinal: 1, IsCompactBoundary: true, Content: digest, Thinking: "a trace the boundary record carries", DialogueProjected: true},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "hi", DialogueProjected: true},
	)
	for _, target := range []string{TargetCodex, TargetClaude} {
		t.Run(target, func(t *testing.T) {
			unflagged, selected, run := convertSummaryPair(t, target, conv, ContinueOptions{})
			for _, msg := range run.selection.withheld {
				if msg.IsCompactBoundary {
					t.Fatalf("withheld compaction boundary ordinal %d", msg.Ordinal)
				}
			}
			found := false
			for _, item := range summaryTargetItems(t, selected) {
				if item.Kind == ItemCompactionBoundary && item.Text == digest {
					found = true
				}
			}
			if !found {
				t.Errorf("missing compaction boundary %q", digest)
			}
			assertLossParity(t, selected.Losses, unflagged.Losses, false, "reasoning_text")
		})
	}
}

func TestSummarizeSourceStaysTargetIndependentForATargetInexpressibleRow(t *testing.T) {
	read := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "Which constant holds the budget?", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", Thinking: "The budget constant is the one to cite.", DialogueProjected: true},
	)
	read.Source.SourcePath = ""
	artifact, err := SummarizeSource(context.Background(), SummarizeOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Reader: &summaryFakeReader{conversation: read}, Style: SummaryStyleBrief,
	})
	if err != nil {
		t.Fatalf("SummarizeSource: %v", err)
	}
	if artifact.Coverage.RecordCount != len(read.Messages) {
		t.Errorf("standalone coverage = %d, want %d", artifact.Coverage.RecordCount, len(read.Messages))
	}
	style := SummaryStyleBrief
	run, err := runSummary(read, read, nil, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Summary: &style,
	})
	if err != nil || run.artifact.Coverage.RecordCount != 1 {
		t.Fatalf("Codex run coverage=%d err=%v, want 1", run.artifact.Coverage.RecordCount, err)
	}
}
