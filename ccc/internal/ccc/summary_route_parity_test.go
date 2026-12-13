package ccc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestSummaryWithheldRecordsAreCountedLikeTheUnflaggedRunOnEverySeamRoute(t *testing.T) {
	conv := testConversation(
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
	for _, target := range summaryAllSeamTargets {
		t.Run(target, func(t *testing.T) {
			unflagged, selected, _ := convertSummaryPair(t, target, conv, ContinueOptions{})
			compared := []string{
				"system_records", "tool_role_messages", "unclassified_role_messages",
				"sidechain_messages", "whitespace_only_dialogue",
			}
			if target == TargetCodex || target == TargetClaude {
				compared = append(compared, "reasoning_text", "empty_user_messages")
			} else {
				compared = append(compared, "non_assistant_reasoning")
			}
			if target == TargetClaude {
				compared = append(compared, "message_model_attribution")
			}
			assertLossParity(t, selected.Losses, unflagged.Losses, true, compared...)
		})
	}
}

func TestSummaryPreservesEmptyCompactionBoundaryAndLossParity(t *testing.T) {
	t.Run("codex-to-claude-end-to-end", func(t *testing.T) {
		sourceRoot := t.TempDir()
		const sessionID = "0c8e5f21-0000-4000-8000-00000000cafe"
		path := filepath.Join(sourceRoot, "2026", "05", "04", "rollout-2026-05-04T09-15-00-"+sessionID+".jsonl")
		lines := []string{
			`{"timestamp":"2026-05-04T09:15:00Z","type":"session_meta","payload":{"cwd":"/home/user/code/example-api","id":"` + sessionID + `","originator":"codex_cli_rs"}}`,
			`{"timestamp":"2026-05-04T09:15:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"before boundary"}]}}`,
			`{"timestamp":"2026-05-04T09:16:00Z","type":"compacted","payload":{"message":"   "}}`,
			`{"timestamp":"2026-05-04T09:16:10Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"after boundary"}]}}`,
		}
		mustWriteTestFile(t, path, []byte(strings.Join(lines, "\n")+"\n"))
		cfg := fixtureConfig(t)
		cfg.AgentDirs[parser.AgentCodex] = []string{sourceRoot}

		handoff := filepath.Join(t.TempDir(), "handoff.md")
		mustWriteTestFile(t, handoff, []byte("External handoff after empty compaction.\n"))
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
				t.Fatalf("%s: Continue: %v", name, err)
			}
			data, err := os.ReadFile(res.TargetSession.Path)
			if err != nil {
				t.Fatalf("%s: read: %v", name, err)
			}
			return res, data
		}
		unflagged, _ := run("unflagged", nil)
		wantLoss := lossCount(t, unflagged.Conversion.Losses, "empty_compaction_summary")
		if wantLoss.Count != 1 || unflagged.Conversion.Carried.CompactionBoundaries != 1 {
			t.Fatalf("unflagged baseline: carried=%+v loss=%+v", unflagged.Conversion.Carried, wantLoss)
		}

		style, replaceMode, keep := SummaryStyleBrief, SummaryModeReplace, 2
		for _, arm := range []struct {
			name   string
			mutate func(*ContinueOptions)
		}{
			{"summary-prepend", func(o *ContinueOptions) { o.Summary = &style }},
			{"summary-replace", func(o *ContinueOptions) { o.Summary, o.SummaryMode, o.SummaryKeepRecent = &style, &replaceMode, &keep }},
			{"summary-file", func(o *ContinueOptions) { o.SummaryFile = &handoff }},
		} {
			t.Run(arm.name, func(t *testing.T) {
				res, data := run(arm.name, arm.mutate)
				if res.Conversion.Carried.CompactionBoundaries != 1 || res.Verification.Structure.State != VerificationStateVerified {
					t.Errorf("boundaries=%d structure=%+v", res.Conversion.Carried.CompactionBoundaries, res.Verification.Structure)
				}
				if got := lossCount(t, res.Conversion.Losses, "empty_compaction_summary"); got.Count != wantLoss.Count || got.Disposition != wantLoss.Disposition {
					t.Errorf("empty_compaction_summary = %+v, want %+v", got, wantLoss)
				}
				if !strings.Contains(string(data), `"subtype":"compact_boundary"`) || !strings.Contains(string(data), `"isCompactSummary":true`) {
					t.Errorf("missing Claude compaction boundary pair:\n%s", data)
				}
				reconcileSummaryDispositions(t, res)
			})
		}
	})

	t.Run("all-seam-routes", func(t *testing.T) {
		conv := testConversation(
			Message{Ordinal: 0, Role: "user", Dialogue: "before", DialogueProjected: true, SourceUUID: "u0"},
			Message{Ordinal: 1, Role: "assistant", IsSystem: true, IsCompactBoundary: true, Content: "", SourceUUID: "b1", SourceParentUUID: "u0"},
			Message{Ordinal: 2, Role: "assistant", Dialogue: "after", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "b1"},
		)
		for _, target := range summaryAllSeamTargets {
			t.Run(target, func(t *testing.T) {
				unflagged, selected, _ := convertSummaryPair(t, target, conv, ContinueOptions{})
				if selected.Carried.CompactionBoundaries != unflagged.Carried.CompactionBoundaries || selected.Carried.CompactionBoundaries != 1 {
					t.Errorf("boundaries = %d, unflagged = %d, want 1", selected.Carried.CompactionBoundaries, unflagged.Carried.CompactionBoundaries)
				}
				if target != TargetCodex {
					assertLossParity(t, selected.Losses, unflagged.Losses, true, "empty_compaction_summary")
				}
			})
		}
	})

	t.Run("plain-select-preserves-D2-empty-boundary-omission", func(t *testing.T) {
		conv := testConversation(
			Message{Ordinal: 0, Role: "user", Dialogue: "before", DialogueProjected: true, SourceUUID: "u0"},
			Message{Ordinal: 1, Role: "assistant", IsSystem: true, IsCompactBoundary: true, Content: "", DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "u0"},
			Message{Ordinal: 2, Role: "assistant", Dialogue: "after", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "b1"},
		)
		sel, report, err := selectFrom(conv, "0-2", false)
		if err != nil || report.Included.Count != 2 || report.Excluded.Count != 1 {
			t.Fatalf("selectFrom report=%+v err=%v", report, err)
		}
		for _, rec := range sel.records {
			if rec.message.IsCompactBoundary {
				t.Errorf("plain --select emitted empty boundary ordinal %d", rec.message.Ordinal)
			}
		}
	})
}

