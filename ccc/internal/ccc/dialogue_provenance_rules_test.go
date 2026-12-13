package ccc

import (
	"strings"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

type dialogueRoute struct {
	name       string
	traceShape string
	items      []TargetItem
	data       []byte
	losses     []Loss
}

func dialogueRoutes(t *testing.T, conv Conversation) []dialogueRoute {
	t.Helper()
	rollout, err := ConvertToCodexRollout(conv, testOptions())
	if err != nil {
		t.Fatalf("Codex: %v", err)
	}
	transcript, err := ConvertToClaudeTranscript(conv, ClaudeTargetOptions{})
	if err != nil {
		t.Fatalf("Claude: %v", err)
	}
	session, err := ConvertToPiSession(conv, PiTargetOptions{})
	if err != nil {
		t.Fatalf("Pi: %v", err)
	}
	openCode, err := ConvertToOpenCodeSession(conv, OpenCodeTargetOptions{})
	if err != nil {
		t.Fatalf("OpenCode: %v", err)
	}
	return []dialogueRoute{
		{name: "codex", items: rollout.Items, data: rollout.Data, losses: rollout.Losses},
		{name: "claude", items: transcript.Items, data: transcript.Data, losses: transcript.Losses},
		{name: "pi", traceShape: `"type":"thinking"`, items: session.Items, data: session.Data, losses: session.Losses},
		{name: "opencode", traceShape: `"type":"reasoning"`, items: openCode.Items, data: openCode.Data, losses: openCode.Losses},
	}
}

func thinkingBlock(text string) string {
	return thinkingRenderOpen + "\n" + text + "\n" + thinkingRenderClose
}

func TestDialogueOfNamesWhatEstablishesARecordsText(t *testing.T) {
	const (
		trace   = "Inspect the parser before answering."
		spoken  = "The retry cap is four attempts."
		foreign = "words the read answered no trace for"
	)
	cases := []struct {
		name    string
		message Message
		want    string
		state   dialogueState
	}{
		{"projection wins over rendering", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Dialogue: spoken, DialogueProjected: true, Content: thinkingBlock(trace) + "\n" + spoken}, spoken, dialogueProjected},
		{"explicit empty projection", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, DialogueProjected: true, Content: thinkingBlock(trace)}, "", dialogueProjected},
		{"dialogue without flag", Message{Role: "user", Content: "Ask", Dialogue: "Ask"}, "Ask", dialogueProjected},
		{"non-rendering reader keeps Content", Message{Role: "assistant", Thinking: trace, Content: thinkingBlock(trace)}, thinkingBlock(trace), dialogueFromContent},
		{"rendering reader without trace", Message{Role: "assistant", ContentRendersThinking: true, Content: spoken}, spoken, dialogueFromContent},
		{"empty Content", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true}, "", dialogueFromContent},
		{"exact trace rendering", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Content: thinkingBlock(trace)}, "", dialogueRenderingOnly},
		{"trailing newline past rendering", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Content: thinkingBlock(trace) + "\n"}, "", dialogueUnestablished},
		{"substring trace rendering", Message{Role: "assistant", Thinking: "private reasoning", ContentRendersThinking: true, Content: thinkingBlock("private")}, "", dialogueUnestablished},
		{"foreign trace rendering", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Content: thinkingBlock(foreign)}, "", dialogueUnestablished},
		{"rendering before text", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Content: thinkingBlock(trace) + "\n" + spoken}, "", dialogueUnestablished},
		{"rendering after text", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Content: spoken + "\n" + thinkingBlock(trace)}, "", dialogueUnestablished},
		{"two blocks around text", Message{Role: "assistant", Thinking: "part one\n\npart two", ContentRendersThinking: true, Content: thinkingBlock("part one") + "\n" + spoken + "\n" + thinkingBlock("part two")}, "", dialogueUnestablished},
		{"text quotes whole trace", Message{Role: "assistant", Thinking: "private reasoning", ContentRendersThinking: true, Content: "Before\n" + thinkingBlock("private reasoning") + "\nAfter\n" + thinkingBlock("private reasoning")}, "", dialogueUnestablished},
		{"text ends with opener", Message{Role: "assistant", Thinking: "private", ContentRendersThinking: true, Content: "Before\n" + thinkingBlock("private") + "\nAfter\n" + thinkingRenderOpen + "\n" + thinkingBlock("private")}, "", dialogueUnestablished},
		{"trace contains closer", Message{Role: "assistant", Thinking: "alpha\n[/Thinking]\nbeta", ContentRendersThinking: true, Content: thinkingBlock("alpha\n[/Thinking]\nbeta") + "\nBefore\n" + thinkingBlock("beta") + "\nAfter"}, "", dialogueUnestablished},
		{"edge whitespace trace", Message{Role: "assistant", Thinking: "alpha \n\nbeta", ContentRendersThinking: true, Content: thinkingBlock("alpha ") + "\n" + thinkingBlock("beta") + "\nBefore\n" + thinkingBlock("alpha \n\nbeta") + "\nAfter"}, "", dialogueUnestablished},
		{"text quoting trace beside trace", Message{Role: "assistant", Thinking: "a\n\n\n", ContentRendersThinking: true, Content: thinkingBlock("a\n\n\n") + "\n" + thinkingBlock("a") + "\n" + spoken}, "", dialogueUnestablished},
		{"record with calls unestablished", Message{Role: "assistant", Content: "calling", ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read"}}}, "", dialogueUnestablished},
		{"record with calls and trace unestablished", Message{Role: "assistant", Thinking: trace, ContentRendersThinking: true, Content: thinkingBlock(trace) + "\n" + spoken, ToolCalls: []ToolCall{{ToolUseID: "toolu_1", Name: "Read"}}}, "", dialogueUnestablished},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dialogueOf(tc.message); got.Text != tc.want || got.State != tc.state {
				t.Errorf("dialogueOf = (%q, %v), want (%q, %v)", got.Text, got.State, tc.want, tc.state)
			}
		})
	}
}

