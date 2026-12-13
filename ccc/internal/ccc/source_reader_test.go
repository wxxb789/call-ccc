package ccc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func assertAmbiguousError(t *testing.T, err error, wantCount int) *AmbiguousError {
	t.Helper()
	var ambiguous *AmbiguousError
	if !errors.As(err, &ambiguous) {
		t.Fatalf("err = %v, want *AmbiguousError", err)
	}
	if errors.Is(err, ErrNotFound) {
		t.Errorf("ambiguous error also matches ErrNotFound: %v", err)
	}
	if len(ambiguous.Candidates) != wantCount {
		t.Fatalf("candidates = %v (len %d), want %d", ambiguous.Candidates, len(ambiguous.Candidates), wantCount)
	}
	return ambiguous
}

func TestHostQualifiedReferenceHasNoLocalSource(t *testing.T) {
	reader := NewSourceReader(fixtureConfig(t))
	ctx := context.Background()
	qualified := Ref{Provider: "codex", ID: "host-a~codex:" + codexFixtureRef.ID}
	if _, err := reader.Read(ctx, qualified); !errors.Is(err, ErrNoLocalSource) {
		t.Errorf("Read(%v) = %v, want %v", qualified, err, ErrNoLocalSource)
	}
	if _, found, err := reader.Resolve(ctx, qualified); found || !errors.Is(err, ErrNoLocalSource) {
		t.Errorf("Resolve(%v) found=%v err=%v", qualified, found, err)
	}
	if conv, err := reader.Read(ctx, codexFixtureRef); err != nil || conv.Source.SessionID == "" {
		t.Errorf("local read err=%v session=%q", err, conv.Source.SessionID)
	}
}

func TestRelativePathReferenceResolvesThroughTheProviderRoot(t *testing.T) {
	reader := NewSourceReader(fixtureConfig(t))
	ctx := context.Background()
	absolute := fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	relative := Ref{Provider: "claude", ID: filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")}

	byRel, err := reader.Read(ctx, relative)
	if err != nil {
		t.Fatalf("Read(%s): %v", relative.ID, err)
	}
	byAbs, err := reader.Read(ctx, Ref{Provider: "claude", ID: absolute})
	if err != nil {
		t.Fatalf("Read(%s): %v", absolute, err)
	}
	if byRel.Source.SessionID != byAbs.Source.SessionID || byRel.Source.SourcePath != absolute {
		t.Errorf("relative = (%q, %q), want (%q, %q)",
			byRel.Source.SessionID, byRel.Source.SourcePath, byAbs.Source.SessionID, absolute)
	}
	if conv, err := reader.Read(ctx, Ref{Provider: "claude", ID: filepath.Join("no-such-project", "session.jsonl")}); err == nil {
		t.Errorf("missing relative path read %+v", conv.Source)
	}
	if _, found, err := reader.Resolve(ctx, Ref{Provider: "claude", ID: "~/session.jsonl"}); err != nil || found {
		t.Errorf("home-prefixed ref found=%v err=%v", found, err)
	}
}

func TestRelativePathReferenceIsAmbiguousOnlyAcrossDistinctRoots(t *testing.T) {
	cfg := fixtureConfig(t)
	claudeRoot := filepath.Join(fixtureRoot(t), "claude")
	relativeName := filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	relative := Ref{Provider: "claude", ID: relativeName}

	second := t.TempDir()
	data, err := os.ReadFile(filepath.Join(claudeRoot, relativeName))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	mustWriteTestFile(t, filepath.Join(second, relativeName), data)

	ctx := context.Background()
	cfg.AgentDirs[parser.AgentClaude] = []string{claudeRoot, second}
	_, err = NewSourceReader(cfg).Read(ctx, relative)
	assertAmbiguousError(t, err, 2)

	cfg.AgentDirs[parser.AgentClaude] = []string{claudeRoot, claudeRoot}
	if _, err := NewSourceReader(cfg).Read(ctx, relative); err != nil {
		t.Errorf("duplicate root caused error: %v", err)
	}
}

func TestRelativePathReferenceIgnoresARootThatDoesNotHoldIt(t *testing.T) {
	cfg := fixtureConfig(t)
	claudeRoot := filepath.Join(fixtureRoot(t), "claude")
	relativeName := filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	cfg.AgentDirs[parser.AgentClaude] = []string{claudeRoot, t.TempDir()}

	conv, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "claude", ID: relativeName})
	if err != nil {
		t.Fatalf("Read(%s): %v", relativeName, err)
	}
	wantPath := filepath.Join(claudeRoot, relativeName)
	if conv.Source.SessionID != claudeFixtureRef.ID || conv.Source.SourcePath != wantPath {
		t.Errorf("source = (%q, %q), want (%q, %q)", conv.Source.SessionID, conv.Source.SourcePath, claudeFixtureRef.ID, wantPath)
	}
}

