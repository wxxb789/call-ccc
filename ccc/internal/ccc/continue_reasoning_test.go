package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	reasoningClaudeDialogueTrace = "Reading the fixture's own bytes before answering"
	reasoningClaudeOnlyTrace     = "The trace exists only as persisted reasoning text"
	reasoningClaudeUserTrace     = "A user row's trace is not assistant reasoning"
	reasoningClaudeLongPrefix    = "重试预算🚀重试预算🚀"
	reasoningCodexDialogueTrace  = "Reading the rollout before answering"
	reasoningCodexOnlyTrace      = "The trace exists only as persisted reasoning text"
	reasoningSecretValue         = "abcabcabcabcabcabc"
)

type reasoningRouteCase struct {
	name   string
	ref    Ref
	target string
	source string
}

func reasoningRouteCases() []reasoningRouteCase {
	claudeSource := "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl"
	cases := make([]reasoningRouteCase, 0, 5)
	for _, target := range []string{TargetCodex, TargetPi, TargetOMP, TargetOpenCode} {
		cases = append(cases, reasoningRouteCase{
			name: "claude-to-" + target, ref: claudeReasoningFixtureRef, target: target,
			source: claudeSource,
		})
	}
	return append(cases, reasoningRouteCase{
		name: "codex-to-claude", ref: codexReasoningFixtureRef, target: TargetClaude,
		source: "codex/2026/05/10/rollout-2026-05-10T09-30-00-" + codexReasoningFixtureRef.ID + ".jsonl",
	})
}

type reasoningRouteRun struct {
	result ContinueResult
	bytes  []byte
}

func runReasoningRoute(
	t *testing.T, item reasoningRouteCase, mutate func(*ContinueOptions),
) reasoningRouteRun {
	t.Helper()
	options := ContinueOptions{
		Ref:          item.ref,
		Target:       item.target,
		Config:       fixtureConfig(t),
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
		Verify:       VerifyNone,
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
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("%s: structure = %+v", item.name, result.Verification.Structure)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("%s: reading the installed session: %v", item.name, err)
	}
	return reasoningRouteRun{result: result, bytes: data}
}

func reasoningModeOptions(mode string) func(*ContinueOptions) {
	return func(options *ContinueOptions) { options.Reasoning = new(mode) }
}

func encodedReport(t *testing.T, result ContinueResult) []byte {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encoding the conversion report: %v", err)
	}
	return encoded
}

func reasoningLossCount(result ContinueResult, category string) (int, bool) {
	for _, loss := range result.Conversion.Losses {
		if loss.Category == category {
			return loss.Count, true
		}
	}
	return 0, false
}

func reasoningDisposition(result ContinueResult, ordinal int) (SelectionDisposition, bool) {
	for _, row := range result.Conversion.Dispositions {
		if row.Ordinal == ordinal {
			return row, true
		}
	}
	return SelectionDisposition{}, false
}

// TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact is D4's end-to-end arm: all five seam routes
// lower the committed fixtures, verify structurally, and leave the source bytes untouched.
func TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact(t *testing.T) {
	stubOpenCodeImporter(t)
	digests := map[string]string{}
	for _, item := range reasoningRouteCases() {
		modes := []string{ReasoningModeDrop, ReasoningModeNote}
		if item.ref.Provider == claudeCodeProvider && item.target != TargetCodex {
			modes = append(modes, ReasoningModePreserve, ReasoningModeExcerpt)
		}
		for _, mode := range modes {
			t.Run(item.name+"-"+mode, func(t *testing.T) {
				sourcePath := fixturePath(t, item.source)
				sourceBefore := hashFile(t, sourcePath)
				run := runReasoningRoute(t, item, reasoningModeOptions(mode))
				if after := hashFile(t, sourcePath); after != sourceBefore {
					t.Errorf("the source changed: %s -> %s", sourceBefore, after)
				}
				report := run.result.Conversion.Reasoning
				if report == nil || report.Mode != mode {
					t.Fatalf("conversion.reasoning = %+v", report)
				}
				native := item.target == TargetPi || item.target == TargetOMP ||
					item.target == TargetOpenCode
				if report.TargetNativeReasoning != native {
					t.Errorf("target_native_reasoning = %t on %s", report.TargetNativeReasoning, item.target)
				}
				for _, trace := range report.Traces {
					row, ok := reasoningDisposition(run.result, trace.Ordinal)
					if !ok || row.Reasoning == "" {
						t.Errorf("ordinal %d has no reasoning disposition: %+v", trace.Ordinal, row)
					}
					key := item.ref.ID + "|" + strconv.Itoa(trace.Ordinal)
					if held, ok := digests[key]; ok && held != trace.OriginalSHA256 {
						t.Errorf("ordinal %d digest moved between routes: %s vs %s",
							trace.Ordinal, held, trace.OriginalSHA256)
					}
					digests[key] = trace.OriginalSHA256
				}
				switch mode {
				case ReasoningModeDrop:
					if report.Totals.TracesDropped == 0 {
						t.Error("a drop run dropped no trace")
					}
					for _, traceText := range reasoningDroppedTexts(item.ref) {
						if bytes.Contains(run.bytes, []byte(traceText)) {
							t.Errorf("the target holds a dropped trace: %q", traceText)
						}
					}
					if bytes.Contains(run.bytes, []byte("[ccc:reasoning")) {
						t.Error("a drop run wrote a reasoning marker")
					}
				case ReasoningModeNote:
					if report.Totals.TracesNoted == 0 {
						t.Error("a note run noted no trace")
					}
					if !bytes.Contains(run.bytes, []byte("[ccc:reasoning mode=note")) {
						t.Error("the target holds no note envelope")
					}
				case ReasoningModePreserve:
					if report.Totals.TracesPreserved == 0 {
						t.Error("a preserve run preserved no trace")
					}
					if !bytes.Contains(run.bytes, []byte(reasoningClaudeLongPrefix)) {
						t.Error("the preserved trace is not verbatim in the target")
					}
					if bytes.Contains(run.bytes, []byte("[ccc:reasoning")) {
						t.Error("a preserve run wrote a provenance marker")
					}
				case ReasoningModeExcerpt:
					if report.Totals.TracesExcerpted == 0 {
						t.Error("an excerpt run excerpted no trace")
					}
					if !bytes.Contains(run.bytes, []byte("[ccc:reasoning mode=excerpt")) {
						t.Error("the target holds no excerpt provenance header")
					}
					if bytes.Contains(run.bytes, []byte(strings.Repeat("重试预算🚀", 120))) {
						t.Error("the excerpt still holds the unbounded multi-byte run")
					}
				}
				if item.target == TargetCodex && bytes.Contains(run.bytes, []byte(`"type":"reasoning"`)) {
					t.Error("the Codex target holds a forged reasoning item")
				}
				if item.target == TargetClaude && bytes.Contains(run.bytes, []byte(`"type":"thinking"`)) {
					t.Error("the Claude target holds a forged thinking block")
				}
			})
		}
	}
}

func reasoningDroppedTexts(ref Ref) []string {
	if ref.Provider == claudeCodeProvider {
		return []string{reasoningClaudeDialogueTrace, reasoningClaudeOnlyTrace,
			reasoningClaudeUserTrace, reasoningClaudeLongPrefix}
	}
	return []string{reasoningCodexDialogueTrace, reasoningCodexOnlyTrace}
}

func TestReasoningComposesWithSelectionRedactionCompactionAndSummary(t *testing.T) {
	sourcePath := fixturePath(t, "claude/-home-user-code-reasoning/"+claudeReasoningFixtureRef.ID+".jsonl")
	sourceBefore := hashFile(t, sourcePath)
	selection, style, policy := "0-4", SummaryStyleBrief, CompactionPolicyLight
	compactBytes := 512
	run := runReasoningRoute(t, reasoningRouteCase{
		name: "claude-to-codex", ref: claudeReasoningFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.Selection = &selection
		options.Redact = new(RedactionCategorySecrets)
		options.Reasoning = new(ReasoningModeNote)
		options.Compact = &policy
		options.CompactMaxBytes = &compactBytes
		options.ProtectRecent = new(0)
		options.Summary = &style
	})
	if after := hashFile(t, sourcePath); after != sourceBefore {
		t.Errorf("the source changed during the composed run")
	}
	for _, marker := range []string{"[ccc:reasoning mode=note", "[ccc:redacted category=secrets",
		"[ccc:compacted policy=light", "[ccc:summary schema=ccc-summary/v1"} {
		if !bytes.Contains(run.bytes, []byte(marker)) {
			t.Errorf("the composed target holds no %q marker", marker)
		}
	}
	if bytes.Contains(run.bytes, []byte(reasoningSecretValue)) {
		t.Error("the composed target holds the synthetic secret")
	}
	conversion := run.result.Conversion
	if conversion.Reasoning == nil || conversion.Redaction == nil ||
		conversion.Compaction == nil || conversion.Summary == nil || conversion.Selection == nil {
		t.Fatalf("the composed report lacks a block: %+v", conversion)
	}
	reasoningSpans := 0
	for _, span := range conversion.Redaction.RedactedSpans {
		if span.Kind == RedactionSpanReasoning {
			reasoningSpans++
		}
	}
	if reasoningSpans == 0 {
		t.Error("no surviving reasoning trace was redacted")
	}
	if count, ok := reasoningLossCount(run.result, redactionLossReasoning); !ok || count == 0 {
		t.Errorf("redacted_reasoning = %d (present=%t)", count, ok)
	}
	if count, ok := reasoningLossCount(run.result, reasoningLossDemoted); !ok ||
		count != conversion.Reasoning.Totals.TracesNoted {
		t.Errorf("reasoning_traces_demoted_to_note = %d (present=%t)", count, ok)
	}
	for _, trace := range conversion.Reasoning.Traces {
		row, ok := reasoningDisposition(run.result, trace.Ordinal)
		if !ok {
			t.Fatalf("no disposition row for ordinal %d", trace.Ordinal)
		}
		if row.Reasoning != trace.Action && !(trace.Action == ReasoningActionSkippedNonAssistant &&
			row.Reasoning == ReasoningDispositionSkipped) &&
			!(strings.HasPrefix(trace.Action, "skipped_") &&
				row.Reasoning == ReasoningDispositionSkipped) {
			t.Errorf("ordinal %d reasoning column = %q, action %q",
				trace.Ordinal, row.Reasoning, trace.Action)
		}
		if row.Redaction == "" || row.Compaction == "" || row.Summary == "" {
			t.Errorf("ordinal %d does not reconcile every column: %+v", trace.Ordinal, row)
		}
	}
}

