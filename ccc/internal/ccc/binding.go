package ccc

import (
	"strings"
)

// callOccurrence names one recorded tool call by its place in a document: the message it travels on and
// its index in that message's own ToolCalls. A place identifies an occurrence even where the source
// recorded no id for it, which a recorded id cannot: two id-less calls are two calls.
type callOccurrence struct {
	message int
	call    int
}

// resultOccurrence names one recorded tool result the same way, by its place in Messages.
type resultOccurrence struct {
	message int
	result  int
}

// callFinality is what the read established about one call's outcome before any cut: `unknown-undischarged`
// is the absence of outcome evidence and is kept apart from `in-progress`.
type callFinality string

const (
	callFinalityCompleted   callFinality = "completed"
	callFinalityFailed      callFinality = "failed"
	callFinalityInProgress  callFinality = "in-progress"
	callFinalityInterrupted callFinality = "interrupted"
	callFinalityUnknown     callFinality = "unknown-undischarged"
)

// boundPairing is the read's own answer about a recorded result's owner: either the call occurrence the
// read pairs the result with, or the read's own statement that it cannot establish one (an id-less
// result with no recorded attachment, an id several calls share, or one naming a call this read does not
// hold). The unknown state is carried rather than omitted, so a consumer can tell "the read answered no
// owner" from "this occurrence was left out".
type boundPairing string

const (
	pairingEstablished boundPairing = "established"
	pairingUnknown     boundPairing = "unknown"
)

// boundCall is one recorded call occurrence: the call's own recorded id (empty where it recorded none)
// and the finality the read established for it.
type boundCall struct {
	id       string
	finality callFinality
}

// boundResult is one recorded result occurrence: the result's own recorded id, the pairing the read
// established (or its absence), and whether the result's recorded status states an outcome rather than
// the progress a read streams while a call is still executing.
type boundResult struct {
	id            string
	pairing       boundPairing
	call          callOccurrence
	statesOutcome bool
}

// boundLine is the read's own line answers, one per record. unresolved counts the places the walk took
// for a relation the read did not establish, which the writers report (unresolved_source_parents); a
// reduced document must not re-count them. assumed marks, per record, whether the walk reached the
// record with a fallback step on its path -- a record the walk stepped from whose relation the read did
// not record (none, or one this read does not hold) -- so a selector reads holds beside it and does not
// take a membership this conversion's fallback produced for the read's own answer.
type boundLine struct {
	holds      []bool
	inactive   []bool
	assumed    []bool
	unresolved int
}

// SourceBinding is the read's materialisation of one document's cross-record facts, total over the
// document: every record has a line answer, and every recorded call and result occurrence has an entry,
// with the read's *unknown* answer carried explicitly where it cannot establish one. It is keyed to the
// positions of the document it was taken over, so a consumer reads an answer by the place it is walking.
type SourceBinding struct {
	line    boundLine
	calls   map[callOccurrence]boundCall
	results map[resultOccurrence]boundResult
}

// bindSource is the one pass that materialises a document's binding. It answers only what the document
// itself holds: a relation the read did not record (a parent outside the read, an id no call occurrence
// carries or several share) is answered as unknown or unresolved, never guessed.
func bindSource(messages []Message, provider string) *SourceBinding {
	byIdentity := sourceIdentityIndex(messages)
	binding := &SourceBinding{
		line:    bindLine(messages, provider, byIdentity),
		calls:   make(map[callOccurrence]boundCall),
		results: make(map[resultOccurrence]boundResult),
	}
	bindPairings(messages, binding, byIdentity)
	bindFinalities(messages, binding)
	return binding
}

// sourceIdentityIndex answers each recorded identity's first occurrence: a reused id later in file order
// cannot override the relation that named it.
func sourceIdentityIndex(messages []Message) map[string]int {
	byIdentity := make(map[string]int, len(messages))
	for index, message := range messages {
		if id := strings.TrimSpace(message.SourceUUID); id != "" {
			if _, seen := byIdentity[id]; !seen {
				byIdentity[id] = index
			}
		}
	}
	return byIdentity
}