func TestChangedPathClassificationWithSeveralSourcesIsAmbiguous(t *testing.T) {
	candidates := make([]parser.SourceRef, 0, 2)
	for _, name := range []string{"one.jsonl", "two.jsonl"} {
		path := filepath.Join(t.TempDir(), name)
		mustWriteTestFile(t, path, []byte("{}\n"))
		candidates = append(candidates, parser.SourceRef{
			Provider: parser.AgentClaude, Key: path, DisplayPath: path, FingerprintKey: path,
		})
	}
	spelling := filepath.Join(t.TempDir(), "unrelated.jsonl")
	_, _, err := resolvePathReference(context.Background(), changedPathProvider{sources: candidates},
		[]string{spelling}, Ref{Provider: "claude", ID: spelling})
	assertAmbiguousError(t, err, len(candidates))
}

func TestChangedPathClassificationWithAVirtualIdentityIsKept(t *testing.T) {
	container := filepath.Join(t.TempDir(), "state.db")
	mustWriteTestFile(t, container, []byte("a store, not a session file\n"))
	virtual := container + "#0c8e5f21-3d6a-4b7c-9f10-2ab4cd6ef812"
	provider := changedPathProvider{sources: []parser.SourceRef{{
		Provider: parser.AgentHermes, Key: virtual, DisplayPath: virtual, FingerprintKey: virtual,
	}}}
	source, found, err := resolvePathReference(context.Background(), provider, []string{container},
		Ref{Provider: "hermes", ID: container})
	if err != nil || !found || source.FingerprintKey != virtual {
		t.Fatalf("resolved=(%q, found=%v, err=%v), want %q", source.FingerprintKey, found, err, virtual)
	}
}

func TestEmptyParseOutcomeIsExplained(t *testing.T) {
	if got := describeOutcome(parser.ParseOutcome{}); got != "the provider reported no result" {
		t.Errorf("empty outcome = %q", got)
	}
	explained := describeOutcome(parser.ParseOutcome{
		SkipReason:         parser.SkipNoSession,
		ExcludedSessionIDs: []string{"a", "b"},
		SourceErrors: []parser.SourceError{
			{DisplayPath: "one.jsonl", Err: errors.New("unreadable")},
			{SessionID: "two", Err: errors.New("truncated")},
		},
	})
	for _, want := range []string{
		"skipped: no session at this source",
		"source error on one.jsonl: unreadable",
		"source error on two: truncated",
		"2 excluded session(s)",
	} {
		if !strings.Contains(explained, want) {
			t.Errorf("explanation missing %q: %s", want, explained)
		}
	}
	for reason, want := range map[parser.SkipReason]string{
		parser.SkipNoSession:         "no session at this source",
		parser.SkipUnsupportedSource: "unsupported source",
		parser.SkipNonInteractive:    "non-interactive session",
		parser.SkipShadowedBySidecar: "shadowed by a sidecar source",
		parser.SkipReason(200):       "reason 200",
	} {
		if got := skipReasonText(reason); got != want {
			t.Errorf("skipReasonText(%d) = %q, want %q", reason, got, want)
		}
	}
}

