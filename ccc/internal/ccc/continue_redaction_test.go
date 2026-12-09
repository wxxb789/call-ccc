package ccc

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var (
	claudeRedactionFixtureRef = Ref{Provider: "claude", ID: "1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46"}
	codexRedactionFixtureRef  = Ref{Provider: "codex", ID: "3f8b1d24-6a9c-4e07-b52d-8c1f70a9e3d6"}
)

const redactionCustomPattern = `CCC-CUSTOM-[0-9a-f]{6}`

type redactionRouteCase struct {
	name   string
	ref    Ref
	target string
	source string
}

func redactionRouteCases() []redactionRouteCase {
	claudeSource := "claude/-home-user-code-redaction/" + claudeRedactionFixtureRef.ID + ".jsonl"
	targets := []string{TargetCodex, TargetPi, TargetOMP, TargetOpenCode}
	cases := make([]redactionRouteCase, 0, len(targets)+1)
	for _, target := range targets {
		cases = append(cases, redactionRouteCase{
			name: "claude-to-" + target, ref: claudeRedactionFixtureRef, target: target, source: claudeSource,
		})
	}
	return append(cases, redactionRouteCase{
		name: "codex-to-claude", ref: codexRedactionFixtureRef, target: TargetClaude,
		source: "codex/2026/05/09/rollout-2026-05-09T09-00-00-" + codexRedactionFixtureRef.ID + ".jsonl",
	})
}

type redactionRouteRun struct {
	result ContinueResult
	bytes  []byte
}

func runRedactionRoute(
	t *testing.T, home string, item redactionRouteCase, mutate func(*ContinueOptions),
) redactionRouteRun {
	t.Helper()
	options := ContinueOptions{
		Ref:          item.ref,
		Target:       item.target,
		Config:       fixtureConfig(t),
		TargetHome:   home,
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
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("%s: reading the installed session: %v", item.name, err)
	}
	return redactionRouteRun{result: result, bytes: data}
}

func redactionRouteOptions(mutate func(*ContinueOptions)) func(*ContinueOptions) {
	return func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets + "," + RedactionCategoryPII)
		options.RedactPatterns = []string{redactionCustomPattern}
		if mutate != nil {
			mutate(options)
		}
	}
}

var redactionFixtureSecrets = []string{
	"abcabcabcabcabcabc",
	"hunter2hunter2",
	"redaction.fixture@example.invalid",
	"4111 1111 1111 1111",
	"202 555 0147",
	"CCC-CUSTOM-7f3a9c",
}

func redactionSpanFingerprint(report *RedactionReport) string {
	if report == nil {
		return ""
	}
	var builder strings.Builder
	for _, span := range report.RedactedSpans {
		builder.WriteString(span.Kind)
		builder.WriteString("|")
		builder.WriteString(span.Category)
		builder.WriteString("|")
		builder.WriteString(span.RuleID)
		builder.WriteString("|")
		builder.WriteString(strconv.Itoa(span.Ordinal))
		builder.WriteString("|")
		builder.WriteString(span.RedactedSHA256)
		builder.WriteString("\n")
	}
	return builder.String()
}

func redactionLossCount(result ContinueResult, category string) (int, bool) {
	for _, loss := range result.Conversion.Losses {
		if loss.Category == category {
			return loss.Count, loss.Disposition == DispositionNarrowed
		}
	}
	return 0, false
}

