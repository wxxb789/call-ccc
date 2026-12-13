// Command fixturegen deterministically writes the sanitized native session fixtures and growth
// fragments pinned by internal/ccc/fixtures_parse_test.go:
//
//	go run ./internal/ccc/fixturegen
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	growthQuestion = "What budget do retries share per session?"
	growthAnswer   = "The retry budget is 120 seconds per session, held in internal/retry/budget.go."
)

func fixtureFiles() map[string]string {
	return map[string]string{
		filepath.Join("claude", claudeProject, claudeSessionID+".jsonl"):                     canonicalJSONL(claudeSession()),
		filepath.Join("claude", claudeToolingProject, claudeToolingSessionID+".jsonl"):       canonicalJSONL(claudeToolingSession()),
		filepath.Join("claude", claudeCompactionProject, claudeCompactionSessionID+".jsonl"): canonicalJSONL(claudeCompactionSession()),
		filepath.Join("claude", claudeRedactionProject, claudeRedactionSessionID+".jsonl"):   canonicalJSONL(claudeRedactionSession()),
		filepath.Join("claude", claudeReasoningProject, claudeReasoningSessionID+".jsonl"):   canonicalJSONL(claudeReasoningSession()),
		filepath.Join("codex", "2026", "05", "04", codexRollout+".jsonl"):                    canonicalJSONL(codexSession()),
		filepath.Join("codex", "2026", "05", "06", codexPatchRollout+".jsonl"):               canonicalJSONL(codexPatchSession()),
		filepath.Join("codex", "2026", "05", "08", codexCompactionRollout+".jsonl"):          canonicalJSONL(codexCompactionSession()),
		filepath.Join("codex", "2026", "05", "09", codexRedactionRollout+".jsonl"):           canonicalJSONL(codexRedactionSession()),
		filepath.Join("codex", "2026", "05", "10", codexReasoningRollout+".jsonl"):           canonicalJSONL(codexReasoningSession()),
		filepath.Join("pi", piSessionID+".jsonl"):                                            canonicalJSONL(piSession()),
		filepath.Join("pi", piHistorySessionID+".jsonl"):                                     canonicalJSONL(piHistorySession()),
		filepath.Join("pi", piBranchSwitchSessionID+".jsonl"):                                canonicalJSONL(piBranchSwitchSession()),
		// OMP discovery requires one project directory below the sessions root; `--…--` is the
		// host-independent absolute-path spelling.
		filepath.Join("omp", "--home-user-code-example-api--", ompSessionID+".jsonl"):    canonicalJSONL(ompSession()),
		filepath.Join("omp", "--home-user-code-history--", ompHistorySessionID+".jsonl"): canonicalJSONL(ompHistorySession()),
		filepath.Join("omp", "--home-user-code-archive--", ompBranchSessionID+".jsonl"):  canonicalJSONL(ompBranchSession()),
		// OpenCode sessions live in SQLite; the committed fixture is the compact `session export`
		// document that consumers materialize via opencodefixture or `opencode session import`.
		filepath.Join("opencode", openCodeSessionID+".json"):                   canonicalJSONL(marshal(openCodeSession())),
		filepath.Join("dsh", dshProject, dshSessionID, "session.jsonl"):        canonicalJSONL(dshSession()),
		filepath.Join("dsh", dshV4Project, dshV4SessionID, "session.v4.jsonl"): canonicalJSONL(dshVersionFourSession()),
		// A VS Code chat session is discovered through the workspaceStorage directory the editor writes:
		// the manifest names the folder, the chatSessions document the conversation.
		filepath.Join("vscode-copilot", "workspaceStorage", vscodeCopilotWorkspaceHash, "workspace.json"): canonicalJSONL(
			marshal(vscodeCopilotWorkspaceManifest())),
		filepath.Join("vscode-copilot", "workspaceStorage", vscodeCopilotWorkspaceHash, "chatSessions",
			vscodeCopilotSessionID+".json"): canonicalJSONL(marshal(vscodeCopilotSession())),
		// Both traces sit directly under the provider's trace root, one conversation each.
		filepath.Join("visualstudio-copilot", vsCopilotTraceFile):      canonicalJSONL(vsCopilotConversationTrace()),
		filepath.Join("visualstudio-copilot", vsCopilotUsageTraceFile): canonicalJSONL(vsCopilotUsageOnlyTrace()),
		// A Copilot CLI session is a directory under the harness's own session-state root: its event
		// log and the workspace metadata the harness lists it from.
		filepath.Join("copilot", "session-state", copilotSessionID, "events.jsonl"): canonicalJSONL(
			copilotSession()),
		filepath.Join("copilot", "session-state", copilotSessionID, "workspace.yaml"): copilotWorkspace(),
	}
}

func growthFiles() map[string]string {
	return map[string]string{
		"claude-complete-turn.jsonl":     canonicalJSONL(claudeGrowthTurn()),
		"codex-complete-turn.jsonl":      canonicalJSONL(codexGrowthTurn()),
		"codex-reasoning-only.jsonl":     canonicalJSONL(codexGrowthReasoning()),
		"pi-complete-turn.jsonl":         canonicalJSONL(piGrowthTurn()),
		"omp-complete-turn.jsonl":        canonicalJSONL(ompGrowthTurn()),
		"claude-unfinished-record.jsonl": claudeGrowthTail,
		"codex-unfinished-record.jsonl":  codexGrowthTail,
	}
}

func mustMarshal(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

func marshal(value map[string]any) string {
	return string(mustMarshal(value))
}

// canonicalJSONL re-encodes every complete JSON line with encoding/json (sorted object keys) so
// fixtures remain byte-identical across runs; deliberately truncated lines pass through untouched.
func canonicalJSONL(content string) string {
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var value any
		if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
			continue
		}
		lines[index] = string(mustMarshal(value))
	}
	return strings.Join(lines, "\n") + "\n"
}

func main() {
	root := flag.String("root", filepath.Join("internal", "ccc", "testdata", "fixtures"),
		"directory to write the fixtures into (relative to the working directory)")
	growth := flag.String("growth-root", filepath.Join("internal", "ccc", "testdata", "growth"),
		"directory to write the growth fragments into (relative to the working directory)")
	flag.Parse()

	writeAll(*root, fixtureFiles())
	writeAll(*growth, growthFiles())
}

func writeAll(root string, files map[string]string) {
	relatives := make([]string, 0, len(files))
	for relative := range files {
		relatives = append(relatives, relative)
	}
	sort.Strings(relatives)
	paths := make([]string, 0, len(files))
	for _, relative := range relatives {
		target := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "fixturegen:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(target, []byte(files[relative]), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "fixturegen:", err)
			os.Exit(1)
		}
		paths = append(paths, target)
	}
	for _, p := range paths {
		fmt.Println("wrote", p)
	}
}
