package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
)

func TestContinueReportsAFailedVerificationAsAFailure(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	if code, _, stderr := runCLI(t, continueArgs(sessionID, "--verify", "none")...); code != exitOK {
		t.Fatalf("--verify none exit %d: %s", code, stderr)
	}
	if code, _, _ := runCLI(t, continueArgs(sessionID)...); code != exitOK {
		t.Fatalf("absent harness exit %d, want exitOK", code)
	}
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", stubTargetBinary(t), "--json")
	if code != exitFailure {
		t.Fatalf("refusing stub exit %d, want exitFailure (stderr %q)", code, stderr)
	}
	doc := decodeJSONMap(t, stdout)
	target, _ := doc["target_session"].(map[string]any)
	load := verificationBlock(t, doc, "load")
	if target["binary_found"] != true || load["state"] != ccc.VerificationStateNotVerified ||
		!strings.Contains(fmt.Sprint(load["detail"]), "the stub harness refuses thread/resume") {
		t.Errorf("unexpected failed-verify doc: target=%+v load=%+v", target, load)
	}
}

func withStubbedContinueRun(t *testing.T, fn func(context.Context, ccc.ContinueOptions) (ccc.ContinueResult, error)) {
	t.Helper()
	orig := continueRun
	continueRun = fn
	t.Cleanup(func() { continueRun = orig })
}