// TestRedactionLowersEverySeamRouteAndKeepsTheSourceIntact is D4's end-to-end arm: the same synthetic
// secret/PII shapes in a committed sanitized fixture are redacted on all five seam routes, the installed
// artifact is structurally verified and holds markers rather than the fixture's values, the source stays
// byte-identical, and the four Claude-target routes report one audit for one source document.
func TestRedactionLowersEverySeamRouteAndKeepsTheSourceIntact(t *testing.T) {
	stubOpenCodeImporter(t)
	claudeFingerprints := map[string]string{}
	for _, item := range redactionRouteCases() {
		t.Run(item.name, func(t *testing.T) {
			sourcePath := fixturePath(t, item.source)
			sourceBefore := hashFile(t, sourcePath)
			baselineHome := t.TempDir()
			baseline := runRedactionRoute(t, baselineHome, item, nil)
			if baseline.result.Conversion.Redaction != nil {
				t.Fatal("an unflagged conversion reported a redaction block")
			}
			for _, needle := range redactionFixtureSecrets {
				if !bytes.Contains(baseline.bytes, []byte(needle)) {
					t.Fatalf("the baseline artifact lacks the fixture shape %q", needle)
				}
			}
			redacted := runRedactionRoute(t, t.TempDir(), item, redactionRouteOptions(nil))
			report := redacted.result.Conversion.Redaction
			if report == nil || len(report.RedactedSpans) == 0 {
				t.Fatalf("the redacted run reported %+v", report)
			}
			if redacted.result.Conversion.Selection != nil {
				t.Error("an implicit redaction reported a selection block")
			}
			if got, want := len(redacted.result.Conversion.Dispositions),
				redacted.result.Source.Counts.Messages; got != want {
				t.Errorf("disposition rows = %d, want one per source record (%d)", got, want)
			}
			for _, row := range redacted.result.Conversion.Dispositions {
				if row.Redaction == "" {
					t.Errorf("row %d carries no redaction disposition", row.Position)
				}
			}
			if redacted.result.Verification.Structure.State != VerificationStateVerified {
				t.Errorf("structure = %+v, want the redacted artifact verified",
					redacted.result.Verification.Structure)
			}
			if redacted.result.Installation.SourceCheckState != SourceCheckUnchanged {
				t.Errorf("source check = %q", redacted.result.Installation.SourceCheckState)
			}
			if hashFile(t, sourcePath) != sourceBefore {
				t.Error("the conversion changed the source session")
			}
			for _, needle := range redactionFixtureSecrets {
				if bytes.Contains(redacted.bytes, []byte(needle)) {
					t.Errorf("the installed artifact still holds the redacted value %q (path %s, markers %d)", needle, redacted.result.TargetSession.Path, bytes.Count(redacted.bytes, []byte("[ccc:redacted")))
				}
				if strings.Contains(reportJSON(t, *report), needle) {
					t.Errorf("the report leaks the redacted value %q", needle)
				}
			}
			if !bytes.Contains(redacted.bytes, []byte("[ccc:redacted category=")) {
				t.Error("the installed artifact carries no redaction marker")
			}
			categories := []string{redactionLossDialogue, redactionLossResults}
			if strings.HasPrefix(item.name, "claude-to-") {
				categories = append(categories, redactionLossToolInputs)
			}
			for _, category := range categories {
				count, narrowed := redactionLossCount(redacted.result, category)
				if !narrowed || count == 0 {
					t.Errorf("loss %s = %d narrowed=%v", category, count, narrowed)
				}
			}
			t.Logf("%s: spans=%d categories=%v totals=%+v artifact=%d bytes",
				item.name, len(report.RedactedSpans), report.CategoryCounts, report.Totals,
				len(redacted.bytes))
			if item.target != TargetClaude {
				claudeFingerprints[item.name] = redactionSpanFingerprint(report)
			}
		})
	}
	cases := redactionRouteCases()
	want := claudeFingerprints[cases[0].name]
	if want == "" {
		t.Fatal("the first Claude route reported no spans")
	}
	for _, item := range cases[1:4] {
		if got := claudeFingerprints[item.name]; got != want {
			t.Errorf("%s answered a different audit than %s", item.name, cases[0].name)
		}
	}
}

// TestRedactionZeroMatchIdentityFallbackKeepsTheUnflaggedBytes pins the zero-span fallback: an active rule
// that matches nothing leaves the writer on its ordinary identity path, and only the empty audit and its
// per-record unchanged column are added.
func TestRedactionZeroMatchIdentityFallbackKeepsTheUnflaggedBytes(t *testing.T) {
	cases := []struct {
		name string
		item redactionRouteCase
	}{
		{"claude-to-codex", redactionRouteCase{ref: claudeCompactionFixtureRef, target: TargetCodex,
			source: "claude/-home-user-code-compaction/" + claudeCompactionFixtureRef.ID + ".jsonl"}},
		{"claude-to-pi", redactionRouteCase{ref: claudeCompactionFixtureRef, target: TargetPi,
			source: "claude/-home-user-code-compaction/" + claudeCompactionFixtureRef.ID + ".jsonl"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			baseline := runRedactionRoute(t, home, test.item, nil)
			zero := runRedactionRoute(t, home, test.item, func(options *ContinueOptions) {
				options.Redact = new(RedactionCategorySecrets)
			})
			report := zero.result.Conversion.Redaction
			if report == nil || len(report.RedactedSpans) != 0 ||
				report.Totals.SpansRedacted != 0 || report.Detail == "" {
				t.Fatalf("the zero-match run reported %+v", report)
			}
			for _, loss := range zero.result.Conversion.Losses {
				if strings.HasPrefix(loss.Category, "redacted_") {
					t.Errorf("the zero-match run reported the redaction loss %q", loss.Category)
				}
			}
			if _, err := keepAllCanonicalForm(test.item.target, baseline.bytes, zero.bytes); err != nil {
				t.Fatalf("a zero-match redaction moved the conversion's bytes: %v", err)
			}
			for _, row := range zero.result.Conversion.Dispositions {
				if row.Redaction != RedactionDispositionUnchanged {
					t.Errorf("row %d = %q, want unchanged", row.Position, row.Redaction)
				}
			}
		})
	}
}

