package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.kenn.io/agentsview/ccc/internal/ccc"
	"go.kenn.io/agentsview/internal/config"
)

func TestContinueJSONDistinguishesConversionInstallationAndVerification(t *testing.T) {
	continueEnvironment(t)
	targetHome := shellUnsafeHome(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID, "--json")...)
	if code != exitOK {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	var doc reportedContinueDocument
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	for _, spelling := range []string{`"state": "converted"`, `"state": "installed"`, `"source_check_state": "unchanged"`} {
		if !strings.Contains(stdout, spelling) {
			t.Errorf("missing %s:\n%s", spelling, stdout)
		}
	}
	if doc.UpstreamRevision != upstreamRevision || doc.Target != "codex" ||
		doc.Conversion.State != ccc.ConversionStateConverted || doc.Conversion.ReadFrom != "source" || doc.Conversion.DryRun ||
		doc.Conversion.Carried.Messages != 5 || doc.Conversion.Carried.ToolCalls != 1 || len(doc.Conversion.Losses) == 0 {
		t.Errorf("unexpected conversion: %+v", doc.Conversion)
	}
	for _, loss := range doc.Conversion.Losses {
		if loss.Category == "" || loss.Detail == "" || loss.Disposition == "" {
			t.Errorf("incomplete loss: %+v", loss)
		}
	}
	if doc.Installation.State != ccc.InstallationStateInstalled || !doc.Installation.Created ||
		doc.Installation.SourceCheckState != ccc.SourceCheckUnchanged || doc.Installation.Mechanism == "" {
		t.Errorf("unexpected installation: %+v", doc.Installation)
	}
	ts := doc.TargetSession
	wantResume := []string{missingTargetBinary, "resume", ts.SessionID}
	wantExec := []string{missingTargetBinary, "exec", "resume", ts.SessionID, "<prompt>"}
	wantCmd := "CODEX_HOME='" + targetHome + "' " + missingTargetBinary + " resume " + ts.SessionID
	if !strings.HasPrefix(ts.Path, targetHome) || ts.SessionID == "" ||
		!slices.Equal(ts.ResumeArguments, wantResume) || !slices.Equal(ts.ExecResumeArguments, wantExec) ||
		len(ts.ResumeEnvironment) != 1 || ts.ResumeEnvironment["CODEX_HOME"] != targetHome ||
		ts.ResumeCommand != wantCmd || ts.BinaryFound ||
		ts.CLIVersion == "" || ts.CLIVersionSource != "writer-pin" || len(ts.FormatLimits) == 0 {
		t.Errorf("unexpected target_session: %+v", ts)
	}
	if doc.Verification.Structure.State != "verified" ||
		doc.Verification.Load.State != "not-verified" || !strings.Contains(doc.Verification.Load.Detail, missingTargetBinary) ||
		doc.Verification.Resume.State != ccc.VerificationStateNotRequested || strings.Contains(stdout, "ccc:") {
		t.Errorf("unexpected verification: %+v", doc.Verification)
	}
}

