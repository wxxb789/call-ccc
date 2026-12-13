package ccc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

func continueInto(t *testing.T, cfg config.Config, home, target string) ContinueResult {
	t.Helper()
	return continueRefInto(t, cfg, home, target, claudeFixtureRef)
}

func continueRefInto(t *testing.T, cfg config.Config, home, target string, ref Ref) ContinueResult {
	t.Helper()
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: target, Config: cfg, TargetHome: home,
		TargetBinary: missingTargetBinary, Verify: VerifyNone,
	})
	if err != nil {
		t.Fatalf("Continue(%s:%s -> %s): %v", ref.Provider, ref.ID, target, err)
	}
	return result
}

func boundaryOf(t *testing.T, result ContinueResult) SourceBoundary {
	t.Helper()
	if result.Source == nil || result.Source.Boundary == nil {
		t.Fatalf("missing source boundary: %+v", result.Source)
	}
	return *result.Source.Boundary
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func mustSize(t *testing.T, path string) int64 {
	t.Helper()
	return int64(len(mustRead(t, path)))
}

func appendGrowthBytes(t *testing.T, path string, data []byte) int64 {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		t.Fatalf("append %s: %v", path, err)
	}
	return mustSize(t, path)
}

func compressedCodexFixtureCopy(t *testing.T, cfg config.Config, fixture, destination string) (config.Config, string) {
	t.Helper()
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd.NewWriter: %v", err)
	}
	compressed := encoder.EncodeAll(mustRead(t, fixture), nil)
	if err := encoder.Close(); err != nil {
		t.Fatalf("zstd.Close: %v", err)
	}
	root := t.TempDir()
	copyPath := filepath.Join(root, destination)
	mustWriteTestFile(t, copyPath, compressed)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentCodex: {root}}
	return cfg, copyPath
}

