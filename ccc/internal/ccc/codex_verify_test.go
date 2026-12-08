package ccc

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// closedStdin records whether the client closed the app server's input.
type closedStdin struct{ closed bool }

func (s *closedStdin) Write(payload []byte) (int, error) { return len(payload), nil }
func (s *closedStdin) Close() error                      { s.closed = true; return nil }

// TestCodexAppServerCloseIsBoundedWhenTheHarnessLeavesItsPipesOpen pins the teardown: the killed server's
// own helpers can keep the pipes this client started it with, so Close is bounded rather than waiting for
// them. An unbounded wait would hang a run whose every answer had already been read.
func TestCodexAppServerCloseIsBoundedWhenTheHarnessLeavesItsPipesOpen(t *testing.T) {
	previous := codexAppServerExitGrace
	codexAppServerExitGrace = 20 * time.Millisecond
	t.Cleanup(func() { codexAppServerExitGrace = previous })

	stdin := &closedStdin{}
	// A server that never reports its exit: the shape a helper holding the pipes leaves behind.
	server := &codexAppServer{command: &exec.Cmd{}, stdin: stdin, done: make(chan struct{})}
	closed := make(chan struct{})
	go func() {
		server.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close did not return within a second of the grace: the teardown is unbounded")
	}
	if !stdin.closed {
		t.Error("Close did not close the app server's input")
	}
}

// stubCodexProbes answers the route's two harness seams: what the route asks with is the rule under test,
// not which build of the harness a host happens to have installed.
func stubCodexProbes(
	t *testing.T,
	binary func(context.Context, string) harnessProbe,
	config func(context.Context, string, string, string, time.Duration, io.Writer) CodexConfigProbe,
) {
	t.Helper()
	previousBinary, previousConfig := probeCodexBinary, probeCodexConfig
	probeCodexBinary, probeCodexConfig = binary, config
	t.Cleanup(func() { probeCodexBinary, probeCodexConfig = previousBinary, previousConfig })
}

// TestCodexFactsAskTheConfigProbeFromTheDirectoryTheRolloutRecords pins the configuration probe's
// directory: Codex's loader checks a session's provider against the project layer its recorded directory
// sees, so the probe is asked from the directory the rollout will record -- the source's own when the read
// recorded one, else the directory the conversion runs from. Probing with none would ask about a different
// project layer than the installed session is opened in.
func TestCodexFactsAskTheConfigProbeFromTheDirectoryTheRolloutRecords(t *testing.T) {
	var asked []string
	stubCodexProbes(t, probeCodexBinary, func(
		_ context.Context, _, _, cwd string, _ time.Duration, _ io.Writer,
	) CodexConfigProbe {
		asked = append(asked, cwd)
		return CodexConfigProbe{Found: true, Provider: "custom", Model: "gpt-5.2-codex",
			Source: "target-thread-defaults"}
	})
	found := harnessProbe{Binary: "codex", Found: true, Version: "0.174.0"}

	facts := codexFacts(context.Background(), targetFactsInput{Probe: found, FallbackCwd: "/work/caller"})
	if len(asked) != 1 || asked[0] != "/work/caller" {
		t.Errorf("the probe was asked with %q, want the caller's directory %q", asked, "/work/caller")
	}
	if facts.ModelProvider != "custom" || facts.Model != "gpt-5.2-codex" {
		t.Errorf("facts = %+v, want the harness's own answer", facts)
	}

	codexFacts(context.Background(), targetFactsInput{
		Probe: found, SourceCwd: "/work/source", FallbackCwd: "/work/caller",
	})
	if len(asked) != 2 || asked[1] != "/work/source" {
		t.Errorf("the probe was asked with %q, want the source's own directory %q", asked, "/work/source")
	}
}

