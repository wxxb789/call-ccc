package ccc

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func ompProbeAnswers(t *testing.T, withModel bool) []piRPCResponse {
	t.Helper()
	responses, err := readPiResponses(strings.NewReader(ompRPCStdout("", 0, nil, "", withModel)))
	if err != nil {
		t.Fatalf("readPiResponses: %v", err)
	}
	return responses
}

func TestVerifyOMPLoadResolvesTheInstalledSessionAndItsControl(t *testing.T) {
	home, cwd, data, installed := installedOMPSession(t)
	before := hashFile(t, installed)
	directory := ompProjectDirFor(cwd, "/home/nobody", "/var/empty")
	rpc := &fakeOMPRPC{installed: ompFixtureRef.ID, roles: []string{"user", "assistant", "toolResult", "assistant", "assistant"}}
	resolved := withFakeOMPHarness(t, rpc, nil)

	ver := VerifyOMPLoad(context.Background(), OMPLoadOptions{
		Binary: OMPBinaryDefault, SessionID: ompFixtureRef.ID, Cwd: cwd, Directory: directory,
		FileName: filepath.Base(installed), Data: data, Installed: installed, Timeout: time.Minute,
	})
	if ver.State != VerificationStateVerified || len(rpc.calls) != 2 {
		t.Fatalf("ver=%+v calls=%d", ver, len(rpc.calls))
	}
	for i, call := range rpc.calls {
		resumed := ""
		for _, arg := range call.arguments {
			if strings.HasPrefix(arg, "--resume=") {
				resumed = strings.TrimPrefix(arg, "--resume=")
			}
		}
		if call.home == home || call.cwd != cwd || call.executable != resolved ||
			!slices.Contains(call.arguments, "--mode") || !slices.Contains(call.arguments, "rpc") ||
			resumed == "" || !strings.Contains(call.home, "ccc-omp-load-") ||
			call.sessionDir != filepath.Join(call.home, ompSessionsSubdir, directory) ||
			!strings.Contains(call.models, "example-proxy") || !strings.Contains(call.models, "example-model-2") ||
			!strings.Contains(call.models, "auth: none") {
			t.Errorf("arm %d call invalid: %+v", i, call)
		}
		if i == 0 {
			if resumed != ompFixtureRef.ID || call.copyPath == "" || !bytes.Equal(call.copyBytes, data) {
				t.Errorf("arm 0 resumed=%q copyPath=%q len=%d/%d", resumed, call.copyPath, len(call.copyBytes), len(data))
			}
		} else if resumed == ompFixtureRef.ID || call.copyPath != "" {
			t.Errorf("arm 1 resumed=%q copyPath=%q", resumed, call.copyPath)
		}
	}
	if !strings.Contains(ver.Detail, "not found") || strings.Contains(ver.Detail, installed) || hashFile(t, installed) != before {
		t.Errorf("detail=%q or installed mutated", ver.Detail)
	}
}