func TestReadRejectsASingleResultThatIsNotTheReference(t *testing.T) {
	ctx := context.Background()
	cfg := fixtureConfig(t)
	reader, provider := readerOverFixedProvider(t, cfg, parser.AgentPiebald)
	provider.source = parser.SourceRef{
		Provider: parser.AgentPiebald, ConfiguredRoot: cfg.InstallationID, DisplayPath: "/sessions/app.db#42",
	}
	provider.outcome = parser.ParseOutcome{Results: []parser.ParseResultOutcome{
		{Result: parsedSessionFor(parser.AgentPiebald, "piebald:42", "42")},
	}}

	if _, err := reader.Read(ctx, Ref{Provider: "piebald", ID: "42-7"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing fork err = %v, want ErrNotFound", err)
	}
	if provider.request.Source.DisplayPath != "/sessions/app.db#42" {
		t.Errorf("parse request source = %+v", provider.request)
	}

	provider.outcome = parser.ParseOutcome{Results: []parser.ParseResultOutcome{
		{Result: parsedSessionFor(parser.AgentPiebald, "piebald:42", "42")},
		{Result: parsedSessionFor(parser.AgentPiebald, "piebald:42-7", "42-7")},
	}}
	conv, err := reader.Read(ctx, Ref{Provider: "piebald", ID: "42-7"})
	if err != nil || conv.Source.SessionID != "piebald:42-7" {
		t.Fatalf("existing fork conv=%q err=%v", conv.Source.SessionID, err)
	}
}

func TestReadAcceptsTheOnlyResultOfAPathReference(t *testing.T) {
	cfg := fixtureConfig(t)
	reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
	path := filepath.Join(cfg.AgentDirs[parser.AgentClaude][0], "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	provider.source = parser.SourceRef{
		Provider: parser.AgentClaude, ConfiguredRoot: cfg.AgentDirs[parser.AgentClaude][0],
		DisplayPath: path, FingerprintKey: path,
	}
	provider.outcome = parser.ParseOutcome{
		ResultSetComplete: true,
		Results: []parser.ParseResultOutcome{
			{Result: parsedSessionFor(parser.AgentClaude, "claude:"+claudeFixtureRef.ID, claudeFixtureRef.ID)},
		},
	}
	conv, err := reader.Read(context.Background(), Ref{Provider: "claude", ID: path})
	if err != nil || conv.Source.SessionID != "claude:"+claudeFixtureRef.ID {
		t.Fatalf("path read session=%q err=%v", conv.Source.SessionID, err)
	}
}

func TestReadReportsAForkedPathAsAmbiguous(t *testing.T) {
	cfg, path := forkedClaudeTranscript(t)
	reader := NewSourceReader(cfg)
	_, err := reader.Read(context.Background(), Ref{Provider: "claude", ID: path})
	ambiguous := assertAmbiguousError(t, err, 2)
	for _, want := range []string{"sess-orig", "sess-orig-fork-u1"} {
		if !slices.Contains(ambiguous.Candidates, want) {
			t.Errorf("candidates %v missing %q", ambiguous.Candidates, want)
		}
	}
	if _, err := reader.Read(context.Background(), Ref{Provider: "claude", ID: "sess-orig-fork-u1"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("fork id read err = %v, want ErrNotFound", err)
	}
}

func TestProvidersNamesStoredAgentLabels(t *testing.T) {
	providers := NewSourceReader(fixtureConfig(t)).Providers()
	for _, want := range []string{"codebuff", "claude", "codex", "freebuff"} {
		if !slices.Contains(providers, want) {
			t.Errorf("providers missing %q: %v", want, providers)
		}
	}
	if slices.Contains(providers, "no-such-agent") || slices.Contains(providers, "") {
		t.Errorf("providers contains unknown label: %v", providers)
	}
	for provider, want := range map[string]bool{
		"claude": true, "codebuff": true, "freebuff": true,
		"no-such-agent": false, "": false, "unknown": false,
	} {
		if got := KnownProvider(provider); got != want {
			t.Errorf("KnownProvider(%q) = %v, want %v", provider, got, want)
		}
	}
}

func TestReadRefusesAPathWhoseParseIsIncomplete(t *testing.T) {
	ctx := context.Background()
	reader, provider := readerOverFixedProvider(t, fixtureConfig(t), parser.AgentOpenClaw)
	const path = "/sessions/main/agent/openclaw-agent.sqlite"
	provider.source = parser.SourceRef{Provider: parser.AgentOpenClaw, DisplayPath: path, FingerprintKey: path}
	partial := parser.ParseOutcome{
		Results: []parser.ParseResultOutcome{
			{Result: parsedSessionFor(parser.AgentOpenClaw, "openclaw:main:good", "main:good")},
		},
		SourceErrors: []parser.SourceError{
			{SessionID: "openclaw:main:bad", Err: errors.New("openclaw SQLite: malformed member: wrong header")},
			{SessionID: "openclaw:main:bad-json", Err: errors.New("openclaw SQLite: malformed member: invalid JSON")},
		},
	}
	provider.outcome = partial

	_, err := reader.Read(ctx, Ref{Provider: "openclaw", ID: path})
	if !errors.Is(err, ErrPartialSource) || errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrPartialSource (not ErrNotFound)", err)
	}
	for _, want := range []string{
		"openclaw:main:good", "openclaw:main:bad", "openclaw:main:bad-json",
		"name one of those session ids instead of the path",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal missing %q: %v", want, err)
		}
	}

	provider.outcome = parser.ParseOutcome{SourceErrors: partial.SourceErrors}
	if _, err := reader.Read(ctx, Ref{Provider: "openclaw", ID: path}); !errors.Is(err, ErrProviderFailed) {
		t.Errorf("empty partial err = %v, want ErrProviderFailed", err)
	}
	provider.outcome = partial

	conv, err := reader.Read(ctx, Ref{Provider: "openclaw", ID: "openclaw:main:good"})
	if err != nil || conv.Source.SessionID != "openclaw:main:good" || len(conv.Messages) != 0 {
		t.Fatalf("by-id read session=%q msgs=%d err=%v", conv.Source.SessionID, len(conv.Messages), err)
	}
}

