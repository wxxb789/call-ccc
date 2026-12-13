package ccc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVerifyPiLoadResolvesTheInstalledSessionAndItsControl(t *testing.T) {
	home, cwd, data, installed := installedPiSession(t)
	before := hashFile(t, installed)
	rpc := &fakePiRPC{installed: piFixtureRef.ID, roles: []string{"user", "assistant", "toolResult", "assistant", "assistant"}}
	probe := withFakePiHarness(t, rpc, nil)

	verification := VerifyPiLoad(context.Background(), PiLoadOptions{
		Binary: PiBinaryDefault, SessionID: piFixtureRef.ID, Cwd: cwd,
		Directory: PiProjectDir(cwd), FileName: filepath.Base(installed),
		Data: data, Installed: installed, Timeout: time.Minute,
	})
	if verification.State != VerificationStateVerified {
		t.Fatalf("load = %+v, want verified", verification)
	}
	if len(rpc.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(rpc.calls))
	}
	for i, call := range rpc.calls {
		if call.home == home || call.cwd != cwd ||
			call.sessionDir != filepath.Join(call.home, piSessionsSubdir, PiProjectDir(cwd)) ||
			call.executable != probe.resolvedExecutable {
			t.Errorf("arm %d call = %+v", i, call)
		}
	}
	if !strings.Contains(verification.Detail, "No session found matching") || strings.Contains(verification.Detail, installed) {
		t.Errorf("detail = %q", verification.Detail)
	}
	if hashFile(t, installed) != before {
		t.Error("load check mutated installed session")
	}
}

func TestVerifyPiLoadRefusesEveryBadAnswer(t *testing.T) {
	_, cwd, data, installed := installedPiSession(t)
	roles := piModelVisibleRoles(data)
	for _, tc := range []struct {
		name  string
		setup func(*fakePiRPC)
		want  []string
	}{
		{"a different session id answered", func(r *fakePiRPC) { r.answerSessionID = "99999999-9999-4999-8999-999999999999" }, []string{"answered about session"}},
		{"a disagreeing count", func(r *fakePiRPC) { r.messageCount = len(roles) + 1 }, []string{"while the session file holds"}},
		{"a control arm that answers successfully", func(r *fakePiRPC) { r.controlSucceeds = true }, []string{"control arm"}},
		{"a control arm error that is not a missed lookup", func(r *fakePiRPC) { r.controlErrorText = "the harness fell over for a reason of its own" }, []string{"did not report the unknown session as missing"}},
		{"a control arm that wrote a session of its own", func(r *fakePiRPC) { r.plantControl = true }, []string{"wrote a session file", "--planted-project--"}},
		{"a sessions tree the check cannot read", func(r *fakePiRPC) { r.removeSessionsRoot = true }, []string{"could not read"}},
		{"the installed file changed underneath the check", func(r *fakePiRPC) { r.mutateInstalledPath = installed }, []string{"unchanged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &fakePiRPC{installed: piFixtureRef.ID, roles: roles}
			tc.setup(rpc)
			withFakePiHarness(t, rpc, nil)
			ver := VerifyPiLoad(context.Background(), PiLoadOptions{
				Binary: PiBinaryDefault, SessionID: piFixtureRef.ID, Cwd: cwd,
				Directory: PiProjectDir(cwd), FileName: filepath.Base(installed),
				Data: data, Installed: installed, Timeout: time.Minute,
			})
			if ver.State == VerificationStateVerified {
				t.Fatalf("unexpected verified: %+v", ver)
			}
			for _, want := range tc.want {
				if !strings.Contains(ver.Detail, want) {
					t.Errorf("detail %q missing %q", ver.Detail, want)
				}
			}
		})
	}
}

func TestVerifyPiLoadRunsFromTheRecordedDirectorySpelling(t *testing.T) {
	cwd := filepath.Join(t.TempDir(), "project ")
	if err := os.Mkdir(cwd, 0o755); err != nil {
		t.Skipf("cannot create trailing-space dir: %v", err)
	}
	data, err := os.ReadFile(fixturePath(t, filepath.Join("pi", piFixtureRef.ID+".jsonl")))
	if err != nil {
		t.Fatalf("read Pi fixture: %v", err)
	}
	installed, _, err := InstallPiSession(PiSession{
		SessionID: piFixtureRef.ID, Directory: PiProjectDir(cwd),
		FileName: "2026-05-04T09-15-00-000Z_" + piFixtureRef.ID + ".jsonl", Cwd: cwd, Data: data,
	}, t.TempDir())
	if err != nil {
		t.Fatalf("InstallPiSession: %v", err)
	}
	rpc := &fakePiRPC{installed: piFixtureRef.ID, roles: piModelVisibleRoles(data)}
	withFakePiHarness(t, rpc, nil)
	ver := VerifyPiLoad(context.Background(), PiLoadOptions{
		Binary: PiBinaryDefault, SessionID: piFixtureRef.ID, Cwd: cwd,
		Directory: PiProjectDir(cwd), FileName: filepath.Base(installed),
		Data: data, Installed: installed, Timeout: time.Minute,
	})
	if ver.State != VerificationStateVerified {
		t.Fatalf("load = %+v", ver)
	}
	for i, call := range rpc.calls {
		if call.cwd != cwd {
			t.Errorf("arm %d cwd = %q, want %q", i, call.cwd, cwd)
		}
	}
}

