package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

const (
	stubCodexEnv          = "CCC_TEST_STUB_CODEX"
	stubMarkerEnv         = "CCC_TEST_STUB_MARKER"
	stubLoadModeEnv       = "CCC_TEST_STUB_LOAD"
	stubLoadSelfMode      = "self"
	stubLoadOtherMode     = "other"
	stubLoadOtherPathMode = "other-path"
	stubProviderEnv       = "CCC_TEST_STUB_PROVIDER"
	stubConfigProviderEnv = "CCC_TEST_STUB_CONFIG_PROVIDER"
	stubTurnModeEnv       = "CCC_TEST_STUB_TURN"
	stubTurnGrowMode      = "grow"
	stubTurnSilentMode    = "silent"
	stubTurnFailMode      = "fail"
	stubTurnFailCode      = 7
	missingTargetBinary   = "ccc-no-such-target-harness"

	agentsMDPrompt                        = "# AGENTS.md\nThe retry policy lives in internal/retry/policy.go."
	envelopeAndPrompt                     = "<INSTRUCTIONS>quoted rules</INSTRUCTIONS>\nReview the changes"
	vscodeCopilotSessionID                = "aa11bb22-cc33-4dd4-ee55-ff6677889900"
	visualStudioCopilotSessionID          = "7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35"
	visualStudioCopilotUsageOnlySessionID = "2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43"
)

func TestMain(m *testing.M) {
	if os.Getenv(stubCodexEnv) != "" {
		os.Exit(stubCodex(os.Args[1:]))
	}
	if os.Getenv(openCodeStubEnv) != "" {
		os.Exit(stubOpenCode(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fixtureRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "internal", "ccc", "testdata", "fixtures"))
	if err != nil {
		t.Fatalf("resolving fixture root: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("fixture root %s: %v", root, err)
	}
	return root
}

type claudeFixtureFile struct {
	sessionID string
	path      string
}

func claudeFixtures(t *testing.T) map[string]claudeFixtureFile {
	t.Helper()
	root := filepath.Join(fixtureRoot(t), "claude")
	projects, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("reading Claude fixture root: %v", err)
	}
	fixtures := map[string]claudeFixtureFile{}
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, project.Name()))
		if err != nil {
			t.Fatalf("reading %s: %v", project.Name(), err)
		}
		for _, file := range files {
			if file.IsDir() || !strings.HasSuffix(file.Name(), ".jsonl") {
				continue
			}
			fixtures[project.Name()] = claudeFixtureFile{
				sessionID: strings.TrimSuffix(file.Name(), ".jsonl"),
				path:      filepath.Join(root, project.Name(), file.Name()),
			}
		}
	}
	if len(fixtures) == 0 {
		t.Fatalf("no Claude fixture below %s", root)
	}
	return fixtures
}

func claudeFixture(t *testing.T) (sessionID, path string) {
	t.Helper()
	fixture, ok := claudeFixtures(t)["-home-user-code-example-api"]
	if !ok {
		t.Fatalf("example-api Claude fixture missing")
	}
	return fixture.sessionID, fixture.path
}

func isolatedEnvironment(t *testing.T) (dataDir string) {
	t.Helper()
	root := fixtureRoot(t)
	home := t.TempDir()
	dataDir = filepath.Join(home, "agentsview")
	t.Setenv("HOME", home)
	t.Setenv("AGENTSVIEW_DATA_DIR", dataDir)
	t.Setenv("CLAUDE_PROJECTS_DIR", filepath.Join(root, "claude"))
	t.Setenv("CODEX_SESSIONS_DIR", filepath.Join(root, "codex"))
	t.Setenv("PI_DIR", filepath.Join(root, "pi"))
	t.Setenv("OMP_DIR", filepath.Join(root, "omp"))
	t.Setenv("VSCODE_COPILOT_DIR", filepath.Join(root, "vscode-copilot"))
	t.Setenv("VISUALSTUDIO_COPILOT_DIR", filepath.Join(root, "visualstudio-copilot"))
	t.Setenv("COPILOT_DIR", filepath.Join(root, "copilot"))
	return dataDir
}

func continueEnvironment(t *testing.T) (dataDir, targetHome string) {
	t.Helper()
	dataDir = isolatedEnvironment(t)
	targetHome = t.TempDir()
	t.Setenv("CODEX_HOME", targetHome)
	return dataDir, targetHome
}

func shellUnsafeHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "codex home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatalf("creating target home: %v", err)
	}
	t.Setenv("CODEX_HOME", home)
	return home
}

