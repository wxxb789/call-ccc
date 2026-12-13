package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/config"
	"go.kenn.io/agentsview/internal/parser"
)

func piTargetHome(t *testing.T) (string, string) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "pi home")
	unrelated := filepath.Join(home, piSessionsSubdir, "--home-user-other-project",
		"2026-01-02T00-00-00-000Z_00000000-0000-4000-8000-0000000000ff.jsonl")
	if err := os.MkdirAll(filepath.Dir(unrelated), 0o700); err != nil {
		t.Fatalf("creating unrelated dir: %v", err)
	}
	if err := os.WriteFile(unrelated, []byte(
		`{"type":"session","version":3,"id":"00000000-0000-4000-8000-0000000000ff","timestamp":"2026-01-02T00:00:00.000Z","cwd":"/home/user/other-project"}`+"\n"),
		0o600); err != nil {
		t.Fatalf("writing unrelated session: %v", err)
	}
	return home, unrelated
}

func piSourceCopy(t *testing.T, fixtureID string, extra ...string) (config.Config, Ref, string) {
	t.Helper()
	data, err := os.ReadFile(fixturePath(t, filepath.Join("pi", fixtureID+".jsonl")))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	content := string(data)
	if len(extra) > 0 {
		content += strings.Join(extra, "\n") + "\n"
	}
	return writePiSourceSession(t, fixtureID, filepath.Join("-home-user-code-copy", fixtureID+".jsonl"), []byte(content))
}

func writePiSourceSession(t *testing.T, sessionID, relative string, data []byte) (config.Config, Ref, string) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "pi", relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("preparing pi root: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("writing pi session: %v", err)
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentPi: {filepath.Join(root, "pi")}}
	return cfg, Ref{Provider: "pi", ID: sessionID}, path
}

func archiveAndRemovePiSource(t *testing.T, sessionID, relative string, data []byte) (config.Config, Ref, string) {
	t.Helper()
	cfg, ref, copyPath := writePiSourceSession(t, sessionID, relative, data)
	_, archivePath := ingestFile(t, cfg, copyPath)
	if err := os.Remove(copyPath); err != nil {
		t.Fatalf("removing pi source copy: %v", err)
	}
	return cfg, ref, archivePath
}

func transcriptContentText(content json.RawMessage) string {
	var text string
	if err := json.Unmarshal(content, &text); err == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &blocks); err != nil {
		return ""
	}
	var builder strings.Builder
	for _, block := range blocks {
		if block.Type != "text" || block.Text == "" {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString(block.Text)
	}
	return builder.String()
}

func transcriptWalkTexts(t *testing.T, data []byte) []string {
	t.Helper()
	type record struct {
		Type       string          `json:"type"`
		ID         string          `json:"id"`
		UUID       string          `json:"uuid"`
		ParentID   *string         `json:"parentId"`
		ParentUUID *string         `json:"parentUuid"`
		Message    json.RawMessage `json:"message"`
	}
	var records []record
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var decoded record
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			t.Fatalf("decoding transcript record: %v", err)
		}
		if decoded.Type != "session" {
			records = append(records, decoded)
		}
	}
	if len(records) == 0 {
		t.Fatal("transcript holds no record")
	}
	byID := map[string]int{}
	for i, r := range records {
		id := r.UUID
		if id == "" {
			id = r.ID
		}
		if id != "" {
			byID[id] = i
		}
	}
	onPath := map[int]bool{}
	var reversed []int
	for cursor := len(records) - 1; cursor >= 0 && !onPath[cursor]; {
		onPath[cursor] = true
		reversed = append(reversed, cursor)
		parent := ""
		if records[cursor].ParentUUID != nil {
			parent = *records[cursor].ParentUUID
		} else if records[cursor].ParentID != nil {
			parent = *records[cursor].ParentID
		}
		next, ok := byID[parent]
		if parent == "" || !ok {
			break
		}
		cursor = next
	}
	walk := make([]string, 0, len(reversed))
	for i := len(reversed) - 1; i >= 0; i-- {
		if len(records[reversed[i]].Message) == 0 {
			continue
		}
		var msg struct {
			Content json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(records[reversed[i]].Message, &msg); err != nil {
			continue
		}
		if text := transcriptContentText(msg.Content); strings.TrimSpace(text) != "" {
			walk = append(walk, text)
		}
	}
	return walk
}

