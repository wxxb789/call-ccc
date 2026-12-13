package ccc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestInspectReportsAnArchiveOnlySession(t *testing.T) {
	cfg := fixtureConfig(t)
	_, archivePath := ingestFile(t, cfg, claudeFixtureFile(t))

	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentClaude: {t.TempDir()}}
	inspection := inspectForTest(t, InspectOptions{
		Ref: claudeFixtureRef, Reader: NewSourceReader(cfg), ArchivePath: archivePath,
	})
	if inspection.Source != nil {
		t.Errorf("read a source from empty root: %+v", inspection.Source)
	}
	if inspection.Archive == nil {
		t.Fatalf("archived session not reported: %v", inspection.Warnings)
	}
	if !strings.Contains(strings.Join(inspection.Warnings, "\n"), "no readable source session for claude:"+claudeFixtureRef.ID) {
		t.Errorf("missing unreadable-source warning: %v", inspection.Warnings)
	}
}

func failingClaudeReader(t *testing.T) (*SourceReader, string) {
	t.Helper()
	cfg := fixtureConfig(t)
	claudeFile := claudeFixtureFile(t)
	reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
	provider.source = parser.SourceRef{
		Provider: parser.AgentClaude, DisplayPath: claudeFile, FingerprintKey: claudeFile,
	}
	provider.outcome = parser.ParseOutcome{
		ResultSetComplete: true,
		SourceErrors: []parser.SourceError{{
			SourceKey:   "cursor-state-store",
			DisplayPath: "/home/user/.cursor/state.db",
			Err:         errors.New("the store is locked by another reader"),
			Retryable:   true,
		}},
	}
	return reader, claudeFile
}