func TestReadRefusesAPartialTraeContainer(t *testing.T) {
	ctx := context.Background()
	const sessionID = "5c1d2f30-9b47-4a2c-8f0e-1d2b3c4a5e60"
	valid := traeSessionEntry(sessionID)

	root, dbPath := traeContainer(t, valid+","+traeMalformedEntry)
	cfg := fixtureConfigForAgent(t, parser.AgentTrae, root)
	_, err := NewSourceReader(cfg).Read(ctx, Ref{Provider: "trae", ID: dbPath})
	if !errors.Is(err, ErrPartialSource) || errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "trae:"+sessionID) {
		t.Fatalf("partial container err = %v", err)
	}

	conv, err := NewSourceReader(cfg).Read(ctx, Ref{Provider: "trae", ID: "trae:" + sessionID})
	if err != nil || conv.Source.SessionID != "trae:"+sessionID || len(conv.Messages) != 2 {
		t.Fatalf("by-id read session=%q msgs=%d err=%v", conv.Source.SessionID, len(conv.Messages), err)
	}

	cleanRoot, cleanPath := traeContainer(t, valid)
	byPath, err := NewSourceReader(fixtureConfigForAgent(t, parser.AgentTrae, cleanRoot)).Read(ctx, Ref{Provider: "trae", ID: cleanPath})
	if err != nil || byPath.Source.SessionID != "trae:"+sessionID {
		t.Fatalf("clean container session=%q err=%v", byPath.Source.SessionID, err)
	}
}

func TestReadReportsAnOpenClawContainersMembersInsteadOfPickingOne(t *testing.T) {
	ctx := context.Background()
	root, dbPath := openClawContainer(t, map[string][]string{
		"good": openClawContainerEvents("good"),
		"bad": {
			`{"type":"session","id":"wrong-header","timestamp":"2026-09-22T10:00:00Z"}`,
			`{"type":"message","message":{"role":"user","content":"bad"}}`,
		},
		"bad-json": {`{"type":"session"`},
	})
	reader := NewSourceReader(fixtureConfigForAgent(t, parser.AgentOpenClaw, root))

	_, err := reader.Read(ctx, Ref{Provider: "openclaw", ID: dbPath})
	ambiguous := assertAmbiguousError(t, err, 3)
	for _, want := range []string{"#main:good", "#main:bad", "#main:bad-json"} {
		if !slices.ContainsFunc(ambiguous.Candidates, func(c string) bool { return strings.HasSuffix(c, want) }) {
			t.Errorf("candidates %v missing suffix %q", ambiguous.Candidates, want)
		}
	}

	conv, err := reader.Read(ctx, Ref{Provider: "openclaw", ID: "openclaw:main:good"})
	if err != nil || conv.Source.SessionID != "openclaw:main:good" {
		t.Fatalf("by-id good session=%q err=%v", conv.Source.SessionID, err)
	}
	if _, err := reader.Read(ctx, Ref{Provider: "openclaw", ID: "openclaw:main:bad-json"}); err == nil || !strings.Contains(err.Error(), "malformed member") {
		t.Errorf("malformed member err = %v", err)
	}
}

func TestReadReportsAProviderFailureInsteadOfAbsence(t *testing.T) {
	reader, provider := readerOverFixedProvider(t, fixtureConfig(t), parser.AgentCursor)
	const sessionID = "3f9c8f3a-7b12-4e4a-8a19-2f0b6c5d7e01"
	provider.source = parser.SourceRef{
		Provider: parser.AgentCursor, DisplayPath: "/home/user/.cursor/projects/example/session.jsonl",
		FingerprintKey: "/home/user/.cursor/projects/example/session.jsonl",
	}
	provider.outcome = parser.ParseOutcome{
		ResultSetComplete: true,
		SourceErrors: []parser.SourceError{{
			SourceKey: "cursor-state-store", DisplayPath: "/home/user/.cursor/state.db",
			SessionID: sessionID, Err: errors.New("the store is locked by another reader"), Retryable: true,
		}},
	}

	_, err := reader.Read(context.Background(), Ref{Provider: "cursor", ID: sessionID})
	if !errors.Is(err, ErrProviderFailed) || errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrProviderFailed (not ErrNotFound)", err)
	}
	for _, want := range []string{"the store is locked by another reader", "/home/user/.cursor/state.db"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}

