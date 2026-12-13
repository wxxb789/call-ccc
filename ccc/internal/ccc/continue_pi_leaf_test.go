package ccc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.kenn.io/agentsview/internal/parser"
)

func TestContinueRefusesABranchSwitchTheReadDoesNotReach(t *testing.T) {
	path := fixturePath(t, filepath.Join("pi", piBranchSwitchFixtureRef.ID+".jsonl"))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var last struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("decoding last entry: %v", err)
	}
	for _, target := range []string{TargetPi, TargetClaude, TargetCodex} {
		t.Run(target, func(t *testing.T) {
			_, err := Continue(context.Background(), ContinueOptions{
				Ref: piBranchSwitchFixtureRef, Target: target, Config: fixtureConfig(t),
				TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
			})
			if !errors.Is(err, ErrUnrepresentableLeaf) {
				t.Fatalf("target=%s err=%v, want ErrUnrepresentableLeaf", target, err)
			}
			for _, want := range []string{path, last.Type, last.ID} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q missing %q", err, want)
				}
			}
		})
	}
}

func TestContinueKeepsARecordOutsideTheContextOutOfTheLeafRefusal(t *testing.T) {
	cfg, ref, path := piSourceCopy(t, piFixtureRef.ID,
		`{"type":"session_info","id":"f1e2d3c4","parentId":"1d4e7a90","timestamp":"2026-05-04T09:17:00.000Z","name":"retry cap notes"}`)
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetPi, Config: cfg, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err != nil || result.Conversion.State != ConversionStateConverted ||
		result.Source == nil || result.Source.Boundary == nil || result.Source.Boundary.Path != path {
		t.Fatalf("err=%v state=%q source=%+v", err, result.Conversion.State, result.Source)
	}
	for _, loss := range result.Conversion.Losses {
		if loss.Category == "source_system_records" {
			t.Errorf("unexpected source_system_records: %+v", loss)
		}
	}
	if strings.Contains(strings.Join(result.Warnings, "\n"), "not established") {
		t.Errorf("unexpected not-established warning: %v", result.Warnings)
	}
	source, _ := os.ReadFile(path)
	installed, _ := os.ReadFile(result.TargetSession.Path)
	if !slices.Equal(transcriptWalkTexts(t, installed), transcriptWalkTexts(t, source)) {
		t.Errorf("walks disagree")
	}
}

func TestContinueRefusesADroppedContextRecordOnTheLeafsPath(t *testing.T) {
	cfg, ref, _ := piSourceCopy(t, piBranchSwitchFixtureRef.ID,
		`{"type":"branch_summary","id":"f1e2d3c4","parentId":"df607182","timestamp":"2026-05-07T08:34:00.000Z","fromId":"e0718293","summary":"The user compared the archive lock with the retry backoff."}`)
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil || conv.Messages[len(conv.Messages)-1].SourceUUID != "df607182" {
		t.Fatalf("premise failed: err=%v last=%q", err, conv.Messages[len(conv.Messages)-1].SourceUUID)
	}
	_, err = Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetPi, Config: cfg, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if !errors.Is(err, ErrUnrepresentableLeaf) || !strings.Contains(err.Error(), "branch_summary") {
		t.Fatalf("err = %v, want ErrUnrepresentableLeaf naming branch_summary", err)
	}
}

