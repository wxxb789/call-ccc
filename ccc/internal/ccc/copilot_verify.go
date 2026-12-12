package ccc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// CopilotBinaryDefault is the executable a Copilot CLI target is probed and resumed with when the
// caller named none.
const CopilotBinaryDefault = "copilot"

// copilotVersionPattern reads the harness version out of `copilot --version`, which prints
// `GitHub Copilot CLI 1.0.125.` followed by its update hint.
var copilotVersionPattern = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?`)

// copilotACPUnknownSession is the JSON-RPC error code Copilot CLI 1.0.125 answers for a `session/load`
// naming no session ("Resource not found: Session <id> not found").
const copilotACPUnknownSession = -32002

// ProbeCopilotBinary finds the harness executable and asks it for its version. A missing binary is an
// answer, not an error: a conversion can still be written and checked structurally.
func ProbeCopilotBinary(ctx context.Context, binary string) harnessProbe {
	return probeBinary(ctx, binary, CopilotBinaryDefault, func(output string) string {
		return copilotVersionPattern.FindString(output)
	}, func(path, output string) string {
		return fmt.Sprintf("%s --version printed no version: %s", path, summariseText(output, 120))
	})
}

// copilotLoadEnvDenied are the variables the offline load arm removes: each can carry a credential or
// point the harness at a model, and the load's promise is that its own loader replays the session
// without a model turn. The user's stored login is not read from here and not copied.
var copilotLoadEnvDenied = []string{
	"GH_TOKEN", "GITHUB_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_ENTERPRISE_TOKEN",
	"COPILOT_GITHUB_TOKEN", "COPILOT_ALLOW_ALL", "COPILOT_ASSISTED_APPROVAL",
	"COPILOT_PROVIDERS_CONFIG",
	"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID",
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
	"AZURE_OPENAI_API_KEY", "AZURE_OPENAI_ENDPOINT", "AZURE_OPENAI_AD_TOKEN",
	"GOOGLE_API_KEY", "GEMINI_API_KEY", "GOOGLE_APPLICATION_CREDENTIALS",
	"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
}

func copilotLoadEnvironment(home string) []string {
	return childEnvironment(home, copilotHomeEnv, copilotLoadEnvDenied, map[string]string{
		"COPILOT_AUTO_UPDATE": "false",
	})
}

func copilotResumeEnvironment(home string) []string {
	return childEnvironment(home, copilotHomeEnv, nil, nil)
}

type copilotLoadOptions struct {
	Home       string
	SessionID  string
	Cwd        string
	ProcessDir string
	Timeout    time.Duration
	Stderr     io.Writer
}

type copilotLoadAnswer struct {
	Initialized    bool
	Loaded         bool
	ControlRefused bool
	ControlError   string
	Updates        []acpSessionUpdate
	UpdatesDropped bool
	Version        string
	Diagnostics    string
}

// copilotRunLoad is the seam the load verification drives the harness through. copilotExecutableLookup
// is the seam the checks find the target harness through, so a test can name a path instead of standing
// or falling on the host's PATH.
var copilotRunLoad = runCopilotLoad

var copilotExecutableLookup = resolveTargetExecutable

func runCopilotLoad(ctx context.Context, executable string, opts copilotLoadOptions) (copilotLoadAnswer, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = copilotLoadTimeout
	}
	answer := copilotLoadAnswer{}
	diagnostics, waitErr, callErr := runACPProcess(ctx, acpProcessOptions{
		Executable: executable,
		Args:       []string{"--acp", "--no-auto-update"},
		Dir:        opts.ProcessDir,
		Env:        copilotLoadEnvironment(opts.Home),
		Timeout:    timeout,
		Stderr:     opts.Stderr,
	}, func(client *acpClient) error {
		defer func() {
			answer.Updates = client.updates
			answer.UpdatesDropped = client.updateDropped
		}()
		result, err := client.call("initialize", map[string]any{
			"protocolVersion": 1, "clientCapabilities": map[string]any{},
		})
		if err != nil {
			return err
		}
		answer.Initialized = true
		var initialized struct {
			AgentInfo struct {
				Version string `json:"version"`
			} `json:"agentInfo"`
		}
		if err := json.Unmarshal(result, &initialized); err == nil {
			answer.Version = initialized.AgentInfo.Version
		}
		_, err = client.call("session/load", map[string]any{
			"sessionId":  "00000000-0000-4000-8000-000000000000",
			"cwd":        opts.Cwd,
			"mcpServers": []any{},
		})
		var rpcError *acpRPCError
		switch {
		case err == nil:
			answer.ControlRefused = false
			return nil
		case errors.As(err, &rpcError):
			answer.ControlError = rpcError.Error()
			answer.ControlRefused = rpcError.Code == copilotACPUnknownSession ||
				strings.Contains(strings.ToLower(rpcError.Message), "not found")
		default:
			return err
		}
		if !answer.ControlRefused {
			return nil
		}
		if _, err := client.call("session/load", map[string]any{
			"sessionId": opts.SessionID, "cwd": opts.Cwd, "mcpServers": []any{},
		}); err != nil {
			return err
		}
		answer.Loaded = true
		return nil
	})
	answer.Diagnostics = diagnostics
	if callErr != nil {
		return answer, callErr
	}
	// Measured: Copilot CLI 1.0.125's ACP server exits nonzero when its transport closes after the
	// requests it answered, so the exit status is only an error when no load completed.
	if waitErr != nil && !(answer.Loaded && answer.ControlRefused) {
		return answer, fmt.Errorf("the harness exited: %w", waitErr)
	}
	return answer, nil
}

// copilotLoadTimeout bounds one load check arm. Measured on 1.0.125: the ACP server boots and answers
// session/load in under five seconds.
const copilotLoadTimeout = 90 * time.Second

// copilotResumeTimeout bounds one real resume turn: a model call in the caller's own session.
const copilotResumeTimeout = 5 * time.Minute

type CopilotLoadOptions struct {
	Home      string
	Binary    string
	SessionID string
	Cwd       string
	Directory string
	Installed string
	Timeout   time.Duration
	Stderr    io.Writer
}

// VerifyCopilotLoad asks the harness's own ACP loader to load the installed session, with no
// credentials in its environment, and requires the same request for an unknown id to be the harness's
// own not-found refusal. The loader runs against a throw-away copy of the installed bytes.
func VerifyCopilotLoad(ctx context.Context, opts CopilotLoadOptions) LoadVerification {
	verification := LoadVerification{
		State:     VerificationStateNotVerified,
		Method:    loadMethodCopilot,
		SessionID: opts.SessionID,
		Path:      opts.Installed,
		Cwd:       opts.Cwd,
	}
	binary := opts.Binary
	if strings.TrimSpace(binary) == "" {
		binary = CopilotBinaryDefault
	}
	path, err := copilotExecutableLookup(binary)
	if err != nil {
		verification.Detail = fmt.Sprintf(
			"%s is not on PATH, so the installed session's native load could not be verified", binary)
		return verification
	}
	verification.Binary = path
	installed := opts.Installed
	if strings.TrimSpace(installed) == "" {
		installed = copilotEventsPath(opts.Home, opts.Directory)
		verification.Path = installed
	}
	before, err := fileDigest(installed)
	if err != nil {
		verification.Detail = "the installed session could not be digested: " + err.Error()
		return verification
	}
	data, err := os.ReadFile(installed)
	if err != nil {
		verification.Detail = "the installed session could not be read: " + err.Error()
		return verification
	}
	scratch, err := os.MkdirTemp("", "ccc-copilot-load-")
	if err != nil {
		verification.Detail = "creating a scratch data directory: " + err.Error()
		return verification
	}
	defer os.RemoveAll(scratch)
	directory := filepath.Join(scratch, copilotSessionStateSubdir, opts.Directory)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		verification.Detail = "creating the scratch session directory: " + err.Error()
		return verification
	}
	if err := os.WriteFile(filepath.Join(directory, copilotEventsFileName), data, 0o600); err != nil {
		verification.Detail = "copying the installed session: " + err.Error()
		return verification
	}
	loadedAt := time.Now().UTC()
	workspace, err := copilotWorkspaceBytes(copilotWorkspace{
		ID: opts.SessionID, Cwd: opts.Cwd, ClientName: "ccc", LastClientName: "ccc",
		CreatedAt: loadedAt, UpdatedAt: loadedAt,
	})
	if err != nil {
		verification.Detail = "rendering the scratch workspace metadata: " + err.Error()
		return verification
	}
	if err := os.WriteFile(filepath.Join(directory, copilotWorkspaceFileName), workspace, 0o600); err != nil {
		verification.Detail = "writing the scratch workspace metadata: " + err.Error()
		return verification
	}
	loadCwd := opts.Cwd
	cwdSubstituted := false
	if info, err := os.Stat(loadCwd); err != nil || !info.IsDir() {
		loadCwd = scratch
		cwdSubstituted = true
	}
	answer, err := copilotRunLoad(ctx, path, copilotLoadOptions{
		Home: scratch, SessionID: opts.SessionID, Cwd: loadCwd, ProcessDir: scratch,
		Timeout: opts.Timeout, Stderr: opts.Stderr,
	})
	if err != nil {
		verification.Detail = "the harness's ACP loader answered an error: " + err.Error()
		return verification
	}
	if !answer.Initialized {
		verification.Detail = "the harness never initialized its ACP interface"
		return verification
	}
	if !answer.ControlRefused {
		verification.Detail = "the control arm loaded an unknown session id, so an accepted load is " +
			"not evidence"
		return verification
	}
	if !answer.Loaded {
		verification.Detail = "the harness initialized but did not load the installed session"
		return verification
	}
	if answer.UpdatesDropped {
		verification.Detail = "the loader replayed more session updates than this check keeps, so the " +
			"replay cannot be compared exactly"
		return verification
	}
	replayed, detail := copilotReplayMatches(data, answer.Updates)
	if detail != "" {
		verification.Detail = detail
		return verification
	}
	after, err := fileDigest(installed)
	if err != nil {
		verification.Detail = "the installed session could not be digested after the load: " + err.Error()
		return verification
	}
	if after != before {
		verification.Detail = "the load arm altered the installed session's bytes"
		return verification
	}
	verification.State = VerificationStateVerified
	verification.Detail = fmt.Sprintf(
		"the harness's own ACP loader (session/load) replayed %d dialogue record(s), %d tool call(s) "+
			"and %d completion(s); the unknown-id control was refused with: %s",
		replayed.dialogue, replayed.calls, replayed.completions, summariseText(answer.ControlError, 200))
	if answer.Version != "" {
		verification.BinaryVersion = answer.Version
	}
	if replayed.failedOutputsOmitted > 0 {
		verification.Detail += fmt.Sprintf(
			"; the loader replayed %d failed completion(s) without their recorded output, which the log "+
				"retains", replayed.failedOutputsOmitted)
	}
	if cwdSubstituted {
		verification.Detail += fmt.Sprintf(
			"; the loader ran with %s as its working directory because the session's recorded directory "+
				"does not exist on this host", scratch)
	}
	return verification
}

type copilotReplayCounts struct {
	dialogue             int
	calls                int
	completions          int
	failedOutputsOmitted int
}

// copilotReplayMatches compares the conversation this build wrote with what the harness's own loader
// replayed: every written text and every call/completion relationship must be there. The comparison is
// exact on texts and on each completion's output, because the replay is the harness reading this
// writer's own records rather than a model turn.
func copilotReplayMatches(data []byte, updates []acpSessionUpdate) (copilotReplayCounts, string) {
	var counts copilotReplayCounts
	expectedDialogue := 0
	userTexts := map[string]int{}
	assistantTexts := map[string]int{}
	type completion struct {
		success bool
		content string
	}
	completions := map[string]completion{}
	calls := map[string]bool{}
	for _, record := range copilotDecodedRecords(data) {
		switch record.Type {
		case copilotUserMessageRecord:
			var body copilotUserMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				continue
			}
			if body.Content != "" {
				userTexts[body.Content]++
				expectedDialogue++
			}
		case copilotAssistantMessageRecord:
			var body copilotAssistantMessage
			if err := json.Unmarshal(record.Data, &body); err != nil {
				continue
			}
			if body.Content != "" {
				assistantTexts[body.Content]++
				expectedDialogue++
			}
			for _, request := range body.ToolRequests {
				calls[request.ToolCallID] = true
			}
		case copilotToolExecutionDone:
			var body copilotToolExecutionComplete
			if err := json.Unmarshal(record.Data, &body); err != nil {
				continue
			}
			completions[body.ToolCallID] = completion{success: body.Success, content: body.Result.Content}
		}
	}
	seenCalls := map[string]bool{}
	seenCompletions := map[string]bool{}
	for _, update := range updates {
		var body struct {
			SessionUpdate string          `json:"sessionUpdate"`
			Content       json.RawMessage `json:"content"`
			ToolCallID    string          `json:"toolCallId"`
			Status        string          `json:"status"`
			RawOutput     struct {
				Content string `json:"content"`
			} `json:"rawOutput"`
		}
		if err := json.Unmarshal(update.Update, &body); err != nil {
			continue
		}
		var chunk struct {
			Text string `json:"text"`
		}
		if len(body.Content) > 0 {
			_ = json.Unmarshal(body.Content, &chunk)
		}
		switch body.SessionUpdate {
		case "user_message_chunk":
			if chunk.Text != "" {
				userTexts[chunk.Text]--
			}
		case "agent_message_chunk":
			if chunk.Text != "" {
				assistantTexts[chunk.Text]--
			}
		case "tool_call":
			seenCalls[body.ToolCallID] = true
		case "tool_call_update":
			wanted, ok := completions[body.ToolCallID]
			if !ok {
				continue
			}
			wantStatus := "completed"
			if !wanted.success {
				wantStatus = "failed"
			}
			if body.Status != wantStatus {
				return counts, fmt.Sprintf("the harness replayed tool call %q with status %q, and the log "+
					"records %q", body.ToolCallID, body.Status, wantStatus)
			}
			if wanted.content != "" && body.RawOutput.Content != wanted.content {
				// Measured on 1.0.125: a failed completion is replayed as its status alone, with no
				// output member. Its recorded text is retained in the log and reported as a narrowing;
				// any other difference is still a mismatch.
				if !wanted.success && strings.TrimSpace(body.RawOutput.Content) == "" {
					counts.failedOutputsOmitted++
				} else {
					return counts, fmt.Sprintf("the harness replayed tool call %q's output as %q, and "+
						"the log records %q", body.ToolCallID,
						summariseText(body.RawOutput.Content, 120), summariseText(wanted.content, 120))
				}
			}
			seenCompletions[body.ToolCallID] = true
			counts.completions++
		}
	}
	for text, left := range userTexts {
		if left != 0 {
			return counts, fmt.Sprintf("the harness replayed a different number of user messages "+
				"holding %q (%d beyond the log's own count)", summariseText(text, 120), absInt(left))
		}
	}
	for text, left := range assistantTexts {
		if left != 0 {
			return counts, fmt.Sprintf("the harness replayed a different number of assistant messages "+
				"holding %q (%d beyond the log's own count)", summariseText(text, 120), absInt(left))
		}
	}
	for id := range calls {
		if !seenCalls[id] {
			return counts, fmt.Sprintf("the harness replayed no tool call for the log's call %q", id)
		}
		counts.calls++
	}
	for id := range completions {
		if !seenCompletions[id] {
			return counts, fmt.Sprintf("the harness replayed no completion for the log's call %q "+
				"(updates: %s)", id, copilotUpdateNames(updates))
		}
		if !seenCalls[id] {
			return counts, fmt.Sprintf("the harness replayed completion %q without its call", id)
		}
	}
	counts.dialogue = expectedDialogue
	return counts, ""
}

// copilotUpdateNames names the replay's own update kinds, so a mismatch says what the harness sent
// beside what the log holds.
func copilotUpdateNames(updates []acpSessionUpdate) string {
	names := make([]string, 0, len(updates))
	for _, update := range updates {
		var body struct {
			SessionUpdate string `json:"sessionUpdate"`
		}
		if err := json.Unmarshal(update.Update, &body); err == nil && body.SessionUpdate != "" {
			names = append(names, body.SessionUpdate)
		}
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ",")
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

type CopilotResumeOptions struct {
	Home        string
	Binary      string
	SessionID   string
	Cwd         string
	SessionPath string
	Prompt      string
	Timeout     time.Duration
	Stderr      io.Writer
}

type copilotResumeAnswer struct {
	ExitCode    int
	ResultCode  *int
	Assistant   string
	Diagnostics string
	Completed   bool
}

// copilotRunResume is the seam the resume verification drives the harness through.
var copilotRunResume = runCopilotResume

func runCopilotResume(ctx context.Context, executable string, opts CopilotResumeOptions) (copilotResumeAnswer, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = copilotResumeTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(runCtx, executable,
		"--resume", opts.SessionID, "-p", opts.Prompt, "--output-format", "json", "--no-auto-update")
	if dir := opts.Cwd; strings.TrimSpace(dir) != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			command.Dir = dir
		}
	}
	command.Env = copilotResumeEnvironment(opts.Home)
	answerBuffer := newBoundedBuffer(harnessOutputMax)
	diagnostics := newBoundedBuffer(harnessDiagnosticsMax)
	if opts.Stderr != nil {
		command.Stderr = io.MultiWriter(diagnostics, opts.Stderr)
	} else {
		command.Stderr = diagnostics
	}
	command.Stdout = answerBuffer
	err := command.Run()
	answer := copilotResumeAnswer{Diagnostics: diagnostics.String()}
	if command.ProcessState != nil {
		answer.ExitCode = command.ProcessState.ExitCode()
	} else {
		answer.ExitCode = -1
	}
	assistant := strings.Builder{}
	scanner := bufio.NewScanner(bytes.NewReader([]byte(answerBuffer.String())))
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var record struct {
			Type     string          `json:"type"`
			Data     json.RawMessage `json:"data"`
			ExitCode *int            `json:"exitCode"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			continue
		}
		switch record.Type {
		case copilotAssistantMessageRecord:
			var body copilotAssistantMessage
			if err := json.Unmarshal(record.Data, &body); err == nil && body.Content != "" {
				assistant.WriteString(body.Content)
			}
		case "result":
			// A `result` record carries its exit code at the record's top level; an older shape held
			// it in `data`, which is read as the fallback.
			code := 0
			if record.ExitCode != nil {
				code = *record.ExitCode
			} else if len(record.Data) > 0 {
				var body struct {
					ExitCode int `json:"exitCode"`
				}
				if err := json.Unmarshal(record.Data, &body); err == nil {
					code = body.ExitCode
				}
			}
			answer.ResultCode = &code
			answer.Completed = code == 0
		}
	}
	answer.Assistant = assistant.String()
	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return answer, fmt.Errorf("timed out after %s", timeout)
	}
	return answer, err
}

