package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/dbtest"
	"go.kenn.io/agentsview/internal/parser"
)

func TestContinueFallsBackToTheArchiveWhenTheSourceIsGone(t *testing.T) {
	cfg := archiveFixtureCopy(t, fixtureConfig(t), claudeFixtureFile(t),
		filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	result := continueCodex(t, ContinueOptions{
		Ref: claudeFixtureRef, Config: cfg, ArchivePath: cfg.DBPath, Verify: VerifyNone,
	})
	if result.Conversion.ReadFrom != "archive" || result.Conversion.SourceFidelity.ReadFrom != "archive" {
		t.Fatalf("read_from=%q fidelity=%+v, want archive", result.Conversion.ReadFrom, result.Conversion.SourceFidelity)
	}
	if result.Installation.SourceCheckState != SourceCheckNotVerified || !strings.Contains(result.Installation.Detail, "archive") {
		t.Errorf("installation = %+v", result.Installation)
	}
	if !strings.Contains(strings.Join(result.Warnings, " "), "archive") {
		t.Errorf("warnings = %v, want archive warning", result.Warnings)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("structure = %+v", result.Verification.Structure)
	}
}

func TestContinueFallsBackToTheArchiveWhenTheSourceCannotBeRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fail   func(*fixedSourceProvider)
		reason string
	}{
		{"the provider could not resolve the reference", func(p *fixedSourceProvider) { p.findErr = errors.New("the provider store could not be listed") }, "the provider store could not be listed"},
		{"the fingerprint could not read the file", func(p *fixedSourceProvider) { p.fingerprintErr = errors.New("input/output error") }, "input/output error"},
		{"the parse could not read the file", func(p *fixedSourceProvider) { p.parseErr = errors.New("permission denied") }, "permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sourcePath := claudeFixtureFile(t)
			cfg := archiveFixtureCopy(t, fixtureConfig(t), sourcePath,
				filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
			reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
			provider.source = parser.SourceRef{
				Provider: parser.AgentClaude, Key: sourcePath, DisplayPath: sourcePath, FingerprintKey: sourcePath,
			}
			tc.fail(provider)

			result := continueCodex(t, ContinueOptions{
				Ref: claudeFixtureRef, Config: cfg, Reader: reader, ArchivePath: cfg.DBPath, Verify: VerifyNone,
			})
			warnings := strings.Join(result.Warnings, " ")
			if result.Conversion.ReadFrom != "archive" ||
				!strings.Contains(warnings, "archive") || !strings.Contains(warnings, tc.reason) ||
				result.Installation.SourceCheckState != SourceCheckNotVerified ||
				result.Verification.Structure.State != VerificationStateVerified {
				t.Errorf("unexpected fallback result: read=%q warnings=%v install=%+v struct=%+v",
					result.Conversion.ReadFrom, result.Warnings, result.Installation, result.Verification.Structure)
			}
		})
	}

	t.Run("a path reference whose provider fails still reaches the archive", func(t *testing.T) {
		cfg, copyPath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentClaude, claudeFixtureFile(t),
			filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
		ingestor, err := NewIngestor(cfg, cfg.DBPath)
		if err != nil {
			t.Fatalf("ingestor: %v", err)
		}
		if err := ingestor.IngestPaths(t.Context(), copyPath); err != nil {
			t.Fatalf("ingest: %v", err)
		}
		reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
		provider.findErr = errors.New("the stored-path lookup could not run")
		result := continueCodex(t, ContinueOptions{
			Ref: Ref{Provider: "claude", ID: copyPath}, Config: cfg, Reader: reader, ArchivePath: cfg.DBPath, Verify: VerifyNone,
		})
		warnings := strings.Join(result.Warnings, " ")
		if result.Conversion.ReadFrom != "archive" ||
			!strings.Contains(warnings, "archive") || !strings.Contains(warnings, "the stored-path lookup could not run") {
			t.Errorf("read=%q warnings=%v", result.Conversion.ReadFrom, result.Warnings)
		}
	})

	t.Run("the archive's own refusal is the reported failure", func(t *testing.T) {
		cfg := fixtureConfig(t)
		sourcePath := claudeFixtureFile(t)
		reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
		provider.source = parser.SourceRef{
			Provider: parser.AgentClaude, Key: sourcePath, DisplayPath: sourcePath, FingerprintKey: sourcePath,
		}
		provider.fingerprintErr = errors.New("input/output error")
		archivePath := seedTestArchive(t, func(database *db.DB) {
			for _, machine := range []string{"host-a", "host-b"} {
				dbtest.SeedSession(t, database, machine+"~"+claudeFixtureRef.ID, "example-api", func(s *db.Session) {
					s.Agent = "claude"
					s.Machine = machine
				})
			}
		})
		_, err := Continue(t.Context(), ContinueOptions{
			Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: reader,
			ArchivePath: archivePath, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
			DryRun: true, Verify: VerifyNone,
		})
		var ambiguous *AmbiguousError
		if !errors.As(err, &ambiguous) || len(ambiguous.Candidates) != 2 || errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want AmbiguousError with 2 candidates and not ErrNotFound", err)
		}
	})
}

