package ccc

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConvertToOpenCodeSessionWritesTheHarnesssOwnDocumentShape(t *testing.T) {
	conv := readFixtureConversation(t, claudeFixtureRef)
	session, doc := convertOpenCodeForTest(t, conv)
	if session.Cwd != conv.Source.Cwd ||
		!strings.HasPrefix(session.SessionID, openCodeSessionIDPrefix) ||
		len(session.SessionID) != len(openCodeSessionIDPrefix)+openCodeIDTailLength {
		t.Fatalf("unexpected session header: cwd=%q id=%q", session.Cwd, session.SessionID)
	}
	info := doc.Info
	if info.ID != session.SessionID || info.ProjectID != "" || info.Cost != 0 || info.Tokens != (openCodeTokens{}) ||
		info.Title != "" || info.Subpath != "" || info.Outcome != "" ||
		info.Time.Created == 0 || info.Time.Updated == 0 || info.Location.Directory != session.Cwd ||
		info.Model == nil || info.Model.ID != "target-model" || info.Model.ProviderID != "target-provider" || info.Model.Variant != "max" {
		t.Errorf("unexpected doc.Info: %+v", info)
	}
	seen := map[string]int{}
	for i, msg := range doc.Messages {
		if !strings.HasPrefix(msg.ID, openCodeMessageIDPrefix) ||
			len(msg.ID) != len(openCodeMessageIDPrefix)+openCodeIDTailLength || msg.Time.Created == 0 {
			t.Errorf("msg %d header invalid: id=%q time=%+v", i, msg.ID, msg.Time)
		}
		seen[msg.ID]++
		switch msg.Type {
		case openCodeMessageUser:
			if msg.Text == "" || msg.Files == nil || len(*msg.Files) != 0 {
				t.Errorf("user msg %d invalid: %+v", i, msg)
			}
		case openCodeMessageAssistant:
			if msg.Time.Completed == 0 || msg.Time.Completed < msg.Time.Created ||
				msg.Agent != "build" || msg.Model == nil || msg.Model.ID == "" || msg.Model.ProviderID == "" || len(msg.Content) == 0 {
				t.Errorf("assistant msg %d invalid: %+v", i, msg)
			}
			for pi, part := range msg.Content {
				if part.Type == openCodePartTool && part.Time == nil {
					t.Errorf("msg %d part %d missing tool time", i, pi)
				}
			}
		case openCodeMessageCompaction:
			if msg.Summary == nil || msg.Status != openCodeCompactionStatus || msg.Reason != openCodeCompactionReason {
				t.Errorf("compaction msg %d invalid: %+v", i, msg)
			}
		default:
			t.Errorf("unexpected msg %d type %q", i, msg.Type)
		}
	}
	if len(seen) != len(doc.Messages) {
		t.Errorf("duplicate message ids: %d msgs, %d unique", len(doc.Messages), len(seen))
	}
}

func TestConvertToOpenCodeSessionCarriesTheFixturesEvidence(t *testing.T) {
	conv := readFixtureConversation(t, claudeFixtureRef)
	session, _ := convertOpenCodeForTest(t, conv)
	c := session.Carried
	if c.Messages != 7 || c.UserMessages != 2 || c.AssistantMessages != 4 ||
		c.CompactionBoundaries != 1 || c.ToolCalls != 1 || c.ToolResults != 1 || c.Turns != 2 ||
		c.Bytes != len(session.Data) {
		t.Errorf("unexpected carried: %+v (len=%d)", c, len(session.Data))
	}
	var users, assistants, boundaries []string
	var calls, results []TargetItem
	for _, item := range session.Items {
		switch item.Kind {
		case ItemUser:
			users = append(users, item.Text)
		case ItemAssistant:
			assistants = append(assistants, item.Text)
		case ItemCompactionBoundary:
			boundaries = append(boundaries, item.Text)
		case ItemToolCall:
			calls = append(calls, item)
		case ItemToolResult:
			results = append(results, item)
		}
	}
	wantUsers := "Summarize the retry policy in internal/retry/policy.go.|Now check where the backoff cap is configured."
	if strings.Join(users, "|") != wantUsers || len(assistants) != 3 ||
		len(boundaries) != 1 || !strings.HasPrefix(boundaries[0], "Summary: the retry policy caps") ||
		len(calls) != 1 || calls[0].ToolName != "Read" || calls[0].CallID != "toolu_01Example0000000000000000" ||
		len(results) != 1 || !strings.Contains(results[0].Text, "MaxAttempts = 4") {
		t.Errorf("items mismatch: users=%q assistants=%d boundaries=%q calls=%+v results=%+v",
			users, len(assistants), boundaries, calls, results)
	}
	openCodeRequireLosses(t, session, map[string]int{
		"unpaired_tool_calls": 0, "empty_tool_results": 0, "reasoning_text": 0,
		"assistant_completion_instant": c.AssistantMessages,
	})
	callAt := time.Date(2026, 5, 4, 9, 15, 6, 0, time.UTC)
	times := openCodeToolPartTimes(t, session.Data)
	if len(times) != 1 || times[0] == nil || times[0].Created != callAt.UnixMilli() ||
		times[0].Completed != callAt.Add(500*time.Millisecond).UnixMilli() {
		t.Errorf("tool part times = %+v", times)
	}
}