// TestRedactionComposesWithSelectionCompactionAndSummary runs the pipeline in its one order: the selected
// stream is redacted, compaction excerpts the redacted bytes, and the summary is rendered from them.
func TestRedactionComposesWithSelectionCompactionAndSummary(t *testing.T) {
	sourcePath := fixturePath(t, "claude/-home-user-code-redaction/"+claudeRedactionFixtureRef.ID+".jsonl")
	sourceBefore := hashFile(t, sourcePath)
	home := t.TempDir()
	selection, regions := "0-3", "0-4"
	policy, style := CompactionPolicyLight, SummaryStyleBrief
	run := runRedactionRoute(t, home, redactionRouteCase{
		name: "claude-to-codex", ref: claudeRedactionFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-redaction/" + claudeRedactionFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets + "," + RedactionCategoryPII)
		options.RedactPatterns = []string{redactionCustomPattern}
		options.RedactRegions = &regions
		options.Selection = &selection
		options.Compact = &policy
		options.CompactMaxBytes = new(64)
		options.Summary = &style
	})
	report := run.result.Conversion.Redaction
	if report == nil || len(report.RedactedSpans) == 0 {
		t.Fatalf("the composed run reported %+v", report)
	}
	if report.NotApplicable == nil || report.NotApplicable.Count != 1 ||
		report.NotApplicable.Regions[0] != "4" {
		t.Errorf("not_applicable = %+v, want the selected-out ordinal 4", report.NotApplicable)
	}
	if run.result.Conversion.Compaction == nil || run.result.Conversion.Summary == nil {
		t.Fatal("the composed run lost its compaction or summary block")
	}
	for _, needle := range redactionFixtureSecrets {
		if bytes.Contains(run.bytes, []byte(needle)) {
			t.Errorf("the composed artifact still holds %q", needle)
		}
	}
	if !bytes.Contains(run.bytes, []byte("[ccc:compacted policy=")) ||
		!bytes.Contains(run.bytes, []byte("[ccc:summary schema=ccc-summary/v1")) {
		t.Error("the composed artifact carries no compaction or summary provenance marker")
	}
	if hashFile(t, sourcePath) != sourceBefore {
		t.Error("the composed conversion changed the source")
	}
}

