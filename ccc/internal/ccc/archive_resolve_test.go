package ccc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/dbtest"
	"go.kenn.io/agentsview/internal/parser"
)

func TestResolveRejectsAnUnknownProviderAndEmptyID(t *testing.T) {
	reader := NewSourceReader(fixtureConfig(t))
	ctx := context.Background()
	if _, _, err := reader.Resolve(ctx, Ref{Provider: "no-such-agent", ID: "x"}); err == nil {
		t.Error("Resolve accepted an unknown provider")
	}
	if _, _, err := reader.Resolve(ctx, Ref{Provider: "claude", ID: "  "}); err == nil {
		t.Error("Resolve accepted an empty session id")
	}
	if _, err := reader.Read(ctx, Ref{Provider: "claude", ID: "00000000-0000-4000-8000-000000000000"}); err == nil {
		t.Error("Read answered an absent session")
	}
}

func TestPathReferenceResolvesTheSameSession(t *testing.T) {
	cfg := fixtureConfig(t)
	path := claudeFixtureFile(t)
	byPath, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "claude", ID: path})
	if err != nil {
		t.Fatalf("reading by path: %v", err)
	}
	if byPath.Source.Provider != string(parser.AgentClaude) || byPath.Source.SourcePath != path {
		t.Errorf("path read reports provider=%q source=%q, want claude / %q",
			byPath.Source.Provider, byPath.Source.SourcePath, path)
	}
}

func TestHostQualifiedReferenceResolvesThatHostsSession(t *testing.T) {
	const native = "0c8e5f21-3d6a-4b7c-9f10-2ab4cd6ef812"
	localID, remoteID, bareHostB := "codex:"+native, "host-a~codex:"+native, "host-b~"+native
	archivePath := seedTestArchive(t, func(database *db.DB) {
		seedUserSession(t, database, localID, "example-api", "codex", "local", "the session recorded on this machine")
		seedUserSession(t, database, remoteID, "example-api", "codex", "host-a", "the session recorded on host-a")
		seedUserSession(t, database, "host-a~codex-fork:"+native, "example-api", "codex", "host-a", "the fork recorded on host-a")
		seedUserSession(t, database, "host-b~codex:"+native, "example-api", "codex", "host-b", "the session recorded on host-b")
	})
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	qualified := Ref{Provider: "codex", ID: remoteID}
	status, found, err := archive.Status(ctx, qualified)
	if err != nil || !found || status.SessionID != remoteID {
		t.Fatalf("%s: found=%v err=%v status=%+v, want %q", qualified.ID, found, err, status, remoteID)
	}
	conv, err := archive.Read(ctx, qualified)
	if err != nil || len(conv.Messages) != 1 || !strings.Contains(conv.Messages[0].Content, "host-a") {
		t.Fatalf("%s read wrong conversation: err=%v msgs=%+v", qualified.ID, err, conv.Messages)
	}
	if status, found, err := archive.Status(ctx, Ref{Provider: "codex", ID: bareHostB}); err != nil ||
		!found || status.SessionID != "host-b~codex:"+native {
		t.Errorf("%s: found=%v err=%v status=%+v, want host-b's row", bareHostB, found, err, status)
	}
	_, _, err = archive.Status(ctx, Ref{Provider: "codex", ID: "host-a~" + native})
	var ambiguous *AmbiguousError
	if !errors.As(err, &ambiguous) || len(ambiguous.Candidates) != 2 {
		t.Fatalf("two host-a rows: err=%v, want AmbiguousError with 2 candidates", err)
	}
	for _, id := range []string{"host-c~codex:" + native, "host-a~codex:" + native + "x"} {
		if status, found, err := archive.Status(ctx, Ref{Provider: "codex", ID: id}); err != nil || found {
			t.Errorf("%s resolved %+v (found=%v err=%v), want not found", id, status, found, err)
		}
	}
}