func TestInspectExposesAProviderFailureAndFallsBackToTheArchive(t *testing.T) {
	cfg := fixtureConfig(t)
	reader, claudeFile := failingClaudeReader(t)
	_, archivePath := ingestFile(t, cfg, claudeFile)

	inspection := inspectForTest(t, InspectOptions{
		Ref: claudeFixtureRef, Config: cfg, Reader: reader, ArchivePath: archivePath,
	})
	if inspection.Source != nil || inspection.Archive == nil {
		t.Fatalf("source=%v archive=%v warnings=%v", inspection.Source != nil, inspection.Archive != nil, inspection.Warnings)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	if !strings.Contains(warnings, "the store is locked by another reader") || strings.Contains(warnings, "no readable source session") {
		t.Errorf("unexpected provider-failure warnings: %v", inspection.Warnings)
	}
}

func TestInspectKeepsAProviderFailureWhenNoArchiveHoldsTheSession(t *testing.T) {
	cfg := fixtureConfig(t)
	reader, _ := failingClaudeReader(t)
	archivePath := filepath.Join(t.TempDir(), "ccc", "sessions.db")

	inspection := inspectForTest(t, InspectOptions{
		Ref: claudeFixtureRef, Config: cfg, Reader: reader, ArchivePath: archivePath,
	})
	if inspection.Source != nil || inspection.Archive != nil {
		t.Fatalf("source=%v archive=%v, want neither", inspection.Source, inspection.Archive)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	if !strings.Contains(warnings, "the store is locked by another reader") ||
		strings.Contains(warnings, "no readable source session") ||
		!strings.Contains(warnings, "no archive at ") {
		t.Errorf("unexpected warnings: %v", inspection.Warnings)
	}
}

func TestInspectArchiveOnlyWhenTheProviderIsDisabled(t *testing.T) {
	ctx := context.Background()
	cfg := fixtureConfig(t)
	_, archivePath := ingestFile(t, cfg, claudeFixtureFile(t))

	cfg.DisabledAgents = []parser.AgentType{parser.AgentClaude}
	reader := NewSourceReader(cfg)
	if _, readErr := reader.Read(ctx, claudeFixtureRef); !errors.Is(readErr, ErrSourceDisabled) ||
		!strings.Contains(readErr.Error(), "is disabled in this configuration") {
		t.Fatalf("Read on disabled provider: err=%v", readErr)
	}
	if _, _, err := reader.Resolve(ctx, claudeFixtureRef); !errors.Is(err, ErrSourceDisabled) {
		t.Errorf("Resolve on disabled provider: err=%v, want ErrSourceDisabled", err)
	}

	inspection := inspectForTest(t, InspectOptions{
		Ref: claudeFixtureRef, Config: cfg, Reader: reader, ArchivePath: archivePath,
	})
	if inspection.Source != nil || inspection.Agent != "Claude Code" || inspection.Archive == nil ||
		inspection.Archive.SameMessagesAsSource != nil {
		t.Fatalf("unexpected disabled-provider inspection: %+v", inspection)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	for _, want := range []string{"is disabled in this configuration", "an archive can still hold the session"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings missing %q: %v", want, inspection.Warnings)
		}
	}
	if strings.Contains(warnings, "no readable source session") {
		t.Errorf("disabled provider reported as absence: %v", inspection.Warnings)
	}
}

func TestInspectReturnsAnUnclassifiedReadError(t *testing.T) {
	inspection, err := Inspect(context.Background(), InspectOptions{
		Ref: Ref{Provider: "no-such-provider", ID: "not-a-session"}, Config: fixtureConfig(t),
	})
	if err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Fatalf("err=%v, want unknown provider error", err)
	}
	if inspection.Source != nil || inspection.Archive != nil || inspection.Warnings != nil {
		t.Errorf("failed inspection carries report: %+v", inspection)
	}
}

func TestInspectReportsARetryableResultWithItsMessages(t *testing.T) {
	cfg, _ := codexForkRollouts(t, false)
	inspection := inspectForTest(t, InspectOptions{
		Ref: Ref{Provider: "codex", ID: codexForkID}, Config: cfg,
	})
	if inspection.Source == nil {
		t.Fatalf("fork not read: %v", inspection.Warnings)
	}
	src := inspection.Source
	if !src.Fidelity.NeedsRetry || !strings.Contains(src.Fidelity.RetryReason, "forked from") || src.Counts.Messages < 2 {
		t.Errorf("unexpected retryable read: fidelity=%+v counts=%+v", src.Fidelity, src.Counts)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	if !strings.Contains(warnings, "needing a retry") || !strings.Contains(warnings, "forked from") {
		t.Errorf("retry warning missing: %v", inspection.Warnings)
	}

	resolvedCfg, _ := codexForkRollouts(t, true)
	resolved := inspectForTest(t, InspectOptions{
		Ref: Ref{Provider: "codex", ID: codexForkID}, Config: resolvedCfg,
	})
	if resolved.Source == nil || resolved.Source.Fidelity.NeedsRetry || resolved.Source.Fidelity.RetryReason != "" ||
		strings.Contains(strings.Join(resolved.Warnings, "\n"), "needing a retry") ||
		resolved.Source.Counts.Messages >= src.Counts.Messages {
		t.Errorf("unexpected resolved fork: source=%+v warnings=%v", resolved.Source, resolved.Warnings)
	}
}

func TestInspectNamesTheIdentityOfAPartialContainer(t *testing.T) {
	const sessionID = "5c1d2f30-9b47-4a2c-8f0e-1d2b3c4a5e60"
	root, dbPath := traeContainer(t, traeSessionEntry(sessionID)+","+traeMalformedEntry)
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentTrae: {root}}

	archivePath := filepath.Join(t.TempDir(), "ccc", "sessions.db")
	ingestor, err := NewIngestor(cfg, archivePath)
	if err != nil {
		t.Fatalf("building ingestor: %v", err)
	}
	if err := ingestor.IngestPaths(t.Context(), dbPath); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("ingesting partial container: err=%v, want incomplete", err)
	}

	inspection := inspectForTest(t, InspectOptions{
		Ref: Ref{Provider: "trae", ID: dbPath}, Config: cfg, ArchivePath: archivePath,
	})
	if inspection.Source != nil || inspection.Archive != nil {
		t.Errorf("partial container claimed source=%v archive=%v", inspection.Source, inspection.Archive)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	for _, want := range []string{"trae:" + sessionID, "an archive can still hold the session"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings missing %q: %v", want, inspection.Warnings)
		}
	}

	if err := os.RemoveAll(root); err != nil {
		t.Fatalf("removing source: %v", err)
	}
	byID := inspectForTest(t, InspectOptions{
		Ref: Ref{Provider: "trae", ID: "trae:" + sessionID}, Config: cfg, ArchivePath: archivePath,
	})
	if byID.Archive == nil || byID.Archive.Status.SessionID != "trae:"+sessionID {
		t.Fatalf("archived member = %+v, want %q", byID.Archive, "trae:"+sessionID)
	}
}