// TestRedactionRedactsAnExternalSummaryBody closes the bypass the pipeline order exists to prevent: the
// body never travelled through the stream, so it is redacted under its own span kind.
func TestRedactionRedactsAnExternalSummaryBody(t *testing.T) {
	home := t.TempDir()
	summaryPath := filepath.Join(t.TempDir(), "handoff.md")
	body := "Handoff: password = \"abcabcabcabcabcabc\" and redaction.fixture@example.invalid.\n"
	if err := os.WriteFile(summaryPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	run := runRedactionRoute(t, home, redactionRouteCase{
		name: "claude-to-codex", ref: claudeRedactionFixtureRef, target: TargetCodex,
		source: "claude/-home-user-code-redaction/" + claudeRedactionFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.Redact = new(RedactionCategorySecrets + "," + RedactionCategoryPII)
		options.SummaryFile = &summaryPath
	})
	report := run.result.Conversion.Redaction
	if report == nil {
		t.Fatal("the run reported no redaction block")
	}
	bodySpans := 0
	for _, span := range report.RedactedSpans {
		if span.Kind != RedactionSpanSummaryBody {
			continue
		}
		bodySpans++
		if span.Ordinal != -1 || span.Position != -1 {
			t.Errorf("summary-body span names ordinal/position %d/%d", span.Ordinal, span.Position)
		}
	}
	if bodySpans == 0 {
		t.Error("no summary-body span was audited")
	}
	if count, narrowed := redactionLossCount(run.result, redactionLossSummary); !narrowed || count != 1 {
		t.Errorf("summary-body loss = %d narrowed=%v", count, narrowed)
	}
	for _, needle := range []string{"abcabcabcabcabcabc", "redaction.fixture@example.invalid"} {
		if bytes.Contains(run.bytes, []byte(needle)) {
			t.Errorf("the external summary body leaked %q into the artifact", needle)
		}
	}
	if !bytes.Contains(run.bytes, []byte("Handoff:")) ||
		!bytes.Contains(run.bytes, []byte("[ccc:redacted category=")) {
		t.Error("the external summary body's context or its marker is missing")
	}
}

// TestRedactionCoalescesACodexApplyPatchUnit pins the invocation-unit rule on the source direction: the
// reader projects one apply_patch across two file rows, and the audit names the unit once.
func TestRedactionCoalescesACodexApplyPatchUnit(t *testing.T) {
	home := t.TempDir()
	sourcePath := fixturePath(t, "codex/2026/05/06/rollout-2026-05-06T10-30-00-"+codexPatchFixtureRef.ID+".jsonl")
	sourceBefore := hashFile(t, sourcePath)
	pattern := `\*\*\* Update File: internal/retry/config\.go`
	run := runRedactionRoute(t, home, redactionRouteCase{
		name: "codex-to-claude", ref: codexPatchFixtureRef, target: TargetClaude,
		source: "codex/2026/05/06/rollout-2026-05-06T10-30-00-" + codexPatchFixtureRef.ID + ".jsonl",
	}, func(options *ContinueOptions) {
		options.RedactPatterns = []string{pattern}
	})
	report := run.result.Conversion.Redaction
	if report == nil {
		t.Fatal("the run reported no redaction block")
	}
	if len(report.RedactedSpans) != 1 {
		t.Fatalf("spans = %+v, want one for the coalesced invocation unit", report.RedactedSpans)
	}
	span := report.RedactedSpans[0]
	if span.Kind != RedactionSpanToolInput || span.RuleID != "custom:1" {
		t.Errorf("span = %+v, want the tool-input custom rule", span)
	}
	if got := bytes.Count(run.bytes, []byte("[ccc:redacted category=custom")); got != 1 {
		t.Errorf("the installed artifact holds %d marker(s), want one", got)
	}
	if hashFile(t, sourcePath) != sourceBefore {
		t.Error("the conversion changed the Codex source rollout")
	}
}

// TestRedactionKeepsDialogueProvenanceAndThinkingUntouched pins the two boundaries: redaction writes back
// through dialogueOf's authority slot, and persisted reasoning is outside this increment.
func TestRedactionKeepsDialogueProvenanceAndThinkingUntouched(t *testing.T) {
	thinking := "reasoning mentions redaction.fixture@example.invalid"
	conversation := Conversation{
		Source:   SourceIdentity{Provider: claudeCodeProvider, SessionID: "provenance"},
		Fidelity: Fidelity{ReadFrom: transcriptRead},
		Messages: []Message{
			{Ordinal: 0, Role: "assistant", DialogueProjected: true, Dialogue: "write to redaction.fixture@example.invalid",
				Thinking: thinking},
			{Ordinal: 1, Role: "assistant", Content: "content holds redaction.fixture@example.invalid"},
			{Ordinal: 2, Role: "assistant", Thinking: "only reasoning redaction.fixture@example.invalid",
				Content:                "[Thinking]\nsecret redaction.fixture@example.invalid\n[/Thinking]",
				ContentRendersThinking: true},
		},
	}
	run := mustRedactionRun(t, conversation, testRedactionOptions(RedactionCategoryPII))
	run.finalize(nil)
	messages := run.outcome.conversation.Messages
	if !strings.Contains(messages[0].Dialogue, "[ccc:redacted category=pii") {
		t.Errorf("projected dialogue = %q, want its marker in Dialogue", messages[0].Dialogue)
	}
	if messages[0].Thinking != thinking {
		t.Errorf("thinking = %q, want it untouched", messages[0].Thinking)
	}
	if !strings.Contains(messages[1].Content, "[ccc:redacted category=pii") ||
		messages[1].Dialogue != "" {
		t.Errorf("unprojected record = %+v, want its Content redacted in place", messages[1])
	}
	if messages[2].Content != conversation.Messages[2].Content ||
		messages[2].Thinking != conversation.Messages[2].Thinking {
		t.Errorf("rendering-only record was rewritten: %+v", messages[2])
	}
	if !run.outcome.thinking {
		t.Error("the audit does not disclose that thinking traces were left untouched")
	}
	if !strings.Contains(run.report.Detail, "Message.Thinking") {
		t.Errorf("detail = %q", run.report.Detail)
	}
}

// TestRedactionRefusesAnArchiveReadBeforeAnyLowering pins the post-read refusal and the untouched target
// home on the engine's own path.
func TestRedactionRefusesAnArchiveReadBeforeAnyLowering(t *testing.T) {
	home := t.TempDir()
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:          Ref{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID},
		Target:       TargetCodex,
		Redact:       new(RedactionCategorySecrets),
		Reader:       &archiveCoreReads{},
		Config:       fixtureConfig(t),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		Verify:       VerifyNone,
	})
	if !errors.Is(err, ErrRedactionSourceUnsupported) {
		t.Fatalf("error = %v, want ErrRedactionSourceUnsupported", err)
	}
	if IsRedactionRefusal(err) {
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
