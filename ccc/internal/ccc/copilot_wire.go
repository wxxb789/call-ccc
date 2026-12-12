package ccc

import (
	"encoding/json"
	"time"
)

// CopilotTargetFormat names GitHub Copilot CLI's native session directory:
// `<home>/session-state/<session-id>/events.jsonl` plus its `workspace.yaml` metadata.
const CopilotTargetFormat = "github-copilot-cli-session-jsonl"

// CopilotFormatVersion is the Copilot CLI runtime this writer's event shapes were observed against
// when no binary can be probed (`target_session.cli_version_source = "writer-pin"`).
const CopilotFormatVersion = "1.0.125"

const (
	copilotHomeEnv                = "COPILOT_HOME"
	copilotSessionStateSubdir     = "session-state"
	copilotEventsFileName         = "events.jsonl"
	copilotWorkspaceFileName      = "workspace.yaml"
	copilotSessionStartRecord     = "session.start"
	copilotUserMessageRecord      = "user.message"
	copilotAssistantMessageRecord = "assistant.message"
	copilotToolStartRecord        = "tool.execution_start"
	copilotToolExecutionDone      = "tool.execution_complete"
	copilotRecordVersion          = 1
	copilotProducer               = "copilot-agent"
)

// copilotInstantLayout is the millisecond UTC spelling every observed event timestamp and workspace
// instant uses.
const copilotInstantLayout = "2006-01-02T15:04:05.000Z"

type copilotRecord struct {
	Type      string          `json:"type"`
	Data      json.RawMessage `json:"data"`
	ID        string          `json:"id"`
	Timestamp string          `json:"timestamp"`
	ParentID  *string         `json:"parentId"`
}

type copilotEvent struct {
	Type      string  `json:"type"`
	Data      any     `json:"data"`
	ID        string  `json:"id"`
	Timestamp string  `json:"timestamp"`
	ParentID  *string `json:"parentId"`
}

type copilotSessionStart struct {
	SessionID       string              `json:"sessionId"`
	Version         int                 `json:"version"`
	Producer        string              `json:"producer"`
	CopilotVersion  string              `json:"copilotVersion"`
	StartTime       string              `json:"startTime"`
	Context         copilotStartContext `json:"context"`
	RemoteSteerable bool                `json:"remoteSteerable"`
	AlreadyInUse    bool                `json:"alreadyInUse"`
}

type copilotStartContext struct {
	Cwd    string `json:"cwd"`
	Branch string `json:"branch,omitempty"`
}

type copilotUserMessage struct {
	Content string `json:"content"`
}

type copilotToolRequest struct {
	ToolCallID string          `json:"toolCallId"`
	Name       string          `json:"name"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Type       string          `json:"type"`
}

type copilotAssistantMessage struct {
	MessageID    string               `json:"messageId"`
	Model        string               `json:"model,omitempty"`
	Content      string               `json:"content"`
	ToolRequests []copilotToolRequest `json:"toolRequests"`
}

type copilotToolExecutionComplete struct {
	ToolCallID string                     `json:"toolCallId"`
	Success    bool                       `json:"success"`
	Result     copilotToolExecutionResult `json:"result"`
}

type copilotToolExecutionStart struct {
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
}

type copilotToolExecutionResult struct {
	Content string `json:"content"`
}

// copilotWorkspace is the metadata document beside a session's event log. The loader lists a session
// from it alone (measured: `copilot sessions list --json` reads a hand-written directory with no
// derived session-store.db), which is why it is written even though the events hold the conversation.
type copilotWorkspace struct {
	ID             string
	Cwd            string
	ClientName     string
	LastClientName string
	SummaryCount   int
	ForkCount      int
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
