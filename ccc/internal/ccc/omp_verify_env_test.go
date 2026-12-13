package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

type fakeOMPRPC struct {
	installed, answerSessionID, sessionFile, controlErrorText, refuseEveryCall, mutateInstalledAt string
	roles                                                                                         []string
	messageCount                                                                                  int
	omitModel, controlSucceeds, plantControl                                                      bool
	calls                                                                                         []fakeOMPRPCCall
}

type fakeOMPRPCCall struct {
	executable, cwd, home, sessionDir, stdin, copyPath, models string
	arguments                                                  []string
	copyBytes                                                  []byte
}

func capturedCopy(home, sessionDir, id string) (string, []byte, string) {
	matches, _ := filepath.Glob(filepath.Join(sessionDir, "*"+id+"*.jsonl"))
	var copyPath string
	var copyBytes []byte
	if len(matches) > 0 {
		copyPath = matches[0]
		copyBytes, _ = os.ReadFile(copyPath)
	}
	models, _ := os.ReadFile(filepath.Join(home, "models.yml"))
	return copyPath, copyBytes, string(models)
}

func (f *fakeOMPRPC) run(
	_ context.Context, binary, cwd, home, sessionDir string, arguments []string, stdin string,
	_ time.Duration, _ io.Writer,
) ([]piRPCResponse, error) {
	sessionID := ""
	for _, arg := range arguments {
		if strings.HasPrefix(arg, "--resume=") {
			sessionID = strings.TrimPrefix(arg, "--resume=")
		}
	}
	copyPath, copyBytes, models := capturedCopy(home, sessionDir, sessionID)
	f.calls = append(f.calls, fakeOMPRPCCall{
		executable: binary, cwd: cwd, home: home, sessionDir: sessionDir,
		arguments: arguments, stdin: stdin, copyPath: copyPath, copyBytes: copyBytes, models: models,
	})
	if f.refuseEveryCall != "" {
		return nil, errors.New(f.refuseEveryCall)
	}
	if sessionID != f.installed {
		if f.controlSucceeds {
			return readPiResponses(strings.NewReader(ompRPCStdout(sessionID, 1, []string{"user"}, "", true)))
		}
		if f.plantControl {
			planted := filepath.Join(home, "sessions", "-planted-project-", "2026-01-01T00-00-00-000Z_"+sessionID+".jsonl")
			if err := os.MkdirAll(filepath.Dir(planted), 0o700); err != nil {
				return nil, fmt.Errorf("plant control: %w", err)
			}
			if err := os.WriteFile(planted, []byte(`{"type":"session","version":3,"id":"`+sessionID+`"}`+"\n"), 0o600); err != nil {
				return nil, fmt.Errorf("plant control: %w", err)
			}
		}
		text := f.controlErrorText
		if text == "" {
			text = "Error: Session \"" + sessionID + "\" not found.\nRun `omp --resume` without an argument to pick from recent sessions"
		}
		return nil, errors.New(text)
	}
	if f.mutateInstalledAt != "" {
		if file, err := os.OpenFile(f.mutateInstalledAt, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			file.WriteString("{\"type\":\"custom\",\"customType\":\"session_exit\"}\n")
			file.Close()
		}
	}
	reported := sessionID
	if f.answerSessionID != "" {
		reported = f.answerSessionID
	}
	count := f.messageCount
	if count == 0 {
		count = len(f.roles)
	}
	return readPiResponses(strings.NewReader(ompRPCStdout(reported, count, f.roles, f.sessionFile, !f.omitModel)))
}