func TestVerifyOMPLoadRefusesEveryBadAnswer(t *testing.T) {
	home, cwd, data, installed := installedOMPSession(t)
	directory := ompProjectDirFor(cwd, "/home/nobody", "/var/empty")
	roles := piModelVisibleRoles(data)
	for _, tc := range []struct {
		name       string
		setup      func(*fakeOMPRPC)
		override   []byte
		cwd        string
		wantDetail string
	}{
		{"a different session id answered", func(r *fakeOMPRPC) { r.answerSessionID = "99999999-9999-4999-8999-999999999999" }, nil, cwd, ""},
		{"a message count that disagrees with the file", func(r *fakeOMPRPC) { r.messageCount = len(roles) + 3 }, nil, cwd, "message"},
		{"a message list whose roles disagree with the file", func(r *fakeOMPRPC) {
			r.roles = slices.Clone(roles)
			r.roles[0], r.roles[1] = r.roles[1], r.roles[0]
		}, nil, cwd, "position"},
		{"an answer from another file", func(r *fakeOMPRPC) {
			r.sessionFile = filepath.Join(home, "sessions", directory, filepath.Base(installed))
		}, nil, cwd, ""},
		{"a control arm that answers", func(r *fakeOMPRPC) { r.controlSucceeds = true }, nil, cwd, ""},
		{"a control arm whose error is not the missed lookup", func(r *fakeOMPRPC) { r.controlErrorText = "Error: No default model selected." }, nil, cwd, "No default model selected"},
		{"a control arm that wrote a session", func(r *fakeOMPRPC) { r.plantControl = true }, nil, cwd, ""},
		{"an installed file the check altered", func(r *fakeOMPRPC) { r.mutateInstalledAt = installed }, nil, cwd, ""},
		{"a file that names no model", nil, []byte(`{"type":"message","id":"u","parentId":null,"message":{"role":"user","content":"hi"}}` + "\n"), cwd, "model"},
		{"a recorded directory this host does not have", nil, nil, filepath.Join(cwd, "not-here"), "no longer exists"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &fakeOMPRPC{installed: ompFixtureRef.ID, roles: roles}
			if tc.setup != nil {
				tc.setup(rpc)
			}
			withFakeOMPHarness(t, rpc, nil)
			d := data
			if tc.override != nil {
				d = tc.override
			}
			ver := VerifyOMPLoad(context.Background(), OMPLoadOptions{
				Binary: OMPBinaryDefault, SessionID: ompFixtureRef.ID, Cwd: tc.cwd,
				Directory: directory, FileName: filepath.Base(installed),
				Data: d, Installed: installed, Timeout: time.Minute,
			})
			if ver.State == VerificationStateVerified || (tc.wantDetail != "" && !strings.Contains(ver.Detail, tc.wantDetail)) {
				t.Fatalf("ver = %+v, want refused containing %q", ver, tc.wantDetail)
			}
		})
	}

	t.Run("a binary that is not installed", func(t *testing.T) {
		orig := resolveOMPExecutable
		resolveOMPExecutable = func(string) (string, error) { return "", errors.New("not found") }
		t.Cleanup(func() { resolveOMPExecutable = orig })
		ver := VerifyOMPLoad(context.Background(), OMPLoadOptions{
			Binary: OMPBinaryDefault, SessionID: ompFixtureRef.ID, Cwd: cwd,
			Directory: directory, FileName: filepath.Base(installed),
			Data: data, Installed: installed, Timeout: time.Minute,
		})
		if ver.State == VerificationStateVerified || !strings.Contains(ver.Detail, "PATH") {
			t.Fatalf("missing binary ver = %+v", ver)
		}
	})
}