// bindLine answers the line rule's own questions over a document: the walk from the read's last record,
// with each step taken by the writers' rule (sourceLineParent). A record the read answered no identity
// for is never marked inactive — the read recorded no place for it, and omitting evidence on a relation
// the read did not give is what the report exists to prevent — while the walk's own membership answer
// (holds) is carried for every record, a reduction having no other way to ask it, and a membership the
// walk reached after a fallback step is carried apart (assumed) so a selector is not handed this
// conversion's fallback as the read's answer.
func bindLine(messages []Message, provider string, byIdentity map[string]int) boundLine {
	line := boundLine{
		holds:    make([]bool, len(messages)),
		inactive: make([]bool, len(messages)),
		assumed:  make([]bool, len(messages)),
	}
	fallback := false
	for cursor := len(messages) - 1; cursor >= 0; {
		if line.holds[cursor] {
			break
		}
		line.holds[cursor] = true
		line.assumed[cursor] = fallback
		next, counted, steppedBack := sourceLineParent(messages, byIdentity, cursor, projectedParentProvider(provider))
		if counted {
			line.unresolved++
		}
		if steppedBack {
			fallback = true
		}
		if next >= cursor {
			break
		}
		cursor = next
	}
	for index, message := range messages {
		line.inactive[index] = strings.TrimSpace(message.SourceUUID) != "" && !line.holds[index]
	}
	return line
}

// sourceLineParent answers the record a walk from index hangs off, by the writers' own rule, and how the
// place was answered: counted is true where the place is this conversion's rather than one the read's
// own answer named (the callers report those places as unresolved_source_parents), and fallback is true
// for the narrower kind -- the record before it, taken where the read answered no relation or named one
// this read does not hold. The projection step is the read's own projected relation, so it raises
// counted alone; a fallback raises both, and bindLine carries its consequence per record (assumed).
func sourceLineParent(messages []Message, byIdentity map[string]int, index int, projected bool) (int, bool, bool) {
	parent := strings.TrimSpace(messages[index].SourceParentUUID)
	previous := index - 1
	if parent == "" {
		answered := strings.TrimSpace(messages[index].SourceUUID) != "" && index > 0
		return previous, answered, answered
	}
	if projected {
		if at, ok := sourceToolResultBefore(messages, index, parent); ok {
			return at, true, false
		}
	}
	if at, ok := byIdentity[parent]; ok && at < index {
		return at, false, false
	}
	return previous, true, true
}

// sourceToolResultBefore answers the record a tool-result step stands for (toolResultCarrierRecord): the
// writers' own projection rule, so it is consulted only where the read may project. An exact read's answer
// names the record it means, and chaining through the nearest result there would place the record under a
// branch the source did not record.
func sourceToolResultBefore(messages []Message, index int, parent string) (int, bool) {
	for at := index - 1; at >= 0; at-- {
		if len(messages[at].ToolResults) > 0 && toolResultCarrierRecord(messages[at]) == parent {
			return at, true
		}
	}
	return 0, false
}