func sha256Of(t *testing.T, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func fragmentText(t *testing.T, name string) string {
	t.Helper()
	data := string(growthFragment(t, name))
	const marker = `"text":"`
	start := strings.LastIndex(data, marker)
	if start < 0 {
		t.Fatalf("fragment %s has no text field", name)
	}
	text := data[start+len(marker):]
	if end := strings.Index(text, `"`); end >= 0 {
		text = text[:end]
	}
	if text == "" {
		t.Fatalf("fragment %s has empty text field", name)
	}
	return text
}

func TestContinueRepeatedOnAGrowingSourceIsAttributedToItsOwnSnapshot(t *testing.T) {
	fixture := fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	fragment := growthFragment(t, "claude-complete-turn.jsonl")
	for _, tc := range []struct{ name, target string }{
		{"into codex", TargetCodex},
		{"into claude", TargetClaude},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentClaude, fixture,
				filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
			home := t.TempDir()
			unrelated, unrelatedBefore := "", ""
			if tc.target == TargetClaude {
				home, unrelated = claudeTargetHome(t)
				unrelatedBefore = sha256Of(t, mustRead(t, unrelated))
			}
			before := mustRead(t, sourcePath)
			beforeGrowth, beforeSize := sha256Of(t, before), int64(len(before))

			first := continueInto(t, cfg, home, tc.target)
			if first.Conversion.State != ConversionStateConverted || first.Installation.State != InstallationStateInstalled {
				t.Fatalf("first conv=%+v inst=%+v", first.Conversion, first.Installation)
			}
			fb := boundaryOf(t, first)
			if fb.Bytes != beforeSize || fb.RecordOffsets != SourceBoundaryRecordsClaimed ||
				fb.TerminatedRecordsEndBytes != beforeSize || fb.UnterminatedTailBytes != 0 ||
				fb.ReadBytes != beforeSize || fb.ReadCoverage != SourceBoundaryCoverageSizeMatch ||
				fb.SHA256 != beforeGrowth || fb.Path != sourcePath || first.Source.Identity.SourcePath != sourcePath {
				t.Errorf("first boundary = %+v", fb)
			}
			if strings.Contains(strings.Join(first.Warnings, " "), "hold no line feed") {
				t.Errorf("unexpected tail warning: %v", first.Warnings)
			}
			firstInstalled := mustRead(t, first.Installation.Path)

			grown := appendGrowth(t, sourcePath, "claude-complete-turn.jsonl")
			afterGrowth := sha256Of(t, mustRead(t, sourcePath))
			if grown != beforeSize+int64(len(fragment)) || afterGrowth == beforeGrowth {
				t.Fatalf("growth failed: %d -> %d", beforeSize, grown)
			}

			second := continueInto(t, cfg, home, tc.target)
			if second.TargetSession.SessionID == first.TargetSession.SessionID ||
				second.Installation.Path == first.Installation.Path {
				t.Errorf("second reused first id/path: %+v vs %+v", second.TargetSession, first.TargetSession)
			}
			if sha256Of(t, mustRead(t, first.Installation.Path)) != sha256Of(t, firstInstalled) {
				t.Error("first installed session mutated")
			}
			if unrelated != "" && sha256Of(t, mustRead(t, unrelated)) != unrelatedBefore {
				t.Error("unrelated Claude session mutated")
			}
			sb := boundaryOf(t, second)
			if sb.SHA256 != afterGrowth || sb.Bytes != grown || sb.UnterminatedTailBytes != 0 ||
				sb.TerminatedRecordsEndBytes != grown || sb.ReadCoverage != SourceBoundaryCoverageSizeMatch ||
				sb.ReadBytes != grown || sb.SHA256 == fb.SHA256 ||
				first.Source.Counts.Messages != 8 || second.Source.Counts.Messages != 10 ||
				second.Source.Identity.SourcePath != sourcePath {
				t.Errorf("second boundary/counts mismatch: sb=%+v counts=%d->%d", sb, first.Source.Counts.Messages, second.Source.Counts.Messages)
			}
			secondInstalled := mustRead(t, second.Installation.Path)
			for _, text := range []string{
				"What budget do retries share per session?",
				"The retry budget is 120 seconds per session, held in internal/retry/budget.go.",
			} {
				if !strings.Contains(string(secondInstalled), text) || strings.Contains(string(firstInstalled), text) {
					t.Errorf("appended turn text %q misplaced", text)
				}
			}
		})
	}
}

