package ccc

import "fmt"

// A zero-span run leaves selection nil, so the conversion proceeds exactly as it would have without the
// flags.
type compactionRun struct {
	outcome   compactionOutcome
	selection *closedSelection
	implicit  bool
}

func runCompaction(read Conversation, selection *closedSelection, opts ContinueOptions) (*compactionRun, error) {
	if !compactionRequested(opts) {
		return nil, nil
	}
	settings, err := newCompactionSettings(opts)
	if err != nil {
		return nil, err
	}
	if !characterizedRead(read) {
		return nil, fmt.Errorf(
			"%w: compaction requires the established call↔result facts of a characterized source read "+
				"(the Claude Code transcript or the Codex rollout), and this run read %q from %q",
			ErrCompactionSourceUnsupported, read.Fidelity.ReadFrom, read.Source.Provider)
	}
	var implicit *closedSelection
	var binding boundSource
	var positions []int
	var implicitErr error
	if selection == nil {
		var full closedSelection
		full, implicitErr = wholeReadSelection(read)
		if implicitErr == nil {
			implicit = &full
			// The implicit selection minted its own handles: query any other binding and every result
			// fact answers not-held.
			binding = implicit.binding
			if positions, err = carriedPositions(binding, implicit); err != nil {
				return nil, err
			}
		} else {
			binding = boundSource(keepAll(read))
			positions = allPositions(binding)
		}
	} else {
		binding = selection.binding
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
	run := &compactionRun{outcome: outcome, implicit: !selectWasExplicit(opts)}
	if outcome.spans == 0 {
		return run, nil
	}
	// A changed document must lower through a closed selection: the closure's pairing answers are what make
	// the compacted text accountable.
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
