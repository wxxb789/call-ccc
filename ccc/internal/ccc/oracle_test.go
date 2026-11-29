package ccc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf8"
)

// This file is the goal-0009 oracle: it and the frozen tree it reads (testdata/oracle/) are read-only
// for the rest of the goal. The oracle lock (docs/plans/0009-decomposition.md) blocks a fix round that
// moves them alongside production code -- if the judge must change to pass, that is an escalation.

// oracleReceipt is the frozen expectation beside the artifact: the inputs the conversion is replayed
// with, then the container facts of the bytes they produce. It is written by internal/ccc/fixturegen
// from one call of the writer; this test never re-derives a field of it from the writer.
type oracleReceipt struct {
	ConversationSHA256 string   `json:"conversation_sha256"`
	SessionID          string   `json:"session_id"`
	ConvertedAt        string   `json:"converted_at"`
	Provider           string   `json:"provider"`
	PinnedTurnID       string   `json:"pinned_turn_id"`
	ArtifactBytes      int      `json:"artifact_bytes"`
	ArtifactLines      int      `json:"artifact_lines"`
	ArtifactSHA256     string   `json:"artifact_sha256"`
	LineSHA256         []string `json:"line_sha256"`
}

// readOracleFile reads one committed file of the frozen oracle tree.
func readOracleFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "oracle", name))
	if err != nil {
		t.Fatalf("reading the frozen oracle file %s: %v", name, err)
	}
	return data
}

// oracleDigest is the digest every oracle anchor is stated as.
func oracleDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// pinGeneratedTurnIDs rewrites each generated turn identity to the pinned value, leaving every other
// byte of the artifact as written: a turn's identity is generated fresh (uuid.NewV7) by every
// conversion, so it is the one member the frozen artifact cannot hold as the writer wrote it.
func pinGeneratedTurnIDs(data []byte, pinned string) []byte {
	lines := bytes.SplitAfter(data, []byte("\n"))
	for index, line := range lines {
		var envelope struct {
			Type    string `json:"type"`
			Payload struct {
				TurnID string `json:"turn_id"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(line, &envelope); err != nil ||
			envelope.Payload.TurnID == "" || envelope.Payload.TurnID == pinned {
			continue
		}
		lines[index] = bytes.Replace(line, []byte(`"`+envelope.Payload.TurnID+`"`), []byte(`"`+pinned+`"`), 1)
	}
	return bytes.Join(lines, nil)
}

// TestCodexContainerFactsMatchTheFrozenReceipt pins the container fact of the Codex artifact with one
// Go producer, over the bytes ConvertToCodexRollout returns for the committed conversation fixture
// (testdata/oracle/conversation.json): valid UTF-8, whole LF-terminated JSONL lines, no CR, no trailing
// partial line, no empty trailing element, one JSON object per line, and the frozen byte count,
// whole-file SHA-256 and per-line SHA-256 anchors.
//
// The expectation is data, never a second reading of the writer: testdata/oracle/artifact.jsonl is what
// one conversion produced, and the receipt states the inputs to replay it with and the anchors to check
// it against. A writer change turns this red, and so does a change to the frozen tree alone.
func TestCodexContainerFactsMatchTheFrozenReceipt(t *testing.T) {
	conversationBytes := readOracleFile(t, "conversation.json")
	artifact := readOracleFile(t, "artifact.jsonl")
	var receipt oracleReceipt
	if err := json.Unmarshal(readOracleFile(t, "receipt.json"), &receipt); err != nil {
		t.Fatalf("decoding the frozen receipt: %v", err)
	}
	if got := oracleDigest(conversationBytes); got != receipt.ConversationSHA256 {
		t.Fatalf("the committed fixture is not the one the receipt froze: sha256 %s, receipt %s", got, receipt.ConversationSHA256)
	}
	if receipt.PinnedTurnID == "" {
		t.Fatal("the receipt names no pinned turn identity")
	}
	var conversation Conversation
	if err := json.Unmarshal(conversationBytes, &conversation); err != nil {
		t.Fatalf("decoding the committed conversation fixture: %v", err)
	}
	convertedAt, err := time.Parse(time.RFC3339Nano, receipt.ConvertedAt)
	if err != nil {
		t.Fatalf("parsing the receipt's conversion instant %q: %v", receipt.ConvertedAt, err)
	}
	rollout, err := ConvertToCodexRollout(conversation, CodexTargetOptions{
		SessionID: receipt.SessionID,
		Now:       convertedAt,
		Provider:  receipt.Provider,
	})
	if err != nil {
		t.Fatalf("converting the committed conversation fixture: %v", err)
	}
	data := pinGeneratedTurnIDs(rollout.Data, receipt.PinnedTurnID)

	if !utf8.Valid(data) {
		t.Errorf("the converted bytes are not valid UTF-8")
	}
	if offset := bytes.IndexByte(data, '\r'); offset >= 0 {
		t.Errorf("the converted bytes hold a CR at offset %d", offset)
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	if tail := lines[len(lines)-1]; len(tail) != 0 {
		t.Fatalf("the converted bytes end with a partial line: %d byte(s) after the last line feed", len(tail))
	}
	lines = lines[:len(lines)-1]
	if len(lines) == 0 {
		t.Fatal("the converted bytes hold no whole line")
	}
	for index, line := range lines {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(line, &object); err != nil || object == nil {
			t.Errorf("line %d is not a JSON object: %v", index+1, err)
		}
	}

	if !bytes.Equal(data, artifact) {
		t.Errorf("the converted bytes differ from the frozen artifact (%d byte(s) written, %d frozen)", len(data), len(artifact))
	}
	if len(data) != receipt.ArtifactBytes {
		t.Errorf("the artifact holds %d byte(s), the receipt states %d", len(data), receipt.ArtifactBytes)
	}
	if got := oracleDigest(data); got != receipt.ArtifactSHA256 {
		t.Errorf("the artifact's whole-file sha256 is %s, the receipt states %s", got, receipt.ArtifactSHA256)
	}
	if len(receipt.LineSHA256) != receipt.ArtifactLines {
		t.Fatalf("the receipt holds %d line anchor(s) for its %d declared line(s)", len(receipt.LineSHA256), receipt.ArtifactLines)
	}
	if len(lines) != receipt.ArtifactLines {
		t.Errorf("the artifact holds %d line(s), the receipt states %d", len(lines), receipt.ArtifactLines)
	}
	for index, line := range lines {
		if index >= len(receipt.LineSHA256) {
			break
		}
		if got := oracleDigest(line); got != receipt.LineSHA256[index] {
			t.Errorf("line %d's sha256 is %s, the receipt states %s", index+1, got, receipt.LineSHA256[index])
		}
	}
	if got := oracleDigest(artifact); got != receipt.ArtifactSHA256 || len(artifact) != receipt.ArtifactBytes {
		t.Errorf("the committed artifact is not the bytes the receipt froze: sha256 %s against %s, %d against %d byte(s)",
			got, receipt.ArtifactSHA256, len(artifact), receipt.ArtifactBytes)
	}
}