func TestReadAnswersACompleteEmptyParseByItsSkipReason(t *testing.T) {
	ctx := context.Background()
	cfg := fixtureConfig(t)
	reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
	provider.source = parser.SourceRef{
		Provider: parser.AgentClaude, ConfiguredRoot: cfg.AgentDirs[parser.AgentClaude][0],
		DisplayPath: filepath.Join(cfg.AgentDirs[parser.AgentClaude][0], claudeFixtureRef.ID+".jsonl"),
	}
	for _, tc := range []struct {
		name     string
		reason   parser.SkipReason
		excluded []string
		errors   []parser.SourceError
		want     error
		refusal  bool
	}{
		{"the provider skipped an unsupported source", parser.SkipUnsupportedSource, nil, nil, ErrNotFound, false},
		{"the parse found no session and named no skip", parser.SkipNone, nil, nil, ErrNotFound, false},
		{"the provider skipped a non-interactive session", parser.SkipNonInteractive, nil, nil, ErrNotFound, false},
		{"the provider skipped a session shadowed by its sidecar", parser.SkipShadowedBySidecar, nil, nil, ErrNotFound, false},
		{"the provider excluded the sessions it read", parser.SkipNoSession, []string{"a-usage-probe"}, nil, ErrNotFound, false},
		{"the outcome carries a source error", parser.SkipNoSession, nil, []parser.SourceError{{
			SourceKey: "claude-projects", DisplayPath: "/home/user/.claude/projects/example/session.jsonl",
			Err: errors.New("the project directory could not be listed"),
		}}, ErrProviderFailed, false},
		{"the source holds records that name no session", parser.SkipNoSession, nil, nil, ErrNotFound, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider.outcome = parser.ParseOutcome{
				ResultSetComplete: true, ExcludedSessionIDs: tc.excluded, SourceErrors: tc.errors, SkipReason: tc.reason,
			}
			_, err := reader.Read(ctx, claudeFixtureRef)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if got := errors.Is(err, ErrNoTransferableConversation); got != tc.refusal {
				t.Errorf("ErrNoTransferableConversation = %v, want %v (err=%v)", got, tc.refusal, err)
			}
		})
	}
}

func TestContinueFallsBackToTheArchiveWhenTheSourceHoldsNoConversation(t *testing.T) {
	cfg := fixtureConfig(t)
	sourcePath := fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	cfg = archiveFixtureCopy(t, cfg, sourcePath, filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))

	reader, provider := readerOverFixedProvider(t, cfg, parser.AgentClaude)
	provider.source = parser.SourceRef{
		Provider: parser.AgentClaude, ConfiguredRoot: cfg.AgentDirs[parser.AgentClaude][0],
		Key: sourcePath, DisplayPath: sourcePath, FingerprintKey: sourcePath,
	}
	provider.outcome = parser.ParseOutcome{ResultSetComplete: true, SkipReason: parser.SkipNoSession}

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: reader,
		ArchivePath: cfg.DBPath, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
	})
	if err != nil {
		t.Fatalf("Continue: %v", err)
	}
	if result.Conversion.ReadFrom != "archive" {
		t.Errorf("read_from = %q, want archive", result.Conversion.ReadFrom)
	}
	warnings := strings.Join(result.Warnings, " ")
	if !strings.Contains(warnings, "archive") || !strings.Contains(warnings, "no transferable conversation") {
		t.Errorf("warnings = %v", result.Warnings)
	}
}

