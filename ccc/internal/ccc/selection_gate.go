package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// ErrSelectionUnsupported reports a selection request this build does not perform on the invocation's
// pair or read. Selection is performed on the routes the route table gives a lowering: the reference
// pair (Claude Code → Codex) from goal 0009d and its Pi, OMP and OpenCode fan-outs from goals
// 0018/0019/0020. The remaining source-direction route arrives with goal 0021, and a read that is not
// the characterized Claude Code transcript (an archive projection, another provider) is not selected
// either, because the closure's own answers only exist for that read.
var ErrSelectionUnsupported = errors.New("selection is not performed on this pair by this build")

// ErrSelectionSourceUnsupported reports a selection request over a read the closure does not establish:
// an archive projection, or a provider other than the characterized Claude Code transcript. It is
// answered after the read, so it is a failed conversion rather than a usage error (the command line was
// valid; this read is what the build cannot select).
var ErrSelectionSourceUnsupported = errors.New("selection is not performed on this read by this build")

// IsSelectionRefusal reports whether a run failed because of the selection flags on its invocation. The
// CLI answers these with the usage exit code, because the caller's next move is a different command line
// -- exactly as for a malformed option. Refusals that depend on the read's own shape -- a strict split,
// a result-before-call order, a source the closure does not characterize, a record the route cannot
// lower -- are deliberately not in this class: their command line was valid, and the conversion is what
// refused them.
func IsSelectionRefusal(err error) bool {
	return errors.Is(err, ErrSelectionUnsupported) || errors.Is(err, ErrBadSelection)
}

// CheckSelectionRequest answers the selection request's own refusal for one invocation, before anything
// is read: the pair, the flags' own combination and the specification's grammar are all answers about the
// invocation, so a bad request costs no read. Selection is accepted only on the pairs the route table
// gives a lowering, and only with --select present; a strict flag without a specification names nothing
// to select. The grammar is read here as well as by the selector so a malformed specification is answered
// before a source read and before a verification-option error can mask it (Q-0009b-06). The CLI asks
// this before it loads a configuration and the core asks it again before it resolves a home or opens
// anything.
func CheckSelectionRequest(opts ContinueOptions) error {
	if !selectionRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	supplied := selectionFlags(opts)
	if !selectionPair(route, opts.Ref) {
		return fmt.Errorf("%w: %s is refused on this pair (this run reads %q and writes %q). Selection "+
			"is performed on the pairs with a lowering (%s); the remaining source-direction route "+
			"arrives with goal 0021", ErrSelectionUnsupported, supplied, opts.Ref.Provider,
			route.Name, selectionPairSentence(selectionPairNames()))
	}
	if opts.Selection == nil {
		return fmt.Errorf("%w: %s is refused without a specification: --strict-selection is the strict "+
			"arm of --select and does not select anything by itself", ErrBadSelection, supplied)
	}
	if strings.TrimSpace(*opts.Selection) == "" {
		return fmt.Errorf("%w: --select is present with an empty specification; %v", ErrBadSelection,
			emptySelectionRefusal())
	}
	if _, err := parseSelectionSpec(strings.TrimSpace(*opts.Selection)); err != nil {
		return err
	}
	return nil
}

// selectionFlags names the flags the caller supplied, for a diagnostic about the request itself. A
// presence spelled empty or false is named: the flag's presence is the request.
func selectionFlags(opts ContinueOptions) string {
	var supplied []string
	if opts.Selection != nil {
		supplied = append(supplied, "--select")
	}
	if opts.StrictSelection != nil {
		supplied = append(supplied, "--strict-selection")
	}
	return strings.Join(supplied, " and ")
}

// selectionPair reports whether one invocation is a pair the route table gives a selection lowering: the
// route sets one, and the source it reads is the source that lowering is established for.
func selectionPair(route targetRoute, ref Ref) bool {
	return route.ConvertSelected != nil && route.SelectionSource != "" &&
		strings.EqualFold(strings.TrimSpace(ref.Provider), route.SelectionSource)
}

// selectionPairNames spells the pairs that perform a selection the way a caller reads them, from the
// route table's own answers rather than a second copy of the labels.
func selectionPairNames() []string {
	var pairs []string
	for _, name := range Targets() {
		route, err := targetRouteFor(name)
		if err != nil || route.ConvertSelected == nil || route.SelectionSource == "" {
			continue
		}
		pairs = append(pairs, fmt.Sprintf("%s:… --to %s", route.SelectionSource, route.Name))
	}
	return pairs
}

// selectionPairSentence spells the accepted pairs as one English list ("a, b and c"): the refusal is a
// diagnostic a caller reads, and a bare "and" between three or more pairs reads as a grammar slip rather
// than a list of routes.
func selectionPairSentence(pairs []string) string {
	switch len(pairs) {
	case 0:
		return "none"
	case 1:
		return pairs[0]
	default:
		return strings.Join(pairs[:len(pairs)-1], ", ") + " and " + pairs[len(pairs)-1]
	}
}

// selectionRequested answers whether the invocation asked for a selection at all: the presence of either
// flag, whatever it named. A `--strict-selection=false` or a `--select ""` is still the caller asking,
// and reading the value as the flag's absence is exactly how a run would silently ignore a request.
func selectionRequested(opts ContinueOptions) bool {
	return opts.Selection != nil || opts.StrictSelection != nil
}
