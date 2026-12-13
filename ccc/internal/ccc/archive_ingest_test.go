package ccc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofrs/flock"

	"go.kenn.io/agentsview/internal/config"
)

func TestIngestThenArchiveRead(t *testing.T) {
	cfg := fixtureConfig(t)
	claudeFile := claudeFixtureFile(t)
	codexFile := fixturePath(t, filepath.Join("codex", "2026", "05", "04",
		"rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl"))
	before := hashTree(t, fixtureRoot(t))

	_, archivePath := ingestFiles(t, cfg, claudeFile, codexFile)
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	for _, ref := range []Ref{claudeFixtureRef, codexFixtureRef} {
		fromSource, err := NewSourceReader(cfg).Read(ctx, ref)
		if err != nil {
			t.Fatalf("%s: reading the source: %v", ref.ID, err)
		}
		status, found, err := archive.Status(ctx, ref)
		if err != nil || !found {
			t.Fatalf("%s: archive status found=%v err=%v", ref.ID, found, err)
		}
		fromArchive, err := archive.Read(ctx, ref)
		if err != nil {
			t.Fatalf("%s: reading the archive: %v", ref.ID, err)
		}
		sourceCounts, archiveCounts := Summarize(fromSource.Messages), Summarize(fromArchive.Messages)
		if status.MessageCount != archiveCounts.Messages {
			t.Errorf("%s: status reports %d message(s), read returned %d", ref.ID, status.MessageCount, archiveCounts.Messages)
		}
		if fromArchive.Fidelity.ReadFrom != "archive" || fromArchive.Fidelity.ContentShown != "tool-payloads" {
			t.Errorf("%s: archive read fidelity = %+v", ref.ID, fromArchive.Fidelity)
		}
		if fromArchive.Fidelity.MalformedLines != fromSource.Fidelity.MalformedLines {
			t.Errorf("%s: malformed-line count differs (source %d, archive %d)",
				ref.ID, fromSource.Fidelity.MalformedLines, fromArchive.Fidelity.MalformedLines)
		}
		same, folded, warnings := compareMessages(fromSource.Messages, fromArchive.Messages)
		if !same {
			t.Errorf("%s: archive and source messages disagree: %v", ref.ID, warnings)
		}
		if status.SourcePath == "" || status.Project == "" {
			t.Errorf("%s: archive status lost source identity: %+v", ref.ID, status)
		}
		if ref == claudeFixtureRef {
			if folded != 1 {
				t.Errorf("claude: folded tool-result rows = %d, want 1", folded)
			}
			foldedResults := fromArchive.Messages[2].ToolResults
			if len(foldedResults) != 1 || foldedResults[0].ContentSize != 37 || foldedResults[0].ContentRaw != "" {
				t.Errorf("claude: blocked-category result = %+v, want length 37 with empty body", foldedResults)
			}
		} else {
			if folded != 0 {
				t.Errorf("codex: unexpected folded rows: %d", folded)
			}
			foundBody := false
			for _, message := range fromArchive.Messages {
				for _, result := range message.ToolResults {
					if strings.Contains(result.ContentRaw, "maxBackoffSeconds") {
						foundBody = true
					}
				}
			}
			if !foundBody {
				t.Errorf("codex: the archive dropped the shell result body")
			}
		}
		if sourceCounts.ToolCalls != archiveCounts.ToolCalls ||
			sourceCounts.CompactBoundaries != archiveCounts.CompactBoundaries ||
			sourceCounts.SystemRecords != archiveCounts.SystemRecords {
			t.Errorf("%s: tool/compaction counts differ (source %+v, archive %+v)", ref.ID, sourceCounts, archiveCounts)
		}
	}

	after := hashTree(t, fixtureRoot(t))
	if len(before) != len(after) {
		t.Fatalf("the fixture tree changed size: %d -> %d file(s)", len(before), len(after))
	}
	for path, sum := range before {
		if after[path] != sum {
			t.Errorf("fixture %s changed while being read", path)
		}
	}
}

