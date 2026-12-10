package ccc

import (
	"errors"
	"strings"
	"testing"
)

func reasoningGateOptions(target, mode string) ContinueOptions {
	provider := claudeCodeProvider
	if target == TargetClaude {
		provider = codexProvider
	}
	return ContinueOptions{
		Ref: Ref{Provider: provider, ID: "gate"}, Target: target, Reasoning: &mode,
	}
}

func TestReasoningModeIsRefusedCaseSensitivelyWithoutEchoingTheValue(t *testing.T) {
	for _, mode := range []string{"", "Drop", "EXCERPT", "strip", " drop", "drop ", "Note"} {
		options := reasoningGateOptions(TargetCodex, mode)
		err := CheckReasoningRequest(options)
		if !errors.Is(err, ErrBadReasoning) {
			t.Fatalf("mode %q = %v, want ErrBadReasoning", mode, err)
		}
		if strings.ContainsAny(mode, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") ||
			mode == "strip" {
			if strings.Contains(err.Error(), mode) {
				t.Errorf("the refusal echoed the unbounded mode %q: %v", mode, err)
			}
		}
	}
	for _, mode := range []string{ReasoningModeDrop, ReasoningModePreserve,
		ReasoningModeExcerpt, ReasoningModeNote} {
		target := TargetPi
		if mode == ReasoningModeDrop || mode == ReasoningModeNote {
			target = TargetCodex
		}
		if err := CheckReasoningRequest(reasoningGateOptions(target, mode)); err != nil {
			t.Errorf("mode %q on %s = %v, want accepted", mode, target, err)
		}
	}
}

func TestReasoningDependentFlagsAndBudgetsAreRefusedBeforeAnyRead(t *testing.T) {
	regions, preserve, spec, bad := "0-2", "3", "0-2,3", "0,,2"
	reverse, overlap, budgetLow, budgetHigh := "2-0", "1-3", 63, 16385
	valid := 512
	arms := []struct {
		name    string
		options ContinueOptions
	}{
		{"regions-without-request", ContinueOptions{Target: TargetCodex, ReasoningRegions: &regions}},
		{"preserve-without-request", ContinueOptions{Target: TargetPi, ReasoningPreserve: &preserve}},
		{"budget-without-request", ContinueOptions{Target: TargetPi, ReasoningMaxBytes: &valid}},
		{"budget-with-drop", ContinueOptions{Target: TargetCodex, Reasoning: new(ReasoningModeDrop),
			ReasoningMaxBytes: &valid}},
		{"budget-with-preserve", ContinueOptions{Target: TargetPi,
			Reasoning: new(ReasoningModePreserve), ReasoningMaxBytes: &valid}},
		{"budget-too-small", ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModeExcerpt),
			ReasoningMaxBytes: &budgetLow}},
		{"budget-too-large", ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModeExcerpt),
			ReasoningMaxBytes: &budgetHigh}},
		{"reversed-region", ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModeExcerpt),
			ReasoningRegions: &reverse}},
		{"empty-region", ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModeExcerpt),
			ReasoningRegions: &bad}},
		{"overlap", ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModeExcerpt),
			ReasoningRegions: &spec, ReasoningPreserve: &overlap}},
	}
	for _, arm := range arms {
		t.Run(arm.name, func(t *testing.T) {
			arm.options.Ref = Ref{Provider: claudeCodeProvider, ID: "gate"}
			err := CheckReasoningRequest(arm.options)
			if !errors.Is(err, ErrBadReasoning) {
				t.Fatalf("error = %v, want ErrBadReasoning", err)
			}
			for _, echoed := range []string{"0,,2", "2-0"} {
				if strings.Contains(err.Error(), echoed) {
					t.Errorf("the refusal echoed the caller's specification %q: %v", echoed, err)
				}
			}
		})
	}
	request := ContinueOptions{Target: TargetPi, Reasoning: new(ReasoningModePreserve)}
	request.Ref = Ref{Provider: claudeCodeProvider, ID: "gate"}
	request.ReasoningRegions = &regions
	request.ReasoningPreserve = &preserve
	request.ReasoningMaxBytes = &valid
	if err := CheckReasoningRequest(request); !errors.Is(err, ErrBadReasoning) {
		t.Fatalf("a budget with preserve = %v, want ErrBadReasoning", err)
	}
}