func ompRPCStdout(sessionID string, messageCount int, roles []string, sessionFile string, withModel bool) string {
	messages := make([]map[string]string, 0, len(roles))
	for _, role := range roles {
		messages = append(messages, map[string]string{"role": role})
	}
	state := map[string]any{"sessionId": sessionID, "messageCount": messageCount, "sessionFile": sessionFile}
	if withModel {
		state["model"] = map[string]string{"provider": "example-proxy", "id": "example-model-2"}
	}
	stateData, _ := json.Marshal(state)
	messagesData, _ := json.Marshal(map[string]any{"messages": messages})
	stateAnswer, _ := json.Marshal(map[string]any{"type": "response", "command": "get_state", "success": true, "data": json.RawMessage(stateData)})
	answers, _ := json.Marshal(map[string]any{"type": "response", "command": "get_messages", "success": true, "data": json.RawMessage(messagesData)})
	return strings.Join([]string{
		`{"type":"ready","protocolVersion":1,"supportedProtocolVersions":[1,2]}`,
		`{"type":"extension_ui_request","id":"1","method":"setWidget"}`,
		string(stateAnswer),
		string(answers),
	}, "\n") + "\n"
}

type fakeOMPTurn struct {
	growPath, answer, diagnostics string
	runErr                        error
	calls                         []fakeOMPTurnCall
}

type fakeOMPTurnCall struct {
	executable, cwd, home, sessionDir string
	arguments                         []string
}

func (f *fakeOMPTurn) run(
	_ context.Context, executable, cwd, home, sessionDir string, args []string,
	_ time.Duration, _ io.Writer,
) (string, string, error) {
	f.calls = append(f.calls, fakeOMPTurnCall{
		executable: executable, cwd: cwd, home: home, sessionDir: sessionDir, arguments: args,
	})
	if f.growPath != "" {
		if file, err := os.OpenFile(f.growPath, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			file.WriteString("{\"type\":\"custom\",\"customType\":\"session_exit\"}\n")
			file.Close()
		}
	}
	return f.answer, f.diagnostics, f.runErr
}

type fakeOMPProbe struct {
	responses []piRPCResponse
	err       error
	calls     []fakeOMPProbeCall
}

type fakeOMPProbeCall struct {
	executable, cwd, stdin string
	arguments, environment []string
}

func (f *fakeOMPProbe) run(
	_ context.Context, executable, cwd string, arguments []string, stdin string, environment []string,
	_ time.Duration, _ io.Writer,
) ([]piRPCResponse, error) {
	f.calls = append(f.calls, fakeOMPProbeCall{
		executable: executable, cwd: cwd, arguments: arguments, stdin: stdin, environment: environment,
	})
	if f.err != nil {
		return nil, f.err
	}
	return f.responses, nil
}

func withFakeOMPHarness(t *testing.T, rpc *fakeOMPRPC, turn *fakeOMPTurn) string {
	t.Helper()
	origRPC, origTurn, origLookup := runOMPLoaderRPC, runOMPResumeTurn, resolveOMPExecutable
	if rpc != nil {
		runOMPLoaderRPC = rpc.run
	}
	if turn != nil {
		runOMPResumeTurn = turn.run
	}
	resolved := filepath.Join(t.TempDir(), OMPBinaryDefault)
	resolveOMPExecutable = func(string) (string, error) { return resolved, nil }
	t.Cleanup(func() {
		runOMPLoaderRPC = origRPC
		runOMPResumeTurn = origTurn
		resolveOMPExecutable = origLookup
	})
	return resolved
}

func withFakeOMPModelProbe(t *testing.T, probe *fakeOMPProbe) string {
	t.Helper()
	origProbe, origLookup := runOMPModelProbe, resolveOMPExecutable
	runOMPModelProbe = probe.run
	resolved := filepath.Join(t.TempDir(), OMPBinaryDefault)
	resolveOMPExecutable = func(string) (string, error) { return resolved, nil }
	t.Cleanup(func() {
		runOMPModelProbe = origProbe
		resolveOMPExecutable = origLookup
	})
	return resolved
}

func installedOMPSession(t *testing.T) (string, string, []byte, string) {
	t.Helper()
	conv := readFixtureConversation(t, ompFixtureRef)
	cwd := t.TempDir()
	session, err := ConvertToOMPSession(conv, OMPTargetOptions{
		SessionID: ompFixtureRef.ID, Provider: "example-proxy", Model: "example-model-2", Now: time.Unix(0, 0),
	})
	if err != nil {
		t.Fatalf("ConvertToOMPSession: %v", err)
	}
	home := t.TempDir()
	path, _, err := InstallOMPSession(session, home)
	if err != nil {
		t.Fatalf("InstallOMPSession: %v", err)
	}
	return home, cwd, session.Data, path
}

