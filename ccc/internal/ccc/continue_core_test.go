package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestContinueConvertsInstallsAndReadsBackTheFixture(t *testing.T) {
	cfg := fixtureConfig(t)
	sourcePath := claudeFixtureFile(t)
	sourceBefore := hashFile(t, sourcePath)

	targetHome := t.TempDir()
	unrelated := filepath.Join(targetHome, codexSessionsSubdir, "2026", "01", "02", "rollout-2026-01-02T00-00-00-unrelated.jsonl")
	if err := os.MkdirAll(filepath.Dir(unrelated), 0o700); err != nil {
		t.Fatalf("creating unrelated dir: %v", err)
	}
	if err := os.WriteFile(unrelated, []byte("{\"type\":\"session_meta\",\"payload\":{\"id\":\"unrelated\"}}\n"), 0o600); err != nil {
		t.Fatalf("writing unrelated session: %v", err)
	}
	unrelatedBefore := hashFile(t, unrelated)

	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, TargetHome: targetHome})

	if result.Conversion.State != ConversionStateConverted || result.Conversion.ReadFrom != "source" {
		t.Errorf("conversion = %+v, want converted from source", result.Conversion)
	}
	want := Carried{Messages: 5, UserMessages: 2, AssistantMessages: 3, ToolCalls: 1, ToolResults: 1, CompactionBoundaries: 1, Turns: 2}
	got := result.Conversion.Carried
	got.Bytes = 0
	if got != want {
		t.Errorf("carried = %+v, want %+v", got, want)
	}
	if result.Conversion.Carried.Bytes == 0 {
		t.Error("conversion reports 0 bytes")
	}
	if loss := lossCount(t, result.Conversion.Losses, "malformed_source_lines"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
		t.Errorf("malformed_source_lines = %+v, want count=1 omitted", loss)
	}
	if result.Conversion.SourceFidelity.MalformedLines != 1 {
		t.Errorf("source fidelity = %+v, want MalformedLines=1", result.Conversion.SourceFidelity)
	}
	if result.Installation.State != InstallationStateInstalled || !result.Installation.Created ||
		result.Installation.SourceCheckState != SourceCheckUnchanged {
		t.Errorf("installation = %+v", result.Installation)
	}
	installed := result.Installation.Path
	wantPath := filepath.Join(targetHome, codexSessionsSubdir, "2026", "05", "04",
		"rollout-2026-05-04T09-15-00-"+result.TargetSession.SessionID+".jsonl")
	if installed != result.TargetSession.Path || installed != wantPath {
		t.Errorf("installed=%q targetPath=%q want=%q", installed, result.TargetSession.Path, wantPath)
	}
	info, err := os.Stat(installed)
	if err != nil {
		t.Fatalf("stat installed: %v", err)
	}
	if runtime.GOOS == "windows" {
		if codexSessionFileMode.Perm() != 0o600 {
			t.Errorf("codexSessionFileMode = %v, want 0600", codexSessionFileMode)
		}
	} else if perm := info.Mode().Perm(); perm != codexSessionFileMode.Perm() || perm&0o077 != 0 {
		t.Errorf("permissions = %v, want %o", perm, codexSessionFileMode.Perm())
	}
	ts := result.TargetSession
	if len(ts.FormatLimits) == 0 || ts.SessionID == claudeFixtureRef.ID ||
		!strings.Contains(ts.ResumeCommand, ts.SessionID) ||
		ts.Cwd != "/home/user/code/example-api" || ts.CLIVersion != CodexFormatVersion ||
		ts.CLIVersionSource != "writer-pin" || ts.BinaryFound ||
		ts.ModelProvider != "" || ts.ProviderSource != "unrecorded" {
		t.Errorf("unexpected TargetSession: %+v", ts)
	}
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v", result.Verification.Structure)
	}
	rb := result.Verification.Structure.ReadBack
	if rb.SessionID != "codex:"+ts.SessionID || rb.ToolCalls != 1 || rb.ToolResults != 1 || rb.CompactionBoundaries != 1 {
		t.Errorf("read-back = %+v", rb)
	}
	if result.Verification.Structure.NotReadBackVerbatim != 0 {
		t.Errorf("not_read_back_verbatim = %d, want 0", result.Verification.Structure.NotReadBackVerbatim)
	}
	if result.Verification.Load.State != VerificationStateNotVerified ||
		!strings.Contains(result.Verification.Load.Detail, missingTargetBinary) || len(result.Warnings) == 0 {
		t.Errorf("load=%+v warnings=%v", result.Verification.Load, result.Warnings)
	}
	if after := hashFile(t, sourcePath); after != sourceBefore {
		t.Errorf("source changed: %s -> %s", sourceBefore, after)
	}
	if after := hashFile(t, unrelated); after != unrelatedBefore {
		t.Errorf("unrelated target changed: %s -> %s", unrelatedBefore, after)
	}
}