func TestDialogueOfIgnoresTheDisplayRenderingOfAProjectedRecord(t *testing.T) {
	const (
		trace  = "Inspect the parser before answering."
		spoken = "The retry cap is four attempts."
	)
	for name, content := range map[string]string{
		"rendering before text": thinkingBlock(trace) + "\n" + spoken,
		"rendering after text":  spoken + "\n" + thinkingBlock(trace),
		"two blocks":            thinkingBlock("part one") + "\n" + spoken + "\n" + thinkingBlock("part two"),
		"literal marker beside": spoken + "\n" + thinkingBlock("words the trace does not hold"),
		"rendering alone":       thinkingBlock(trace),
	} {
		t.Run(name, func(t *testing.T) {
			msg := Message{Role: "assistant", Content: content, Thinking: trace, ContentRendersThinking: true, Dialogue: spoken, DialogueProjected: true}
			if got := dialogueOf(msg); got.Text != spoken || got.State != dialogueProjected {
				t.Errorf("dialogueOf = (%q, %v), want (%q, %v)", got.Text, got.State, spoken, dialogueProjected)
			}
			rollout, err := ConvertToCodexRollout(testConversation(msg), testOptions())
			if err != nil {
				t.Fatalf("converting: %v", err)
			}
			var texts []string
			for _, item := range rollout.Items {
				if item.Kind == ItemAssistant {
					texts = append(texts, item.Text)
				}
			}
			if len(texts) != 1 || texts[0] != spoken || strings.Contains(string(rollout.Data), trace) {
				t.Errorf("texts=%q leakedTrace=%v", texts, strings.Contains(string(rollout.Data), trace))
			}
		})
	}
}

func TestCodexRolloutCountsWhatItCouldNotEstablish(t *testing.T) {
	rendering := thinkingBlock("private trace")
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Thinking: "private trace", ContentRendersThinking: true, Content: rendering + "\nThe answer."},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: "A plain answer."},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Thinking: "only a trace", ContentRendersThinking: true, Content: thinkingBlock("only a trace")},
	)
	rollout, err := ConvertToCodexRollout(conv, testOptions())
	if err != nil {
		t.Fatalf("converting: %v", err)
	}
	var texts []string
	for _, item := range rollout.Items {
		if item.Kind == ItemAssistant {
			texts = append(texts, item.Text)
		}
	}
	if len(texts) != 1 || texts[0] != "A plain answer." ||
		strings.Contains(string(rollout.Data), rendering) ||
		strings.Contains(string(rollout.Data), "The answer.") ||
		strings.Contains(string(rollout.Data), "only a trace") {
		t.Errorf("unexpected rollout texts=%q", texts)
	}
	for cat, want := range map[string]struct {
		n    int
		disp string
	}{
		"unresolved_dialogue":  {1, DispositionOmitted},
		"unprojected_dialogue": {1, DispositionCarriedWithCaveat},
		"reasoning_text":       {2, DispositionOmitted},
	} {
		if loss := lossCount(t, rollout.Losses, cat); loss.Count != want.n || loss.Disposition != want.disp {
			t.Errorf("%s = %+v, want (%d, %q)", cat, loss, want.n, want.disp)
		}
	}
}