// TestReasoningRedactsSurvivingTracesBeforeNoteAndExcerpt is the zero-leak invariant: with both flags
// active, a secret inside a surviving trace is replaced before the trace is excerpted or demoted.
func TestReasoningRedactsSurvivingTracesBeforeNoteAndExcerpt(t *testing.T) {
	stubOpenCodeImporter(t)
	cases := []struct {
		name  string
		item  reasoningRouteCase
		mode  string
		spans bool
	}{
		{"codex-note", reasoningRouteCase{ref: claudeReasoningFixtureRef, target: TargetCodex,
			name: "codex-note", source: "claude/-home-user-code-reasoning/" +
				claudeReasoningFixtureRef.ID + ".jsonl"}, ReasoningModeNote, true},
		{"pi-excerpt", reasoningRouteCase{ref: claudeReasoningFixtureRef, target: TargetPi,
			name: "pi-excerpt", source: "claude/-home-user-code-reasoning/" +
				claudeReasoningFixtureRef.ID + ".jsonl"}, ReasoningModeExcerpt, true},
		{"pi-preserve", reasoningRouteCase{ref: claudeReasoningFixtureRef, target: TargetPi,
			name: "pi-preserve", source: "claude/-home-user-code-reasoning/" +
				claudeReasoningFixtureRef.ID + ".jsonl"}, ReasoningModePreserve, true},
		{"codex-drop", reasoningRouteCase{ref: claudeReasoningFixtureRef, target: TargetCodex,
			name: "codex-drop", source: "claude/-home-user-code-reasoning/" +
				claudeReasoningFixtureRef.ID + ".jsonl"}, ReasoningModeDrop, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			run := runReasoningRoute(t, test.item, func(options *ContinueOptions) {
				options.Redact = new(RedactionCategorySecrets)
				options.Reasoning = new(test.mode)
			})
			if bytes.Contains(run.bytes, []byte(reasoningSecretValue)) {
				t.Fatal("the target holds the secret")
			}
			encoded, err := json.Marshal(run.result)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded, []byte(reasoningSecretValue)) {
				t.Fatal("the report holds the secret")
			}
			for _, warning := range run.result.Warnings {
				if strings.Contains(warning, reasoningSecretValue) {
					t.Fatalf("a warning holds the secret: %q", warning)
				}
			}
			spans := 0
			for _, span := range run.result.Conversion.Redaction.RedactedSpans {
				if span.Kind == RedactionSpanReasoning {
					spans++
				}
			}
			if (spans > 0) != test.spans {
				t.Errorf("reasoning_trace spans = %d, want present=%t", spans, test.spans)
			}
			count, present := reasoningLossCount(run.result, redactionLossReasoning)
			if test.spans && (!present || count == 0) {
				t.Errorf("redacted_reasoning = %d (present=%t), want a surviving-trace loss",
					count, present)
			}
			if !test.spans && count != 0 {
				t.Errorf("a drop run counts redacted_reasoning = %d", count)
			}
		})
	}
}

