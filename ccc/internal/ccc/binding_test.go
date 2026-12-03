package ccc

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.kenn.io/agentsview/internal/parser"
)

// The binding's own tests (0009b's T2-T6, T9). The crafted transcripts drive the *inherited* reader,
// which is the document a conversion really receives: a hand-built Conversation would not exercise the
// reader's own projection (the IDE-envelope split, the DAG/linear verdict, the sub-agent join).
//
// The two active-line arms are two inputs whose projected message graph is the same while the reader's
// verdict differs -- one root whose parents all resolve (a DAG walk), and the same transcript with a
// second, hidden isMeta root (which forces parseLinear; agentsview/internal/parser/claude.go's root
// count). A binding that re-read the projected graph alone could not answer them differently, which is
// what the pair pins.

const craftedClaudeSession = "11111111-2222-4333-8444-555555555555"

// craftedClaudeEnvelopeUUID is the root entry's own uuid; the reader derives "<it>:ide-context" for the
// hidden envelope row it splits out.
const craftedClaudeEnvelopeUUID = "uuuuuuuu-0000-4000-8000-000000000001"

func craftedClaudeLine(line string) string {
	return line + "\n"
}

// craftedClaudeEnvelopeEntry is the root entry: an IDE envelope followed by the real prompt, so the
// reader splits it into a derived hidden row plus the prompt under the entry's own identity.
func craftedClaudeEnvelopeEntry() string {
	return craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"<ide_opened_file>The user opened /work/project/README.md.</ide_opened_file>\nExplain this file."},"sessionId":"` +
		craftedClaudeSession + `","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"` +
		craftedClaudeEnvelopeUUID + `","parentUuid":""}`)
}

func craftedClaudeAnswerEntry() string {
	return craftedClaudeLine(`{"message":{"content":[{"text":"The README describes the service.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:00:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-000000000002","parentUuid":"` +
		craftedClaudeEnvelopeUUID + `"}`)
}

// craftedClaudeHiddenRootEntry is a second root the reader counts and then drops: isMeta entries
// participate in the root count but produce no message, so adding it forces parseLinear while leaving
// the projected message graph unchanged.
func craftedClaudeHiddenRootEntry() string {
	return craftedClaudeHiddenRootEntryAt(craftedClaudeSession, "2026-05-05T09:59:59.000Z")
}

// craftedClaudeHiddenRootEntryAt is the hidden root at a chosen instant: the join guard orders members by
// their own recorded start, and an entry's timestamp counts toward it whether or not it yields a message.
func craftedClaudeHiddenRootEntryAt(session, stamp string) string {
	return craftedClaudeLine(`{"isMeta":true,"message":{"content":"a hidden notice"},"sessionId":"` +
		session + `","timestamp":"` + stamp + `","type":"user","version":"1.0.30","uuid":"uuuuuuuu-0000-4000-8000-000000000000","parentUuid":""}`)
}

// readCraftedClaude writes the given transcripts under a throw-away Claude source root and reads one
// session id back through the inherited reader.
func readCraftedClaude(t *testing.T, id string, files map[string]string) Conversation {
	t.Helper()
	root := t.TempDir()
	for relative, content := range files {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("creating %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("writing %s: %v", path, err)
		}
	}
	cfg := fixtureConfig(t)
	cfg.AgentDirs[parser.AgentClaude] = []string{root}
	conversation, err := NewSourceReader(cfg).Read(context.Background(), Ref{Provider: "claude", ID: id})
	if err != nil {
		t.Fatalf("reading claude:%s from the crafted root: %v", id, err)
	}
	return conversation
}

func craftedClaudeDagFiles() map[string]string {
	return map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	}
}

// TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished is T2: on a resolvable
// DAG read, the real prompt's identity and membership are established, and the reader-synthesized
// envelope row -- whose identity the read derived -- is unestablished in both.
func TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	if conversation.Branch == nil || !conversation.Branch.Resolved || conversation.Branch.Joined {
		t.Fatalf("the crafted DAG read's branch answer = %+v, want resolved and not joined", conversation.Branch)
	}
	if len(conversation.Messages) != 3 {
		t.Fatalf("the read produced %d message(s), want 3 (hidden envelope row, prompt, answer)", len(conversation.Messages))
	}
	binding := keepAll(conversation)
	hidden, prompt, answer := conversation.Messages[0], conversation.Messages[1], conversation.Messages[2]
	if !hidden.IsSystem {
		t.Fatalf("the synthesized envelope row is not marked system-injected: %+v", hidden)
	}
	if id, established := binding.occurrenceIdentity(hidden); established {
		t.Errorf("the synthesized row's identity is established as %q, want unestablished", id)
	}
	if _, established := binding.onSourceLine(hidden); established {
		t.Errorf("the synthesized row's membership is established, want unestablished")
	}
	if id, established := binding.occurrenceIdentity(prompt); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("the prompt's identity = %q (established %v), want the entry's own uuid %q", id, established, craftedClaudeEnvelopeUUID)
	}
	if onLine, established := binding.onSourceLine(prompt); !established || !onLine {
		t.Errorf("the prompt's membership = (%v established %v), want it established on the selected line", onLine, established)
	}
	if onLine, established := binding.onSourceLine(answer); !established || !onLine {
		t.Errorf("the answer's membership = (%v established %v), want it established on the selected line", onLine, established)
	}
}

