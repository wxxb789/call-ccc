package ccc

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// countingCoreReads counts the reads asked of it and never answers one: a refusal this build performs
// before a read is where the reader is observable.
type countingCoreReads struct {
	calls int
}

func (r *countingCoreReads) Read(context.Context, Ref) (Conversation, error) {
	r.calls++
	return Conversation{}, errors.New("a refused selection must not open the source")
}

// TestTheEngineRefusesSelectionOutsideTheSelectionPairsBeforeAnythingIsRead pins the pair gate: a
// selection request on any pair the route table gives no lowering is answered by name before any read,
// names both the flags supplied and the pairs that do perform one, and names no read. The accepted pairs
// are read from the same route table the gate reads, so neither a route gaining a lowering nor one
// losing it can leave this case passing about the wrong pairs.
func TestTheEngineRefusesSelectionOutsideTheSelectionPairsBeforeAnythingIsRead(t *testing.T) {
	spec, strict, empty, strictFalse := "0-", true, "", false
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
	refs := []Ref{
		{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID},
		{Provider: codexProvider, ID: codexFixtureRef.ID},
		{Provider: "pi", ID: piFixtureRef.ID},
	}
	spelledPairs := "claude:… --to codex, codex:… --to claude, claude:… --to pi, claude:… --to omp " +
		"and claude:… --to opencode"
	for _, arm := range arms {
		for _, ref := range refs {
			for _, target := range Targets() {
				route, err := targetRouteFor(target)
				if err != nil {
					t.Fatalf("resolving the %s route: %v", target, err)
				}
				if selectionPair(route, ref) {
					continue
				}
				t.Run(arm.name+"-"+ref.Provider+"-"+target, func(t *testing.T) {
					reads := &countingCoreReads{}
					opts := arm.opts
					opts.Ref, opts.Target = ref, target
					opts.Reader = reads
					opts.Config = fixtureConfig(t)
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
					if !strings.Contains(err.Error(), ref.Provider) || !strings.Contains(err.Error(), target) {
						t.Errorf("the refusal for %s→%s does not name the pair: %q", ref.Provider, target, err)
					}
					if !strings.Contains(err.Error(), "pairs with a lowering") {
						t.Errorf("the refusal for %s→%s does not name the pairs with a lowering: %q",
							ref.Provider, target, err)
					}
					if !strings.Contains(err.Error(), spelledPairs) {
						t.Errorf("the refusal for %s→%s spells the pairs %q, want %q", ref.Provider, target, err, spelledPairs)
					}
					if reads.calls != 0 {
						t.Errorf("the refused run read the source %d time(s)", reads.calls)
					}
					if result.Conversion.State != "" {
						t.Errorf("the refused run reported a conversion: %+v", result.Conversion)
					}
				})
			}
		}
	}
}

// TestTheEngineAnswersABadSelectionOnTheReferencePairBeforeAnythingIsRead pins the reference pair's
// own request checks: a strict flag without a specification, an empty specification and a malformed one
// are all refused by name with ErrBadSelection, and none of them opens the source.
func TestTheEngineAnswersABadSelectionOnTheReferencePairBeforeAnythingIsRead(t *testing.T) {
	strict, empty, strictFalse := true, "", false
	arms := []struct {
		name string
		opts ContinueOptions
		want []string
	}{
		{
			name: "strict-without-select",
			opts: ContinueOptions{StrictSelection: &strict},
			want: []string{"--strict-selection", "--select"},
		},
		{
			name: "strict-false-without-select",
			opts: ContinueOptions{StrictSelection: &strictFalse},
			want: []string{"--strict-selection", "--select"},
		},
		{
			name: "empty",
			opts: ContinueOptions{Selection: &empty},
			want: []string{"--select", "empty specification"},
		},
		{
			name: "malformed",
			opts: func() ContinueOptions {
				bad := "3-1"
				return ContinueOptions{Selection: &bad}
			}(),
			want: []string{"backwards"},
		},
		{
			name: "non-numeric",
			opts: func() ContinueOptions {
				bad := "first"
				return ContinueOptions{Selection: &bad}
			}(),
			want: []string{"not an ordinal value"},
		},
	}
	for _, arm := range arms {
		t.Run(arm.name, func(t *testing.T) {
			reads := &countingCoreReads{}
			opts := arm.opts
			opts.Ref, opts.Target = claudeFixtureRef, TargetCodex
			opts.Reader = reads
			opts.Config = fixtureConfig(t)
			opts.TargetBinary = missingTargetBinary
			_, err := Continue(context.Background(), opts)
			if !errors.Is(err, ErrBadSelection) {
				t.Fatalf("error = %v, want ErrBadSelection", err)
			}
			if !IsSelectionRefusal(err) {
				t.Errorf("IsSelectionRefusal(%v) = false, want true", err)
			}
			for _, want := range arm.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal %q does not name %q", err, want)
				}
			}
			if reads.calls != 0 {
				t.Errorf("the refused run read the source %d time(s)", reads.calls)
			}
		})
	}
}