func TestReasoningZeroTraceIdentityFallbackKeepsTheUnflaggedBytes(t *testing.T) {
	item := reasoningRouteCase{
		name: "codex-to-claude", ref: codexRedactionFixtureRef, target: TargetClaude,
		source: "codex/2026/05/09/rollout-2026-05-09T09-00-00-" + codexRedactionFixtureRef.ID + ".jsonl",
	}
	mode := ReasoningModeNote
	options := ContinueOptions{
		Ref: item.ref, Target: item.target, Config: fixtureConfig(t), TargetHome: t.TempDir(),
		TargetBinary: missingTargetBinary, Verify: VerifyNone,
	}
	baseline, err := Continue(context.Background(), options)
	if err != nil {
		t.Fatalf("the baseline conversion: %v", err)
	}
	baselineBytes, err := os.ReadFile(baseline.TargetSession.Path)
	if err != nil {
		t.Fatal(err)
	}
	options.TargetHome = t.TempDir()
	options.Reasoning = &mode
	flagged, err := Continue(context.Background(), options)
	if err != nil {
		t.Fatalf("the zero-trace reasoning conversion: %v", err)
	}
	flaggedBytes, err := os.ReadFile(flagged.TargetSession.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keepAllCanonicalForm(item.target, baselineBytes, flaggedBytes); err != nil {
		t.Fatalf("a zero-trace reasoning run moved the conversion's bytes: %v", err)
	}
	report := flagged.Conversion.Reasoning
	if report == nil || len(report.Traces) != 0 || len(report.AffectedOrdinals) != 0 ||
		report.Totals.TracesFound != 0 {
		t.Fatalf("zero-trace report = %+v", report)
	}
	if report.Detail == "" {
		t.Error("the zero-trace report states no detail")
	}
	if flagged.Conversion.Selection != nil {
		t.Error("a zero-trace run carried a selection")
	}
	for _, loss := range flagged.Conversion.Losses {
		if strings.HasPrefix(loss.Category, "reasoning_traces_") {
			t.Errorf("a zero-trace run reports %q", loss.Category)
		}
	}
	rows := flagged.Conversion.Dispositions
	if len(rows) == 0 {
		t.Fatal("the zero-trace run reports no disposition table")
	}
	for _, row := range rows {
		if row.Planned != compactionPlanKept || row.Disposition != compactionDispositionKept {
			t.Errorf("row %d plan = %s/%s, want keep/kept", row.Position, row.Planned, row.Disposition)
		}
		if row.Reasoning != ReasoningActionUnchanged {
			t.Errorf("row %d reasoning = %q, want unchanged", row.Position, row.Reasoning)
		}
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(`"traces":[]`)) ||
		!bytes.Contains(encoded, []byte(`"affected_ordinals":[]`)) {
		t.Errorf("the zero-trace report holds a null array: %s", encoded)
	}
}

// TestReasoningZeroOpRequestRefiltersTheImplicitSelectionForTheTarget is PR #45's P2 arm: redaction hands
// every reasoning-only row to an active reasoning request, so a request that rewrote no trace still owes
// the target's delivery rule instead of handing the writer a record it holds no row for.
func TestReasoningZeroOpRequestRefiltersTheImplicitSelectionForTheTarget(t *testing.T) {
	stubOpenCodeImporter(t)
	regions := "0"
	claudeSource := "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl"
	routes := []reasoningRouteCase{
		{name: "claude-to-codex", ref: claudeReasoningFixtureRef, target: TargetCodex,
			source: claudeSource},
		{name: "claude-to-pi", ref: claudeReasoningFixtureRef, target: TargetPi, source: claudeSource},
		{name: "claude-to-omp", ref: claudeReasoningFixtureRef, target: TargetOMP, source: claudeSource},
		{name: "claude-to-opencode", ref: claudeReasoningFixtureRef, target: TargetOpenCode,
			source: claudeSource},
		{name: "codex-to-claude", ref: codexReasoningFixtureRef, target: TargetClaude,
			source: "codex/2026/05/10/rollout-2026-05-10T09-30-00-" + codexReasoningFixtureRef.ID + ".jsonl"},
	}
	redacted := func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets)
	}
	type arm struct {
		name      string
		mode      string
		regions   *string
		unchanged bool
	}
	for _, item := range routes {
		route, err := targetRouteFor(item.target)
		if err != nil {
			t.Fatalf("%s: %v", item.name, err)
		}
		baseline := runReasoningRoute(t, item, redacted)
		wantReasoning, wantCarried := reasoningLossCount(baseline.result, "reasoning_text")
		if route.WithholdsReasoningOnly && (!wantCarried || wantReasoning == 0) {
			t.Fatalf("%s: the unflagged run counts reasoning_text = %d (present=%t)",
				item.name, wantReasoning, wantCarried)
		}
		arms := []arm{
			{name: "drop-regions-0", mode: ReasoningModeDrop, regions: &regions, unchanged: true},
			{name: "note-regions-0", mode: ReasoningModeNote, regions: &regions, unchanged: true},
		}
		if item.name == "claude-to-codex" {
			// A drop that rewrote one trace still leaves the reasoning-only row to the delivery rule.
			traced := "1"
			arms = append(arms, arm{name: "drop-regions-1", mode: ReasoningModeDrop, regions: &traced})
		}
		for _, arm := range arms {
			t.Run(item.name+"-"+arm.name, func(t *testing.T) {
				run := runReasoningRoute(t, item, func(options *ContinueOptions) {
					redacted(options)
					options.Reasoning = new(arm.mode)
					options.ReasoningRegions = arm.regions
				})
				report := run.result.Conversion.Reasoning
				if report == nil || report.Totals.modified() != !arm.unchanged {
					t.Fatalf("conversion.reasoning totals = %+v, want modified=%t",
						report, !arm.unchanged)
				}
				// A target that holds the trace writes it either way: an active request widens the
				// redaction pass's own scan, so only a withholding target's bytes are the unflagged ones.
				if arm.unchanged && route.WithholdsReasoningOnly {
					if _, err := keepAllCanonicalForm(item.target, baseline.bytes, run.bytes); err != nil {
						t.Errorf("a reasoning request that rewrote no trace moved the bytes: %v", err)
					}
					reasoning, carried := reasoningLossCount(run.result, "reasoning_text")
					if carried != wantCarried || reasoning != wantReasoning {
						t.Errorf("reasoning_text = %d (present=%t), want the unflagged %d (present=%t)",
							reasoning, carried, wantReasoning, wantCarried)
					}
				}
				reasoningOnly := 0
				for _, trace := range report.Traces {
					if !trace.ReasoningOnly {
						continue
					}
					plan := planName(planEmit)
					if route.WithholdsReasoningOnly {
						plan = planName(planOmit)
					}
					reasoningOnly++
					row, ok := reasoningDisposition(run.result, trace.Ordinal)
					omitted := ok && row.Disposition == "omitted"
					if !ok || row.Planned != plan || omitted != route.WithholdsReasoningOnly {
						t.Errorf("the reasoning-only record at ordinal %d = %+v, want %s on %s",
							trace.Ordinal, row, plan, item.target)
					}
				}
				if reasoningOnly == 0 {
					t.Errorf("no reasoning-only record was carried out of the read: %+v", report.Traces)
				}
				for _, payload := range [][]byte{run.bytes, encodedReport(t, run.result)} {
					if bytes.Contains(payload, []byte(reasoningSecretValue)) {
						t.Error("the conversion holds the secret")
					}
				}
			})
		}
	}
}

