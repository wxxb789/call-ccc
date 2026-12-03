package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// ErrSelectionUnsupportedPair reports a selection asked of a pair this build does not accept one on: the
// reference pair alone, refused by name before the source is opened and before anything is installed.
var ErrSelectionUnsupportedPair = errors.New(
	"a selection is accepted on one pair only: a Claude Code source with a Codex target (claude:… " +
		"--to codex)")

// ErrBadSelection reports a selection request that names nothing, or the strict arm without a selection
// it is about. A request is refused, never repaired: a `--select "$SPEC"` whose shell variable came out
// empty must not be read as the flag's absence.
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
// returned, with its binding materialised and every record kept.
func keepAllDocument(conversation Conversation) Conversation {
	if conversation.binding == nil {
		conversation.binding = bindSource(conversation.Messages, conversation.Source.Provider)
	}
	return conversation
}

// keepAllWarning words what a requested selection did: the pass applied nothing. It says what the pass
// did, not what the target holds -- a conversion omits records for its own reasons (an inactive branch,
// a format that cannot express a record) whether or not a specification was requested -- so the report
// must not state the whole read as present in the target.
func keepAllWarning(spec string) string {
	return fmt.Sprintf("the selection specification %q was not applied: this build's keep-all pass "+
		"excluded nothing", spec)
}

// CheckSelectionRequest answers the selection request's own refusals for one invocation: a request that
// names nothing, and a pair this build does not accept a selection on, refused by name from the
// invocation itself. Continue asks it before anything is read or installed; a caller that has to do work
// before it can build the full request -- the CLI loads a configuration, and a configuration error must
// not mask this refusal -- asks it first with the same options.
func CheckSelectionRequest(opts ContinueOptions) error {
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	return checkSelectionRequestFor(opts, route)
}

// checkSelectionRequestFor is CheckSelectionRequest's one implementation, with the route its caller
// already resolved: Continue has one in hand, and the exported form resolves it from the target name.
func checkSelectionRequestFor(opts ContinueOptions, route targetRoute) error {
	if err := checkSelectionRequest(opts); err != nil {
		return err
	}
	if !selectionRequested(opts) {
		return nil
	}
	return selectionPairRefusal(route, opts.Ref)
}
