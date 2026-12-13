package ccc

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

func TestCodexRolloutCarriesTheClaudeFixturesOwnDialogue(t *testing.T) {
	path := fixturePath(t, filepath.Join("claude", "-home-user-code-example-api", claudeFixtureRef.ID+".jsonl"))
	expected, renderings := claudeFixtureDialogue(t, path)
	if len(expected) == 0 || len(renderings) == 0 {
		t.Fatalf("fixture walk returned empty expected=%d renderings=%d", len(expected), len(renderings))
	}
	conv := readFixtureConversation(t, claudeFixtureRef)
	var projected []string
	for _, msg := range conv.Messages {
		if !msg.IsCompactBoundary && len(msg.ToolCalls) == 0 && msg.DialogueProjected && strings.TrimSpace(msg.Dialogue) != "" {
			projected = append(projected, msg.Dialogue)
		}
	}
	if strings.Join(projected, "\x00") != strings.Join(expected, "\x00") {
		t.Errorf("projected = %q, want %q", projected, expected)
	}
	rollout, err := ConvertToCodexRollout(conv, testOptions())
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	var texts []string
	for _, item := range rollout.Items {
		if item.Kind == ItemUser || item.Kind == ItemAssistant {
			texts = append(texts, item.Text)
		}
	}
	if strings.Join(texts, "\x00") != strings.Join(expected, "\x00") {
		t.Errorf("rollout dialogue = %q, want %q", texts, expected)
	}
	for _, r := range renderings {
		if strings.Contains(string(rollout.Data), r) {
			t.Errorf("rollout leaked rendering %q", r)
		}
	}
	if loss := lossCount(t, rollout.Losses, "unresolved_dialogue"); loss.Count != 0 {
		t.Errorf("unresolved_dialogue = %+v, want 0", loss)
	}
}

