package ccc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type piLoadState struct {
	SessionFile  string `json:"sessionFile"`
	SessionID    string `json:"sessionId"`
	MessageCount int    `json:"messageCount"`
}

// piRPCResponse declares only the fields checked by Pi/OMP load verification so readPiResponses
// can stream past large message contents with skipJSONValue without buffering them.
type piRPCResponse struct {
	Type    string
	Command string
	Success bool
	Error   string
	Data    piRPCResponseData
}

type piRPCResponseData struct {
	SessionFile  string
	SessionID    string
	MessageCount int
	Messages     []piRPCResponseMessage
	Model        piModelIdentity
}

type piModelIdentity struct {
	Provider string
	ID       string
}

type piRPCResponseMessage struct {
	Role string
}

func piSessionNamed(root, name string) (string, error) {
	found := ""
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || found != "" {
			return nil
		}
		if strings.Contains(entry.Name(), name) {
			found = path
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return found, nil
}

func stateSummary(state piLoadState) string {
	return fmt.Sprintf("sessionId %q, messageCount %d", state.SessionID, state.MessageCount)
}

func readPiState(responses []piRPCResponse) (piLoadState, error) {
	for _, response := range responses {
		if response.Command != "get_state" {
			continue
		}
		if !response.Success {
			return piLoadState{}, fmt.Errorf("the harness refused get_state: %s", summariseText(response.Error, 200))
		}
		return piLoadState{
			SessionFile:  response.Data.SessionFile,
			SessionID:    response.Data.SessionID,
			MessageCount: response.Data.MessageCount,
		}, nil
	}
	return piLoadState{}, errors.New("the harness answered no get_state response")
}

func piMessageDetail(responses []piRPCResponse, data []byte) (string, error) {
	for _, response := range responses {
		if response.Command != "get_messages" {
			continue
		}
		if !response.Success {
			return "", fmt.Errorf("the harness refused get_messages: %s", summariseText(response.Error, 200))
		}
		want := piModelVisibleRoles(data)
		got := make([]string, 0, len(response.Data.Messages))
		for _, message := range response.Data.Messages {
			got = append(got, message.Role)
		}
		if len(got) == 0 {
			return "the harness's own loader built no messages from the installed session", nil
		}
		if len(got) != len(want) {
			return fmt.Sprintf(
				"the harness's loader built %d message(s) from the session file, while the file's own "+
					"model-visible history holds %d: the conversation the loader built is not the one the "+
					"file records", len(got), len(want)), nil
		}
		for index := range want {
			if got[index] != want[index] {
				return fmt.Sprintf(
					"the harness's loader read a %s at position %d, while the session file's own history "+
						"holds a %s there", got[index], index+1, want[index]), nil
			}
		}
		return "", nil
	}
	return "", errors.New("the harness answered no get_messages response")
}

// piModelVisibleRoles walks from the file's last entry back through parentId, returning
// "compactionSummary" (if a compaction sits on that path) followed by each message role after it.
func piModelVisibleRoles(data []byte) []string {
	records := piConversationEntries(data)
	if len(records) == 0 {
		return nil
	}
	indexByID := make(map[string]int, len(records))
	for index, entry := range records {
		if entry.ID != "" {
			indexByID[entry.ID] = index
		}
	}
	reversed := make([]piConversationEntry, 0, len(records))
	visited := make(map[int]bool, len(records))
	for index := len(records) - 1; ; {
		if visited[index] {
			break
		}
		visited[index] = true
		entry := records[index]
		reversed = append(reversed, entry)
		if entry.ParentID == nil {
			break
		}
		next, ok := indexByID[*entry.ParentID]
		if !ok {
			break
		}
		index = next
	}
	path := make([]piConversationEntry, len(reversed))
	for index, entry := range reversed {
		path[len(reversed)-1-index] = entry
	}
	boundary := -1
	for index, entry := range path {
		if entry.Type == piEntryCompaction {
			boundary = index
		}
	}
	roles := make([]string, 0, len(path))
	if boundary >= 0 {
		roles = append(roles, "compactionSummary")
	}
	for _, entry := range path[boundary+1:] {
		if entry.Type != piEntryMessage {
			continue
		}
		roles = append(roles, entry.Message.Role)
	}
	return roles
}

func piExpectedMessageCount(data []byte) int {
	return len(piModelVisibleRoles(data))
}

type piConversationEntry struct {
	Type     string  `json:"type"`
	ID       string  `json:"id"`
	ParentID *string `json:"parentId"`
	Model    string  `json:"model"`
	Message  struct {
		Role     string `json:"role"`
		Model    string `json:"model"`
		Provider string `json:"provider"`
	} `json:"message"`
}

func piConversationEntries(data []byte) []piConversationEntry {
	var records []piConversationEntry
	for len(data) > 0 {
		line := data
		if index := bytes.IndexByte(data, '\n'); index >= 0 {
			line, data = data[:index], data[index+1:]
		} else {
			data = nil
		}
		if entry, ok := piEntryFromLine(line); ok {
			records = append(records, entry)
		}
	}
	return records
}

func piEntryFromLine(line []byte) (piConversationEntry, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return piConversationEntry{}, false
	}
	var entry piConversationEntry
	if err := json.Unmarshal(line, &entry); err != nil {
		return piConversationEntry{}, false
	}
	if entry.Type == "" || entry.Type == piEntrySession {
		return piConversationEntry{}, false
	}
	return entry, true
}