func TestOMPVersionFrom(t *testing.T) {
	for _, tc := range []struct{ output, want string }{
		{"omp/18.18.7\n", "18.18.7"},
		{"18.18.7", "18.18.7"},
		{"oh my pi 19.0.0\n", "19.0.0"},
		{"no version here", ""},
		{"", ""},
	} {
		if got := ompVersionFrom(tc.output); got != tc.want {
			t.Errorf("ompVersionFrom(%q) = %q, want %q", tc.output, got, tc.want)
		}
	}
}

func TestProbeOMPBinaryReportsAMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	probe := ProbeOMPBinary(context.Background(), OMPBinaryDefault)
	if probe.Found || !strings.Contains(probe.Detail, "PATH") {
		t.Fatalf("probe = %+v", probe)
	}
}

func TestOMPLoadEnvironmentRemovesEveryModelPath(t *testing.T) {
	documented := []string{
		"PI_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_OAUTH_TOKEN", "OPENAI_API_KEY",
		"OPENROUTER_API_KEY", "GOOGLE_API_KEY", "GEMINI_API_KEY", "XAI_API_KEY",
		"DEEPSEEK_API_KEY", "GROQ_API_KEY", "MISTRAL_API_KEY",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AZURE_OPENAI_API_KEY",
		"LITELLM_API_KEY", "LITELLM_BASE_URL",
	}
	if !slices.Equal(ompLoadEnvDenied, documented) {
		t.Errorf("ompLoadEnvDenied = %v, want %v", ompLoadEnvDenied, documented)
	}
	for _, name := range documented {
		t.Setenv(name, "a-model-credential")
	}
	t.Setenv(strings.ToLower(documented[1]), "a-model-credential-under-another-spelling")
	t.Setenv(piSessionDirEnv, "/somewhere/else/sessions")
	t.Setenv(ompHomeEnv, "/somewhere/else")
	t.Setenv("UNRELATED_SETTING", "kept")

	env := ompEnvironment("/scratch/home", "/scratch/home/sessions/-project-", ompLoadEnvDenied)
	denied := make(map[string]struct{}, len(documented))
	for _, name := range documented {
		denied[strings.ToUpper(name)] = struct{}{}
	}
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if _, still := denied[strings.ToUpper(name)]; still {
			t.Errorf("env still carries %s", entry)
		}
		if strings.EqualFold(name, ompSessionDirEnv) && entry != ompSessionDirEnv+"=/scratch/home/sessions/-project-" {
			t.Errorf("unexpected session dir %s", entry)
		}
	}
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, ompHomeEnv+"=/scratch/home") ||
		!strings.Contains(joined, "UNRELATED_SETTING=kept") ||
		strings.Contains(joined, "/somewhere/else") {
		t.Errorf("unexpected env: %v", env)
	}
}

func TestOMPLoaderCwdRefusesARecordedDirectoryThisHostDoesNotHave(t *testing.T) {
	scratch, present := t.TempDir(), t.TempDir()
	if cwd, err := ompLoaderCwd(scratch, present); err != nil || cwd != present {
		t.Errorf("present = (%q, %v)", cwd, err)
	}
	if cwd, err := ompLoaderCwd(scratch, "   "); err != nil || cwd != scratch {
		t.Errorf("blank = (%q, %v)", cwd, err)
	}
	if _, err := ompLoaderCwd(scratch, filepath.Join(scratch, "not-here")); err == nil ||
		!strings.Contains(err.Error(), "no longer exists") || !strings.Contains(err.Error(), "recorded directory") {
		t.Errorf("missing dir err = %v", err)
	}
	spaced := filepath.Join(t.TempDir(), "project ")
	if err := os.Mkdir(spaced, 0o755); err != nil {
		t.Skipf("cannot create trailing-space dir: %v", err)
	}
	if info, err := os.Stat(spaced); err != nil || !info.IsDir() {
		t.Skipf("filesystem strips trailing space")
	}
	if cwd, err := ompLoaderCwd(scratch, spaced); err != nil || cwd != spaced {
		t.Errorf("spaced = (%q, %v)", cwd, err)
	}
}