// bindPairings materialises the read's own pairing at occurrence granularity: the id the source recorded
// on every call and result, exactly as recorded, and the call occurrence each result's own recorded
// relations name where they do. A result the read recorded as an event on a call is paired with that
// call first, id or none; then the result's ancestry -- its own message, then the records it hangs off --
// where a message carries the id on exactly one call; then the id's only occurrence in the document,
// where there is one and it stands at or before the result. A repeated id is not a link by file order
// (which occurrence answered is not recorded), and a result naming no id and no attached call, or one
// naming a call this read does not hold, is answered as unknown.
func bindPairings(messages []Message, binding *SourceBinding, byIdentity map[string]int) {
	callsNamed := func(index int, id string) []callOccurrence {
		var found []callOccurrence
		for callIndex, call := range messages[index].ToolCalls {
			if call.ToolUseID == id {
				found = append(found, callOccurrence{message: index, call: callIndex})
			}
		}
		return found
	}
	// ancestryCall answers the call the result's own recorded ancestry names: the nearest record on the
	// walk up from the result's message that carries the id on exactly one of its calls. A message that
	// carries the id on more than one call cannot say which answered, and the walk stops there rather
	// than reaching for a further ancestor's occurrence.
	ancestryCall := func(index int, id string) (callOccurrence, bool) {
		at := index
		for steps := 0; steps <= len(messages); steps++ {
			if found := callsNamed(at, id); len(found) > 0 {
				if len(found) == 1 {
					return found[0], true
				}
				return callOccurrence{}, false
			}
			parent := strings.TrimSpace(messages[at].SourceParentUUID)
			if parent == "" {
				return callOccurrence{}, false
			}
			next, ok := byIdentity[parent]
			if !ok || next >= at {
				return callOccurrence{}, false
			}
			at = next
		}
		return callOccurrence{}, false
	}
	occurrences := make(map[string][]callOccurrence)
	for index, message := range messages {
		for callIndex, call := range message.ToolCalls {
			place := callOccurrence{message: index, call: callIndex}
			binding.calls[place] = boundCall{id: call.ToolUseID}
			occurrences[call.ToolUseID] = append(occurrences[call.ToolUseID], place)
		}
	}
	for index, message := range messages {
		for resultIndex, result := range message.ToolResults {
			place := resultOccurrence{message: index, result: resultIndex}
			answer := boundResult{id: result.ToolUseID, pairing: pairingUnknown,
				statesOutcome: resultStatesAnOutcome(result.Status)}
			switch {
			case result.attachedCall != nil && *result.attachedCall >= 0 &&
				*result.attachedCall < len(message.ToolCalls):
				answer.pairing = pairingEstablished
				answer.call = callOccurrence{message: index, call: *result.attachedCall}
			case result.ToolUseID != "":
				if call, ok := ancestryCall(index, result.ToolUseID); ok {
					answer.pairing, answer.call = pairingEstablished, call
				} else if found := occurrences[result.ToolUseID]; len(found) == 1 &&
					found[0].message <= index {
					answer.pairing, answer.call = pairingEstablished, found[0]
				}
			}
			binding.results[place] = answer
		}
	}
}

// bindFinalities answers every call occurrence's finality, in the document's own read order rather than
// by ranging the pairing map: a call the read answered more than once (an errored result and a later
// completion) takes the outcome of the last result the read recorded. A progress event beside the
// archive's derived summary leaves the call in-progress, because the summary is a view of that event and
// not an outcome recorded beside it; a summary with no paired event of its own states no outcome either
// -- the archive cannot distinguish a success from a failure or an interruption there -- so its call is
// carried as unknown-undischarged and the summary remains its own evidence on the call.
func bindFinalities(messages []Message, binding *SourceBinding) {
	events := make(map[callOccurrence][]ToolResult)
	for index, message := range messages {
		for resultIndex, result := range message.ToolResults {
			place := resultOccurrence{message: index, result: resultIndex}
			if call, ok := binding.owner(place); ok {
				events[call] = append(events[call], result)
			}
		}
	}
	for index, message := range messages {
		for callIndex := range message.ToolCalls {
			place := callOccurrence{message: index, call: callIndex}
			entry := binding.calls[place]
			outcome := callFinality("")
			progress := false
			for _, result := range events[place] {
				if !resultStatesAnOutcome(result.Status) {
					progress = true
					continue
				}
				outcome = finalityOfStatus(result.Status)
			}
			switch {
			case outcome != "":
				entry.finality = outcome
			case progress:
				entry.finality = callFinalityInProgress
			default:
				entry.finality = callFinalityUnknown
			}
			binding.calls[place] = entry
		}
	}
}