func TestPickResultRequiresTheReferenceIdentity(t *testing.T) {
	outcome := func(complete bool, sessions ...parser.ParseResult) parser.ParseOutcome {
		results := make([]parser.ParseResultOutcome, len(sessions))
		for i, s := range sessions {
			results[i] = parser.ParseResultOutcome{Result: s}
		}
		return parser.ParseOutcome{ResultSetComplete: complete, Results: results}
	}
	base := parsedSessionFor(parser.AgentPiebald, "piebald:42", "42")
	fork := parsedSessionFor(parser.AgentPiebald, "piebald:42-7", "42-7")
	claudeOne := parsedSessionFor(parser.AgentClaude, "claude:"+claudeFixtureRef.ID, claudeFixtureRef.ID)
	pathRef := Ref{Provider: "claude", ID: "/tmp/sessions/" + claudeFixtureRef.ID + ".jsonl"}
	cases := []struct {
		name    string
		outcome parser.ParseOutcome
		ref     Ref
		found   bool
	}{
		{"single result, reference in its raw id", outcome(true, base), Ref{Provider: "piebald", ID: "42"}, true},
		{"single result, reference in the prefixed id", outcome(true, base), Ref{Provider: "piebald", ID: "piebald:42"}, true},
		{"single result, reference is another session", outcome(true, base), Ref{Provider: "piebald", ID: "42-7"}, false},
		{"several results, the reference is the second", outcome(true, base, fork), Ref{Provider: "piebald", ID: "42-7"}, true},
		{"several results, none is the reference", outcome(true, base, fork), Ref{Provider: "piebald", ID: "42-9"}, false},
		{"no results", parser.ParseOutcome{}, Ref{Provider: "piebald", ID: "42"}, false},
		{"path reference, one result, complete result set", outcome(true, claudeOne), pathRef, true},
		{"path reference, one result, incomplete result set", outcome(false, claudeOne), pathRef, false},
		{"path reference, several results (no single session to return)",
			outcome(true, parsedSessionFor(parser.AgentClaude, "claude:a", "a"), parsedSessionFor(parser.AgentClaude, "claude:b", "b")), pathRef, false},
		{"session reference, one result, incomplete result set (the identity is what a session reference asks for)",
			outcome(false, claudeOne, parsedSessionFor(parser.AgentClaude, "claude:other", "other")),
			Ref{Provider: "claude", ID: claudeFixtureRef.ID}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, found := pickResult(tc.outcome, tc.ref)
			if found != tc.found {
				t.Fatalf("found = %v, want %v", found, tc.found)
			}
			if found && result.Result.Session.ID == "" {
				t.Error("found result has empty ID")
			}
		})
	}
}

func TestReadUsesTheConfiguredSourceMachine(t *testing.T) {
	ctx := context.Background()
	claudeRoot := filepath.Join(fixtureRoot(t), "claude")
	for _, tc := range []struct {
		name     string
		machines map[parser.AgentType]map[string]string
		want     string
	}{
		{"labelled", map[parser.AgentType]map[string]string{parser.AgentClaude: {claudeRoot: "archivebox"}}, "archivebox"},
		{"this machine", map[parser.AgentType]map[string]string{parser.AgentClaude: {claudeRoot: "localbox"}}, "localbox"},
		{"unlabelled", nil, "localbox"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixtureConfig(t)
			cfg.InstallationID = "localbox"
			cfg.SourceMachines = tc.machines
			conv, err := NewSourceReader(cfg).Read(ctx, claudeFixtureRef)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if conv.Source.Machine != tc.want {
				t.Errorf("machine = %q, want %q", conv.Source.Machine, tc.want)
			}
		})
	}
}

func TestReadKeepsAForeignRootForeign(t *testing.T) {
	ctx := context.Background()
	root, id := antigravityBrainTranscript(t)
	for _, tc := range []struct {
		name       string
		machine    string
		wantRemote bool
	}{
		{"foreign root", "archivebox", true},
		{"local root", "localbox", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixtureConfigForAgent(t, parser.AgentAntigravity, root)
			cfg.InstallationID = "localbox"
			cfg.SourceMachines = map[parser.AgentType]map[string]string{parser.AgentAntigravity: {root: tc.machine}}
			reader := NewSourceReader(cfg)

			source, found, err := reader.Resolve(ctx, Ref{Provider: "antigravity", ID: id})
			if err != nil || !found {
				t.Fatalf("Resolve found=%v err=%v", found, err)
			}
			if gotRemote := source.CwdResolution.State == parser.SourceCwdRemote; gotRemote != tc.wantRemote {
				t.Errorf("cwd state = %v, want remote=%v", source.CwdResolution.State, tc.wantRemote)
			}
			conv, err := reader.Read(ctx, Ref{Provider: "antigravity", ID: id})
			if err != nil || conv.Source.Machine != tc.machine {
				t.Fatalf("Read machine=%q want=%q err=%v", conv.Source.Machine, tc.machine, err)
			}
		})
	}
}
