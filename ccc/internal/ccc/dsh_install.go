package ccc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

// dshSessionsSubdir is the subdirectory of a DSH home that holds session logs: the harness reads
// <home>/sessions/<project-key>/<encoded-id>/session.jsonl[.zstd].
const dshSessionsSubdir = "sessions"

// dshSessionFileMode is the mode the installer asks the OS to give a log it writes: readable and
// writable by its owner, by nobody else.
const dshSessionFileMode os.FileMode = 0o600

// ResolveDSHHome answers the DSH data directory a conversion installs into: the caller's explicit
// directory, else $DSH_HOME, else ~/.dsh. The boolean reports whether the answer came from the caller,
// which is what decides whether a missing directory may be created.
func ResolveDSHHome(explicit string) (string, bool, error) {
	return resolveRouteHome(explicit, dshHomeEnv, ".dsh")
}

// InstallDSHSession writes a converted session log into a DSH data directory and returns the path it
// occupies, plus the mechanism that put it there. Nothing existing is ever replaced: the bytes go to a
// sibling temporary file and the final name is taken with a hard link, so a reader never sees a
// half-written session and a conversion cannot replace a session an agent may already be continuing.
func InstallDSHSession(session DSHSessionLog, home string) (string, string, error) {
	if conflict, err := dshPlaintextRoot(home); err != nil {
		return "", "", err
	} else if conflict != "" {
		return "", "", fmt.Errorf(
			"the destination DeepSeek Harness home already holds a plaintext session log (%s): the harness's "+
				"configured backend refuses a sessions root that mixes compression modes, so installing this "+
				"zstd-encoded generation would make the existing sessions unreadable; nothing was installed",
			conflict)
	}
	return installFile(home, dshSessionsSubdir, session.Directory, session.FileName, session.Data,
		dshSessionFileMode)
}

// dshPlaintextRoot answers the first plaintext session log under a home's sessions root, if one exists.
// The harness's backend refuses to operate on a root that mixes its two physical encodings: a
// compression: none profile reads session.jsonl and rejects any session.jsonl.zstd sibling anywhere in
// the root (packages/session/session-persistence-jsonl checkRootEncoding). This writer emits the default
// zstd generation, so a root that already holds plaintext logs is an incompatible destination rather
// than a directory to add a file to.
func dshPlaintextRoot(home string) (string, error) {
	root := filepath.Join(home, dshSessionsSubdir)
	var conflict string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.Type().IsRegular() && entry.Name() == "session.jsonl" {
			conflict = path
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("inspecting the destination DeepSeek Harness sessions root: %w", err)
	}
	return conflict, nil
}

// VerifyDSHSessionStructure reads the installed log back through the inherited AgentsView DeepSeek
// Harness reader and compares it with what the writer intended to carry. sessionsDir is the harness's
// sessions root; targetPath is the file the conversion published (or the dry run's copy).
func VerifyDSHSessionStructure(
	ctx context.Context, sessionsDir string, session DSHSessionLog, cfg config.Config,
) (StructureVerification, error) {
	verification, err := verifyStructure(ctx, sessionsDir, parser.AgentDeepSeekHarness,
		structureMethodDSH, "DeepSeek Harness", structureReaderDSH,
		filepath.Join(sessionsDir, filepath.FromSlash(session.Directory), session.FileName),
		os.ReadFile,
		func(readBack Conversation, installed []byte) roundTripComparison {
			return compareDSHRoundTrip(session, readBack, installed)
		}, cfg)
	if err != nil {
		return verification, err
	}
	return verification, nil
}

// dshRoundTripReader is the inherited DeepSeek Harness reader's own rules for the read-back walk: a
// tool-result record is a system-classified message with no dialogue, and only the user and assistant
// roles carry conversation text.
func dshRoundTripReader() roundTripReader {
	return roundTripReader{
		classifiesAway: func(message Message) bool { return message.IsSystem },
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
	}
}

// compareDSHRoundTrip names every way the log's read-back differs from the target document. Dialogue is
// also compared against the installed records' own text blocks, because the inherited reader classifies
// a tool-result record away and the dialogue walk is where those blocks are otherwise invisible.
func compareDSHRoundTrip(session DSHSessionLog, readBack Conversation, installed []byte) roundTripComparison {
	reader := dshRoundTripReader()
	intended := intendedRoundTripEvidence(session.Items, reader)
	read := readRoundTripEvidence(readBack, reader)
	dialogue := compareDialogue(intended.dialogue, read.dialogue, dshInstalledDialogue(installed))
	comparison := roundTripComparison{notReadBackVerbatim: dialogue.notReadBackVerbatim}
	comparison.differences = append(comparison.differences, dialogue.differences...)
	comparison.differences = append(comparison.differences,
		compareSequences(categoryToolCall, compareAsMultiset, intended.calls, read.calls, false)...)
	comparison.differences = append(comparison.differences,
		compareSequences(categoryToolResult, compareAsMultiset, intended.results, read.results, false)...)
	return comparison
}

// dshDecompressLog answers the plaintext of a converted log's concatenated Zstandard frames.
func dshDecompressLog(installed []byte) ([]byte, error) {
	reader, err := zstd.NewReader(bytes.NewReader(installed))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	return plain, nil
}

// dshInstalledDialogue reads the dialogue the installed log's own records hold, in the log's order: a
// user message's text blocks and an assistant message's text blocks, each with the role it was written
// as. This is the writer's own artifact being read back, not a second decoder for DSH's format: the
// shapes are exactly the ones this writer emits.
func dshInstalledDialogue(installed []byte) dialogueRecords {
	plain, err := dshDecompressLog(installed)
	if err != nil {
		return newDialogueRecords(nil)
	}
	var keys []string
	for _, line := range bytes.Split(plain, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var record struct {
			Type string `json:"type"`
			Data struct {
				Content []dshBlock `json:"content"`
				Message struct {
					Content []dshBlock `json:"content"`
				} `json:"message"`
			} `json:"data"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			continue
		}
		var kind TargetItemKind
		var blocks []dshBlock
		switch record.Type {
		case "user/message":
			kind, blocks = ItemUser, record.Data.Content
		case "assistant/message":
			kind, blocks = ItemAssistant, record.Data.Message.Content
		default:
			continue
		}
		for _, block := range blocks {
			if block.Type == "text" && block.Text != "" {
				keys = append(keys, dialogueKey(string(kind), block.Text))
			}
		}
	}
	return newDialogueRecords(keys)
}

// dshLogHeaderAndEvents is only used by tests to inspect a converted log's own bytes.
type dshLogHeaderAndEvents struct {
	Header dshLogHeader
	Events []dshLogEvent
}

// dshReadLogBytes decodes one converted log into its header and events; a test-facing helper that
// asserts the writer's own artifact.
func dshReadLogBytes(data []byte) (dshLogHeaderAndEvents, error) {
	plain, err := dshDecompressLog(data)
	if err != nil {
		return dshLogHeaderAndEvents{}, err
	}
	lines := strings.Split(strings.TrimSuffix(string(plain), "\n"), "\n")
	if len(lines) == 0 {
		return dshLogHeaderAndEvents{}, fmt.Errorf("the log holds no lines")
	}
	var header dshLogHeader
	if err := json.Unmarshal([]byte(lines[0]), &header); err != nil {
		return dshLogHeaderAndEvents{}, err
	}
	decoded := dshLogHeaderAndEvents{Header: header}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event dshLogEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return dshLogHeaderAndEvents{}, err
		}
		decoded.Events = append(decoded.Events, event)
	}
	return decoded, nil
}