func TestContinueCarriesASessionPiItselfHasExtended(t *testing.T) {
	const (
		systemRecord = `{"type":"message","id":"11aa22bb","parentId":"1d4e7a90","timestamp":"2026-05-04T09:17:00.000Z","message":{"role":"system","content":"","sections":{"preamble":"You are an expert coding assistant.","cwd":"/home/user/code/example-api"},"toolsAdded":[{"name":"read","description":"Read a file","parameters":{}}],"timestamp":1777886220000}}`
		userTurn     = `{"type":"message","id":"22bb33cc","parentId":"11aa22bb","timestamp":"2026-05-04T09:17:01.000Z","message":{"role":"user","content":"And the retry budget?","timestamp":1777886221000}}`
		answerTurn   = `{"type":"message","id":"33cc44dd","parentId":"22bb33cc","timestamp":"2026-05-04T09:17:04.000Z","message":{"role":"assistant","content":[{"type":"text","text":"The cap is configured in internal/retry/config.go."}],"model":"claude-sonnet-4-5","usage":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"reasoning":0,"totalTokens":0,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0,"totalFromProvider":false}},"stopReason":"stop","timestamp":1777886224000}}`
	)
	cfg, ref, path := piSourceCopy(t, piFixtureRef.ID, systemRecord, userTurn, answerTurn)
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil || len(conv.Messages) != 7 || conv.Messages[len(conv.Messages)-1].SourceUUID != "33cc44dd" {
		t.Fatalf("read err=%v len=%d", err, len(conv.Messages))
	}
	for _, m := range conv.Messages {
		if m.SourceUUID == "11aa22bb" {
			t.Fatalf("parser carried system entry: %+v", m)
		}
	}
	if omitted, err := piSourceLeafRefusal(conv, path); err != nil || omitted != 1 {
		t.Fatalf("leaf check: omitted=%d err=%v, want 1/nil", omitted, err)
	}
	source, _ := os.ReadFile(path)
	sourceWalk := transcriptWalkTexts(t, source)
	for _, target := range []string{TargetPi, TargetClaude, TargetCodex} {
		t.Run(target, func(t *testing.T) {
			result, err := Continue(context.Background(), ContinueOptions{
				Ref: ref, Target: target, Config: cfg, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
			})
			if err != nil || result.Conversion.State != ConversionStateConverted {
				t.Fatalf("target=%s err=%v state=%q", target, err, result.Conversion.State)
			}
			loss := lossCount(t, result.Conversion.Losses, "source_system_records")
			if loss.Disposition != DispositionOmitted || loss.Count != 1 || !strings.Contains(loss.Detail, "prompt and tool loadout") {
				t.Errorf("source_system_records = %+v", loss)
			}
			if result.Conversion.Carried.Messages != 6 || result.Conversion.Carried.ToolResults != 1 {
				t.Errorf("carried = %+v, want 6 msgs and 1 result", result.Conversion.Carried)
			}
			installed, _ := os.ReadFile(result.TargetSession.Path)
			if strings.Contains(string(installed), "expert coding assistant") ||
				!strings.Contains(string(installed), "And the retry budget?") {
				t.Errorf("installed content wrong for %s", target)
			}
			if target == TargetPi {
				if !slices.Equal(transcriptWalkTexts(t, installed), sourceWalk) || strings.Contains(string(installed), `"role":"system"`) {
					t.Errorf("pi walk or system role wrong")
				}
			}
		})
	}
}

func TestContinueRefusesAMessageRoleItCannotAccountFor(t *testing.T) {
	cfg, ref, path := piSourceCopy(t, piFixtureRef.ID,
		`{"type":"message","id":"55ee66ff","parentId":"1d4e7a90","timestamp":"2026-05-04T09:17:00.000Z","message":{"role":"developer","content":"an instruction record this build does not know"}}`)
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	omitted, err := piSourceLeafRefusal(conv, path)
	if !errors.Is(err, ErrUnrepresentableLeaf) || omitted != 0 {
		t.Fatalf("omitted=%d err=%v, want 0/ErrUnrepresentableLeaf", omitted, err)
	}
	for _, want := range []string{"55ee66ff", "developer", "cannot say the harness's own conversation context leaves out"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q missing %q", err, want)
		}
	}
	if _, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetClaude, Config: cfg, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	}); !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("Continue err = %v, want ErrUnrepresentableLeaf", err)
	}
}

func TestContinueRefusesALeafPathThatReachesAnotherBranch(t *testing.T) {
	cfg, ref, path := piSourceCopy(t, piBranchSwitchFixtureRef.ID,
		`{"type":"session_info","id":"f1e2d3c4","parentId":"bd4e5f60","timestamp":"2026-05-07T08:33:00.000Z","name":"archive lock notes"}`)
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lastRead := conv.Messages[len(conv.Messages)-1].SourceUUID
	_, err = piSourceLeafRefusal(conv, path)
	if !errors.Is(err, ErrUnrepresentableLeaf) {
		t.Fatalf("err = %v, want ErrUnrepresentableLeaf", err)
	}
	for _, want := range []string{"bd4e5f60", lastRead, "branch the source's conversation left"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q missing %q", err, want)
		}
	}
}

