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

// countingSourceReads stands in for the source reader and counts the reads asked of it: the selection
// refusal's promise is that a refused command line costs no read of the source, and the reader itself is
// where that promise is observable -- a read a buggy run discarded would leave no trace in the run's
// error.
type countingSourceReads struct {
	calls int
}

func (r *countingSourceReads) Read(context.Context, ccc.Ref) (ccc.Conversation, error) {
	r.calls++
	return ccc.Conversation{}, errors.New("a refused selection must not open the source")
}

// selectionTestReader points the CLI's reader seam at a counting reader for the duration of one case.
func selectionTestReader(t *testing.T) *countingSourceReads {
	t.Helper()
	reads := &countingSourceReads{}
	original := newContinueReader
	t.Cleanup(func() { newContinueReader = original })
	newContinueReader = func(config.Config) ccc.SourceReads { return reads }
	return reads
}

// targetTreeFiles answers every file below a directory, so a refused run can be said to have written
// nothing at all rather than only that one expected file is absent.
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

// acceptedSources answers the source inventory the configured reader resolves for this test
// environment: the repository's own answer to "every accepted source", so the refusal matrix is driven
// from it rather than from a hand-kept list of names.
func acceptedSources(t *testing.T) []string {
	t.Helper()
	cfg, err := readConfiguration("")
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	providers := ccc.NewSourceReader(cfg).Providers()
	if len(providers) < 3 {
		t.Fatalf("the configured reader answers %d provider(s) (%v): the matrix would not cross a real "+
			"source inventory", len(providers), providers)
	}
	found := false
	for _, provider := range providers {
		if provider == "claude" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the source inventory %v does not include the reference pair's source", providers)
	}
	return providers
}

// TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened is T7: both flags, each on its own,
// are refused by name on every accepted source crossed with every target -- the reference pair included
// -- with the usage exit code, no read of the source and no file under the target home. The
// reference-pair diagnostic itself names 0009d; the refusal is its own diagnostic, never the usage text.
func TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	sources := acceptedSources(t)
	arms := []struct {
		name string
		args []string
		want string
	}{
		{name: "select", args: []string{"--select", "0-"}, want: "--select"},
		{name: "select-empty", args: []string{"--select", ""}, want: "--select"},
		{name: "strict-selection", args: []string{"--strict-selection"}, want: "--strict-selection"},
		{name: "strict-selection-false", args: []string{"--strict-selection=false"}, want: "--strict-selection"},
	}
	for _, source := range sources {
		for _, target := range ccc.Targets() {
			for _, arm := range arms {
				t.Run(source+"-to-"+target+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					// The nonexistent binary keeps a bypassed refusal offline: the probe resolves and runs
					// the default harness on PATH before the counting reader can stop the run.
					args := append([]string{"continue", source + ":selection-refusal-test", "--to", target,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, stdout, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
					}
					if !strings.Contains(stderr, "selection is not performed by this build") {
						t.Errorf("stderr = %q, want the named selection refusal", stderr)
					}
					if !strings.Contains(stderr, arm.want) {
						t.Errorf("stderr = %q, want it to name %s", stderr, arm.want)
					}
					if strings.Contains(stderr, "usage:") {
						t.Errorf("the refusal quote the usage text instead of a diagnostic of its own: %q", stderr)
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
					if source == "claude" && target == ccc.TargetCodex {
						if !strings.Contains(stderr, "0009d") {
							t.Errorf("the reference pair's refusal does not name the increment that adds the "+
								"capability: %q", stderr)
						}
						if !strings.Contains(stderr, "reference pair") {
							t.Errorf("the reference pair's refusal does not say it refuses the reference pair "+
								"too: %q", stderr)
						}
						if !strings.Contains(stderr, ") itself included") {
							t.Errorf("the reference pair's refusal is not the reference-specific diagnostic "+
								"(the marker `) itself included` is absent): %q", stderr)
						}
						if strings.Contains(stderr, "(this run reads ") {
							t.Errorf("the reference pair's refusal answered with the generic diagnostic: %q", stderr)
						}
					} else {
						if !strings.Contains(stderr, "(this run reads ") {
							t.Errorf("the refusal for %s→%s is not the generic diagnostic (the marker `(this run "+
								"reads ` is absent): %q", source, target, stderr)
						}
						if strings.Contains(stderr, ") itself included") {
							t.Errorf("the refusal for %s→%s answered with the reference-specific diagnostic: %q",
								source, target, stderr)
						}
					}
				})
			}
		}
	}
}

// TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad pins the CLI's ordering: the core's request
// refusal runs before the configuration is loaded, so a configuration that cannot be read never masks
// the named refusal or its usage exit code.
func TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad(t *testing.T) {
	dataDir, _ := continueEnvironment(t)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("creating the data directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"),
		[]byte("this is not = a valid = config\n"), 0o600); err != nil {
		t.Fatalf("writing the malformed configuration: %v", err)
	}
	reads := selectionTestReader(t)
	targetHome := t.TempDir()
	for _, arm := range [][]string{{"--select", "0-"}, {"--strict-selection"}} {
		args := append([]string{"continue", "claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10", "--to", "codex",
			"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm...)
		reads.calls = 0
		code, stdout, stderr := runCLI(t, args...)
		if code != exitUsage {
			t.Errorf("ccc %v: exit %d, want %d (stdout %q, stderr %q)", args, code, exitUsage, stdout, stderr)
		}
		if !strings.Contains(stderr, "selection is not performed by this build") {
			t.Errorf("ccc %v: stderr = %q, want the named refusal", args, stderr)
		}
		if strings.Contains(stderr, "configuration") {
			t.Errorf("ccc %v: the configuration was loaded and its error answered instead: %q", args, stderr)
		}
		if reads.calls != 0 {
			t.Errorf("ccc %v: the refused run read the source %d time(s)", args, reads.calls)
		}
	}
}

// TestSelectionIsStatedOnBothHelpSurfaces is T8: `ccc help` and `ccc continue --help` both say that no
// selection is performed, name both flags and the increment that adds the capability, and promise no
// filtering the build does not do.
func TestSelectionIsStatedOnBothHelpSurfaces(t *testing.T) {
	for _, surface := range []struct {
		name string
		args []string
	}{
		{name: "ccc help", args: []string{"help"}},
		{name: "ccc continue --help", args: []string{"continue", "--help"}},
	} {
		t.Run(surface.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, surface.args...)
			if code != exitOK {
				t.Fatalf("%v: exit %d, want %d (stderr %q)", surface.args, code, exitOK, stderr)
			}
			for _, want := range []string{
				"--select",
				"--strict-selection",
				"no selection is performed",
				"0009d",
				"accepts nothing and filters nothing",
			} {
				if !strings.Contains(stdout, want) {
					t.Errorf("%v does not state %q:\n%s", surface.args, want, stdout)
				}
			}
		})
	}
}
