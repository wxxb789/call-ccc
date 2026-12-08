package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestDSHACPClientFramesRequestsAndCollectsNotifications pins the protocol framing the verifications
// depend on: one request per line with its own id, notifications collected rather than mistaken for
// answers, and the assistant text kept from the turn.
func TestDSHACPClientFramesRequestsAndCollectsNotifications(t *testing.T) {
	script := strings.Join([]string{
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hel"}}}}`,
		`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"lo"}}}}`,
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`,
	}, "\n") + "\n"
	var written bytes.Buffer
	client := newDSHACPClient(context.Background(), strings.NewReader(script), &written)
	result, err := client.call("initialize", map[string]any{"protocolVersion": 1})
	if err != nil {
		t.Fatalf("calling initialize: %v", err)
	}
	if !strings.Contains(string(result), `"ok": true`) && !strings.Contains(string(result), `"ok":true`) {
		t.Errorf("result = %s, want the harness's own answer", result)
	}
	if client.assistant.String() != "hello" {
		t.Errorf("assistant text = %q, want both notifications collected", client.assistant.String())
	}
	var request map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(written.Bytes()), &request); err != nil {
		t.Fatalf("the client wrote no single JSON request: %v (%q)", err, written.String())
	}
	if request["method"] != "initialize" || request["id"] != float64(1) || request["jsonrpc"] != "2.0" {
		t.Errorf("request = %v, want a JSON-RPC initialize request with id 1", request)
	}
}

// TestDSHACPClientAnswersAnError pins the refusal path: the harness's own error is what a report quotes.
func TestDSHACPClientAnswersAnError(t *testing.T) {
	script := `{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"session not found"}}` + "\n"
	client := newDSHACPClient(context.Background(), strings.NewReader(script), &bytes.Buffer{})
	_, err := client.call("session/resume", map[string]any{"sessionId": "missing"})
	if err == nil {
		t.Fatal("a JSON-RPC error answer was reported as success")
	}
	if !strings.Contains(err.Error(), "session not found") {
		t.Errorf("error = %v, want the harness's own message", err)
	}
}

// TestDSHLoadEnvironmentRemovesEveryModelPath pins what the offline load check hands the harness: the
// data directory it must read, telemetry off, and none of the variables that could reach a model.
func TestDSHLoadEnvironmentRemovesEveryModelPath(t *testing.T) {
	documented := []string{
		"DEEPSEEK_API_KEY",
		"DEEPSEEK_BASE_URL",
		"DEEPSEEK_SEARCH_API_KEY",
		"DEEPSEEK_SEARCH_BASE_URL",
		"OPENAI_API_KEY",
		"OPENAI_BASE_URL",
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_BASE_URL",
		"GEMINI_API_KEY",
		"GOOGLE_API_KEY",
		"AZURE_OPENAI_API_KEY",
		"OPENROUTER_API_KEY",
		"MISTRAL_API_KEY",
		"GROQ_API_KEY",
		"XAI_API_KEY",
		"AWS_ACCESS_KEY_ID",
		"AWS_SECRET_ACCESS_KEY",
		"AWS_SESSION_TOKEN",
		"AWS_PROFILE",
	}
	if strings.Join(dshLoadEnvDenied, ",") != strings.Join(documented, ",") {
		t.Fatalf("dshLoadEnvDenied = %v, want the documented model paths %v", dshLoadEnvDenied, documented)
	}
	for _, name := range documented {
		t.Setenv(name, "secret")
	}
	t.Setenv("UNRELATED_SETTING", "kept")
	environment := dshLoadEnvironment("/scratch/home")
	denied := map[string]struct{}{}
	for _, name := range documented {
		denied[strings.ToUpper(name)] = struct{}{}
	}
	joined := strings.Join(environment, "\n")
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if _, still := denied[strings.ToUpper(name)]; still {
			t.Errorf("the load environment still carries %s", entry)
		}
	}
	for _, want := range []string{
		dshHomeEnv + "=/scratch/home",
		"DSH_TELEMETRY_DISABLED=1",
		"DSH_TELEMETRY_MODE=DISABLED",
		"UNRELATED_SETTING=kept",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("the load environment does not carry %q: %v", want, environment)
		}
	}
}

// withFakeDSH replaces the protocol seam for one test and records each launch.
func withFakeDSH(t *testing.T, answer func(executable string, opts dshACPOptions) (dshACPAnswer, error)) *[]dshACPOptions {
	t.Helper()
	calls := &[]dshACPOptions{}
	original := dshRunACPSession
	dshRunACPSession = func(_ context.Context, executable string, opts dshACPOptions) (dshACPAnswer, error) {
		*calls = append(*calls, opts)
		return answer(executable, opts)
	}
	t.Cleanup(func() { dshRunACPSession = original })
	originalLookup := dshExecutableLookup
	dshExecutableLookup = func(string) (string, error) { return "/fake/bin/dsh", nil }
	t.Cleanup(func() { dshExecutableLookup = originalLookup })
	return calls
}

// installedDSHSession installs one converted fixture and answers its home, document and path.
func installedDSHSession(t *testing.T) (string, DSHSessionLog, string) {
	t.Helper()
	conversation := readFixtureConversation(t, claudeFixtureRef)
	session, err := ConvertToDSHSession(conversation, DSHTargetOptions{})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	home := t.TempDir()
	path, _, err := InstallDSHSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	return home, session, path
}

// TestVerifyDSHLoadResolvesTheInstalledSessionAndItsControl pins the load rule: the harness must resume
// the installed session, the same request for an unknown id must be refused, the loader is driven
// against a throw-away copy in a scratch home with model variables removed, and the installed log is
// untouched.
func TestVerifyDSHLoadResolvesTheInstalledSessionAndItsControl(t *testing.T) {
	home, session, installed := installedDSHSession(t)
	before, err := fileDigest(installed)
	if err != nil {
		t.Fatalf("digesting the installed log: %v", err)
	}
	calls := withFakeDSH(t, func(_ string, opts dshACPOptions) (dshACPAnswer, error) {
		if opts.SessionID != session.SessionID {
			return dshACPAnswer{Initialized: true},
				&dshACPRPCError{Code: -32602, Message: "session is not resumable: " + opts.SessionID}
		}
		return dshACPAnswer{Initialized: true, Resumed: true}, nil
	})
	verification := VerifyDSHLoad(context.Background(), DSHLoadOptions{
		Home: home, Binary: "dsh", SessionID: session.SessionID, Cwd: session.Cwd,
		Directory: session.Directory, FileName: session.FileName,
		Installed: installed, Timeout: time.Minute,
	})
	if verification.State != VerificationStateVerified {
		t.Fatalf("load = %+v, want verified", verification)
	}
	if len(*calls) != 2 {
		t.Fatalf("the check launched %d arm(s), want the probe and its control", len(*calls))
	}
	for index, options := range *calls {
		if options.Home == home {
			t.Errorf("arm %d drove the harness against the installed home rather than a copy", index)
		}
		for _, entry := range options.Environment {
			if strings.HasPrefix(entry, "DEEPSEEK_API_KEY=") {
				t.Errorf("arm %d carried model credentials: %s", index, entry)
			}
		}
	}
	if !strings.Contains(verification.Detail, "not resumable") {
		t.Errorf("detail = %q, want the control arm's own answer", verification.Detail)
	}
	after, err := fileDigest(installed)
	if err != nil || after != before {
		t.Errorf("the load check altered the installed log (before %s, after %s, err %v)", before, after, err)
	}
}

// TestVerifyDSHLoadRefusesAControlThatResumes pins what makes the first arm evidence.
func TestVerifyDSHLoadRefusesAControlThatResumes(t *testing.T) {
	home, session, installed := installedDSHSession(t)
	withFakeDSH(t, func(string, dshACPOptions) (dshACPAnswer, error) {
		return dshACPAnswer{Initialized: true, Resumed: true}, nil
	})
	verification := VerifyDSHLoad(context.Background(), DSHLoadOptions{
		Home: home, Binary: "dsh", SessionID: session.SessionID, Cwd: session.Cwd,
		Directory: session.Directory, FileName: session.FileName, Installed: installed,
	})
	if verification.State == VerificationStateVerified {
		t.Fatalf("load = %+v, want a refusal: the control resumed an unknown session", verification)
	}
	if !strings.Contains(verification.Detail, "control arm") {
		t.Errorf("detail = %q, want it to name the control arm", verification.Detail)
	}
}

// TestVerifyDSHResumeRunsOneTurnAndReportsItsGrowth pins the resume rule: the harness's stop reason
// makes the state, the turn's own text is the report's output, and the session's growth is stated from
// the two sizes.
func TestVerifyDSHResumeRunsOneTurnAndReportsItsGrowth(t *testing.T) {
	home, session, path := installedDSHSession(t)
	withFakeDSH(t, func(_ string, opts dshACPOptions) (dshACPAnswer, error) {
		target := filepath.Join(opts.Home, "sessions", filepath.FromSlash(session.Directory), session.FileName)
		file, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return dshACPAnswer{}, err
		}
		_, _ = file.WriteString("\x00")
		_ = file.Close()
		return dshACPAnswer{Initialized: true, Resumed: true, StopReason: "end_turn", Assistant: "The cap is four."}, nil
	})
	verification := VerifyDSHResume(context.Background(), DSHResumeOptions{
		Home: home, Binary: "dsh", SessionID: session.SessionID, Cwd: session.Cwd,
		SessionPath: path, Prompt: "what was the cap?", Timeout: time.Minute,
	})
	if verification.State != VerificationStateVerified {
		t.Fatalf("resume = %+v, want verified", verification)
	}
	if verification.Output != "The cap is four." {
		t.Errorf("output = %q, want the turn's own text", verification.Output)
	}
	if verification.SessionBytesAfter <= verification.SessionBytesBefore {
		t.Errorf("session sizes = %d then %d, want the turn's growth",
			verification.SessionBytesBefore, verification.SessionBytesAfter)
	}
	if !strings.Contains(verification.Detail, "end_turn") {
		t.Errorf("detail = %q, want the harness's stop reason", verification.Detail)
	}
}

// TestVerifyDSHResumeNeedsAPromptAndAFailedTurnDoesNotVerify pins the two refusals.
func TestVerifyDSHResumeNeedsAPromptAndAFailedTurnDoesNotVerify(t *testing.T) {
	home, session, path := installedDSHSession(t)
	calls := withFakeDSH(t, func(string, dshACPOptions) (dshACPAnswer, error) {
		return dshACPAnswer{}, &dshACPRPCError{Code: -32603, Message: "provider rejected the turn"}
	})
	missing := VerifyDSHResume(context.Background(), DSHResumeOptions{
		Home: home, Binary: "dsh", SessionID: session.SessionID, Cwd: session.Cwd,
		SessionPath: path,
	})
	if missing.State == VerificationStateVerified {
		t.Fatal("a resume check without a prompt verified")
	}
	if len(*calls) != 0 {
		t.Error("a resume check without a prompt launched the harness")
	}
	failed := VerifyDSHResume(context.Background(), DSHResumeOptions{
		Home: home, Binary: "dsh", SessionID: session.SessionID, Cwd: session.Cwd,
		SessionPath: path, Prompt: "go",
	})
	if failed.State == VerificationStateVerified {
		t.Fatalf("resume = %+v, want a failed turn refused", failed)
	}
	if !strings.Contains(failed.Detail, "provider rejected the turn") {
		t.Errorf("detail = %q, want the harness's own words", failed.Detail)
	}
}

// TestDSHVersionPattern pins the probe's version reading on the tested release line.
func TestDSHVersionPattern(t *testing.T) {
	for _, testCase := range []struct{ output, want string }{
		{"0.1.2-alpha.4\n", "0.1.2-alpha.4"},
		{"dsh 1.2.3", "1.2.3"},
		{"no version", ""},
	} {
		if got := dshVersionPattern.FindString(testCase.output); got != testCase.want {
			t.Errorf("dshVersionPattern(%q) = %q, want %q", testCase.output, got, testCase.want)
		}
	}
}

// TestProbeDSHBinaryReportsAMissingBinary pins the missing-harness answer.
func TestProbeDSHBinaryReportsAMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	probe := ProbeDSHBinary(context.Background(), "dsh")
	if probe.Found {
		t.Fatalf("probe = %+v, want it not found on an empty PATH", probe)
	}
	if !strings.Contains(probe.Detail, "PATH") {
		t.Errorf("detail = %q, want it to say the binary is not on PATH", probe.Detail)
	}
}

// TestTrimWindowsVerbatimPath pins the one spelling difference between the Codex app server's own
// answer and the path this build installed: on Windows the harness reports the loaded session with the
// \\?\ prefix its canonicalisation adds, and both name one file.
func TestTrimWindowsVerbatimPath(t *testing.T) {
	for verbatim, plain := range map[string]string{
		`\\?\C:\work\session.jsonl`: `C:\work\session.jsonl`,
		`\\?\UNC\server\share\file`: `\\server\share\file`,
		`C:\work\session.jsonl`:     `C:\work\session.jsonl`,
	} {
		if got := trimWindowsVerbatimPath(verbatim); got != plain {
			t.Errorf("trimWindowsVerbatimPath(%q) = %q, want %q", verbatim, got, plain)
		}
	}
}

// TestSameFileAcceptsTheVerboseWindowsPrefix is the end-to-end Windows case: both spellings name one
// file on the only host whose path grammar has the prefix.
func TestSameFileAcceptsTheVerboseWindowsPrefix(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the verbatim prefix is a Windows path grammar")
	}
	file, err := os.CreateTemp(t.TempDir(), "session-*.jsonl")
	if err != nil {
		t.Fatalf("creating a file: %v", err)
	}
	_ = file.Close()
	absolute, err := filepath.Abs(file.Name())
	if err != nil {
		t.Fatalf("resolving the file: %v", err)
	}
	if !sameFile(`\\?\`+absolute, absolute) {
		t.Errorf("sameFile rejected the verbatim spelling of one file")
	}
}