// finalityOfStatus maps one recorded result's own status word onto the finality vocabulary. The words
// are the inherited readers' own: a word naming an error is a failure, a word naming a cancellation is
// an interruption, and `completed` and no status word at all -- a result the readers record with no error
// marker, Claude's `is_error` absent or false and the Codex `function_call_output` among them -- are
// completions. Any other word -- a refusal like Poolside's `denied`, a provider's own word -- names an
// outcome this build cannot classify; it is carried as the read's not-established answer rather than
// guessed into a family, and a target's own completed mapping for such a word belongs to its lowering
// (0009d), not to the read's materialised fact.
func finalityOfStatus(status string) callFinality {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "":
		return callFinalityCompleted
	case "errored", "error", "failed", "failure":
		return callFinalityFailed
	case "interrupted", "cancelled", "canceled", "aborted":
		return callFinalityInterrupted
	default:
		return callFinalityUnknown
	}
}

// resultStatesAnOutcome answers whether one recorded result occurrence states an outcome, as opposed to
// the progress a read streams while a call is still executing. `running` is the word
// internal/parser/termination.go itself keeps a Codex subagent call pending on; the other words are this
// build's own reading of the call-start answers the readers pass through (`started` at
// internal/parser/copilot.go's and opencode_v2.go's tool-start events, `pending`/`streaming` among the
// states opencode_v2.go reads off a tool part). Anything else -- `completed`, `errored`, a provider's own
// word, or no status at all -- is a recorded outcome.
func resultStatesAnOutcome(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "pending", "streaming", "started", "in_progress":
		return false
	default:
		return true
	}
}

// lineAnswers answers the writers' own line question: the per-record inactive flags and the count of
// places the walk took for a relation the read did not establish.
func (b *SourceBinding) lineAnswers() ([]bool, int) {
	return b.line.inactive, b.line.unresolved
}

// recordHolds answers whether the walk from the read's last record reaches the record at a position.
func (b *SourceBinding) recordHolds(index int) bool {
	return index >= 0 && index < len(b.line.holds) && b.line.holds[index]
}

// recordInactive answers whether the record at a position is one the source's relations leave off the
// line the read's last record answers. A record the read answered no identity for is never inactive.
func (b *SourceBinding) recordInactive(index int) bool {
	return index >= 0 && index < len(b.line.inactive) && b.line.inactive[index]
}

// recordAssumed answers whether the walk reached the record at a position with a fallback step on its
// path: the read recorded no relation for a record the walk stepped from (or one this read does not
// hold), so the membership is this conversion's fallback rather than the read's answer. A selector reads
// holds beside it and keeps the two apart; the writers' own byte decisions read holds and inactive alone.
func (b *SourceBinding) recordAssumed(index int) bool {
	return index >= 0 && index < len(b.line.assumed) && b.line.assumed[index]
}

// callAnswer answers one call occurrence's own entry.
func (b *SourceBinding) callAnswer(place callOccurrence) (boundCall, bool) {
	entry, ok := b.calls[place]
	return entry, ok
}

// resultAnswer answers one result occurrence's own entry.
func (b *SourceBinding) resultAnswer(place resultOccurrence) (boundResult, bool) {
	entry, ok := b.results[place]
	return entry, ok
}

// owner answers the call occurrence the read pairs a result with, and whether it established one at all:
// false is the read's own unknown answer (an id-less result with no recorded attachment, an id several
// calls share, or one naming a call this read does not hold), never a guess.
func (b *SourceBinding) owner(place resultOccurrence) (callOccurrence, bool) {
	entry, ok := b.results[place]
	if !ok || entry.pairing != pairingEstablished {
		return callOccurrence{}, false
	}
	return entry.call, true
}

// sourceBinding answers the binding a document carries, or -- for a document that did not come from a
// read (a caller's constructed document, a test) -- materialises one over the document's own messages.
// A conversion's own path materialises once, in the read (or in keepAllDocument for a document handed
// straight to the engine), so every consumer of a conversion reads the same answers.
func (c Conversation) sourceBinding() *SourceBinding {
	if c.binding != nil {
		return c.binding
	}
	return bindSource(c.Messages, c.Source.Provider)
}
