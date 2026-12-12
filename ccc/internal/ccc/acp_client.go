package ccc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
)

// acpClient speaks the Agent Client Protocol's stdio JSON-RPC framing: one JSON object per line,
// requests carrying an id, and notifications collected while a response is awaited. One goroutine owns
// the stream so a check can stop waiting when its deadline fires even if a grandchild keeps the pipe
// open. Both harnesses whose native resume interface is ACP drive it through this one client.
type acpClient struct {
	ctx            context.Context
	messages       chan acpMessage
	done           chan struct{}
	scanErr        error
	writer         io.Writer
	mu             sync.Mutex
	nextID         int64
	assistant      strings.Builder
	assistantLimit int
	updates        []acpSessionUpdate
}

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
			var message acpMessage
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

// waitForReader waits for the stream's owner to finish, so the process can be reaped without racing a
// scanner that still reads its pipe.
func (c *acpClient) waitForReader() {
	<-c.done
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
	c.updates = append(c.updates, acpSessionUpdate{
		SessionID: notification.SessionID,
		Update:    append(json.RawMessage(nil), notification.Update...),
	})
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