func isPlainTextContent(content json.RawMessage) bool {
	var text string
	return json.Unmarshal(content, &text) == nil
}

func carriedWithoutBytes(carried Carried) Carried {
	carried.Bytes = 0
	return carried
}

func directWriterAgreesWithThePipeline(t *testing.T, target string, conv Conversation, result ContinueResult) {
	t.Helper()
	sessionID := result.TargetSession.SessionID
	ctx := context.Background()
	var directCarried Carried
	var directVerify StructureVerification
	switch target {
	case TargetClaude:
		direct, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{SessionID: sessionID})
		if err != nil {
			t.Fatalf("direct claude convert: %v", err)
		}
		directCarried = direct.Carried
		h := t.TempDir()
		if _, _, err := InstallClaudeTranscript(direct, h); err != nil {
			t.Fatalf("direct claude install: %v", err)
		}
		if directVerify, err = VerifyClaudeTranscriptStructure(ctx, filepath.Join(h, claudeProjectsSubdir), direct, fixtureConfig(t)); err != nil {
			t.Fatalf("direct claude verify: %v", err)
		}
	case TargetCodex:
		direct, err := ConvertToCodexRollout(conv, CodexTargetOptions{SessionID: sessionID})
		if err != nil {
			t.Fatalf("direct codex convert: %v", err)
		}
		directCarried = direct.Carried
		h := t.TempDir()
		if _, _, err := InstallCodexRollout(direct, h); err != nil {
			t.Fatalf("direct codex install: %v", err)
		}
		if directVerify, err = VerifyCodexRolloutStructure(ctx, filepath.Join(h, codexSessionsSubdir), direct, fixtureConfig(t)); err != nil {
			t.Fatalf("direct codex verify: %v", err)
		}
	case TargetPi:
		direct, err := ConvertToPiSession(conv, PiTargetOptions{SessionID: sessionID})
		if err != nil {
			t.Fatalf("direct pi convert: %v", err)
		}
		directCarried = direct.Carried
		h := t.TempDir()
		if _, _, err := InstallPiSession(direct, h); err != nil {
			t.Fatalf("direct pi install: %v", err)
		}
		if directVerify, err = VerifyPiSessionStructure(ctx, filepath.Join(h, piSessionsSubdir), direct, fixtureConfig(t)); err != nil {
			t.Fatalf("direct pi verify: %v", err)
		}
	default:
		t.Fatalf("no direct writer pinned for target %q", target)
	}
	if got, want := carriedWithoutBytes(result.Conversion.Carried), carriedWithoutBytes(directCarried); got != want {
		t.Errorf("pipeline carried %+v, direct writer carried %+v", got, want)
	}
	if directVerify.ReadBack != result.Verification.Structure.ReadBack {
		t.Errorf("pipeline read-back %+v for %s, direct writer read-back %+v",
			result.Verification.Structure.ReadBack, target, directVerify.ReadBack)
	}
}

func TestContinueIntoPiConvertsInstallsAndReadsBack(t *testing.T) {
	sourcePath := claudeFixtureFile(t)
	sourceBefore := hashFile(t, sourcePath)
	home, unrelated := piTargetHome(t)
	unrelatedBefore := hashFile(t, unrelated)

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetPi, Config: fixtureConfig(t),
		TargetHome: home, TargetBinary: missingTargetBinary,
	})
	if err != nil {
		t.Fatalf("continuing: %v", err)
	}
	wantDir := filepath.Join(home, piSessionsSubdir, PiProjectDir("/home/user/code/example-api"))
	if result.Target != TargetPi || result.Conversion.State != ConversionStateConverted ||
		result.Conversion.ReadFrom != "source" || result.Conversion.Format != PiTargetFormat ||
		result.Conversion.Carried.Messages == 0 || result.Installation.State != InstallationStateInstalled ||
		filepath.Dir(result.TargetSession.Path) != wantDir ||
		filepath.Base(result.TargetSession.Path) != result.TargetSession.FileName ||
		!strings.HasSuffix(result.TargetSession.FileName, "_"+result.TargetSession.SessionID+".jsonl") ||
		result.Verification.Structure.State != VerificationStateVerified ||
		result.Verification.Structure.ReadBack.ToolCalls != 1 ||
		result.Verification.Structure.ReadBack.ToolResults != 1 ||
		result.Installation.SourceCheckState != SourceCheckUnchanged {
		t.Fatalf("unexpected pi continue result: conv=%+v install=%+v target=%+v struct=%+v",
			result.Conversion, result.Installation, result.TargetSession, result.Verification.Structure)
	}
	if hashFile(t, sourcePath) != sourceBefore || hashFile(t, unrelated) != unrelatedBefore {
		t.Error("source or unrelated target changed")
	}
	info, err := os.Stat(result.TargetSession.Path)
	if err != nil || int64(result.Conversion.Carried.Bytes) != info.Size() {
		t.Errorf("bytes=%d stat=%v err=%v", result.Conversion.Carried.Bytes, info, err)
	}
	conv := readFixtureConversation(t, claudeFixtureRef)
	session, err := ConvertToPiSession(conv, PiTargetOptions{SessionID: result.TargetSession.SessionID})
	if err != nil {
		t.Fatalf("direct pi convert: %v", err)
	}
	if rb, err := VerifyPiSessionStructure(t.Context(), filepath.Join(home, piSessionsSubdir), session, fixtureConfig(t)); err != nil || rb.State != VerificationStateVerified {
		t.Errorf("read-back err=%v state=%+v", err, rb)
	}
}