func TestSummaryReportsInactiveBranchRecordsParity(t *testing.T) {
	branched := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "root prompt", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "abandoned branch reply", DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "user", Dialogue: "abandoned branch follow-up", DialogueProjected: true, SourceUUID: "b2", SourceParentUUID: "b1"},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "active reply", DialogueProjected: true, SourceUUID: "a3", SourceParentUUID: "u0"},
		Message{Ordinal: 4, Role: "user", Dialogue: "active follow-up", DialogueProjected: true, SourceUUID: "u4", SourceParentUUID: "a3"},
	)
	in := targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}
	style, replaceMode, keep := SummaryStyleBrief, SummaryModeReplace, 2

	t.Run("binding-established-off-line-records", func(t *testing.T) {
		baseBinding := keepAll(branched)
		handles := baseBinding.recordHandles()
		offLine := multiOffLineBinding{boundSource: baseBinding, off: map[recordHandle]bool{handles[1]: true, handles[2]: true}}
		for _, target := range summaryAllSeamTargets {
			t.Run(target, func(t *testing.T) {
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("route %q: %v", target, err)
				}
				for _, mode := range []string{SummaryModePrepend, SummaryModeReplace} {
					opts := ContinueOptions{Ref: Ref{Provider: "claude", ID: "source-session"}, Target: target, Summary: &style}
					if mode == SummaryModeReplace {
						opts.SummaryMode, opts.SummaryKeepRecent = &replaceMode, &keep
					}
					run, err := runSummaryWithBinding(branched, branched, offLine, nil, "", opts)
					if err != nil {
						t.Fatalf("%s: runSummaryWithBinding: %v", mode, err)
					}
					selected, err := route.ConvertSelected(*run.selection, in)
					if err != nil {
						t.Fatalf("%s: ConvertSelected: %v", mode, err)
					}
					if got := lossCount(t, selected.Losses, "inactive_branch_records"); got.Count != 2 || got.Disposition != DispositionOmitted {
						t.Errorf("%s: inactive_branch_records = %+v, want 2 omitted", mode, got)
					}
					if bytes.Contains(selected.Data, []byte("abandoned branch")) {
						t.Errorf("%s: leaked off-line branch text", mode)
					}
				}
			})
		}
	})

	t.Run("unestablished-membership-linear-routes", func(t *testing.T) {
		handoff := filepath.Join(t.TempDir(), "handoff.md")
		mustWriteTestFile(t, handoff, []byte("Handoff for branched session.\n"))
		for _, target := range []string{TargetCodex, TargetOpenCode} {
			t.Run(target, func(t *testing.T) {
				for _, arm := range []struct {
					name string
					opts ContinueOptions
				}{
					{"summary-prepend", ContinueOptions{Summary: &style}},
					{"summary-replace", ContinueOptions{Summary: &style, SummaryMode: &replaceMode, SummaryKeepRecent: &keep}},
					{"summary-file", ContinueOptions{SummaryFile: &handoff}},
				} {
					unflagged, selected, _ := convertSummaryPair(t, target, branched, arm.opts)
					assertLossParity(t, selected.Losses, unflagged.Losses, true, "inactive_branch_records")
					if bytes.Contains(selected.Data, []byte("abandoned branch")) {
						t.Errorf("%s: leaked off-line branch text", arm.name)
					}
				}
			})
		}
	})
}