func TestContinueRefusesALeafPathWithNoRecordTheReadHolds(t *testing.T) {
	cfg, ref, path := piSourceCopy(t, piFixtureRef.ID,
		`{"type":"usage","id":"aabbccdd","parentId":"9e7a5bd5","timestamp":"2026-05-04T09:18:00.000Z","kind":"cache_warm","usage":{"input":0,"output":0,"cacheRead":1200,"cacheWrite":0,"totalTokens":1200}}`)
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lastRead := conv.Messages[len(conv.Messages)-1].SourceUUID
	_, err = piSourceLeafRefusal(conv, path)
	if !errors.Is(err, ErrUnrepresentableLeaf) ||
		!strings.Contains(err.Error(), "reaches no record this read holds") ||
		!strings.Contains(err.Error(), lastRead) {
		t.Fatalf("err = %v", err)
	}
}

func TestPiSourceLeafRefusalAnswersAnIdentityFreeFileByOrder(t *testing.T) {
	const (
		header = `{"type":"session","version":1,"timestamp":"2026-05-04T09:15:00.000Z","cwd":"/home/user/code/example-api"}`
		prompt = `{"type":"message","timestamp":"2026-05-04T09:15:01.000Z","message":{"role":"user","content":"Where is the retry cap configured?"}}`
		answer = `{"type":"message","timestamp":"2026-05-04T09:15:04.000Z","message":{"role":"assistant","content":[{"type":"text","text":"It is set in internal/retry/config.go."}],"usage":{"input":412,"output":38,"totalTokens":450}}}`
	)
	for _, tc := range []struct {
		name        string
		tail        string
		wantErr     error
		wantSubstr  string
		wantOmitted int
	}{
		{"a record outside the context after the last message", `{"type":"session_info","timestamp":"2026-05-04T09:16:00.000Z","name":"retry cap notes"}`, nil, "", 0},
		{"a record the loader builds context from", `{"type":"branch_summary","timestamp":"2026-05-04T09:16:00.000Z","fromId":"","summary":"another branch"}`, ErrUnrepresentableLeaf, "branch_summary", 0},
		{"the harness's own system record after the last message", `{"type":"message","timestamp":"2026-05-04T09:16:00.000Z","message":{"role":"system","content":"","sections":{"preamble":"You are an expert coding assistant."},"toolsAdded":[{"name":"read","parameters":{}}]}}`, nil, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "v1-session.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join([]string{header, prompt, answer, tc.tail}, "\n")+"\n"), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			cfg := fixtureConfig(t)
			cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentPi: {dir}}
			conv, err := NewSourceReader(cfg).Read(t.Context(), Ref{Provider: "pi", ID: path})
			if err != nil || len(conv.Messages) != 2 || conv.Messages[1].SourceUUID != "" {
				t.Fatalf("v1 read err=%v msgs=%+v", err, conv.Messages)
			}
			omitted, err := piSourceLeafRefusal(conv, path)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) || !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("err=%v, want %v containing %q", err, tc.wantErr, tc.wantSubstr)
				}
				return
			}
			if err != nil || omitted != tc.wantOmitted {
				t.Fatalf("omitted=%d err=%v, want %d/nil", omitted, err, tc.wantOmitted)
			}
		})
	}
}