func TestOpenCodeCarriesARooCodeReasoningOnlyRecordOnce(t *testing.T) {
	const trace = "Inspect the parser before answering."
	conv := rooCodeReasoningOnlyConversation(t, trace)
	saw := false
	for _, msg := range conv.Messages {
		if msg.Thinking == trace {
			saw = true
			if msg.DialogueProjected || msg.Dialogue != "" || msg.Content != openCodeReasoningOpen+trace+openCodeReasoningClose {
				t.Fatalf("unexpected RooCode read shape: %+v", msg)
			}
		}
	}
	if !saw {
		t.Fatalf("no RooCode record with trace %q", trace)
	}

	session, doc := convertOpenCodeForTest(t, conv)
	reasoningIdx := -1
	for i, msg := range doc.Messages {
		if len(msg.Content) > 0 && msg.Content[0].Type == openCodePartReasoning {
			reasoningIdx = i
		}
	}
	if reasoningIdx < 0 || len(doc.Messages[reasoningIdx].Content) != 1 ||
		doc.Messages[reasoningIdx].Content[0].Text != trace ||
		strings.Contains(string(session.Data), openCodeReasoningOpen) {
		t.Fatalf("reasoning-only doc invalid: %s", session.Data)
	}
	openCodeRequireLoss(t, session, "reasoning_text", 1)
	if lossCount(t, session.Losses, "reasoning_text").Disposition != DispositionCarriedWithCaveat {
		t.Errorf("reasoning_text disposition wrong")
	}
	home := filepath.Join(t.TempDir(), openCodeDataDirName)
	writeOpenCodeTestStore(t, openCodeDataDir(home), session)
	if v, err := VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), session, fixtureConfig(t)); err != nil || v.State != VerificationStateVerified || v.Detail != "" {
		t.Errorf("structure verify: err=%v state=%+v", err, v)
	}

	unrendered := openCodeTestConversation(Message{Role: "assistant", Timestamp: time.UnixMilli(1_700_000_000_000).UTC(),
		Content: openCodeReasoningOpen + "words the read answered no trace for" + openCodeReasoningClose})
	session, doc = convertOpenCodeForTest(t, unrendered)
	if !strings.Contains(string(session.Data), "words the read answered no trace for") ||
		len(doc.Messages[0].Content) != 1 || doc.Messages[0].Content[0].Type != openCodePartText {
		t.Errorf("unrendered text mishandled: %+v", doc.Messages[0].Content)
	}
}