func TestContinueReportsTheReadsOwnProvenance(t *testing.T) {
	projection := readFixtureConversation(t, claudeFixtureRef)
	projection.Fidelity.ReadFrom = archiveRead
	planted := filepath.Join(t.TempDir(), "not-the-source.jsonl")
	if err := os.WriteFile(planted, []byte("this file is not the conversation's transcript\n"), 0o600); err != nil {
		t.Fatalf("planting file: %v", err)
	}
	projection.Source.SourcePath = planted

	result := continueCodex(t, ContinueOptions{
		Ref: claudeFixtureRef, Config: fixtureConfig(t), Reader: fixedCoreReads{conversation: projection}, Verify: VerifyNone,
	})
	if result.Conversion.ReadFrom != archiveRead || result.Conversion.SourceFidelity.ReadFrom != archiveRead ||
		result.Source == nil || result.Source.Boundary == nil ||
		result.Source.Boundary.State != SourceBoundaryNotTaken ||
		result.Source.Boundary.Path != "" || result.Source.Boundary.SHA256 != "" || result.Source.Boundary.Bytes != 0 ||
		result.Installation.SourceCheckState != SourceCheckNotVerified {
		t.Errorf("unexpected archive provenance report: conv=%+v source=%+v install=%+v",
			result.Conversion, result.Source, result.Installation)
	}

	for _, badReadFrom := range []string{"", " source "} {
		doc := readFixtureConversation(t, claudeFixtureRef)
		doc.Fidelity.ReadFrom = badReadFrom
		if _, err := Continue(context.Background(), ContinueOptions{
			Ref: claudeFixtureRef, Target: TargetCodex, Config: fixtureConfig(t),
			Reader: fixedCoreReads{conversation: doc}, TargetHome: t.TempDir(),
			TargetBinary: missingTargetBinary, Verify: VerifyNone,
		}); err == nil || !strings.Contains(err.Error(), "provenance") {
			t.Errorf("ReadFrom=%q: err=%v, want provenance refusal", badReadFrom, err)
		}
	}
}

func TestContinueReportsTheArchivesAmbiguityInsteadOfAbsence(t *testing.T) {
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentClaude: {t.TempDir()}}
	archivePath := seedTestArchive(t, func(database *db.DB) {
		for _, machine := range []string{"host-a", "host-b"} {
			dbtest.SeedSession(t, database, machine+"~"+claudeFixtureRef.ID, "example-api", func(s *db.Session) {
				s.Agent = "claude"
				s.Machine = machine
			})
		}
	})
	opts := func(ref Ref) ContinueOptions {
		return ContinueOptions{
			Ref: ref, Target: TargetCodex, Config: cfg, ArchivePath: archivePath,
			TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, DryRun: true, Verify: VerifyNone,
		}
	}
	_, err := Continue(t.Context(), opts(claudeFixtureRef))
	var ambiguous *AmbiguousError
	if !errors.As(err, &ambiguous) || len(ambiguous.Candidates) != 2 {
		t.Fatalf("err = %v, want AmbiguousError with 2 candidates", err)
	}
	_, err = Continue(t.Context(), opts(Ref{Provider: "claude", ID: "3c1f4b6e-0d2a-4c8f-9e21-77b0a5d43f12"}))
	if !errors.Is(err, ErrNotFound) || errors.As(err, &ambiguous) {
		t.Errorf("missing ref returned %v, want ErrNotFound without AmbiguousError", err)
	}
}

func TestContinueFromTheArchiveWritesEachRecordedOutcomeOnce(t *testing.T) {
	sourcePath := fixturePath(t, filepath.Join("claude", "-home-user-code-tooling", claudeToolingFixtureRef.ID+".jsonl"))
	cfg := archiveFixtureCopy(t, fixtureConfig(t), sourcePath,
		filepath.Join("-home-user-code-tooling", claudeToolingFixtureRef.ID+".jsonl"))

	result := continueCodex(t, ContinueOptions{
		Ref: claudeToolingFixtureRef, Config: cfg, ArchivePath: cfg.DBPath, Verify: VerifyNone,
	})
	if result.Conversion.ReadFrom != "archive" || result.Conversion.Carried.ToolResults != 2 ||
		result.Verification.Structure.State != VerificationStateVerified ||
		result.Verification.Structure.ReadBack.ToolResults != 2 {
		t.Fatalf("unexpected archived tooling run: conv=%+v struct=%+v", result.Conversion, result.Verification.Structure)
	}
	installed, err := os.ReadFile(result.Installation.Path)
	if err != nil {
		t.Fatalf("reading installed: %v", err)
	}
	outputs, sawJSONLiteral := 0, false
	for _, line := range strings.Split(strings.TrimSpace(string(installed)), "\n") {
		var rec struct {
			Type    string `json:"type"`
			Payload struct {
				Type   string `json:"type"`
				Output string `json:"output"`
			} `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("decoding rollout line: %v", err)
		}
		if rec.Type != codexRecordResponseItem || rec.Payload.Type != codexItemFunctionOutput {
			continue
		}
		outputs++
		switch {
		case strings.Contains(rec.Payload.Output, "no such file or directory"):
		case rec.Payload.Output == `"maxBackoffSeconds"`:
			sawJSONLiteral = true
		default:
			t.Errorf("unexpected output record %q", rec.Payload.Output)
		}
	}
	if !sawJSONLiteral || outputs != 2 {
		t.Errorf("sawJSONLiteral=%v outputs=%d, want true and 2", sawJSONLiteral, outputs)
	}
	if loss := lossCount(t, result.Conversion.Losses, "empty_tool_results"); loss.Count != 1 {
		t.Errorf("empty_tool_results = %+v, want 1", loss)
	}
}