func claudeFixtureDialogue(t *testing.T, path string) (dialogue, renderings []string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	type block struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var entry struct {
			Type             string          `json:"type"`
			IsCompactSummary bool            `json:"isCompactSummary"`
			Message          json.RawMessage `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			break
		}
		if (entry.Type != "user" && entry.Type != "assistant") || entry.IsCompactSummary {
			continue
		}
		var msg struct {
			Content any `json:"content"`
		}
		if err := json.Unmarshal(entry.Message, &msg); err != nil {
			t.Fatalf("decode record: %v", err)
		}
		switch content := msg.Content.(type) {
		case string:
			dialogue = append(dialogue, content)
		case []any:
			var texts []string
			for _, raw := range content {
				encoded, _ := json.Marshal(raw)
				var b block
				if err := json.Unmarshal(encoded, &b); err != nil {
					t.Fatalf("decode block: %v", err)
				}
				switch b.Type {
				case "text":
					texts = append(texts, b.Text)
				case "tool_use":
					if rendered := parser.ToolUseRendering(b.Name, string(b.Input)); rendered != "" {
						renderings = append(renderings, rendered)
					}
				}
			}
			if len(texts) > 0 {
				dialogue = append(dialogue, strings.Join(texts, "\n"))
			}
		}
	}
	return dialogue, renderings
}

func TestZCodeRecordsAreNotGuessedThroughTheUnmodifiedReader(t *testing.T) {
	const (
		trace  = "private reasoning"
		answer = "The retry cap is four attempts."
	)
	thinkingPart := `{"type":"thinking","thinking":` + jsonString(t, trace) + `}`
	textPart := func(v string) string { return `{"type":"text","text":` + jsonString(t, v) + `}` }
	rendered := thinkingBlock(trace)

	for _, tc := range []struct {
		name      string
		parts     []string
		text      string
		wantBytes string
	}{
		{"trace before text", []string{thinkingPart, textPart(answer)}, answer, rendered + "\n" + answer},
		{"trace after text", []string{textPart(answer), thinkingPart}, answer, answer + "\n" + rendered},
		{"text quotes whole rendering", []string{thinkingPart, textPart(rendered)}, rendered, rendered + "\n" + rendered},
		{"text ends with opener", []string{thinkingPart, textPart("Before\n" + thinkingRenderOpen)}, "Before\n" + thinkingRenderOpen, rendered + "\nBefore\n" + thinkingRenderOpen},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conv := zCodeMixedConversation(t, tc.parts...)
			saw := false
			for _, msg := range conv.Messages {
				if msg.Thinking != trace {
					continue
				}
				saw = true
				if msg.DialogueProjected || msg.Dialogue != "" || !msg.ContentRendersThinking || msg.Content != tc.wantBytes {
					t.Fatalf("unexpected ZCode msg: %+v", msg)
				}
				if got := dialogueOf(msg); got.State != dialogueUnestablished || got.Text != "" {
					t.Errorf("dialogueOf = (%q, %v)", got.Text, got.State)
				}
			}
			if !saw {
				t.Fatalf("no ZCode record with trace %q", trace)
			}
			rollout, err := ConvertToCodexRollout(conv, testOptions())
			if err != nil {
				t.Fatalf("converting: %v", err)
			}
			for _, item := range rollout.Items {
				if item.Kind == ItemAssistant {
					t.Errorf("unexpected assistant item: %+v", item)
				}
			}
			if strings.Contains(string(rollout.Data), tc.text) {
				t.Errorf("rollout leaked unestablished text %q", tc.text)
			}
			if loss := lossCount(t, rollout.Losses, "unresolved_dialogue"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
				t.Errorf("unresolved_dialogue = %+v", loss)
			}
		})
	}

	rollout, err := ConvertToCodexRollout(zCodeMixedConversation(t, textPart(answer)), testOptions())
	if err != nil {
		t.Fatalf("converting plain ZCode: %v", err)
	}
	var texts []string
	for _, item := range rollout.Items {
		if item.Kind == ItemAssistant {
			texts = append(texts, item.Text)
		}
	}
	if len(texts) != 1 || texts[0] != answer ||
		lossCount(t, rollout.Losses, "unprojected_dialogue").Count != 2 ||
		lossCount(t, rollout.Losses, "unresolved_dialogue").Count != 0 {
		t.Errorf("plain ZCode control mismatch: texts=%q", texts)
	}
}

func TestRenderingReadersReasoningOnlyRecordKeepsItsTraceOnce(t *testing.T) {
	root := t.TempDir()
	const sessionID = "cli-0001"
	sessionDir := filepath.Join(root, "data", "sessions", sessionID)
	mustWriteTestFile(t, filepath.Join(sessionDir, sessionID+".json"), []byte(`{"session_id":"`+sessionID+`","version":1,"model":"cline-model"}`))
	mustWriteTestFile(t, filepath.Join(sessionDir, sessionID+".messages.json"), []byte(`{"version":1,"messages":[`+
		`{"id":"m1","role":"user","content":[{"type":"text","text":"Ask about the docs."}],"ts":1780000000000},`+
		`{"id":"m2","role":"assistant","content":[{"type":"thinking","thinking":"reasoning only"}],"ts":1780000001000,"modelInfo":{"id":"cline-model","provider":"openai"}},`+
		`{"id":"m3","role":"assistant","content":[{"type":"thinking","thinking":"private trace"},{"type":"text","text":"The answer."}],"ts":1780000002000}]}`))

	cfg := fixtureConfigForAgent(t, parser.AgentCline, root)
	sessionPath := filepath.Join(sessionDir, sessionID+".json")
	ctx := context.Background()
	conv, err := NewSourceReader(cfg).Read(ctx, Ref{Provider: "cline", ID: sessionPath})
	if err != nil || len(conv.Messages) != 3 {
		t.Fatalf("Read Cline: err=%v len=%d", err, len(conv.Messages))
	}
	only := conv.Messages[1]
	if only.Thinking != "reasoning only" || only.DialogueProjected || only.Content != thinkingBlock("reasoning only") {
		t.Fatalf("unexpected reasoning-only record: %+v", only)
	}
	if got := dialogueOf(only); got.State != dialogueRenderingOnly || got.Text != "" {
		t.Errorf("dialogueOf(only) = (%q, %v)", got.Text, got.State)
	}
	if got := dialogueOf(conv.Messages[2]); got.State != dialogueUnestablished || got.Text != "" {
		t.Errorf("dialogueOf(mixed) = (%q, %v)", got.Text, got.State)
	}

	archivePath := filepath.Join(t.TempDir(), "ccc", "sessions.db")
	ingestor, err := NewIngestor(cfg, archivePath)
	if err != nil {
		t.Fatalf("NewIngestor: %v", err)
	}
	if err := ingestor.IngestPaths(ctx, sessionPath); err != nil {
		t.Fatalf("IngestPaths: %v", err)
	}
	archive, err := OpenArchive(ctx, archivePath)
	if err != nil {
		t.Fatalf("OpenArchive: %v", err)
	}
	defer archive.Close()
	fromArchive, err := archive.Read(ctx, Ref{Provider: "cline", ID: "cline:" + sessionID})
	if err != nil || len(fromArchive.Messages) != 3 {
		t.Fatalf("archive.Read: err=%v len=%d", err, len(fromArchive.Messages))
	}
	if dialogueOf(fromArchive.Messages[1]).State != dialogueRenderingOnly ||
		dialogueOf(fromArchive.Messages[2]).State != dialogueUnestablished {
		t.Errorf("archived states mismatch: %v / %v", dialogueOf(fromArchive.Messages[1]).State, dialogueOf(fromArchive.Messages[2]).State)
	}
}

func TestRenderingReaderLabelsCoverEveryLabelTheirReadersServe(t *testing.T) {
	groups := map[string][]parser.AgentType{
		"pi":       {parser.AgentPi, parser.AgentOMP, parser.AgentOMO, parser.AgentStepCode, parser.AgentDirectAPI, parser.AgentPrimeAgent},
		"kimi":     {parser.AgentKimi, parser.AgentKimiWork},
		"codex":    {parser.AgentCodex, parser.AgentAugureCode, parser.AgentInterpreter, parser.AgentTraeX},
		"hermes":   {parser.AgentHermes, parser.AgentAugureDesktop},
		"opencode": {parser.AgentOpenCode, parser.AgentKilo, parser.AgentMiMoCode},
	}
	for reader, labels := range groups {
		for _, label := range labels {
			if !readerRendersThinkingTrace(label) {
				t.Errorf("%s label %q missing from readerRendersThinkingTrace", reader, label)
			}
		}
	}
	for _, label := range []parser.AgentType{parser.AgentVibe, "a-label-this-build-does-not-know"} {
		if readerRendersThinkingTrace(label) {
			t.Errorf("unexpected rendering label %q", label)
		}
	}

	const (
		trace   = "Inspect the parser before answering."
		spoken  = "The retry cap is four attempts."
		sessID  = "019c9c96-6ee7-77c0-ba4c-380f844289d5"
		session = `{"type":"session","version":3,"id":"` + sessID + `","timestamp":"2026-05-04T09:15:00.000Z","cwd":"/work/project"}` + "\n" +
			`{"type":"message","id":"m1","timestamp":"2026-05-04T09:15:01.000Z","message":{"role":"user","content":"Ask about the retry cap."}}` + "\n" +
			`{"type":"message","id":"m2","timestamp":"2026-05-04T09:15:02.000Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"` + trace + `"},{"type":"text","text":"` + spoken + `"}],"model":"pi-model"}}` + "\n"
	)
	root := t.TempDir()
	sessionPath := filepath.Join(root, "omo-session.jsonl")
	mustWriteTestFile(t, sessionPath, []byte(session))
	cfg := fixtureConfigForAgent(t, parser.AgentOMO, root)
	ctx := context.Background()
	source, err := NewSourceReader(cfg).Read(ctx, Ref{Provider: "omo", ID: sessionPath})
	if err != nil || len(source.Messages) != 2 || !source.Messages[1].DialogueProjected {
		t.Fatalf("OMO source read failed: err=%v len=%d", err, len(source.Messages))
	}

	archivePath := filepath.Join(t.TempDir(), "ccc", "sessions.db")
	ingestor, err := NewIngestor(cfg, archivePath)
	if err != nil {
		t.Fatalf("NewIngestor: %v", err)
	}
	if err := ingestor.IngestPaths(ctx, sessionPath); err != nil {
		t.Fatalf("IngestPaths: %v", err)
	}
	db, err := sql.Open("sqlite3", archivePath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE messages SET dialogue_text = NULL"); err != nil {
		t.Fatalf("clear dialogue_text: %v", err)
	}
	_ = db.Close()

	archive, err := OpenArchive(ctx, archivePath)
	if err != nil {
		t.Fatalf("OpenArchive: %v", err)
	}
	defer archive.Close()
	fromArchive, err := archive.Read(ctx, Ref{Provider: "omo", ID: "omo:" + sessID})
	if err != nil || len(fromArchive.Messages) != 2 {
		t.Fatalf("archive.Read: err=%v len=%d", err, len(fromArchive.Messages))
	}
	rec := fromArchive.Messages[1]
	rendering := thinkingBlock(trace)
	if rec.Thinking != trace || rec.DialogueProjected || !rec.ContentRendersThinking || rec.Content != rendering+"\n"+spoken {
		t.Fatalf("archived OMO record mismatch: %+v", rec)
	}
	if got := dialogueOf(rec); got.State != dialogueUnestablished || got.Text != "" {
		t.Errorf("dialogueOf = (%q, %v)", got.Text, got.State)
	}
	rollout, err := ConvertToCodexRollout(fromArchive, testOptions())
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	for _, item := range rollout.Items {
		if item.Kind == ItemAssistant {
			t.Errorf("unexpected assistant item: %+v", item)
		}
	}
	if strings.Contains(string(rollout.Data), rendering) ||
		lossCount(t, rollout.Losses, "unresolved_dialogue").Count != 1 {
		t.Errorf("rollout leaked rendering or miscounted unresolved_dialogue")
	}
}