func TestReasoningPreserveWithoutRegionsIsAnAuditedIdentityPass(t *testing.T) {
	item := reasoningRouteCase{
		name: "claude-to-pi", ref: claudeReasoningFixtureRef, target: TargetPi,
		source: "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl",
	}
	baseline := runReasoningRoute(t, item, nil)
	preserved := runReasoningRoute(t, item, reasoningModeOptions(ReasoningModePreserve))
	if _, err := keepAllCanonicalForm(TargetPi, baseline.bytes, preserved.bytes); err != nil {
		t.Fatalf("a preserve pass with no regions moved the bytes: %v", err)
	}
	report := preserved.result.Conversion.Reasoning
	if report.Totals.TracesPreserved == 0 || report.Totals.TracesDropped != 0 ||
		report.Totals.TracesExcerpted != 0 || report.Totals.TracesNoted != 0 {
		t.Errorf("preserve totals = %+v", report.Totals)
	}
	if report.Detail == "" {
		t.Error("the identity pass states no detail")
	}
	if preserved.result.Conversion.Selection != nil {
		t.Error("the identity pass carried a closed selection")
	}
}

func TestReasoningRefusesAnArchiveReadBeforeAnyLowering(t *testing.T) {
	home := t.TempDir()
	mode := ReasoningModeNote
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:          Ref{Provider: codexProvider, ID: codexReasoningFixtureRef.ID},
		Target:       TargetClaude,
		Reasoning:    &mode,
		Reader:       &archiveCoreReads{},
		Config:       fixtureConfig(t),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		Verify:       VerifyNone,
	})
	if !errors.Is(err, ErrReasoningSourceUnsupported) {
		t.Fatalf("error = %v, want ErrReasoningSourceUnsupported", err)
	}
	if IsReasoningRefusal(err) {
		t.Error("a read-dependent refusal was classified as a usage error")
	}
	entries, walkErr := os.ReadDir(home)
	if walkErr == nil && len(entries) != 0 {
		t.Errorf("the refused run wrote %d entr(ies) under the target home", len(entries))
	}
	if !strings.Contains(err.Error(), "archive") {
		t.Errorf("the refusal does not name the read it refused: %v", err)
	}
}

