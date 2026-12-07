package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
)

// countingSourceReads stands in for the source reader and counts the reads asked of it: a refusal this
// build performs before the source is opened leaves no trace in the run's error, and the reader is where
// that is observable.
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

// TestSelectionFlagsAreRefusedOutsideTheSelectionPairsBeforeTheSourceIsOpened pins the pair gate: both
// flags, each on its own, are refused by name on every accepted source crossed with every target except
// the pairs this build performs a selection on (Claude Code → Codex, goal 0009d; Claude Code → Pi, goal
// 0018; Claude Code → OMP, goal 0019; Claude Code → OpenCode, goal 0020), with the usage exit code, no
// read of the source and no file under the target home.
func TestSelectionFlagsAreRefusedOutsideTheSelectionPairsBeforeTheSourceIsOpened(t *testing.T) {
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
			if selectionPair(source, target) {
				continue
			}
			for _, arm := range arms {
				t.Run(source+"-to-"+target+"-"+arm.name, func(t *testing.T) {
					targetHome := t.TempDir()
					args := append([]string{"continue", source + ":selection-refusal-test", "--to", target,
						"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
					reads.calls = 0
					code, stdout, stderr := runCLI(t, args...)
					if code != exitUsage {
						t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
					}
					if !strings.Contains(stderr, "selection is not performed on this pair by this build") {
						t.Errorf("stderr = %q, want the named selection refusal", stderr)
					}
					if !strings.Contains(stderr, arm.want) {
						t.Errorf("stderr = %q, want it to name %s", stderr, arm.want)
					}
					if strings.Contains(stderr, "usage:") {
						t.Errorf("the refusal quoted the usage text instead of a diagnostic of its own: %q", stderr)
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
	}
}

// selectionPair names the pairs the shipped help surfaces say perform a selection. The refusal matrix
// is asserted against this list rather than against the gate under test: a gate that wrongly accepted a
// pair would otherwise be skipped by its own answer and the matrix would pass about the wrong pairs.
func selectionPair(source, target string) bool {
	switch target {
	case ccc.TargetCodex, ccc.TargetPi, ccc.TargetOMP, ccc.TargetOpenCode:
		return source == "claude"
	case ccc.TargetClaude:
		return source == "codex"
	}
	return false
}

// TestTheSelectionPairsRefuseABadSelectionRequestBeforeTheSourceIsOpened pins the acceptance surface's
// own refusals: an empty specification, a malformed one and a strict flag with nothing to select are
// answered with the usage exit code and no read, on every pair where selection is performed.
func TestTheSelectionPairsRefuseABadSelectionRequestBeforeTheSourceIsOpened(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	arms := []struct {
		name string
		args []string
		want []string
	}{
		{name: "empty", args: []string{"--select", ""}, want: []string{"--select", "empty specification"}},
		{name: "malformed", args: []string{"--select", "3-1"}, want: []string{"backwards"}},
		{name: "strict-without-select", args: []string{"--strict-selection"}, want: []string{"--strict-selection", "--select"}},
	}
	for _, arm := range arms {
		for _, pair := range selectionPairCases() {
			t.Run(arm.name+"-"+pair.target, func(t *testing.T) {
				targetHome := t.TempDir()
				args := append([]string{"continue", pair.source + ":selection-refusal-test", "--to", pair.target,
					"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
				reads.calls = 0
				code, stdout, stderr := runCLI(t, args...)
				if code != exitUsage {
					t.Errorf("exit %d, want %d (stdout %q, stderr %q)", code, exitUsage, stdout, stderr)
				}
				for _, want := range arm.want {
					if !strings.Contains(stderr, want) {
						t.Errorf("stderr = %q, want it to name %q", stderr, want)
					}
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
}

// TestAValidSelectionOnEveryPairReachesTheRead is the control: the same command line with a valid
// specification passes the pair gate on each selection pair, loads no refusal, and asks the reader for
// the session.
func TestAValidSelectionOnEveryPairReachesTheRead(t *testing.T) {
	continueEnvironment(t)
	reads := selectionTestReader(t)
	for _, pair := range selectionPairCases() {
		t.Run(pair.target, func(t *testing.T) {
			reads.calls = 0
			code, _, stderr := runCLI(t, "continue", pair.source+":selection-refusal-test", "--to", pair.target,
				"--select", "0-", "--target-home", t.TempDir(), "--target-binary", missingTargetBinary)
			if code == exitUsage {
				t.Errorf("a valid selection was answered with the usage exit code: %q", stderr)
			}
			if strings.Contains(stderr, "selection is not performed") {
				t.Errorf("a valid selection was refused by the pair gate: %q", stderr)
			}
			if reads.calls != 1 {
				t.Errorf("the accepted selection read the source %d time(s), want 1", reads.calls)
			}
		})
	}
}

// selectionPairCases names the shipped selection pairs once for the CLI matrices, with the source each
// route performs its selection over.
func selectionPairCases() []struct{ source, target string } {
	return []struct{ source, target string }{
		{"claude", ccc.TargetCodex},
		{"claude", ccc.TargetPi},
		{"claude", ccc.TargetOMP},
		{"claude", ccc.TargetOpenCode},
		{"codex", ccc.TargetClaude},
	}
}

// TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad pins the CLI's ordering: the selection
// request is answered before the configuration is loaded, so a configuration that cannot be read never
// masks a refused selection or its usage exit code.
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
	arms := []struct {
		name string
		args []string
		want string
	}{
		{name: "non-reference-pair", args: []string{"--to", "claude", "--select", "0-"}, want: "selection is not performed on this pair"},
		{name: "malformed-on-reference-pair", args: []string{"--to", "codex", "--select", "3-1"}, want: "backwards"},
		{name: "strict-without-select", args: []string{"--to", "codex", "--strict-selection"}, want: "--strict-selection"},
	}
	for _, arm := range arms {
		t.Run(arm.name, func(t *testing.T) {
			args := append([]string{"continue", "claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10",
				"--target-home", targetHome, "--target-binary", missingTargetBinary}, arm.args...)
			reads.calls = 0
			code, stdout, stderr := runCLI(t, args...)
			if code != exitUsage {
				t.Errorf("ccc %v: exit %d, want %d (stdout %q, stderr %q)", args, code, exitUsage, stdout, stderr)
			}
			if !strings.Contains(stderr, arm.want) {
				t.Errorf("ccc %v: stderr = %q, want the refusal naming %q", args, stderr, arm.want)
			}
			if strings.Contains(stderr, "configuration") {
				t.Errorf("ccc %v: the configuration was loaded and its error answered instead: %q", args, stderr)
			}
			if reads.calls != 0 {
				t.Errorf("ccc %v: the refused run read the source %d time(s)", args, reads.calls)
			}
		})
	}
}

// TestSelectionIsStatedOnBothHelpSurfaces pins both help surfaces to the shipped acceptance surface: the
// flags, every pair that performs a selection, and the refusal on every other pair.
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
				"claude:… --to codex",
				"claude:… --to pi",
				"claude:… --to omp",
				"claude:… --to opencode",
				"codex:… --to claude",
				"refused by name",
			} {
				if !strings.Contains(stdout, want) {
					t.Errorf("%v does not state %q:\n%s", surface.args, want, stdout)
				}
			}
		})
	}
}

// TestContinueReportsTheSelectionOnBothSurfaces is D2/D4's report arm on every route that performs a
// selection: a selected dry run's JSON document carries the selection's classes and a disposition row for
// every source record, the structure block carries the plan check the offline read-back performed, and
// the human block prints the same selection and its required records.
func TestContinueReportsTheSelectionOnBothSurfaces(t *testing.T) {
	continueEnvironment(t)
	// The Codex home is the environment's; the Pi and OMP homes resolve through their own variable, and
	// a derived home that does not exist is refused on a host whose user has never run either.
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	session := "9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10"
	for _, target := range []string{ccc.TargetCodex, ccc.TargetPi, ccc.TargetOMP, ccc.TargetOpenCode} {
		t.Run(target, func(t *testing.T) {
			spec := "0-3"
			if target == ccc.TargetOpenCode {
				// The fixture's tool pair records no outcome word, which this route refuses rather than
				// publishing under an invented state; the default arm selects the dialogue around it.
				spec = "0-1,4-7"
			}
			args := []string{"continue", "claude:" + session, "--to", target, "--select", spec,
				"--dry-run", "--json", "--verify", "none"}
			if target == ccc.TargetOpenCode {
				// This route's dry run installs through the harness's own importer, so the check needs a
				// harness that answers: the stub writes the same store the fixture writer does.
				args = append(args, "--target-home", openCodeHomeFor(t), "--target-binary", stubOpenCodeBinary(t))
			} else {
				args = append(args, "--target-binary", missingTargetBinary)
			}
			code, stdout, stderr := runCLI(t, args...)
			if code != exitOK {
				t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
			}
			wantEmitted := map[int]bool{0: true, 1: true, 2: true, 3: true}
			if target == ccc.TargetOpenCode {
				wantEmitted = map[int]bool{0: true, 1: true, 4: true, 5: true, 6: true, 7: true}
			}
			assertSelectionReport(t, stdout, target, args, spec, wantEmitted)
		})
	}
	// The source-direction pair: a Codex rollout is the read, and the Claude Code target applies the same
	// seam. The spec names the opening prompt, the call with its folded output, and the first answer.
	t.Run("codex-to-claude", func(t *testing.T) {
		spec := "0-2"
		args := []string{"continue", "codex:" + codexFixtureRefRelative, "--to", ccc.TargetClaude,
			"--select", spec, "--dry-run", "--json", "--verify", "none",
			"--target-binary", missingTargetBinary}
		code, stdout, stderr := runCLI(t, args...)
		if code != exitOK {
			t.Fatalf("exit %d, want %d (stderr %q)", code, exitOK, stderr)
		}
		assertSelectionReport(t, stdout, ccc.TargetClaude, args, spec,
			map[int]bool{0: true, 1: true, 2: true})
	})
}

func assertSelectionReport(
	t *testing.T, stdout, target string, args []string, spec string, wantEmitted map[int]bool,
) {
	t.Helper()
	var document struct {
		Conversion struct {
			Selection *struct {
				Spec   string `json:"spec"`
				Strict bool   `json:"strict"`
				Space  struct {
					Records int `json:"records"`
				} `json:"ordinal_space"`
				Included struct {
					Count   int      `json:"count"`
					Regions []string `json:"regions"`
				} `json:"included"`
				Excluded struct {
					Count int `json:"count"`
				} `json:"excluded"`
			} `json:"selection"`
			Dispositions []struct {
				Position    int    `json:"position"`
				Ordinal     int    `json:"ordinal"`
				Requirement string `json:"requirement"`
				Planned     string `json:"planned"`
				Disposition string `json:"disposition"`
				Items       int    `json:"items"`
			} `json:"record_dispositions"`
		} `json:"conversion"`
		Verification struct {
			Structure struct {
				State     string `json:"state"`
				Selection *struct {
					Records     int `json:"records"`
					PlannedEmit int `json:"planned_emit"`
					PlannedOmit int `json:"planned_omit"`
					Emitted     int `json:"emitted"`
					Omitted     int `json:"omitted"`
				} `json:"selection"`
			} `json:"structure"`
		} `json:"verification"`
	}
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decoding the report: %v\n%s", err, stdout)
	}
	selection := document.Conversion.Selection
	if selection == nil {
		t.Fatalf("the report carries no selection block:\n%s", stdout)
	}
	if selection.Spec != spec || selection.Strict {
		t.Errorf("selection = %+v, want spec %s and the default arm", selection, spec)
	}
	wantIncluded := len(wantEmitted)
	if selection.Included.Count != wantIncluded || selection.Excluded.Count == 0 {
		t.Errorf("included/excluded = %d/%d, want the %d named records and a non-empty tail",
			selection.Included.Count, selection.Excluded.Count, wantIncluded)
	}
	if len(document.Conversion.Dispositions) != selection.Space.Records {
		t.Errorf("%d disposition row(s) for the report's %d record(s)", len(document.Conversion.Dispositions),
			selection.Space.Records)
	}
	for index, row := range document.Conversion.Dispositions {
		if row.Position != index {
			t.Errorf("row %d names position %d", index, row.Position)
		}
		if wantEmitted[index] {
			if row.Disposition != "emitted" || row.Items == 0 {
				t.Errorf("row %d = %+v, want an emitted record with items", index, row)
			}
		} else if row.Disposition != "omitted" || row.Items != 0 {
			t.Errorf("row %d = %+v, want an omitted record", index, row)
		}
	}
	structure := document.Verification.Structure
	if structure.State != "verified" || structure.Selection == nil {
		t.Fatalf("structure = %+v, want a verified artifact with its plan check", structure)
	}
	if structure.Selection.Records != len(document.Conversion.Dispositions) ||
		structure.Selection.Emitted != structure.Selection.PlannedEmit ||
		structure.Selection.Omitted != structure.Selection.PlannedOmit {
		t.Errorf("plan check = %+v, want every planned row matched", structure.Selection)
	}

	humanArgs := append([]string(nil), args...)
	for index, word := range humanArgs {
		if word == "--json" {
			humanArgs = append(humanArgs[:index], humanArgs[index+1:]...)
			break
		}
	}
	code, human, stderr := runCLI(t, humanArgs...)
	if code != exitOK {
		t.Fatalf("human run: exit %d, want %d (stderr %q)", code, exitOK, stderr)
	}
	for _, want := range []string{"selection:", "selected:", "record 0", "selected/emit/emitted"} {
		if !strings.Contains(human, want) {
			t.Errorf("the human report does not state %q:\n%s", want, human)
		}
	}
}