func TestSummaryWithheldEmptyWhitespaceAndUnresolvedRecordsParity(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true},
		Message{Ordinal: 1, Role: "user", DialogueProjected: true},
		Message{Ordinal: 2, Role: "user", Content: "tool rendering only", DialogueProjected: true},
		Message{Ordinal: 3, Role: "assistant", DialogueProjected: true},
		Message{Ordinal: 4, Role: "user", Dialogue: "   ", DialogueProjected: true},
		Message{Ordinal: 5, Role: "assistant", Dialogue: "\t\n", DialogueProjected: true},
		Message{Ordinal: 6, Role: "assistant", Content: "[Thinking]\ntrace\n[/Thinking]\nwords", ContentRendersThinking: true, Thinking: "trace"},
		Message{Ordinal: 7, Role: "user", DialogueProjected: true, ToolResults: []ToolResult{{ToolUseID: "orphan-call", Status: "completed", ContentRaw: "orphan output"}}},
		Message{Ordinal: 8, Role: "user", Dialogue: "   ", DialogueProjected: true, Thinking: "user trace"},
		Message{Ordinal: 9, Role: "user", Content: "[Thinking]\nu\n[/Thinking]\nwords", ContentRendersThinking: true, Thinking: "u"},
		Message{Ordinal: 10, Role: "assistant", Dialogue: "   ", DialogueProjected: true, Thinking: "a-ws-trace"},
		Message{Ordinal: 11, Role: "assistant", Dialogue: "done", DialogueProjected: true},
	)
	style, replaceMode, keep := SummaryStyleBrief, SummaryModeReplace, 2
	handoff := filepath.Join(t.TempDir(), "handoff.md")
	mustWriteTestFile(t, handoff, []byte("External handoff.\n"))
	for _, target := range summaryAllSeamTargets {
		t.Run(target, func(t *testing.T) {
			cats := []string{"empty_user_messages", "non_dialogue_content", "whitespace_only_dialogue", "unresolved_dialogue", "unpaired_tool_results", "reasoning_text"}
			if target != TargetCodex {
				cats = append(cats, "empty_assistant_messages")
			}
			for _, arm := range []struct {
				name        string
				opts        ContinueOptions
				checkParity bool
			}{
				{"prepend", ContinueOptions{Summary: &style}, true},
				{"replace", ContinueOptions{Summary: &style, SummaryMode: &replaceMode, SummaryKeepRecent: &keep}, false},
				{"summary-file", ContinueOptions{SummaryFile: &handoff}, true},
			} {
				t.Run(arm.name, func(t *testing.T) {
					unflagged, selected, _ := convertSummaryPair(t, target, conv, arm.opts)
					if arm.checkParity {
						assertLossParity(t, selected.Losses, unflagged.Losses, true, cats...)
					}
				})
			}
		})
	}
}