// VerifyCopilotResume runs one fresh turn through the invoking command and requires the harness's own
// result record, a completed exit, and the session's growth. It is the only level that proves the
// installed session is resumable.
func VerifyCopilotResume(ctx context.Context, opts CopilotResumeOptions) ResumeVerification {
	verification := ResumeVerification{State: VerificationStateNotVerified, Method: resumeMethodCopilot}
	binary := opts.Binary
	if strings.TrimSpace(binary) == "" {
		binary = CopilotBinaryDefault
	}
	if strings.TrimSpace(opts.Prompt) == "" {
		verification.Detail = "a resume verification runs one turn, so it needs a prompt"
		return verification
	}
	path, err := copilotExecutableLookup(binary)
	if err != nil {
		verification.Detail = fmt.Sprintf(
			"%s is not on PATH, so no turn could be run in the installed session", binary)
		return verification
	}
	_, arguments := copilotResumeArguments(opts.SessionID, opts.Prompt)
	verification.Command = renderInvocation(append([]string{path}, arguments...),
		map[string]string{copilotHomeEnv: opts.Home}, opts.Cwd)
	before, err := os.Stat(opts.SessionPath)
	if err != nil {
		verification.Detail = "the installed session could not be sized: " + err.Error()
		return verification
	}
	answer, err := copilotRunResume(ctx, path, opts)
	exit := answer.ExitCode
	verification.ExitCode = &exit
	verification.SessionBytesBefore = before.Size()
	if after, statErr := os.Stat(opts.SessionPath); statErr == nil {
		verification.SessionBytesAfter = after.Size()
	}
	if err != nil {
		verification.Detail = "the harness's resume turn failed: " + err.Error()
		if diag := summariseText(answer.Diagnostics, 240); diag != "" {
			verification.Detail += ": " + diag
		}
		return verification
	}
	if answer.ExitCode != 0 || !answer.Completed {
		verification.Detail = fmt.Sprintf("the harness ended the turn with exit code %d", answer.ExitCode)
		if answer.ResultCode != nil {
			verification.Detail = fmt.Sprintf("the harness's own result record says exit code %d",
				*answer.ResultCode)
		}
		if diag := summariseText(answer.Diagnostics, 240); diag != "" {
			verification.Detail += ": " + diag
		}
		return verification
	}
	if verification.SessionBytesAfter <= verification.SessionBytesBefore {
		verification.Detail = "the turn was not persisted: the installed session did not grow"
		return verification
	}
	verification.State = VerificationStateVerified
	verification.Output = answer.Assistant
	verification.Detail = fmt.Sprintf(
		"the harness resumed the session and completed a turn (result exit code 0; the session went "+
			"from %d to %d bytes)", verification.SessionBytesBefore, verification.SessionBytesAfter)
	return verification
}

// copilotResumeArguments is the printed resume vector: the interactive command a caller pastes, and
// the one-turn form the exec field carries. The prompt is placed behind `-p` as its own word.
func copilotResumeArguments(sessionID, prompt string) ([]string, []string) {
	if prompt == "" {
		return []string{"--resume", sessionID}, nil
	}
	return []string{"--resume", sessionID},
		[]string{"--resume", sessionID, "-p", prompt}
}
