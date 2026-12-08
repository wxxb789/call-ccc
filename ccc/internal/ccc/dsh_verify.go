package ccc

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DSHBinaryDefault is the executable a DeepSeek Harness target is probed and resumed with when the
// caller named none. A checkout that is not on PATH is named with --target-binary; no host-specific
// path is baked into the build.
const DSHBinaryDefault = "dsh"

// dshHomeEnv is the environment variable that selects the harness's data directory.
const dshHomeEnv = "DSH_HOME"

// dshProfileACP is the installed profile that serves the harness's Agent Client Protocol interface:
// the only shipped interface of DSH 0.1.2-alpha.4 that resumes a named session and runs a turn in it
// without an interactive terminal.
const dshProfileACP = "acp"

// dshACPProtocolVersion is the ACP protocol version this client asks for.
const dshACPProtocolVersion = 1

// dshVersionPattern reads the harness version out of `dsh --version`, which prints `0.1.2-alpha.4`.
var dshVersionPattern = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*)?`)

// ProbeDSHBinary finds the harness executable and asks it for its version. A missing binary is an
// answer, not an error: a conversion can still be written and checked structurally.
func ProbeDSHBinary(ctx context.Context, binary string) harnessProbe {
	return probeBinary(ctx, binary, DSHBinaryDefault, func(output string) string {
		return dshVersionPattern.FindString(output)
	}, func(path, output string) string {
		return fmt.Sprintf("%s --version printed no version: %s", path, summariseText(output, 120))
	})
}

// dshLoadEnvDenied are the variables the load check removes before it starts the harness: each one can
// point a run at a model or carry model credentials, and the load check's promise is that the harness
// resolves the installed session without a model turn. The list is the harness's own provider catalog's
// ambient names; a credential a workspace .env still supplies is why the check also starts the process
// outside the source workspace.
var dshLoadEnvDenied = []string{
	"DEEPSEEK_API_KEY", "DEEPSEEK_BASE_URL", "DEEPSEEK_SEARCH_API_KEY", "DEEPSEEK_SEARCH_BASE_URL",
	"OPENAI_API_KEY", "OPENAI_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL",
	"GEMINI_API_KEY", "GOOGLE_API_KEY", "AZURE_OPENAI_API_KEY", "OPENROUTER_API_KEY",
	"MISTRAL_API_KEY", "GROQ_API_KEY", "XAI_API_KEY", "AWS_ACCESS_KEY_ID",
	"AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE",
}

// dshTelemetryEnvironment keeps telemetry and session-log delivery out of every check: they must not
// leave the machine a conversion runs on.
func dshTelemetryEnvironment(home string) []string {
	return childEnvironment(home, dshHomeEnv, nil, map[string]string{
		"DSH_TELEMETRY_DISABLED": "1",
		"DSH_TELEMETRY_MODE":     "DISABLED",
	})
}

// dshLoadEnvironment is the caller's environment with the model-reaching names removed, the harness's
// data directory selected, and telemetry off.
func dshLoadEnvironment(home string) []string {
	return childEnvironment(home, dshHomeEnv, dshLoadEnvDenied, map[string]string{
		"DSH_TELEMETRY_DISABLED": "1",
		"DSH_TELEMETRY_MODE":     "DISABLED",
	})
}

// dshACPClient speaks the ACP JSON-RPC framing this client needs: one JSON object per line, requests
// carrying an id, and notifications collected while a response is awaited. One goroutine owns the
// stream so a check can stop waiting when its deadline fires even if a grandchild keeps the pipe open.
type dshACPClient struct {
	ctx       context.Context
	messages  chan dshACPMessage
	done      chan struct{}
	scanErr   error
	writer    io.Writer
	mu        sync.Mutex
	nextID    int64
	assistant strings.Builder
	// assistantLimit bounds the assistant text a check retains.
	assistantLimit int
}

func newDSHACPClient(ctx context.Context, reader io.Reader, writer io.Writer) *dshACPClient {
	client := &dshACPClient{
		ctx: ctx, messages: make(chan dshACPMessage, 64), done: make(chan struct{}),
		writer: writer, assistantLimit: 1 << 20,
	}
	go func() {
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
		defer close(client.messages)
		defer close(client.done)
		for scanner.Scan() {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var message dshACPMessage
			if err := json.Unmarshal(line, &message); err != nil {
				continue
			}
			select {
			case client.messages <- message:
			case <-ctx.Done():
				return
			}
		}
		client.scanErr = scanner.Err()
	}()
	return client
}

// dshACPRPCError is a JSON-RPC error answer. Message is the harness's own words, which a report quotes.
type dshACPRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e dshACPRPCError) Error() string {
	return fmt.Sprintf("ACP error %d: %s", e.Code, e.Message)
}

type dshACPMessage struct {
	ID     *json.RawMessage `json:"id"`
	Method string           `json:"method"`
	Result json.RawMessage  `json:"result"`
	Error  *dshACPRPCError  `json:"error"`
	Params json.RawMessage  `json:"params"`
}

// call sends one request and answers its result, collecting session notifications until the matching
// response arrives.
func (c *dshACPClient) call(method string, params any) (json.RawMessage, error) {
	c.nextID++
	id := c.nextID
	request := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	if err := c.write(append(encoded, '\n')); err != nil {
		return nil, fmt.Errorf("writing the %s request: %w", method, err)
	}
	for {
		select {
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		case message, open := <-c.messages:
			if !open {
				if c.scanErr != nil {
					return nil, fmt.Errorf("reading the %s answer: %w", method, c.scanErr)
				}
				return nil, fmt.Errorf("the harness closed its output before answering %s", method)
			}
			if message.ID == nil {
				c.collectNotification(message)
				continue
			}
			if message.Method != "" {
				c.answerRequest(*message.ID, message.Method)
				continue
			}
			if string(*message.ID) != strconv.FormatInt(id, 10) {
				continue
			}
			if message.Error != nil {
				return nil, message.Error
			}
			if len(message.Result) == 0 {
				return nil, errors.New("the harness answered no result")
			}
			return message.Result, nil
		}
	}
}

// write sends one protocol line, serialised with answers this reader sends for the server's own
// requests.
func (c *dshACPClient) write(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.writer.Write(line)
	return err
}

// answerRequest answers a request the harness sends the client. The only one this client's checks can
// receive is a permission prompt; approving it would let a check's turn run a tool the caller never
// approved, and ignoring it would hold the turn until its deadline, so it is declined.
func (c *dshACPClient) answerRequest(id json.RawMessage, method string) {
	var result any
	if method == "session/request_permission" {
		result = map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	}
	response := map[string]any{"jsonrpc": "2.0", "id": id}
	if result == nil {
		response["error"] = map[string]any{"code": -32601, "message": "the client does not implement " + method}
	} else {
		response["result"] = result
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return
	}
	_ = c.write(append(encoded, '\n'))
}

// waitForReader waits for the stream's owner to finish, so the process can be reaped without racing a
// scanner that still reads its pipe.
func (c *dshACPClient) waitForReader() {
	<-c.done
}

// collectNotification keeps the assistant text a turn streams; every other notification is ignored.
func (c *dshACPClient) collectNotification(message dshACPMessage) {
	if message.Method != "session/update" {
		return
	}
	var update struct {
		Update struct {
			SessionUpdate string `json:"sessionUpdate"`
			Content       struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	if err := json.Unmarshal(message.Params, &update); err != nil {
		return
	}
	if update.Update.SessionUpdate != "agent_message_chunk" || update.Update.Content.Type != "text" {
		return
	}
	if c.assistant.Len()+len(update.Update.Content.Text) > c.assistantLimit {
		return
	}
	c.assistant.WriteString(update.Update.Content.Text)
}

// dshACPOptions configures one protocol session against the harness.
type dshACPOptions struct {
	Home string
	// Cwd is the workspace the resume request names; ProcessDir is where the harness process runs,
	// which is what decides whether its launcher reads the workspace's .env file.
	Cwd         string
	ProcessDir  string
	SessionID   string
	Prompt      string
	Environment []string
	Timeout     time.Duration
	Stderr      io.Writer
}

// dshACPAnswer is what one protocol session established, in the verification's own vocabulary.
type dshACPAnswer struct {
	Initialized bool
	Resumed     bool
	StopReason  string
	Assistant   string
	Diagnostics string
}

// dshRunACPSession is the seam the two verifications drive the harness through. A test can replace it
// to pin what each check makes of the harness's answer; the default runs the real protocol.
var dshRunACPSession = runDSHACPSession

// dshExecutableLookup is the lookup both checks find the harness with; a test answers it so a case can
// pin what a check makes of the harness's answer on a host that has no harness installed.
var dshExecutableLookup = resolveTargetExecutable

// runDSHACPSession boots the ACP profile in the session's own working directory, resumes the named
// session, and runs the turn when a prompt was given.
func runDSHACPSession(ctx context.Context, executable string, opts dshACPOptions) (dshACPAnswer, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = dshLoadTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(runCtx, executable, "--profile", dshProfileACP)
	processDir := opts.ProcessDir
	if strings.TrimSpace(processDir) == "" {
		processDir = opts.Cwd
	}
	if dir := processDir; strings.TrimSpace(dir) != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			command.Dir = dir
		}
	}
	environment := opts.Environment
	if environment == nil {
		environment = dshTelemetryEnvironment(opts.Home)
	}
	command.Env = environment
	stdin, err := command.StdinPipe()
	if err != nil {
		return dshACPAnswer{}, fmt.Errorf("opening the harness's input: %w", err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return dshACPAnswer{}, fmt.Errorf("opening the harness's output: %w", err)
	}
	diagnostics := newBoundedBuffer(harnessDiagnosticsMax)
	if opts.Stderr != nil {
		command.Stderr = io.MultiWriter(diagnostics, opts.Stderr)
	} else {
		command.Stderr = diagnostics
	}
	if err := command.Start(); err != nil {
		return dshACPAnswer{}, fmt.Errorf("starting %s: %w", executable, err)
	}
	client := newDSHACPClient(runCtx, stdout, stdin)
	answer := dshACPAnswer{}
	var callErr error
	if _, err := client.call("initialize", map[string]any{
		"protocolVersion": dshACPProtocolVersion, "clientCapabilities": map[string]any{},
	}); err != nil {
		callErr = err
	} else {
		answer.Initialized = true
	}
	if callErr == nil && opts.SessionID != "" {
		if _, err := client.call("session/resume", map[string]any{
			"sessionId": opts.SessionID, "cwd": opts.Cwd, "mcpServers": []any{},
		}); err != nil {
			callErr = err
		} else {
			answer.Resumed = true
			if opts.Prompt != "" {
				result, err := client.call("session/prompt", map[string]any{
					"sessionId": opts.SessionID,
					"prompt":    []any{map[string]any{"type": "text", "text": opts.Prompt}},
				})
				if err != nil {
					callErr = err
				} else {
					var promptResult struct {
						StopReason string `json:"stopReason"`
					}
					if err := json.Unmarshal(result, &promptResult); err != nil {
						callErr = fmt.Errorf("the harness's prompt answer is not a result document: %w", err)
					} else {
						answer.StopReason = promptResult.StopReason
					}
				}
			}
		}
	}
	answer.Assistant = client.assistant.String()
	answer.Diagnostics = diagnostics.String()
	_ = stdin.Close()
	_ = stdout.Close()
	client.waitForReader()
	waitErr := waitForHarnessExit(command)
	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return answer, fmt.Errorf("timed out after %s", timeout)
	}
	if callErr != nil {
		return answer, callErr
	}
	if waitErr != nil {
		return answer, fmt.Errorf("the harness exited: %w", waitErr)
	}
	return answer, nil
}

// waitForHarnessExit waits for the harness to exit after its input closed, killing it when it does not:
// a harness that holds its own children open must not hold a check past its own deadline.
func waitForHarnessExit(command *exec.Cmd) error {
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		_ = command.Process.Kill()
		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			return errors.New("the harness did not exit after its input closed")
		}
	}
}

// dshLoadTimeout bounds one load check arm. Measured on 0.1.2-alpha.4: the ACP profile boots and
// answers session/resume in under five seconds on a warm checkout.
const dshLoadTimeout = 90 * time.Second

// dshResumeTimeout bounds one real resume turn: a model call in the caller's own session.
const dshResumeTimeout = 5 * time.Minute

// DSHLoadOptions configures one native load verification.
type DSHLoadOptions struct {
	Home      string
	Binary    string
	SessionID string
	Cwd       string
	Directory string
	FileName  string
	// Installed is the path the session really occupies, whose bytes the check compares before and
	// after: the loader runs against a throw-away copy because DSH writes a seed boundary into the
	// session it opens.
	Installed string
	Timeout   time.Duration
	Stderr    io.Writer
}

// VerifyDSHLoad asks the harness's own ACP profile to resume the installed session, with no model
// variables in its environment, and requires the same request for an unknown id to be refused. The
// loader runs against a throw-away copy of the converted bytes in a scratch home.
func VerifyDSHLoad(ctx context.Context, opts DSHLoadOptions) LoadVerification {
	verification := LoadVerification{
		State:     VerificationStateNotVerified,
		Method:    loadMethodDSH,
		SessionID: opts.SessionID,
		Path:      opts.Installed,
		Cwd:       opts.Cwd,
	}
	binary := opts.Binary
	if strings.TrimSpace(binary) == "" {
		binary = DSHBinaryDefault
	}
	path, err := dshExecutableLookup(binary)
	if err != nil {
		verification.Detail = fmt.Sprintf(
			"%s is not on PATH, so the installed session's native load could not be verified", binary)
		return verification
	}
	installedBytes, readErr := os.ReadFile(opts.Installed)
	if readErr != nil {
		verification.Detail = fmt.Sprintf(
			"the installed session %s could not be read before the check: %v", opts.Installed, readErr)
		return verification
	}
	before := sha256.Sum256(installedBytes)
	scratch, err := os.MkdirTemp("", "ccc-dsh-load-")
	if err != nil {
		verification.Detail = fmt.Sprintf("creating a scratch data directory: %v", err)
		return verification
	}
	defer os.RemoveAll(scratch)
	if _, _, err := installFile(scratch, dshSessionsSubdir, opts.Directory, opts.FileName, installedBytes,
		dshSessionFileMode); err != nil {
		verification.Detail = fmt.Sprintf("placing a copy of the installed log in the scratch home: %v", err)
		return verification
	}
	unknown, err := newUUIDV4()
	if err != nil {
		verification.Detail = fmt.Sprintf("generating the control arm's unknown id: %v", err)
		return verification
	}
	controlAnswer, controlErr := dshRunACPSession(ctx, path, dshACPOptions{
		Home:        scratch,
		Cwd:         opts.Cwd,
		ProcessDir:  scratch,
		SessionID:   unknown,
		Timeout:     opts.Timeout,
		Stderr:      opts.Stderr,
		Environment: dshLoadEnvironment(scratch),
	})
	var refusal *dshACPRPCError
	if controlErr == nil || !controlAnswer.Initialized || !errors.As(controlErr, &refusal) ||
		refusal.Code != -32602 || !strings.Contains(refusal.Message, "not resumable") {
		verification.Detail = "the control arm did not establish that the harness refuses an unknown " +
			"session (it must initialize and answer session/resume with its invalid-params refusal), " +
			"so the first arm is not evidence about this session"
		if controlErr != nil {
			verification.Detail += ": " + summariseText(controlErr.Error(), 240)
		}
		return verification
	}
	answer, err := dshRunACPSession(ctx, path, dshACPOptions{
		Home:        scratch,
		Cwd:         opts.Cwd,
		ProcessDir:  scratch,
		SessionID:   opts.SessionID,
		Timeout:     opts.Timeout,
		Stderr:      opts.Stderr,
		Environment: dshLoadEnvironment(scratch),
	})
	if err != nil || !answer.Resumed {
		detail := "the harness refused the installed session"
		if err != nil {
			detail += ": " + err.Error()
		}
		if answer.Diagnostics != "" {
			detail += " (" + summariseText(answer.Diagnostics, 240) + ")"
		}
		verification.Detail = detail
		return verification
	}
	afterBytes, afterErr := os.ReadFile(opts.Installed)
	after := sha256.Sum256(afterBytes)
	if afterErr != nil || after != before {
		verification.Detail = "the load check altered the installed session: the digests before and " +
			"after the check differ"
		return verification
	}
	verification.State = VerificationStateVerified
	verification.HistoryMode = "session/resume"
	verification.Detail = "the harness resumed the installed session (session/resume); the unknown-id " +
		"control was refused with: " + summariseText(controlErr.Error(), 240)
	return verification
}

// DSHResumeOptions configures one native resume verification.
type DSHResumeOptions struct {
	Home        string
	Binary      string
	SessionID   string
	Cwd         string
	SessionPath string
	Prompt      string
	Timeout     time.Duration
	Stderr      io.Writer
}

// VerifyDSHResume runs one real turn in the installed session through the harness's own ACP interface
// and requires the harness to answer with a stop reason. It is the only state that proves "natively
// resumable", and the turn becomes part of the session, so the caller's prompt is required.
func VerifyDSHResume(ctx context.Context, opts DSHResumeOptions) ResumeVerification {
	verification := ResumeVerification{State: VerificationStateNotVerified, Method: resumeMethodDSH}
	binary := opts.Binary
	if strings.TrimSpace(binary) == "" {
		binary = DSHBinaryDefault
	}
	if strings.TrimSpace(opts.Prompt) == "" {
		verification.Detail = "no resume prompt was given, and call/ccc does not invent one: " +
			"it becomes part of the session"
		return verification
	}
	path, err := dshExecutableLookup(binary)
	if err != nil {
		verification.Detail = fmt.Sprintf("%s is not on PATH, so no turn could be run", binary)
		return verification
	}
	verification.Command = renderInvocation([]string{path, "--profile", dshProfileACP},
		map[string]string{dshHomeEnv: opts.Home}, opts.Cwd)
	before, beforeErr := fileSize(opts.SessionPath)
	if beforeErr != nil {
		verification.Detail = fmt.Sprintf(
			"the installed session %s could not be measured before the turn: %v", opts.SessionPath, beforeErr)
		return verification
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = dshResumeTimeout
	}
	answer, runErr := dshRunACPSession(ctx, path, dshACPOptions{
		Home: opts.Home, Cwd: opts.Cwd, SessionID: opts.SessionID, Prompt: opts.Prompt,
		Timeout: timeout, Stderr: opts.Stderr,
	})
	after, afterErr := fileSize(opts.SessionPath)
	verification.SessionBytesBefore = before
	verification.SessionBytesAfter = after
	growth := turnGrowthDetail(before, after)
	if afterErr != nil {
		growth = fmt.Sprintf(" (the installed session could not be measured after the turn: %v)", afterErr)
	}
	if runErr != nil {
		verification.Detail = "the harness did not complete the turn: " + runErr.Error() + growth
		if answer.Diagnostics != "" {
			verification.Detail += " (" + summariseText(answer.Diagnostics, 240) + ")"
		}
		return verification
	}
	if !answer.Initialized || !answer.Resumed {
		verification.Detail = "the harness did not resume the installed session" + growth
		return verification
	}
	switch answer.StopReason {
	case "end_turn", "max_tokens":
	case "":
		verification.Detail = "the harness answered the prompt without a stop reason" + growth
		return verification
	default:
		verification.Detail = fmt.Sprintf(
			"the harness ended the turn with stop reason %q, which is not a completed model turn%s",
			answer.StopReason, growth)
		return verification
	}
	if afterErr != nil || after <= before {
		verification.Detail = "the turn was not persisted: the installed session did not grow" + growth
		return verification
	}
	verification.State = VerificationStateVerified
	verification.Output = answer.Assistant
	verification.Detail = fmt.Sprintf(
		"the harness resumed the session and completed a turn (stop reason %q)%s",
		answer.StopReason, growth)
	return verification
}