// TestReasoningDropScansTheTracesItsRegionsLeaveInPlace pins the zero-leak composition for a
// region-scoped drop: an out-of-region trace survives the drop and is written natively, so the active
// redaction matcher has to scan it like every other surviving trace.
func TestReasoningDropScansTheTracesItsRegionsLeaveInPlace(t *testing.T) {
	regions := "2"
	run := runReasoningRoute(t, reasoningRouteCase{name: "claude-to-pi",
		ref: claudeReasoningFixtureRef, target: TargetPi,
		source: "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets)
		options.Reasoning = new(ReasoningModeDrop)
		options.ReasoningRegions = &regions
	})
	if bytes.Contains(run.bytes, []byte(reasoningSecretValue)) {
		t.Fatal("the target holds a secret from a trace the drop left in place")
	}
	actions := map[int]string{}
	for _, trace := range run.result.Conversion.Reasoning.Traces {
		actions[trace.Ordinal] = trace.Action
	}
	if actions[1] != ReasoningActionUnchanged || actions[2] != ReasoningActionDropped {
		t.Errorf("region-scoped drop actions = %v, want 1 unchanged and 2 dropped", actions)
	}
	scanned, redacted := 0, 0
	for _, span := range run.result.Conversion.Redaction.RedactedSpans {
		if span.Kind != RedactionSpanReasoning {
			continue
		}
		scanned++
		if span.Ordinal == 1 {
			redacted++
		}
	}
	if scanned == 0 || redacted == 0 {
		t.Errorf("reasoning_trace spans = %d (%d at ordinal 1), want the surviving trace scanned",
			scanned, redacted)
	}
}

// TestReasoningNoteTruncationIsCountedAsAnExcerptLoss pins the loss vocabulary: a note bounded by
// --reasoning-max-bytes is a narrowing the report names, like an excerpt.
func TestReasoningNoteTruncationIsCountedAsAnExcerptLoss(t *testing.T) {
	budget := 64
	run := runReasoningRoute(t, reasoningRouteCase{name: "claude-to-codex",
		ref: claudeReasoningFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.Reasoning = new(ReasoningModeNote)
		options.ReasoningMaxBytes = &budget
	})
	report := run.result.Conversion.Reasoning
	truncated := 0
	for _, trace := range report.Traces {
		if trace.Action == ReasoningActionNoted && trace.Truncated {
			truncated++
		}
	}
	if truncated == 0 {
		t.Fatal("no noted trace was bounded by the 64-byte budget")
	}
	if report.Totals.TracesExcerpted != 0 {
		t.Errorf("a note run counts excerpted traces: %+v", report.Totals)
	}
	count, present := reasoningLossCount(run.result, reasoningLossExcerpt)
	if !present || count != truncated {
		t.Errorf("reasoning_traces_excerpted = %d (present=%t), want %d truncated note(s)",
			count, present, truncated)
	}
	for _, loss := range run.result.Conversion.Losses {
		if loss.Category == reasoningLossExcerpt && loss.Disposition != DispositionNarrowed {
			t.Errorf("the excerpt loss disposition = %q, want %s",
				loss.Disposition, DispositionNarrowed)
		}
	}
}

// TestReasoningDispositionNamesEveryExcludedRecord pins the reconciled table: a record an explicit
// selection left out is `omitted` on the reasoning column, exactly as it is on the redaction column.
func TestReasoningDispositionNamesEveryExcludedRecord(t *testing.T) {
	selection, mode := "1-4", ReasoningModeDrop
	run := runReasoningRoute(t, reasoningRouteCase{name: "claude-to-codex",
		ref: claudeReasoningFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-reasoning/" + claudeReasoningFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.Selection = &selection
		options.Redact = new(RedactionCategorySecrets)
		options.Reasoning = &mode
	})
	row, ok := reasoningDisposition(run.result, 0)
	if !ok {
		t.Fatal("the excluded record has no disposition row")
	}
	if row.Reasoning != ReasoningDispositionOmitted {
		t.Errorf("the excluded record's reasoning column = %q, want %q",
			row.Reasoning, ReasoningDispositionOmitted)
	}
	if row.Redaction != RedactionDispositionOmitted {
		t.Errorf("the excluded record's redaction column = %q, want %q",
			row.Redaction, RedactionDispositionOmitted)
	}
}