func TestUnterminatedSourceTailIsBoundaryedAndNeverPublished(t *testing.T) {
	for _, tc := range []struct {
		name, fixture, dest, target, fragment string
		agent                                 parser.AgentType
		ref                                   Ref
	}{
		{
			"a Claude source",
			filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"),
			filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"),
			TargetCodex, "claude-unfinished-record.jsonl", parser.AgentClaude, claudeFixtureRef,
		},
		{
			"a Codex source",
			filepath.Join("codex", "2026", "05", "04", "rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl"),
			filepath.Join("2026", "05", "04", "rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl"),
			TargetClaude, "codex-unfinished-record.jsonl", parser.AgentCodex, codexFixtureRef,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fragment := growthFragment(t, tc.fragment)
			cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), tc.agent, fixturePath(t, tc.fixture), tc.dest)
			home := t.TempDir()
			unrelated, unrelatedBefore := "", ""
			if tc.target == TargetClaude {
				home, unrelated = claudeTargetHome(t)
				unrelatedBefore = sha256Of(t, mustRead(t, unrelated))
			}
			complete := continueRefInto(t, cfg, home, tc.target, tc.ref)
			completeSize := boundaryOf(t, complete).Bytes
			if boundaryOf(t, complete).UnterminatedTailBytes != 0 {
				t.Fatalf("fixture already has unterminated tail")
			}
			if grown := appendGrowth(t, sourcePath, tc.fragment); grown != completeSize+int64(len(fragment)) {
				t.Fatalf("grown = %d, want %d", grown, completeSize+int64(len(fragment)))
			}
			captured := continueRefInto(t, cfg, home, tc.target, tc.ref)
			b := boundaryOf(t, captured)
			if b.Bytes != completeSize+int64(len(fragment)) || b.RecordOffsets != SourceBoundaryRecordsClaimed ||
				b.TerminatedRecordsEndBytes != completeSize || b.UnterminatedTailBytes != int64(len(fragment)) ||
				b.ReadCoverage != SourceBoundaryCoverageSizeMatch || b.ReadBytes != b.Bytes ||
				b.SHA256 != sha256Of(t, mustRead(t, sourcePath)) {
				t.Errorf("boundary = %+v", b)
			}
			warning := strings.Join(captured.Warnings, " ")
			if !strings.Contains(warning, "hold no line feed") || !strings.Contains(warning, "converting again") {
				t.Errorf("warnings = %v", captured.Warnings)
			}
			for _, forbidden := range []string{"not part of this conversion", "unpublished", "are not part"} {
				if strings.Contains(warning, forbidden) {
					t.Errorf("warnings contain forbidden %q: %v", forbidden, captured.Warnings)
				}
			}
			if captured.Installation.SourceCheckState != SourceCheckUnchanged {
				t.Errorf("source check = %q", captured.Installation.SourceCheckState)
			}
			if captured.Conversion.Carried != complete.Conversion.Carried {
				t.Errorf("carried changed: %+v vs %+v", captured.Conversion.Carried, complete.Conversion.Carried)
			}
			tailText := fragmentText(t, tc.fragment)
			if !strings.Contains(string(mustRead(t, sourcePath)), tailText) {
				t.Fatalf("source missing tailText %q", tailText)
			}
			if strings.Contains(string(mustRead(t, captured.Installation.Path)), tailText) {
				t.Errorf("installed session leaked unfinished tail %q", tailText)
			}
			if unrelated != "" && sha256Of(t, mustRead(t, unrelated)) != unrelatedBefore {
				t.Error("unrelated session changed")
			}
		})
	}
}