func TestReasoningPairIsAnsweredBeforeDependentGrammarAndMode(t *testing.T) {
	arms := []ContinueOptions{
		{Reasoning: new("nonsense")},
		{ReasoningRegions: new("0-1")},
		{ReasoningMaxBytes: new(1)},
		{ReasoningPreserve: new("0")},
	}
	for _, options := range arms {
		options.Ref = Ref{Provider: "pi", ID: "gate"}
		options.Target = TargetDSH
		err := CheckReasoningRequest(options)
		if !errors.Is(err, ErrReasoningUnsupported) {
			t.Fatalf("options %+v = %v, want ErrReasoningUnsupported", options, err)
		}
		if !strings.Contains(err.Error(), "refused on this pair") {
			t.Errorf("the refusal does not name the pair first: %v", err)
		}
	}
}

func TestReasoningTargetCapabilityRefusesPreserveAndExcerptBeforeRead(t *testing.T) {
	preserveRegions := "0-1"
	for _, target := range []string{TargetCodex, TargetClaude} {
		for _, mode := range []string{ReasoningModePreserve, ReasoningModeExcerpt} {
			err := CheckReasoningRequest(reasoningGateOptions(target, mode))
			if !errors.Is(err, ErrReasoningTargetUnsupported) {
				t.Errorf("%s + %s = %v, want ErrReasoningTargetUnsupported", target, mode, err)
			}
		}
		options := reasoningGateOptions(target, ReasoningModeNote)
		options.ReasoningPreserve = &preserveRegions
		if err := CheckReasoningRequest(options); !errors.Is(err, ErrReasoningTargetUnsupported) {
			t.Errorf("%s + --reasoning-preserve = %v, want ErrReasoningTargetUnsupported", target, err)
		}
		if err := CheckReasoningRequest(reasoningGateOptions(target, ReasoningModeNote)); err != nil {
			t.Errorf("%s + note = %v, want accepted", target, err)
		}
		if err := CheckReasoningRequest(reasoningGateOptions(target, ReasoningModeDrop)); err != nil {
			t.Errorf("%s + drop = %v, want accepted", target, err)
		}
	}
	for _, target := range []string{TargetPi, TargetOMP, TargetOpenCode} {
		for _, mode := range []string{ReasoningModePreserve, ReasoningModeExcerpt} {
			if err := CheckReasoningRequest(reasoningGateOptions(target, mode)); err != nil {
				t.Errorf("%s + %s = %v, want accepted", target, mode, err)
			}
		}
		options := reasoningGateOptions(target, ReasoningModeDrop)
		options.ReasoningPreserve = &preserveRegions
		if err := CheckReasoningRequest(options); err != nil {
			t.Errorf("%s + drop + preserve = %v, want accepted", target, err)
		}
	}
}

func TestReasoningRefusalClassificationExcludesPostReadRefusals(t *testing.T) {
	for _, err := range []error{ErrBadReasoning, ErrReasoningUnsupported, ErrReasoningTargetUnsupported} {
		if !IsReasoningRefusal(err) {
			t.Errorf("%v was not classified as a usage refusal", err)
		}
	}
	for _, err := range []error{ErrReasoningSourceUnsupported, ErrStrictSelection,
		ErrUnrepresentableOrder, ErrUnrepresentableSelection, nil} {
		if IsReasoningRefusal(err) {
			t.Errorf("%v was classified as a usage refusal", err)
		}
	}
}

func TestReasoningRegionsNameTheReadsOwnOrdinalSpace(t *testing.T) {
	read := reasoningSyntheticConversation()
	regions := "0-2,9"
	_, err := runReasoning(read, nil, ContinueOptions{Target: TargetPi,
		Reasoning: new(ReasoningModeExcerpt), ReasoningRegions: &regions})
	if !errors.Is(err, ErrBadReasoning) {
		t.Fatalf("a region above the read's space = %v, want ErrBadReasoning", err)
	}
	if !strings.Contains(err.Error(), "ordinal 9") {
		t.Errorf("the refusal does not name the ordinal: %v", err)
	}
}
