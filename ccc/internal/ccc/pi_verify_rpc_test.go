package ccc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const (
	piRPCStubEnv       = "CCC_TEST_PI_RPC_STUB"
	piRPCStubAnswer    = "answer"
	piRPCStubFail      = "fail"
	piRPCStubHang      = "hang"
	piRPCStubSessionID = "01a1c338-0000-4000-8000-0000000000ab"
)

func TestPiVersionFrom(t *testing.T) {
	for _, tc := range []struct{ output, want string }{
		{"1.5.2 (pi)\n", "1.5.2"},
		{"1.0.0", "1.0.0"},
		{"pi 1.5.2\n", "1.5.2"},
		{"no version here", ""},
		{"", ""},
	} {
		if got := piVersionFrom(tc.output); got != tc.want {
			t.Errorf("piVersionFrom(%q) = %q, want %q", tc.output, got, tc.want)
		}
	}
}

func TestProbePiBinaryReportsAMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	probe := ProbePiBinary(context.Background(), "pi")
	if probe.Found || !strings.Contains(probe.Detail, "PATH") {
		t.Fatalf("probe = %+v, want not found naming PATH", probe)
	}
}

func TestPiLoadEnvironmentRemovesEveryModelPath(t *testing.T) {
	documented := []string{
		"PI_API_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY",
		"GOOGLE_API_KEY", "GEMINI_API_KEY", "XAI_API_KEY",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AZURE_OPENAI_API_KEY",
	}
	if !slices.Equal(piLoadEnvDenied, documented) {
		t.Errorf("piLoadEnvDenied = %v, want %v", piLoadEnvDenied, documented)
	}
	for _, name := range documented {
		t.Setenv(name, "a-model-credential")
	}
	t.Setenv(strings.ToLower(documented[1]), "a-model-credential-under-another-spelling")
	t.Setenv(piHomeEnv, "/somewhere/else")
	t.Setenv(piSessionDirEnv, "/somewhere/else/sessions")
	t.Setenv("UNRELATED_SETTING", "kept")

	environment := piEnvironment("/scratch/home", "/scratch/home/sessions/--project--", piLoadEnvDenied)
	denied := make(map[string]struct{}, len(documented))
	for _, name := range documented {
		denied[strings.ToUpper(name)] = struct{}{}
	}
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if _, still := denied[strings.ToUpper(name)]; still {
			t.Errorf("environment still carries %s", entry)
		}
		if strings.EqualFold(name, piSessionDirEnv) && entry != piSessionDirEnv+"=/scratch/home/sessions/--project--" {
			t.Errorf("unexpected session dir %s", entry)
		}
	}
	joined := strings.Join(environment, "\n")
	if !strings.Contains(joined, piHomeEnv+"=/scratch/home") ||
		strings.Contains(joined, "/somewhere/else/sessions") ||
		!strings.Contains(joined, "UNRELATED_SETTING=kept") {
		t.Errorf("unexpected env: %v", environment)
	}
}

func TestPiLoaderCwd(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "not-here")
	file := filepath.Join(t.TempDir(), "a-file")
	mustWriteTestFile(t, file, []byte("x"))
	for _, tc := range []struct{ cwd, want string }{
		{"", "working directory"},
		{"   ", "records no working directory"},
		{missing, missing},
		{file, file},
	} {
		if _, err := piLoaderCwd("", tc.cwd); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("piLoaderCwd(%q) = %v, want error containing %q", tc.cwd, err, tc.want)
		}
	}
	existing := t.TempDir()
	if got, err := piLoaderCwd("a-scratch-home", existing); err != nil || got != existing {
		t.Fatalf("piLoaderCwd(%q) = (%q, %v)", existing, got, err)
	}
	spaced := filepath.Join(t.TempDir(), "project ")
	if err := os.Mkdir(spaced, 0o755); err != nil {
		t.Skipf("cannot create trailing-space dir: %v", err)
	}
	if info, err := os.Stat(spaced); err != nil || !info.IsDir() {
		t.Skipf("filesystem strips trailing space (%v, %v)", info, err)
	}
	if got, err := piLoaderCwd("a-scratch-home", spaced); err != nil || got != spaced {
		t.Fatalf("piLoaderCwd(%q) = (%q, %v)", spaced, got, err)
	}
}

