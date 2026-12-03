package ccc

import (
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

// claudeCodeProvider is the provider label of the one source whose record semantics this increment
// characterizes (a Claude Code transcript), taken from the inherited registry so the label cannot drift
// from the parser's own name for it.
const claudeCodeProvider = string(parser.AgentClaude)

// claudeEnvelopeSubtypes are the source_subtype values the carried Claude reader gives the rows it
// builds from an IDE-context envelope (agentsview/internal/parser/claude.go): the standalone shape
// (classifyClaudeSystemMessage) and the row it splits out of a mixed entry
// (claudeIDEEnvelopeMessage), whose SourceUUID the reader derives from the entry's own. A row carrying
// one of them has no identity this binding attributes to a source record: whether the recorded uuid it
// shows is the reader's derived value or an entry's own cannot be told from the row, and no shape or
// suffix heuristic may change that. An upstream update that adds another envelope tag names it here
// (docs/upstream.md's update procedure).
var claudeEnvelopeSubtypes = map[string]struct{}{
	"ide_opened_file": {},
	"ide_selection":   {},
}

// callOccurrence names one recorded call occurrence by the identity the read recorded for the message
// the call travels on and the call's index in that message's own ToolCalls. A position in the
// document's message slice is deliberately not part of the name: a document may be reduced after the
// read, and an offset into a mutable slice would then name whatever record moved into that place.
type callOccurrence struct {
	MessageID string
	Call      int
}

// resultFacts is what the read established about one recorded result occurrence.
type resultFacts struct {
	// Call is the call occurrence the result's own recorded id names, and Linked says the read
	// established that answer: the id is non-empty, spelled exactly as the call records it, and exactly
	// one call occurrence in the read carries it. An id the read answered none for, one several calls
	// share, and one no carried call names leave it unestablished -- the read states no other link, and
	// none is inferred.
	Call   callOccurrence
	Linked bool
	// Status is the word the result's own status field states, and Stated says it states one. An
	// unrecorded status is not outcome evidence: it is never read as completion.
	Status string
	Stated bool
}

// callLink is the read's own answer for one recorded result id: the occurrence a unique carried call
// names, or no link.
type callLink struct {
	Call   callOccurrence
	Linked bool
}

// sourceBinding is the read->target seam's bound source representation: what the read itself established
// about one document's cross-record facts, materialised once per conversion by the keep-all pass
// (keepAll) over the document the read returned. It answers only for the one source this increment
// characterizes and only where the read states the fact; everything else is unestablished, permanently,
// and no per-dialect inference may be added here (docs/goals/0009b-source-binding.md, the root
// AGENTS.md's established-only rule).
//
// Every fact is bound to a source occurrence name -- a recorded identity, a recorded result id -- and
// never to a position in the document's message slice, so a caller that reduced the document after the
// read cannot turn an unestablished answer into an established one, and a subsequent conversion of a
// different document needs an explicit rebinding (a new keepAll) rather than reading stale answers
// (D2c). It is the writers' seam, handed to each route's conversion entry; nothing else reads it.
type sourceBinding struct {
	characterized bool
	// attributed holds the occurrence identities the read attributes to source records: every read
	// record with a recorded uuid that is not one of the rows the reader repackaged from an IDE-context
	// envelope (claudeEnvelopeSubtypes).
	attributed map[string]struct{}
	// onLine holds the subset of attributed identities the read selected on the source's own line; nil
	// when the read established no membership at all (no branch verdict, a fallback order, or a joined
	// read).
	onLine map[string]struct{}
	// links holds the read's answer per recorded result id.
	links map[string]callLink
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
	if !binding.characterized {
		return binding
	}
	binding.attributed = make(map[string]struct{}, len(conversation.Messages))
	for _, message := range conversation.Messages {
		if identity, attributed := attributedIdentity(message); attributed {
			binding.attributed[identity] = struct{}{}
		}
	}
	if branch := conversation.Branch; branch != nil && branch.Resolved && !branch.Joined {
		binding.onLine = make(map[string]struct{}, len(binding.attributed))
		for identity := range binding.attributed {
			binding.onLine[identity] = struct{}{}
		}
	}
	binding.links = make(map[string]callLink)
	counts := make(map[string]int)
	places := make(map[string]callOccurrence)
	for _, message := range conversation.Messages {
		for callIndex, call := range message.ToolCalls {
			if call.ToolUseID == "" {
				continue
			}
			counts[call.ToolUseID]++
			places[call.ToolUseID] = callOccurrence{MessageID: message.SourceUUID, Call: callIndex}
		}
	}
	for _, message := range conversation.Messages {
		for _, result := range message.ToolResults {
			if result.ToolUseID == "" {
				continue
			}
			if _, seen := binding.links[result.ToolUseID]; seen {
				continue
			}
			link := callLink{}
			if counts[result.ToolUseID] == 1 {
				link = callLink{Call: places[result.ToolUseID], Linked: true}
			}
			binding.links[result.ToolUseID] = link
		}
	}
	return binding
}

// attributedIdentity answers the occurrence identity one record names, and whether the read attributes
// it to the source's own record: the record carries a recorded uuid and is not one of the IDE-context
// envelope rows the reader repackages (a row whose derived uuid the read does not mark, so neither it
// nor a standalone envelope whose recorded uuid spells the derived value can be told apart).
func attributedIdentity(message Message) (string, bool) {
	if message.SourceUUID == "" {
		return "", false
	}
	if _, envelope := claudeEnvelopeSubtypes[message.SourceSubtype]; envelope {
		return "", false
	}
	return message.SourceUUID, true
}

// occurrenceIdentity answers the occurrence identity one record names, and whether the read attributed
// it to the source's own record. A row the read never attributed -- a replacement row a caller added, a
// row the read repackaged, a record with no recorded uuid -- stays unestablished.
func (b sourceBinding) occurrenceIdentity(message Message) (string, bool) {
	if _, attributed := b.attributed[message.SourceUUID]; !attributed {
		return "", false
	}
	return message.SourceUUID, true
}

// onSourceLine answers whether one record stands on the source's own selected line, and whether the
// read established that answer at all. Membership is established only for an attributed record the read
// selected -- never for a replacement row, a record a fallback ordered, or a joined member.
func (b sourceBinding) onSourceLine(message Message) (bool, bool) {
	if _, selected := b.onLine[message.SourceUUID]; !selected {
		return false, false
	}
	return true, true
}

// resolveResult answers what the read established about one recorded result occurrence: the call
// occurrence its own recorded id names (where exactly one call in the read carries that id) and the
// lifecycle state its own status field states (where it states one). The link is the answer keepAll
// materialised over the read -- never a recount over the document handed, which a caller may have
// reduced to one of two same-id calls.
func (b sourceBinding) resolveResult(result ToolResult) resultFacts {
	if !b.characterized {
		return resultFacts{}
	}
	facts := resultFacts{Status: result.Status, Stated: result.Status != ""}
	if result.ToolUseID == "" {
		return facts
	}
	if link, answered := b.links[result.ToolUseID]; answered {
		facts.Call, facts.Linked = link.Call, link.Linked
	}
	return facts
}
