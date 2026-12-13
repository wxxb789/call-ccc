package ccc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/db"
	"go.kenn.io/agentsview/internal/dbtest"
	"go.kenn.io/agentsview/internal/parser"
	"go.kenn.io/agentsview/internal/testjsonl"
)

const (
	codexStaleCallID  = "call_01Stale00000000000000000001"
	claudeEditCallID  = "toolu_01Edit0000000000000000001"
	codexForkID       = "7a1f0c34-5b2e-4d61-8f47-9c0a1e2b3d45"
	codexForkParentID = "2d9b7e10-4c65-4a83-9a12-6f5e0d3c8b47"
)

func claudeFixtureFile(t *testing.T) string {
	t.Helper()
	return fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
}

func ingestFiles(t *testing.T, cfg config.Config, paths ...string) (*Ingestor, string) {
	t.Helper()
	archivePath := filepath.Join(t.TempDir(), "ccc", "sessions.db")
	ingestor, err := NewIngestor(cfg, archivePath)
	if err != nil {
		t.Fatalf("building the ingestor: %v", err)
	}
	if err := ingestor.IngestPaths(t.Context(), paths...); err != nil {
		t.Fatalf("ingesting %v: %v", paths, err)
	}
	return ingestor, archivePath
}

func ingestFile(t *testing.T, cfg config.Config, source string) (*Ingestor, string) {
	t.Helper()
	return ingestFiles(t, cfg, source)
}

func openTestArchive(t *testing.T, archivePath string, agentDirs map[parser.AgentType][]string) *Archive {
	t.Helper()
	var (
		archive *Archive
		err     error
	)
	if agentDirs != nil {
		archive, err = openArchive(t.Context(), archivePath, agentDirs)
	} else {
		archive, err = OpenArchive(t.Context(), archivePath)
	}
	if err != nil {
		t.Fatalf("opening the archive: %v", err)
	}
	t.Cleanup(func() { _ = archive.Close() })
	return archive
}

func seedTestArchive(t *testing.T, seedFn func(database *db.DB)) string {
	t.Helper()
	dir := dbtest.MkdirTempWithCleanup(t)
	archivePath := filepath.Join(dir, "sessions.db")
	database := dbtest.OpenTestDBAt(t, archivePath)
	seedFn(database)
	if err := database.Close(); err != nil {
		t.Fatalf("closing the seeded archive: %v", err)
	}
	return archivePath
}

func seedUserSession(t *testing.T, database *db.DB, id, project, agent, machine, content string, mut ...func(*db.Session)) {
	t.Helper()
	dbtest.SeedSessionWithMessages(t, database, id, project,
		[]db.Message{dbtest.UserMsg(id, 0, content)},
		func(session *db.Session) {
			session.Agent = agent
			if machine != "" {
				session.Machine = machine
			}
			for _, fn := range mut {
				fn(session)
			}
		})
}

func inspectForTest(t *testing.T, opts InspectOptions) Inspection {
	t.Helper()
	if opts.Reader == nil && len(opts.Config.AgentDirs) > 0 {
		opts.Reader = NewSourceReader(opts.Config)
	}
	inspection, err := Inspect(t.Context(), opts)
	if err != nil {
		t.Fatalf("inspecting %s:%s: %v", opts.Ref.Provider, opts.Ref.ID, err)
	}
	return inspection
}

