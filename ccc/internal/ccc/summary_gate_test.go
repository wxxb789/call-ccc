package ccc

import (
	"errors"
	"strings"
	"testing"
)

func TestSummaryGateRefusesThePairBeforeDependentFlags(t *testing.T) {
	style := SummaryStyleBrief
	mode := SummaryModeReplace
	regions := "0-2"
	cases := []struct {
		name string
		opts ContinueOptions
		want error
	}{
		{name: "summary", opts: ContinueOptions{Target: TargetClaude, Ref: Ref{Provider: "claude"}, Summary: &style},
			want: ErrSummaryUnsupported},
		{name: "dependent-only", opts: ContinueOptions{Target: TargetDSH, Ref: Ref{Provider: "claude"}, SummaryMode: &mode},
			want: ErrSummaryUnsupported},
		{name: "regions-only", opts: ContinueOptions{Target: TargetPi, Ref: Ref{Provider: "codex"}, SummaryRegions: &regions},
			want: ErrSummaryUnsupported},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			err := CheckSummaryRequest(item.opts)
			if !errors.Is(err, item.want) {
				t.Fatalf("error = %v, want %v", err, item.want)
			}
			if !strings.Contains(err.Error(), "refused on this pair") {
				t.Errorf("refusal = %v, want the pair's own sentence", err)
			}
		})
	}
}

func TestSummaryGateRefusesMalformedRequests(t *testing.T) {
	empty, brief, padded, unknown := "", SummaryStyleBrief, " brief ", "Brief"
	external := "summary.md"
	emptyFile, paddedFile := "", "  "
	prepend, replace, badMode := SummaryModePrepend, SummaryModeReplace, "REPLACE"
	emptyRegions, malformedRegions, overlapRegions := "", "3-1", "0-2,2-4"
	negative, tooSmall, tooLarge := -1, summaryMinMaxBytes-1, summaryMaxMaxBytes+1
	validMax := summaryMinMaxBytes
	zero := 0
	ref := Ref{Provider: "claude"}
	valid := func(mutate func(*ContinueOptions)) ContinueOptions {
		opts := ContinueOptions{Target: TargetCodex, Ref: ref, Summary: new(brief)}
		mutate(&opts)
		return opts
	}
	cases := []struct {
		name string
		opts ContinueOptions
		want string
	}{
		{name: "empty-style", opts: ContinueOptions{Target: TargetCodex, Ref: ref, Summary: &empty},
			want: "case-sensitive"},
		{name: "padded-style", opts: ContinueOptions{Target: TargetCodex, Ref: ref, Summary: &padded},
			want: "case-sensitive"},
		{name: "unknown-style", opts: ContinueOptions{Target: TargetCodex, Ref: ref, Summary: &unknown},
			want: "case-sensitive"},
		{name: "both-sources", opts: ContinueOptions{Target: TargetCodex, Ref: ref, Summary: &brief, SummaryFile: &external},
			want: "supply one"},
		{name: "empty-file", opts: ContinueOptions{Target: TargetCodex, Ref: ref, SummaryFile: &emptyFile},
			want: "names no path"},
		{name: "padded-file", opts: ContinueOptions{Target: TargetCodex, Ref: ref, SummaryFile: &paddedFile},
			want: "names no path"},
		{name: "dependent-without-primary",
			opts: ContinueOptions{Target: TargetCodex, Ref: ref, SummaryMode: &replace}, want: "requires"},
		{name: "unknown-mode", opts: valid(func(o *ContinueOptions) { o.SummaryMode = &badMode }),
			want: "case-sensitive"},
		{name: "empty-mode", opts: valid(func(o *ContinueOptions) { o.SummaryMode = &empty }),
			want: "case-sensitive"},
		{name: "keep-recent-with-prepend", opts: valid(func(o *ContinueOptions) {
			o.SummaryMode = &prepend
			o.SummaryKeepRecent = &zero
		}), want: "setting of --summary-mode replace"},
		{name: "keep-recent-with-default-prepend", opts: valid(func(o *ContinueOptions) {
			o.SummaryKeepRecent = &zero
		}), want: "setting of --summary-mode replace"},
		{name: "negative-keep-recent", opts: valid(func(o *ContinueOptions) {
			o.SummaryMode = &replace
			o.SummaryKeepRecent = &negative
		}), want: "at or above 0"},
		{name: "small-max-bytes", opts: valid(func(o *ContinueOptions) { o.SummaryMaxBytes = &tooSmall }),
			want: "between"},
		{name: "large-max-bytes", opts: valid(func(o *ContinueOptions) { o.SummaryMaxBytes = &tooLarge }),
			want: "between"},
		{name: "empty-regions", opts: valid(func(o *ContinueOptions) { o.SummaryRegions = &emptyRegions }),
			want: "empty specification"},
		{name: "malformed-regions", opts: valid(func(o *ContinueOptions) { o.SummaryRegions = &malformedRegions }),
			want: "cannot be read"},
		{name: "overlapping-regions", opts: valid(func(o *ContinueOptions) { o.SummaryRegions = &overlapRegions }),
			want: "cannot be read"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			err := CheckSummaryRequest(item.opts)
			if !errors.Is(err, ErrBadSummary) {
				t.Fatalf("error = %v, want ErrBadSummary", err)
			}
			if !strings.Contains(err.Error(), item.want) {
				t.Errorf("error = %v, want %q", err, item.want)
			}
		})
	}
	if err := CheckSummaryRequest(valid(func(o *ContinueOptions) { o.SummaryMaxBytes = &validMax })); err != nil {
		t.Errorf("a valid request was refused: %v", err)
	}
	if err := CheckSummaryRequest(ContinueOptions{Target: TargetCodex, Ref: ref, SummaryFile: &external}); err != nil {
		t.Errorf("a valid external-file request was refused: %v", err)
	}
	if err := CheckSummaryRequest(ContinueOptions{Target: TargetCodex, Ref: ref}); err != nil {
		t.Errorf("an unflagged request was refused: %v", err)
	}
}