func TestHostQualifiedReferenceIsReportedWithoutASource(t *testing.T) {
	cfg := fixtureConfig(t)
	remoteID := "host-a~codex:" + codexFixtureRef.ID
	archivePath := seedTestArchive(t, func(database *db.DB) {
		seedUserSession(t, database, remoteID, "example-api", "codex", "host-a", "the session recorded on host-a")
	})
	inspection := inspectForTest(t, InspectOptions{
		Ref: Ref{Provider: "codex", ID: remoteID}, Config: cfg, ArchivePath: archivePath,
	})
	if inspection.Source != nil {
		t.Errorf("host-qualified reference read a local source: %+v", inspection.Source.Identity)
	}
	if inspection.Archive == nil || inspection.Archive.Status.SessionID != remoteID {
		t.Fatalf("archived session = %+v, want %q (warnings: %v)", inspection.Archive, remoteID, inspection.Warnings)
	}
	if !strings.Contains(strings.Join(inspection.Warnings, "\n"), "another machine") {
		t.Errorf("warnings do not explain remote source: %v", inspection.Warnings)
	}
}

func TestPathReferenceFindsTheArchivedSession(t *testing.T) {
	cfg := fixtureConfig(t)
	claudeFile := claudeFixtureFile(t)
	_, archivePath := ingestFile(t, cfg, claudeFile)
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	byPath := Ref{Provider: "claude", ID: claudeFile}
	status, found, err := archive.Status(ctx, byPath)
	if err != nil || !found {
		t.Fatalf("status by path: found=%v err=%v", found, err)
	}
	fromPath, err := archive.Read(ctx, byPath)
	if err != nil {
		t.Fatalf("reading by path: %v", err)
	}
	fromID, err := archive.Read(ctx, claudeFixtureRef)
	if err != nil {
		t.Fatalf("reading by id: %v", err)
	}
	if Summarize(fromPath.Messages) != Summarize(fromID.Messages) {
		t.Errorf("path ref read different session: %+v vs %+v", Summarize(fromPath.Messages), Summarize(fromID.Messages))
	}
	inspection := inspectForTest(t, InspectOptions{
		Ref: byPath, Reader: NewSourceReader(cfg), ArchivePath: archivePath,
	})
	if inspection.Archive == nil || inspection.Archive.Status.SessionID != status.SessionID {
		t.Fatalf("inspection archive = %+v, want %q (warnings: %v)", inspection.Archive, status.SessionID, inspection.Warnings)
	}
}