func writeTempTranscript(t *testing.T, agent parser.AgentType, dirName, relative string, lines []string) (config.Config, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, dirName, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("preparing the provider root: %v", err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{agent: {filepath.Join(root, dirName)}}
	return cfg, path
}

func reconcileVanishedSource(t *testing.T, ingestor *Ingestor, path string) {
	t.Helper()
	if err := ingestor.IngestPaths(t.Context(), path); err != nil {
		t.Fatalf("reconciling the vanished source %s: %v", path, err)
	}
}

func requireSourceMissing(t *testing.T, archivePath, id string) {
	t.Helper()
	database, err := db.Open(t.Context(), archivePath)
	if err != nil {
		t.Fatalf("opening the archive to read the row: %v", err)
	}
	defer database.Close()
	var missing, filePath string
	if err := database.Reader().QueryRowContext(t.Context(),
		"SELECT COALESCE(source_missing_at, ''), COALESCE(file_path, '') FROM sessions WHERE id = ?", id).
		Scan(&missing, &filePath); err != nil {
		t.Fatalf("reading the row's source-missing mark: %v", err)
	}
	if missing == "" {
		t.Fatalf("the reconciliation did not mark %s source-missing", id)
	}
	if filePath == "" {
		t.Fatalf("the reconciled row for %s no longer records a source path", id)
	}
}

func markSeededSourceMissing(t *testing.T, database *db.DB, agent, id, filePath string) {
	t.Helper()
	ctx := context.Background()
	if err := database.BaselineActiveSessionSourcePaths(ctx, "local",
		[]db.SessionSourcePath{{Agent: agent, FilePath: filePath}}); err != nil {
		t.Fatalf("baselining source ownership: %v", err)
	}
	changed, err := database.MarkSessionSourceMissing(ctx, "local", agent, id, filePath)
	if err != nil || !changed {
		t.Fatalf("marking source missing for %s: changed=%v err=%v", id, changed, err)
	}
}

func twoRootClaudeFixture(t *testing.T) (cfg config.Config, rootA, rootB, relative, source string) {
	t.Helper()
	cfg = fixtureConfig(t)
	rootA = filepath.Join(t.TempDir(), "claude")
	rootB = filepath.Join(t.TempDir(), "claude")
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentClaude: {rootA, rootB}}
	relative = filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	source = filepath.Join(rootB, relative)
	data, err := os.ReadFile(fixturePath(t, filepath.Join("claude", relative)))
	if err != nil {
		t.Fatalf("reading the committed fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatalf("preparing the second provider root: %v", err)
	}
	if err := os.WriteFile(source, data, 0o600); err != nil {
		t.Fatalf("writing the transcript copy: %v", err)
	}
	return cfg, rootA, rootB, relative, source
}

type claudeTranscriptShape struct {
	resultOutput   string
	resultIsError  bool
	blankDialogue  bool
	compactSummary string
}

func writeClaudeTranscript(t *testing.T, shape claudeTranscriptShape) (config.Config, string) {
	t.Helper()
	const toolUseID = "toolu_01Folded0000000000000001"
	result := `{"content":` + jsonString(t, shape.resultOutput)
	if shape.resultIsError {
		result += `,"is_error":true`
	}
	result += `,"tool_use_id":"` + toolUseID + `","type":"tool_result"}`
	if shape.blankDialogue {
		result = `{"text":"\n","type":"text"},` + result
	}
	lines := []string{
		`{"cwd":"/home/user/code/example-api","message":{"content":"Check the retry policy."},` +
			`"sessionId":"` + claudeFixtureRef.ID + `","timestamp":"2026-05-04T09:15:00.000Z",` +
			`"type":"user","version":"1.0.30"}`,
		`{"message":{"content":[{"id":"` + toolUseID + `","input":{"command":"make check"},` +
			`"name":"Bash","type":"tool_use"}],"model":"claude-sonnet-4-5"},` +
			`"timestamp":"2026-05-04T09:15:04.000Z","type":"assistant","version":"1.0.30"}`,
		`{"message":{"content":[` + result + `]},"timestamp":"2026-05-04T09:15:06.000Z","type":"user"}`,
	}
	if shape.compactSummary != "" {
		lines = append(lines, `{"isCompactSummary":true,"message":{"content":[{"text":`+
			jsonString(t, shape.compactSummary)+`,"type":"text"}]},`+
			`"timestamp":"2026-05-04T09:15:08.000Z","type":"assistant"}`)
	}
	relative := filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	return writeTempTranscript(t, parser.AgentClaude, "claude", relative, lines)
}

func claudeBashTranscript(t *testing.T, output string, isError bool) (config.Config, string) {
	t.Helper()
	return writeClaudeTranscript(t, claudeTranscriptShape{resultOutput: output, resultIsError: isError})
}

func claudeEditTranscript(t *testing.T, newString string) (config.Config, string) {
	t.Helper()
	input := `{"file_path":"/work/project/retry.go","old_string":"cap = 3","new_string":` +
		jsonString(t, newString) + `}`
	lines := []string{
		`{"cwd":"/work/project","message":{"content":"Pin the retry cap."},` +
			`"sessionId":"` + claudeFixtureRef.ID + `","timestamp":"2026-09-01T10:00:00.000Z",` +
			`"type":"user","version":"1.0.30"}`,
		`{"message":{"content":[{"id":"` + claudeEditCallID + `","input":` + input + `,` +
			`"name":"Edit","type":"tool_use"}],"model":"claude-sonnet-4-5"},` +
			`"timestamp":"2026-09-01T10:00:04.000Z","type":"assistant","version":"1.0.30"}`,
	}
	return writeTempTranscript(t, parser.AgentClaude, "claude",
		filepath.Join("-work-project", claudeFixtureRef.ID+".jsonl"), lines)
}

func codexTranscript(t *testing.T, includeOutput bool) (config.Config, string) {
	t.Helper()
	lines := []string{
		`{"payload":{"cwd":"/home/user/code/example-api","id":"` + codexFixtureRef.ID +
			`","originator":"codex_cli_rs"},"timestamp":"2026-05-04T09:15:00.000Z",` +
			`"type":"session_meta"}`,
		`{"payload":{"content":[{"text":"Where is the retry cap configured?","type":"input_text"}],` +
			`"role":"user"},"timestamp":"2026-05-04T09:15:02.000Z","type":"response_item"}`,
		`{"payload":{"arguments":{"command":"grep -rn maxBackoffSeconds internal/retry"},` +
			`"call_id":"` + codexStaleCallID + `","name":"shell","type":"function_call"},` +
			`"timestamp":"2026-05-04T09:15:05.000Z","type":"response_item"}`,
	}
	if includeOutput {
		lines = append(lines, `{"payload":{"call_id":"`+codexStaleCallID+
			`","output":"internal/retry/config.go:41: maxBackoffSeconds = 30",`+
			`"type":"function_call_output"},"timestamp":"2026-05-04T09:15:06.000Z",`+
			`"type":"response_item"}`)
	}
	lines = append(lines, `{"payload":{"content":[{"text":"It is set in internal/retry/config.go.",`+
		`"type":"output_text"}],"role":"assistant"},"timestamp":"2026-05-04T09:15:07.000Z",`+
		`"type":"response_item"}`)
	relative := filepath.Join("2026", "05", "04", "rollout-2026-05-04T09-15-00-"+codexFixtureRef.ID+".jsonl")
	return writeTempTranscript(t, parser.AgentCodex, "codex", relative, lines)
}

func claudeTranscript(t *testing.T, includeResult bool) (config.Config, string) {
	t.Helper()
	const toolUseID = "toolu_01Stale0000000000000001"
	lines := []string{
		`{"cwd":"/home/user/code/example-api","message":{"content":"Summarize the retry policy."},` +
			`"sessionId":"` + claudeFixtureRef.ID + `","timestamp":"2026-05-04T09:15:00.000Z",` +
			`"type":"user","version":"1.0.30"}`,
		`{"message":{"content":[{"id":"` + toolUseID + `","input":{"file_path":` +
			`"/home/user/code/example-api/internal/retry/policy.go"},"name":"Read","type":"tool_use"}],` +
			`"model":"claude-sonnet-4-5"},"timestamp":"2026-05-04T09:15:04.000Z",` +
			`"type":"assistant","version":"1.0.30"}`,
	}
	if includeResult {
		lines = append(lines, `{"message":{"content":[{"content":"package retry\n","tool_use_id":"`+
			toolUseID+`","type":"tool_result"}]},"timestamp":"2026-05-04T09:15:06.000Z","type":"user"}`)
	}
	relative := filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl")
	return writeTempTranscript(t, parser.AgentClaude, "claude", relative, lines)
}

func codexForkRollouts(t *testing.T, parentHead bool) (config.Config, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "codex", "2026", "09", "01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("preparing the provider root: %v", err)
	}
	write := func(key string, lines ...string) {
		t.Helper()
		path := filepath.Join(dir, "rollout-2026-09-01T10-00-00-"+key+".jsonl")
		if err := os.WriteFile(path, []byte(testjsonl.JoinJSONL(lines...)), 0o600); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}
	write(codexForkParentID+"_3f7c9d21-0a4b-4e58-9c36-1d2e4f506172",
		testjsonl.CodexSessionMetaWithFieldsJSON(codexForkParentID, "/work/project", "codex_cli_rs",
			"2026-09-01T11:00:00Z", map[string]any{
				"history_mode": "paginated",
				"history_base": map[string]any{
					"thread_id":             codexForkParentID,
					"end_ordinal_exclusive": 3,
				},
			}),
		testjsonl.CodexTurnContextWithIDJSON("gpt-5", "page-turn", "2026-09-01T10:00:00Z"),
	)
	if parentHead {
		write(codexForkParentID,
			testjsonl.CodexSessionMetaWithFieldsJSON(codexForkParentID, "/work/project", "codex_cli_rs",
				"2026-09-01T11:00:00Z", map[string]any{"history_mode": "paginated"}),
			testjsonl.CodexTurnContextWithIDJSON("gpt-5", "head-turn", "2026-09-01T10:00:00Z"),
		)
	}
	write(codexForkID,
		testjsonl.CodexForkedSessionMetaJSON(codexForkID, codexForkParentID, "/work/project", "user",
			"2026-09-01T10:00:00Z"),
		testjsonl.CodexTurnContextWithIDJSON("gpt-5", "head-turn", "2026-09-01T10:00:00Z"),
		testjsonl.CodexMsgJSON("user", "copied head question", "2026-09-01T10:00:00Z"),
		testjsonl.CodexTurnContextWithIDJSON("gpt-5", "page-turn", "2026-09-01T10:00:00Z"),
		testjsonl.CodexMsgJSON("user", "copied page question", "2026-09-01T10:00:00Z"),
		testjsonl.CodexTurnContextWithIDJSON("gpt-5", "child-turn", "2026-09-01T10:10:00Z"),
		testjsonl.CodexMsgJSON("user", "child question", "2026-09-01T10:10:00Z"),
	)
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentCodex: {filepath.Join(root, "codex")}}
	return cfg, filepath.Join(dir, "rollout-2026-09-01T10-00-00-"+codexForkID+".jsonl")
}

func toolFreeFixture(t *testing.T) (string, config.Config) {
	t.Helper()
	raw, err := os.ReadFile(claudeFixtureFile(t))
	if err != nil {
		t.Fatalf("reading the fixture: %v", err)
	}
	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.Contains(line, `"tool_use"`) || strings.Contains(line, `"tool_result"`) {
			continue
		}
		kept = append(kept, line)
	}
	cfg, source := writeTempTranscript(t, parser.AgentClaude, "claude",
		filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"), kept)
	return source, cfg
}

func inputsMatch(first, second Conversation) bool {
	if len(first.Messages) != len(second.Messages) {
		return false
	}
	for i := range first.Messages {
		firstCalls, secondCalls := first.Messages[i].ToolCalls, second.Messages[i].ToolCalls
		if len(firstCalls) != len(secondCalls) {
			return false
		}
		for j := range firstCalls {
			if firstCalls[j].InputJSON != secondCalls[j].InputJSON {
				return false
			}
		}
	}
	return true
}
