package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

// copilotSessionMode is the mode the installer asks the OS to give the files it writes: readable and
// writable by its owner, by nobody else.
const copilotSessionMode os.FileMode = 0o600

// ResolveCopilotHome answers the Copilot CLI data directory a conversion installs into: the caller's
// explicit directory, else $COPILOT_HOME, else ~/.copilot.
func ResolveCopilotHome(explicit string) (string, bool, error) {
	return resolveRouteHome(explicit, copilotHomeEnv, ".copilot")
}

// InstallCopilotSession publishes one converted session as `<home>/session-state/<id>/` with its event
// log and workspace metadata. The directory is created exclusively and the files are published by
// hard link, so an existing session is never replaced and a reader never sees a half-written log. The
// event log is linked last: every listed session therefore has its conversation.
func InstallCopilotSession(session CopilotSession, home string) (string, string, error) {
	stateRoot := filepath.Join(home, copilotSessionStateSubdir)
	if err := os.MkdirAll(stateRoot, 0o700); err != nil {
		return "", "", fmt.Errorf("creating %s: %w", stateRoot, err)
	}
	directory := filepath.Join(stateRoot, session.Directory)
	if err := os.Mkdir(directory, 0o700); err != nil {
		if os.IsExist(err) {
			return "", "", fmt.Errorf("%w: %s", ErrTargetExists, directory)
		}
		return "", "", fmt.Errorf("creating %s: %w", directory, err)
	}
	cleanup := func() { _ = os.RemoveAll(directory) }
	if err := copilotPublishFile(filepath.Join(directory, copilotWorkspaceFileName), session.Workspace); err != nil {
		cleanup()
		return "", "", err
	}
	events := filepath.Join(directory, copilotEventsFileName)
	if err := copilotPublishFile(events, session.Data); err != nil {
		cleanup()
		return "", "", err
	}
	return events, "exclusive-session-directory", nil
}

func copilotPublishFile(path string, data []byte) error {
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return fmt.Errorf("creating a temporary file in %s: %w", directory, err)
	}
	tempName := temp.Name()
	fail := func(err error) error {
		temp.Close()
		removeFile(tempName)
		return err
	}
	if err := temp.Chmod(copilotSessionMode); err != nil {
		return fail(fmt.Errorf("restricting %s: %w", tempName, err))
	}
	if _, err := temp.Write(data); err != nil {
		return fail(fmt.Errorf("writing %s: %w", tempName, err))
	}
	if err := temp.Sync(); err != nil {
		return fail(fmt.Errorf("flushing %s: %w", tempName, err))
	}
	if err := temp.Close(); err != nil {
		removeFile(tempName)
		return fmt.Errorf("closing %s: %w", tempName, err)
	}
	if err := linkSession(tempName, path); err != nil {
		removeFile(tempName)
		if os.IsExist(err) {
			return fmt.Errorf("%w: %s", ErrTargetExists, path)
		}
		return fmt.Errorf("%w: %s: %v; install into a filesystem that supports hard links",
			ErrNoExclusiveInstall, directory, err)
	}
	if err := removeFile(tempName); err != nil {
		return fmt.Errorf("removing the temporary file %s: %w", tempName, err)
	}
	return nil
}

func VerifyCopilotSessionStructure(
	ctx context.Context, copilotHome string, session CopilotSession, cfg config.Config,
) (StructureVerification, error) {
	return verifyStructure(ctx, copilotHome, parser.AgentCopilot,
		structureMethodCopilot, "GitHub Copilot CLI", structureReaderCopilot,
		copilotEventsPath(copilotHome, session.Directory),
		os.ReadFile,
		func(readBack Conversation, installed []byte) roundTripComparison {
			return compareCopilotRoundTrip(session, readBack, installed)
		}, cfg)
}

func copilotEventsPath(home, directory string) string {
	return filepath.Join(home, copilotSessionStateSubdir, directory, copilotEventsFileName)
}

// copilotRoundTripReader is the inherited Copilot CLI reader's own rules for the read-back walk. The
// reader answers one blank user record per completion as its pairing echo; those results carry no text
// the document wrote and are not evidence, which is what resultCarried says.
func copilotRoundTripReader() roundTripReader {
	return roundTripReader{
		classifiesAway: func(Message) bool { return false },
		kindOf: func(message Message) (TargetItemKind, bool) {
			switch parser.RoleType(message.Role) {
			case parser.RoleUser:
				return ItemUser, true
			case parser.RoleAssistant:
				return ItemAssistant, true
			default:
				return "", false
			}
		},
		resultStatus: true,
		resultCarried: func(_ Message, result ToolResult) bool {
			return strings.TrimSpace(copilotReadResultText(result)) != ""
		},
		readResultText: copilotReadResultText,
	}
}

// copilotReadResultText answers the tool output a completion record holds: the writer emits the
// result as `{"content":"…"}`, and the inherited reader answers that object's own bytes, so the inner
// content is read from the record this build wrote rather than the object's JSON as the output.
func copilotReadResultText(result ToolResult) string {
	text, _ := resultText(result)
	var box struct {
		Content string `json:"content"`
	}
	if json.Unmarshal([]byte(text), &box) == nil && box.Content != "" {
		return box.Content
	}
	return text
}

func compareCopilotRoundTrip(session CopilotSession, readBack Conversation, installed []byte) roundTripComparison {
	return compareRoundTrip(session.Items, readBack, copilotRoundTripReader(),
		copilotInstalledDialogue(installed))
}

// copilotInstalledDialogue reads the dialogue the installed log's own records hold, in the log's order:
// a user message's content and an assistant message's content, each with the role it was written as.
// This is the writer's own artifact being read back, not a second decoder for Copilot CLI's format.
func copilotInstalledDialogue(installed []byte) dialogueRecords {
	var keys []string
	for _, record := range copilotDecodedRecords(installed) {
		var data struct {
			Content      string            `json:"content"`
			ToolRequests []json.RawMessage `json:"toolRequests"`
		}
		if err := json.Unmarshal(record.Data, &data); err != nil {
			continue
		}
		if strings.TrimSpace(data.Content) == "" {
			continue
		}
		switch record.Type {
		case copilotUserMessageRecord:
			keys = append(keys, dialogueKey(string(ItemUser), data.Content))
		case copilotAssistantMessageRecord:
			keys = append(keys, dialogueKey(string(ItemAssistant), data.Content))
		}
	}
	return newDialogueRecords(keys)
}

// copilotDecodedRecords decodes every complete record line of one log. A line this build wrote is one
// JSON object; a line that is not is skipped, because the structural check compares the records it
// recognizes rather than refusing the file's framing (the writer never emits another shape).
func copilotDecodedRecords(data []byte) []copilotRecord {
	var records []copilotRecord
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var record copilotRecord
		if err := json.Unmarshal(line, &record); err != nil {
			continue
		}
		records = append(records, record)
	}
	return records
}