func TestSummaryLinearActiveLineFilterWithholdsOrphanedToolResultRow(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "root", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "abandoned call", DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "u0",
			ToolCalls: []ToolCall{{ToolUseID: "call-off", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "active branch", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "u0"},
		Message{Ordinal: 3, Role: "user", DialogueProjected: true, SourceUUID: "r3", SourceParentUUID: "a2",
			ToolResults: []ToolResult{{ToolUseID: "call-off", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 4, Role: "assistant", Dialogue: "done", DialogueProjected: true, SourceUUID: "a4", SourceParentUUID: "r3"},
	)
	for _, target := range []string{TargetCodex, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			unflagged, selected, _ := convertSummaryPair(t, target, conv, ContinueOptions{})
			assertLossParity(t, selected.Losses, unflagged.Losses, true, "inactive_branch_records", "unpaired_tool_results")
		})
	}
}

func TestSummaryPrependRespectsExplicitSelectWhitespaceOrphanRow(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "user", Dialogue: "   ", DialogueProjected: true, SourceUUID: "w1", SourceParentUUID: "u0",
			ToolResults: []ToolResult{{ToolUseID: "orphan-1", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "end", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "w1"},
	)
	spec := "0-2"
	sel, _, err := selectFrom(conv, spec, false)
	if err != nil || len(sel.records) != 3 {
		t.Fatalf("selectFrom len=%d err=%v, want 3", len(sel.records), err)
	}
	style := SummaryStyleBrief
	run, err := runSummary(conv, conv, &sel, "", ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex, Selection: &spec, Summary: &style,
	})
	if err != nil {
		t.Fatalf("runSummary: %v", err)
	}
	if !slices.Contains(run.originPositions, 1) || len(run.selection.withheld) != 0 {
		t.Errorf("originPositions=%v withheld=%d", run.originPositions, len(run.selection.withheld))
	}
	route, err := targetRouteFor(TargetCodex)
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if _, err := route.ConvertSelected(*run.selection, targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)}); !errors.Is(err, ErrUnrepresentableSelection) {
		t.Errorf("ConvertSelected err = %v, want ErrUnrepresentableSelection", err)
	}
}

