package ccc

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

var (
	claudeFixtureRef           = Ref{Provider: "claude", ID: "9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10"}
	claudeToolingFixtureRef    = Ref{Provider: "claude", ID: "b6d93f07-2f5c-4a11-8e0d-3c7a91d4b2ef"}
	claudeCompactionFixtureRef = Ref{Provider: "claude", ID: "d7c3a5f1-8e24-4b69-a0d5-6f1c2b3e4a58"}
	claudeReasoningFixtureRef  = Ref{Provider: "claude", ID: "3d7f2a91-5c4e-4b16-9f82-6a1d0e4c7b53"}
	codexFixtureRef            = Ref{Provider: "codex", ID: "0c8e5f21-3d6a-4b7c-9f10-2ab4cd6ef812"}
	codexCompactionFixtureRef  = Ref{Provider: "codex", ID: "7e4d0a92-3c58-4f17-9b64-1d2ea8c05b3f"}
	codexReasoningFixtureRef   = Ref{Provider: "codex", ID: "8a5c1e34-7b2d-4f90-a6c3-51e8d0b72f46"}
	codexPatchFixtureRef       = Ref{Provider: "codex", ID: "5b2d7c14-6e8a-4f31-b0c5-9d7e21a4c8fe"}
	piFixtureRef               = Ref{Provider: "pi", ID: "01a1c335-7098-71c2-a91b-b5295c0464f5"}
	piHistoryFixtureRef        = Ref{Provider: "pi", ID: "01a1c336-4b02-78d3-9e15-6c7a2f0b8d41"}
	piBranchSwitchFixtureRef   = Ref{Provider: "pi", ID: "01a1c337-6d1e-7f84-9b2c-4e5f6a7b8c90"}
	ompFixtureRef              = Ref{Provider: "omp", ID: "01a1c338-9e4f-7c21-8f3d-2b6a05e1d7a4"}
	dshFixtureRef              = Ref{Provider: "deepseek-harness", ID: "01a1c340-9b1e-7c42-8f6a-3d2e5c7b9a10"}
	dshV4FixtureRef            = Ref{Provider: "deepseek-harness", ID: "watch-id"}
	ompHistoryFixtureRef       = Ref{Provider: "omp", ID: "01a1c339-1d7a-7b02-9c44-5e8f2a3b6d10"}
	ompBranchFixtureRef        = Ref{Provider: "omp", ID: "01a1c33a-6b2e-7a91-8d17-4c0f93e5b28a"}
)

func mustTestdataDir(t *testing.T, sub string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("testdata", sub))
	if err != nil {
		t.Fatalf("resolving %s root: %v", sub, err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("%s root %s: %v", sub, root, err)
	}
	return root
}

func fixtureRoot(t *testing.T) string {
	t.Helper()
	return mustTestdataDir(t, "fixtures")
}

func fixturePath(t *testing.T, relative string) string {
	t.Helper()
	return filepath.Join(fixtureRoot(t), relative)
}

func growthRoot(t *testing.T) string {
	t.Helper()
	return mustTestdataDir(t, "growth")
}

func growthFragment(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(growthRoot(t), name))
	if err != nil {
		t.Fatalf("reading growth fragment %s: %v", name, err)
	}
	return data
}

func appendGrowth(t *testing.T, path, fragment string) int64 {
	t.Helper()
	data := growthFragment(t, fragment)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("opening %s: %v", path, err)
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		t.Fatalf("appending %s to %s: %v", fragment, path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Size()
}

func fixtureConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Default()
	if err != nil {
		t.Fatalf("building default config: %v", err)
	}
	root := fixtureRoot(t)
	dir := t.TempDir()
	cfg.DataDir = dir
	cfg.DBPath = filepath.Join(dir, "sessions.db")
	cfg.AgentDirs = map[parser.AgentType][]string{
		parser.AgentClaude:          {filepath.Join(root, "claude")},
		parser.AgentCodex:           {filepath.Join(root, "codex")},
		parser.AgentPi:              {filepath.Join(root, "pi")},
		parser.AgentOMP:             {filepath.Join(root, "omp")},
		parser.AgentDeepSeekHarness: {filepath.Join(root, "dsh")},
		parser.AgentVSCodeCopilot:   {filepath.Join(root, "vscode-copilot")},
		parser.AgentVSCopilot:       {filepath.Join(root, "visualstudio-copilot")},
		parser.AgentCopilot:         {filepath.Join(root, "copilot")},
	}
	cfg.DisabledAgents = nil
	return cfg
}