func checkNoSourceContentForFixtures(t *testing.T, asJSON bool) {
	t.Helper()
	continueEnvironment(t)
	cfg, err := config.LoadReadOnly()
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}
	reasoning := false
	for _, project := range []string{"-home-user-code-example-api", "-home-user-code-tooling"} {
		fixture, ok := claudeFixtures(t)[project]
		if !ok {
			t.Fatalf("missing fixture %s", project)
		}
		needles, traces := sourceContentNeedles(t, cfg, fixture.sessionID)
		reasoning = reasoning || len(traces) > 0
		needles = append(needles, claudeOpeningPrompt(t, fixture.path))
		variants := [][]string{{}, {"--dry-run"}}
		if asJSON {
			variants = [][]string{{"--json"}, {"--dry-run", "--json"}}
		}
		for _, extra := range variants {
			code, stdout, stderr := runCLI(t, continueArgs(fixture.sessionID, extra...)...)
			if code != exitOK {
				t.Fatalf("exit %d for %v on %s, stderr: %s", code, extra, project, stderr)
			}
			if asJSON {
				if strings.Contains(stdout, "first_user_message") {
					t.Errorf("%v on %s carries first_user_message:\n%s", extra, project, stdout)
				}
				assertNoSourceContent(t, fmt.Sprintf("%v on %s", extra, project), []byte(stdout), needles)
				continue
			}
			for _, want := range []string{"source file:", "converted:", "structure:"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("%v on %s missing %q:\n%s", extra, project, want, stdout)
				}
			}
			for _, needle := range needles {
				if strings.Contains(stdout, needle) {
					t.Errorf("%v on %s carries %q:\n%s", extra, project, needle, stdout)
				} else if collapsed := oneLine(needle); collapsed != needle && strings.Contains(oneLine(stdout), collapsed) {
					t.Errorf("%v on %s carries collapsed %q:\n%s", extra, project, collapsed, stdout)
				}
			}
		}
	}
	if !reasoning {
		t.Fatal("no fixture carried a reasoning trace")
	}
}

func TestContinueJSONCarriesNoSourceContent(t *testing.T) { checkNoSourceContentForFixtures(t, true) }
func TestContinueHumanBlockCarriesNoSourceContent(t *testing.T) {
	checkNoSourceContentForFixtures(t, false)
}

func TestContinueInstallsPromptsTheReaderReadsDifferently(t *testing.T) {
	isolatedEnvironment(t)
	t.Setenv("CODEX_HOME", t.TempDir())

	for _, prompt := range []struct{ name, sessionID, text string }{
		{"the envelope is the whole prompt", "01a1e000-3333-7000-8000-00000000000a", agentsMDPrompt},
		{"the prompt carries text after the envelope", "01a1e000-3333-7000-8000-00000000000b", envelopeAndPrompt},
	} {
		t.Run(prompt.name, func(t *testing.T) {
			sessionID := envelopePromptTranscript(t, prompt.sessionID, prompt.text)
			for _, tc := range []struct {
				name      string
				extra     []string
				installed bool
			}{
				{"installed", []string{"--json"}, true},
				{"installed, --verify none", []string{"--verify", "none", "--json"}, true},
				{"dry run", []string{"--dry-run", "--json"}, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					code, stdout, stderr := runCLI(t, continueArgs(sessionID, tc.extra...)...)
					if code != exitOK {
						t.Fatalf("exit %d, stderr: %s", code, stderr)
					}
					var doc struct {
						Conversion struct {
							State   string `json:"state"`
							Carried struct {
								UserMessages int `json:"user_messages"`
							} `json:"carried"`
						} `json:"conversion"`
						TargetSession struct {
							Path string `json:"path"`
						} `json:"target_session"`
						Verification struct {
							Structure struct {
								State               string `json:"state"`
								NotReadBackVerbatim int    `json:"not_read_back_verbatim"`
							} `json:"structure"`
						} `json:"verification"`
						Warnings []string `json:"warnings"`
					}
					if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
						t.Fatalf("not JSON: %v\n%s", err, stdout)
					}
					if doc.Conversion.State != ccc.ConversionStateConverted || doc.Conversion.Carried.UserMessages != 1 ||
						doc.Verification.Structure.State != "verified" || doc.Verification.Structure.NotReadBackVerbatim != 1 ||
						!strings.Contains(strings.Join(doc.Warnings, "\n"), "not_read_back_verbatim") {
						t.Errorf("unexpected doc: %+v", doc)
					}
					if tc.installed {
						installed, err := os.ReadFile(doc.TargetSession.Path)
						if err != nil || !strings.Contains(string(installed), writerJSON(t, prompt.text)) {
							t.Errorf("installed file missing verbatim prompt: err=%v", err)
						}
					}
				})
			}
		})
	}
}