func continueArgs(sessionID string, extra ...string) []string {
	return append([]string{"continue", "claude:" + sessionID, "--to", "codex", "--target-binary", missingTargetBinary}, extra...)
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	return run(args, &stdout, &stderr), stdout.String(), stderr.String()
}

func ingestClaudeFixtureToDataDir(t *testing.T, dataDir string) (sessionID, fixture string) {
	t.Helper()
	cfg, err := config.LoadReadOnly()
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}
	cfg.DataDir = dataDir
	cfg.DBPath = filepath.Join(dataDir, "sessions.db")
	ingestor, err := ccc.NewIngestor(cfg, cfg.DBPath)
	if err != nil {
		t.Fatalf("building ingestor: %v", err)
	}
	sessionID, fixture = claudeFixture(t)
	if err := ingestor.IngestPaths(context.Background(), fixture); err != nil {
		t.Fatalf("ingesting fixture: %v", err)
	}
	return sessionID, fixture
}

func stubTargetBinary(t *testing.T) string {
	t.Helper()
	t.Setenv(stubCodexEnv, "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolving test binary: %v", err)
	}
	return executable
}

func stubCodex(args []string) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "--version":
		fmt.Println("codex-cli 0.0.0-stub")
		return 0
	case "app-server":
		if marker := os.Getenv(stubMarkerEnv); marker != "" {
			if err := os.WriteFile(marker, []byte("started\n"), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, "the stub harness could not write its marker:", err)
				return 1
			}
		}
		return serveStubAppServer()
	case "exec":
		return stubTurn(args[1:])
	default:
		fmt.Fprintln(os.Stderr, "the stub harness does not implement "+args[0])
		return 2
	}
}

