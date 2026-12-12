package ccc

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// TestACPReaderStopsWhenItsCallerDoes pins the stream owner's second exit: a reader blocked handing
// an update to a caller that will not read again must return when the client is stopped, not wait for
// the harness to close a pipe it may hold open.
func TestACPReaderStopsWhenItsCallerDoes(t *testing.T) {
	line := `{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"
	client := newACPClient(context.Background(), strings.NewReader(strings.Repeat(line, 200)),
		io.Discard)
	client.stopReader()
	done := make(chan struct{})
	go func() {
		client.waitForReader()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the reader did not stop after its caller stopped reading")
	}
}

// TestACPReaderStopsWhenTheContextEnds pins the deadline arm: a canceled call must release the reader
// even when no one has consumed its channel.
func TestACPReaderStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	line := `{"jsonrpc":"2.0","id":1,"result":{}}` + "\n"
	client := newACPClient(ctx, strings.NewReader(strings.Repeat(line, 200)), io.Discard)
	cancel()
	done := make(chan struct{})
	go func() {
		client.waitForReader()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the reader did not stop after its context was canceled")
	}
}

// TestACPUpdatesAreBounded pins the replay's bound: a harness that streams more updates than a check
// keeps marks the answer truncated, and the assistant's streamed text still arrives.
func TestACPUpdatesAreBounded(t *testing.T) {
	client := newACPClient(context.Background(), strings.NewReader(""), io.Discard)
	client.stopReader()
	update, err := json.Marshal(map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "x"},
	})
	if err != nil {
		t.Fatalf("encoding an update: %v", err)
	}
	params, err := json.Marshal(map[string]any{"sessionId": "s", "update": json.RawMessage(update)})
	if err != nil {
		t.Fatalf("encoding params: %v", err)
	}
	for index := 0; index <= acpUpdateLimit; index++ {
		client.collectNotification(acpMessage{Method: "session/update", Params: params})
	}
	if !client.updateDropped {
		t.Error("the client kept more updates than its limit without marking the answer truncated")
	}
	if len(client.updates) != acpUpdateLimit {
		t.Errorf("kept %d updates, want the %d-update bound", len(client.updates), acpUpdateLimit)
	}
	if client.assistant.Len() != acpUpdateLimit+1 {
		t.Errorf("assistant text = %d bytes, want every streamed chunk", client.assistant.Len())
	}
}
