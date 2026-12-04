package ccc

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// countingCoreReads counts the reads asked of it and never answers one: the engine's selection refusal
// must come before any read, and the reader is where "before" is observable.
type countingCoreReads struct {
	calls int
}

func (r *countingCoreReads) Read(context.Context, Ref) (Conversation, error) {
	r.calls++
	return Conversation{}, errors.New("a refused selection must not open the source")
}

// TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead pins the core's own refusal: an embedder
// handing Continue a selection request -- either flag, on any pair -- is answered by name before any
// read, and the reference pair's refusal names the increment that adds the capability.
func TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead(t *testing.T) {
	spec, strict := "0-", true
	empty, strictFalse := "", false
	arms := []struct {
		name string
		opts ContinueOptions
		flag string
	}{
		{name: "select", opts: ContinueOptions{Selection: &spec}, flag: "--select"},
		{name: "select-empty", opts: ContinueOptions{Selection: &empty}, flag: "--select"},
		{name: "strict-selection", opts: ContinueOptions{StrictSelection: &strict}, flag: "--strict-selection"},
		{name: "strict-selection-false", opts: ContinueOptions{StrictSelection: &strictFalse}, flag: "--strict-selection"},
	}
	refs := []Ref{{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID}, {Provider: "pi", ID: piFixtureRef.ID}}
	for _, arm := range arms {
		for _, ref := range refs {
			for _, target := range Targets() {
				t.Run(arm.name+"-"+ref.Provider+"-"+target, func(t *testing.T) {
					reads := &countingCoreReads{}
					opts := arm.opts
					opts.Ref, opts.Target = ref, target
					opts.Reader = reads
					opts.Config = fixtureConfig(t)
					// The nonexistent binary keeps a bypassed refusal offline: the probe resolves and runs
					// the default harness on PATH before the counting reader can stop the run.
					opts.TargetBinary = missingTargetBinary
					result, err := Continue(context.Background(), opts)
					if !errors.Is(err, ErrSelectionUnsupported) {
						t.Fatalf("error = %v, want ErrSelectionUnsupported", err)
					}
					if !IsSelectionRefusal(err) {
						t.Errorf("IsSelectionRefusal(%v) = false, want true", err)
					}
					if !strings.Contains(err.Error(), arm.flag) {
						t.Errorf("the refusal %q does not name %s", err, arm.flag)
					}
					if reads.calls != 0 {
						t.Errorf("the refused run read the source %d time(s)", reads.calls)
					}
					if result.Conversion.State != "" {
						t.Errorf("the refused run reported a conversion: %+v", result.Conversion)
					}
					referencePair := ref.Provider == claudeCodeProvider && target == TargetCodex
					if referencePair {
						if !strings.Contains(err.Error(), "0009d") || !strings.Contains(err.Error(), "reference pair") {
							t.Errorf("the reference pair's refusal does not name the reference pair and "+
								"0009d: %q", err)
						}
						if !strings.Contains(err.Error(), ") itself included") {
							t.Errorf("the reference pair's refusal is not the reference-specific diagnostic "+
								"(the marker `) itself included` is absent): %q", err)
						}
						if strings.Contains(err.Error(), "(this run reads ") {
							t.Errorf("the reference pair's refusal answered with the generic diagnostic: %q", err)
						}
					} else {
						if !strings.Contains(err.Error(), ref.Provider) {
							t.Errorf("the refusal for %s→%s does not name the source it read: %q", ref.Provider, target, err)
						}
						if !strings.Contains(err.Error(), "(this run reads ") {
							t.Errorf("the refusal for %s→%s is not the generic diagnostic (the marker `(this "+
								"run reads ` is absent): %q", ref.Provider, target, err)
						}
						if strings.Contains(err.Error(), ") itself included") {
							t.Errorf("the refusal for %s→%s answered with the reference-specific diagnostic: %q",
								ref.Provider, target, err)
						}
					}
				})
			}
		}
	}
}

// TestTheRouteTablePinsTheReferencePair designates the reference pair once, where the refusals read it:
// the Codex route carries the Claude source label as its reference, every other route carries none. A
// test that read only the diagnostics' shared wording stayed green when this designation was cleared or
// moved; this one turns red on either.
func TestTheRouteTablePinsTheReferencePair(t *testing.T) {
	for _, target := range Targets() {
		route, err := targetRouteFor(target)
		if err != nil {
			t.Fatalf("resolving the %s route: %v", target, err)
		}
		want := ""
		if target == TargetCodex {
			want = claudeCodeProvider
		}
		if route.ReferenceSource != want {
			t.Errorf("the %s route's reference source = %q, want %q", target, route.ReferenceSource, want)
		}
	}
}

// TestTheEngineLeavesARunWithoutFlagsAlone is the control: an invocation without a selection request is
// not refused by the selection gate -- it proceeds to the read, which the counting reader answers with
// its own failure -- so the refusal is about the flags and nothing else. A typed-nil *SourceReader is
// the same control for the reader seam: that spelling meant "unset" while the option was a
// *SourceReader, so the engine must build the default reader from the configuration and convert,
// never dereference nil.
func TestTheEngineLeavesARunWithoutFlagsAlone(t *testing.T) {
	reads := &countingCoreReads{}
	_, err := Continue(context.Background(), ContinueOptions{
		Ref:          Ref{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID},
		Target:       TargetCodex,
		Reader:       reads,
		Config:       fixtureConfig(t),
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
	})
	if errors.Is(err, ErrSelectionUnsupported) {
		t.Fatalf("a run without selection flags was refused by the selection gate: %v", err)
	}
	if reads.calls == 0 {
		t.Errorf("a run without selection flags did not reach the reader")
	}

	var typedNil *SourceReader
	result, err := Continue(context.Background(), ContinueOptions{
		Ref:          Ref{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID},
		Target:       TargetCodex,
		Reader:       typedNil,
		Config:       fixtureConfig(t),
		TargetHome:   t.TempDir(),
		TargetBinary: missingTargetBinary,
		DryRun:       true,
	})
	if errors.Is(err, ErrSelectionUnsupported) {
		t.Fatalf("a run with a typed-nil reader was refused by the selection gate: %v", err)
	}
	if err != nil {
		t.Fatalf("a run with a typed-nil reader did not reach its default reader: %v", err)
	}
	if result.Conversion.State != ConversionStateConverted {
		t.Errorf("a run with a typed-nil reader reported conversion state %q, want %q",
			result.Conversion.State, ConversionStateConverted)
	}
}
