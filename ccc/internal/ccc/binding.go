package ccc

import (
	"strings"
)

// The read→selection seam's materialised half.
//
// A conversion is read → bound source → keep-all pass → target writer, and the cross-record facts a
// reduced stream can no longer carry are answered here, once, over the whole read: a record's own
// membership on the source's active line, every recorded call and result occurrence with the ids the
// source recorded, the call each recorded result answers, and what the read established about each
// call's outcome. A selection deletes the positional context these questions need, so nothing downstream
// may re-answer them from an already-reduced stream — `Select` (0009c) carries this binding forward and
// the writers consume it instead of re-reading the document.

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

// callFinality is what the read established about one call's outcome, answered before any cut. It is one
// value, never a synonym for *omitted by selection*: `unknown-undischarged` says the read holds no
// outcome evidence at all and is kept apart from `in-progress` (the read pairs recorded events with the
// call and none states an outcome), and no value is ever published as a completion without the evidence
// the read held for it.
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
// result, or one naming a call this read does not hold). The unknown state is carried rather than
// omitted, so a consumer can tell "the read answered no owner" from "this occurrence was left out".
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

// boundLine is the read's own line answers, one per record: whether the walk from the read's last record
// reaches the record, whether the record has an identity and the walk leaves it off the line (the
// writers' inactive flag), and whether the place the walk took into the record was a relation the read
// did not establish. unresolved is the walk's own count of those places, which the writers report
// (unresolved_source_parents) and a reduced document must not re-count.
type boundLine struct {
	holds          []bool
	inactive       []bool
	stepUnresolved []bool
	unresolved     int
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
// itself holds: a relation the read did not record (a parent outside the read, an id no call carries) is
// answered as unknown or unresolved, never guessed.
func bindSource(messages []Message, provider string) *SourceBinding {
	binding := &SourceBinding{
		line:    bindLine(messages, provider),
		calls:   make(map[callOccurrence]boundCall),
		results: make(map[resultOccurrence]boundResult),
	}
	pairings := bindPairings(messages, binding)
	bindFinalities(messages, binding, pairings)
	return binding
}

// bindLine answers the line rule's own questions over a document: the walk from the read's last record,
// with each step taken by the writers' rule (sourceLineParent). A record the read answered no identity
// for is never marked inactive — the read recorded no place for it, and omitting evidence on a relation
// the read did not give is what the report exists to prevent — while the walk's own membership answer
// (holds) is carried for every record, a reduction having no other way to ask it.
func bindLine(messages []Message, provider string) boundLine {
	line := boundLine{
		holds:          make([]bool, len(messages)),
		inactive:       make([]bool, len(messages)),
		stepUnresolved: make([]bool, len(messages)),
	}
	byIdentity := make(map[string]int, len(messages))
	for index, message := range messages {
		if id := strings.TrimSpace(message.SourceUUID); id != "" {
			if _, seen := byIdentity[id]; !seen {
				byIdentity[id] = index
			}
		}
	}
	for cursor := len(messages) - 1; cursor >= 0; {
		if line.holds[cursor] {
			break
		}
		line.holds[cursor] = true
		next, counted := sourceLineParent(messages, byIdentity, cursor, projectedParentProvider(provider))
		if counted {
			line.unresolved++
			if next >= 0 && next < len(messages) {
				line.stepUnresolved[next] = true
			}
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

// sourceLineParent answers the record a walk from index hangs off, by the writers' own rule, and whether
// that place is a relation the read did not establish: the record the source named -- or the record a
// written tool result stands for, where the read may answer a projection -- and the record before it
// where the read answered no relation or named one it does not hold.
//
// The tool-result step is the writers' own projection rule, taken only where the read may project, and it
// is always counted: the read answers a record the source placed under the call and one it placed under
// the call's result with the same parent, so whether the record hung off the call or off a result of it
// is not answerable -- adjacency does not settle it, because the two source files are the same answer in
// the read. The step is the reading the source's file order supports (call → result → what follows), and
// the count names the relation as this conversion's rather than the read's.
//
// The other two places are counted too: a record the read gave an identity but no parent is not the
// conversation's first, so following the record before it is this conversion's relation and not the
// read's answer (a read that records no identity at all is the other case -- its order is linear, and
// nothing is counted); and a record naming a parent the read does not hold follows the record before it,
// which is likewise this conversion's place.
func sourceLineParent(messages []Message, byIdentity map[string]int, index int, projected bool) (int, bool) {
	parent := strings.TrimSpace(messages[index].SourceParentUUID)
	previous := index - 1
	if parent == "" {
		return previous, strings.TrimSpace(messages[index].SourceUUID) != "" && index > 0
	}
	if projected {
		if at, ok := sourceToolResultBefore(messages, index, parent); ok {
			return at, true
		}
	}
	if at, ok := byIdentity[parent]; ok && at < index {
		return at, false
	}
	return previous, true
}

// sourceToolResultBefore answers the record a tool-result step stands for: the nearest record before
// index whose tool result a record hanging off it would read as naming parent --
// toolResultCarrierRecord, so a call's outcome the read folded onto the call's own message is matched by
// that message's identity and a result record of its own by the parent it was given. It is the writers'
// own projection rule, so it is consulted only where the read may answer projections: the inherited Pi
// reader resolves a result's descendants to their visible ancestor, so a record the read answers as a
// child of a call may in the file have hung off a result of it, and the file runs call → result → what
// follows. An exact read's answer names the record it means (a Claude transcript's parentUuid), so no
// step is taken there: a result standing beside a record the read chains to the same message is a
// *sibling* of it, and chaining through the sibling would place the record under a branch the source did
// not record.
func sourceToolResultBefore(messages []Message, index int, parent string) (int, bool) {
	for at := index - 1; at >= 0; at-- {
		if len(messages[at].ToolResults) > 0 && toolResultCarrierRecord(messages[at]) == parent {
			return at, true
		}
	}
	return 0, false
}

// bindPairings materialises the read's own pairing at occurrence granularity: for every recorded call and
// result, the id the source recorded on it, and for every result that names an id, the call occurrence
// the result's own recorded relations name where they do.
//
// The result's ancestry is walked first (its own record, then the nearest record its recorded parent
// walk reaches), so a reused id later in file order cannot override the call the source placed the
// result under, and the call occurrence recording the same non-empty id nearest before the result is the
// fallback — the reading the inherited readers' own termination check takes (a result recorded before
// its call does not answer it). A result that names an id no call occurrence holds, and a result the
// source recorded with no id at all, are answered as unknown: the read holds no link for them, and a
// writer's own inference for an id-less result on an unreduced document is its disclosed reading, not
// this pairing.
func bindPairings(messages []Message, binding *SourceBinding) map[resultOccurrence]callOccurrence {
	byIdentity := make(map[string]int, len(messages))
	for index, message := range messages {
		if id := strings.TrimSpace(message.SourceUUID); id != "" {
			if _, seen := byIdentity[id]; !seen {
				byIdentity[id] = index
			}
		}
	}
	firstCallOn := func(index int, id string) (callOccurrence, bool) {
		for callIndex, call := range messages[index].ToolCalls {
			if strings.TrimSpace(call.ToolUseID) == id {
				return callOccurrence{message: index, call: callIndex}, true
			}
		}
		return callOccurrence{}, false
	}
	ancestryCall := func(index int, id string) (callOccurrence, bool) {
		if call, ok := firstCallOn(index, id); ok {
			return call, true
		}
		at := index
		for steps := 0; steps <= len(messages); steps++ {
			parent := strings.TrimSpace(messages[at].SourceParentUUID)
			if parent == "" {
				return callOccurrence{}, false
			}
			next, ok := byIdentity[parent]
			if !ok || next >= at {
				return callOccurrence{}, false
			}
			if call, ok := firstCallOn(next, id); ok {
				return call, true
			}
			at = next
		}
		return callOccurrence{}, false
	}
	paired := map[resultOccurrence]callOccurrence{}
	mostRecent := map[string]callOccurrence{}
	for index, message := range messages {
		seen := map[string]bool{}
		for callIndex, call := range message.ToolCalls {
			id := strings.TrimSpace(call.ToolUseID)
			place := callOccurrence{message: index, call: callIndex}
			binding.calls[place] = boundCall{id: id}
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			mostRecent[id] = place
		}
		for resultIndex, result := range message.ToolResults {
			id := strings.TrimSpace(result.ToolUseID)
			place := resultOccurrence{message: index, result: resultIndex}
			answer := boundResult{id: id, pairing: pairingUnknown, statesOutcome: resultStatesAnOutcome(result.Status)}
			if id != "" {
				if call, ok := ancestryCall(index, id); ok {
					answer.pairing, answer.call = pairingEstablished, call
				} else if call, ok := mostRecent[id]; ok {
					answer.pairing, answer.call = pairingEstablished, call
				}
			}
			if answer.pairing == pairingEstablished {
				paired[place] = answer.call
			}
			binding.results[place] = answer
		}
	}
	return paired
}

// bindFinalities answers every call occurrence's finality, in the document's own read order rather than
// by ranging the pairing map: a call the read answered more than once (an errored result and a later
// completion) takes the outcome of the last result the read recorded. A progress event beside the
// archive's derived summary leaves the call in-progress, because the summary is a view of that event and
// not an outcome recorded beside it.
func bindFinalities(messages []Message, binding *SourceBinding, paired map[resultOccurrence]callOccurrence) {
	events := make(map[callOccurrence][]ToolResult)
	for index, message := range messages {
		for resultIndex, result := range message.ToolResults {
			place := resultOccurrence{message: index, result: resultIndex}
			if call, ok := paired[place]; ok {
				events[call] = append(events[call], result)
			}
		}
	}
	for index, message := range messages {
		for callIndex, call := range message.ToolCalls {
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
				if _, ok := derivedResultSummary(call, strings.TrimSpace(call.ToolUseID)); ok {
					entry.finality = callFinalityCompleted
				} else {
					entry.finality = callFinalityUnknown
				}
			}
			binding.calls[place] = entry
		}
	}
}

// finalityOfStatus maps one recorded result's own status word onto the finality vocabulary. The words
// are the inherited readers' own: a word naming an error is a failure, a word naming a cancellation is
// an interruption, and every other word -- `completed`, a provider's own word, or no status at all -- is
// a completion.
func finalityOfStatus(status string) callFinality {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "errored", "error", "failed", "failure":
		return callFinalityFailed
	case "interrupted", "cancelled", "canceled", "aborted":
		return callFinalityInterrupted
	default:
		return callFinalityCompleted
	}
}

// resultStatesAnOutcome answers whether one recorded result occurrence states an outcome, as opposed to
// the progress a read streams while a call is still executing. The words are the inherited readers' own:
// a Codex subagent's `running` notification keeps the call pending, and Copilot's and OpenCode's own
// call events spell the same state `started`/`pending`/`streaming` (internal/parser/termination.go reads
// the same rule). Anything else -- `completed`, `errored`, a provider's own word, or no status at all --
// is a recorded outcome.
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
// false is the read's own unknown answer (an id-less result, or one naming a call this read does not
// hold), never a guess.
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