// TestBindingLeavesAFallbackReadsMembershipUnestablished is T3: the same projected message graph, read
// through parseLinear because a hidden second root does not resolve the branch, leaves every record's
// membership unestablished -- while the graph itself is byte-for-byte the DAG arm's.
func TestBindingLeavesAFallbackReadsMembershipUnestablished(t *testing.T) {
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	fallback := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": craftedClaudeHiddenRootEntry() + craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry(),
	})
	if fallback.Branch == nil || fallback.Branch.Resolved {
		t.Fatalf("the fallback read's branch answer = %+v, want the reader's own fallback verdict", fallback.Branch)
	}
	if len(fallback.Messages) != len(dag.Messages) {
		t.Fatalf("the fallback read produced %d message(s), the DAG arm %d: the projected graphs differ", len(fallback.Messages), len(dag.Messages))
	}
	for index := range dag.Messages {
		if dag.Messages[index].SourceUUID != fallback.Messages[index].SourceUUID ||
			dag.Messages[index].SourceParentUUID != fallback.Messages[index].SourceParentUUID ||
			dag.Messages[index].Content != fallback.Messages[index].Content {
			t.Fatalf("message %d differs between the arms (DAG %+v, fallback %+v): the pair would not "+
				"discriminate a binding that re-reads the projected graph", index, dag.Messages[index], fallback.Messages[index])
		}
	}
	binding := keepAll(fallback)
	for index, message := range fallback.Messages {
		if _, established := binding.onSourceLine(message); established {
			t.Errorf("message %d of a fallback read has an established membership, want unestablished", index)
		}
	}
}

// TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts is T4: when the reader joins a DAG-parsed
// head with a linear-parsed companion, the head's verdict is recorded but is no verdict for the joined
// records, so no member's membership is established. Without the companion the same head establishes
// its line, which is the pair's control arm.
func TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts(t *testing.T) {
	const head = "agent-joined-0001"
	headLines := craftedClaudeEnvelopeEntry() + craftedClaudeAnswerEntry()
	companionLines := craftedClaudeHiddenRootEntryAt(head, "2026-05-05T10:01:00.000Z") +
		craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"A follow-up run."},"sessionId":"`+head+`","timestamp":"2026-05-05T10:01:00.000Z","type":"user","version":"1.0.30","uuid":"uuuuuuuu-0000-4000-8000-000000000003","parentUuid":""}`) +
		craftedClaudeLine(`{"message":{"content":[{"text":"Continuing where the last run stopped.","type":"text"}],"model":"claude-sonnet-4-5"},"timestamp":"2026-05-05T10:01:03.000Z","type":"assistant","uuid":"uuuuuuuu-0000-4000-8000-000000000004","parentUuid":"uuuuuuuu-0000-4000-8000-000000000003"}`)
	headOnly := readCraftedClaude(t, head, map[string]string{
		"-work-project/aaa-parent/subagents/" + head + ".jsonl": headLines,
	})
	joined := readCraftedClaude(t, head, map[string]string{
		"-work-project/aaa-parent/subagents/" + head + ".jsonl": headLines,
		"-work-project/bbb-parent/subagents/" + head + ".jsonl": companionLines,
	})
	if joined.Branch == nil || !joined.Branch.Resolved || !joined.Branch.Joined {
		t.Fatalf("the joined read's branch answer = %+v, want the head's resolved verdict marked joined", joined.Branch)
	}
	if len(joined.Messages) <= len(headOnly.Messages) {
		t.Fatalf("the joined read holds no companion messages: %d message(s)", len(joined.Messages))
	}
	binding := keepAll(joined)
	for index, message := range joined.Messages {
		if _, established := binding.onSourceLine(message); established {
			t.Errorf("joined message %d has an established membership, want unestablished (the head's "+
				"verdict is no per-member verdict)", index)
		}
	}
	if headOnly.Branch == nil || !headOnly.Branch.Resolved || headOnly.Branch.Joined {
		t.Fatalf("the unjoined head's branch answer = %+v, want resolved and not joined", headOnly.Branch)
	}
	control := keepAll(headOnly)
	if onLine, established := control.onSourceLine(headOnly.Messages[1]); !established || !onLine {
		t.Errorf("the unjoined head's prompt membership = (%v established %v), want established", onLine, established)
	}
}

// TestBindingCarriesNoIdentityOriginForSynthesizedRows is T5: the derived IDE-envelope row and the two
// indistinguishable envelope rows -- one whose recorded uuid is the entry's own, one whose recorded uuid
// is spelled exactly like the derived value -- are all unestablished as to identity and membership. No
// suffix or shape heuristic can answer them differently, and each arm would catch one that tried.
func TestBindingCarriesNoIdentityOriginForSynthesizedRows(t *testing.T) {
	envelopeText := "<ide_opened_file>The user opened /work/project/README.md.</ide_opened_file>"
	standalone := func(uuid string) string {
		return craftedClaudeLine(`{"cwd":"/work/project","message":{"content":"` + envelopeText + `"},"sessionId":"` +
			craftedClaudeSession + `","timestamp":"2026-05-05T10:00:00.000Z","type":"user","version":"1.0.30","uuid":"` +
			uuid + `","parentUuid":""}`)
	}
	dag := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	derived := dag.Messages[0]
	plain := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": standalone("uuuuuuuu-0000-4000-8000-00000000000b"),
	})
	matching := readCraftedClaude(t, craftedClaudeSession, map[string]string{
		"-work-project/" + craftedClaudeSession + ".jsonl": standalone(craftedClaudeEnvelopeUUID + ":ide-context"),
	})
	if len(plain.Messages) != 1 || len(matching.Messages) != 1 {
		t.Fatalf("the standalone arms produced %d and %d message(s), want one each",
			len(plain.Messages), len(matching.Messages))
	}
	if matching.Messages[0].SourceUUID != derived.SourceUUID {
		t.Fatalf("the pair is not indistinguishable: the derived row's uuid is %q, the recorded one %q",
			derived.SourceUUID, matching.Messages[0].SourceUUID)
	}
	for name, row := range map[string]Message{
		"the derived envelope row":                             derived,
		"a standalone envelope with its own uuid":              plain.Messages[0],
		"a standalone envelope spelled like the derived value": matching.Messages[0],
	} {
		if !row.IsSystem {
			t.Errorf("%s is not marked system-injected: %+v", name, row)
			continue
		}
		binding := keepAll(Conversation{Source: SourceIdentity{Provider: claudeCodeProvider}, Branch: &BranchRead{Resolved: true}})
		if id, established := binding.occurrenceIdentity(row); established {
			t.Errorf("%s: identity established as %q, want unestablished", name, id)
		}
		if _, established := binding.onSourceLine(row); established {
			t.Errorf("%s: membership established, want unestablished", name)
		}
	}
	if id, established := keepAll(dag).occurrenceIdentity(dag.Messages[1]); !established || id != craftedClaudeEnvelopeUUID {
		t.Errorf("the prompt beside the derived row lost its established identity (%q, %v)", id, established)
	}
}

// TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses is T6, positive arm first: over an
// inherited Claude read, the exact call occurrence a result belongs to is carried, and an explicit
// `errored` status is preserved. The negative arms then show that removing, duplicating or
// un-recording an id or a status never yields an established link or a stated outcome.
func TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses(t *testing.T) {
	conversation := readFixtureConversation(t, claudeToolingFixtureRef)
	binding := keepAll(conversation)
	erroredID, cleanID := "toolu_01Tooling00000000000000002", "toolu_01Tooling00000000000000001"
	errored := resultWithID(t, conversation.Messages, erroredID)
	facts := binding.resolveResult(conversation.Messages, errored)
	if !facts.Linked {
		t.Fatalf("the errored result's call link is unestablished")
	}
	if want := occurrenceOfCall(t, conversation.Messages, erroredID); facts.Call != want {
		t.Errorf("the errored result links to %+v, want the exact call occurrence %+v", facts.Call, want)
	}
	if !facts.Stated || facts.Status != "errored" {
		t.Errorf("the errored result's lifecycle = (%q stated %v), want the recorded word %q", facts.Status, facts.Stated, "errored")
	}
	clean := binding.resolveResult(conversation.Messages, resultWithID(t, conversation.Messages, cleanID))
	if !clean.Linked {
		t.Fatalf("the clean result's call link is unestablished")
	}
	if want := occurrenceOfCall(t, conversation.Messages, cleanID); clean.Call != want {
		t.Errorf("the clean result links to %+v, want %+v", clean.Call, want)
	}
	if clean.Stated {
		t.Errorf("the clean result's empty status field is stated as %q, want unestablished (nothing recorded)", clean.Status)
	}

	pair := func() []Message {
		return []Message{
			{Ordinal: 0, Role: "assistant", SourceUUID: "a1",
				ToolCalls: []ToolCall{{ToolUseID: "toolu_x", Name: "Read"}}},
			{Ordinal: 1, Role: "user", SourceUUID: "r2",
				ToolResults: []ToolResult{{ToolUseID: "toolu_x", Status: "errored", ContentRaw: "boom"}}},
		}
	}
	link := func(messages []Message, result ToolResult) resultFacts {
		return keepAll(Conversation{Source: SourceIdentity{Provider: claudeCodeProvider}, Messages: messages}).
			resolveResult(messages, result)
	}
	baseline := pair()
	if facts := link(baseline, baseline[1].ToolResults[0]); !facts.Linked || facts.Call != (callOccurrence{message: 0, call: 0}) {
		t.Fatalf("the baseline pair's link = %+v, want the call at {0 0}", facts)
	}
	withoutID := pair()
	withoutID[1].ToolResults[0].ToolUseID = ""
	if facts := link(withoutID, withoutID[1].ToolResults[0]); facts.Linked {
		t.Errorf("a result with no recorded id linked to %+v, want unestablished", facts.Call)
	}
	duplicated := pair()
	duplicated[0].ToolCalls = append(duplicated[0].ToolCalls, ToolCall{ToolUseID: "toolu_x", Name: "Grep"})
	if facts := link(duplicated, duplicated[1].ToolResults[0]); facts.Linked {
		t.Errorf("a result whose id two calls share linked to %+v, want unestablished", facts.Call)
	}
	unknown := pair()
	unknown[1].ToolResults[0].ToolUseID = "toolu_elsewhere"
	if facts := link(unknown, unknown[1].ToolResults[0]); facts.Linked {
		t.Errorf("a result naming no carried call linked to %+v, want unestablished", facts.Call)
	}
	unstated := pair()
	unstated[1].ToolResults[0].Status = ""
	if facts := link(unstated, unstated[1].ToolResults[0]); facts.Stated {
		t.Errorf("a result with no recorded status states %q, want unestablished", facts.Status)
	}
	otherDialect := pair()
	otherBinding := keepAll(Conversation{Source: SourceIdentity{Provider: "pi"}, Messages: otherDialect})
	if facts := otherBinding.resolveResult(otherDialect, otherDialect[1].ToolResults[0]); facts.Linked || facts.Stated {
		t.Errorf("a provider dialect this increment does not characterize answered %+v, want unestablished", facts)
	}
}

// TestBindingAnswersOverTheDocumentItWasHanded is T9: no per-slice-index answer set is cached beside
// the document, so a mutation after the read is answered from the mutated document -- a stale identity
// or membership would be the defect this pins -- and a truncated document cannot panic a query or a
// writer.
func TestBindingAnswersOverTheDocumentItWasHanded(t *testing.T) {
	conversation := readCraftedClaude(t, craftedClaudeSession, craftedClaudeDagFiles())
	binding := keepAll(conversation)
	prompt := conversation.Messages[1]
	if _, established := binding.occurrenceIdentity(prompt); !established {
		t.Fatalf("the prompt has no established identity before the mutation")
	}
	mutated := conversation
	mutated.Messages = append([]Message(nil), conversation.Messages...)
	mutated.Messages[1].SourceUUID = ""
	if id, established := binding.occurrenceIdentity(mutated.Messages[1]); established {
		t.Errorf("after the identity was cleared the binding answers %q (established), want unestablished", id)
	}
	if _, established := binding.onSourceLine(mutated.Messages[1]); established {
		t.Errorf("after the identity was cleared the binding still establishes the membership")
	}
	truncated := conversation
	truncated.Messages = append([]Message(nil), conversation.Messages[:1]...)
	for index, message := range truncated.Messages {
		if _, established := binding.onSourceLine(message); established {
			t.Errorf("truncated message %d's membership is established, want unestablished", index)
		}
	}
	if _, err := ConvertToCodexRollout(truncated, CodexTargetOptions{Now: keepAllProbeAt(0)}); err != nil {
		t.Fatalf("converting the mutated document: %v", err)
	}
}

func occurrenceOfCall(t *testing.T, messages []Message, id string) callOccurrence {
	t.Helper()
	found, count := callOccurrence{}, 0
	for messageIndex, message := range messages {
		for callIndex, call := range message.ToolCalls {
			if call.ToolUseID == id {
				found, count = callOccurrence{message: messageIndex, call: callIndex}, count+1
			}
		}
	}
	if count == 0 {
		t.Fatalf("no call carries id %q", id)
	}
	return found
}

func resultWithID(t *testing.T, messages []Message, id string) ToolResult {
	t.Helper()
	for _, message := range messages {
		for _, result := range message.ToolResults {
			if result.ToolUseID == id {
				return result
			}
		}
	}
	t.Fatalf("no result carries id %q", id)
	return ToolResult{}
}