func TestContinueWritesTheReportOfAFailureAfterPublication(t *testing.T) {
	_, targetHome := continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	const session = "01a1e000-0000-7000-8000-000000000001"
	installed := filepath.Join(targetHome, "sessions", "2026", "05", "04", "rollout-2026-05-04T09-15-00-"+session+".jsonl")
	failure := errors.New("removing the temporary file " + filepath.Join(filepath.Dir(installed), ".rollout.tmp-1") + ": remove: the file is in use")
	warning := "the run stopped after the conversion: " + failure.Error()
	report := ccc.ContinueResult{
		Ref: ccc.Ref{Provider: "claude", ID: sessionID}, Target: ccc.TargetCodex,
		Conversion: ccc.ConversionReport{State: ccc.ConversionStateConverted, Format: ccc.CodexTargetFormat},
		TargetSession: ccc.TargetReport{
			Provider: ccc.TargetCodex, Home: targetHome, SessionID: session, FileName: filepath.Base(installed),
			Path: installed, ResumeCommand: "codex resume " + session, ExecResumeCommand: "codex exec resume " + session + " <prompt>",
		},
		Installation: ccc.InstallationReport{
			State: ccc.InstallationStateInstalled, Path: installed, Mechanism: "hard-link", Created: true,
			SourceCheckState: ccc.SourceCheckNotVerified, Detail: "the run stopped before this check ran: " + failure.Error(),
		},
		Verification: ccc.VerificationReport{
			Structure: ccc.StructureVerification{State: ccc.VerificationStateNotVerified, Detail: "the run stopped"},
			Load:      ccc.LoadVerification{State: ccc.VerificationStateNotVerified, Detail: "the run stopped"},
			Resume:    ccc.ResumeVerification{State: ccc.VerificationStateNotRequested, Detail: "not requested (--verify load)"},
		},
		Warnings: []string{warning},
	}
	withStubbedContinueRun(t, func(context.Context, ccc.ContinueOptions) (ccc.ContinueResult, error) { return report, failure })

	for _, asJSON := range []bool{false, true} {
		name, args := "report", continueArgs(sessionID)
		if asJSON {
			name, args = "report --json", append(args, "--json")
		}
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, args...)
			if code != exitFailure || strings.TrimSpace(stdout) == "" ||
				!strings.Contains(stderr, failure.Error()) || !strings.Contains(stderr, warning) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			if !asJSON {
				if !strings.Contains(stdout, "resume:       codex resume "+session) ||
					!strings.Contains(stdout, "installed:    "+installed) {
					t.Errorf("human block missing installed identity:\n%s", stdout)
				}
				return
			}
			doc := decodeJSONMap(t, stdout)
			ts, _ := doc["target_session"].(map[string]any)
			inst, _ := doc["installation"].(map[string]any)
			if ts["session_id"] != session || ts["path"] != installed ||
				inst["state"] != ccc.InstallationStateInstalled || inst["source_check_state"] != ccc.SourceCheckNotVerified {
				t.Errorf("JSON mismatch: target=%+v install=%+v", ts, inst)
			}
		})
	}

	continueRun = func(context.Context, ccc.ContinueOptions) (ccc.ContinueResult, error) {
		return ccc.ContinueResult{}, errors.New("no readable source session")
	}
	code, stdout, stderr := runCLI(t, continueArgs(sessionID, "--json")...)
	if code != exitFailure || strings.TrimSpace(stdout) != "" || !strings.Contains(stderr, "no readable source session") {
		t.Errorf("no-report failure: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestContinueHumanOutputReportsAPrePublicationFailure(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("not a directory\n"), 0o600); err != nil {
		t.Fatalf("writing blocker: %v", err)
	}
	blockedHome := filepath.Join(blocker, "home")
	code, stdout, stderr := runCLI(t, continueArgs(sessionID, "--target-home", blockedHome)...)
	if code != exitFailure ||
		!strings.Contains(stdout, "converted:    codex-rollout-jsonl") ||
		!strings.Contains(stdout, "installed:    "+ccc.InstallationStateNotInstalled+" (nothing was published under "+blockedHome+")") ||
		strings.Contains(stdout, "installed:    "+blockedHome) ||
		strings.Count(stdout, " (proposed; nothing was installed)") != 3 ||
		!strings.Contains(stderr, "creating "+blockedHome) {
		t.Errorf("pre-pub human block: exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}

	code, stdout, stderr = runCLI(t, continueArgs(sessionID, "--target-home", blockedHome, "--json")...)
	if code != exitFailure {
		t.Fatalf("JSON exit %d, stderr %q", code, stderr)
	}
	doc := decodeJSONMap(t, stdout)
	ts, _ := doc["target_session"].(map[string]any)
	inst, _ := doc["installation"].(map[string]any)
	if inst["state"] != ccc.InstallationStateNotInstalled || fmt.Sprint(inst["path"]) != "<nil>" && inst["path"] != "" ||
		ts["session_id"] == "" || (ts["path"] != nil && ts["path"] != "") {
		t.Errorf("pre-pub JSON: target=%+v install=%+v", ts, inst)
	}
}

func TestContinueHumanOutputReportsAnUnresolvedInstallation(t *testing.T) {
	_, targetHome := continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	const targetID = "01a1e000-0000-7000-8000-000000000002"
	failure := fmt.Errorf("%w: the harness's own importer failed (it answered nothing) and the store "+
		"could not answer whether it holds this session (unable to open database file)", ccc.ErrInstallationUnresolved)
	report := ccc.ContinueResult{
		Ref: ccc.Ref{Provider: "claude", ID: sessionID}, Target: ccc.TargetOpenCode,
		Conversion: ccc.ConversionReport{State: ccc.ConversionStateConverted, Format: ccc.OpenCodeTargetFormat},
		TargetSession: ccc.TargetReport{
			Provider: ccc.TargetOpenCode, Home: targetHome, SessionID: targetID,
			ResumeCommand:     "XDG_DATA_HOME=" + filepath.Dir(targetHome) + " opencode run --standalone --session " + targetID,
			ExecResumeCommand: "XDG_DATA_HOME=" + filepath.Dir(targetHome) + " opencode run --standalone --session " + targetID + " \"<prompt>\"",
		},
		Installation: ccc.InstallationReport{
			State: ccc.InstallationStateUnresolved, SourceCheckState: ccc.SourceCheckNotVerified,
			Detail: "the run stopped before this check ran: " + failure.Error(),
		},
		Verification: ccc.VerificationReport{
			Structure: ccc.StructureVerification{State: ccc.VerificationStateNotVerified, Detail: "the run stopped"},
			Load:      ccc.LoadVerification{State: ccc.VerificationStateNotVerified, Detail: "the run stopped"},
			Resume:    ccc.ResumeVerification{State: ccc.VerificationStateNotRequested, Detail: "not requested (--verify load)"},
		},
		Warnings: []string{"the run stopped after the conversion: " + failure.Error()},
	}
	withStubbedContinueRun(t, func(context.Context, ccc.ContinueOptions) (ccc.ContinueResult, error) { return report, failure })

	code, stdout, stderr := runCLI(t, continueArgs(sessionID)...)
	if code != exitFailure {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for _, want := range []string{
		"installed:    " + ccc.InstallationStateUnresolved + " (whether the store under " + targetHome + " holds this session could not be established)",
		"resume:       XDG_DATA_HOME=" + filepath.Dir(targetHome) + " opencode run --standalone --session " + targetID + " (proposed; installation unresolved)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "nothing was published") ||
		strings.Contains(stdout, "(proposed; nothing was installed)") ||
		strings.Count(stdout, "(proposed; installation unresolved)") != 3 {
		t.Errorf("unexpected unresolved wording:\n%s", stdout)
	}

	code, stdout, stderr = runCLI(t, append(continueArgs(sessionID), "--json")...)
	if code != exitFailure {
		t.Fatalf("JSON exit %d, stderr %q", code, stderr)
	}
	var doc struct {
		TargetSession struct {
			SessionID string `json:"session_id"`
			Path      string `json:"path"`
		} `json:"target_session"`
		Installation struct {
			State string `json:"state"`
			Path  string `json:"path"`
		} `json:"installation"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if doc.Installation.State != ccc.InstallationStateUnresolved || doc.Installation.Path != "" ||
		doc.TargetSession.SessionID != targetID || doc.TargetSession.Path != "" {
		t.Errorf("unexpected unresolved JSON: %+v", doc)
	}
}

func TestCodexLoadVerificationRequiresTheSessionsOwnRecord(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	binary := stubTargetBinary(t)

	t.Setenv(stubLoadModeEnv, stubLoadSelfMode)
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", binary, "--verify", "load", "--json")
	doc := continueDocumentOf(t, code, stdout, stderr)
	load := verificationBlock(t, doc, "load")
	target, _ := doc["target_session"].(map[string]any)
	if load["state"] != ccc.VerificationStateVerified || load["path"] != target["path"] {
		t.Fatalf("self load = %+v target = %+v", load, target)
	}

	for _, tc := range []struct{ mode, wantDetail string }{
		{stubLoadOtherMode, "not the conversion's own session"},
		{stubLoadOtherPathMode, "not the installed file"},
	} {
		_, home := continueEnvironment(t)
		t.Setenv(stubLoadModeEnv, tc.mode)
		code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
			"--target-binary", binary, "--target-home", home, "--verify", "load", "--json")
		if code != exitFailure {
			t.Fatalf("mode=%s exit=%d stderr=%q", tc.mode, code, stderr)
		}
		failed := verificationBlock(t, decodeJSONMap(t, stdout), "load")
		if failed["state"] != ccc.VerificationStateNotVerified || !strings.Contains(fmt.Sprint(failed["detail"]), tc.wantDetail) {
			t.Errorf("mode=%s load=%+v, want detail %q", tc.mode, failed, tc.wantDetail)
		}
	}
}

func TestResumeVerificationRequiresTheTurnToAppendToTheSession(t *testing.T) {
	continueEnvironment(t)
	shellUnsafeHome(t)
	sessionID, _ := claudeFixture(t)
	binary := stubTargetBinary(t)

	t.Setenv(stubLoadModeEnv, stubLoadSelfMode)
	t.Setenv(stubTurnModeEnv, stubTurnGrowMode)
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", binary, "--verify", "resume", "--resume-prompt", "answer only from this conversation", "--json")
	doc := continueDocumentOf(t, code, stdout, stderr)
	resume := verificationBlock(t, doc, "resume")
	target, _ := doc["target_session"].(map[string]any)
	if resume["state"] != ccc.VerificationStateVerified ||
		numberField(t, resume, "session_bytes_after") <= numberField(t, resume, "session_bytes_before") ||
		numberField(t, resume, "exit_code") != 0 {
		t.Fatalf("grow resume = %+v", resume)
	}
	cmd := fmt.Sprint(resume["command"])
	for _, want := range []string{"exec resume " + fmt.Sprint(target["session_id"]), "--skip-git-repo-check", "CODEX_HOME='" + fmt.Sprint(target["home"]) + "'"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("resume command %q missing %q", cmd, want)
		}
	}

	for _, tc := range []struct {
		mode       string
		wantDetail string
		wantExit   int
	}{
		{stubTurnSilentMode, "did not grow", 0},
		{stubTurnFailMode, fmt.Sprintf("exited %d", stubTurnFailCode), stubTurnFailCode},
	} {
		_, home := continueEnvironment(t)
		t.Setenv(stubTurnModeEnv, tc.mode)
		code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
			"--target-binary", binary, "--target-home", home, "--verify", "resume",
			"--resume-prompt", "answer only from this conversation", "--json")
		if code != exitFailure {
			t.Fatalf("mode=%s exit=%d stderr=%q", tc.mode, code, stderr)
		}
		block := verificationBlock(t, decodeJSONMap(t, stdout), "resume")
		if block["state"] != ccc.VerificationStateNotVerified || !strings.Contains(fmt.Sprint(block["detail"]), tc.wantDetail) {
			t.Errorf("mode=%s resume=%+v, want detail %q", tc.mode, block, tc.wantDetail)
		}
		if tc.wantExit != 0 && int(numberField(t, block, "exit_code")) != tc.wantExit {
			t.Errorf("mode=%s exit_code=%v, want %d", tc.mode, block["exit_code"], tc.wantExit)
		}
	}
}

func TestProviderBindingIsTheTargetsOwnAnswer(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	binary := stubTargetBinary(t)

	t.Setenv(stubProviderEnv, "a-stub-provider")
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", binary, "--verify", "none", "--json")
	doc := continueDocumentOf(t, code, stdout, stderr)
	target, _ := doc["target_session"].(map[string]any)
	if target["model_provider"] != "a-stub-provider" || target["model_provider_source"] != "target-thread-defaults" {
		t.Fatalf("thread defaults target = %+v", target)
	}
	if meta := sessionMetaOf(t, target["path"].(string)); meta["model_provider"] != "a-stub-provider" {
		t.Errorf("session_meta provider = %v", meta["model_provider"])
	}

	_, otherHome := continueEnvironment(t)
	t.Setenv(stubProviderEnv, "")
	t.Setenv(stubConfigProviderEnv, "a-configured-provider")
	code, stdout, stderr = runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", binary, "--target-home", otherHome, "--verify", "none", "--json")
	doc = continueDocumentOf(t, code, stdout, stderr)
	target, _ = doc["target_session"].(map[string]any)
	if target["model_provider"] != "a-configured-provider" || target["model_provider_source"] != "target-config" {
		t.Errorf("config provider target = %+v", target)
	}

	_, dryHome := continueEnvironment(t)
	code, stdout, stderr = runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", binary, "--target-home", dryHome, "--dry-run", "--verify", "none", "--json")
	doc = continueDocumentOf(t, code, stdout, stderr)
	target, _ = doc["target_session"].(map[string]any)
	if p := target["model_provider"]; p != nil && p != "" {
		t.Errorf("dry run recorded provider %v", p)
	}
	if target["model_provider_source"] != "unrecorded" || !strings.Contains(fmt.Sprint(target["model_provider_detail"]), "dry run") {
		t.Errorf("dry run provider metadata = %+v", target)
	}
	if warnings, _ := doc["warnings"].([]any); !strings.Contains(fmt.Sprint(warnings...), "records no model provider") {
		t.Errorf("dry run missing provider warning: %v", warnings)
	}
}