func TestRelativePathReferenceFindsTheArchivedSession(t *testing.T) {
	cfg := fixtureConfig(t)
	_, archivePath := ingestFile(t, cfg, claudeFixtureFile(t))
	ctx := context.Background()
	relative := Ref{Provider: "claude", ID: filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")}

	archive := openTestArchive(t, archivePath, cfg.AgentDirs)
	status, found, err := archive.Status(ctx, relative)
	if err != nil || !found {
		t.Fatalf("status of relative %s: found=%v err=%v", relative.ID, found, err)
	}
	inspection := inspectForTest(t, InspectOptions{
		Ref: relative, Config: cfg, ArchivePath: archivePath,
	})
	if inspection.Source == nil || inspection.Archive == nil || inspection.Archive.Status.SessionID != status.SessionID {
		t.Fatalf("inspection source=%v archive=%+v want %q (warnings: %v)",
			inspection.Source != nil, inspection.Archive, status.SessionID, inspection.Warnings)
	}
	plain := openTestArchive(t, archivePath, nil)
	if status, found, err := plain.Status(ctx, relative); err != nil || found {
		t.Errorf("archive without roots resolved %s: found=%v err=%v status=%+v", relative.ID, found, err, status)
	}
}

func TestArchiveReferenceDoesNotCrossProviders(t *testing.T) {
	cfg := fixtureConfig(t)
	_, archivePath := ingestFile(t, cfg, claudeFixtureFile(t))
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	crossed := Ref{Provider: "codex", ID: claudeFixtureRef.ID}
	if status, found, err := archive.Status(ctx, crossed); err != nil || found {
		t.Errorf("codex ref resolved claude row: found=%v err=%v status=%+v", found, err, status)
	}
	if _, err := archive.Read(ctx, crossed); !errors.Is(err, ErrNotFound) {
		t.Errorf("reading codex ref: err=%v, want ErrNotFound", err)
	}
	inspection := inspectForTest(t, InspectOptions{
		Ref: crossed, Reader: NewSourceReader(cfg), ArchivePath: archivePath,
	})
	if inspection.Archive != nil {
		t.Errorf("inspection reported claude row for codex ref: %+v", inspection.Archive)
	}
	if !strings.Contains(strings.Join(inspection.Warnings, "\n"), "no readable source session for codex:"+claudeFixtureRef.ID) {
		t.Errorf("missing unreadable-source warning: %v", inspection.Warnings)
	}
}

func TestPathRecordIDsSelectsAndOrdersTheRowsOfAPath(t *testing.T) {
	records := []db.SessionPathRecord{
		{ID: "second-conversation", FilePath: "/sessions/a.jsonl", MessageCount: 3},
		{ID: "trashed-conversation", FilePath: "/sessions/a.jsonl", Trashed: true},
		{ID: "another-path", FilePath: "/sessions/b.jsonl"},
		{ID: "first-conversation", FilePath: "/sessions/a.jsonl"},
		{ID: "reconciled-conversation", FilePath: "/sessions/a.jsonl", SourceMissing: true},
	}
	cases := []struct {
		paths []string
		want  []string
	}{
		{[]string{"/sessions/a.jsonl"}, []string{"first-conversation", "reconciled-conversation", "second-conversation"}},
		{[]string{"/sessions/a.jsonl", "/sessions/b.jsonl"}, []string{"another-path", "first-conversation", "reconciled-conversation", "second-conversation"}},
		{[]string{"/sessions/c.jsonl"}, nil},
	}
	for _, tc := range cases {
		if got := pathRecordIDs(records, tc.paths); !slices.Equal(got, tc.want) {
			t.Errorf("pathRecordIDs(%v) = %v, want %v", tc.paths, got, tc.want)
		}
	}
}

func TestDeletedSourcePathFallsBackToTheArchive(t *testing.T) {
	root := t.TempDir()
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentClaude: {filepath.Join(root, "claude")}}
	relative := filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	source := filepath.Join(root, "claude", relative)
	data, err := os.ReadFile(claudeFixtureFile(t))
	if err != nil {
		t.Fatalf("reading committed fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatalf("preparing root: %v", err)
	}
	if err := os.WriteFile(source, data, 0o600); err != nil {
		t.Fatalf("writing transcript copy: %v", err)
	}

	ingestor, archivePath := ingestFile(t, cfg, source)
	if err := os.Remove(source); err != nil {
		t.Fatalf("removing source: %v", err)
	}
	byPath := Ref{Provider: "claude", ID: source}
	inspection := inspectForTest(t, InspectOptions{Ref: byPath, Config: cfg, ArchivePath: archivePath})
	if inspection.Source != nil {
		t.Errorf("reported source for deleted path: %+v", inspection.Source.Identity)
	}
	if inspection.Archive == nil || inspection.Archive.Status.SessionID != claudeFixtureRef.ID {
		t.Fatalf("archived session = %+v, want %q (warnings: %v)", inspection.Archive, claudeFixtureRef.ID, inspection.Warnings)
	}
	if !strings.Contains(strings.Join(inspection.Warnings, "\n"), "no readable source session for claude:"+source) {
		t.Errorf("missing unreadable-source warning: %v", inspection.Warnings)
	}

	reconcileVanishedSource(t, ingestor, source)
	requireSourceMissing(t, archivePath, claudeFixtureRef.ID)
	reconciled := inspectForTest(t, InspectOptions{Ref: byPath, Config: cfg, ArchivePath: archivePath})
	if reconciled.Archive == nil || reconciled.Archive.Status.SessionID != claudeFixtureRef.ID {
		t.Fatalf("reconciled path resolved %+v, want %q", reconciled.Archive, claudeFixtureRef.ID)
	}
}

func TestUnreadableSourceFallsBackToTheArchive(t *testing.T) {
	cfg := fixtureConfig(t)
	sourcePath := claudeFixtureFile(t)
	cfg = archiveFixtureCopy(t, cfg, sourcePath, filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))

	reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
	provider.source = parser.SourceRef{
		Provider: parser.AgentClaude, Key: sourcePath, DisplayPath: sourcePath, FingerprintKey: sourcePath,
	}
	provider.fingerprintErr = errors.New("input/output error")

	inspection := inspectForTest(t, InspectOptions{
		Ref: claudeFixtureRef, Config: cfg, Reader: reader, ArchivePath: cfg.DBPath,
	})
	if inspection.Source != nil {
		t.Errorf("reported unreadable source: %+v", inspection.Source.Identity)
	}
	if inspection.Archive == nil || inspection.Archive.Status.SessionID != claudeFixtureRef.ID {
		t.Fatalf("archived session = %+v, want %q (warnings: %v)", inspection.Archive, claudeFixtureRef.ID, inspection.Warnings)
	}
	if !strings.Contains(strings.Join(inspection.Warnings, "\n"), "input/output error") {
		t.Errorf("missing fingerprint error in warnings: %v", inspection.Warnings)
	}
}

