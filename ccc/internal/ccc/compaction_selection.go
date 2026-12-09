package ccc

import "fmt"

// compactionRun is one requested compaction resolved against one read: the transform's product, and the
// closed selection the writer must receive when the transform changed something. A zero-span run leaves
// selection nil so the conversion proceeds exactly as it would have without the flags.
type compactionRun struct {
	outcome   compactionOutcome
	selection *closedSelection
	implicit  bool
}

// runCompaction resolves and applies the compaction request. It is the post-read half of the gate: it
// refuses a read the closure does not characterize, validates the specifications against the read's own
// ordinal space, and answers nil when the invocation asked for nothing.
func runCompaction(read Conversation, selection *closedSelection, opts ContinueOptions) (*compactionRun, error) {
	if !compactionRequested(opts) {
		return nil, nil
	}
	settings, err := newCompactionSettings(opts)
	if err != nil {
		return nil, err
	}
	if !characterizedRead(read) {
		return nil, &compactionSourceRefusal{
			readFrom: read.Fidelity.ReadFrom, provider: read.Source.Provider,
		}
	}
	binding := boundSource(keepAll(read))
	var implicit *closedSelection
	var positions []int
	var implicitErr error
	if selection == nil {
		var full closedSelection
		full, _, implicitErr = wholeReadSelection(read)
		if implicitErr == nil {
			implicit = &full
			// The implicit selection minted its own handles; the plan must query the binding that
			// minted them, or every result fact would answer not-held.
			binding = implicit.binding
			if positions, err = carriedPositions(binding, implicit); err != nil {
				return nil, err
			}
		} else {
			positions = allPositions(binding)
		}
	} else {
		// The selection's binding is the one that minted the handles the transform must query, and it
		// is over the same document order the positions name.
		binding = selection.binding
		var err error
		if positions, err = carriedPositions(binding, selection); err != nil {
			return nil, err
		}
	}
	plan, err := newCompactionPlan(read, binding, positions, settings)
	if err != nil {
		return nil, err
	}
	outcome, err := plan.apply()
	if err != nil {
		return nil, err
	}
	run := &compactionRun{outcome: outcome, implicit: selection == nil}
	if outcome.spans == 0 {
		return run, nil
	}
	// Something changed, so the writer must lower a closed selection: the closure's own pairing and
	// active-line answers are what make the compacted text accountable. An implicit run whose document
	// the seam refused cannot be lowered truthfully, and its refusal is the answer.
	source := selection
	if source == nil {
		if implicit == nil {
			return nil, implicitErr
		}
		source = implicit
	}
	compacted, err := rebindSelection(*source, outcome.conversation)
	if err != nil {
		return nil, err
	}
	run.selection = &compacted
	return run, nil
}

// compactionSourceRefusal is ErrCompactionSourceUnsupported as a value naming what was read.
type compactionSourceRefusal struct {
	readFrom string
	provider string
}

func (e *compactionSourceRefusal) Error() string {
	return fmt.Sprintf("%s: compaction requires the established call↔result facts of a characterized "+
		"source read (the Claude Code transcript or the Codex rollout), and this run read %q from %q",
		ErrCompactionSourceUnsupported, e.readFrom, e.provider)
}

func (e *compactionSourceRefusal) Unwrap() error { return ErrCompactionSourceUnsupported }