func TestOMPSessionBindingReadsTheBindingThenTheMessages(t *testing.T) {
	bound := []byte(`{"type":"title"}` + "\n" +
		`{"type":"model_change","id":"m","parentId":null,"model":"home/model-a"}` + "\n" +
		`{"type":"message","id":"a","parentId":"m","message":{"role":"assistant","model":"source-model","provider":"source-proxy"}}` + "\n")
	if p, m, ok := ompSessionBinding(bound); !ok || p != "home" || m != "model-a" {
		t.Errorf("bound = (%q, %q, %v)", p, m, ok)
	}
	unbound := []byte(`{"type":"message","id":"a","parentId":null,"message":{"role":"assistant","model":"source-model","provider":"source-proxy"}}` + "\n")
	if p, m, ok := ompSessionBinding(unbound); !ok || p != "source-proxy" || m != "source-model" {
		t.Errorf("unbound = (%q, %q, %v)", p, m, ok)
	}
	if _, _, ok := ompSessionBinding([]byte(`{"type":"message","id":"u","parentId":null,"message":{"role":"user","content":"hi"}}` + "\n")); ok {
		t.Error("expected no binding for user-only session")
	}
}

func TestOMPYAMLScalarQuotesEveryValue(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"example-proxy", `"example-proxy"`},
		{"123", `"123"`}, {"-1", `"-1"`}, {"1e3", `"1e3"`}, {"0x1f", `"0x1f"`}, {"1_000", `"1_000"`},
		{"null", `"null"`}, {"~", `"~"`}, {"true", `"true"`}, {"yes", `"yes"`}, {"no", `"no"`}, {"on", `"on"`},
		{".inf", `".inf"`}, {"2026-11-18", `"2026-11-18"`},
		{"a:b", `"a:b"`}, {"a b", `"a b"`}, {"", `""`}, {"provider#one", `"provider#one"`}, {"line\nbreak", `"line\nbreak"`},
	} {
		if got := ompYAMLScalar(tc.value); got != tc.want {
			t.Errorf("ompYAMLScalar(%q) = %q, want %q", tc.value, got, tc.want)
		}
	}
}

func TestOMPScratchHomeDeclaresTheSessionsIdAsStrings(t *testing.T) {
	home := t.TempDir()
	provider, model := "123", "null"
	if err := writeOMPScratchHome(home, provider, model); err != nil {
		t.Fatalf("writeOMPScratchHome: %v", err)
	}
	var def struct {
		Providers map[string]struct {
			Models []struct {
				ID   any `yaml:"id"`
				Name any `yaml:"name"`
			} `yaml:"models"`
		} `yaml:"providers"`
	}
	models := mustRead(t, filepath.Join(home, "models.yml"))
	if err := yaml.Unmarshal(models, &def); err != nil {
		t.Fatalf("unmarshal models.yml: %v", err)
	}
	pdef, ok := def.Providers[provider]
	if !ok || len(pdef.Models) != 1 {
		t.Fatalf("providers = %v", slices.Sorted(maps.Keys(def.Providers)))
	}
	for _, val := range []any{pdef.Models[0].ID, pdef.Models[0].Name} {
		if s, ok := val.(string); !ok || s != model {
			t.Errorf("field decoded as %T(%v), want string %q", val, val, model)
		}
	}
	var roles struct {
		ModelRoles struct {
			Default any `yaml:"default"`
		} `yaml:"modelRoles"`
	}
	cfgBytes := mustRead(t, filepath.Join(home, "config.yml"))
	if err := yaml.Unmarshal(cfgBytes, &roles); err != nil {
		t.Fatalf("unmarshal config.yml: %v", err)
	}
	if s, ok := roles.ModelRoles.Default.(string); !ok || s != "123/null" || string(cfgBytes) != "modelRoles:\n  default: \"123/null\"\n" {
		t.Errorf("config.yml = %q (default=%T(%v))", cfgBytes, roles.ModelRoles.Default, roles.ModelRoles.Default)
	}
}