func TestRelativePathReferenceAsksEveryConfiguredRoot(t *testing.T) {
	cfg, _, _, relative, source := twoRootClaudeFixture(t)
	_, archivePath := ingestFile(t, cfg, source)
	archive := openTestArchive(t, archivePath, cfg.AgentDirs)

	status, found, err := archive.Status(t.Context(), Ref{Provider: "claude", ID: relative})
	if err != nil || !found || status.SessionID != claudeFixtureRef.ID {
		t.Fatalf("relative ref answered found=%v err=%v status=%+v, want %q", found, err, status, claudeFixtureRef.ID)
	}
}

func TestRelativePathReferenceAsksEveryRootBeforeFallingBack(t *testing.T) {
	cfg, rootA, _, relative, source := twoRootClaudeFixture(t)
	_, archivePath := ingestFile(t, cfg, source)
	ctx := context.Background()

	stored := filepath.Join(rootA, relative)
	database, err := db.Open(ctx, archivePath)
	if err != nil {
		t.Fatalf("opening archive to seed retained row: %v", err)
	}
	seedUserSession(t, database, "conversation-of-root-a", "example-api", "claude", "local",
		"the conversation root A lost", func(s *db.Session) { p := stored; s.FilePath = &p })
	markSeededSourceMissing(t, database, "claude", "conversation-of-root-a", stored)
	if err := database.Close(); err != nil {
		t.Fatalf("closing seeded archive: %v", err)
	}

	archive := openTestArchive(t, archivePath, cfg.AgentDirs)
	status, found, err := archive.Status(ctx, Ref{Provider: "claude", ID: relative})
	if err != nil || !found || status.SessionID != claudeFixtureRef.ID || status.Agent != "claude" {
		t.Fatalf("relative ref resolved found=%v err=%v status=%+v, want %q", found, err, status, claudeFixtureRef.ID)
	}
	if _, err := archive.Read(ctx, Ref{Provider: "claude", ID: "conversation-of-root-a"}); err != nil {
		t.Errorf("retained row not readable by id: %v", err)
	}
}

func TestPathReferenceDoesNotCrossProviders(t *testing.T) {
	cfg := fixtureConfig(t)
	claudeFile := claudeFixtureFile(t)
	_, archivePath := ingestFile(t, cfg, claudeFile)
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	crossed := Ref{Provider: "codex", ID: claudeFile}
	if status, found, err := archive.Status(ctx, crossed); err != nil || found {
		t.Errorf("codex ref resolved claude path: found=%v err=%v status=%+v", found, err, status)
	}
	if _, err := archive.Read(ctx, crossed); !errors.Is(err, ErrNotFound) {
		t.Errorf("reading codex path: err=%v, want ErrNotFound", err)
	}
	status, found, err := archive.Status(ctx, Ref{Provider: "claude", ID: claudeFile})
	if err != nil || !found || status.SessionID != claudeFixtureRef.ID || status.Agent != "claude" {
		t.Fatalf("claude:%s resolved found=%v err=%v status=%+v", claudeFile, found, err, status)
	}
}