func TestContinueIntoPiInvocationNamesTheHomeAndTheWorkingDirectory(t *testing.T) {
	home, _ := piTargetHome(t)
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetPi, Config: fixtureConfig(t),
		TargetHome: home, TargetBinary: missingTargetBinary,
	})
	if err != nil {
		t.Fatalf("continuing: %v", err)
	}
	ts := result.TargetSession
	if ts.ResumeEnvironment[piHomeEnv] != home || len(ts.ResumeArguments) < 3 ||
		ts.ResumeArguments[1] != "--session" || ts.ResumeArguments[2] != ts.SessionID {
		t.Errorf("unexpected resume env/args: %+v", ts)
	}
	for _, cmd := range []string{ts.ResumeCommand, ts.ExecResumeCommand} {
		if !strings.HasPrefix(cmd, "cd "+shellQuote("/home/user/code/example-api")+" && ") ||
			!strings.Contains(cmd, piHomeEnv+"="+shellQuote(home)) ||
			!strings.Contains(cmd, "--session "+ts.SessionID) {
			t.Errorf("unexpected command: %q", cmd)
		}
	}
	if !strings.Contains(ts.ExecResumeCommand, promptTerminator+" "+shellQuote(resumePromptPlaceholder)) {
		t.Errorf("exec command missing prompt placeholder: %q", ts.ExecResumeCommand)
	}
}

func TestContinueIntoPiPrintsTheInvocationItVerifies(t *testing.T) {
	home, _ := piTargetHome(t)
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetPi, Config: fixtureConfig(t),
		TargetHome: home, TargetBinary: missingTargetBinary,
	})
	if err != nil {
		t.Fatalf("continuing: %v", err)
	}
	printed := result.TargetSession.ExecResumeArguments
	if len(printed) < 5 || printed[1] != "-p" || printed[len(printed)-1] != resumePromptPlaceholder {
		t.Fatalf("exec resume arguments = %v", printed)
	}
	projectDir := filepath.Base(filepath.Dir(result.TargetSession.Path))
	wantSessionDir := piSessionTree(home, projectDir)
	if result.TargetSession.ResumeEnvironment[piSessionDirEnv] != wantSessionDir {
		t.Errorf("env %s = %q, want %q", piSessionDirEnv, result.TargetSession.ResumeEnvironment[piSessionDirEnv], wantSessionDir)
	}
	for _, cmd := range []string{result.TargetSession.ResumeCommand, result.TargetSession.ExecResumeCommand} {
		if !strings.Contains(cmd, piSessionDirEnv+"="+shellQuote(wantSessionDir)) {
			t.Errorf("command missing session dir: %q", cmd)
		}
	}
	turn := &fakePiTurn{growPath: result.TargetSession.Path, answer: "It is in the config file."}
	withFakePiHarness(t, nil, turn)
	v := VerifyPiResume(t.Context(), PiResumeOptions{
		Home: home, Binary: missingTargetBinary, SessionID: result.TargetSession.SessionID,
		ProjectDir: projectDir, Cwd: result.TargetSession.Cwd,
		SessionPath: result.TargetSession.Path, Prompt: "Where is the retry cap configured?",
	})
	if v.State != VerificationStateVerified || len(turn.calls) != 1 {
		t.Fatalf("resume=%+v calls=%d", v, len(turn.calls))
	}
	ran := turn.calls[0].arguments
	if len(ran)+1 != len(printed) || !slices.Equal(ran[:len(ran)-1], printed[1:len(printed)-1]) ||
		ran[len(ran)-1] != "Where is the retry cap configured?" || turn.calls[0].sessionDir != wantSessionDir {
		t.Errorf("ran=%v printed=%v sessionDir=%q", ran, printed, turn.calls[0].sessionDir)
	}
}

