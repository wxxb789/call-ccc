package ccc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stubCopilotExecutable answers the lookup with a path of the test's own, so a check never stands or
// falls on the host's PATH.
func stubCopilotExecutable(t *testing.T, path string) {
	t.Helper()
	original := copilotExecutableLookup
	copilotExecutableLookup = func(binary string) (string, error) {
		if binary != CopilotBinaryDefault {
			return "", os.ErrNotExist
		}
		return path, nil
	}
	t.Cleanup(func() { copilotExecutableLookup = original })
}

func copilotReplayUpdates(t *testing.T, session CopilotSession) []acpSessionUpdate {
	t.Helper()
	var updates []acpSessionUpdate
	for _, record := range copilotDecodedRecords(session.Data) {
		switch record.Type {
		case copilotUserMessageRecord:
			var body copilotUserMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing a user record: %v", err)
			}
			updates = append(updates, copilotTestUpdate(t, map[string]any{
				"sessionUpdate": "user_message_chunk", "content": map[string]any{"type": "text", "text": body.Content},
			}))
		case copilotAssistantMessageRecord:
			var body copilotAssistantMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing an assistant record: %v", err)
			}
			if body.Content != "" {
				updates = append(updates, copilotTestUpdate(t, map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": body.Content},
				}))
			}
			for _, request := range body.ToolRequests {
				updates = append(updates, copilotTestUpdate(t, map[string]any{
					"sessionUpdate": "tool_call", "toolCallId": request.ToolCallID,
					"rawInput": json.RawMessage(request.Arguments),
				}))
			}
		case copilotToolExecutionDone:
			var body copilotToolExecutionComplete
			if err := json.Unmarshal(record.Data, &body); err != nil {
				t.Fatalf("parsing a completion record: %v", err)
			}
			status := "completed"
			if !body.Success {
				status = "failed"
			}
			updates = append(updates, copilotTestUpdate(t, map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": body.ToolCallID, "status": status,
				"rawOutput": map[string]any{"content": body.Result.Content},
			}))
		}
	}
	return updates
}

func copilotTestUpdate(t *testing.T, update map[string]any) acpSessionUpdate {
	t.Helper()
	encoded, err := json.Marshal(update)
	if err != nil {
		t.Fatalf("encoding a replay update: %v", err)
	}
	return acpSessionUpdate{Update: encoded}
}

func TestCopilotVersionPatternReadsTheReleaseLine(t *testing.T) {
	for _, output := range []string{"GitHub Copilot CLI 1.0.125.\nRun 'copilot update' to check for updates.",
		"1.0.125"} {
		if got := copilotVersionPattern.FindString(output); got != "1.0.125" {
			t.Errorf("version from %q = %q, want 1.0.125", output, got)
		}
	}
	probe := ProbeCopilotBinary(context.Background(), "ccc-no-such-copilot-binary")
	if probe.Found {
		t.Errorf("a missing binary was reported found: %+v", probe)
	}
	if !strings.Contains(probe.Detail, "not on PATH") {
		t.Errorf("detail = %q, want the missing-binary answer", probe.Detail)
	}
}

// TestCopilotLoadEnvironmentRemovesEveryCredential pins what the offline load hands the harness: its
// own data directory, auto-update off, and none of the variables that carry a credential or select a
// model.
func TestCopilotLoadEnvironmentRemovesEveryCredential(t *testing.T) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GITHUB_ENTERPRISE_TOKEN",
		"COPILOT_GITHUB_TOKEN", "COPILOT_ALLOW_ALL", "OPENAI_API_KEY", "ANTHROPIC_AUTH_TOKEN",
		"GOOGLE_APPLICATION_CREDENTIALS", "AWS_SECRET_ACCESS_KEY", "ANTHROPIC_BASE_URL"} {
		t.Setenv(name, "sentinel")
	}
	home := t.TempDir()
	environment := copilotLoadEnvironment(home)
	joined := strings.Join(environment, "\n")
	for _, name := range copilotLoadEnvDenied {
		if strings.Contains(joined, name+"=") {
			t.Errorf("the load environment carries %s", name)
		}
	}
	if !strings.Contains(joined, copilotHomeEnv+"="+home) {
		t.Errorf("the load environment does not select the data directory %q", home)
	}
	if !strings.Contains(joined, "COPILOT_AUTO_UPDATE=false") {
		t.Error("the load environment does not disable auto-update")
	}
}