func fixtureConfigForAgent(t *testing.T, agent parser.AgentType, dirs ...string) config.Config {
	t.Helper()
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{agent: dirs}
	return cfg
}

func hashTree(t *testing.T, root string) map[string]string {
	t.Helper()
	hashes := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		sum := sha256.Sum256(data)
		relative, _ := filepath.Rel(root, path)
		hashes[relative] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("hashing %s: %v", root, err)
	}
	return hashes
}

func jsonString(t *testing.T, value string) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encoding %q as JSON: %v", value, err)
	}
	return string(encoded)
}

func mustWriteTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func createSQLiteFixture(t *testing.T, relPath string, initFn func(*sql.DB) error) (root, dbPath string) {
	t.Helper()
	root = t.TempDir()
	dbPath = filepath.Join(root, relPath)
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(dbPath), err)
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("open %s: %v", dbPath, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := initFn(db); err != nil {
		t.Fatalf("init %s: %v", dbPath, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close %s: %v", dbPath, err)
	}
	return root, dbPath
}

var (
	inventedFixtureRoots     = []string{"/home/user", "/tmp"}
	fixtureAbsolutePathShape = regexp.MustCompile(`(?:^|[\s"':=,(\[])(/[A-Za-z0-9._~-][^\s"']*)`)
	fixtureWindowsPathShape  = regexp.MustCompile(`(?:^|[\s"':=,(\[])([A-Za-z]:[\\/]|\\\\[^\s"'\\]+\\)`)
)

func inventedFixturePath(path string) bool {
	for _, root := range inventedFixtureRoots {
		if path == root || strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

// changedPathProvider answers FindSource/SourcesForChangedPath only; unimplemented methods panic.
type changedPathProvider struct {
	parser.Provider
	sources []parser.SourceRef
}

func (p changedPathProvider) FindSource(context.Context, parser.FindSourceRequest) (parser.SourceRef, bool, error) {
	return parser.SourceRef{}, false, nil
}

func (p changedPathProvider) SourcesForChangedPath(context.Context, parser.ChangedPathRequest) ([]parser.SourceRef, error) {
	return p.sources, nil
}

type fixedSourceProvider struct {
	parser.Provider
	source         parser.SourceRef
	outcome        parser.ParseOutcome
	config         parser.ProviderConfig
	request        parser.ParseRequest
	fingerprintErr error
	parseErr       error
	findErr        error
}

func (p *fixedSourceProvider) FindSource(context.Context, parser.FindSourceRequest) (parser.SourceRef, bool, error) {
	if p.findErr != nil {
		return parser.SourceRef{}, false, p.findErr
	}
	return p.source, true, nil
}

func (p *fixedSourceProvider) Fingerprint(context.Context, parser.SourceRef) (parser.SourceFingerprint, error) {
	if p.fingerprintErr != nil {
		return parser.SourceFingerprint{}, p.fingerprintErr
	}
	return parser.SourceFingerprint{Key: "fixed"}, nil
}

func (p *fixedSourceProvider) Parse(_ context.Context, req parser.ParseRequest) (parser.ParseOutcome, error) {
	p.request = req
	if p.parseErr != nil {
		return parser.ParseOutcome{}, p.parseErr
	}
	return p.outcome, nil
}

type fixedSourceFactory struct {
	def      parser.AgentDef
	provider *fixedSourceProvider
}

func (f fixedSourceFactory) Definition() parser.AgentDef       { return f.def }
func (f fixedSourceFactory) Capabilities() parser.Capabilities { return parser.Capabilities{} }
func (f fixedSourceFactory) NewProvider(cfg parser.ProviderConfig) parser.Provider {
	f.provider.config = cfg
	return f.provider
}

func readerOverFixedProvider(
	t *testing.T, cfg config.Config, agent parser.AgentType,
) (*SourceReader, *fixedSourceProvider) {
	t.Helper()
	def, ok := parser.AgentByType(agent)
	if !ok {
		t.Fatalf("unknown agent %q", agent)
	}
	provider := &fixedSourceProvider{}
	reader := &SourceReader{
		cfg:       cfg,
		factories: map[parser.AgentType]parser.ProviderFactory{agent: fixedSourceFactory{def: def, provider: provider}},
	}
	return reader, provider
}

func parsedSessionFor(agent parser.AgentType, id, rawID string) parser.ParseResult {
	return parser.ParseResult{Session: parser.ParsedSession{
		Agent:           agent,
		ID:              id,
		SourceSessionID: rawID,
		File:            parser.FileInfo{Path: "/tmp/" + rawID + ".jsonl"},
	}}
}

func forkedClaudeTranscript(t *testing.T) (config.Config, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "-workspace", "sess-orig.jsonl")
	entry := func(role, uuid, parent string, content any, second int) map[string]any {
		line := map[string]any{
			"type": role, "timestamp": fmt.Sprintf("2024-01-01T10:00:%02dZ", second),
			"sessionId": "sess-orig", "version": "3.5.0", "cwd": "/workspace",
			"gitBranch": "feat/forks", "uuid": uuid,
			"message": map[string]any{"content": content},
		}
		if parent != "" {
			line["parentUuid"] = parent
		}
		return line
	}
	say := func(text string) any { return []map[string]any{{"type": "text", "text": text}} }
	entries := []map[string]any{
		entry("user", "a", "", "start", 0),
		entry("assistant", "b", "a", say("ok"), 1),
		entry("user", "c", "b", "q1", 2),
		entry("assistant", "d", "c", say("a1"), 3),
		entry("user", "e", "d", "q2", 4),
		entry("assistant", "f", "e", say("a2"), 5),
		entry("user", "g", "f", "q3", 6),
		entry("assistant", "h", "g", say("a3"), 7),
		entry("user", "k", "h", "q4", 8),
		entry("assistant", "l", "k", say("a4"), 9),
		entry("user", "fork-u1", "b", "forked question", 10),
		entry("assistant", "fork-a1", "fork-u1", say("forked answer"), 11),
	}
	lines := make([]string, 0, len(entries))
	for _, line := range entries {
		encoded, err := json.Marshal(line)
		if err != nil {
			t.Fatalf("encoding line: %v", err)
		}
		lines = append(lines, string(encoded))
	}
	mustWriteTestFile(t, path, []byte(strings.Join(lines, "\n")+"\n"))
	return fixtureConfigForAgent(t, parser.AgentClaude, root), path
}

func openClawContainer(t *testing.T, sessions map[string][]string) (root, dbPath string) {
	t.Helper()
	return createSQLiteFixture(t, filepath.Join("main", "agent", "openclaw-agent.sqlite"), func(db *sql.DB) error {
		if _, err := db.Exec(`
			CREATE TABLE transcript_events (
				session_id TEXT NOT NULL,
				seq INTEGER NOT NULL,
				event_json TEXT NOT NULL,
				created_at INTEGER NOT NULL,
				PRIMARY KEY (session_id, seq)
			) STRICT
		`); err != nil {
			return err
		}
		for sessionID, events := range sessions {
			for seq, event := range events {
				if _, err := db.Exec(
					`INSERT INTO transcript_events(session_id, seq, event_json, created_at) VALUES (?, ?, ?, ?)`,
					sessionID, seq, event, 1_700_000_000_000+seq,
				); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func openClawContainerEvents(sessionID string) []string {
	return []string{
		`{"type":"session","version":3,"id":"` + sessionID + `","timestamp":"2026-09-22T10:00:00Z","cwd":"/workspace/example"}`,
		`{"type":"message","id":"m1","timestamp":"2026-09-22T10:00:01Z","message":{"role":"user","content":"hello from the container","timestamp":"2026-09-22T10:00:01Z"}}`,
	}
}

func traeContainer(t *testing.T, list string) (root, dbPath string) {
	t.Helper()
	return createSQLiteFixture(t, filepath.Join("workspaceStorage", "example-workspace", "state.vscdb"), func(db *sql.DB) error {
		if _, err := db.Exec(`CREATE TABLE ItemTable (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT INTO ItemTable(key, value) VALUES (?, ?)`,
			"memento/icube-ai-agent-storage", `{"list":[`+list+`]}`)
		return err
	})
}

func freebuffSession(t *testing.T) (root, chatPath, project, timestamp string) {
	t.Helper()
	project, timestamp = "example-project", "2026-07-15T20-01-32.065Z"
	root = t.TempDir()
	directory := filepath.Join(root, project, "chats", timestamp)
	transcript := `[
		{"id": "user-1", "variant": "user", "content": "Where is the retry cap configured?",
		 "timestamp": "2026-07-15T20:01:33Z"},
		{"id": "ai-1", "variant": "ai", "content": "", "timestamp": "2026-07-15T20:01:34Z",
		 "blocks": [{"type": "text", "textType": "text",
		             "content": "It is set in internal/retry/config.go."}]}
	]`
	runState := `{"sessionState": {"mainAgentState": {"agentType": "base2-free-minimax-m3"},` +
		` "fileContext": {"cwd": "/workspace/example"}}}`
	chatPath = filepath.Join(directory, "chat-messages.json")
	mustWriteTestFile(t, chatPath, []byte(transcript))
	mustWriteTestFile(t, filepath.Join(directory, "run-state.json"), []byte(runState))
	return root, chatPath, project, timestamp
}

func traeSessionEntry(sessionID string) string {
	return `{"sessionId":"` + sessionID + `","createdAt":"2026-09-22T10:00:00Z",` +
		`"updatedAt":"2026-09-22T10:05:00Z","model":"trae-model","messages":[` +
		`{"role":"user","content":"Where is the retry cap configured?",` +
		`"timestamp":"2026-09-22T10:00:01Z","turnIndex":0},` +
		`{"role":"assistant","content":"It is set in internal/retry/config.go.",` +
		`"timestamp":"2026-09-22T10:00:02Z","turnIndex":1}]}`
}

const traeMalformedEntry = `{"createdAt":"2026-09-22T11:00:00Z"}`

func antigravityBrainTranscript(t *testing.T) (string, string) {
	t.Helper()
	const id = "5c1d2f30-9b47-4a2c-8f0e-1d2b3c4a5e60"
	root := t.TempDir()
	path := filepath.Join(root, "brain", id, ".system_generated", "logs", "transcript.jsonl")
	lines := []string{
		`{"created_at":"2026-05-04T09:15:00Z","content":"Where is the retry cap configured?",` +
			`"source":"USER_EXPLICIT","status":"DONE","step_index":0,"type":"USER_INPUT"}`,
		`{"created_at":"2026-05-04T09:15:05Z","content":"It is set in internal/retry/config.go.",` +
			`"source":"MODEL","status":"DONE","step_index":1,"type":"PLANNER_RESPONSE"}`,
	}
	mustWriteTestFile(t, path, []byte(strings.Join(lines, "\n")+"\n"))
	return root, id
}

func grokSummarySession(t *testing.T) (config.Config, string, Ref) {
	t.Helper()
	const id = "3f5c8a21-7d94-4b6e-8a30-5c1e2f4b6d78"
	root := t.TempDir()
	path := filepath.Join(root, "grok", "-work-project", id, "summary.json")
	summary := `{"summary":"Pin the retry cap","firstPrompt":"Where is the retry cap configured?",` +
		`"modelId":"grok-code-fast","createdAt":"2026-09-01T10:00:00Z",` +
		`"updatedAt":"2026-09-01T10:05:00Z","lastActiveAt":"2026-09-01T10:06:00Z",` +
		`"numMessages":6,"worktreeLabel":"example-api","gitRootDir":"/work/project"}`
	mustWriteTestFile(t, path, []byte(summary+"\n"))
	return fixtureConfigForAgent(t, parser.AgentGrok, filepath.Join(root, "grok")), path, Ref{Provider: "grok", ID: id}
}