func TestOpenCodeDoesNotGuessAZCodeRecordsDialogue(t *testing.T) {
	const (
		trace  = "I should inspect the auth flow."
		answer = "I'll inspect the auth flow."
	)
	thinkingPart := `{"type":"thinking","thinking":` + jsonString(t, trace) + `}`
	textPart := func(v string) string { return `{"type":"text","text":` + jsonString(t, v) + `}` }
	rendered := openCodeReasoningOpen + trace + openCodeReasoningClose
	literal := "[Thinking]\nwords the record's trace does not hold\n[/Thinking]"
	for _, tc := range []struct {
		name          string
		parts         []string
		content       string
		unestablished string
	}{
		{"the trace part stands before the record's text", []string{thinkingPart, textPart(answer)}, rendered + "\n" + answer, answer},
		{"the trace part stands after the record's text", []string{textPart(answer), thinkingPart}, answer + "\n" + rendered, answer},
		{"a text part carries the markers as its own text", []string{thinkingPart, textPart(literal)}, rendered + "\n" + literal, literal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conv := zCodeMixedConversation(t, tc.parts...)
			saw := false
			for _, msg := range conv.Messages {
				if msg.Thinking != trace {
					continue
				}
				saw = true
				if msg.DialogueProjected || msg.Dialogue != "" || !msg.ContentRendersThinking || msg.Content != tc.content {
					t.Fatalf("ZCode read shape mismatch: %+v", msg)
				}
				if got := dialogueOf(msg); got.State != dialogueUnestablished || got.Text != "" {
					t.Errorf("dialogueOf = (%q, %v), want unestablished", got.Text, got.State)
				}
			}
			if !saw {
				t.Fatalf("no ZCode record with trace %q", trace)
			}
			session, _ := convertOpenCodeForTest(t, conv)
			parts := zCodeAssistantParts(t, session)
			if len(parts) != 1 || parts[0].Type != openCodePartReasoning || parts[0].Text != trace ||
				strings.Contains(string(session.Data), tc.unestablished) {
				t.Fatalf("parts=%+v data=%s", parts, session.Data)
			}
			openCodeRequireLosses(t, session, map[string]int{"unresolved_dialogue": 1, "unprojected_dialogue": 1, "reasoning_text": 1})
			if lossCount(t, session.Losses, "unresolved_dialogue").Disposition != DispositionOmitted ||
				lossCount(t, session.Losses, "reasoning_text").Disposition != DispositionCarriedWithCaveat {
				t.Errorf("dispositions wrong")
			}
			home := filepath.Join(t.TempDir(), openCodeDataDirName)
			writeOpenCodeTestStore(t, openCodeDataDir(home), session)
			if v, err := VerifyOpenCodeSessionStructure(context.Background(), openCodeDataDir(home), session, fixtureConfig(t)); err != nil || v.State != VerificationStateVerified || v.Detail != "" {
				t.Errorf("verify: err=%v state=%+v", err, v)
			}
		})
	}
}

func TestOpenCodeDialogueItemsAreTheReadersOwnRendering(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Content: "hello", Dialogue: "hello", DialogueProjected: true, Timestamp: at},
		Message{Role: "assistant", Content: "hi", Dialogue: "hi", DialogueProjected: true,
			Thinking: "weigh the options", Model: "source-model", Timestamp: at.Add(time.Second)},
	)
	session, doc := convertOpenCodeForTest(t, conv)
	assistant := ""
	for _, item := range session.Items {
		if item.Kind == ItemAssistant {
			assistant = item.Text
		}
	}
	if want := openCodeReasoningOpen + "weigh the options" + openCodeReasoningClose + "\nhi"; assistant != want {
		t.Errorf("assistant item = %q, want %q", assistant, want)
	}
	msg := doc.Messages[len(doc.Messages)-1]
	if len(msg.Content) != 2 || msg.Content[0].Type != openCodePartReasoning || msg.Content[1].Type != openCodePartText ||
		msg.Model == nil || msg.Model.ID != "source-model" || msg.Model.ProviderID != "target-provider" {
		t.Fatalf("unexpected assistant message: %+v", msg)
	}
	openCodeRequireLosses(t, session, map[string]int{"reasoning_text": 1, "message_model_attribution": 1, "target_model_id_attribution": 0})

	conv.Messages[1].Model = ""
	session, doc = convertOpenCodeForTest(t, conv)
	openCodeRequireLoss(t, session, "target_model_id_attribution", 1)
	if doc.Messages[1].Model == nil || doc.Messages[1].Model.ID != "target-model" {
		t.Errorf("fallback model = %+v", doc.Messages[1].Model)
	}
}

func TestOpenCodePreservesTheRecordedWorkingDirectory(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(Message{Role: "user", Dialogue: "hello", DialogueProjected: true, Content: "hello", Timestamp: at})
	conv.Source.Cwd = "/tmp/ccc opencode target "
	session, doc := convertOpenCodeForTest(t, conv)
	if session.Cwd != conv.Source.Cwd || doc.Info.Location.Directory != conv.Source.Cwd {
		t.Errorf("cwd=%q dir=%q want %q", session.Cwd, doc.Info.Location.Directory, conv.Source.Cwd)
	}
	conv.Source.Cwd = " \t "
	if _, err := ConvertToOpenCodeSession(conv, openCodeTargetTestOptions()); err == nil || !strings.Contains(err.Error(), ErrNoTargetCwd.Error()) {
		t.Fatalf("whitespace cwd err = %v, want ErrNoTargetCwd", err)
	}
}