func TestContinueHumanOutputNamesTheResumeCommand(t *testing.T) {
	continueEnvironment(t)
	targetHome := shellUnsafeHome(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID)...)
	if code != exitOK {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"claude:" + sessionID + " → codex",
		"converted:    codex-rollout-jsonl",
		"installed:    " + targetHome,
		"resume:       CODEX_HOME='" + targetHome + "' " + missingTargetBinary + " resume ",
		"non-interactive resume: CODEX_HOME='" + targetHome + "' " + missingTargetBinary + " exec resume ",
		"structure:    verified",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
	installedLine := ""
	for _, line := range strings.Split(stdout, "\n") {
		if strings.HasPrefix(line, "  installed:    ") {
			installedLine = line
		}
	}
	if !strings.HasPrefix(installedLine, "  installed:    "+filepath.Join(targetHome, "sessions")+string(filepath.Separator)) ||
		!strings.HasSuffix(installedLine, " [hard-link]") || strings.Contains(stdout, "{") {
		t.Errorf("unexpected installedLine=%q or JSON leak", installedLine)
	}
}

func TestContinueHumanOutputReportsTheSourceCheck(t *testing.T) {
	_, targetHome := continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID)...)
	if code != exitOK || !strings.Contains(stdout, "source file:  unchanged (sha256 ") {
		t.Fatalf("exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	for _, tc := range []struct{ name, check, detail, wantLine string }{
		{
			"a source that moved while it was converted",
			ccc.SourceCheckChanged,
			"the source session changed while it was converted (sha256 aa before, bb after)",
			"source file:  changed while it was converted (the source session changed",
		},
		{
			"a comparison that did not run",
			ccc.SourceCheckNotVerified,
			"the run stopped before this check ran: re-reading the source session: no such file",
			"source file:  not verified (the run stopped before this check ran",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var block bytes.Buffer
			writeContinuation(&block, ccc.ContinueResult{
				Ref:        ccc.Ref{Provider: "claude", ID: sessionID},
				Target:     ccc.TargetCodex,
				Conversion: ccc.ConversionReport{State: ccc.ConversionStateConverted, Format: ccc.CodexTargetFormat},
				TargetSession: ccc.TargetReport{
					Home: targetHome, SessionID: "01a1e000-0000-7000-8000-000000000001",
					ResumeCommand: "codex resume 01a1e000-0000-7000-8000-000000000001",
				},
				Installation: ccc.InstallationReport{
					State: ccc.InstallationStateInstalled, Path: filepath.Join(targetHome, "session.jsonl"),
					SourceCheckState: tc.check, Detail: tc.detail,
				},
			})
			if !strings.Contains(block.String(), tc.wantLine) {
				t.Errorf("missing %q:\n%s", tc.wantLine, block.String())
			}
		})
	}
}

func TestContinueHumanOutputNamesAPartialSourceRead(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID)...)
	if code != exitOK {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"conversation: 8 message(s)",
		"fidelity:     1 malformed line(s)\n",
		"omitted:      malformed_source_lines ×1\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
	var truncated bytes.Buffer
	writeContinuation(&truncated, ccc.ContinueResult{
		Ref:        ccc.Ref{Provider: "claude", ID: sessionID},
		Target:     ccc.TargetCodex,
		Source:     &ccc.SessionReport{Fidelity: ccc.Fidelity{MalformedLines: 1, Truncated: true}},
		Conversion: ccc.ConversionReport{State: ccc.ConversionStateConverted, Format: ccc.CodexTargetFormat},
	})
	if !strings.Contains(truncated.String(), "fidelity:     1 malformed line(s), and the last record was still being written at read time\n") {
		t.Errorf("unfinished final record not named:\n%s", truncated.String())
	}
}