// readPiResponses streams NDJSON RPC lines via jsontext.Decoder, retaining only piRPCResponse
// fields and skipping non-response events, malformed lines, and unbounded message payloads.
func readPiResponses(stdout io.Reader) ([]piRPCResponse, error) {
	lines := &piProtocolLines{reader: bufio.NewReader(stdout)}
	var responses []piRPCResponse
	for lines.next() {
		response, err := piReadResponse(jsontext.NewDecoder(lines))
		if err != nil {
			continue
		}
		if response.Type != "response" {
			continue
		}
		responses = append(responses, response)
	}
	return responses, lines.err()
}

func piReadResponse(dec *jsontext.Decoder) (piRPCResponse, error) {
	var response piRPCResponse
	token, err := dec.ReadToken()
	if err != nil {
		return response, err
	}
	if token.Kind() != '{' {
		return response, fmt.Errorf("the line is a JSON %v, want an object", token.Kind())
	}
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return response, err
		}
		switch name.String() {
		case "type":
			if response.Type, err = piStringMember(dec, "type"); err != nil {
				return response, err
			}
		case "command":
			if response.Command, err = piStringMember(dec, "command"); err != nil {
				return response, err
			}
		case "success":
			if response.Success, err = piBoolMember(dec, "success"); err != nil {
				return response, err
			}
		case "error":
			if response.Error, err = piStringMember(dec, "error"); err != nil {
				return response, err
			}
		case "data":
			if err := piReadResponseData(dec, &response.Data); err != nil {
				return response, err
			}
		default:
			if err := skipJSONValue(dec); err != nil {
				return response, err
			}
		}
	}
	if _, err := dec.ReadToken(); err != nil {
		return response, err
	}
	return response, nil
}

func piReadResponseData(dec *jsontext.Decoder, data *piRPCResponseData) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if token.Kind() != '{' {
		return fmt.Errorf("the answer's data is a JSON %v, want an object", token.Kind())
	}
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return err
		}
		switch name.String() {
		case "sessionFile":
			if data.SessionFile, err = piStringMember(dec, "sessionFile"); err != nil {
				return err
			}
		case "sessionId":
			if data.SessionID, err = piStringMember(dec, "sessionId"); err != nil {
				return err
			}
		case "messageCount":
			if data.MessageCount, err = piIntMember(dec, "messageCount"); err != nil {
				return err
			}
		case "messages":
			if err := piReadMessageRoles(dec, &data.Messages); err != nil {
				return err
			}
		case "model":
			if err := piReadModelIdentity(dec, &data.Model); err != nil {
				return err
			}
		default:
			if err := skipJSONValue(dec); err != nil {
				return err
			}
		}
	}
	_, err = dec.ReadToken()
	return err
}

func piReadModelIdentity(dec *jsontext.Decoder, model *piModelIdentity) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch token.Kind() {
	case 'n':
		return nil
	case '{':
	default:
		return fmt.Errorf("the answer's model is a JSON %v, want an object", token.Kind())
	}
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return err
		}
		switch name.String() {
		case "provider":
			if model.Provider, err = piStringMember(dec, "provider"); err != nil {
				return err
			}
		case "id":
			if model.ID, err = piStringMember(dec, "id"); err != nil {
				return err
			}
		default:
			if err := skipJSONValue(dec); err != nil {
				return err
			}
		}
	}
	_, err = dec.ReadToken()
	return err
}

func piReadMessageRoles(dec *jsontext.Decoder, messages *[]piRPCResponseMessage) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch token.Kind() {
	case 'n':
		return nil
	case '[':
	default:
		return fmt.Errorf("the answer's messages is a JSON %v, want an array", token.Kind())
	}
	for dec.PeekKind() != ']' {
		message, err := piReadMessageRole(dec)
		if err != nil {
			return err
		}
		*messages = append(*messages, message)
	}
	_, err = dec.ReadToken()
	return err
}

