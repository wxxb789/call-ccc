package ccc

import (
	"fmt"
	"path"
	"time"
)

// CodexFormatVersion is the Codex CLI version whose rollout reader this writer was verified
// against when no target binary can be probed (`target_session.cli_version_source = "writer-pin"`).
const CodexFormatVersion = "0.169.0"

// CodexTargetFormat names the portable rollout JSONL format Codex discovers, reads, resumes, and
// migrates (never its paginated SQLite store, which belongs exclusively to the live Codex home).
const CodexTargetFormat = "codex-rollout-jsonl"

type codexEnvelope struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   any    `json:"payload"`
}

type codexSessionMetaPayload struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	// Codex's own reader deserializes a session_meta without cwd as no session metadata at all ("rollout
	// … does not start with session metadata", measured on 0.174.0), so every rollout records one.
	Cwd           string    `json:"cwd"`
	Originator    string    `json:"originator"`
	CLIVersion    string    `json:"cli_version"`
	Source        string    `json:"source"`
	ThreadSource  string    `json:"thread_source,omitempty"`
	ModelProvider string    `json:"model_provider,omitempty"`
	Git           *codexGit `json:"git,omitempty"`
}

// commit_hash is deliberately absent: the source document records none.
type codexGit struct {
	Branch        string `json:"branch,omitempty"`
	RepositoryURL string `json:"repository_url,omitempty"`
}

type codexTurnContextPayload struct {
	TurnID string `json:"turn_id"`
	Cwd    string `json:"cwd,omitempty"`
}

type codexMessagePayload struct {
	Type    string         `json:"type"`
	Role    string         `json:"role"`
	Content []codexContent `json:"content"`
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type codexFunctionCallPayload struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	CallID    string `json:"call_id"`
}

type codexFunctionCallOutputPayload struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

type codexCompactedPayload struct {
	Message string `json:"message"`
}

// Codex requires both a response_item (model history) and an event_msg (thread view); without
// event_msg, a rollout loads and resumes but renders empty in the harness's UI.
type codexUserMessagePayload struct {
	Type         string `json:"type"`
	Message      string `json:"message"`
	Images       []any  `json:"images"`
	LocalImages  []any  `json:"local_images"`
	TextElements []any  `json:"text_elements"`
}

type codexAgentMessagePayload struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

const (
	codexRecordSessionMeta   = "session_meta"
	codexRecordTurnContext   = "turn_context"
	codexRecordResponseItem  = "response_item"
	codexRecordEventMsg      = "event_msg"
	codexRecordCompacted     = "compacted"
	codexEventUserMessage    = "user_message"
	codexEventAgentMessage   = "agent_message"
	codexItemMessage         = "message"
	codexItemFunctionCall    = "function_call"
	codexItemFunctionOutput  = "function_call_output"
	codexRoleUser            = "user"
	codexRoleAssistant       = "assistant"
	codexContentInputText    = "input_text"
	codexContentOutputText   = "output_text"
	codexOriginator          = "ccc"
	codexSourceCLI           = "cli"
	codexThreadSourceUser    = "user"
	codexGeneratedCallPrefix = "call_ccc_"
	codexGeneratedTurnPrefix = "turn_ccc_"
)

func codexRolloutFileName(sessionID string, at time.Time) string {
	return fmt.Sprintf("rollout-%s-%s.jsonl", at.UTC().Format("2006-01-02T15-04-05"), sessionID)
}

func codexRolloutDirectory(at time.Time) string {
	utc := at.UTC()
	return path.Join(utc.Format("2006"), utc.Format("01"), utc.Format("02"))
}
