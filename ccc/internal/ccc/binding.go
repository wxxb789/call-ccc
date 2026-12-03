package ccc

import (
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// claudeCodeProvider is the provider label of the one source whose record semantics this increment
// characterizes (a Claude Code transcript), taken from the inherited registry so the label cannot drift
// from the parser's own name for it.
const claudeCodeProvider = string(parser.AgentClaude)

// callOccurrence names one recorded call occurrence by its place in the document the answer was asked
// over: the message it travels on, and its index in that message's own ToolCalls. A place identifies an
// occurrence even where the source recorded no id for it.
type callOccurrence struct {
	message int
	call    int
}

// resultFacts is what the read established about one recorded result occurrence.
type resultFacts struct {
	// Call is the call occurrence the result's own recorded id names, and Linked says that answer was
	// established: the id is non-empty, spelled exactly as the call records it, and exactly one call
	// occurrence carries it. An id the read answered none for, one several calls share, and one no
	// carried call names leave it unestablished -- the read states no other link, and none is inferred.
	Call   callOccurrence
	Linked bool
	// Status is the word the result's own status field states, and Stated says it states one. An
	// unrecorded status is not outcome evidence: it is never read as completion.
	Status string
	Stated bool
}

// sourceBinding is the read->target seam's bound source representation: what the read itself established
// about one document's cross-record facts, materialised once per conversion by the keep-all pass
// (keepAll). It answers only for the one source this increment characterizes and only where the read
// states the fact; everything else is unestablished, permanently, and no per-dialect inference may be
// added here (docs/goals/0009b-source-binding.md, the root AGENTS.md's established-only rule).
//
// The binding holds no per-record answers: every query takes the record (or the document) it answers
// over, so a caller that mutates a document after a read cannot make a writer panic or read a stale
// answer (D2c). It is the writers' seam, handed to each route's conversion entry; nothing else reads it.
type sourceBinding struct {
	characterized bool
	resolved      bool
	joined        bool
}

// keepAll is the pass every conversion runs between the read and its target writer. As this increment
// defines it, it keeps every record and materialises the binding -- the read's own answers, which the
// route's conversion entry receives beside the document. It changes nothing else: an unflagged
// conversion's bytes are the writer's own, and the writer's line lowering (route_shared.go's
// unflaggedLoweredLine) is not consulted here.
func keepAll(conversation Conversation) sourceBinding {
	binding := sourceBinding{
		characterized: strings.EqualFold(strings.TrimSpace(conversation.Source.Provider), claudeCodeProvider),
	}
	if branch := conversation.Branch; branch != nil {
		binding.resolved = branch.Resolved
		binding.joined = branch.Joined
	}
	return binding
}

// occurrenceIdentity answers the occurrence identity one record names, and whether the read attributed it
// to the source's own record. A row the reader flagged as system-injected is not attributed: the reader
// repackages such rows, and the one measured case -- the IDE-context envelope split -- writes a derived
// SourceUUID whose origin the read does not mark, so neither the derived row nor a standalone envelope
// whose recorded UUID equals it can be told apart; both stay unestablished, and no shape or suffix
// heuristic may change that.
func (b sourceBinding) occurrenceIdentity(message Message) (string, bool) {
	if !b.characterized || message.IsSystem {
		return "", false
	}
	if message.SourceUUID == "" {
		return "", false
	}
	return message.SourceUUID, true
}

// onSourceLine answers whether one record stands on the source's own selected line, and whether the read
// established that answer at all. Membership is established only for a read that resolved the branch
// (never for one that fell back to the source's file order), whose records are all its own (never for a
// joined read, where the head's verdict is no verdict for the appended members), and for a record whose
// identity the read attributes to the source -- a record with no attributed identity has no attributed
// place on the line either.
func (b sourceBinding) onSourceLine(message Message) (bool, bool) {
	if !b.characterized || !b.resolved || b.joined {
		return false, false
	}
	if _, attributed := b.occurrenceIdentity(message); !attributed {
		return false, false
	}
	return true, true
}

// resolveResult answers what the read established about one recorded result occurrence: the call
// occurrence its own recorded id names (where exactly one call carries that id) and the lifecycle state
// its own status field states (where it states one). It answers over the document it is handed, so a
// caller that mutated the document since the read gets the mutated document's answers.
func (b sourceBinding) resolveResult(messages []Message, result ToolResult) resultFacts {
	if !b.characterized {
		return resultFacts{}
	}
	facts := resultFacts{Status: result.Status, Stated: result.Status != ""}
	if result.ToolUseID == "" {
		return facts
	}
	found, count := callOccurrence{message: -1, call: -1}, 0
	for messageIndex, message := range messages {
		for callIndex, call := range message.ToolCalls {
			if call.ToolUseID == result.ToolUseID {
				found, count = callOccurrence{message: messageIndex, call: callIndex}, count+1
			}
		}
	}
	if count == 1 {
		facts.Call, facts.Linked = found, true
	}
	return facts
}
