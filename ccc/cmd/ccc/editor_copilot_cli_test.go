package main

import (
	"strings"
	"testing"
)

func verifyEditorCopilotContinue(
	t *testing.T, provider, sessionID, wantAgent string, forbiddenAgents []string,
) string {
	t.Helper()
	continueEnvironment(t)
	binary := stubTargetBinary(t)
	t.Setenv(stubLoadModeEnv, stubLoadSelfMode)
	working := t.TempDir()
	origWD := processWorkingDir
	processWorkingDir = func() string { return working }
	t.Cleanup(func() { processWorkingDir = origWD })

	ref := provider + ":" + sessionID
	code, stdout, stderr := runCLI(t, "continue", ref, "--to", "codex", "--target-binary", binary, "--verify", "load")
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		ref + " → codex",
		"source agent: " + wantAgent,
		"working dir:  " + working,
		"target id:",
		"resume:",
		"carried-with-caveat: session_cwd ×1",
		"omitted:      unresolved_dialogue ×2",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("human block missing %q:\n%s", want, stdout)
		}
	}
	for _, bad := range forbiddenAgents {
		if strings.Contains(stdout, "source agent: "+bad+"\n") {
			t.Errorf("human block mislabeled agent as %q:\n%s", bad, stdout)
		}
	}

	code, stdout, stderr = runCLI(t, "continue", ref, "--to", "codex", "--target-binary", binary, "--verify", "load", "--json")
	doc := continueDocumentOf(t, code, stdout, stderr)
	source, _ := doc["source"].(map[string]any)
	identity, _ := source["identity"].(map[string]any)
	target, _ := doc["target_session"].(map[string]any)
	if identity["provider"] != provider || identity["agent"] != wantAgent ||
		target["provider"] != "codex" || target["cwd"] != working {
		t.Errorf("JSON mismatch: identity=%+v target=%+v", identity, target)
	}

	code, stdout, stderr = runCLI(t, "continue", ref, "--to", provider)
	if code != exitUsage {
		t.Errorf("--to %s: exit %d, want exitUsage (stdout %q)", provider, code, stdout)
	}
	for _, want := range []string{provider, "this build writes codex, claude, pi, omp, opencode, dsh"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("refusal missing %q: %q", want, stderr)
		}
	}
	return binary
}

func TestContinueFromAVSCodeCopilotSessionNamesItsSourceAndRecordsTheCallersDirectory(t *testing.T) {
	verifyEditorCopilotContinue(t, "vscode-copilot", vscodeCopilotSessionID, "VSCode Copilot", []string{"Copilot"})
}

func TestHelpDistinguishesTheVSCodeCopilotSource(t *testing.T) {
	code, stdout, stderr := runCLI(t, "help")
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	flat := strings.Join(strings.Fields(stdout), " ")
	for _, want := range []string{
		"vscode-copilot names a VS Code chat session",
		"a different source from the GitHub Copilot CLI (copilot) and Visual Studio Copilot",
		"this build writes no chat session back into the editor",
		"ccc continue vscode-copilot:" + vscodeCopilotSessionID + " --to codex",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("help missing %q", want)
		}
	}
}

func TestContinueFromAVisualStudioCopilotTraceNamesItsSourceAndRefusesAnEmptyOne(t *testing.T) {
	binary := verifyEditorCopilotContinue(t, "visualstudio-copilot", visualStudioCopilotSessionID,
		"Visual Studio Copilot", []string{"VSCode Copilot", "Copilot"})

	code, stdout, stderr := runCLI(t, "continue", "visualstudio-copilot:"+visualStudioCopilotUsageOnlySessionID,
		"--to", "codex", "--target-binary", binary, "--json")
	if code != exitFailure {
		t.Fatalf("usage-only trace: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	refusal := decodeJSONMap(t, stdout)
	detail, ok := refusal["detail"].(string)
	if !ok {
		t.Fatalf("refusal detail is not a string: %+v", refusal)
	}
	if refusal["state"] != "no-transferable-conversation" ||
		refusal["provider"] != "visualstudio-copilot" ||
		refusal["session_id"] != visualStudioCopilotUsageOnlySessionID ||
		!strings.Contains(detail, "no transferable conversation") ||
		!strings.Contains(stderr, "no transferable conversation") {
		t.Errorf("unexpected usage-only refusal: %+v stderr=%q", refusal, stderr)
	}
	if _, wrote := refusal["target_session"]; wrote {
		t.Errorf("refusal names a target_session: %+v", refusal)
	}
}

func TestHelpDistinguishesTheVisualStudioCopilotSource(t *testing.T) {
	code, stdout, stderr := runCLI(t, "help")
	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	flat := strings.Join(strings.Fields(stdout), " ")
	for _, want := range []string{
		"visualstudio-copilot names a Visual Studio Copilot conversation recorded as OpenTelemetry spans",
		"holds no transferable conversation, and a run says so instead of presenting the counts as history",
		"a different source from VS Code Copilot (vscode-copilot) and the GitHub Copilot CLI (copilot)",
		"this build writes no Visual Studio-native session",
		"ccc continue visualstudio-copilot:" + visualStudioCopilotSessionID + " --to codex",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("help missing %q", want)
		}
	}
}