func TestPiRPCReadsAndComparesTheLoadersAnswer(t *testing.T) {
	const sessionID = "01a1c335-0000-4000-8000-000000000000"
	data := []byte(strings.Join([]string{
		`{"type":"session","version":3,"id":"` + sessionID + `","cwd":"/home/user/code/example-api"}`,
		`{"id":"aa11bb22","type":"message","parentId":null,"message":{"role":"user","content":"hi"}}`,
		`{"id":"cc33dd44","type":"message","parentId":"aa11bb22","message":{"role":"assistant","content":[{"type":"text","text":"hello"}]}}`,
	}, "\n") + "\n")

	stdout := piRPCStdout(sessionID, 2, []string{"user", "assistant"})
	responses := piResponsesFrom(t, stdout)
	if len(responses) != 2 || responses[0].Command != "get_state" || responses[1].Command != "get_messages" {
		t.Fatalf("responses = %+v", responses)
	}
	if state, err := readPiState(responses); err != nil || state.SessionID != sessionID || state.MessageCount != 2 {
		t.Fatalf("readPiState = (%+v, %v)", state, err)
	}
	if detail, err := piMessageDetail(responses, data); err != nil || detail != "" {
		t.Errorf("piMessageDetail = (%q, %v), want empty", detail, err)
	}
	if detail, err := piMessageDetail(piResponsesFrom(t, piRPCStdout(sessionID, 2, []string{"user"})), data); err != nil ||
		!strings.Contains(detail, "built 1") || !strings.Contains(detail, "holds 2") {
		t.Errorf("count mismatch detail = (%q, %v)", detail, err)
	}
	if detail, err := piMessageDetail(piResponsesFrom(t, piRPCStdout(sessionID, 2, []string{"assistant", "user"})), data); err != nil ||
		!strings.Contains(detail, "position 1") || !strings.Contains(detail, "assistant") || !strings.Contains(detail, "user") {
		t.Errorf("role mismatch detail = (%q, %v)", detail, err)
	}
	unterminated := piResponsesFrom(t, `{"type":"response","command":"get_state","success":true,"data":{"sessionId":"`+sessionID+`","messageCount":2}}`)
	if len(unterminated) != 1 || unterminated[0].Command != "get_state" {
		t.Errorf("unterminated = %+v", unterminated)
	}
	if _, err := readPiState(piResponsesFrom(t, `{"type":"response","command":"get_state","success":false,"error":"the loader refused this session"}`+"\n")); err == nil || !strings.Contains(err.Error(), "the loader refused this session") {
		t.Errorf("refused state err = %v", err)
	}
	if _, err := piMessageDetail(piResponsesFrom(t, `{"type":"response","command":"get_messages","success":false,"error":"no messages for this session"}`+"\n"), data); err == nil || !strings.Contains(err.Error(), "no messages for this session") {
		t.Errorf("refused messages err = %v", err)
	}
	broken := io.MultiReader(strings.NewReader(stdout), iotest.ErrReader(errors.New("the pipe broke")))
	if got, err := readPiResponses(broken); err == nil || len(got) != 2 {
		t.Errorf("broken pipe = (%d, %v), want 2 responses + err", len(got), err)
	}
}

func TestPiRPCReadsANestedValueAsOneMember(t *testing.T) {
	const sessionID = "01a1c335-0000-4000-8000-000000000000"
	stdout := `{"type":"response","command":"get_state","success":true,` +
		`"meta":{"command":"nonsense","sessionId":"decoy","messages":[{"role":"assistant"}]},` +
		`"data":{"sessionId":"` + sessionID + `","messageCount":2}}` + "\n"
	responses := piResponsesFrom(t, stdout)
	if len(responses) != 1 || responses[0].Command != "get_state" ||
		responses[0].Data.SessionID != sessionID || responses[0].Data.MessageCount != 2 {
		t.Fatalf("responses = %+v", responses)
	}
	if state, err := readPiState(responses); err != nil || state.SessionID != sessionID || state.MessageCount != 2 {
		t.Errorf("state = (%+v, %v)", state, err)
	}
}