func TestContinueCarriesACompleteRecordThatHasNoLineFeed(t *testing.T) {
	for _, tc := range []struct {
		name, fixture, dest, fragment, target, offsets string
		agent                                          parser.AgentType
		ref                                            Ref
	}{
		{
			"a Claude source into Codex",
			filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"),
			filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"),
			"claude-complete-turn.jsonl", TargetCodex, SourceBoundaryRecordsClaimed, parser.AgentClaude, claudeFixtureRef,
		},
		{
			"a Codex source into Claude",
			filepath.Join("codex", "2026", "05", "04", "rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl"),
			filepath.Join("2026", "05", "04", "rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl"),
			"codex-complete-turn.jsonl", TargetClaude, SourceBoundaryRecordsClaimed, parser.AgentCodex, codexFixtureRef,
		},
		{
			"a Pi source into Claude",
			filepath.Join("pi", piFixtureRef.ID+".jsonl"), piFixtureRef.ID + ".jsonl",
			"pi-complete-turn.jsonl", TargetClaude, SourceBoundaryRecordsNotClaimed, parser.AgentPi, piFixtureRef,
		},
		{
			"an Oh My Pi source into Claude",
			filepath.Join("omp", "--home-user-code-example-api--", ompFixtureRef.ID+".jsonl"),
			filepath.Join("--home-user-code-example-api--", ompFixtureRef.ID+".jsonl"),
			"omp-complete-turn.jsonl", TargetClaude, SourceBoundaryRecordsNotClaimed, parser.AgentOMP, ompFixtureRef,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := fixturePath(t, tc.fixture)
			fragment := growthFragment(t, tc.fragment)
			if !strings.HasSuffix(string(fragment), "\n") {
				t.Fatalf("fragment %s missing trailing LF", tc.fragment)
			}
			addedText := fragmentText(t, tc.fragment)
			lastRecord := string(fragment)[strings.LastIndex(strings.TrimSuffix(string(fragment), "\n"), "\n")+1:]
			if !strings.Contains(lastRecord, addedText) {
				t.Fatalf("addedText %q not in last record %q", addedText, lastRecord)
			}
			convert := func(grow func(string) int64) (ContinueResult, string) {
				cfg, src := sourceFixtureCopy(t, fixtureConfig(t), tc.agent, fixture, tc.dest)
				if grow(src) <= mustSize(t, src)-int64(len(fragment)) {
					// grow already appended; verify growth occurred
				}
				return continueRefInto(t, cfg, t.TempDir(), tc.target, tc.ref), src
			}
			withFeed, feedPath := convert(func(p string) int64 { return appendGrowth(t, p, tc.fragment) })
			noFeed, noFeedPath := convert(func(p string) int64 { return appendGrowthBytes(t, p, fragment[:len(fragment)-1]) })

			withoutLastFeed := fragment[:len(fragment)-1]
			lastFeed := strings.LastIndex(string(withoutLastFeed), "\n")
			if lastFeed < 0 {
				t.Fatalf("fragment %s has only one line", tc.fragment)
			}
			wantTail := int64(len(withoutLastFeed) - lastFeed - 1)
			fb, nfb := boundaryOf(t, withFeed), boundaryOf(t, noFeed)
			sizeWithFeed, sizeNoFeed := mustSize(t, feedPath), mustSize(t, noFeedPath)
			if fb.UnterminatedTailBytes != 0 || fb.Bytes != sizeWithFeed || nfb.Bytes != sizeNoFeed || nfb.RecordOffsets != tc.offsets {
				t.Errorf("boundaries mismatch: withFeed=%+v noFeed=%+v", fb, nfb)
			}
			if tc.offsets == SourceBoundaryRecordsClaimed {
				if nfb.TerminatedRecordsEndBytes != sizeNoFeed-wantTail || nfb.UnterminatedTailBytes != wantTail {
					t.Errorf("noFeed offsets = %+v, want end=%d tail=%d", nfb, sizeNoFeed-wantTail, wantTail)
				}
			} else if strings.TrimSpace(nfb.RecordOffsetsDetail) == "" {
				t.Errorf("missing RecordOffsetsDetail: %+v", nfb)
			}
			if noFeed.Source.Counts.Messages != withFeed.Source.Counts.Messages ||
				noFeed.Conversion.Carried.Messages != withFeed.Conversion.Carried.Messages ||
				!strings.Contains(string(mustRead(t, noFeed.Installation.Path)), addedText) ||
				strings.Contains(strings.Join(noFeed.Warnings, " "), "not part of this conversion") {
				t.Errorf("no-LF record handling regressed: counts=%d/%d carried=%d/%d warnings=%v",
					noFeed.Source.Counts.Messages, withFeed.Source.Counts.Messages,
					noFeed.Conversion.Carried.Messages, withFeed.Conversion.Carried.Messages, noFeed.Warnings)
			}
		})
	}
}

func TestContinueFromACompressedCodexSourceClaimsNoRecordOffsets(t *testing.T) {
	rollout := "rollout-2026-05-04T09-15-00-" + codexFixtureRef.ID + ".jsonl"
	fixture := fixturePath(t, filepath.Join("codex", "2026", "05", "04", rollout))
	plainCfg, _ := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentCodex, fixture, filepath.Join("2026", "05", "04", rollout))
	plainResult := continueRefInto(t, plainCfg, t.TempDir(), TargetClaude, codexFixtureRef)

	cfg, compressedPath := compressedCodexFixtureCopy(t, fixtureConfig(t), fixture,
		filepath.Join("2026", "05", "04", strings.TrimSuffix(rollout, ".jsonl")+".jsonl.zst"))
	before := mustRead(t, compressedPath)
	result := continueRefInto(t, cfg, t.TempDir(), TargetClaude, codexFixtureRef)

	if result.Conversion.ReadFrom != "source" ||
		result.Source.Counts.Messages != plainResult.Source.Counts.Messages ||
		result.Conversion.Carried.Messages != plainResult.Conversion.Carried.Messages {
		t.Fatalf("compressed vs plain mismatch: %+v vs %+v", result.Conversion, plainResult.Conversion)
	}
	b := boundaryOf(t, result)
	if b.Bytes != int64(len(before)) || b.SHA256 != sha256Of(t, before) ||
		b.RecordOffsets != SourceBoundaryRecordsNotClaimed || b.RecordOffsetsDetail != recordOffsetsNotText ||
		b.TerminatedRecordsEndBytes != 0 || b.UnterminatedTailBytes != 0 ||
		b.ReadCoverage != SourceBoundaryCoverageSizeMatch || b.ReadBytes != int64(len(before)) {
		t.Errorf("compressed boundary = %+v", b)
	}
	warnings := strings.Join(result.Warnings, " ")
	if strings.Contains(warnings, "hold no line feed") || strings.Contains(warnings, "unfinished record") ||
		result.Installation.SourceCheckState != SourceCheckUnchanged || string(mustRead(t, compressedPath)) != string(before) {
		t.Errorf("warnings=%v sourceCheck=%q", result.Warnings, result.Installation.SourceCheckState)
	}
}

