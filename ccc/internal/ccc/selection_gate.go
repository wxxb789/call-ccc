package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// The selection flags' own surface: which pairs accept them, what a request that names nothing is
// answered with, and the pass a request goes through. Selection semantics -- which records a
// specification carries -- are not part of this pass yet: the document a request is carried through is
// the read itself, unchanged (keepAllDocument), and the run says so.

// ErrSelectionUnsupportedPair reports a selection asked of a pair this build does not accept one on. The
// flags are accepted on the reference pair alone -- a Claude Code source with a Codex target -- and every
// other pair is refused by name, before the source is opened and before anything is installed: ignoring
// a request would install history its caller meant to leave out, and handing a reduced document to a
// writer that does not consume the binding would let it re-infer from a punctured stream what the seam
// exists to carry.
var ErrSelectionUnsupportedPair = errors.New(
	"a selection is accepted on one pair only: a Claude Code source with a Codex target (claude:… " +
		"--to codex)")

// ErrBadSelection reports a selection request that names nothing, or the strict arm without a selection
// it is about. A request is refused, never repaired: a `--select "$SPEC"` whose shell variable came out
// empty must not be read as the flag's absence, because the run that installed the whole history is the
// one thing the caller's command was written to prevent.
var ErrBadSelection = errors.New("the selection request cannot be honoured")

// IsSelectionRefusal reports whether a run failed because of the selection it was handed. The CLI answers
// these with the usage exit code, because the run's command line is what has to change.
func IsSelectionRefusal(err error) bool {
	return errors.Is(err, ErrSelectionUnsupportedPair) || errors.Is(err, ErrBadSelection)
}

// selectionRequested answers whether a command line asked for a selection at all: a specification that
// names something, a value the caller supplied (even an empty one), or the strict arm supplied at all,
// whatever its value. It is the presence test the pair gate and the pass use, so a run without the flag
// keeps its exact behaviour and a run with it is answered about the flag rather than silently ignored.
func selectionRequested(opts ContinueOptions) bool {
	return opts.SelectionSupplied || opts.StrictSelection || opts.StrictSelectionSupplied ||
		strings.TrimSpace(opts.Selection) != ""
}

// checkSelectionRequest answers whether a selection request is one this build can carry at all, before
// anything is read or installed: a value the caller supplied has to name something, and the strict arm
// has to be about a selection. Which specification is a well-formed one is not asked here -- the pass
// carries whatever it is given, and the selector that reads a specification is a later increment's.
func checkSelectionRequest(opts ContinueOptions) error {
	spec := strings.TrimSpace(opts.Selection)
	if spec == "" {
		if opts.SelectionSupplied || opts.Selection != "" {
			return fmt.Errorf("%w: the specification is empty: name the ordinal values to carry, as "+
				"regions like 0-5,9,12-", ErrBadSelection)
		}
		if opts.StrictSelection || opts.StrictSelectionSupplied {
			return fmt.Errorf("%w: --strict-selection is the strict arm of a selection, so it needs "+
				"--select to name the selection it is about -- the flag's presence is the request, "+
				"whether its value is spelled true or false", ErrBadSelection)
		}
	}
	return nil
}

// selectionPairRefusal answers whether this build accepts a selection on the invocation at hand: the
// reference pair is a Claude Code source read with a Codex target, which the route table names
// (targetRoute.SelectionSource), and every other pair is refused by name before the source is opened.
// Both halves are known from the invocation itself -- the reference's own provider label and the
// target's name -- so the decision costs no read.
func selectionPairRefusal(route targetRoute, ref Ref) error {
	provider := strings.ToLower(strings.TrimSpace(ref.Provider))
	// No stored-label normalization applies: every registered provider is its own owner, and the one
	// provider with a second stored label is Codebuff→Freebuff, so a label that is not the reference
	// source's is not this pair. Re-check this if an upstream update ever gives Claude a stored alias.
	if route.SelectionSource != "" && provider == route.SelectionSource {
		return nil
	}
	return fmt.Errorf("%w: this run reads %q and writes %q", ErrSelectionUnsupportedPair, ref.Provider,
		route.Name)
}

// keepAllDocument is the read→selection seam's pass as this increment defines it: the document the read
// returned, with its binding materialised, and every record kept. It is where a later increment's
// selector runs, and what makes a flagged run and an unflagged one write the same bytes today -- the
// pass excludes nothing, and the run says so (keepAllWarning) rather than letting a request read as
// applied.
func keepAllDocument(conversation Conversation) Conversation {
	if conversation.binding == nil {
		conversation.binding = bindSource(conversation.Messages, conversation.Source.Provider)
	}
	return conversation
}

// keepAllWarning words what a requested selection did: nothing was excluded. It is the report's own
// channel for the request -- a caller reading only the carried counts must not read the absence of a
// selection section as the specification having been applied.
func keepAllWarning(spec string) string {
	return fmt.Sprintf("the selection specification %q was carried through this build's keep-all pass: "+
		"every record the read returned is in the target, and the specification excluded nothing", spec)
}