// TestContinueAsksTheCodexConfigProbeFromTheDirectoryTheSessionRecords pins the wiring: a source that
// records no working directory (the editor's chat session) is converted with the caller's, and Codex is
// asked for its configuration from that same directory rather than from none at all; a source that
// recorded one is probed from its own directory, not from the caller's.
func TestContinueAsksTheCodexConfigProbeFromTheDirectoryTheSessionRecords(t *testing.T) {
	var asked []string
	stubCodexProbes(t, func(context.Context, string) harnessProbe {
		return harnessProbe{Binary: missingTargetBinary, Found: true, Version: "0.174.0"}
	}, func(
		_ context.Context, _, _, cwd string, _ time.Duration, _ io.Writer,
	) CodexConfigProbe {
		asked = append(asked, cwd)
		return CodexConfigProbe{Found: true, Provider: "custom", Model: "gpt-5.2-codex",
			Source: "target-thread-defaults"}
	})
	working := t.TempDir()

	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          vscodeCopilotSourceRef,
		Target:       TargetCodex,
		Config:       vscodeCopilotSourceConfig(t, ""),
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
		WorkingDir:   working,
	})
	if err != nil {
		t.Fatalf("continuing %s into codex: %v", vscodeCopilotSourceRef.ID, err)
	}
	if len(asked) != 1 || asked[0] != working {
		t.Errorf("the configuration probe was asked with %q, want the caller's directory %q", asked,
			working)
	}
	if result.TargetSession.Cwd != working {
		t.Errorf("target cwd = %q, want the caller's directory %q the probe was asked from",
			result.TargetSession.Cwd, working)
	}

	source := readFixtureConversation(t, claudeFixtureRef)
	other := t.TempDir()
	result, err = Continue(context.Background(), ContinueOptions{
		Ref:          claudeFixtureRef,
		Target:       TargetCodex,
		Config:       fixtureConfig(t),
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
		WorkingDir:   other,
	})
	if err != nil {
		t.Fatalf("continuing %s into codex: %v", claudeFixtureRef.ID, err)
	}
	if len(asked) != 2 || asked[1] != source.Source.Cwd {
		t.Errorf("the configuration probe was asked with %q, want the source's own directory %q "+
			"rather than the caller's %q", asked, source.Source.Cwd, other)
	}
	if result.TargetSession.Cwd != source.Source.Cwd {
		t.Errorf("target cwd = %q, want the source's own directory %q", result.TargetSession.Cwd,
			source.Source.Cwd)
	}
}

// TestRunCodexTurnResolvesARelativeExecutableBeforeChangingDirectory pins the resume turn's one
// directory-sensitive path. A relative Cmd.Path is evaluated by the operating system relative to the
// directory the child runs in, and this turn runs in the source session's working directory -- so the
// caller's own spelling ("./tools/codex", the form the probe found and every earlier verification stage
// used) would be looked for under that directory instead: a different executable, or none.
//
// The stub is this test binary under a relative spelling, run with a filter that matches no test: it
// exits 0 immediately, which is what separates "the operating system launched the harness" from "it
// could not be found".
func TestRunCodexTurnResolvesARelativeExecutableBeforeChangingDirectory(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolving the test binary: %v", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		t.Fatalf("resolving the test binary absolutely: %v", err)
	}
	// The relative spelling is relative to the process's own directory, which is where a caller who
	// typed "./tools/codex" stood.
	t.Chdir(filepath.Dir(executable))
	relative := "." + string(filepath.Separator) + filepath.Base(executable)

	_, diagnostics, _, err := runCodexTurn(context.Background(), relative, CodexResumeOptions{
		WorkingDir: t.TempDir(),
		Home:       t.TempDir(),
	}, 2*time.Minute, []string{"-test.run=^$"})
	if err != nil {
		t.Fatalf("the turn did not run the harness the caller's relative path names (%v); diagnostics: %q",
			err, summariseText(diagnostics, 200))
	}
}

// TestBoundedBufferKeepsTheFirstBytes pins what the app server's diagnostic buffer is for: the first
// bytes written are kept, everything past the bound is dropped, and a write is still answered with the
// length it was given -- which is the io.Writer contract os/exec's copier relies on, since a short
// answer there is reported as a copy error instead of as the diagnostics themselves.
func TestBoundedBufferKeepsTheFirstBytes(t *testing.T) {
	buffer := newBoundedBuffer(4)
	if written, err := buffer.Write([]byte("abcd")); written != 4 || err != nil {
		t.Fatalf("Write = %d, %v; want 4, <nil>", written, err)
	}
	if written, err := buffer.Write([]byte("efgh")); written != 4 || err != nil {
		t.Fatalf("a write past the bound answered %d, %v; want 4, <nil>", written, err)
	}
	if got := buffer.String(); got != "abcd" {
		t.Errorf("snapshot = %q, want the first 4 bytes", got)
	}
	cut := newBoundedBuffer(4)
	if written, err := cut.Write([]byte("abcdef")); written != 6 || err != nil {
		t.Fatalf("a write crossing the bound answered %d, %v; want 6, <nil>", written, err)
	}
	if got := cut.String(); got != "abcd" {
		t.Errorf("a write crossing the bound left %q, want the first 4 bytes", got)
	}
}

