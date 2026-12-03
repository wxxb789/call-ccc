package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
)

// countingContinueReader answers every read with an error and counts the calls: the pair gate's promise
// is that a refused pair costs no read of the source, and the reader itself is where that promise is
// observable -- a read a buggy run discarded would leave no trace in the run's error.
type countingContinueReader struct {
	calls int
}

func (r *countingContinueReader) Read(context.Context, ccc.Ref) (ccc.Conversation, error) {
	r.calls++
	return ccc.Conversation{}, errors.New("the source must not be opened for a refused pair")
}

// targetTreeFiles answers every file below a directory, so a case can say a refused run wrote nothing at
// all rather than only that one expected file is absent.
func targetTreeFiles(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !entry.IsDir() {
			found = append(found, path)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("walking %s: %v", root, err)
	}
	return found
}

// TestSelectionIsRefusedOnEveryOtherPairBeforeTheSourceIsOpened pins the pair gate at the CLI: on every
// pair but the reference one, the flags are refused by name before the source is opened, with the usage
// exit code -- and the run's own reader is where "before" is observed. The strict arm spelled `false` is
// covered too: its presence is the request, refused as a request about nothing without a selection and
// answered by the pair gate beside one.
func TestSelectionIsRefusedOnEveryOtherPairBeforeTheSourceIsOpened(t *testing.T) {
	_, targetHome := continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	reads := &countingContinueReader{}
	original := newContinueReader
	t.Cleanup(func() { newContinueReader = original })
	newContinueReader = func(config.Config) ccc.SourceReads { return reads }
	for _, testCase := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "a non-Claude source with the reference target",
			args: []string{"continue", "pi:01a1c335-7098-71c2-a91b-b5295c0464f5", "--to", "codex",
				"--select", "0-", "--target-binary", missingTargetBinary},
			want: "a selection is accepted on one pair only",
		},
		{
			name: "the Claude source with another supported target",
			args: []string{"continue", "claude:" + sessionID, "--to", "pi",
				"--select", "0-", "--target-binary", missingTargetBinary},
			want: "a selection is accepted on one pair only",
		},
		{
			name: "the strict arm on another pair",
			args: []string{"continue", "claude:" + sessionID, "--to", "claude",
				"--select", "0-", "--strict-selection", "--target-binary", missingTargetBinary},
			want: "a selection is accepted on one pair only",
		},
		{
			name: "the strict arm spelled false on another pair",
			args: []string{"continue", "claude:" + sessionID, "--to", "pi",
				"--select", "0-", "--strict-selection=false", "--target-binary", missingTargetBinary},
			want: "a selection is accepted on one pair only",
		},
		{
			name: "the strict arm alone, spelled false",
			args: []string{"continue", "claude:" + sessionID, "--to", "pi",
				"--strict-selection=false", "--target-binary", missingTargetBinary},
			want: "--strict-selection is the strict arm of a selection",
		},
		{
			name: "a supplied specification that names nothing",
			args: []string{"continue", "claude:" + sessionID, "--to", "codex",
				"--select", "", "--target-binary", missingTargetBinary},
			want: "the specification is empty",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			reads.calls = 0
			code, stdout, stderr := runCLI(t, testCase.args...)
			if code != exitUsage {
				t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
			}
			if !strings.Contains(stderr, testCase.want) {
				t.Errorf("stderr = %q, want it to name %q", stderr, testCase.want)
			}
			if stdout != "" {
				t.Errorf("a refused run wrote a report: %q", stdout)
			}
			if reads.calls != 0 {
				t.Errorf("the refused run read the source %d time(s)", reads.calls)
			}
			if files := targetTreeFiles(t, targetHome); len(files) != 0 {
				t.Errorf("a refused run wrote %d file(s) under the target home: %v", len(files), files)
			}
		})
	}
}

// TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad pins the CLI's ordering: the core's request
// and pair validation runs before the configuration is loaded, so a configuration that cannot be read
// does not mask the named refusal or its usage exit code (review round 1's finding).
func TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad(t *testing.T) {
	dataDir, _ := continueEnvironment(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("creating the data directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"),
		[]byte("this is not = a valid = config\n"), 0o600); err != nil {
		t.Fatalf("writing the malformed configuration: %v", err)
	}
	reads := &countingContinueReader{}
	original := newContinueReader
	t.Cleanup(func() { newContinueReader = original })
	newContinueReader = func(config.Config) ccc.SourceReads { return reads }
	code, stdout, stderr := runCLI(t, "continue", "pi:01a1c335-7098-71c2-a91b-b5295c0464f5",
		"--to", "codex", "--select", "0-", "--target-binary", missingTargetBinary)
	if code != exitUsage {
		t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
	}
	if !strings.Contains(stderr, "a selection is accepted on one pair only") {
		t.Errorf("stderr = %q, want the named pair refusal", stderr)
	}
	if strings.Contains(stderr, "configuration") {
		t.Errorf("the configuration was loaded and its error answered instead: %q", stderr)
	}
	if stdout != "" {
		t.Errorf("a refused run wrote a report: %q", stdout)
	}
	if reads.calls != 0 {
		t.Errorf("the refused run read the source %d time(s)", reads.calls)
	}
}

// TestContinueHelpStatesThatASelectionIsNotApplied pins the help surface: a caller reads the limitation
// before running anything -- not only from a run's warning -- so help cannot leave a caller expecting
// their history to be excluded, while a conversion still omits records for its own target's reasons.
func TestContinueHelpStatesThatASelectionIsNotApplied(t *testing.T) {
	code, stdout, stderr := runCLI(t, "continue", "--help")
	if code != exitOK {
		t.Fatalf("ccc continue --help: exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	for _, want := range []string{"--select", "--strict-selection", "not applied", "keep-all pass",
		"excludes nothing"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("ccc continue --help does not state %q:\n%s", want, stdout)
		}
	}
}

// TestTheReferencePairCarriesARequestedSelectionThroughTheKeepAllPass pins the gate's other arm end to
// end at the CLI: the reference pair accepts the same request, the run converts, and the report states
// that the pass carried the whole read -- so the gate refuses the *pair*, never the flag everywhere, and
// a request cannot read as a selection that was applied.
func TestTheReferencePairCarriesARequestedSelectionThroughTheKeepAllPass(t *testing.T) {
	_, _ = continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	for _, strict := range []bool{false, true} {
		args := continueArgs(sessionID, "--select", "0-", "--dry-run")
		if strict {
			args = append(args, "--strict-selection")
		}
		code, stdout, stderr := runCLI(t, args...)
		if code != exitOK {
			t.Fatalf("ccc %v: exit %d, want %d (stdout %q, stderr %q)", args, code, exitOK, stdout, stderr)
		}
		for _, want := range []string{"keep-all pass", `"0-"`, "excluded nothing", "not applied"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("ccc %v: the report does not state %q:\n%s", args, want, stdout)
			}
		}
		if stdout != "" && !strings.Contains(stdout, "converted:") {
			t.Errorf("ccc %v: the run did not convert:\n%s", args, stdout)
		}
	}
}