func TestContinueReportCarriesNoSourceContent(t *testing.T) {
	cfg := fixtureConfig(t)
	conv := readFixtureConversation(t, claudeFixtureRef)
	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg})
	if result.Source == nil || result.Source.FirstUserMessage != "" {
		t.Fatalf("source = %+v, want non-nil with empty FirstUserMessage", result.Source)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshalling report: %v", err)
	}
	if strings.Contains(string(encoded), "first_user_message") {
		t.Errorf("JSON carries first_user_message:\n%s", encoded)
	}
	for _, msg := range conv.Messages {
		if text := strings.TrimSpace(msg.Content); text != "" && strings.Contains(string(encoded), text) {
			t.Errorf("JSON carries source text %q:\n%s", text, encoded)
		}
	}
}

func TestContinueKeepsTheSourceAndItsDirectoryIntactForBothFixtures(t *testing.T) {
	cfg := fixtureConfig(t)
	before := hashTree(t, fixtureRoot(t))
	result := continueCodex(t, ContinueOptions{Ref: claudeToolingFixtureRef, Config: cfg, Verify: VerifyNone})
	if result.Verification.Structure.State != VerificationStateVerified {
		t.Fatalf("structure = %+v", result.Verification.Structure)
	}
	if after := hashTree(t, fixtureRoot(t)); !sameTree(before, after) {
		t.Errorf("fixture tree changed: %v -> %v", before, after)
	}
	for cat, want := range map[string]int{"reasoning_text": 2, "sidechain_messages": 1, "tool_result_outcomes": 1} {
		if loss := lossCount(t, result.Conversion.Losses, cat); loss.Count != want {
			t.Errorf("%s = %+v, want %d", cat, loss, want)
		}
	}
	if result.Conversion.Carried.ToolCalls != 3 || result.Conversion.Carried.ToolResults != 3 {
		t.Errorf("carried = %+v, want 3 calls and 3 results", result.Conversion.Carried)
	}
}

func TestContinueDryRunWritesNothing(t *testing.T) {
	cfg := fixtureConfig(t)
	targetHome := t.TempDir()
	before := hashTree(t, targetHome)
	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, TargetHome: targetHome, DryRun: true, Verify: VerifyNone})
	if result.Installation.State != InstallationStateNotInstalled || result.TargetSession.Path != "" ||
		result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("unexpected dry run: install=%+v path=%q struct=%+v",
			result.Installation, result.TargetSession.Path, result.Verification.Structure)
	}
	if got := hashTree(t, targetHome); len(got) != len(before) {
		t.Errorf("dry run wrote into target home: %d -> %d", len(before), len(got))
	}

	missingHome := filepath.Join(t.TempDir(), "fresh-home")
	result = continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, TargetHome: missingHome, DryRun: true, Verify: VerifyNone})
	if _, err := os.Stat(missingHome); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run created %s", missingHome)
	}
	if result.TargetSession.Home != missingHome || result.Installation.Created {
		t.Errorf("home=%q created=%v", result.TargetSession.Home, result.Installation.Created)
	}
	warnings := strings.Join(result.Warnings, "\n")
	if !strings.Contains(warnings, missingHome) || !strings.Contains(warnings, "does not exist") {
		t.Errorf("dry run missing absent-home warning: %v", result.Warnings)
	}
}

