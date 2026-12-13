package ccc

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestSourceCheckComparesTheFileBeforeAndAfter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"user\"}\n"), 0o600); err != nil {
		t.Fatalf("writing source: %v", err)
	}
	conv := Conversation{Source: SourceIdentity{Provider: "claude", SourcePath: path}}
	before := hashFile(t, path)
	state, detail, err := sourceCheckAfter(conv, "source", before)
	if err != nil || state != SourceCheckUnchanged || !strings.Contains(detail, before) {
		t.Fatalf("unchanged: state=%q detail=%q err=%v", state, detail, err)
	}
	if err := os.WriteFile(path, []byte("{\"type\":\"user\",\"changed\":true}\n"), 0o600); err != nil {
		t.Fatalf("changing source: %v", err)
	}
	after := hashFile(t, path)
	if after == before {
		t.Fatal("premise failed: digests equal")
	}
	state, detail, err = sourceCheckAfter(conv, "source", before)
	if err != nil || state != SourceCheckChanged || !strings.Contains(detail, "changed while it was converted") ||
		!strings.Contains(detail, before) || !strings.Contains(detail, after) {
		t.Fatalf("changed: state=%q detail=%q err=%v", state, detail, err)
	}
}

func TestContinueReportsASourceThatMovedDuringTheConversion(t *testing.T) {
	cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentClaude, claudeFixtureFile(t),
		filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	before := hashFile(t, sourcePath)
	withLinkSessionHook(t, func(orig func(string, string) error, oldname, newname string) error {
		if err := orig(oldname, newname); err != nil {
			return err
		}
		return os.WriteFile(sourcePath, []byte("{\"type\":\"user\",\"moved\":true}\n"), 0o600)
	})
	result := continueCodex(t, ContinueOptions{
		Ref: claudeFixtureRef, Config: cfg, Reader: NewSourceReader(cfg), Verify: VerifyNone,
	})
	after := hashFile(t, sourcePath)
	if result.Conversion.State != ConversionStateConverted ||
		result.Installation.State != InstallationStateInstalled ||
		result.Installation.SourceCheckState != SourceCheckChanged ||
		!strings.Contains(result.Installation.Detail, before) ||
		!strings.Contains(result.Installation.Detail, after) ||
		!strings.Contains(strings.Join(result.Warnings, " "), "changed while it was converted") {
		t.Errorf("moved source report: install=%+v warnings=%v", result.Installation, result.Warnings)
	}
}

func TestContinueFromAContainerMemberReportsNoFileToCompare(t *testing.T) {
	root, containerPath := openClawContainer(t, map[string][]string{"good": openClawContainerEvents("good")})
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentOpenClaw: {root}}
	before := hashFile(t, containerPath)
	ref := Ref{Provider: "openclaw", ID: "openclaw:main:good"}
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil || conv.Source.SourcePath != containerPath+"#main:good" {
		t.Fatalf("member read: err=%v path=%q", err, conv.Source.SourcePath)
	}
	result := continueCodex(t, ContinueOptions{
		Ref: ref, Config: cfg, Reader: NewSourceReader(cfg), WorkingDir: t.TempDir(), Verify: VerifyNone,
	})
	if result.Conversion.State != ConversionStateConverted ||
		result.Installation.State != InstallationStateInstalled ||
		result.Verification.Structure.State != VerificationStateVerified ||
		result.Installation.SourceCheckState != SourceCheckNotVerified ||
		!strings.Contains(result.Installation.Detail, "main:good") ||
		!strings.Contains(result.Installation.Detail, containerPath) ||
		len(sourceChangedWarnings(result.Installation.SourceCheckState)) != 0 {
		t.Errorf("container member result: install=%+v struct=%+v", result.Installation, result.Verification.Structure)
	}
	if after := hashFile(t, containerPath); after != before {
		t.Errorf("container bytes changed: %s -> %s", before, after)
	}
}

func TestSourceCheckStopsAReadThatNamesNoFileAtAll(t *testing.T) {
	conv := Conversation{Source: SourceIdentity{Provider: "claude"}}
	if _, _, err := sourceCheckAfter(conv, "source", ""); err == nil || !strings.Contains(err.Error(), "no path") {
		t.Fatalf("err = %v, want missing-path error", err)
	}
}

func TestSourceCheckStopsAComparisonWhoseDigestWasNeverTaken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"user\"}\n"), 0o600); err != nil {
		t.Fatalf("writing source: %v", err)
	}
	conv := Conversation{Source: SourceIdentity{Provider: "claude", SourcePath: path}}
	if state, _, err := sourceCheckAfter(conv, "source", ""); err == nil || !strings.Contains(err.Error(), "was not taken") {
		t.Fatalf("state=%q err=%v, want missing-digest error", state, err)
	}
}

func TestSourceCheckSaysWhenThereWasNoFileToCompare(t *testing.T) {
	conv := Conversation{Source: SourceIdentity{Provider: "claude", SourcePath: "/absent/file.jsonl"}}
	state, detail, err := sourceCheckAfter(conv, "archive", "")
	if err != nil || state != SourceCheckNotVerified || !strings.Contains(detail, "archive") {
		t.Fatalf("state=%q detail=%q err=%v", state, detail, err)
	}
}

