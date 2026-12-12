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
	"strconv"
	"strings"
	"sync"
	"time"
)

// acpClient speaks the Agent Client Protocol's stdio JSON-RPC framing: one JSON object per line,
// requests carrying an id, and notifications collected while a response is awaited. One goroutine owns
// the stream so a check can stop waiting when its deadline fires even if a grandchild keeps the pipe
// open. Both harnesses whose native resume interface is ACP drive it through this one client.
type acpClient struct {
	ctx            context.Context
	messages       chan acpMessage
	done           chan struct{}
	stop           chan struct{}
	stopOnce       sync.Once
	scanErr        error
	writer         io.Writer
	mu             sync.Mutex
	nextID         int64
	assistant      strings.Builder
	assistantLimit int
	updates        []acpSessionUpdate
	updateBytes    int
	updateDropped  bool
}

// The replay is kept so a load check can compare it, not as an unbounded transcript copy: a harness
// that streams updates without ever answering must not grow a check's memory.
const (
	acpUpdateLimit      = 100_000
	acpUpdateBytesLimit = 64 << 20
)

// acpSessionUpdate is one `session/update` notification the harness sent while a request was awaited:
// the session it names and the update's own object, kept verbatim so a caller can ask what the
// harness's loader replayed rather than a re-encoding of it.
type acpSessionUpdate struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

func newACPClient(ctx context.Context, reader io.Reader, writer io.Writer) *acpClient {
	client := &acpClient{
		ctx: ctx, messages: make(chan acpMessage, 64), done: make(chan struct{}),
		stop: make(chan struct{}), writer: writer, assistantLimit: 1 << 20,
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
			var message acpMessage
			if err := json.Unmarshal(line, &message); err != nil {
				continue
			}
			select {
			case client.messages <- message:
			case <-ctx.Done():
				return
			case <-client.stop:
				return
			}
		}
		client.scanErr = scanner.Err()
	}()
	return client
}

type acpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e acpRPCError) Error() string {
	return fmt.Sprintf("ACP error %d: %s", e.Code, e.Message)
}

type acpMessage struct {
	ID     *json.RawMessage `json:"id"`
	Method string           `json:"method"`
	Result json.RawMessage  `json:"result"`
	Error  *acpRPCError     `json:"error"`
	Params json.RawMessage  `json:"params"`
}

// call sends one request and answers its result, collecting session notifications until the matching
// response arrives.
func (c *acpClient) call(method string, params any) (json.RawMessage, error) {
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
func (c *acpClient) write(line []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.writer.Write(line)
	return err
}

// answerRequest answers a request the harness sends the client. The only one this client's checks can
// receive is a permission prompt; approving it would let a check's turn run a tool the caller never
// approved, and ignoring it would hold the turn until its deadline, so it is declined.
func (c *acpClient) answerRequest(id json.RawMessage, method string) {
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

// stopReader tells the stream's owner no caller will read its messages again. It is idempotent and
// safe before waitForReader.
func (c *acpClient) stopReader() {
	c.stopOnce.Do(func() { close(c.stop) })
}

// waitForReader waits for the stream's owner to finish, so the process can be reaped without racing a
// scanner that still reads its pipe. The wait is bounded: a caller that already stopped the reader and
// closed the child's pipes must not hang on a scanner this process cannot interrupt.
func (c *acpClient) waitForReader() {
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
	}
}

// collectNotification keeps every session update a caller may ask about, and the assistant text a turn
// streams.
func (c *acpClient) collectNotification(message acpMessage) {
	if message.Method != "session/update" {
		return
	}
	var notification struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if err := json.Unmarshal(message.Params, &notification); err != nil {
		return
	}
	if len(c.updates) < acpUpdateLimit && c.updateBytes+len(notification.Update) <= acpUpdateBytesLimit {
		c.updates = append(c.updates, acpSessionUpdate{
			SessionID: notification.SessionID,
			Update:    append(json.RawMessage(nil), notification.Update...),
		})
		c.updateBytes += len(notification.Update)
	} else {
		c.updateDropped = true
	}
	var update struct {
		SessionUpdate string `json:"sessionUpdate"`
		Content       struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(notification.Update, &update); err != nil {
		return
	}
	if update.SessionUpdate != "agent_message_chunk" || update.Content.Type != "text" {
		return
	}
	if c.assistant.Len()+len(update.Content.Text) > c.assistantLimit {
		return
	}
	c.assistant.WriteString(update.Content.Text)
}

type acpProcessOptions struct {
	Executable string
	Args       []string
	Dir        string
	Env        []string
	Timeout    time.Duration
	Stderr     io.Writer
}

// runACPProcess launches one ACP stdio harness, runs interact against its client, then closes the
// pipes, drains the reader goroutine and reaps the child before reporting timeout, protocol or exit
// outcomes.
func runACPProcess(
	ctx context.Context, opts acpProcessOptions, interact func(client *acpClient) error,
) (diagnostics string, exitErr error, err error) {
	runCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	command := exec.CommandContext(runCtx, opts.Executable, opts.Args...)
	if dir := strings.TrimSpace(opts.Dir); dir != "" {
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			command.Dir = dir
		}
	}
	command.Env = opts.Env
	stdin, pipeErr := command.StdinPipe()
	if pipeErr != nil {
		return "", nil, fmt.Errorf("opening the harness's input: %w", pipeErr)
	}
	stdout, pipeErr := command.StdoutPipe()
	if pipeErr != nil {
		return "", nil, fmt.Errorf("opening the harness's output: %w", pipeErr)
	}
	diag := newBoundedBuffer(harnessDiagnosticsMax)
	if opts.Stderr != nil {
		command.Stderr = io.MultiWriter(diag, opts.Stderr)
	} else {
		command.Stderr = diag
	}
	if startErr := command.Start(); startErr != nil {
		return "", nil, fmt.Errorf("starting %s: %w", opts.Executable, startErr)
	}
	client := newACPClient(runCtx, stdout, stdin)
	callErr := interact(client)
	diagnostics = diag.String()
	client.stopReader()
	_ = stdin.Close()
	_ = stdout.Close()
	client.waitForReader()
	waitErr := waitForHarnessExit(command)
	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return diagnostics, waitErr, fmt.Errorf("timed out after %s", opts.Timeout)
	}
	return diagnostics, waitErr, callErr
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
