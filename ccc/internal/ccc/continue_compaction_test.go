package ccc

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compactionRouteCase is one of the five routes compaction is accepted on, with the fixture that
// exercises the transform's own shapes for its source direction.
type compactionRouteCase struct {
	name   string
	ref    Ref
	target string
}

func compactionRouteCases() []compactionRouteCase {
	claudeSource := []struct {
		target string
	}{{TargetCodex}, {TargetPi}, {TargetOMP}, {TargetOpenCode}}
	cases := make([]compactionRouteCase, 0, len(claudeSource)+1)
	for _, item := range claudeSource {
		cases = append(cases, compactionRouteCase{
			name: "claude-to-" + item.target, ref: claudeCompactionFixtureRef, target: item.target,
		})
	}
	return append(cases, compactionRouteCase{
		name: "codex-to-claude", ref: codexCompactionFixtureRef, target: TargetClaude,
	})
}

type compactionRouteRun struct {
	result ContinueResult
	bytes  []byte
}

func runCompactionRoute(
	t *testing.T, home string, item compactionRouteCase, mutate func(*ContinueOptions),
) compactionRouteRun {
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
		t.Fatalf("%s: installation = %+v, want the session installed", item.name, result.Installation)
	}
	data, err := os.ReadFile(result.TargetSession.Path)
	if err != nil {
		t.Fatalf("%s: reading the installed session: %v", item.name, err)
	}
	return compactionRouteRun{result: result, bytes: data}
}

func compactionPolicyOption(policy string) func(*ContinueOptions) {
	return func(options *ContinueOptions) {
		options.Compact = &policy
	}
}

func compactionLossCount(result ContinueResult, category string) (int, bool) {
	for _, loss := range result.Conversion.Losses {
		if loss.Category == category {
			return loss.Count, loss.Disposition == DispositionNarrowed
		}
	}
	return 0, false
}

// TestCompactionLowersEverySeamRouteAndKeepsTheSourceIntact is D4's end-to-end arm: every seam route
// lowers both policies on the committed evidence-rich fixture, installs a structurally verified session
// whose artifact carries the provenance markers, leaves the source byte-identical, reports a reconciled
// audit, and answers a smaller artifact under dense than under light than under the unflagged baseline.
func TestCompactionLowersEverySeamRouteAndKeepsTheSourceIntact(t *testing.T) {
	stubOpenCodeImporter(t)
	lightCounts := map[string]CompactionTotals{}
	denseCounts := map[string]CompactionTotals{}
	for _, item := range compactionRouteCases() {
		t.Run(item.name, func(t *testing.T) {
			sourcePath := fixturePath(t, fixtureRelativePath(t, item.ref))
			sourceBefore := hashFile(t, sourcePath)
			home := t.TempDir()

			baseline := runCompactionRoute(t, home, item, nil)
			if baseline.result.Conversion.Compaction != nil {
				t.Fatal("an unflagged conversion reported a compaction block")
			}
			light := runCompactionRoute(t, home, item, compactionPolicyOption(CompactionPolicyLight))
			dense := runCompactionRoute(t, home, item, compactionPolicyOption(CompactionPolicyDense))
			for _, run := range []compactionRouteRun{light, dense} {
				report := run.result.Conversion.Compaction
				if report == nil {
					t.Fatalf("the %s run reported no compaction block", item.name)
				}
				if len(report.CompactedSpans) == 0 {
					t.Fatalf("the %s run compacted nothing", report.Policy)
				}
				if run.result.Conversion.Selection != nil {
					t.Error("an implicit compaction reported a selection block")
				}
				if got, want := len(run.result.Conversion.Dispositions),
					run.result.Source.Counts.Messages; got != want {
					t.Errorf("disposition rows = %d, want one per source record (%d)", got, want)
				}
				if run.result.Verification.Structure.State != VerificationStateVerified {
					t.Errorf("structure = %+v, want the compacted artifact verified",
						run.result.Verification.Structure)
				}
				if run.result.Installation.SourceCheckState != SourceCheckUnchanged {
					t.Errorf("source check = %q, want the source unchanged",
						run.result.Installation.SourceCheckState)
				}
				if hashFile(t, sourcePath) != sourceBefore {
					t.Error("the conversion changed the source session")
				}
				if !bytes.Contains(run.bytes, []byte("[ccc:compacted policy="+report.Policy)) {
					t.Errorf("the installed artifact carries no %s provenance marker", report.Policy)
				}
				for _, category := range []string{
					compactionLossDialogue, compactionLossResults, compactionLossToolInputs,
				} {
					if _, narrowed := compactionLossCount(run.result, category); !narrowed {
						t.Errorf("loss %s is missing or not narrowed", category)
					}
				}
				if report.Totals.BytesSaved <= 0 {
					t.Errorf("the %s run saved %d byte(s)", report.Policy, report.Totals.BytesSaved)
				}
			}
			if !(dense.result.Conversion.Carried.Bytes < light.result.Conversion.Carried.Bytes &&
				light.result.Conversion.Carried.Bytes < baseline.result.Conversion.Carried.Bytes) {
				t.Errorf("artifact sizes: baseline=%d light=%d dense=%d, want dense < light < baseline",
					baseline.result.Conversion.Carried.Bytes, light.result.Conversion.Carried.Bytes,
					dense.result.Conversion.Carried.Bytes)
			}
			if light.result.Conversion.Compaction.Policy != CompactionPolicyLight ||
				dense.result.Conversion.Compaction.Policy != CompactionPolicyDense {
				t.Error("the report names a different policy than the run asked for")
			}
			lightCounts[item.name] = light.result.Conversion.Compaction.Totals
			denseCounts[item.name] = dense.result.Conversion.Compaction.Totals
		})
	}
	// The same source document through the four Claude targets answers one audit: the transform is
	// route-independent, and a route that compacted a different set would hide a lowering defect.
	cases := compactionRouteCases()
	for _, policy := range []struct {
		name   string
		counts map[string]CompactionTotals
	}{{CompactionPolicyLight, lightCounts}, {CompactionPolicyDense, denseCounts}} {
		want := policy.counts[cases[0].name]
		for _, item := range cases[1:4] {
			if got := policy.counts[item.name]; got != want {
				t.Errorf("policy %s: %s compacted %+v, want the first route's %+v",
					policy.name, item.name, got, want)
			}
		}
	}
}