// runReasoningSyntheticRoute converts a document a case builds by hand, through the real pipeline and a
// fake reader: the run keeps every stage's own answers rather than a fixture's, and the source bytes it
// measures are a file the case wrote.
func runReasoningSyntheticRoute(
	t *testing.T, read Conversation, mutate func(*ContinueOptions),
) reasoningRouteRun {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("writing the source bytes: %v", err)
	}
	read.Source.SourcePath = path
	options := ContinueOptions{
		Ref: Ref{Provider: read.Source.Provider, ID: read.Source.SessionID}, Target: TargetCodex,
		Config: fixtureConfig(t), Reader: &summaryFakeReader{conversation: read},
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
	}
	if mutate != nil {
		mutate(&options)
	}
	result, err := Continue(context.Background(), options)
	if err != nil {
		t.Fatalf("continuing the synthetic session: %v", err)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("reading the installed session: %v", err)
	}
	return reasoningRouteRun{result: result, bytes: data}
}

// TestReasoningKeepsTheUnflaggedLossesForWithheldAndOffLineRows is P1-1's end-to-end arm: records the
// unflagged walk withholds or leaves off a linear target's line are never rewritten or audited, so the
// losses the writer reports for them, and the count of notes it writes, stay the unflagged answers.
func TestReasoningKeepsTheUnflaggedLossesForWithheldAndOffLineRows(t *testing.T) {
	baseline := runReasoningSyntheticRoute(t, reasoningBranchConversation(), nil)
	for _, category := range []string{"sidechain_messages", "inactive_branch_records"} {
		if count, present := reasoningLossCount(baseline.result, category); !present || count == 0 {
			t.Fatalf("the unflagged run reports %s = %d (present=%t)", category, count, present)
		}
	}
	flagged := runReasoningSyntheticRoute(t, reasoningBranchConversation(),
		reasoningModeOptions(ReasoningModeNote))
	for _, category := range []string{"sidechain_messages", "inactive_branch_records"} {
		want, _ := reasoningLossCount(baseline.result, category)
		got, present := reasoningLossCount(flagged.result, category)
		if !present || got != want {
			t.Errorf("%s = %d (present=%t), want the unflagged %d", category, got, present, want)
		}
	}
	audited := map[int]string{}
	for _, trace := range flagged.result.Conversion.Reasoning.Traces {
		audited[trace.Ordinal] = trace.Action
	}
	for _, ordinal := range []int{3, 6} {
		if _, present := audited[ordinal]; present {
			t.Errorf("ordinal %d was audited: %v", ordinal, audited)
		}
	}
	if audited[5] != ReasoningActionSkippedNonAssistant {
		t.Errorf("ordinal 5's action = %q, want the non-assistant skip", audited[5])
	}
	demoted, _ := reasoningLossCount(flagged.result, reasoningLossDemoted)
	written := 0
	for _, trace := range flagged.result.Conversion.Reasoning.Traces {
		envelope := "mode=note source=claude ordinal=" + strconv.Itoa(trace.Ordinal) + " orig_bytes="
		present := bytes.Contains(flagged.bytes, []byte(envelope))
		if present != (trace.Action == ReasoningActionNoted) {
			t.Errorf("ordinal %d was %s and its envelope present = %t", trace.Ordinal,
				trace.Action, present)
		}
		if present {
			written++
		}
	}
	if written != demoted {
		t.Errorf("%d note(s) written against reasoning_traces_demoted_to_note = %d", written, demoted)
	}
	for _, absent := range []string{"abandoned trace", "sidechain trace"} {
		if bytes.Contains(flagged.bytes, []byte(absent)) {
			t.Errorf("the target holds %q from a record the unflagged walk never delivers", absent)
		}
	}
}