func TestConversionOfAWholeFileJSONSourceClaimsNoRecordBoundary(t *testing.T) {
	root := t.TempDir()
	document := `{"agent":{"memory":{"content":[[` +
		`{"id":"u1","name":"user","role":"user","content":[{"type":"text","text":"Which file holds the retry budget?"}],"metadata":{},"timestamp":"2026-05-04 09:15:00.000"},[]],` +
		`[{"id":"a1","name":"Friday","role":"assistant","content":[{"type":"text","text":"internal/retry/budget.go."}],"metadata":{},"timestamp":"2026-05-04 09:15:01.000"},[]]` +
		`]}}}`
	sourcePath := filepath.Join(root, "default", "sessions", "mine.json")
	mustWriteTestFile(t, sourcePath, []byte(document))
	cfg := fixtureConfigForAgent(t, parser.AgentQwenPaw, root)

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: Ref{Provider: string(parser.AgentQwenPaw), ID: sourcePath}, Target: TargetCodex, Config: cfg,
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, WorkingDir: t.TempDir(), Verify: VerifyNone,
	})
	if err != nil {
		t.Fatalf("Continue QwenPaw: %v", err)
	}
	b := boundaryOf(t, result)
	if result.Conversion.ReadFrom != "source" || result.Source.Counts.Messages != 2 ||
		b.RecordOffsets != SourceBoundaryRecordsNotClaimed || b.RecordOffsetsDetail != recordOffsetsNotDeclared ||
		b.Bytes != int64(len(document)) || b.SHA256 != sha256Of(t, mustRead(t, sourcePath)) ||
		b.TerminatedRecordsEndBytes != 0 || b.UnterminatedTailBytes != 0 ||
		strings.Contains(strings.Join(result.Warnings, " "), "hold no line feed") ||
		result.Installation.SourceCheckState != SourceCheckUnchanged {
		t.Errorf("QwenPaw result mismatch: boundary=%+v warnings=%v", b, result.Warnings)
	}
}

func TestConversionFromAnArchiveReportsNoBoundaryToTake(t *testing.T) {
	sourcePath := fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	cfg := archiveFixtureCopy(t, fixtureConfig(t), sourcePath, filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, ArchivePath: cfg.DBPath,
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
	})
	if err != nil {
		t.Fatalf("Continue archive: %v", err)
	}
	b := boundaryOf(t, result)
	if result.Conversion.ReadFrom != "archive" || b.SHA256 != "" || b.Bytes != 0 ||
		result.Installation.SourceCheckState != SourceCheckNotVerified ||
		!strings.Contains(result.Installation.Detail, "archive") ||
		strings.Contains(strings.Join(result.Warnings, " "), "unfinished record") {
		t.Errorf("archive boundary mismatch: boundary=%+v inst=%+v warnings=%v", b, result.Installation, result.Warnings)
	}
}