func TestPathReferenceIgnoresATrashedSession(t *testing.T) {
	cfg := fixtureConfig(t)
	claudeFile := claudeFixtureFile(t)
	_, archivePath := ingestFile(t, cfg, claudeFile)
	ctx := context.Background()
	database, err := db.Open(ctx, archivePath)
	if err != nil {
		t.Fatalf("opening archive to trash row: %v", err)
	}
	if err := database.SoftDeleteSession(ctx, claudeFixtureRef.ID); err != nil {
		t.Fatalf("trashing row: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("closing archive: %v", err)
	}

	archive := openTestArchive(t, archivePath, nil)
	byPath := Ref{Provider: "claude", ID: claudeFile}
	if status, found, err := archive.Status(ctx, byPath); err != nil || found {
		t.Errorf("trashed row answered path ref: found=%v err=%v status=%+v", found, err, status)
	}
	if _, err := archive.Read(ctx, byPath); !errors.Is(err, ErrNotFound) {
		t.Errorf("reading trashed row by path: err=%v, want ErrNotFound", err)
	}
}

func TestPathReferencePrefersTheSourcesCurrentMembers(t *testing.T) {
	var shared string
	archivePath := seedTestArchive(t, func(database *db.DB) {
		shared = filepath.Join(t.TempDir(), "claude", "shared.jsonl")
		for _, row := range []struct{ id, body string }{
			{"live-conversation", "the conversation the source still holds"},
			{"reconciled-conversation", "the conversation whose source went away"},
		} {
			seedUserSession(t, database, row.id, "example-api", "claude", "", row.body, func(s *db.Session) {
				p := shared
				s.FilePath = &p
			})
		}
		markSeededSourceMissing(t, database, "claude", "reconciled-conversation", shared)
	})
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)
	status, found, err := archive.Status(ctx, Ref{Provider: "claude", ID: shared})
	if err != nil || !found || status.SessionID != "live-conversation" {
		t.Fatalf("path resolved found=%v err=%v status=%+v, want live-conversation", found, err, status)
	}
	conv, err := archive.Read(ctx, Ref{Provider: "claude", ID: "reconciled-conversation"})
	if err != nil || len(conv.Messages) != 1 || !strings.Contains(conv.Messages[0].Content, "went away") {
		t.Fatalf("retained row read wrong conversation: err=%v msgs=%+v", err, conv.Messages)
	}
}

func TestArchiveDoesNotAnswerACrossProviderHostQualifiedReference(t *testing.T) {
	remoteID := "host-a~" + claudeFixtureRef.ID
	archivePath := seedTestArchive(t, func(database *db.DB) {
		seedUserSession(t, database, remoteID, "example-api", "claude", "host-a", "the claude session recorded on host-a")
	})
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	crossed := Ref{Provider: "codex", ID: remoteID}
	if status, found, err := archive.Status(ctx, crossed); err != nil || found {
		t.Errorf("codex ref resolved claude row: found=%v err=%v status=%+v", found, err, status)
	}
	if _, err := archive.Read(ctx, crossed); !errors.Is(err, ErrNotFound) {
		t.Errorf("reading codex ref: err=%v, want ErrNotFound", err)
	}
	status, found, err := archive.Status(ctx, Ref{Provider: "claude", ID: remoteID})
	if err != nil || !found || status.SessionID != remoteID || status.Agent != "claude" {
		t.Fatalf("claude:%s resolved found=%v err=%v status=%+v", remoteID, found, err, status)
	}
}

func TestArchiveFindsAHostQualifiedRowBeyondTheFirstCandidates(t *testing.T) {
	const native = "3f7a0c14-2b6d-4e59-8c1a-5d2f9e0b7a41"
	requestedID := "host-a~codex:" + native
	archivePath := seedTestArchive(t, func(database *db.DB) {
		for index := range 6 {
			host := fmt.Sprintf("host-z%d", index)
			started := fmt.Sprintf("2026-10-%02dT10:00:00Z", index+8)
			seedUserSession(t, database, host+"~codex:"+native, "example-api", "codex", host,
				"a copy recorded on "+host, func(s *db.Session) { s.StartedAt = &started })
		}
		started := "2026-10-01T10:00:00Z"
		seedUserSession(t, database, requestedID, "example-api", "codex", "host-a",
			"the session the reference names", func(s *db.Session) { s.StartedAt = &started })
	})
	archive := openTestArchive(t, archivePath, nil)
	status, found, err := archive.Status(t.Context(), Ref{Provider: "codex", ID: "host-a~" + native})
	if err != nil || !found || status.SessionID != requestedID {
		t.Fatalf("resolved found=%v err=%v status=%+v, want %q", found, err, status, requestedID)
	}
}