// TestBoundedBufferIsSafeForConcurrentWritesAndSnapshots pins the synchronization the failure path
// depends on.
//
// os/exec copies the app server's stderr into this buffer on a goroutine of its own, and a verification
// that fails reads the excerpt (stderrExcerpt) while that copy is still running: the process is only
// stopped by the deferred Close, after the failure detail has been built. Unsynchronized, that snapshot
// is a data race on the buffer's own state, and the diagnostics a caller reads come from a torn read
// rather than from a snapshot.
//
// The case is written to be run under -race (`go test -race ./internal/ccc/`), which is where that race
// is diagnosed; without the detector it holds the invariant a reader asserts -- every snapshot is
// bounded by the buffer's limit and holds only bytes some writer wrote -- and a corrupted read would
// fail here (a panic, or a snapshot outside those bounds) rather than pass silently.
func TestBoundedBufferIsSafeForConcurrentWritesAndSnapshots(t *testing.T) {
	const (
		bound    = 64
		writers  = 4
		rounds   = 500
		reads    = 200
		alphabet = "abcd"
	)
	buffer := newBoundedBuffer(bound)
	var group sync.WaitGroup
	for index := range writers {
		group.Add(1)
		go func() {
			defer group.Done()
			chunk := []byte{alphabet[index]}
			for range rounds {
				buffer.Write(chunk)
			}
		}()
	}
	// The snapshots are taken while the writers run: this is exactly the read a failure report makes
	// before the app server has been stopped.
	for range reads {
		snapshot := buffer.String()
		if len(snapshot) > bound {
			t.Fatalf("a snapshot of %d byte(s) exceeds the bound of %d", len(snapshot), bound)
		}
		if strings.Trim(snapshot, alphabet) != "" {
			t.Fatalf("a snapshot holds a byte no writer wrote: %q", snapshot)
		}
	}
	group.Wait()
	if snapshot := buffer.String(); len(snapshot) != bound {
		t.Errorf("after %d write(s) the buffer holds %d byte(s), want the bound (%d)",
			writers*rounds, len(snapshot), bound)
	}
}

// turnFloodEnv tells the child half below that it is the stub harness for the case next to it.
const turnFloodEnv = "CCC_TEST_TURN_FLOOD"

// TestCodexTurnStubFloodsItsOutput is the child half of TestCodexTurnBoundsTheOutputItRetains: with the
// environment set it writes more than either bound to both pipes and exits 0 -- the shape a harness whose
// diagnostics are a runaway log (or whose answer is enormous) has.
func TestCodexTurnStubFloodsItsOutput(t *testing.T) {
	if os.Getenv(turnFloodEnv) == "" {
		t.Skip("this is the child half of TestCodexTurnBoundsTheOutputItRetains")
	}
	flood := strings.Repeat("x", harnessOutputMax+harnessDiagnosticsMax+1)
	os.Stdout.WriteString(flood)
	os.Stderr.WriteString(flood)
}

// TestCodexTurnBoundsTheOutputItRetains pins what one resume turn may add to this process's memory: the
// subprocess is bounded by its own deadline *and* by what the caller keeps of its two pipes. A harness
// that floods them was retained in full before this bound existed (one bytes.Buffer per pipe, grown by
// os/exec's copiers), so a turn's answer and its runaway diagnostics were this process's memory for the
// length of the turn; now the opening bytes are kept, the excerpt is what a report quotes, and the
// caller is told the answer was cut (which a report of it must not present as the whole answer).
//
// The stub is this test binary run with the filter above and the environment the child half reads, so the
// pipes really are a subprocess's.
func TestCodexTurnBoundsTheOutputItRetains(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("resolving the test binary: %v", err)
	}
	t.Setenv(turnFloodEnv, "1")
	answer, diagnostics, truncated, err := runCodexTurn(context.Background(), executable, CodexResumeOptions{
		Home: t.TempDir(),
	}, 2*time.Minute, []string{"-test.run=^TestCodexTurnStubFloodsItsOutput$"})
	if err != nil {
		t.Fatalf("running the flooding stub: %v", err)
	}
	if len(answer) != harnessOutputMax {
		t.Errorf("the turn's answer holds %d byte(s) of a flood, want the bound (%d)",
			len(answer), harnessOutputMax)
	}
	if len(diagnostics) != harnessDiagnosticsMax {
		t.Errorf("the turn's diagnostics hold %d byte(s) of a flood, want the bound (%d)",
			len(diagnostics), harnessDiagnosticsMax)
	}
	if !truncated {
		t.Error("the answer filled the bound and the caller was not told it is an excerpt")
	}
}