func TestSourceChangedWarningsNameTheMove(t *testing.T) {
	for _, state := range []string{SourceCheckUnchanged, SourceCheckNotVerified} {
		if warnings := sourceChangedWarnings(state); len(warnings) != 0 {
			t.Errorf("%q produced warnings: %v", state, warnings)
		}
	}
	warnings := sourceChangedWarnings(SourceCheckChanged)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "changed while it was converted") {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestContinueKeepsTheReportWhenTheSourceVanishesAfterTheInstall(t *testing.T) {
	cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentClaude, claudeFixtureFile(t),
		filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	withLinkSessionHook(t, func(orig func(string, string) error, oldname, newname string) error {
		if err := orig(oldname, newname); err != nil {
			return err
		}
		return os.Remove(sourcePath)
	})
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: NewSourceReader(cfg),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err == nil || !strings.Contains(err.Error(), "re-reading the source session") {
		t.Fatalf("err = %v, want re-reading error", err)
	}
	if result.Conversion.State != ConversionStateConverted || result.Conversion.Carried.Messages == 0 ||
		result.Installation.State != InstallationStateInstalled || result.Installation.Path == "" || !result.Installation.Created ||
		result.TargetSession.SessionID == "" || result.TargetSession.Path != result.Installation.Path {
		t.Fatalf("report lost published session: conv=%+v install=%+v target=%+v",
			result.Conversion, result.Installation, result.TargetSession)
	}
	if _, statErr := os.Stat(result.Installation.Path); statErr != nil {
		t.Errorf("installed path missing: %v", statErr)
	}
	if result.Installation.SourceCheckState != SourceCheckNotVerified ||
		!strings.Contains(result.Installation.Detail, "re-reading the source session") ||
		strings.Contains(strings.Join(result.Warnings, " "), "changed while it was converted") {
		t.Errorf("source check = %+v warnings=%v", result.Installation, result.Warnings)
	}
	stoppedRunChecks(t, result)
}

func TestContinueKeepsTheReportWhenTheTemporaryFileCannotBeRemoved(t *testing.T) {
	cfg := fixtureConfig(t)
	origRemove := removeFile
	removeFile = func(string) error { return errors.New("remove: the file is in use") }
	t.Cleanup(func() { removeFile = origRemove })

	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: NewSourceReader(cfg),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err == nil || !strings.Contains(err.Error(), "removing the temporary file") {
		t.Fatalf("err = %v, want temp removal error", err)
	}
	if result.Installation.State != InstallationStateInstalled || result.Installation.Path == "" ||
		result.TargetSession.SessionID == "" || result.TargetSession.Path != result.Installation.Path {
		t.Fatalf("report lost published session: install=%+v target=%+v", result.Installation, result.TargetSession)
	}
	data, readErr := os.ReadFile(result.Installation.Path)
	if readErr != nil || len(data) != result.Conversion.Carried.Bytes {
		t.Errorf("published file readErr=%v len=%d want %d", readErr, len(data), result.Conversion.Carried.Bytes)
	}
	if !strings.Contains(strings.Join(result.Warnings, " "), "removing the temporary file") {
		t.Errorf("warnings = %v", result.Warnings)
	}
	stoppedRunChecks(t, result)
}

func TestContinueKeepsTheConversionReportWhenTheHomeCannotBeCreated(t *testing.T) {
	cfg := fixtureConfig(t)
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("not a directory\n"), 0o600); err != nil {
		t.Fatalf("writing blocker: %v", err)
	}
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: NewSourceReader(cfg),
		TargetHome: filepath.Join(blocker, "home"), TargetBinary: missingTargetBinary,
	})
	if err == nil {
		t.Fatal("expected error when home cannot be created")
	}
	if result.Conversion.State != ConversionStateConverted || result.Conversion.Carried.Messages == 0 ||
		result.Installation.State != InstallationStateNotInstalled || result.Installation.Path != "" ||
		result.Installation.SourceCheckState != SourceCheckNotVerified ||
		!strings.Contains(result.Installation.Detail, "the run stopped before this check ran") {
		t.Errorf("unexpected report: conv=%+v install=%+v", result.Conversion, result.Installation)
	}
	stoppedRunChecks(t, result)
}

func TestContinueKeepsTheDryRunReportWhenItsSourceCheckCannotRun(t *testing.T) {
	cfg, sourcePath := sourceFixtureCopy(t, fixtureConfig(t), parser.AgentClaude, claudeFixtureFile(t),
		filepath.Join("-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	withLinkSessionHook(t, func(orig func(string, string) error, oldname, newname string) error {
		if err := orig(oldname, newname); err != nil {
			return err
		}
		return os.Remove(sourcePath)
	})
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: claudeFixtureRef, Target: TargetCodex, Config: cfg, Reader: NewSourceReader(cfg),
		TargetHome: t.TempDir(), TargetBinary: missingTargetBinary, DryRun: true,
	})
	if err == nil {
		t.Fatal("expected error when dry-run source vanished")
	}
	if result.Conversion.State != ConversionStateConverted || !result.Conversion.DryRun ||
		result.Installation.State != InstallationStateNotInstalled ||
		result.Installation.SourceCheckState != SourceCheckNotVerified ||
		!strings.Contains(result.Installation.Detail, "the source") ||
		result.Verification.Structure.State != VerificationStateVerified ||
		result.Verification.Load.State != VerificationStateNotVerified ||
		!strings.Contains(result.Verification.Load.Detail, "a dry run installs nothing") ||
		result.Verification.Resume.State != VerificationStateNotRequested ||
		!strings.Contains(strings.Join(result.Warnings, " "), "the run stopped after the conversion") {
		t.Errorf("unexpected dry-run stopped report: conv=%+v install=%+v verify=%+v warnings=%v",
			result.Conversion, result.Installation, result.Verification, result.Warnings)
	}
}