func TestContinueIntoPiDryRunWritesNothing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "pi home")
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetPi, Config: fixtureConfig(t),
		TargetHome: home, TargetBinary: missingTargetBinary, DryRun: true,
	})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if result.Conversion.State != ConversionStateConverted || !result.Conversion.DryRun ||
		result.Installation.State != InstallationStateNotInstalled ||
		result.Verification.Structure.State != VerificationStateVerified {
		t.Errorf("unexpected dry run: %+v", result)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run created %s (%v)", home, err)
	}
}

func TestContinueIntoPiRefusesASourceWithoutAWorkingDirectory(t *testing.T) {
	const sessionID = "01a1c335-0000-4000-8000-00000000dead"
	lines := strings.Join([]string{
		`{"type":"session","version":3,"id":"` + sessionID + `","timestamp":"2026-05-04T09:15:00.000Z"}`,
		`{"type":"message","id":"52fd5d0f","parentId":null,"timestamp":"2026-05-04T09:15:01.000Z","message":{"role":"user","content":"hello","timestamp":1777886101000}}`,
		`{"type":"message","id":"b3c4d5e6","parentId":"52fd5d0f","timestamp":"2026-05-04T09:15:02.000Z","message":{"role":"assistant","content":[{"type":"text","text":"hi"}],"usage":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"reasoning":0,"totalTokens":0},"stopReason":"stop","timestamp":1777886102000}}`,
	}, "\n") + "\n"
	cfg, ref, _ := writePiSourceSession(t, sessionID, sessionID+".jsonl", []byte(lines))
	home, _ := piTargetHome(t)
	before := hashTree(t, home)
	_, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetPi, Config: cfg, TargetHome: home, TargetBinary: missingTargetBinary,
	})
	if !errors.Is(err, ErrNoTargetCwd) {
		t.Fatalf("err = %v, want ErrNoTargetCwd", err)
	}
	if !sameTree(before, hashTree(t, home)) {
		t.Error("refused conversion wrote into target home")
	}
}

func TestContinueFromPiThroughTheCommonModel(t *testing.T) {
	conv := readFixtureConversation(t, piFixtureRef)
	for _, target := range []string{TargetClaude, TargetCodex} {
		t.Run(target, func(t *testing.T) {
			result, err := Continue(context.Background(), ContinueOptions{
				Ref: piFixtureRef, Target: target, Config: fixtureConfig(t),
				TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
			})
			if err != nil {
				t.Fatalf("continuing pi -> %s: %v", target, err)
			}
			if result.Source == nil || result.Source.Identity.Provider != "pi" || result.Source.Identity.SourcePath == "" ||
				result.Conversion.State != ConversionStateConverted ||
				result.Conversion.Carried.ToolCalls == 0 || result.Conversion.Carried.ToolResults == 0 ||
				result.Verification.Structure.State != VerificationStateVerified ||
				result.Verification.Structure.ReadBack.ToolCalls != result.Conversion.Carried.ToolCalls {
				t.Fatalf("unexpected pi -> %s result: %+v", target, result)
			}
			directWriterAgreesWithThePipeline(t, target, conv, result)
		})
	}
}

func TestPiLoadCheckRefusesWhenTheRecordedWorkingDirectoryIsNotHere(t *testing.T) {
	withFakePiHarness(t, nil, nil)
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetPi, Config: fixtureConfig(t),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err != nil {
		t.Fatalf("continuing: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "a-directory-this-host-does-not-have")
	load := VerifyPiLoad(context.Background(), PiLoadOptions{
		SessionID: result.TargetSession.SessionID, Cwd: missing, Directory: PiProjectDir(missing),
		FileName: result.TargetSession.FileName, Data: []byte{}, Installed: result.TargetSession.Path, Stderr: os.Stderr,
	})
	if load.State != VerificationStateNotVerified || !strings.Contains(load.Detail, "working directory") || !strings.Contains(load.Detail, missing) {
		t.Fatalf("load = %+v, want not-verified naming %s", load, missing)
	}
}