func TestContinueJSONCarriesTheSourceBoundary(t *testing.T) {
	continueEnvironment(t)
	sessionID, fixture := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID, "--json")...)
	if code != exitOK {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	var doc reportedContinueDocument
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	b := doc.Source.Boundary
	info, err := os.Stat(fixture)
	if err != nil {
		t.Fatalf("stat fixture: %v", err)
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	sum := sha256.Sum256(data)
	if b.State != ccc.SourceBoundaryTaken || b.Path != fixture || b.Bytes != info.Size() ||
		b.SHA256 != hex.EncodeToString(sum[:]) || b.RecordOffsets != ccc.SourceBoundaryRecordsClaimed ||
		b.RecordOffsetsDetail != "" || b.ReadBytes != info.Size() ||
		b.ReadCoverage != ccc.SourceBoundaryCoverageSizeMatch ||
		b.TerminatedRecordsEndBytes != b.Bytes || b.UnterminatedTailBytes != 0 || b.Detail == "" {
		t.Errorf("unexpected boundary: %+v", b)
	}
}

func TestContinueHumanOutputStatesTheSourceBoundary(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID)...)
	if code != exitOK {
		t.Fatalf("exit %d, stderr: %s", code, stderr)
	}
	for _, want := range []string{
		"boundary:     2051 byte(s) read; the file is the size the read's own snapshot recorded (a size match, not a byte-identity check)\n",
		"records:      the source's records end at a line feed at byte 2051: the file ends at a record boundary\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "unterminated:") {
		t.Errorf("unexpected unterminated line:\n%s", stdout)
	}

	for _, tc := range []struct {
		name      string
		boundary  *ccc.SourceBoundary
		wantLines []string
		absent    []string
	}{
		{
			name: "a record the file had not terminated",
			boundary: &ccc.SourceBoundary{
				State: ccc.SourceBoundaryTaken, Path: "/src/session.jsonl", Bytes: 1835,
				SHA256: "010a14dd", ReadBytes: 1835, ReadCoverage: ccc.SourceBoundaryCoverageSizeMatch,
				RecordOffsets: ccc.SourceBoundaryRecordsClaimed, TerminatedRecordsEndBytes: 1792, UnterminatedTailBytes: 43,
			},
			wantLines: []string{
				"boundary:     1835 byte(s) read; the file is the size the read's own snapshot recorded (a size match, not a byte-identity check)\n",
				"records:      the source's records end at a line feed at byte 1792: the last 43 byte(s) are a record the source had not terminated\n",
			},
			absent: []string{"not part of this conversion", "unpublished"},
		},
		{
			name: "a compressed container of the records",
			boundary: &ccc.SourceBoundary{
				State: ccc.SourceBoundaryTaken, Path: "/src/rollout.jsonl.zst", Bytes: 3626,
				SHA256: "415bbc31", ReadBytes: 3626, ReadCoverage: ccc.SourceBoundaryCoverageSizeMatch,
				RecordOffsets: ccc.SourceBoundaryRecordsNotClaimed,
				RecordOffsetsDetail: "the file's own bytes are not a transcript of text lines (a compressed " +
					"or otherwise binary container of the records, or a sequence that does not decode as " +
					"text), so no byte offset into them is a record boundary",
			},
			wantLines: []string{
				"boundary:     3626 byte(s) read; the file is the size the read's own snapshot recorded (a size match, not a byte-identity check)\n",
				"records:      no line-record offsets claimed: the file's own bytes are not a transcript of " +
					"text lines (a compressed or otherwise binary container of the records, or a sequence " +
					"that does not decode as text), so no byte offset into them is a record boundary\n",
			},
			absent: []string{"records end at byte", "unterminated:"},
		},
		{
			name: "a file that moved while it was read",
			boundary: &ccc.SourceBoundary{
				State: ccc.SourceBoundaryTaken, Path: "/src/session.jsonl", Bytes: 1835,
				SHA256: "010a14dd", ReadBytes: 1792, ReadCoverage: ccc.SourceBoundaryCoverageSizeMismatch,
				RecordOffsets: ccc.SourceBoundaryRecordsClaimed, TerminatedRecordsEndBytes: 1835,
			},
			wantLines: []string{
				"boundary:     1835 byte(s) read; the file moved while it was read: the read's own snapshot " +
					"of it recorded 1792 byte(s), so which of these bytes the conversion covered is not established\n",
			},
		},
		{
			name: "no file was open",
			boundary: &ccc.SourceBoundary{
				State: ccc.SourceBoundaryNotTaken, Detail: "the conversion read an archive row, so no source file was open at all",
			},
			wantLines: []string{"boundary:     not taken (the conversion read an archive row, so no source file was open at all)\n"},
			absent:    []string{"byte(s) read"},
		},
		{
			name: "records that are not appended lines",
			boundary: &ccc.SourceBoundary{
				State: ccc.SourceBoundaryTaken, Path: "/src/state.json", Bytes: 3626,
				SHA256: "415bbc31", RecordOffsets: ccc.SourceBoundaryRecordsNotClaimed,
				RecordOffsetsDetail: "the provider's own declarations do not make this source a transcript of appended line records",
			},
			wantLines: []string{
				"boundary:     3626 byte(s) read\n",
				"records:      no line-record offsets claimed: the provider's own declarations do not make this source a transcript of appended line records\n",
			},
			absent: []string{"records end at byte"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var block bytes.Buffer
			writeContinuation(&block, ccc.ContinueResult{
				Ref: ccc.Ref{Provider: "claude", ID: sessionID}, Target: ccc.TargetCodex,
				Source:     &ccc.SessionReport{Boundary: tc.boundary},
				Conversion: ccc.ConversionReport{State: ccc.ConversionStateConverted, Format: ccc.CodexTargetFormat},
			})
			out := block.String()
			for _, want := range tc.wantLines {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q:\n%s", want, out)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(out, absent) {
					t.Errorf("unexpectedly contains %q:\n%s", absent, out)
				}
			}
		})
	}

	var absent bytes.Buffer
	writeContinuation(&absent, ccc.ContinueResult{
		Ref: ccc.Ref{Provider: "claude", ID: sessionID}, Target: ccc.TargetCodex,
		Source:     &ccc.SessionReport{},
		Conversion: ccc.ConversionReport{State: ccc.ConversionStateConverted, Format: ccc.CodexTargetFormat},
	})
	if strings.Contains(absent.String(), "boundary:") {
		t.Errorf("absent boundary printed:\n%s", absent.String())
	}
}