func piReadMessageRole(dec *jsontext.Decoder) (piRPCResponseMessage, error) {
	var message piRPCResponseMessage
	token, err := dec.ReadToken()
	if err != nil {
		return message, err
	}
	if token.Kind() != '{' {
		return message, fmt.Errorf("a message entry is a JSON %v, want an object", token.Kind())
	}
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return message, err
		}
		if name.String() != "role" {
			if err := skipJSONValue(dec); err != nil {
				return message, err
			}
			continue
		}
		if message.Role, err = piStringMember(dec, "role"); err != nil {
			return message, err
		}
	}
	_, err = dec.ReadToken()
	return message, err
}

func piStringMember(dec *jsontext.Decoder, member string) (string, error) {
	token, err := dec.ReadToken()
	if err != nil {
		return "", err
	}
	if token.Kind() != '"' {
		return "", fmt.Errorf("the answer's %s is a JSON %v, want a string", member, token.Kind())
	}
	return token.String(), nil
}

func piBoolMember(dec *jsontext.Decoder, member string) (bool, error) {
	token, err := dec.ReadToken()
	if err != nil {
		return false, err
	}
	if token.Kind() != 't' && token.Kind() != 'f' {
		return false, fmt.Errorf("the answer's %s is a JSON %v, want a boolean", member, token.Kind())
	}
	return token.Bool(), nil
}

func piIntMember(dec *jsontext.Decoder, member string) (int, error) {
	token, err := dec.ReadToken()
	if err != nil {
		return 0, err
	}
	if token.Kind() != '0' {
		return 0, fmt.Errorf("the answer's %s is a JSON %v, want a number", member, token.Kind())
	}
	value, err := token.Int()
	if err != nil {
		return 0, fmt.Errorf("the answer's %s: %w", member, err)
	}
	return int(value), nil
}

// piProtocolLines exposes one NDJSON line at a time as an io.Reader so jsontext.Decoder never
// buffers an entire arbitrarily large response line in memory.
type piProtocolLines struct {
	reader    *bufio.Reader
	piece     []byte
	lineEnded bool
	streamErr error
	started   bool
}

func (l *piProtocolLines) next() bool {
	if l.started {
		for !l.lineEnded {
			_, err := l.reader.ReadSlice('\n')
			switch {
			case err == nil:
				l.lineEnded = true
			case errors.Is(err, bufio.ErrBufferFull):
			default:
				l.lineEnded = true
				l.streamErr = err
			}
		}
		if l.streamErr != nil {
			return false
		}
	} else {
		l.started = true
	}
	if _, err := l.reader.Peek(1); err != nil {
		if !errors.Is(err, io.EOF) {
			l.streamErr = err
		}
		return false
	}
	l.piece, l.lineEnded = nil, false
	return true
}

func (l *piProtocolLines) Read(p []byte) (int, error) {
	for len(l.piece) == 0 {
		if l.lineEnded {
			return 0, io.EOF
		}
		piece, err := l.reader.ReadSlice('\n')
		l.piece = piece
		switch {
		case err == nil:
			l.lineEnded = true
		case errors.Is(err, bufio.ErrBufferFull):
		default:
			l.lineEnded = true
			l.streamErr = err
		}
	}
	n := copy(p, l.piece)
	l.piece = l.piece[n:]
	return n, nil
}

func (l *piProtocolLines) err() error {
	if errors.Is(l.streamErr, io.EOF) {
		return nil
	}
	return l.streamErr
}

// runHarnessRPC drives Pi-family RPC harnesses (Pi and OMP) with bounded stderr and streaming
// response parsing so large `get_messages` replies are never truncated or buffered whole.
func runHarnessRPC(
	ctx context.Context, binary, cwd string, arguments []string, stdin string, environment []string,
	timeout time.Duration, stderr io.Writer,
) ([]piRPCResponse, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(runCtx, binary, arguments...)
	command.Dir = cwd
	command.Env = environment
	command.Stdin = strings.NewReader(stdin)
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("connecting to the harness's own output: %w", err)
	}
	diagnostics := newBoundedBuffer(harnessDiagnosticsMax)
	if stderr != nil {
		command.Stderr = io.MultiWriter(diagnostics, stderr)
	} else {
		command.Stderr = diagnostics
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	responses, readErr := readPiResponses(stdout)
	waitErr := command.Wait()
	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return responses, fmt.Errorf("timed out after %s", timeout)
	}
	if waitErr != nil {
		return responses, fmt.Errorf("%v; stderr: %s", waitErr, summariseText(diagnostics.String(), 300))
	}
	if readErr != nil {
		return responses, fmt.Errorf("reading the harness's own answers: %w", readErr)
	}
	return responses, nil
}