// TestTheEngineAcceptsAValidSelectionOnEverySelectionPair is the control: a well-formed selection on a
// pair the route table gives a lowering passes the gate and reaches the read. The counting reader's own
// failure is what the run then answers, so the assertion is about the gate and nothing else.
func TestTheEngineAcceptsAValidSelectionOnEverySelectionPair(t *testing.T) {
	spec := "0-"
	for _, target := range Targets() {
		route, err := targetRouteFor(target)
		if err != nil {
			t.Fatalf("resolving the %s route: %v", target, err)
		}
		if route.ConvertSelected == nil {
			continue
		}
		t.Run(target, func(t *testing.T) {
			reads := &countingCoreReads{}
			_, err := Continue(context.Background(), ContinueOptions{
				Ref:          Ref{Provider: route.SelectionSource, ID: claudeFixtureRef.ID},
				Target:       target,
				Selection:    &spec,
				Reader:       reads,
				Config:       fixtureConfig(t),
				TargetHome:   t.TempDir(),
				TargetBinary: missingTargetBinary,
			})
			if err == nil {
				t.Fatal("the counting reader answered a run and the engine returned no error")
			}
			if IsSelectionRefusal(err) {
				t.Fatalf("a valid %s selection was refused by the gate: %v", target, err)
			}
			if reads.calls != 1 {
				t.Errorf("the accepted selection read the source %d time(s), want 1", reads.calls)
			}
		})
	}
}

// TestSelectionRefusalsPrecedeVerificationOptionErrors pins Q-0009b-06's ordering on the core: the
// selection request is answered before CheckVerifyOptions, so a missing resume prompt cannot mask a
// selection this build will not run.
func TestSelectionRefusalsPrecedeVerificationOptionErrors(t *testing.T) {
	spec, bad := "0-", "3-1"
	arms := []struct {
		name   string
		opts   ContinueOptions
		target string
		want   error
	}{
		{
			name:   "non-reference-pair",
			opts:   ContinueOptions{Ref: Ref{Provider: claudeCodeProvider, ID: claudeFixtureRef.ID}, Selection: &spec},
			target: TargetClaude,
			want:   ErrSelectionUnsupported,
		},
		{
			name:   "malformed-on-reference-pair",
			opts:   ContinueOptions{Ref: claudeFixtureRef, Selection: &bad},
			target: TargetCodex,
			want:   ErrBadSelection,
		},
	}
	for _, arm := range arms {
		t.Run(arm.name, func(t *testing.T) {
			reads := &countingCoreReads{}
			opts := arm.opts
			opts.Target = arm.target
			opts.Verify = VerifyResume
			opts.ResumePrompt = ""
			opts.Reader = reads
			opts.Config = fixtureConfig(t)
			opts.TargetBinary = missingTargetBinary
			_, err := Continue(context.Background(), opts)
			if !errors.Is(err, arm.want) {
				t.Fatalf("error = %v, want %v", err, arm.want)
			}
			if strings.Contains(err.Error(), "resume") {
				t.Errorf("the verification-option error answered before the selection request: %q", err)
			}
			if reads.calls != 0 {
				t.Errorf("the refused run read the source %d time(s)", reads.calls)
			}
		})
	}
}

// TestTheRouteTablePinsTheSelectionPairs designates the selection pairs once, where the acceptances and
// refusals read them: the Codex route (goal 0009d) and the Pi, OMP and OpenCode routes (goals
// 0018/0019/0020) carry the Claude source label, the Claude route carries the Codex label (goal 0021),
// every other route carries none, and a route carries a selection lowering exactly when it names a
// source.
func TestTheRouteTablePinsTheSelectionPairs(t *testing.T) {
	for _, target := range Targets() {
		route, err := targetRouteFor(target)
		if err != nil {
			t.Fatalf("resolving the %s route: %v", target, err)
		}
		want := ""
		switch target {
		case TargetCodex, TargetPi, TargetOMP, TargetOpenCode:
			want = claudeCodeProvider
		case TargetClaude:
			want = codexProvider
		}
		if route.SelectionSource != want {
			t.Errorf("the %s route's selection source = %q, want %q", target, route.SelectionSource, want)
		}
		if (route.ConvertSelected != nil) != (want != "") {
			t.Errorf("the %s route has a selection lowering = %t while its selection source is %q",
				target, route.ConvertSelected != nil, want)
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
	if errors.Is(err, ErrSelectionUnsupported) || errors.Is(err, ErrBadSelection) {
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
	if errors.Is(err, ErrSelectionUnsupported) || errors.Is(err, ErrBadSelection) {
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

// TestIsSelectionRefusalClassifiesOnlyRequestErrors pins the CLI's exit-code class: only a pair-gate or
// grammar request refusal is a usage error; the read-dependent refusals (strict split, result order,
// uncharacterized read, unrepresentable record) are failed conversions.
func TestIsSelectionRefusalClassifiesOnlyRequestErrors(t *testing.T) {
	for _, err := range []error{ErrSelectionUnsupported, ErrBadSelection} {
		if !IsSelectionRefusal(err) {
			t.Errorf("IsSelectionRefusal(%v) = false, want true", err)
		}
	}
	for _, err := range []error{
		ErrSelectionSourceUnsupported, ErrStrictSelection, ErrUnrepresentableOrder, ErrUnrepresentableSelection,
	} {
		if IsSelectionRefusal(err) {
			t.Errorf("IsSelectionRefusal(%v) = true, want false (a read-dependent refusal)", err)
		}
	}
}