func TestContinueDryRunInstallsNothingThroughTheCLI(t *testing.T) {
	_, targetHome := continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	code, stdout, stderr := runCLI(t, continueArgs(sessionID, "--dry-run", "--json")...)
	if code != exitOK || !strings.Contains(stdout, `"state": "not-installed"`) || !strings.Contains(stdout, `"dry_run": true`) {
		t.Fatalf("dry-run JSON: exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	if entries, err := os.ReadDir(targetHome); err != nil || len(entries) != 0 {
		t.Errorf("dry run wrote to target home: %v (err %v)", entries, err)
	}

	code, stdout, stderr = runCLI(t, continueArgs(sessionID, "--dry-run")...)
	if code != exitOK ||
		!strings.Contains(stdout, "installation: dry run, nothing written to "+targetHome) ||
		strings.Count(stdout, "(proposed; nothing was installed)") != 3 ||
		strings.Contains(stdout, "\n  installed:") {
		t.Errorf("dry-run human block: exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}

	marker := filepath.Join(t.TempDir(), "harness-started")
	t.Setenv(stubMarkerEnv, marker)
	freshHome := filepath.Join(t.TempDir(), "fresh-home")
	code, stdout, stderr = runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", stubTargetBinary(t), "--target-home", freshHome, "--dry-run", "--json")
	if code != exitOK || !strings.Contains(stdout, `"state": "not-verified"`) ||
		!strings.Contains(stdout, "a dry run installs nothing") {
		t.Fatalf("dry-run with stub: exit=%d stderr=%q stdout=%q", code, stderr, stdout)
	}
	for _, path := range []string{marker, freshHome} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("dry run created %s", path)
		}
	}

	marker = filepath.Join(t.TempDir(), "harness-started-installed")
	t.Setenv(stubMarkerEnv, marker)
	code, _, stderr = runCLI(t, "continue", "claude:"+sessionID, "--to", "codex",
		"--target-binary", stubTargetBinary(t), "--json")
	if code != exitFailure {
		t.Fatalf("installed run with refusing stub: exit=%d stderr=%q", code, stderr)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("installed run did not start stub: %v", err)
	}
}

func TestContinueUsageErrors(t *testing.T) {
	continueEnvironment(t)
	sessionID, _ := claudeFixture(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no target", []string{"continue", "claude:" + sessionID}, "--to"},
		{"unknown target", []string{"continue", "claude:" + sessionID, "--to", "gemini"}, "gemini"},
		{"unknown level", []string{"continue", "claude:" + sessionID, "--to", "codex", "--target-binary", missingTargetBinary, "--verify", "perhaps"}, "perhaps"},
		{"resume without a prompt", []string{"continue", "claude:" + sessionID, "--to", "codex", "--target-binary", missingTargetBinary, "--verify", "resume"}, "--resume-prompt"},
		{"no reference", []string{"continue", "--to", "codex"}, "usage: ccc continue"},
		{"unknown provider", []string{"continue", "nope:" + sessionID, "--to", "codex"}, "nope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, tc.args...)
			if code != exitUsage || !strings.Contains(stderr, tc.want) || strings.TrimSpace(stdout) != "" {
				t.Errorf("exit=%d stdout=%q stderr=%q, want exitUsage containing %q", code, stdout, stderr, tc.want)
			}
		})
	}
}