// TestCopilotReplayMatchesRequiresEveryWrittenItem pins the load comparison: every text, call and
// completion the log wrote must be in the harness's replay, and a missing or mis-stated one names the
// difference.
func TestCopilotReplayMatchesRequiresEveryWrittenItem(t *testing.T) {
	session := copilotConvertFixture(t)
	updates := copilotReplayUpdates(t, session)
	counts, detail := copilotReplayMatches(session.Data, updates)
	if detail != "" {
		t.Fatalf("the matching replay was refused: %s", detail)
	}
	if counts.dialogue != 6 || counts.calls != 3 || counts.completions != 3 {
		t.Errorf("counts = %+v, want six dialogue records and three calls/completions", counts)
	}
	var withoutCompletion []acpSessionUpdate
	for _, update := range updates {
		if strings.Contains(string(update.Update), "tool_call_update") {
			continue
		}
		withoutCompletion = append(withoutCompletion, update)
	}
	if _, detail := copilotReplayMatches(session.Data, withoutCompletion); !strings.Contains(detail, "no completion") {
		t.Errorf("a replay without completions = %q, want the missing completion named", detail)
	}
	misstated := append([]acpSessionUpdate(nil), updates...)
	for index, update := range misstated {
		if strings.Contains(string(update.Update), "tool_call_update") {
			misstated[index] = copilotTestUpdate(t, map[string]any{
				"sessionUpdate": "tool_call_update", "toolCallId": "toolu_01Tooling00000000000000001",
				"status": "failed",
			})
			break
		}
	}
	if _, detail := copilotReplayMatches(session.Data, misstated); !strings.Contains(detail, "status") {
		t.Errorf("a replay with a mis-stated outcome = %q, want the status named", detail)
	}
	if _, detail := copilotReplayMatches(session.Data, nil); detail == "" {
		t.Error("an empty replay matched the log")
	}
}

// TestVerifyCopilotLoadDrivesACopiedSessionAndTheControl pins the load arm: the harness is driven
// against a throw-away copy, the installed bytes are untouched, and an unknown-id control that loads
// refuses the verdict.
func TestVerifyCopilotLoadDrivesACopiedSessionAndTheControl(t *testing.T) {
	session := copilotConvertFixture(t)
	home := t.TempDir()
	installed, _, err := InstallCopilotSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	before, err := fileDigest(installed)
	if err != nil {
		t.Fatalf("digesting the installed log: %v", err)
	}
	stubCopilotExecutable(t, "/opt/copilot")
	var calls []copilotLoadOptions
	copiedLog := false
	executables := []string{}
	original := copilotRunLoad
	copilotRunLoad = func(_ context.Context, executable string, opts copilotLoadOptions) (copilotLoadAnswer, error) {
		executables = append(executables, executable)
		calls = append(calls, opts)
		if _, err := os.Stat(filepath.Join(opts.Home, copilotSessionStateSubdir, session.SessionID,
			copilotEventsFileName)); err == nil {
			copiedLog = true
		}
		if opts.SessionID != session.SessionID {
			return copilotLoadAnswer{Initialized: true, ControlRefused: true, ControlError: "not found"},
				nil
		}
		return copilotLoadAnswer{
			Initialized: true, Loaded: true, ControlRefused: true,
			ControlError: "ACP error -32002: Resource not found: Session 0000 not found",
			Version:      copilotTestVersion, Updates: copilotReplayUpdates(t, session),
		}, nil
	}
	defer func() { copilotRunLoad = original }()
	verification := VerifyCopilotLoad(context.Background(), CopilotLoadOptions{
		Home: home, Binary: "copilot", SessionID: session.SessionID, Cwd: "/home/user/code/tooling",
		Directory: session.SessionID, Installed: installed, Timeout: time.Minute,
	})
	if verification.State != VerificationStateVerified {
		t.Fatalf("load = %+v, want verified", verification)
	}
	if len(calls) != 1 {
		t.Fatalf("the check launched %d arm(s), want one", len(calls))
	}
	if executables[0] != "/opt/copilot" || verification.Binary != "/opt/copilot" {
		t.Errorf("load drove %q and reported %q, want the resolved executable",
			executables[0], verification.Binary)
	}
	if calls[0].Home == home {
		t.Error("the load arm drove the harness against the installed home rather than a copy")
	}
	if !copiedLog {
		t.Error("the scratch home held no copied event log")
	}
	after, err := fileDigest(installed)
	if err != nil || after != before {
		t.Errorf("the load check altered the installed log (%s -> %s, err %v)", before, after, err)
	}

	copilotRunLoad = func(context.Context, string, copilotLoadOptions) (copilotLoadAnswer, error) {
		return copilotLoadAnswer{Initialized: true, Loaded: true, ControlRefused: true,
			UpdatesDropped: true}, nil
	}
	dropped := VerifyCopilotLoad(context.Background(), CopilotLoadOptions{
		Home: home, Binary: "copilot", SessionID: session.SessionID, Cwd: t.TempDir(),
		Directory: session.SessionID, Installed: installed,
	})
	if dropped.State == VerificationStateVerified || !strings.Contains(dropped.Detail, "more session updates") {
		t.Errorf("a load with a truncated replay = %+v, want it refused", dropped)
	}

	copilotRunLoad = func(context.Context, string, copilotLoadOptions) (copilotLoadAnswer, error) {
		return copilotLoadAnswer{Initialized: true, Loaded: true, ControlRefused: false}, nil
	}
	refused := VerifyCopilotLoad(context.Background(), CopilotLoadOptions{
		Home: home, Binary: "copilot", SessionID: session.SessionID, Cwd: t.TempDir(),
		Directory: session.SessionID, Installed: installed,
	})
	if refused.State == VerificationStateVerified {
		t.Fatal("a load whose control arm resumed an unknown session verified")
	}
	if !strings.Contains(refused.Detail, "control arm") {
		t.Errorf("detail = %q, want the control arm named", refused.Detail)
	}
}