func TestContinueDryRunReportsWhatItVerified(t *testing.T) {
	cfg := fixtureConfig(t)
	for _, tc := range []struct{ level, loadState, resumeState string }{
		{VerifyNone, VerificationStateNotRequested, VerificationStateNotRequested},
		{VerifyLoad, VerificationStateNotVerified, VerificationStateNotRequested},
		{VerifyResume, VerificationStateNotVerified, VerificationStateNotVerified},
	} {
		t.Run(tc.level, func(t *testing.T) {
			result := continueCodex(t, ContinueOptions{
				Ref: claudeFixtureRef, Config: cfg, DryRun: true, Verify: tc.level,
				ResumePrompt: "a dry run must not run this turn",
			})
			if result.Verification.Structure.State != VerificationStateVerified {
				t.Errorf("structure = %+v", result.Verification.Structure)
			}
			if result.Verification.Load.State != tc.loadState || result.Verification.Resume.State != tc.resumeState {
				t.Errorf("load=%q resume=%q, want %q/%q",
					result.Verification.Load.State, result.Verification.Resume.State, tc.loadState, tc.resumeState)
			}
			for _, blk := range []struct{ name, state, detail string }{
				{"load", result.Verification.Load.State, result.Verification.Load.Detail},
				{"resume", result.Verification.Resume.State, result.Verification.Resume.Detail},
			} {
				if strings.TrimSpace(blk.detail) == "" ||
					(blk.state == VerificationStateNotVerified && !strings.Contains(blk.detail, "dry run")) {
					t.Errorf("%s state=%q detail=%q", blk.name, blk.state, blk.detail)
				}
			}
			if result.Installation.SourceCheckState != SourceCheckUnchanged || !strings.Contains(result.Installation.Detail, "sha256") {
				t.Errorf("installation = %+v", result.Installation)
			}
		})
	}
}

func TestInstallCodexRolloutNeverReplacesASession(t *testing.T) {
	conv := readFixtureConversation(t, claudeFixtureRef)
	rollout, err := ConvertToCodexRollout(conv, CodexTargetOptions{SessionID: "01a1e000-1111-7000-8000-000000000001"})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	home := t.TempDir()
	path, mechanism, err := InstallCodexRollout(rollout, home)
	if err != nil || mechanism == "" {
		t.Fatalf("installing: mechanism=%q err=%v", mechanism, err)
	}
	original := hashFile(t, path)
	second := rollout
	second.Data = []byte("{\"timestamp\":\"2026-05-04T09:15:00Z\",\"type\":\"session_meta\",\"payload\":{\"id\":\"replaced\"}}\n")
	if _, _, err := InstallCodexRollout(second, home); !errors.Is(err, ErrTargetExists) {
		t.Fatalf("err = %v, want ErrTargetExists", err)
	}
	if after := hashFile(t, path); after != original {
		t.Errorf("refused install changed existing session: %s -> %s", original, after)
	}
}

func TestInstallCodexRolloutPublishesByTheExclusiveLink(t *testing.T) {
	conv := readFixtureConversation(t, claudeFixtureRef)
	rollout, err := ConvertToCodexRollout(conv, CodexTargetOptions{SessionID: "01a1e000-2222-7000-8000-000000000001"})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	var linked [][2]string
	withLinkSessionHook(t, func(orig func(string, string) error, oldname, newname string) error {
		linked = append(linked, [2]string{oldname, newname})
		return orig(oldname, newname)
	})
	path, mechanism, err := InstallCodexRollout(rollout, t.TempDir())
	if err != nil || mechanism != "hard-link" {
		t.Fatalf("mechanism=%q err=%v", mechanism, err)
	}
	if len(linked) != 1 || linked[0][1] != path || !strings.Contains(filepath.Base(linked[0][0]), ".tmp-") {
		t.Fatalf("linked = %v, want single .tmp- -> %s", linked, path)
	}
	if _, err := os.Stat(linked[0][0]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp file survived at %s: %v", linked[0][0], err)
	}
}