// fixtureRelativePath answers one fixture reference's committed file, relative to the fixture root.
func fixtureRelativePath(t *testing.T, ref Ref) string {
	t.Helper()
	root := fixtureRoot(t)
	var found []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name := strings.TrimSuffix(entry.Name(), ".jsonl")
		if name != ref.ID && !strings.HasSuffix(name, "-"+ref.ID) {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		found = append(found, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatalf("finding the %s:%s fixture: %v", ref.Provider, ref.ID, err)
	}
	if len(found) != 1 {
		t.Fatalf("found %d fixture file(s) for %s:%s: %v", len(found), ref.Provider, ref.ID, found)
	}
	return found[0]
}

// TestCompactionKeepsAProtectedRecordVerbatimInTheInstalledArtifact pins the protected half on a real
// route: a record the caller names is not in the span list and its text is in the installed file
// untouched.
func TestCompactionKeepsAProtectedRecordVerbatimInTheInstalledArtifact(t *testing.T) {
	item := compactionRouteCase{name: "claude-to-codex", ref: claudeCompactionFixtureRef, target: TargetCodex}
	home := t.TempDir()
	protect := "0"
	run := runCompactionRoute(t, home, item, func(options *ContinueOptions) {
		policy := CompactionPolicyLight
		options.Compact = &policy
		options.Protect = &protect
	})
	report := run.result.Conversion.Compaction
	if report == nil {
		t.Fatal("the run reported no compaction block")
	}
	for _, span := range report.CompactedSpans {
		if span.Position == 0 {
			t.Errorf("the protected record at position 0 was compacted: %+v", span)
		}
	}
	if report.ProtectedRegions.ExplicitProtect.Count != 1 ||
		len(report.ProtectedRegions.ExplicitProtect.Regions) != 1 ||
		report.ProtectedRegions.ExplicitProtect.Regions[0] != "0" {
		t.Errorf("explicit protection = %+v, want record 0", report.ProtectedRegions.ExplicitProtect)
	}
	prompt := "Summarize the retry policy for the 重试预算 🚀, then read internal/retry/policy.go."
	if !bytes.Contains(run.bytes, []byte(prompt)) {
		t.Error("the installed artifact does not hold the protected prompt verbatim")
	}
	if !bytes.Contains(run.bytes, []byte("[ccc:compacted policy=light")) {
		t.Error("the installed artifact holds no compaction marker")
	}
}

// TestCompactionAndStrictSelectionRefuseASplitBeforeCompactionRuns pins the ordering: the strict arm's
// split refusal is answered before a compacted lowering exists, so nothing is written.
func TestCompactionAndStrictSelectionRefuseASplitBeforeCompactionRuns(t *testing.T) {
	home := t.TempDir()
	spec := "2"
	strict := true
	policy := CompactionPolicyDense
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:             claudeCompactionFixtureRef,
		Target:          TargetCodex,
		Selection:       &spec,
		StrictSelection: &strict,
		Compact:         &policy,
		Config:          fixtureConfig(t),
		TargetHome:      home,
		TargetBinary:    missingTargetBinary,
		Verify:          VerifyNone,
	})
	if !errors.Is(err, ErrStrictSelection) {
		t.Fatalf("error = %v, want ErrStrictSelection", err)
	}
	if IsCompactionRefusal(err) || IsSelectionRefusal(err) {
		t.Error("a split-pair refusal was classified as a usage error")
	}
	if entries, walkErr := os.ReadDir(home); walkErr == nil && len(entries) != 0 {
		t.Errorf("the refused run wrote %d entr(ies) under the target home", len(entries))
	}
}