// TestVerifyCopilotResumeRunsOneTurnAndReportsItsGrowth pins the resume rule: the harness's own result
// record makes the state, its answer is the output, and the session's growth is stated.
func TestVerifyCopilotResumeRunsOneTurnAndReportsItsGrowth(t *testing.T) {
	session := copilotConvertFixture(t)
	home := t.TempDir()
	installed, _, err := InstallCopilotSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	stubCopilotExecutable(t, "/opt/copilot")
	original := copilotRunResume
	ran := ""
	copilotRunResume = func(_ context.Context, executable string, opts CopilotResumeOptions) (copilotResumeAnswer, error) {
		ran = executable
		file, err := os.OpenFile(opts.SessionPath, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return copilotResumeAnswer{}, err
		}
		_, _ = file.WriteString("\n")
		_ = file.Close()
		code := 0
		return copilotResumeAnswer{ExitCode: 0, ResultCode: &code, Completed: true, Assistant: "4"}, nil
	}
	defer func() { copilotRunResume = original }()
	verification := VerifyCopilotResume(context.Background(), CopilotResumeOptions{
		Home: home, Binary: "copilot", SessionID: session.SessionID, SessionPath: installed,
		Prompt: "what was the limit?", Timeout: time.Minute,
	})
	if verification.State != VerificationStateVerified {
		t.Fatalf("resume = %+v, want verified", verification)
	}
	if verification.Output != "4" {
		t.Errorf("output = %q, want the harness's own answer", verification.Output)
	}
	if ran != "/opt/copilot" {
		t.Errorf("resume drove %q, want the resolved executable", ran)
	}
	for _, word := range []string{"COPILOT_HOME=", "/opt/copilot", "--resume", session.SessionID,
		"-p", "what was the limit?"} {
		if !strings.Contains(verification.Command, word) {
			t.Errorf("command = %q, want it to name %q", verification.Command, word)
		}
	}
	if verification.SessionBytesAfter <= verification.SessionBytesBefore {
		t.Errorf("session sizes = %d then %d, want the turn's growth", verification.SessionBytesBefore,
			verification.SessionBytesAfter)
	}
}

// TestVerifyCopilotResumeRefusesAMissingPromptAndAFailedTurn pins the two refusals.
func TestVerifyCopilotResumeRefusesAMissingPromptAndAFailedTurn(t *testing.T) {
	session := copilotConvertFixture(t)
	home := t.TempDir()
	installed, _, err := InstallCopilotSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	stubCopilotExecutable(t, "/opt/copilot")
	original := copilotRunResume
	launched := 0
	copilotRunResume = func(context.Context, string, CopilotResumeOptions) (copilotResumeAnswer, error) {
		launched++
		return copilotResumeAnswer{ExitCode: 1, Diagnostics: "not logged in"}, nil
	}
	defer func() { copilotRunResume = original }()
	missing := VerifyCopilotResume(context.Background(), CopilotResumeOptions{
		Home: home, Binary: "copilot", SessionID: session.SessionID, SessionPath: installed,
	})
	if missing.State == VerificationStateVerified || launched != 0 {
		t.Errorf("a resume check without a prompt = %+v (launched %d)", missing, launched)
	}
	failed := VerifyCopilotResume(context.Background(), CopilotResumeOptions{
		Home: home, Binary: "copilot", SessionID: session.SessionID, SessionPath: installed,
		Prompt: "go",
	})
	if failed.State == VerificationStateVerified {
		t.Fatalf("resume = %+v, want a failed turn refused", failed)
	}
	if !strings.Contains(failed.Detail, "not logged in") {
		t.Errorf("detail = %q, want the harness's own diagnostics", failed.Detail)
	}
}