func TestInstallCodexRolloutRefusesAFilesystemWithoutHardLinks(t *testing.T) {
	conv := readFixtureConversation(t, claudeFixtureRef)
	rollout, err := ConvertToCodexRollout(conv, CodexTargetOptions{SessionID: "01a1e000-3333-7000-8000-000000000001"})
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	withLinkSessionHook(t, func(_ func(string, string) error, _, _ string) error {
		return errors.New("link: the filesystem does not support it")
	})
	home := t.TempDir()
	path, _, err := InstallCodexRollout(rollout, home)
	if !errors.Is(err, ErrNoExclusiveInstall) || !strings.Contains(err.Error(), "hard links") || path != "" {
		t.Fatalf("path=%q err=%v, want ErrNoExclusiveInstall", path, err)
	}
	if entries := hashTree(t, home); len(entries) != 0 {
		t.Errorf("refused install left files: %v", entries)
	}
}

func TestContinuePrintsAResumeCommandThatSelectsTheInstallationHome(t *testing.T) {
	cfg := fixtureConfig(t)
	home := filepath.Join(t.TempDir(), "home with a space")
	binary := filepath.Join(t.TempDir(), "my tools", "codex")
	result := continueCodex(t, ContinueOptions{
		Ref: claudeFixtureRef, Config: cfg, TargetHome: home, TargetBinary: binary, Verify: VerifyNone,
	})
	id := result.TargetSession.SessionID
	ts := result.TargetSession
	if !slices.Equal(ts.ResumeArguments, []string{binary, "resume", id}) ||
		!slices.Equal(ts.ExecResumeArguments, []string{binary, "exec", "resume", id, "<prompt>"}) ||
		len(ts.ResumeEnvironment) != 1 || ts.ResumeEnvironment["CODEX_HOME"] != home {
		t.Errorf("unexpected invocation metadata: %+v", ts)
	}
	want := "CODEX_HOME='" + home + "' '" + binary + "' resume " + id
	wantExec := "CODEX_HOME='" + home + "' '" + binary + "' exec resume " + id + " '<prompt>'"
	if ts.ResumeCommand != want || ts.ExecResumeCommand != wantExec {
		t.Errorf("cmd=%q exec=%q", ts.ResumeCommand, ts.ExecResumeCommand)
	}
	if result.Installation.State != InstallationStateInstalled ||
		!strings.HasPrefix(result.Installation.Path, home+string(filepath.Separator)) {
		t.Errorf("installation = %+v", result.Installation)
	}
}

func TestCodexInvocationKeepsTheSpellingItsCallerGave(t *testing.T) {
	route, err := targetRouteFor(TargetCodex)
	if err != nil {
		t.Fatalf("Codex route missing: %v", err)
	}
	probed := filepath.Join(t.TempDir(), "ccc tools", "codex")
	inv := route.Invocation(
		convertedTarget{ID: "0c8e5f21-0000-4000-8000-000000000001"},
		targetInvocationInput{
			Binary: "codex",
			Probe:  harnessProbe{Binary: probed, Found: true, Version: "0.50.0"},
			Home:   filepath.Join(t.TempDir(), "ccc home"),
		},
	)
	if inv.WorkingDir != "" || inv.Arguments[0] != "codex" || inv.ExecArguments[0] != "codex" {
		t.Errorf("invocation = %+v, want empty WorkingDir and caller spelling codex", inv)
	}
}

func TestContinueRequiresAPromptBeforeItRunsATurn(t *testing.T) {
	home := t.TempDir()
	_, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: fixtureConfig(t),
		TargetHome: home, TargetBinary: missingTargetBinary, Verify: VerifyResume,
	})
	if err == nil || !strings.Contains(err.Error(), "resume-prompt") {
		t.Fatalf("err = %v, want missing resume-prompt error", err)
	}
	if entries := hashTree(t, home); len(entries) != 0 {
		t.Errorf("refused run wrote into home: %v", entries)
	}
}