func TestOMPResumeInvocationAndEnvironment(t *testing.T) {
	if got, want := ompResumeArguments("01a1c338-9e4f-7c21-8f3d-2b6a05e1d7a4", "do the thing"),
		[]string{"-p", "--resume", "01a1c338-9e4f-7c21-8f3d-2b6a05e1d7a4", "--", "do the thing"}; !slices.Equal(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
	env := ompResumeEnvironment("/scratch/home", "-home-user-Code-project-")
	if env[ompHomeEnv] != "/scratch/home" || env[ompSessionDirEnv] != filepath.Join("/scratch/home", ompSessionsSubdir, "-home-user-Code-project-") {
		t.Errorf("env = %v", env)
	}
}

func TestVerifyOMPResumeRequiresAnAnswerAndGrowth(t *testing.T) {
	_, cwd, _, installed := installedOMPSession(t)
	resume := func(t *testing.T, turn *fakeOMPTurn, prompt string) ResumeVerification {
		t.Helper()
		withFakeOMPHarness(t, nil, turn)
		return VerifyOMPResume(context.Background(), OMPResumeOptions{
			Home: filepath.Dir(installed), Binary: OMPBinaryDefault,
			SessionID: ompFixtureRef.ID, ProjectDir: filepath.Base(filepath.Dir(installed)),
			Cwd: cwd, SessionPath: installed, Prompt: prompt, Timeout: time.Minute,
		})
	}
	t.Run("the harness answers and appends", func(t *testing.T) {
		turn := &fakeOMPTurn{growPath: installed, answer: "PROBE-REPLY-OK"}
		ver := resume(t, turn, "Reply with exactly: PROBE-REPLY-OK")
		if ver.State != VerificationStateVerified || len(turn.calls) != 1 || !strings.Contains(ver.Command, "--resume") {
			t.Fatalf("ver=%+v calls=%d", ver, len(turn.calls))
		}
		call := turn.calls[0]
		wantSD := filepath.Join(call.home, ompSessionsSubdir, filepath.Base(filepath.Dir(installed)))
		if !slices.Equal(call.arguments, ompResumeArguments(ompFixtureRef.ID, "Reply with exactly: PROBE-REPLY-OK")) ||
			call.cwd != cwd || call.home != filepath.Dir(installed) || call.sessionDir != wantSD {
			t.Errorf("call = %+v", call)
		}
	})
	for _, tc := range []struct {
		name, prompt, wantDetail string
		turn                     *fakeOMPTurn
		expectZeroCalls          bool
	}{
		{"no prompt", "   ", "", &fakeOMPTurn{growPath: installed, answer: "x"}, true},
		{"the harness fails", "a prompt", "No API key found", &fakeOMPTurn{diagnostics: "Error: No API key found", runErr: errors.New("exit status 1")}, false},
		{"an answer with no growth", "a prompt", "did not", &fakeOMPTurn{answer: "PROBE-REPLY-OK"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ver := resume(t, tc.turn, tc.prompt)
			if ver.State == VerificationStateVerified || (tc.expectZeroCalls && len(tc.turn.calls) != 0) ||
				(tc.wantDetail != "" && !strings.Contains(ver.Detail, tc.wantDetail)) {
				t.Fatalf("ver = %+v", ver)
			}
		})
	}
	t.Run("a binary that is not installed", func(t *testing.T) {
		orig := resolveOMPExecutable
		resolveOMPExecutable = func(string) (string, error) { return "", errors.New("not found") }
		t.Cleanup(func() { resolveOMPExecutable = orig })
		ver := VerifyOMPResume(context.Background(), OMPResumeOptions{
			Home: filepath.Dir(installed), Binary: OMPBinaryDefault,
			SessionID: ompFixtureRef.ID, ProjectDir: filepath.Base(filepath.Dir(installed)),
			Cwd: cwd, SessionPath: installed, Prompt: "a prompt", Timeout: time.Minute,
		})
		if ver.State == VerificationStateVerified {
			t.Fatalf("missing binary ver = %+v", ver)
		}
	})
}

func TestProbeOMPModelAsksTheHarnessItself(t *testing.T) {
	t.Setenv("LITELLM_BASE_URL", "http://127.0.0.1:4141/v1")
	t.Setenv("LITELLM_API_KEY", "sk-the-callers-own-gateway-key")
	probeFake := &fakeOMPProbe{responses: ompProbeAnswers(t, true)}
	withFakeOMPModelProbe(t, probeFake)
	probe := ProbeOMPModel(context.Background(), "/scratch/home", OMPBinaryDefault, time.Minute, nil)
	if !probe.Found || probe.Provider != "example-proxy" || probe.Model != "example-model-2" || len(probeFake.calls) != 1 {
		t.Fatalf("probe=%+v calls=%d", probe, len(probeFake.calls))
	}
	call := probeFake.calls[0]
	env := strings.Join(call.environment, "\n")
	if !slices.Contains(call.arguments, "--no-session") || !strings.Contains(call.stdin, `"get_state"`) ||
		!strings.Contains(env, "LITELLM_BASE_URL=http://127.0.0.1:4141/v1") ||
		!strings.Contains(env, "LITELLM_API_KEY=sk-the-callers-own-gateway-key") ||
		!strings.Contains(env, ompHomeEnv+"=/scratch/home") {
		t.Errorf("probe call = %+v", call)
	}
	t.Run("a harness that answers no model", func(t *testing.T) {
		withFakeOMPModelProbe(t, &fakeOMPProbe{responses: ompProbeAnswers(t, false)})
		if p := ProbeOMPModel(context.Background(), "/scratch/home", OMPBinaryDefault, time.Minute, nil); p.Found || !strings.Contains(p.Detail, "model") {
			t.Fatalf("probe = %+v", p)
		}
	})
	t.Run("a harness that cannot start", func(t *testing.T) {
		withFakeOMPModelProbe(t, &fakeOMPProbe{err: errors.New("Error: No default model selected.")})
		if p := ProbeOMPModel(context.Background(), "/scratch/home", OMPBinaryDefault, time.Minute, nil); p.Found || !strings.Contains(p.Detail, "No default model selected") {
			t.Fatalf("probe = %+v", p)
		}
	})
}
