// Command oraclegen writes the frozen Codex conversion oracle (goal 0009a) and is its only reproducing
// producer: the three committed files are re-derived here, so a baseline is regenerated rather than edited.
// Building it needs a C compiler, because the continuation package it imports binds sqlite3.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/parser"
)

const (
	oracleSessionID = "61c7f0aa-3e2d-4b95-8d41-0f6a5c2e9b73"
	oracleProvider  = "example-provider"
	oracleSourceID  = "b41c8e07-2d5a-4f39-a6c1-8e07f2b4d915"
	oracleTurnID    = "00000000-0000-7000-8000-000000000000"
)

func main() {
	root, err := outputRoot(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "oraclegen:", err)
		os.Exit(2)
	}
	if err := writeOracle(root); err != nil {
		fmt.Fprintln(os.Stderr, "oraclegen:", err)
		os.Exit(1)
	}
}

func outputRoot(args []string) (string, error) {
	flags := flag.NewFlagSet("oraclegen", flag.ContinueOnError)
	root := flags.String("root", "", "directory to write the frozen oracle into (required; it must not hold a baseline)")
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() != 0 {
		return "", fmt.Errorf("unexpected argument %q: the only input is -root", flags.Arg(0))
	}
	if *root == "" {
		return "", errors.New("-root is required: name the directory the baseline is written into")
	}
	return *root, nil
}

func writeOracle(root string) error {
	files := oracleFiles()
	relatives := make([]string, 0, len(files))
	for relative := range files {
		relatives = append(relatives, relative)
	}
	sort.Strings(relatives)
	for _, relative := range relatives {
		target := filepath.Join(root, relative)
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("refusing to overwrite the existing baseline %s: the frozen oracle is re-cut deliberately, never regenerated in place", target)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("checking %s: %w", target, err)
		}
	}
	for _, relative := range relatives {
		target := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(files[relative]), 0o644); err != nil {
			return err
		}
		fmt.Println("wrote", target)
	}
	return nil
}

func pinGeneratedTurnIDs(data []byte, pinned string) []byte {
	lines := bytes.SplitAfter(data, []byte("\n"))
	for index, line := range lines {
		var envelope struct {
			Payload struct {
				TurnID string `json:"turn_id"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(line, &envelope); err != nil ||
			envelope.Payload.TurnID == "" || envelope.Payload.TurnID == pinned {
			continue
		}
		field := []byte(`"turn_id":"` + envelope.Payload.TurnID + `"`)
		at := bytes.Index(line, field)
		if at < 0 {
			continue
		}
		lines[index] = bytes.Join([][]byte{line[:at], []byte(`"turn_id":"` + pinned + `"`), line[at+len(field):]}, nil)
	}
	return bytes.Join(lines, nil)
}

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

func oracleFiles() map[string]string {
	start := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	conversation := oracleConversation(start)
	rollout, err := ccc.ConvertToCodexRollout(conversation, ccc.CodexTargetOptions{
		SessionID: oracleSessionID,
		Now:       start,
		Provider:  oracleProvider,
	})
	if err != nil {
		panic(err)
	}
	conversationJSON, err := json.MarshalIndent(conversation, "", "  ")
	if err != nil {
		panic(err)
	}
	conversationJSON = append(conversationJSON, '\n')
	artifact := pinGeneratedTurnIDs(rollout.Data, oracleTurnID)
	if !bytes.HasSuffix(artifact, []byte("\n")) {
		panic("the writer's rollout does not end with a whole line: the frozen receipt cannot describe it")
	}
	lines := bytes.SplitAfter(artifact, []byte("\n"))
	lines = lines[:len(lines)-1]
	digests := make([]string, 0, len(lines))
	for _, line := range lines {
		digests = append(digests, oracleDigest(line))
	}
	receipt := oracleReceipt{
		ConversationSHA256: oracleDigest(conversationJSON),
		SessionID:          oracleSessionID,
		ConvertedAt:        start.Format(time.RFC3339Nano),
		Provider:           oracleProvider,
		PinnedTurnID:       oracleTurnID,
		ArtifactBytes:      len(rollout.Data),
		ArtifactLines:      len(lines),
		ArtifactSHA256:     oracleDigest(artifact),
		LineSHA256:         digests,
	}
	receiptJSON, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		panic(err)
	}
	receiptJSON = append(receiptJSON, '\n')
	return map[string]string{
		"conversation.json": string(conversationJSON),
		"artifact.jsonl":    string(artifact),
		"receipt.json":      string(receiptJSON),
	}
}

func oracleDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func oracleConversation(start time.Time) ccc.Conversation {
	at := func(offset int) time.Time { return start.Add(time.Duration(offset) * time.Second) }
	return ccc.Conversation{
		Source: ccc.SourceIdentity{
			Provider:     "claude",
			Agent:        "Claude Code",
			SessionID:    oracleSourceID,
			SourcePath:   "/home/user/code/example-api/.claude/projects/-home-user-code-example-api/" + oracleSourceID + ".jsonl",
			Cwd:          "/home/user/code/example-api",
			GitBranch:    "main",
			GitRemote:    "https://example.invalid/example-api.git",
			Fingerprint:  "oracle-fixture",
			FileModified: start,
		},
		Fidelity: ccc.Fidelity{ReadFrom: "source"},
		Messages: []ccc.Message{
			{Ordinal: 0, Role: string(parser.RoleUser), Timestamp: at(0),
				Content:  "Summarize the retry policy in internal/retry/policy.go.",
				Dialogue: "Summarize the retry policy in internal/retry/policy.go."},
			{Ordinal: 1, Role: string(parser.RoleAssistant), Timestamp: at(1),
				Content:  "I will read the policy first.\n[Read: internal/retry/policy.go]",
				Dialogue: "I will read the policy first.",
				Thinking: "The retry policy lives in internal/retry/policy.go.",
				ToolCalls: []ccc.ToolCall{{
					ToolUseID: "toolu_0009a000000000000000001",
					Name:      "Read",
					InputJSON: `{"file_path":"internal/retry/policy.go"}`,
				}}},
			{Ordinal: 2, Role: string(parser.RoleUser), Timestamp: at(2),
				ToolResults: []ccc.ToolResult{{
					ToolUseID:   "toolu_0009a000000000000000001",
					Timestamp:   at(2),
					ContentRaw:  `"// policy.go records the retry cap.\nconst maxAttempts = 4\n"`,
					ContentSize: 58,
				}}},
			{Ordinal: 3, Role: string(parser.RoleAssistant), Timestamp: at(3),
				Content:  "Four attempts with exponential backoff, capped at 30s between attempts.",
				Dialogue: "Four attempts with exponential backoff, capped at 30s between attempts.",
				Thinking: "The cap and the backoff window are both in the policy."},
		},
	}
}