func serveStubAppServer() int {
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for {
		var message struct {
			ID     *int           `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := decoder.Decode(&message); err != nil {
			return 0
		}
		if message.ID == nil {
			continue
		}
		answer := map[string]any{"jsonrpc": "2.0", "id": *message.ID}
		if result, ok := stubAnswer(message.Method, message.Params); ok {
			answer["result"] = result
		} else {
			answer["error"] = map[string]any{"code": -32601, "message": "the stub harness refuses " + message.Method}
		}
		if err := encoder.Encode(answer); err != nil {
			return 1
		}
	}
}

func stubAnswer(method string, params map[string]any) (map[string]any, bool) {
	switch method {
	case "initialize":
		return map[string]any{}, true
	case "thread/resume":
		mode := os.Getenv(stubLoadModeEnv)
		if mode == "" {
			return nil, false
		}
		id, _ := params["threadId"].(string)
		path, ok := stubSessionPath(id)
		if !ok {
			return nil, false
		}
		if mode == stubLoadOtherMode {
			id = "00000000-0000-7000-8000-000000000000"
		}
		if mode == stubLoadOtherPathMode {
			path += ".other"
		}
		return map[string]any{"thread": map[string]any{
			"id": id, "sessionId": id, "path": path, "historyMode": "legacy",
		}}, true
	case "thread/start":
		if provider := os.Getenv(stubProviderEnv); provider != "" {
			return map[string]any{"thread": map[string]any{"modelProvider": provider, "model": "a-stub-model"}}, true
		}
	case "config/read":
		if provider := os.Getenv(stubConfigProviderEnv); provider != "" {
			return map[string]any{"config": map[string]any{"model_provider": provider, "model": "a-stub-model"}}, true
		}
	}
	return nil, false
}

func stubTurn(args []string) int {
	if len(args) < 2 || args[0] != "resume" {
		fmt.Fprintln(os.Stderr, "the stub harness does not implement exec "+strings.Join(args, " "))
		return 2
	}
	id := args[1]
	switch os.Getenv(stubTurnModeEnv) {
	case stubTurnGrowMode:
		path, ok := stubSessionPath(id)
		if !ok {
			fmt.Fprintln(os.Stderr, "the stub harness found no installed session for "+id)
			return 1
		}
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "the stub harness could not open the installed session:", err)
			return 1
		}
		defer file.Close()
		record := `{"timestamp":"2026-05-04T10:00:00Z","type":"event_msg","payload":{"type":"agent_message","message":"a stub turn"}}` + "\n"
		if _, err := file.WriteString(record); err != nil {
			fmt.Fprintln(os.Stderr, "the stub harness could not append the turn:", err)
			return 1
		}
		fmt.Println("the stub harness answered from the installed session")
		return 0
	case stubTurnSilentMode:
		fmt.Println("the stub harness answered without appending to the installed session")
		return 0
	case stubTurnFailMode:
		fmt.Fprintln(os.Stderr, "the stub harness could not continue the session")
		return stubTurnFailCode
	default:
		fmt.Fprintln(os.Stderr, "the stub harness does not implement exec resume")
		return 2
	}
}

func stubSessionPath(id string) (string, bool) {
	home := os.Getenv("CODEX_HOME")
	if strings.TrimSpace(home) == "" {
		return "", false
	}
	matches, err := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+id+".jsonl"))
	if err != nil || len(matches) != 1 {
		return "", false
	}
	return matches[0], true
}

type reportedContinueDocument struct {
	UpstreamRevision string `json:"upstream_revision"`
	Target           string `json:"target"`
	Source           struct {
		Counts struct {
			Messages int `json:"messages"`
		} `json:"counts"`
		Boundary struct {
			State                     string `json:"state"`
			Detail                    string `json:"detail"`
			Path                      string `json:"path"`
			Bytes                     int64  `json:"bytes"`
			SHA256                    string `json:"sha256"`
			ReadBytes                 int64  `json:"read_bytes"`
			ReadCoverage              string `json:"read_coverage"`
			ReadCoverageDetail        string `json:"read_coverage_detail"`
			RecordOffsets             string `json:"record_offsets"`
			RecordOffsetsDetail       string `json:"record_offsets_detail"`
			TerminatedRecordsEndBytes int64  `json:"terminated_records_end_bytes"`
			UnterminatedTailBytes     int64  `json:"unterminated_tail_bytes"`
		} `json:"boundary"`
	} `json:"source"`
	Conversion struct {
		State    string `json:"state"`
		Format   string `json:"format"`
		ReadFrom string `json:"read_from"`
		DryRun   bool   `json:"dry_run"`
		Carried  struct {
			Messages             int `json:"messages"`
			ToolCalls            int `json:"tool_calls"`
			ToolResults          int `json:"tool_results"`
			CompactionBoundaries int `json:"compaction_boundaries"`
		} `json:"carried"`
		Losses []struct {
			Category    string `json:"category"`
			Disposition string `json:"disposition"`
			Count       int    `json:"count"`
			Detail      string `json:"detail"`
		} `json:"losses"`
	} `json:"conversion"`
	TargetSession struct {
		Provider         string `json:"provider"`
		Format           string `json:"format"`
		Home             string `json:"home"`
		BinaryFound      bool   `json:"binary_found"`
		SessionID        string `json:"session_id"`
		Path             string `json:"path"`
		Cwd              string `json:"cwd"`
		CLIVersion       string `json:"cli_version"`
		CLIVersionSource string `json:"cli_version_source"`
		FormatLimits     []struct {
			Category string `json:"category"`
			Detail   string `json:"detail"`
		} `json:"format_limits"`
		ResumeArguments     []string          `json:"resume_arguments"`
		ExecResumeArguments []string          `json:"exec_resume_arguments"`
		ResumeEnvironment   map[string]string `json:"resume_environment"`
		ResumeCommand       string            `json:"resume_command"`
		ExecResumeCommand   string            `json:"exec_resume_command"`
	} `json:"target_session"`
	Installation struct {
		State            string `json:"state"`
		Path             string `json:"path"`
		Mechanism        string `json:"mechanism"`
		Created          bool   `json:"created"`
		SourceCheckState string `json:"source_check_state"`
	} `json:"installation"`
	Verification struct {
		Structure struct {
			State    string `json:"state"`
			ReadBack struct {
				ToolCalls            int `json:"tool_calls"`
				ToolResults          int `json:"tool_results"`
				CompactionBoundaries int `json:"compaction_boundaries"`
			} `json:"read_back"`
		} `json:"structure"`
		Load struct {
			State  string `json:"state"`
			Method string `json:"method"`
			Detail string `json:"detail"`
		} `json:"load"`
		Resume struct {
			State string `json:"state"`
		} `json:"resume"`
	} `json:"verification"`
}

func claudeOpeningPrompt(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	first, _, _ := strings.Cut(string(data), "\n")
	var record struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(first), &record); err != nil || strings.TrimSpace(record.Message.Content) == "" {
		t.Fatalf("decoding first record of %s: err=%v line=%s", path, err, first)
	}
	return record.Message.Content
}

func sourceContentNeedles(t *testing.T, cfg config.Config, sessionID string) (needles, traces []string) {
	t.Helper()
	conversation, err := ccc.NewSourceReader(cfg).Read(context.Background(), ccc.Ref{Provider: "claude", ID: sessionID})
	if err != nil {
		t.Fatalf("reading fixture conversation: %v", err)
	}
	add := func(text string) {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			needles = append(needles, trimmed)
		}
	}
	for _, msg := range conversation.Messages {
		add(msg.Dialogue)
		add(msg.Content)
		if trimmed := strings.TrimSpace(msg.Thinking); trimmed != "" {
			needles = append(needles, trimmed)
			traces = append(traces, trimmed)
		}
		for _, call := range msg.ToolCalls {
			add(call.InputJSON)
		}
		for _, result := range msg.ToolResults {
			add(result.ContentRaw)
			if !result.ContentDecoded {
				add(parser.DecodeContent(result.ContentRaw))
			}
		}
	}
	if len(needles) == 0 {
		t.Fatal("fixture holds no content")
	}
	return needles, traces
}

func assertNoSourceContent(t *testing.T, report string, document []byte, needles []string) {
	t.Helper()
	var decoded any
	if err := json.Unmarshal(document, &decoded); err != nil {
		t.Fatalf("%s is not JSON: %v\n%s", report, err, document)
	}
	for _, value := range jsonStrings(decoded) {
		for _, needle := range needles {
			if strings.Contains(value, needle) {
				t.Errorf("%s carries source content %q in %q", report, needle, value)
			}
		}
	}
}

func jsonStrings(value any) []string {
	var found []string
	switch typed := value.(type) {
	case string:
		found = append(found, typed)
	case []any:
		for _, item := range typed {
			found = append(found, jsonStrings(item)...)
		}
	case map[string]any:
		for _, item := range typed {
			found = append(found, jsonStrings(item)...)
		}
	}
	return found
}

func mustJSON(t *testing.T, text string) string {
	t.Helper()
	encoded, err := json.Marshal(text)
	if err != nil {
		t.Fatalf("encoding %q: %v", text, err)
	}
	return string(encoded)
}

func writerJSON(t *testing.T, text string) string {
	t.Helper()
	var encoded strings.Builder
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		t.Fatalf("encoding %q: %v", text, err)
	}
	return strings.TrimSuffix(encoded.String(), "\n")
}

func continueDocumentOf(t *testing.T, code int, stdout, stderr string) map[string]any {
	t.Helper()
	if code != exitOK {
		t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	return decodeJSONMap(t, stdout)
}

func decodeJSONMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("not a JSON object: %v\n%s", err, raw)
	}
	return doc
}

func verificationBlock(t *testing.T, document map[string]any, level string) map[string]any {
	t.Helper()
	v, ok := document["verification"].(map[string]any)
	if !ok {
		t.Fatalf("missing verification block: %+v", document)
	}
	block, ok := v[level].(map[string]any)
	if !ok {
		t.Fatalf("missing verification.%s: %+v", level, v)
	}
	return block
}

func numberField(t *testing.T, block map[string]any, key string) float64 {
	t.Helper()
	value, ok := block[key].(float64)
	if !ok {
		t.Fatalf("missing numeric %q in %+v", key, block)
	}
	return value
}

func sessionMetaOf(t *testing.T, path string) map[string]any {
	t.Helper()
	installed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading installed session: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(installed)), "\n") {
		var record struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decoding rollout line: %v", err)
		}
		if record.Type == "session_meta" {
			return record.Payload
		}
	}
	t.Fatalf("no session_meta record in %s", path)
	return nil
}

func envelopePromptTranscript(t *testing.T, sessionID, prompt string) string {
	t.Helper()
	root := t.TempDir()
	directory := filepath.Join(root, "claude", "-home-user-code-example-api")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatalf("preparing root: %v", err)
	}
	lines := []string{
		`{"cwd":"/home/user/code/example-api","message":{"content":` + mustJSON(t, prompt) + `},` +
			`"sessionId":"` + sessionID + `","timestamp":"2026-05-04T09:15:00.000Z","type":"user","version":"1.0.30"}`,
		`{"message":{"content":[{"text":"I read the policy.","type":"text"}],"model":"claude-sonnet-4-5"},` +
			`"timestamp":"2026-05-04T09:15:04.000Z","type":"assistant","version":"1.0.30"}`,
	}
	if err := os.WriteFile(filepath.Join(directory, sessionID+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("writing transcript: %v", err)
	}
	t.Setenv("CLAUDE_PROJECTS_DIR", filepath.Join(root, "claude"))
	return sessionID
}

func tailLabelOf(t *testing.T, block string) string {
	t.Helper()
	for _, line := range strings.Split(block, "\n") {
		if strings.Contains(line, "had not terminated") {
			label, _, ok := strings.Cut(line, ":")
			if !ok {
				t.Fatalf("unfinished-record line has no label: %q", line)
			}
			return strings.TrimSpace(label)
		}
	}
	t.Fatalf("no unfinished-record line in:\n%s", block)
	return ""
}