func TestArchiveDisclosesACandidateListItCannotComplete(t *testing.T) {
	const native = "b41d9e37-0f5c-4a2b-8d63-1e7c9f0a2b58"
	archivePath := seedTestArchive(t, func(database *db.DB) {
		for index := range rawSuffixCandidateCap + 1 {
			id := fmt.Sprintf("flood-%d~codex:%s", index, native)
			dbtest.SeedSession(t, database, id, "example-api", func(s *db.Session) {
				s.Agent = "codex"
				s.Machine = fmt.Sprintf("flood-%d", index)
			})
		}
	})
	archive := openTestArchive(t, archivePath, nil)
	_, found, err := archive.Status(t.Context(), Ref{Provider: "codex", ID: "host-a~" + native})
	if found || !errors.Is(err, ErrTruncatedCandidates) {
		t.Fatalf("found=%v err=%v, want ErrTruncatedCandidates", found, err)
	}
}

func TestFreebuffSessionResolvesThroughItsCodebuffProvider(t *testing.T) {
	ctx := context.Background()
	cfg := fixtureConfig(t)
	root, chatPath, project, timestamp := freebuffSession(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentCodebuff: {root}}
	nativeID := project + ":" + timestamp
	freebuffID := string(parser.AgentFreebuff) + ":" + nativeID

	reader := NewSourceReader(cfg)
	source, err := reader.Read(ctx, Ref{Provider: "codebuff", ID: nativeID})
	if err != nil || source.Source.SessionID != freebuffID {
		t.Fatalf("codebuff source read: err=%v id=%q want %q", err, source.Source.SessionID, freebuffID)
	}
	byLabel, err := reader.Read(ctx, Ref{Provider: string(parser.AgentFreebuff), ID: nativeID})
	if err != nil || byLabel.Source.SessionID != freebuffID || byLabel.Source.Agent == "" {
		t.Fatalf("freebuff label source read: err=%v id=%q agent=%q", err, byLabel.Source.SessionID, byLabel.Source.Agent)
	}
	sourceLabel := byLabel.Source.Agent

	ingestor, archivePath := ingestFile(t, cfg, chatPath)
	archive := openTestArchive(t, archivePath, nil)
	spellings := []Ref{
		{Provider: "codebuff", ID: nativeID},
		{Provider: "codebuff", ID: freebuffID},
		{Provider: string(parser.AgentFreebuff), ID: nativeID},
		{Provider: "codebuff", ID: chatPath},
	}
	assertArchiveAnswer := func(state string) {
		t.Helper()
		for _, ref := range spellings {
			status, found, err := archive.Status(ctx, ref)
			if err != nil || !found {
				t.Fatalf("%s: status(%s:%s) found=%v err=%v", state, ref.Provider, ref.ID, found, err)
			}
			if status.SessionID != freebuffID || status.Agent != string(parser.AgentFreebuff) || status.AgentLabel != sourceLabel {
				t.Errorf("%s: %s:%s -> %+v, want id=%q agent=%q label=%q",
					state, ref.Provider, ref.ID, status, freebuffID, parser.AgentFreebuff, sourceLabel)
			}
			conv, err := archive.Read(ctx, ref)
			if err != nil || len(conv.Messages) != 2 {
				t.Errorf("%s: read(%s:%s) err=%v msgs=%d, want 2", state, ref.Provider, ref.ID, err, len(conv.Messages))
			}
		}
	}
	assertArchiveAnswer("while source is present")

	relative := filepath.Join(project, "chats", timestamp, "chat-messages.json")
	if _, err := reader.Read(ctx, Ref{Provider: string(parser.AgentFreebuff), ID: relative}); err != nil {
		t.Errorf("reading relative Freebuff path: %v", err)
	}
	rooted := openTestArchive(t, archivePath, cfg.AgentDirs)
	for _, provider := range []string{"codebuff", string(parser.AgentFreebuff)} {
		status, found, err := rooted.Status(ctx, Ref{Provider: provider, ID: relative})
		if err != nil || !found || status.SessionID != freebuffID {
			t.Errorf("relative %s path: found=%v err=%v id=%q, want %q", provider, found, err, status.SessionID, freebuffID)
		}
	}
	if status, found, err := archive.Status(ctx, Ref{Provider: "codex", ID: nativeID}); err != nil || found {
		t.Errorf("codex:%s resolved %+v (found=%v err=%v), want not found", nativeID, status, found, err)
	}

	if err := os.RemoveAll(root); err != nil {
		t.Fatalf("removing source: %v", err)
	}
	assertArchiveAnswer("after source is gone")

	reconcileVanishedSource(t, ingestor, chatPath)
	requireSourceMissing(t, archivePath, freebuffID)
	assertArchiveAnswer("after reconciliation")

	inspection := inspectForTest(t, InspectOptions{
		Ref: Ref{Provider: string(parser.AgentFreebuff), ID: nativeID}, Config: cfg, ArchivePath: archivePath,
	})
	if inspection.Archive == nil || inspection.Agent == "" || inspection.Agent != inspection.Archive.Status.AgentLabel {
		t.Errorf("inspection agent=%q archive=%+v", inspection.Agent, inspection.Archive)
	}
}