func TestPiSourceLeafRefusalCountsACycledSystemRecordOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cycled-system-records.jsonl")
	content := strings.Join([]string{
		`{"type":"session","version":3,"id":"01a1c33a-0000-4000-8000-000000000000","timestamp":"2026-05-04T09:15:00.000Z","cwd":"/home/user/code/example-api"}`,
		`{"type":"message","id":"cc33dd44","parentId":"aa11bb22","timestamp":"2026-05-04T09:15:01.000Z","message":{"role":"system","content":"","sections":{"preamble":"You are an expert coding assistant."}}}`,
		`{"type":"message","id":"aa11bb22","parentId":"cc33dd44","timestamp":"2026-05-04T09:15:02.000Z","message":{"role":"system","content":"","sections":{"skills":"<skills>…</skills>"}}}`,
		`{"type":"message","id":"bb22cc33","parentId":"aa11bb22","timestamp":"2026-05-04T09:15:03.000Z","message":{"role":"user","content":"hello"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentPi: {dir}}
	conv, err := NewSourceReader(cfg).Read(t.Context(), Ref{Provider: "pi", ID: path})
	if err != nil || conv.Messages[len(conv.Messages)-1].SourceUUID != "bb22cc33" {
		t.Fatalf("read err=%v", err)
	}
	if omitted, err := piSourceLeafRefusal(conv, path); err != nil || omitted != 2 {
		t.Fatalf("omitted=%d err=%v, want 2/nil", omitted, err)
	}
}

func TestPiSourceLeafCheckStatesTheLeafItCouldNotEstablish(t *testing.T) {
	conv := Conversation{
		Source:   SourceIdentity{Provider: "pi", SourcePath: "/home/user/code/example-api/session.jsonl"},
		Messages: []Message{{Ordinal: 0, Role: string(parser.RoleUser), Content: "hello", SourceUUID: "aa11bb22"}},
	}
	t.Run("a read with no source file open", func(t *testing.T) {
		for _, readFrom := range []string{"archive", "source"} {
			answer, err := piSourceLeafCheck(conv, readFrom, SourceBoundary{State: SourceBoundaryNotTaken, Detail: "no source file was open at all"})
			if err != nil || !strings.Contains(answer.Warning, "was not established") || len(answer.Losses) != 0 {
				t.Errorf("%s: answer=%+v err=%v", readFrom, answer, err)
			}
		}
		for _, tc := range []struct {
			boundary SourceBoundary
			want     string
		}{
			{SourceBoundary{State: SourceBoundaryNotTaken, Detail: "the source read resolved member x inside the container y"}, "inside the container y"},
			{SourceBoundary{}, "no source file of its own was measured"},
			{SourceBoundary{State: SourceBoundaryTaken}, "was not established"},
		} {
			if answer, err := piSourceLeafCheck(conv, "source", tc.boundary); err != nil || !strings.Contains(answer.Warning, tc.want) {
				t.Errorf("boundary=%+v -> %q, %v (want %q)", tc.boundary, answer.Warning, err, tc.want)
			}
		}
	})
	t.Run("a source that is not a Pi-family read", func(t *testing.T) {
		claude := conv
		claude.Source.Provider = "claude"
		if answer, err := piSourceLeafCheck(claude, "source", SourceBoundary{State: SourceBoundaryNotTaken}); answer.Warning != "" || len(answer.Losses) != 0 || err != nil {
			t.Errorf("claude answer=%+v err=%v, want zero", answer, err)
		}
	})
	t.Run("a file that moved while it was read", func(t *testing.T) {
		moved := conv
		moved.Source.FileSize = 8
		answer, err := piSourceLeafCheck(moved, "source", SourceBoundary{State: SourceBoundaryTaken, Path: "/tmp/session.jsonl", Bytes: 16})
		if err != nil {
			t.Fatalf("err=%v", err)
		}
		for _, want := range []string{"16 byte(s)", "recorded 8", "was not established"} {
			if !strings.Contains(answer.Warning, want) {
				t.Errorf("warning %q missing %q", answer.Warning, want)
			}
		}
	})
}

func TestPiScanConversationEntriesStopsAtItsLineBound(t *testing.T) {
	long := `{"type":"message","id":"aa11bb22","parentId":null,"message":{"role":"user","content":"` + strings.Repeat("x", 70<<10) + `"}}`
	content := long + "\n" + `{"type":"usage","id":"cc33dd44","parentId":"aa11bb22"}` + "\n"
	var seen []string
	if err := piScanConversationEntries(strings.NewReader(content), 64<<10, func(e piConversationEntry) { seen = append(seen, e.ID) }); err == nil || len(seen) != 0 {
		t.Fatalf("over-bound scan: err=%v seen=%v", err, seen)
	}
	if err := piScanConversationEntries(strings.NewReader(content), len(content), func(e piConversationEntry) { seen = append(seen, e.ID) }); err != nil || !slices.Equal(seen, []string{"aa11bb22", "cc33dd44"}) {
		t.Fatalf("in-bound scan: err=%v seen=%v", err, seen)
	}
}

func TestPiSourceLeafRefusalEndsAWalkThroughARecordedCycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cycle.jsonl")
	content := strings.Join([]string{
		`{"type":"session","version":3,"id":"01a1c339-0000-4000-8000-000000000000","timestamp":"2026-05-04T09:15:00.000Z","cwd":"/home/user/code/example-api"}`,
		`{"type":"message","id":"aa11bb22","parentId":null,"timestamp":"2026-05-04T09:15:01.000Z","message":{"role":"user","content":"hello"}}`,
		`{"type":"model_change","id":"bb22cc33","parentId":"bb22cc33","timestamp":"2026-05-04T09:15:02.000Z","provider":"p","modelId":"m"}`,
		`{"type":"model_change","id":"cc33dd44","parentId":"dd44ee55","timestamp":"2026-05-04T09:16:00.000Z","provider":"p","modelId":"m"}`,
		`{"type":"model_change","id":"dd44ee55","parentId":"cc33dd44","timestamp":"2026-05-04T09:16:01.000Z","provider":"p","modelId":"m"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs = map[parser.AgentType][]string{parser.AgentPi: {dir}}
	conv, err := NewSourceReader(cfg).Read(t.Context(), Ref{Provider: "pi", ID: path})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	done := make(chan error, 1)
	go func() { _, err := piSourceLeafRefusal(conv, path); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrUnrepresentableLeaf) || !strings.Contains(err.Error(), "reaches no record this read holds") {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("cycle walk timed out")
	}
}

func TestContinueWalksALeafPathLongerThanOneStep(t *testing.T) {
	chain := make([]string, 0, 5)
	parent := "1d4e7a90"
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("f1e2d3%02d", i)
		chain = append(chain, fmt.Sprintf(`{"type":"label","id":%q,"parentId":%q,"timestamp":"2026-05-04T09:17:00.000Z","targetId":"1d4e7a90","label":"checkpoint-%d"}`, id, parent, i))
		parent = id
	}
	cfg, ref, _ := piSourceCopy(t, piFixtureRef.ID, chain...)
	result, err := Continue(context.Background(), ContinueOptions{
		Ref: ref, Target: TargetPi, Config: cfg, TargetHome: t.TempDir(), TargetBinary: missingTargetBinary,
	})
	if err != nil || result.Conversion.State != ConversionStateConverted {
		t.Fatalf("err=%v state=%q", err, result.Conversion.State)
	}
}

func TestPiSourceLeafRefusalRefusesAReadWithNoIdentityForItsLastRecord(t *testing.T) {
	cfg, ref, path := piSourceCopy(t, piFixtureRef.ID,
		`{"type":"message","parentId":"1d4e7a90","timestamp":"2026-05-04T09:16:30.000Z","message":{"role":"assistant","content":[{"type":"text","text":"a record the file never named"}]}}`,
		`{"type":"session_info","id":"f1e2d3c4","parentId":"1d4e7a90","timestamp":"2026-05-04T09:17:00.000Z","name":"retry cap notes"}`)
	conv, err := NewSourceReader(cfg).Read(t.Context(), ref)
	if err != nil || conv.Messages[len(conv.Messages)-1].SourceUUID != "" {
		t.Fatalf("premise failed: err=%v", err)
	}
	if _, err := piSourceLeafRefusal(conv, path); !errors.Is(err, ErrUnrepresentableLeaf) || !strings.Contains(err.Error(), "answered no identity") {
		t.Fatalf("err = %v", err)
	}
}

func TestPiSourceLeafRefusalAnswersAReadWithNoRecordsAndAFileWithNoEntries(t *testing.T) {
	dir := t.TempDir()
	header := `{"type":"session","version":3,"id":"01a1c338-0000-4000-8000-000000000000","timestamp":"2026-05-04T09:15:00.000Z","cwd":"/home/user/code/example-api"}`
	writeFile := func(name string, extra ...string) string {
		p := filepath.Join(dir, name)
		lines := append([]string{header}, extra...)
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}
	headerOnly := writeFile("header-only.jsonl")
	metadataOnly := writeFile("metadata-only.jsonl", `{"type":"usage","id":"aabbccdd","parentId":null,"timestamp":"2026-05-04T09:16:00.000Z","kind":"cache_warm","usage":{"input":0,"output":0,"cacheRead":1200,"cacheWrite":0,"totalTokens":1200}}`)
	systemOnly := writeFile("system-record-only.jsonl", `{"type":"message","id":"aa11bb22","parentId":null,"timestamp":"2026-05-04T09:16:00.000Z","message":{"role":"system","content":"","sections":{"preamble":"You are an expert coding assistant."}}}`)
	offPath := writeFile("dropped-record-off-the-path.jsonl",
		`{"type":"custom_message","id":"aa11bb22","parentId":null,"timestamp":"2026-05-04T09:16:00.000Z","customType":"note","content":"the archive lock is held"}`,
		`{"type":"session_info","id":"bb22cc33","parentId":null,"timestamp":"2026-05-04T09:16:30.000Z","name":"retry cap notes"}`)

	recorded := Conversation{
		Source:   SourceIdentity{Provider: "pi", SourcePath: headerOnly},
		Messages: []Message{{Ordinal: 0, Role: string(parser.RoleUser), Content: "hello", SourceUUID: "aa11bb22"}},
	}
	if _, err := piSourceLeafRefusal(recorded, headerOnly); err != nil {
		t.Errorf("header-only err = %v", err)
	}
	empty := Conversation{Source: SourceIdentity{Provider: "pi", SourcePath: metadataOnly}}
	if _, err := piSourceLeafRefusal(empty, metadataOnly); err != nil {
		t.Errorf("metadata-only err = %v", err)
	}
	if omitted, err := piSourceLeafRefusal(Conversation{Source: SourceIdentity{Provider: "pi", SourcePath: systemOnly}}, systemOnly); err != nil || omitted != 1 {
		t.Errorf("system-only omitted=%d err=%v", omitted, err)
	}
	if _, err := piSourceLeafRefusal(empty, offPath); err != nil {
		t.Errorf("off-path err = %v", err)
	}
}

func TestPiSourceLeafRefusalRefusesADroppedRecordBehindAnEmptyRead(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name   string
		file   string
		lines  []string
		substr []string
	}{
		{
			"an entry the loader builds a message from", "custom-message.jsonl",
			[]string{
				`{"type":"session","version":3,"id":"01a1c338-0000-4000-8000-000000000000","timestamp":"2026-05-04T09:15:00.000Z","cwd":"/home/user/code/example-api"}`,
				`{"type":"custom_message","id":"f1e2d3c4","parentId":null,"timestamp":"2026-05-04T09:16:00.000Z","customType":"note","content":"the archive lock is held"}`,
			},
			[]string{"holds no record at all", "custom_message", "selects the leaf"},
		},
		{
			"an identity-free file, by its own order", "custom-message-v1.jsonl",
			[]string{
				`{"type":"session","version":1,"timestamp":"2026-05-04T09:15:00.000Z","cwd":"/home/user/code/example-api"}`,
				`{"type":"custom_message","timestamp":"2026-05-04T09:16:00.000Z","customType":"note","content":"the archive lock is held"}`,
			},
			[]string{"holds no record at all", "records no entry identities", "custom_message"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.file)
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			_, err := piSourceLeafRefusal(Conversation{Source: SourceIdentity{Provider: "pi", SourcePath: path}}, path)
			if !errors.Is(err, ErrUnrepresentableLeaf) {
				t.Fatalf("err = %v, want ErrUnrepresentableLeaf", err)
			}
			for _, want := range tc.substr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q missing %q", err, want)
				}
			}
		})
	}
}