func TestSummaryRefusalClassification(t *testing.T) {
	if !IsSummaryRefusal(ErrBadSummary) || !IsSummaryRefusal(ErrSummaryUnsupported) {
		t.Error("the usage-class summary refusals are not classified as such")
	}
	for _, err := range []error{ErrSummarySourceUnsupported, ErrSummaryInputInvalid, ErrStrictSelection,
		ErrUnrepresentableOrder, ErrUnrepresentableSelection} {
		if IsSummaryRefusal(err) {
			t.Errorf("%v is classified as a usage refusal", err)
		}
	}
}

func TestSummarizeRequestChecksTheProviderFirst(t *testing.T) {
	badStyle := "Brief"
	if err := CheckSummarizeRequest(SummarizeOptions{
		Ref: Ref{Provider: "pi"}, Style: badStyle,
	}); !errors.Is(err, ErrSummaryUnsupported) {
		t.Errorf("an unsupported provider with a bad style = %v, want ErrSummaryUnsupported", err)
	}
	if err := CheckSummarizeRequest(SummarizeOptions{
		Ref: Ref{Provider: "claude"}, Style: badStyle,
	}); !errors.Is(err, ErrBadSummary) || !strings.Contains(err.Error(), "case-sensitive") {
		t.Errorf("a supported provider with a bad style = %v, want the style refusal", err)
	}
	tooSmall := summaryMinMaxBytes - 1
	if err := CheckSummarizeRequest(SummarizeOptions{
		Ref: Ref{Provider: "claude"}, Style: SummaryStyleBrief, MaxBytes: &tooSmall,
	}); !errors.Is(err, ErrBadSummary) || !strings.Contains(err.Error(), "between") {
		t.Errorf("an out-of-range budget = %v, want the budget refusal", err)
	}
	if err := CheckSummarizeRequest(SummarizeOptions{
		Ref: Ref{Provider: "claude"}, Style: SummaryStyleBrief,
	}); err != nil {
		t.Errorf("a valid request was refused: %v", err)
	}
}