func TestHostQualifiedFreebuffRowResolvesThroughItsCodebuffProvider(t *testing.T) {
	const native = "example-project:2026-07-15T20-01-32.065Z"
	localID, remoteID := "codebuff:"+native, "host-a~freebuff:"+native
	archivePath := seedTestArchive(t, func(database *db.DB) {
		seedUserSession(t, database, localID, "example-project", string(parser.AgentCodebuff), "local", "the Codebuff session recorded here")
		seedUserSession(t, database, remoteID, "example-project", string(parser.AgentFreebuff), "host-a", "the Freebuff session recorded on host-a")
	})
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	for _, ref := range []Ref{{Provider: "codebuff", ID: remoteID}, {Provider: "codebuff", ID: "host-a~" + native}} {
		status, found, err := archive.Status(ctx, ref)
		if err != nil || !found || status.SessionID != remoteID {
			t.Fatalf("%s:%s -> found=%v err=%v status=%+v, want %q", ref.Provider, ref.ID, found, err, status, remoteID)
		}
		conv, err := archive.Read(ctx, ref)
		if err != nil || len(conv.Messages) != 1 || !strings.Contains(conv.Messages[0].Content, "host-a") {
			t.Errorf("%s:%s read wrong conversation: err=%v msgs=%+v", ref.Provider, ref.ID, err, conv.Messages)
		}
	}
	if status, found, err := archive.Status(ctx, Ref{Provider: "codebuff", ID: native}); err != nil || !found || status.SessionID != localID {
		t.Errorf("codebuff:%s -> found=%v err=%v status=%+v, want %q", native, found, err, status, localID)
	}
	if status, found, err := archive.Status(ctx, Ref{Provider: "codex", ID: "host-a~" + native}); err != nil || found {
		t.Errorf("codex:host-a~%s resolved %+v (found=%v err=%v)", native, status, found, err)
	}
}

func TestHostQualifiedFreebuffRowAnswersBeyondTheCandidateRead(t *testing.T) {
	const native = "example-project:2026-07-15T20-01-32.065Z"
	remoteID := "host-a~freebuff:" + native
	archivePath := seedTestArchive(t, func(database *db.DB) {
		seedUserSession(t, database, remoteID, "example-project", string(parser.AgentFreebuff), "host-a",
			"the Freebuff session recorded on host-a")
		for index := range rawSuffixCandidateCap + 1 {
			id := fmt.Sprintf("flood-%d~freebuff:%s", index, native)
			dbtest.SeedSession(t, database, id, "example-project", func(s *db.Session) {
				s.Agent = string(parser.AgentFreebuff)
				s.Machine = fmt.Sprintf("flood-%d", index)
			})
		}
	})
	ctx := context.Background()
	archive := openTestArchive(t, archivePath, nil)

	if status, found, err := archive.Status(ctx, Ref{Provider: "codebuff", ID: "host-a~" + native}); found || !errors.Is(err, ErrTruncatedCandidates) {
		t.Fatalf("candidate read answered found=%v err=%v status=%+v, want ErrTruncatedCandidates", found, err, status)
	}
	status, found, err := archive.Status(ctx, Ref{Provider: "codebuff", ID: remoteID})
	if err != nil || !found || status.SessionID != remoteID {
		t.Errorf("spelled-out row resolved found=%v err=%v id=%q, want %q", found, err, status.SessionID, remoteID)
	}
}