func TestVerifyPiResumeReportsTheTurnAndTheGrowth(t *testing.T) {
	home, cwd, _, installed := installedPiSession(t)
	turn := &fakePiTurn{growPath: installed, answer: "It is set in internal/retry/config.go."}
	probe := withFakePiHarness(t, nil, turn)

	ver := VerifyPiResume(context.Background(), PiResumeOptions{
		Home: home, Binary: PiBinaryDefault, SessionID: piFixtureRef.ID, Cwd: cwd,
		ProjectDir: PiProjectDir(cwd), SessionPath: installed, Prompt: "Where is the retry cap configured?",
	})
	if ver.State != VerificationStateVerified {
		t.Fatalf("resume = %+v, want verified", ver)
	}
	wantGrowth := fmt.Sprintf("the session file went from %d to %d bytes", ver.SessionBytesBefore, ver.SessionBytesAfter)
	if !strings.Contains(ver.Detail, wantGrowth) || ver.SessionBytesAfter <= ver.SessionBytesBefore ||
		!strings.Contains(ver.Command, piSessionDirEnv+"=") {
		t.Errorf("resume = %+v", ver)
	}
	if len(turn.calls) != 1 || turn.calls[0].executable != probe.resolvedExecutable ||
		turn.calls[0].cwd != cwd || !slices.Contains(turn.calls[0].arguments, "-p") ||
		!strings.Contains(strings.Join(turn.calls[0].arguments, " "), "Where is the retry cap configured?") ||
		turn.calls[0].sessionDir != piSessionTree(home, PiProjectDir(cwd)) {
		t.Errorf("turn calls = %+v", turn.calls)
	}

	withFakePiHarness(t, nil, &fakePiTurn{diagnostics: "Not logged in · Please run /login", runErr: errors.New("exit status 1")})
	ver = VerifyPiResume(context.Background(), PiResumeOptions{
		Home: home, Binary: PiBinaryDefault, SessionID: piFixtureRef.ID, Cwd: cwd,
		ProjectDir: PiProjectDir(cwd), SessionPath: installed, Prompt: "Where is the retry cap configured?",
	})
	if ver.State == VerificationStateVerified || !strings.Contains(ver.Detail, "Not logged in") {
		t.Fatalf("failing resume = %+v", ver)
	}
}

func TestVerifyPiResumeRefusesWithoutABinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ver := VerifyPiResume(context.Background(), PiResumeOptions{
		Home: t.TempDir(), Binary: PiBinaryDefault, SessionID: piFixtureRef.ID,
		Cwd: t.TempDir(), SessionPath: filepath.Join(t.TempDir(), "session.jsonl"), Prompt: "how many attempts?",
	})
	if ver.State == VerificationStateVerified || !strings.Contains(ver.Detail, "PATH") {
		t.Fatalf("missing binary resume = %+v", ver)
	}
}

func TestVerifyPiLoadReadsEveryEntryOfAConvertedFile(t *testing.T) {
	const sessionID = "01a1c338-0000-4000-8000-0000000000ac"
	cwd := t.TempDir()
	large := `{"type":"message","id":"bbbb2222","parentId":"aaaa1111","timestamp":"2026-05-04T09:15:02.000Z","message":{"role":"user","content":"` + strings.Repeat("x", 9<<20) + `"}}`
	data := []byte(strings.Join([]string{
		`{"type":"session","version":3,"id":"` + sessionID + `","timestamp":"2026-05-04T09:15:00.000Z","cwd":"` + cwd + `"}`,
		`{"type":"message","id":"aaaa1111","parentId":null,"timestamp":"2026-05-04T09:15:01.000Z","message":{"role":"user","content":"Where is the retry cap configured?"}}`,
		large,
		`{"type":"message","id":"cccc3333","parentId":"aaaa1111","timestamp":"2026-05-04T09:15:04.000Z","message":{"role":"assistant","content":[{"type":"text","text":"It is set in internal/retry/config.go."}]}}`,
	}, "\n") + "\n")
	if got := piModelVisibleRoles(data); !slices.Equal(got, []string{"user", "assistant"}) || piExpectedMessageCount(data) != 2 {
		t.Fatalf("roles=%v count=%d", got, piExpectedMessageCount(data))
	}
	path, _, err := InstallPiSession(PiSession{
		SessionID: sessionID, Directory: PiProjectDir(cwd),
		FileName: "2026-05-04T09-15-00-000Z_" + sessionID + ".jsonl", Cwd: cwd, Data: data,
	}, t.TempDir())
	if err != nil {
		t.Fatalf("InstallPiSession: %v", err)
	}
	withFakePiHarness(t, &fakePiRPC{installed: sessionID, roles: []string{"user", "assistant"}}, nil)
	ver := VerifyPiLoad(context.Background(), PiLoadOptions{
		Binary: PiBinaryDefault, SessionID: sessionID, Cwd: cwd,
		Directory: PiProjectDir(cwd), FileName: filepath.Base(path),
		Data: data, Installed: path, Timeout: time.Minute,
	})
	if ver.State != VerificationStateVerified {
		t.Fatalf("load = %+v", ver)
	}
}