// TestVerifyCopilotChecksResolveTheBinaryAndRefuseAMissingOne pins the resolution seam: a missing
// binary is a stated refusal, and a present one is reported as the path the check runs.
func TestVerifyCopilotChecksResolveTheBinaryAndRefuseAMissingOne(t *testing.T) {
	session := copilotConvertFixture(t)
	home := t.TempDir()
	installed, _, err := InstallCopilotSession(session, home)
	if err != nil {
		t.Fatalf("installing: %v", err)
	}
	originalLookup := copilotExecutableLookup
	copilotExecutableLookup = func(string) (string, error) { return "", os.ErrNotExist }
	defer func() { copilotExecutableLookup = originalLookup }()
	load := VerifyCopilotLoad(context.Background(), CopilotLoadOptions{
		Home: home, SessionID: session.SessionID, Directory: session.SessionID, Installed: installed,
		Cwd: t.TempDir(),
	})
	if load.State == VerificationStateVerified || !strings.Contains(load.Detail, "not on PATH") {
		t.Errorf("load without a binary = %+v, want a stated refusal", load)
	}
	resume := VerifyCopilotResume(context.Background(), CopilotResumeOptions{
		Home: home, SessionID: session.SessionID, SessionPath: installed, Prompt: "go",
	})
	if resume.State == VerificationStateVerified || !strings.Contains(resume.Detail, "not on PATH") {
		t.Errorf("resume without a binary = %+v, want a stated refusal", resume)
	}
}

// TestCopilotReplayComparesAFailedResultOutput pins the failed-output arm: a non-zero exit is not a
// reason to skip the recorded output, so the replay has to answer the same bytes.
func TestCopilotReplayComparesAFailedResultOutput(t *testing.T) {
	conversation := testConversation(
		Message{Ordinal: 0, Role: "user", Content: "go", Dialogue: "go", DialogueProjected: true},
		Message{Ordinal: 1, Role: "assistant", Dialogue: "call", DialogueProjected: true,
			ToolCalls: []ToolCall{{ToolUseID: "call_failed", Name: "shell", InputJSON: `{}`}}},
		Message{Ordinal: 2, Role: "user",
			ToolResults: []ToolResult{{ToolUseID: "call_failed", ContentRaw: "permission denied",
				Status: "errored"}}},
	)
	session, err := ConvertToCopilotSession(conversation, CopilotTargetOptions{Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	updates := copilotReplayUpdates(t, session)
	counts, detail := copilotReplayMatches(session.Data, updates)
	if detail != "" {
		t.Fatalf("the matching failed-result replay was refused: %s", detail)
	}
	if counts.failedOutputsOmitted != 0 {
		t.Errorf("a replayed failed output was reported omitted: %+v", counts)
	}
	// Measured on 1.0.125: a failed completion replayed as its status alone omits the logged text.
	// That is counted and disclosed, not treated as a mismatch.
	omitted := append([]acpSessionUpdate(nil), updates...)
	for index, update := range omitted {
		if !strings.Contains(string(update.Update), `"status":"failed"`) {
			continue
		}
		omitted[index] = copilotTestUpdate(t, map[string]any{
			"sessionUpdate": "tool_call_update", "toolCallId": "call_failed", "status": "failed",
		})
	}
	counts, detail = copilotReplayMatches(session.Data, omitted)
	if detail != "" || counts.failedOutputsOmitted != 1 {
		t.Errorf("a status-only failed replay = %q, %+v, want the omission counted", detail, counts)
	}
	updates = append([]acpSessionUpdate(nil), updates...)
	for index, update := range updates {
		if !strings.Contains(string(update.Update), `"status":"failed"`) {
			continue
		}
		updates[index] = copilotTestUpdate(t, map[string]any{
			"sessionUpdate": "tool_call_update", "toolCallId": "call_failed", "status": "failed",
			"rawOutput": map[string]any{"content": "invented"},
		})
	}
	if _, detail := copilotReplayMatches(session.Data, updates); !strings.Contains(detail, "output") {
		t.Errorf("a replay with a different failed output = %q, want the output named", detail)
	}
}