func TestContinueRefusesAnUnsupportedTargetOrLevel(t *testing.T) {
	cfg := fixtureConfig(t)
	for _, tc := range []struct {
		name   string
		opts   ContinueOptions
		expect error
	}{
		{"no target", ContinueOptions{Ref: claudeFixtureRef, Config: cfg, TargetHome: t.TempDir()}, ErrUnsupportedTarget},
		{"target this build does not write", ContinueOptions{Ref: claudeFixtureRef, Target: "gemini", Config: cfg, TargetHome: t.TempDir()}, ErrUnsupportedTarget},
		{"empty target", ContinueOptions{Ref: claudeFixtureRef, Target: " ", Config: cfg, TargetHome: t.TempDir()}, ErrUnsupportedTarget},
		{"unknown level", ContinueOptions{Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, TargetHome: t.TempDir(), Verify: "perhaps"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.TargetBinary = missingTargetBinary
			_, err := Continue(context.Background(), opts)
			if err == nil || (tc.expect != nil && !errors.Is(err, tc.expect)) {
				t.Fatalf("err = %v, want %v", err, tc.expect)
			}
		})
	}
}

func TestContinueTargetHomeResolution(t *testing.T) {
	cfg := fixtureConfig(t)
	explicit := filepath.Join(t.TempDir(), "fresh")
	result := continueCodex(t, ContinueOptions{Ref: claudeFixtureRef, Config: cfg, TargetHome: explicit, Verify: VerifyNone})
	if !strings.HasPrefix(result.Installation.Path, explicit) {
		t.Errorf("installed at %q, want below %q", result.Installation.Path, explicit)
	}

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	t.Setenv("CODEX_HOME", missing)
	if _, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, TargetBinary: missingTargetBinary, Verify: VerifyNone,
	}); !errors.Is(err, ErrTargetHomeMissing) {
		t.Fatalf("err = %v, want ErrTargetHomeMissing", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("refused run created %s", missing)
	}

	fromEnv := t.TempDir()
	t.Setenv("CODEX_HOME", fromEnv)
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, TargetBinary: missingTargetBinary, Verify: VerifyNone,
	})
	if err != nil || result.TargetSession.Home != fromEnv {
		t.Fatalf("err=%v home=%q want %q", err, result.TargetSession.Home, fromEnv)
	}
}

func TestResumeVerificationCommandNamesTheHomeItRanAgainst(t *testing.T) {
	args := []string{"exec", "resume", "01a1e000-4444-7000-8000-000000000001", "a turn's prompt",
		"--skip-git-repo-check", "-c", `sandbox_mode="read-only"`}
	got := resumeCommandLine("/opt/my tools/codex", args, "/tmp/a home with spaces")
	want := "CODEX_HOME='/tmp/a home with spaces' '/opt/my tools/codex' exec resume " +
		"01a1e000-4444-7000-8000-000000000001 " + `'a turn'\''s prompt'` + " " +
		`--skip-git-repo-check -c 'sandbox_mode="read-only"'`
	if got != want {
		t.Errorf("resumeCommandLine =\n%s\nwant\n%s", got, want)
	}
	if got := resumeCommandLine("codex", []string{"resume", "id"}, "  "); got != "codex resume id" {
		t.Errorf("without home = %q", got)
	}
}