func TestIngestorNeedsAnExplicitAbsolutePath(t *testing.T) {
	cfg := fixtureConfig(t)
	for _, bad := range []string{"relative/sessions.db", ""} {
		if _, err := NewIngestor(cfg, bad); err == nil {
			t.Fatalf("NewIngestor accepted %q", bad)
		}
	}
	if _, err := NewIngestor(cfg, cfg.DBPath); err != nil {
		t.Fatalf("NewIngestor rejected an explicit isolated archive path: %v", err)
	}
}

func TestIngestorRefusesAHeldWriteLock(t *testing.T) {
	cfg := fixtureConfig(t)
	dir := t.TempDir()
	holder := flock.New(filepath.Join(dir, writeOwnerLockFile))
	if held, err := holder.TryLock(); err != nil || !held {
		t.Fatalf("taking write-owner lock: held=%v err=%v", held, err)
	}
	defer holder.Unlock()

	ingestor, err := NewIngestor(cfg, filepath.Join(dir, "sessions.db"))
	if err != nil {
		t.Fatalf("building ingestor: %v", err)
	}
	if err := ingestor.IngestPaths(context.Background(), claudeFixtureFile(t)); err == nil {
		t.Fatal("IngestPaths wrote while another writer held the write-owner lock")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "sessions.db")); !os.IsNotExist(statErr) {
		t.Errorf("refused ingest created an archive anyway (stat err = %v)", statErr)
	}
}

func TestIngestorReusesAStaleWriteLock(t *testing.T) {
	cfg := fixtureConfig(t)
	dir := t.TempDir()
	stale := flock.New(filepath.Join(dir, writeOwnerLockFile))
	if held, err := stale.TryLock(); err != nil || !held {
		t.Fatalf("preparing stale lock: held=%v err=%v", held, err)
	}
	if err := stale.Unlock(); err != nil {
		t.Fatalf("releasing stale lock: %v", err)
	}
	ingestor, err := NewIngestor(cfg, filepath.Join(dir, "sessions.db"))
	if err != nil {
		t.Fatalf("building ingestor: %v", err)
	}
	if err := ingestor.IngestPaths(context.Background(), claudeFixtureFile(t)); err != nil {
		t.Fatalf("ingesting past an unheld lock file: %v", err)
	}
}

func TestArchiveMissingIsReported(t *testing.T) {
	cfg := fixtureConfig(t)
	if _, err := OpenArchive(context.Background(), filepath.Join(cfg.DataDir, "absent.db")); err == nil {
		t.Fatal("OpenArchive accepted a missing archive")
	}
	empty := filepath.Join(cfg.DataDir, "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatalf("writing empty file: %v", err)
	}
	if _, err := OpenArchive(context.Background(), empty); err == nil {
		t.Fatal("OpenArchive accepted an empty archive")
	}
}

func TestArchiveReadDoesNotChangeTheArchive(t *testing.T) {
	cfg := fixtureConfig(t)
	_, archivePath := ingestFile(t, cfg, claudeFixtureFile(t))
	dir := filepath.Dir(archivePath)
	before := hashTree(t, dir)["sessions.db"]

	ctx := context.Background()
	archive, err := OpenArchive(ctx, archivePath)
	if err != nil {
		t.Fatalf("opening archive: %v", err)
	}
	if _, _, err := archive.Status(ctx, claudeFixtureRef); err != nil {
		t.Fatalf("status: %v", err)
	}
	if _, err := archive.Read(ctx, claudeFixtureRef); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := archive.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if after := hashTree(t, dir)["sessions.db"]; after != before {
		t.Errorf("reading archive changed sessions.db (%s -> %s)", before, after)
	}
	allowed := map[string]bool{
		"sessions.db": true, "sessions.db-wal": true, "sessions.db-shm": true, writeOwnerLockFile: true,
	}
	for path := range hashTree(t, dir) {
		if !allowed[path] {
			t.Errorf("reading archive created %s", path)
		}
	}
}