func TestContinueRefusesAMissingDataDirectoryNobodyNamed(t *testing.T) {
	isolatedEnvironment(t)
	sessionID, _ := claudeFixture(t)
	missing := filepath.Join(t.TempDir(), "absent")
	t.Setenv("CODEX_HOME", missing)
	code, stdout, stderr := runCLI(t, "continue", "claude:"+sessionID, "--to", "codex", "--target-binary", missingTargetBinary)
	if code != exitFailure || !strings.Contains(stderr, "--target-home") || strings.TrimSpace(stdout) != "" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("refused run created %s", missing)
	}
}

func TestContinueHelpIsARequestNotAFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	code, stdout, stderr := runCLI(t, "continue", "-h")
	if code != exitOK || !strings.Contains(stdout, "usage: ccc continue") {
		t.Fatalf("continue -h: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, _ = runCLI(t, "help")
	if code != exitOK {
		t.Fatalf("help exit %d", code)
	}
	for _, want := range []string{
		"ccc continue <provider>:<session-id-or-path> --to codex|claude",
		"ccc continue claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 --to codex",
		"ccc continue codex:0c8e5f21-6f24-4a57-9d59-0d1a51b4c8e3 --to claude",
		"codex resume <session-id>",
		"claude --resume <session-id>",
		"--verify LEVEL",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help missing %q", want)
		}
	}
	var tail bytes.Buffer
	writeBoundary(&tail, &ccc.SourceBoundary{
		State: ccc.SourceBoundaryTaken, Path: "/src/session.jsonl", Bytes: 1835,
		SHA256: "010a14dd", ReadBytes: 1835, ReadCoverage: ccc.SourceBoundaryCoverageSizeMatch,
		RecordOffsets: ccc.SourceBoundaryRecordsClaimed, TerminatedRecordsEndBytes: 1792, UnterminatedTailBytes: 43,
	})
	unterminatedLabel := tailLabelOf(t, tail.String())
	flat := strings.Join(strings.Fields(stdout), " ")
	for _, want := range []string{
		"A conversion is a snapshot of the source at one moment",
		"writes another new session -- never a merge into one that an agent may already have continued",
		"names the boundary each snapshot covers",
		"'" + unterminatedLabel + ":' line and the run's warnings state those bytes",
		"no record offset claimed for them",
		"The Claude Code resume commands name the path the probe found for it",
		"The Codex commands keep the spelling given here (or codex)",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("help missing %q", want)
		}
	}
}