func TestContinueDisclosesASummaryTranscriptRead(t *testing.T) {
	summaryCfg, _, summaryRef := grokSummarySession(t)
	summaryRes := continueCodex(t, ContinueOptions{
		Ref: summaryRef, Config: summaryCfg, Reader: NewSourceReader(summaryCfg), Verify: VerifyNone,
	})
	if summaryRes.Conversion.SourceFidelity.TranscriptFidelity != parser.TranscriptFidelitySummary ||
		!strings.Contains(strings.Join(summaryRes.Warnings, "\n"), "summary transcript") {
		t.Errorf("summary disclosure missing: fidelity=%+v warnings=%v", summaryRes.Conversion.SourceFidelity, summaryRes.Warnings)
	}
	loss := lossCount(t, summaryRes.Conversion.Losses, "summary_transcript")
	if loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat ||
		!strings.Contains(loss.Detail, "summary") || !strings.Contains(loss.Detail, "recorded transcript") {
		t.Errorf("summary_transcript = %+v", loss)
	}

	fullCfg := fixtureConfig(t)
	fullRes := continueCodex(t, ContinueOptions{
		Ref: claudeFixtureRef, Config: fullCfg, Reader: NewSourceReader(fullCfg), Verify: VerifyNone,
	})
	if strings.Contains(strings.Join(fullRes.Warnings, "\n"), "summary") {
		t.Errorf("full transcript warned as summary: %v", fullRes.Warnings)
	}
	if loss := lossCount(t, fullRes.Conversion.Losses, "summary_transcript"); loss.Count != 0 || strings.TrimSpace(loss.Detail) == "" {
		t.Errorf("summary_transcript control = %+v", loss)
	}
}

func TestContinueDisclosesARetryableRead(t *testing.T) {
	forkCfg, _ := codexForkRollouts(t, false)
	forkRes := continueCodex(t, ContinueOptions{
		Ref: Ref{Provider: "codex", ID: codexForkID}, Config: forkCfg, Reader: NewSourceReader(forkCfg), Verify: VerifyNone,
	})
	warnings := strings.Join(forkRes.Warnings, "\n")
	if !forkRes.Conversion.SourceFidelity.NeedsRetry ||
		!strings.Contains(warnings, "needing a retry") || !strings.Contains(warnings, "forked from") {
		t.Errorf("retry disclosure missing: fidelity=%+v warnings=%v", forkRes.Conversion.SourceFidelity, forkRes.Warnings)
	}
	loss := lossCount(t, forkRes.Conversion.Losses, "source_needs_retry")
	if loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat ||
		!strings.Contains(loss.Detail, "retry") || !strings.Contains(loss.Detail, "forked from") {
		t.Errorf("source_needs_retry = %+v", loss)
	}

	resolvedCfg, _ := codexForkRollouts(t, true)
	resolvedRes := continueCodex(t, ContinueOptions{
		Ref: Ref{Provider: "codex", ID: codexForkID}, Config: resolvedCfg, Reader: NewSourceReader(resolvedCfg), Verify: VerifyNone,
	})
	if strings.Contains(strings.Join(resolvedRes.Warnings, "\n"), "needing a retry") {
		t.Errorf("resolved fork warned as retryable: %v", resolvedRes.Warnings)
	}
	if loss := lossCount(t, resolvedRes.Conversion.Losses, "source_needs_retry"); loss.Count != 0 || strings.TrimSpace(loss.Detail) == "" {
		t.Errorf("source_needs_retry control = %+v", loss)
	}
}

func TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter(t *testing.T) {
	files := craftedClaudeDagFiles()
	files["-work-project/"+craftedClaudeSession+".jsonl"] += craftedClaudeToolCallEntry() + craftedClaudeToolResultEntry()
	conv := readCraftedClaude(t, craftedClaudeSession, files)
	pristine := readCraftedClaude(t, craftedClaudeSession, files)
	if !reflect.DeepEqual(conv.Messages, pristine.Messages) {
		t.Fatalf("two reads differ")
	}
	route := codexRoute()
	control, err := convertWithBinding(route, pristine, targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)})
	if err != nil {
		t.Fatalf("control convert: %v", err)
	}
	inner := route.Convert
	var handed boundSource
	route.Convert = func(bound boundSource, in targetConvertInput) (convertedTarget, error) {
		handed = bound
		conv.Messages[1].Content = "an edit after the keep-all pass"
		conv.Messages[1].Dialogue = "an edit after the keep-all pass"
		return inner(bound, in)
	}
	target, err := convertWithBinding(route, conv, targetConvertInput{CLIVersion: "probe", Now: keepAllProbeAt(0)})
	if err != nil || len(target.Data) == 0 {
		t.Fatalf("target convert err=%v len=%d", err, len(target.Data))
	}
	editedForm, editedErr := keepAllCanonicalForm(TargetCodex, target.Data, control.Data)
	controlForm, controlErr := keepAllCanonicalForm(TargetCodex, control.Data, target.Data)
	if editedErr != nil || controlErr != nil || editedForm != controlForm {
		t.Errorf("writer bytes moved after keep-all pass: %s vs %s (%v / %v)", editedForm, controlForm, editedErr, controlErr)
	}
	if handed == nil {
		t.Fatal("writer received nil binding")
	}
	handles := handed.recordHandles()
	if len(handles) != len(pristine.Messages) {
		t.Fatalf("handle count = %d, want %d", len(handles), len(pristine.Messages))
	}
	var wantCall callOccurrence
	callCarrier := false
	for _, h := range handles {
		rec, held := handed.record(h)
		if !held {
			t.Fatal("handle not held")
		}
		if rec.message.SourceUUID == craftedClaudeToolCallUUID {
			for ci := range rec.message.ToolCalls {
				wantCall, callCarrier = callOccurrence{Record: h, Call: ci}, true
			}
		}
	}
	if !callCarrier {
		t.Fatal("no crafted tool call carrier")
	}
	results := 0
	for i, h := range handles {
		rec, held := handed.record(h)
		if !held || !reflect.DeepEqual(rec.message, pristine.Messages[i]) {
			t.Fatalf("record %d mismatch: held=%v", i, held)
		}
		for _, r := range rec.results {
			results++
			facts, held := handed.result(r)
			if !held || !facts.Linked || facts.Call != wantCall || !facts.Stated || facts.Status != "errored" {
				t.Errorf("result on %d: held=%v facts=%+v want call=%+v errored", i, held, facts, wantCall)
			}
		}
	}
	if results == 0 {
		t.Fatal("no result occurrence found")
	}
	prompt := handles[1]
	if id, ok := handed.occurrenceIdentity(prompt); !ok || id != craftedClaudeEnvelopeUUID {
		t.Errorf("identity = (%q, %v), want %q", id, ok, craftedClaudeEnvelopeUUID)
	}
	if onLine, ok := handed.onSourceLine(prompt); !ok || !onLine {
		t.Errorf("onSourceLine = (%v, %v), want true", onLine, ok)
	}
	minted := handles[0]
	handles[0] = recordHandle{}
	if fresh := handed.recordHandles(); len(fresh) != len(pristine.Messages) || fresh[0] != minted {
		t.Errorf("editing returned handles mutated binding")
	}
	snapshot := handed.snapshot()
	if !reflect.DeepEqual(snapshot.Messages, pristine.Messages) {
		t.Fatalf("snapshot mismatch")
	}
	snapshot.Messages[1].SourceUUID = "an-edit-through-the-snapshot"
	if again := handed.snapshot(); !reflect.DeepEqual(again.Messages, pristine.Messages) {
		t.Errorf("editing snapshot mutated binding")
	}
}

func TestContinueWithHandsThePassProductToTheRouteWriter(t *testing.T) {
	cfg := fixtureConfig(t)
	read := readFixtureConversation(t, claudeFixtureRef)
	route := codexRoute()
	inner := route.Convert
	var handed boundSource
	route.Convert = func(bound boundSource, in targetConvertInput) (convertedTarget, error) {
		handed = bound
		return inner(bound, in)
	}
	if _, err := continueWith(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: NewSourceReader(cfg),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, Verify: VerifyNone,
	}, route, VerifyNone); err != nil {
		t.Fatalf("continueWith: %v", err)
	}
	if handed == nil || len(handed.recordHandles()) != len(read.Messages) {
		t.Fatalf("handed binding = %v", handed)
	}
	for _, h := range handed.recordHandles() {
		if id, ok := handed.occurrenceIdentity(h); ok && id != "" {
			return
		}
	}
	t.Fatal("binding established no record identity")
}