func TestPiModelVisibleRolesAndExpectedMessageCount(t *testing.T) {
	ordinary, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("read Pi fixture: %v", err)
	}
	history, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piHistoryFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("read Pi history fixture: %v", err)
	}
	compacted := []byte(strings.Join([]string{
		`{"type":"session","version":3,"id":"01a1c335-0000-4000-8000-000000000000","timestamp":"2026-05-05T11:00:00.000Z","cwd":"/tmp/x"}`,
		`{"type":"message","id":"aaaa1111","parentId":null,"timestamp":"2026-05-05T11:00:01.000Z","message":{"role":"user","content":"before","timestamp":1795026001000}}`,
		`{"type":"compaction","id":"bbbb2222","parentId":"aaaa1111","timestamp":"2026-05-05T11:01:00.000Z","summary":"what came before","firstKeptEntryId":"bbbb2222","systemMessage":null}`,
		`{"type":"message","id":"cccc3333","parentId":"bbbb2222","timestamp":"2026-05-05T11:02:00.000Z","message":{"role":"user","content":"after","timestamp":1795026120000}}`,
		"",
	}, "\n"))
	for _, tc := range []struct {
		name  string
		data  []byte
		roles []string
		count int
	}{
		{"ordinary", ordinary, []string{"user", "assistant", "toolResult", "assistant", "assistant"}, 5},
		{"history", history, []string{"user", "assistant", "assistant"}, 3},
		{"compacted", compacted, []string{"compactionSummary", "user"}, 2},
	} {
		if got := piModelVisibleRoles(tc.data); !slices.Equal(got, tc.roles) {
			t.Errorf("%s roles = %v, want %v", tc.name, got, tc.roles)
		}
		if got := piExpectedMessageCount(tc.data); got != tc.count {
			t.Errorf("%s count = %d, want %d", tc.name, got, tc.count)
		}
	}
}