func TestArchiveReadNamesWhatItShows(t *testing.T) {
	claudeFile := claudeFixtureFile(t)
	cases := []struct {
		policy   config.ArchiveContent
		shown    string
		warning  string
		warnsNil bool
	}{
		{policy: config.ArchiveContentFull, shown: "tool-payloads", warnsNil: true},
		{policy: config.ArchiveContentTranscripts, shown: "message-text", warning: "shows no tool inputs or results"},
		{policy: config.ArchiveContentUsage, shown: "none", warning: "shows no message text and no tool inputs or results"},
	}
	for _, tc := range cases {
		t.Run(string(tc.policy), func(t *testing.T) {
			cfg := fixtureConfig(t)
			cfg.ArchiveContent = tc.policy
			_, archivePath := ingestFile(t, cfg, claudeFile)
			archive := openTestArchive(t, archivePath, nil)
			fromArchive, err := archive.Read(t.Context(), claudeFixtureRef)
			if err != nil {
				t.Fatalf("reading archive: %v", err)
			}
			if fromArchive.Fidelity.ContentShown != tc.shown {
				t.Errorf("%s: content shown = %q, want %q", tc.policy, fromArchive.Fidelity.ContentShown, tc.shown)
			}
			inspection := inspectForTest(t, InspectOptions{
				Ref: claudeFixtureRef, Reader: NewSourceReader(cfg), ArchivePath: archivePath,
			})
			if inspection.Archive == nil {
				t.Fatalf("archived session not reported: warnings %v", inspection.Warnings)
			}
			if inspection.Archive.ContentShown != tc.shown {
				t.Errorf("inspection content shown = %q, want %q", inspection.Archive.ContentShown, tc.shown)
			}
			warnings := strings.Join(inspection.Warnings, "\n")
			if tc.warnsNil {
				if strings.Contains(warnings, "shows no message text") || strings.Contains(warnings, "shows no tool inputs") {
					t.Errorf("full read reported as narrowed: %v", inspection.Warnings)
				}
				return
			}
			if !strings.Contains(warnings, tc.warning) {
				t.Errorf("%s read not reported: %v", tc.policy, inspection.Warnings)
			}
			if strings.Contains(warnings, "projection") {
				t.Errorf("warning names invisible storage policy: %v", inspection.Warnings)
			}
		})
	}
}

func TestArchiveReadDoesNotCallAPayloadFreeReadNarrowed(t *testing.T) {
	source, cfg := toolFreeFixture(t)
	cfg.ArchiveContent = config.ArchiveContentFull
	_, archivePath := ingestFile(t, cfg, source)
	archive := openTestArchive(t, archivePath, nil)
	ctx := context.Background()
	fromArchive, err := archive.Read(ctx, claudeFixtureRef)
	if err != nil {
		t.Fatalf("reading archive: %v", err)
	}
	if fromArchive.Fidelity.ContentShown != "message-text" {
		t.Errorf("tool-free session reads as %q, want %q", fromArchive.Fidelity.ContentShown, "message-text")
	}
	if status, found, err := archive.Status(ctx, claudeFixtureRef); err != nil || !found || status.MessageCount != len(fromArchive.Messages) {
		t.Fatalf("status=%+v found=%v err=%v vs %d messages", status, found, err, len(fromArchive.Messages))
	}
	inspection := inspectForTest(t, InspectOptions{
		Ref: claudeFixtureRef, Reader: NewSourceReader(cfg), ArchivePath: archivePath,
	})
	if inspection.Archive == nil {
		t.Fatalf("archived session not reported: %v", inspection.Warnings)
	}
	warnings := strings.Join(inspection.Warnings, "\n")
	if !strings.Contains(warnings, "the archive read shows no tool inputs or results") {
		t.Errorf("read does not state what it showed: %v", inspection.Warnings)
	}
	if strings.Contains(warnings, "projection") {
		t.Errorf("warning claims storage policy: %v", inspection.Warnings)
	}
}
