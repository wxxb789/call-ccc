package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakePiRPC struct {
	installed           string
	answerSessionID     string
	messageCount        int
	roles               []string
	controlSucceeds     bool
	controlErrorText    string
	plantControl        bool
	removeSessionsRoot  bool
	mutateInstalledPath string
	calls               []fakePiRPCCall
}

type fakePiRPCCall struct {
	executable, cwd, home, sessionDir, stdin string
	arguments                                []string
}

func (f *fakePiRPC) run(
	_ context.Context, binary, cwd, home, sessionDir string, arguments []string, stdin string,
	_ time.Duration, _ io.Writer,
) ([]piRPCResponse, error) {
	f.calls = append(f.calls, fakePiRPCCall{
		executable: binary, cwd: cwd, home: home, sessionDir: sessionDir, arguments: arguments, stdin: stdin,
	})
	sessionID := ""
	if idx := slices.Index(arguments, "--session"); idx >= 0 && idx+1 < len(arguments) {
		sessionID = arguments[idx+1]
	}
	if sessionID != f.installed {
		if f.controlSucceeds {
			return readPiResponses(strings.NewReader(piRPCStdout(sessionID, 1, []string{"user"})))
		}
		if f.plantControl {
			planted := filepath.Join(home, "sessions", "--planted-project--", "2026-01-01T00-00-00-000Z_"+sessionID+".jsonl")
			if err := os.MkdirAll(filepath.Dir(planted), 0o700); err != nil {
				return nil, fmt.Errorf("plant control: %w", err)
			}
			if err := os.WriteFile(planted, []byte(`{"type":"session","version":3,"id":"`+sessionID+`"}`+"\n"), 0o600); err != nil {
				return nil, fmt.Errorf("plant control: %w", err)
			}
		}
		if f.removeSessionsRoot {
			if err := os.RemoveAll(filepath.Join(home, "sessions")); err != nil {
				return nil, fmt.Errorf("remove sessions root: %w", err)
			}
		}
		text := f.controlErrorText
		if text == "" {
			text = "No session found matching " + sessionID
		}
		return nil, errors.New(text)
	}
	if f.mutateInstalledPath != "" {
		if file, err := os.OpenFile(f.mutateInstalledPath, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			file.WriteString("{\"type\":\"message\",\"id\":\"appended\"}\n")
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
	return readPiResponses(strings.NewReader(piRPCStdout(reported, count, f.roles)))
}

func piRPCStdout(sessionID string, messageCount int, roles []string) string {
	messages := make([]map[string]string, 0, len(roles))
	for _, role := range roles {
		messages = append(messages, map[string]string{"role": role})
	}
	stateData, _ := json.Marshal(map[string]any{"sessionId": sessionID, "messageCount": messageCount, "sessionFile": ""})
	messagesData, _ := json.Marshal(map[string]any{"messages": messages})
	state, _ := json.Marshal(map[string]any{"type": "response", "command": "get_state", "success": true, "data": json.RawMessage(stateData)})
	answers, _ := json.Marshal(map[string]any{"type": "response", "command": "get_messages", "success": true, "data": json.RawMessage(messagesData)})
	return strings.Join([]string{`{"type":"session","sessionId":"` + sessionID + `"}`, "pi: loading", string(state), string(answers)}, "\n") + "\n"
}

func piResponsesFrom(t *testing.T, stdout string) []piRPCResponse {
	t.Helper()
	responses, err := readPiResponses(strings.NewReader(stdout))
	if err != nil {
		t.Fatalf("readPiResponses(%q): %v", summariseText(stdout, 200), err)
	}
	return responses
}

type fakePiTurn struct {
	growPath, answer, diagnostics string
	runErr                        error
	calls                         []fakePiTurnCall
}

type fakePiTurnCall struct {
	executable, cwd, home, sessionDir string
	arguments                         []string
}

func (f *fakePiTurn) run(
	_ context.Context, executable, cwd, home, sessionDir string, args []string, _ time.Duration, _ io.Writer,
) (string, string, error) {
	f.calls = append(f.calls, fakePiTurnCall{
		executable: executable, cwd: cwd, home: home, sessionDir: sessionDir, arguments: args,
	})
	if f.growPath != "" {
		if file, err := os.OpenFile(f.growPath, os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			file.WriteString("{\"type\":\"message\",\"id\":\"appended\"}\n")
			file.Close()
		}
	}
	return f.answer, f.diagnostics, f.runErr
}

type fakePiHarness struct {
	resolvedExecutable string
}

func withFakePiHarness(t *testing.T, rpc *fakePiRPC, turn *fakePiTurn) *fakePiHarness {
	t.Helper()
	origRPC, origTurn, origLookup := runPiLoaderRPC, runPiResumeTurn, resolvePiExecutable
	if rpc != nil {
		runPiLoaderRPC = rpc.run
	}
	if turn != nil {
		runPiResumeTurn = turn.run
	}
	resolved := filepath.Join(t.TempDir(), PiBinaryDefault)
	resolvePiExecutable = func(string) (string, error) { return resolved, nil }
	t.Cleanup(func() {
		runPiLoaderRPC = origRPC
		runPiResumeTurn = origTurn
		resolvePiExecutable = origLookup
	})
	return &fakePiHarness{resolvedExecutable: resolved}
}

func installedPiSession(t *testing.T) (string, string, []byte, string) {
	t.Helper()
	data, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("read Pi fixture: %v", err)
	}
	home, cwd := t.TempDir(), t.TempDir()
	path, _, err := InstallPiSession(PiSession{
		SessionID: piFixtureRef.ID, Directory: PiProjectDir(cwd),
		FileName: "2026-05-04T09-15-00-000Z_" + piFixtureRef.ID + ".jsonl", Cwd: cwd, Data: data,
	}, home)
	if err != nil {
		t.Fatalf("InstallPiSession: %v", err)
	}
	return home, cwd, data, path
}