func TestEveryRouteCountsWhatTheReadCouldNotEstablish(t *testing.T) {
	const (
		trace     = "private trace"
		answer    = "The answer."
		plain     = "A plain answer."
		userTrace = "user trace"
	)
	rendering := thinkingBlock(trace)
	conv := testConversation(
		Message{Ordinal: 0, Role: string(parser.RoleUser), Content: "Ask", Dialogue: "Ask", DialogueProjected: true},
		Message{Ordinal: 1, Role: string(parser.RoleAssistant), Thinking: trace, ContentRendersThinking: true, Content: rendering + "\n" + answer,
			ToolCalls:   []ToolCall{{ToolUseID: "toolu_1", Name: "Read", InputJSON: `{"file_path":"/work/project/policy.go"}`}},
			ToolResults: []ToolResult{{ToolUseID: "toolu_1", ContentRaw: `"recorded output"`, ContentSize: 16}}},
		Message{Ordinal: 2, Role: string(parser.RoleAssistant), Content: plain},
		Message{Ordinal: 3, Role: string(parser.RoleAssistant), Thinking: "only a trace", ContentRendersThinking: true, Content: thinkingBlock("only a trace")},
		Message{Ordinal: 4, Role: string(parser.RoleUser), Content: "Ask again", Dialogue: "Ask again", DialogueProjected: true, Thinking: userTrace},
	)
	for _, route := range dialogueRoutes(t, conv) {
		t.Run(route.name, func(t *testing.T) {
			data := string(route.data)
			for _, forbidden := range []string{rendering + "\n" + answer, answer, userTrace} {
				if strings.Contains(data, forbidden) {
					t.Errorf("document leaked %q", forbidden)
				}
			}
			wroteResult := false
			for _, item := range route.items {
				if strings.Contains(item.Text, answer) {
					t.Errorf("item leaked %q: %+v", answer, item)
				}
				wroteResult = wroteResult || item.Kind == ItemToolResult
			}
			if !wroteResult || !strings.Contains(data, "toolu_1") || !strings.Contains(data, "recorded output") {
				t.Errorf("tool evidence missing")
			}
			wantTrace := route.traceShape != ""
			if strings.Contains(data, trace) != wantTrace || (wantTrace && !strings.Contains(data, route.traceShape)) {
				t.Errorf("trace presence/shape mismatch (want=%v shape=%q)", wantTrace, route.traceShape)
			}
			if loss := lossCount(t, route.losses, "unresolved_dialogue"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
				t.Errorf("unresolved_dialogue = %+v", loss)
			}
			if loss := lossCount(t, route.losses, "unprojected_dialogue"); loss.Count != 1 || loss.Disposition != DispositionCarriedWithCaveat {
				t.Errorf("unprojected_dialogue = %+v", loss)
			}
			wantRC, wantRD := 2, DispositionCarriedWithCaveat
			if !wantTrace {
				wantRC, wantRD = 3, DispositionOmitted
			}
			if loss := lossCount(t, route.losses, "reasoning_text"); loss.Count != wantRC || loss.Disposition != wantRD {
				t.Errorf("reasoning_text = %+v, want (%d, %q)", loss, wantRC, wantRD)
			}
			if wantTrace {
				if loss := lossCount(t, route.losses, "non_assistant_reasoning"); loss.Count != 1 || loss.Disposition != DispositionOmitted {
					t.Errorf("non_assistant_reasoning = %+v", loss)
				}
			}
		})
	}
}

func TestWhitespaceOnlyContentKeepsItsOwnCategory(t *testing.T) {
	const blank = "   "
	for _, tc := range []struct {
		name       string
		role       parser.RoleType
		piCategory string
	}{
		{"assistant", parser.RoleAssistant, "empty_assistant_messages"},
		{"user", parser.RoleUser, "empty_user_messages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := Message{Ordinal: 0, Role: string(tc.role), Content: blank}
			if got := dialogueOf(msg); got.State != dialogueFromContent || got.Text != blank {
				t.Fatalf("dialogueOf = (%q, %v)", got.Text, got.State)
			}
			for _, route := range dialogueRoutes(t, testConversation(msg)) {
				cat := "whitespace_only_dialogue"
				if route.name == "pi" {
					cat = tc.piCategory
				}
				if loss := lossCount(t, route.losses, cat); loss.Count != 1 || loss.Disposition != DispositionOmitted {
					t.Errorf("%s/%s = %+v", route.name, cat, loss)
				}
				for _, other := range []string{"unprojected_dialogue", "unresolved_dialogue"} {
					if loss := lossCount(t, route.losses, other); loss.Count != 0 {
						t.Errorf("%s/%s = %+v, want 0", route.name, other, loss)
					}
				}
				if len(route.items) != 0 {
					t.Errorf("%s wrote items for whitespace: %+v", route.name, route.items)
				}
			}
		})
	}
}