// TestCompactionWithSelectionCompactsOnlyTheCarriedStream pins the composition on a real route: the
// selection's own records are compacted, the excluded records are rows the writer omitted, and the
// report keeps both the selection block and the compaction audit.
func TestCompactionWithSelectionCompactsOnlyTheCarriedStream(t *testing.T) {
	home := t.TempDir()
	spec := "0-4"
	policy := CompactionPolicyLight
	recent := 0
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:           claudeCompactionFixtureRef,
		Target:        TargetCodex,
		Selection:     &spec,
		Compact:       &policy,
		ProtectRecent: &recent,
		Config:        fixtureConfig(t),
		TargetHome:    home,
		TargetBinary:  missingTargetBinary,
		Verify:        VerifyNone,
	})
	if err != nil {
		t.Fatalf("continuing a compacted selection: %v", err)
	}
	if result.Conversion.Selection == nil || result.Conversion.Compaction == nil {
		t.Fatalf("the report lost a block: selection=%t compaction=%t",
			result.Conversion.Selection != nil, result.Conversion.Compaction != nil)
	}
	spans := result.Conversion.Compaction.CompactedSpans
	for _, span := range spans {
		if span.Ordinal > 4 {
			t.Errorf("a span names the excluded ordinal %d", span.Ordinal)
		}
	}
	if len(spans) == 0 {
		t.Fatal("the selected stream answered no span")
	}
	for _, row := range result.Conversion.Dispositions {
		switch {
		case row.Ordinal <= 4 && row.Compaction == CompactionDispositionOmitted:
			t.Errorf("a carried record at %d is reported omitted", row.Ordinal)
		case row.Ordinal > 4 && row.Compaction != CompactionDispositionOmitted:
			t.Errorf("an excluded record at %d is reported %q", row.Ordinal, row.Compaction)
		}
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v, want verified", result.Verification.Structure)
	}
}

// TestCompactionThatChangesNothingKeepsTheUnflaggedBytes pins D2's zero-impact edge under the flags: a
// request that protects every carried record leaves the ordinary conversion's artifact byte-identical
// (modulo the identifiers each run mints) and reports the empty audit.
func TestCompactionThatChangesNothingKeepsTheUnflaggedBytes(t *testing.T) {
	cases := []struct {
		name    string
		item    compactionRouteCase
		protect string
	}{
		{"claude-to-codex", compactionRouteCase{ref: claudeCompactionFixtureRef, target: TargetCodex}, "0-"},
		{"codex-to-claude", compactionRouteCase{ref: codexCompactionFixtureRef, target: TargetClaude}, "0-"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			home := t.TempDir()
			baseline := runCompactionRoute(t, home, item.item, nil)
			protected := runCompactionRoute(t, home, item.item, func(options *ContinueOptions) {
				policy := CompactionPolicyDense
				options.Compact = &policy
				options.Protect = &item.protect
			})
			report := protected.result.Conversion.Compaction
			if report == nil || len(report.CompactedSpans) != 0 ||
				report.Totals.BytesSaved != 0 || report.Detail == "" {
				t.Fatalf("the all-protected run reported %+v", report)
			}
			// The comparator refuses two runs whose bytes differ outside the identifiers each writer mints
			// fresh, which is exactly the claim: a request that protects everything publishes the ordinary
			// conversion.
			if _, err := keepAllCanonicalForm(item.item.target, baseline.bytes, protected.bytes); err != nil {
				t.Fatalf("a compaction that changed nothing moved the conversion's bytes: %v", err)
			}
			for _, row := range protected.result.Conversion.Dispositions {
				if row.Compaction != CompactionDispositionProtected {
					t.Errorf("row %d = %q, want protected", row.Position, row.Compaction)
				}
			}
		})
	}
}

// TestCompactionRefusesAnArchiveReadBeforeAnyLowering pins the post-read refusal on the engine's own
// path: an archive projection answers ErrCompactionSourceUnsupported and writes nothing.
func TestCompactionRefusesAnArchiveReadBeforeAnyLowering(t *testing.T) {
	policy := CompactionPolicyLight
	home := t.TempDir()
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:          Ref{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID},
		Target:       TargetCodex,
		Compact:      &policy,
		Reader:       &archiveCoreReads{},
		Config:       fixtureConfig(t),
		TargetHome:   home,
		TargetBinary: missingTargetBinary,
		Verify:       VerifyNone,
	})
	if !errors.Is(err, ErrCompactionSourceUnsupported) {
		t.Fatalf("error = %v, want ErrCompactionSourceUnsupported", err)
	}
	if IsCompactionRefusal(err) {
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