func TestSummaryWithImplicitCompactionFiltersInactiveBranches(t *testing.T) {
	branched := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: strings.Repeat("detailed payload text ", 80), DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "abandoned branch reply", DialogueProjected: true, SourceUUID: "b1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "active reply", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "u0"},
		Message{Ordinal: 3, Role: "user", Dialogue: "active follow-up", DialogueProjected: true, SourceUUID: "u3", SourceParentUUID: "a2"},
	)
	path := filepath.Join(t.TempDir(), "branched.jsonl")
	mustWriteTestFile(t, path, []byte("probe\n"))
	branched.Source.SourcePath = path
	compact, style := CompactionPolicyDense, SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: branched},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
		Compact: &compact, Summary: &style,
	})
	if err != nil {
		t.Fatalf("Continue: %v", err)
	}
	if result.Conversion.Compaction == nil || result.Conversion.Compaction.Totals.RecordsCompacted == 0 {
		t.Fatalf("compaction = %+v", result.Conversion.Compaction)
	}
	if got := lossCount(t, result.Conversion.Losses, "inactive_branch_records"); got.Count != 1 || got.Disposition != DispositionOmitted {
		t.Errorf("inactive_branch_records = %+v", got)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if bytes.Contains(data, []byte("abandoned branch reply")) {
		t.Error("target leaked abandoned branch")
	}
	reconcileSummaryDispositions(t, result)
}

func TestSummaryWithheldUnresolvedRowDispositionIsOmittedNotSummarizedKept(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Content: "[Thinking]\ntrace\n[/Thinking]\nwords", ContentRendersThinking: true, Thinking: "trace", SourceUUID: "a1", SourceParentUUID: "u0"},
		Message{Ordinal: 2, Role: "assistant", Dialogue: "done", DialogueProjected: true, SourceUUID: "a2", SourceParentUUID: "a1"},
	)
	path := filepath.Join(t.TempDir(), "unresolved.jsonl")
	mustWriteTestFile(t, path, []byte("probe\n"))
	conv.Source.SourcePath = path
	style := SummaryStyleBrief
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: "claude", ID: "source-session"}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: conv},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone, Summary: &style,
	})
	if err != nil {
		t.Fatalf("Continue: %v", err)
	}
	if result.Conversion.Dispositions[1].Summary != SummaryDispositionOmitted ||
		result.Conversion.Dispositions[1].Disposition != "omitted" ||
		result.Conversion.Dispositions[0].Summary != SummaryDispositionSummarizedKept ||
		result.Conversion.Summary.Totals.RecordsSummarized != 2 {
		t.Errorf("dispositions=%+v totals=%+v", result.Conversion.Dispositions, result.Conversion.Summary.Totals)
	}
	reconcileSummaryDispositions(t, result)
}

func TestSummarySidechainCallWithholdsLinkedPureToolResultRow(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "start", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", IsSidechain: true, Dialogue: "subagent call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "call-side", Name: "Read", InputJSON: `{"file_path":"a"}`}}},
		Message{Ordinal: 2, Role: "user", DialogueProjected: true, SourceUUID: "r2", SourceParentUUID: "u0",
			ToolResults: []ToolResult{{ToolUseID: "call-side", Status: "completed", ContentRaw: "out"}}},
		Message{Ordinal: 3, Role: "assistant", Dialogue: "done", DialogueProjected: true, SourceUUID: "a3", SourceParentUUID: "r2"},
	)
	for _, target := range []string{TargetCodex, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			unflagged, selected, _ := convertSummaryPair(t, target, conv, ContinueOptions{})
			assertLossParity(t, selected.Losses, unflagged.Losses, true, "sidechain_messages", "unpaired_tool_results")
		})
	}
}

func TestSummaryLinearLegacyBranchWalkPreservesUnresolvedSourceParents(t *testing.T) {
	conv := testConversation(
		Message{Ordinal: 0, Role: "user", Dialogue: "first", DialogueProjected: true, SourceUUID: "u0"},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "detached", DialogueProjected: true, SourceUUID: "a1", SourceParentUUID: "missing-parent-uuid"},
		Message{Ordinal: 2, Role: "user", Dialogue: "follow-up", DialogueProjected: true, SourceUUID: "u2", SourceParentUUID: "a1"},
	)
	for _, target := range []string{TargetCodex, TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			unflagged, selected, _ := convertSummaryPair(t, target, conv, ContinueOptions{})
			assertLossParity(t, selected.Losses, unflagged.Losses, true, "unresolved_source_parents")
		})
	}
}