func TestOpenCodeCompactionSummaryMemberIsPresentWhenEmpty(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "hello", DialogueProjected: true, Content: "hello", Timestamp: at},
		Message{Role: "assistant", IsSystem: true, IsCompactBoundary: true, Content: "", Timestamp: at},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	openCodeRequireLoss(t, session, "empty_compaction_summary", 1)
	var doc struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(session.Data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	compactions := 0
	for _, msg := range doc.Messages {
		var kind string
		_ = json.Unmarshal(msg["type"], &kind)
		summary, present := msg["summary"]
		if kind == openCodeMessageCompaction {
			compactions++
			if !present || string(summary) != `""` {
				t.Errorf("compaction summary present=%v value=%s", present, summary)
			}
		} else if present {
			t.Errorf("%s message unexpectedly carries summary=%s", kind, summary)
		}
	}
	if compactions != 1 {
		t.Errorf("compactions = %d, want 1", compactions)
	}
}

func TestOpenCodeWriterNamesWhatItCannotCarry(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	conv := openCodeTestConversation(
		Message{Role: "user", Dialogue: "hello", DialogueProjected: true, Content: "hello", Timestamp: at},
		Message{Role: "assistant", Dialogue: "   ", DialogueProjected: true, Content: "   ", Timestamp: at},
		Message{Role: "assistant", Thinking: "only a trace", Content: "[Thinking]\nonly a trace\n[/Thinking]", Timestamp: at},
		Message{Role: "tool", Content: "tool output", Timestamp: at},
		Message{Role: "assistant", IsSidechain: true, Dialogue: "subagent", DialogueProjected: true, Content: "subagent", Timestamp: at},
		Message{Role: "user", DialogueProjected: true, Content: "rendered something else", Timestamp: at},
		Message{Role: "user", Content: "", Timestamp: at},
		Message{Role: "assistant", Content: "", Timestamp: at},
		Message{Role: "assistant", IsSystem: true, Content: "a reminder", Timestamp: at},
	)
	session, _ := convertOpenCodeForTest(t, conv)
	openCodeRequireLosses(t, session, map[string]int{
		"whitespace_only_dialogue": 1, "reasoning_text": 1, "tool_role_messages": 1,
		"sidechain_messages": 1, "non_dialogue_content": 1, "empty_user_messages": 1,
		"empty_assistant_messages": 1, "system_records": 1, "usage_zeroed": 1, "compaction_reason": 0,
	})

	boundary := openCodeTestConversation(Message{Role: "assistant", IsSystem: true, IsCompactBoundary: true, Content: "Summary: x", Timestamp: at})
	session, _ = convertOpenCodeForTest(t, boundary)
	openCodeRequireLosses(t, session, map[string]int{"compaction_reason": 1, "empty_compaction_summary": 0})

	boundary.Source.Cwd = ""
	if _, err := ConvertToOpenCodeSession(boundary, openCodeTargetTestOptions()); err == nil || !strings.Contains(err.Error(), ErrNoTargetCwd.Error()) {
		t.Fatalf("empty cwd err = %v, want ErrNoTargetCwd", err)
	}
}

func TestOpenCodeWriterNeverLetsABindingGoUnnamed(t *testing.T) {
	at := time.UnixMilli(1_700_000_000_000).UTC()
	unasked := openCodeTargetTestOptions()
	unasked.Provider, unasked.Model, unasked.ModelVariant, unasked.Agent = "", "", "", ""
	unasked.ProviderDetail = "a dry run does not start the target harness against its data directory"

	conv := openCodeTestConversation(Message{Role: "assistant", Dialogue: "hello", DialogueProjected: true, Content: "hello", Model: "source-model", Timestamp: at})
	session, doc := convertOpenCodeForTest(t, conv, unasked)
	if doc.Info.Model != nil || doc.Messages[0].Agent != openCodeDefaultAgent ||
		doc.Messages[0].Model == nil || doc.Messages[0].Model.ID != "source-model" || doc.Messages[0].Model.ProviderID != "" {
		t.Errorf("unexpected unasked doc: info=%+v msg=%+v", doc.Info, doc.Messages[0])
	}
	openCodeRequireLosses(t, session, map[string]int{"target_agent": 1, "target_model_binding": 0})

	unnamed := openCodeTestConversation(Message{Role: "assistant", Dialogue: "no model recorded", DialogueProjected: true, Content: "no model recorded", Timestamp: at})
	session, doc = convertOpenCodeForTest(t, unnamed, unasked)
	if doc.Messages[0].Model == nil || doc.Messages[0].Model.ID != "" || doc.Messages[0].Model.ProviderID != "" {
		t.Errorf("unnamed model = %+v", doc.Messages[0].Model)
	}
	openCodeRequireLoss(t, session, "target_model_id_attribution", 1)
	if !strings.Contains(openCodeLossDetail(t, session, "target_model_id_attribution"), "empty") {
		t.Errorf("detail missing empty: %q", openCodeLossDetail(t, session, "target_model_id_attribution"))
	}
}