func TestPiRPCCarriesAnAnswerLargerThanTheExcerptBound(t *testing.T) {
	switch os.Getenv(piRPCStubEnv) {
	case piRPCStubAnswer:
		piRPCStubHarnessAnswer(t)
		return
	case piRPCStubFail:
		fmt.Fprintln(os.Stderr, "the stub harness failed on purpose")
		os.Exit(3)
	case piRPCStubHang:
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	args := []string{"-test.run=^TestPiRPCCarriesAnAnswerLargerThanTheExcerptBound$"}
	run := func(t *testing.T, arm string, timeout time.Duration) ([]piRPCResponse, error) {
		t.Helper()
		t.Setenv(piRPCStubEnv, arm)
		return runPiRPC(context.Background(), executable, t.TempDir(), t.TempDir(), t.TempDir(), args, "", timeout, nil)
	}

	responses, err := run(t, piRPCStubAnswer, time.Minute)
	if err != nil {
		t.Fatalf("runPiRPC: %v", err)
	}
	if state, err := readPiState(responses); err != nil || state.SessionID != piRPCStubSessionID || state.MessageCount != 2 {
		t.Errorf("state = (%+v, %v)", state, err)
	}
	if detail, err := piMessageDetail(responses, piRPCStubSessionData()); err != nil || detail != "" {
		t.Errorf("piMessageDetail = (%q, %v)", detail, err)
	}
	if _, err := run(t, piRPCStubFail, time.Minute); err == nil ||
		!strings.Contains(err.Error(), "exit status 3") || !strings.Contains(err.Error(), "the stub harness failed on purpose") {
		t.Errorf("fail arm err = %v", err)
	}
	if _, err := run(t, piRPCStubHang, time.Second); err == nil || !strings.Contains(err.Error(), "timed out after 1s") {
		t.Errorf("hang arm err = %v", err)
	}
}

func TestPiRPCReadsALargeAnswerWithoutHoldingIt(t *testing.T) {
	const (
		messages = 2048
		block    = 4 << 10
		reads    = 4
	)
	var reply strings.Builder
	reply.WriteString(`{"type":"response","command":"get_messages","success":true,"data":{"messages":[`)
	for i := range messages {
		if i > 0 {
			reply.WriteByte(',')
		}
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		reply.WriteString(`{"role":"` + role + `","content":[{"type":"text","text":"` + strings.Repeat("x", block) + `"}]}`)
	}
	reply.WriteString("]}}\n")
	stdout := reply.String()
	if len(stdout) < 8<<20 {
		t.Fatalf("reply size %d < 8 MiB", len(stdout))
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := range reads {
		responses, err := readPiResponses(strings.NewReader(stdout))
		if err != nil || len(responses) != 1 || len(responses[0].Data.Messages) != messages || responses[0].Data.Messages[0].Role != "user" {
			t.Fatalf("run %d failed: err=%v len=%d", i, err, len(responses))
		}
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > uint64(len(stdout)) {
		t.Errorf("allocated %d > reply size %d", allocated, len(stdout))
	}
}

func piRPCStubHarnessAnswer(t *testing.T) {
	t.Helper()
	messages := []map[string]any{
		{"role": "user", "content": strings.Repeat("x", harnessOutputMax)},
		{"role": "assistant", "content": "It is set in internal/retry/config.go."},
	}
	stateData, _ := json.Marshal(map[string]any{"sessionId": piRPCStubSessionID, "messageCount": len(messages), "sessionFile": ""})
	messagesData, _ := json.Marshal(map[string]any{"messages": messages})
	stateAnswer, _ := json.Marshal(map[string]any{"type": "response", "command": "get_state", "success": true, "data": json.RawMessage(stateData)})
	messagesAnswer, _ := json.Marshal(map[string]any{"type": "response", "command": "get_messages", "success": true, "data": json.RawMessage(messagesData)})
	if len(messagesAnswer) <= harnessOutputMax {
		t.Fatalf("messagesAnswer len %d <= %d", len(messagesAnswer), harnessOutputMax)
	}
	fmt.Fprintln(os.Stdout, `{"type":"session","sessionId":"`+piRPCStubSessionID+`"}`)
	fmt.Fprintln(os.Stdout, "pi: loading")
	fmt.Fprintln(os.Stdout, string(stateAnswer))
	fmt.Fprintln(os.Stdout, string(messagesAnswer))
}

func piRPCStubSessionData() []byte {
	return []byte(strings.Join([]string{
		`{"type":"session","version":3,"id":"` + piRPCStubSessionID + `","cwd":"/tmp/stub-project"}`,
		`{"type":"message","id":"aaaa1111","parentId":null,"message":{"role":"user","content":"hi"}}`,
		`{"type":"message","id":"bbbb2222","parentId":"aaaa1111","message":{"role":"assistant","content":"ok"}}`,
	}, "\n") + "\n")
}

func TestPiProtocolLinesAnswersOneLineAtATime(t *testing.T) {
	readerOf := func(input string) *piProtocolLines {
		return &piProtocolLines{reader: bufio.NewReader(strings.NewReader(input))}
	}
	t.Run("a line longer than the buffer arrives in pieces", func(t *testing.T) {
		first := strings.Repeat("a", 10_000)
		lines := readerOf(first + "\nb\n")
		if !lines.next() {
			t.Fatal("next false for line 1")
		}
		var got strings.Builder
		if _, err := io.Copy(&got, lines); err != nil || got.String() != first+"\n" {
			t.Fatalf("line 1 len=%d err=%v", got.Len(), err)
		}
		if !lines.next() {
			t.Fatal("next false for line 2")
		}
		if second, err := io.ReadAll(lines); err != nil || string(second) != "b\n" {
			t.Errorf("line 2 = (%q, %v)", second, err)
		}
		if lines.next() {
			t.Error("extra line after EOF")
		}
	})
	t.Run("a reader that abandons a line loses only that line", func(t *testing.T) {
		lines := readerOf(strings.Repeat("a", 10_000) + "\nsecond\n")
		if !lines.next() {
			t.Fatal("next false")
		}
		one := make([]byte, 8)
		if n, err := lines.Read(one); n != 8 || err != nil {
			t.Fatalf("Read = (%d, %v)", n, err)
		}
		if !lines.next() {
			t.Fatal("next false after abandon")
		}
		if rest, err := io.ReadAll(lines); err != nil || string(rest) != "second\n" {
			t.Errorf("after abandon = (%q, %v)", rest, err)
		}
	})
	t.Run("a stream that ends mid-line answers that line", func(t *testing.T) {
		lines := readerOf("partial")
		if !lines.next() {
			t.Fatal("next false")
		}
		if rest, err := io.ReadAll(lines); err != nil || string(rest) != "partial" {
			t.Errorf("partial = (%q, %v)", rest, err)
		}
		if lines.next() {
			t.Error("extra line after partial")
		}
	})
}