// TestReasoningRedactsEveryTraceTheTargetsHoldNoNativeSlotFor is P1-1's zero-leak arm and P2-1's scan
// arm: a reasoning-only row the target has no native slot for is handed to the transform rather than
// withheld before it, so its trace is redacted first and the transform's own action and the redaction's
// span are both reported.
func TestReasoningRedactsEveryTraceTheTargetsHoldNoNativeSlotFor(t *testing.T) {
	soaked := func(mode string) func(*ContinueOptions) {
		return func(options *ContinueOptions) {
			options.Redact = new(RedactionCategorySecrets)
			options.Reasoning = new(mode)
		}
	}
	noted := runReasoningSyntheticRoute(t, reasoningBranchConversation(), soaked(ReasoningModeNote))
	spans := map[int]bool{}
	for _, span := range noted.result.Conversion.Redaction.RedactedSpans {
		if span.Kind == RedactionSpanReasoning {
			spans[span.Ordinal] = true
		}
	}
	for _, ordinal := range []int{1, 2, 4, 5} {
		if !spans[ordinal] {
			t.Errorf("ordinal %d's surviving trace was not scanned", ordinal)
		}
	}
	if spans[3] || spans[6] {
		t.Errorf("a record the unflagged walk never delivers was scanned: %v", spans)
	}
	if count, _ := reasoningLossCount(noted.result, redactionLossReasoning); count != 4 {
		t.Errorf("redacted_reasoning = %d, want the four surviving traces", count)
	}
	if count, _ := reasoningLossCount(noted.result, reasoningLossDemoted); count != 3 {
		t.Errorf("reasoning_traces_demoted_to_note = %d, want three", count)
	}
	if payload := encodedReport(t, noted.result); bytes.Contains(payload, []byte(reasoningSecretValue)) {
		t.Error("the report holds the secret")
	}
	if !bytes.Contains(noted.bytes, []byte("[ccc:reasoning mode=note")) {
		t.Error("the noted run wrote no envelope")
	}
	if bytes.Contains(noted.bytes, []byte(reasoningSecretValue)) {
		t.Error("the target holds the secret")
	}
	dropped := runReasoningSyntheticRoute(t, reasoningBranchConversation(), soaked(ReasoningModeDrop))
	for _, span := range dropped.result.Conversion.Redaction.RedactedSpans {
		if span.Kind == RedactionSpanReasoning {
			t.Errorf("a dropped trace was scanned: ordinal %d", span.Ordinal)
		}
	}
	if count, _ := reasoningLossCount(dropped.result, reasoningLossDropped); count != 4 {
		t.Errorf("reasoning_traces_dropped = %d, want four", count)
	}
	if count, present := reasoningLossCount(dropped.result, reasoningLossDemoted); present && count != 0 {
		t.Errorf("a drop run reports %d demoted traces", count)
	}
	if bytes.Contains(dropped.bytes, []byte(reasoningSecretValue)) ||
		bytes.Contains(encodedReport(t, dropped.result), []byte(reasoningSecretValue)) {
		t.Error("the drop run leaked the secret")
	}
	if bytes.Contains(dropped.bytes, []byte("[ccc:reasoning mode=note")) {
		t.Error("the drop run wrote a note")
	}
}

// TestReasoningComposedWithRedactionAndSummaryKeepsEveryDispositionColumn pins P2-2's table: every stage
// states its own column on every record, and a run that named no --select states no requirement.
func TestReasoningComposedWithRedactionAndSummaryKeepsEveryDispositionColumn(t *testing.T) {
	style, policy := SummaryStyleBrief, CompactionPolicyLight
	light := 512
	compose := func(selection *string) func(*ContinueOptions) {
		return func(options *ContinueOptions) {
			options.Redact = new(RedactionCategorySecrets)
			options.Reasoning = new(ReasoningModeNote)
			options.Compact = &policy
			options.CompactMaxBytes = &light
			options.ProtectRecent = new(0)
			options.Summary = &style
			options.Selection = selection
		}
	}
	for _, arm := range []struct {
		name      string
		selection *string
	}{
		{name: "implicit"},
		{name: "explicit", selection: new("0-4")},
	} {
		t.Run(arm.name, func(t *testing.T) {
			run := runReasoningSyntheticRoute(t, reasoningBranchConversation(), compose(arm.selection))
			rows := run.result.Conversion.Dispositions
			if len(rows) == 0 {
				t.Fatal("the composed run reports no disposition table")
			}
			for _, row := range rows {
				if row.Redaction == "" || row.Reasoning == "" || row.Compaction == "" ||
					row.Summary == "" {
					t.Errorf("row %d does not reconcile every column: %+v", row.Position, row)
				}
				if arm.selection == nil && row.Requirement != "" {
					t.Errorf("row %d states requirement %q on a run that named none",
						row.Position, row.Requirement)
				}
				if arm.selection != nil && row.Requirement == "" {
					t.Errorf("row %d states no requirement under --select", row.Position)
				}
			}
			if arm.selection == nil && run.result.Conversion.Selection != nil {
				t.Error("a run that named no --select reported a selection")
			}
		})
	}
}
