package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// ErrSelectionUnsupported reports a selection request handed to this build. No pair accepts one yet:
// the selection capability arrives with goal 0009d (selection and closure), whose own Bounds state that
// the flags are exposed at that increment, so this build accepts nothing and filters nothing.
var ErrSelectionUnsupported = errors.New("selection is not performed by this build")

// IsSelectionRefusal reports whether a run failed because of the selection flags on its invocation. The
// CLI answers these with the usage exit code, because the caller's next move is a different command line
// -- exactly as for a malformed option.
func IsSelectionRefusal(err error) bool {
	return errors.Is(err, ErrSelectionUnsupported)
}

// CheckSelectionRequest answers the selection request's own refusal for one invocation, before anything
// is read: the flags are refused by name on every pair, including the reference pair. The answer needs
// only the invocation itself -- the reference's provider label and the route table's reference-pair fact
// -- so it costs no read; the CLI asks it before it loads a configuration and the core asks it again
// before it resolves a home or opens anything, so a configuration that cannot be read can never mask the
// named refusal.
func CheckSelectionRequest(opts ContinueOptions) error {
	if !selectionRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	return selectionRefusal(route, opts.Ref, opts)
}

// selectionRefusal refuses a request by name: the flags that were supplied are named in the diagnostic,
// a presence spelled empty or false included (the flag's presence is the request), and the reference
// pair's diagnostic says that this build refuses the flags on the reference pair too -- so no reader of
// the refusal can take the flag for accepted-and-ignored on the one pair the capability is coming to.
// The two diagnostics are exclusive by construction (`) itself included` names the reference pair; `this
// run reads` names any other invocation), so a test can tell which branch answered and clearing or
// moving the route table's designation cannot leave the refusals green.
func selectionRefusal(route targetRoute, ref Ref, opts ContinueOptions) error {
	var supplied []string
	if opts.Selection != nil {
		supplied = append(supplied, "--select")
	}
	if opts.StrictSelection != nil {
		supplied = append(supplied, "--strict-selection")
	}
	named := strings.Join(supplied, " and ")
	reference := fmt.Sprintf("%s:… --to %s", claudeCodeProvider, TargetCodex)
	if route.ReferenceSource != "" && strings.EqualFold(strings.TrimSpace(ref.Provider), route.ReferenceSource) {
		return fmt.Errorf("%w: %s is refused by name on every pair in this build, the reference pair (%s) "+
			"itself included: the selection capability arrives with goal 0009d (selection and closure), "+
			"whose Bounds expose the flags; this build accepts nothing and filters nothing",
			ErrSelectionUnsupported, named, reference)
	}
	return fmt.Errorf("%w: %s is refused by name on every pair in this build (this run reads %q and "+
		"writes %q): the selection capability arrives on the reference pair (%s) with goal 0009d "+
		"(selection and closure); this build accepts nothing and filters nothing",
		ErrSelectionUnsupported, named, ref.Provider, route.Name, reference)
}

// selectionRequested answers whether the invocation asked for a selection at all: the presence of either
// flag, whatever it named. A `--strict-selection=false` or a `--select ""` is still the caller asking,
// and reading the value as the flag's absence is exactly how a run would silently ignore a request.
func selectionRequested(opts ContinueOptions) bool {
	return opts.Selection != nil || opts.StrictSelection != nil
}
