package ccc

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"sort"
	"strings"
)

const (
	RedactionCategorySecrets = "secrets"
	RedactionCategoryPII     = "pii"
	RedactionCategoryCustom  = "custom"
	RedactionCategoryAll     = "all"
)

const (
	RedactionSpanDialogue    = "dialogue"
	RedactionSpanToolInput   = "tool_call_input"
	RedactionSpanToolResult  = "tool_result"
	RedactionSpanSummaryBody = "summary_body"
	RedactionSpanReasoning   = "reasoning_trace"
)

const (
	RedactionDispositionRedacted  = "redacted"
	RedactionDispositionPreserved = "preserved"
	RedactionDispositionUnchanged = "unchanged"
	RedactionDispositionOmitted   = "omitted"
)

const (
	redactionLossDialogue   = "redacted_dialogue"
	redactionLossResults    = "redacted_tool_results"
	redactionLossToolInputs = "redacted_tool_inputs"
	redactionLossSummary    = "redacted_summary_body"
	redactionLossReasoning  = "redacted_reasoning"
)

const (
	redactionMaxPatterns     = 16
	redactionMaxPatternBytes = 512
)

var (
	ErrBadRedaction = errors.New("the redaction request cannot be honoured")
	// ErrRedactionUnsupported is answered before any source is opened.
	ErrRedactionUnsupported = errors.New("redaction is not performed on this pair by this build")
	// ErrRedactionSourceUnsupported is answered after the read: the command line was valid and this
	// read cannot supply the closure's pairing facts.
	ErrRedactionSourceUnsupported = errors.New("redaction is not performed on this read by this build")
)

func IsRedactionRefusal(err error) bool {
	return errors.Is(err, ErrBadRedaction) || errors.Is(err, ErrRedactionUnsupported)
}

type RedactionReport struct {
	Categories          []string        `json:"categories"`
	CustomPatternCount  int             `json:"custom_pattern_count"`
	CustomPatternSHA256 []string        `json:"custom_pattern_sha256"`
	EligibleRegions     []string        `json:"eligible_regions"`
	PreservedRegions    SelectionClass  `json:"preserved_regions"`
	NotApplicable       *SelectionClass `json:"not_applicable_regions,omitempty"`
	CategoryCounts      map[string]int  `json:"category_counts"`
	RedactedSpans       []RedactionSpan `json:"redacted_spans"`
	AffectedOrdinals    []string        `json:"affected_ordinals"`
	Totals              RedactionTotals `json:"totals"`
	Detail              string          `json:"detail,omitempty"`
}

type RedactionSpan struct {
	Ordinal          int    `json:"ordinal"`
	Position         int    `json:"position"`
	Kind             string `json:"kind"`
	ToolUseID        string `json:"tool_use_id,omitempty"`
	Category         string `json:"category"`
	RuleID           string `json:"rule_id"`
	OriginalBytes    int    `json:"original_bytes"`
	ReplacementBytes int    `json:"replacement_bytes"`
	RedactedSHA256   string `json:"redacted_sha256"`
	Marker           string `json:"marker"`
	// slot names the call or result occurrence this span rewrote, so two id-less occurrences on one record
	// stay two bodies in the loss rows; it never travels in the report.
	slot int
}

type RedactionTotals struct {
	RecordsInspected int `json:"records_inspected"`
	RecordsPreserved int `json:"records_preserved"`
	RecordsRedacted  int `json:"records_redacted"`
	RecordsUnchanged int `json:"records_unchanged"`
	SpansRedacted    int `json:"spans_redacted"`
	OriginalBytes    int `json:"original_bytes"`
	ReplacementBytes int `json:"replacement_bytes"`
}

type redactionSettings struct {
	categories  []string
	patterns    []compiledRedactionPattern
	regions     []selectionRegion
	regionsSet  bool
	preserve    []selectionRegion
	preserveSet bool
}

type compiledRedactionPattern struct {
	index  int
	expr   *regexp.Regexp
	sha256 string
}

func redactionRequested(opts ContinueOptions) bool {
	return opts.Redact != nil || len(opts.RedactPatterns) > 0 ||
		opts.RedactRegions != nil || opts.RedactPreserve != nil
}

func redactionFlags(opts ContinueOptions) string {
	var supplied []string
	for _, flag := range []struct {
		name string
		set  bool
	}{
		{"--redact", opts.Redact != nil},
		{"--redact-pattern", len(opts.RedactPatterns) > 0},
		{"--redact-regions", opts.RedactRegions != nil},
		{"--redact-preserve", opts.RedactPreserve != nil},
	} {
		if flag.set {
			supplied = append(supplied, flag.name)
		}
	}
	return strings.Join(supplied, ", ")
}

func CheckRedactionRequest(opts ContinueOptions) error {
	if !redactionRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	supplied := redactionFlags(opts)
	// The pair is answered before the flags' own grammar, exactly as selection, compaction and summary
	// answer it: a pair that performs no redaction refuses every flag with the same name.
	if !selectionPair(route, opts.Ref) {
		return fmt.Errorf("%w: %s is refused on this pair (this run reads %q and writes %q). "+
			"Redaction is performed on the pairs with a selection lowering (%s), and every other pair "+
			"is refused by name", ErrRedactionUnsupported, supplied, opts.Ref.Provider, route.Name,
			selectionPairSentence(selectionPairNames()))
	}
	_, err = newRedactionSettings(opts)
	return err
}

func newRedactionSettings(opts ContinueOptions) (redactionSettings, error) {
	var settings redactionSettings
	if opts.Redact != nil {
		categories, err := parseRedactionCategories(*opts.Redact)
		if err != nil {
			return redactionSettings{}, err
		}
		settings.categories = categories
	}
	patterns, err := compileRedactionPatterns(opts.RedactPatterns)
	if err != nil {
		return redactionSettings{}, err
	}
	settings.patterns = patterns
	if opts.RedactRegions != nil {
		regions, err := parseRedactionSpec("--redact-regions", *opts.RedactRegions)
		if err != nil {
			return redactionSettings{}, err
		}
		settings.regions, settings.regionsSet = regions, true
	}
	if opts.RedactPreserve != nil {
		regions, err := parseRedactionSpec("--redact-preserve", *opts.RedactPreserve)
		if err != nil {
			return redactionSettings{}, err
		}
		settings.preserve, settings.preserveSet = regions, true
	}
	if len(settings.categories) == 0 && len(settings.patterns) == 0 {
		return redactionSettings{}, fmt.Errorf(
			"%w: %s requires --redact or --redact-pattern: the regions are settings of a redaction "+
				"request and cannot name one by themselves", ErrBadRedaction, redactionFlags(opts))
	}
	for _, region := range settings.regions {
		for _, guard := range settings.preserve {
			if !region.overlaps(guard) {
				continue
			}
			return redactionSettings{}, fmt.Errorf(
				"%w: --redact-regions region %q and --redact-preserve region %q name a common ordinal; "+
					"an explicit conflict is refused rather than resolved", ErrBadRedaction,
				region.spell(), guard.spell())
		}
	}
	return settings, nil
}

func parseRedactionCategories(value string) ([]string, error) {
	if value == "" {
		return nil, fmt.Errorf(
			"%w: --redact is present with an empty value; the categories are %s, %s and %s "+
				"(case-sensitive)", ErrBadRedaction, RedactionCategorySecrets, RedactionCategoryPII,
			RedactionCategoryAll)
	}
	seen := map[string]bool{}
	for _, token := range strings.Split(value, ",") {
		if token == "" {
			return nil, fmt.Errorf(
				"%w: --redact holds an empty category; categories are comma-separated and each names "+
					"one of %s, %s or %s (case-sensitive)", ErrBadRedaction, RedactionCategorySecrets,
				RedactionCategoryPII, RedactionCategoryAll)
		}
		switch token {
		case RedactionCategorySecrets, RedactionCategoryPII, RedactionCategoryAll:
		default:
			return nil, fmt.Errorf(
				"%w: --redact names a category this build does not know; the categories are %s, %s "+
					"and %s (case-sensitive)", ErrBadRedaction, RedactionCategorySecrets,
				RedactionCategoryPII, RedactionCategoryAll)
		}
		if seen[token] {
			return nil, fmt.Errorf(
				"%w: --redact names the category %s twice; a category is named once", ErrBadRedaction,
				token)
		}
		seen[token] = true
	}
	if seen[RedactionCategoryAll] && (seen[RedactionCategorySecrets] || seen[RedactionCategoryPII]) {
		return nil, fmt.Errorf(
			"%w: --redact combines %s with a category it already expands to; name either %s or the "+
				"categories it holds", ErrBadRedaction, RedactionCategoryAll, RedactionCategoryAll)
	}
	categories := []string{}
	if seen[RedactionCategoryAll] || seen[RedactionCategoryPII] {
		categories = append(categories, RedactionCategoryPII)
	}
	if seen[RedactionCategoryAll] || seen[RedactionCategorySecrets] {
		categories = append(categories, RedactionCategorySecrets)
	}
	sort.Strings(categories)
	return categories, nil
}

func compileRedactionPatterns(values []string) ([]compiledRedactionPattern, error) {
	if len(values) > redactionMaxPatterns {
		return nil, fmt.Errorf(
			"%w: --redact-pattern was supplied %d time(s); at most %d patterns are accepted",
			ErrBadRedaction, len(values), redactionMaxPatterns)
	}
	patterns := make([]compiledRedactionPattern, 0, len(values))
	for offset, value := range values {
		index := offset + 1
		if value == "" {
			return nil, fmt.Errorf(
				"%w: --redact-pattern #%d is empty; a pattern is a non-empty RE2 expression",
				ErrBadRedaction, index)
		}
		if len(value) > redactionMaxPatternBytes {
			return nil, fmt.Errorf(
				"%w: --redact-pattern #%d is %d bytes; a pattern is at most %d bytes",
				ErrBadRedaction, index, len(value), redactionMaxPatternBytes)
		}
		expr, err := regexp.Compile(value)
		if err != nil {
			return nil, fmt.Errorf(
				"%w: --redact-pattern #%d is not valid RE2 syntax (%s); the pattern's text is not "+
					"repeated here because it is the caller's own literal", ErrBadRedaction, index,
				redactionSyntaxError(err))
		}
		if expr.MatchString("") {
			return nil, fmt.Errorf(
				"%w: --redact-pattern #%d can match the empty string; a zero-width match would insert "+
					"a marker where the source recorded no bytes", ErrBadRedaction, index)
		}
		patterns = append(patterns, compiledRedactionPattern{
			index: index, expr: expr, sha256: fullSHA256(value),
		})
	}
	return patterns, nil
}

// The RE2 error's class names what is wrong without the expression the caller supplied.
func redactionSyntaxError(err error) string {
	var syntaxErr *syntax.Error
	if errors.As(err, &syntaxErr) {
		return syntaxErr.Code.String()
	}
	return "invalid expression"
}

func parseRedactionSpec(flag, spec string) ([]selectionRegion, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, fmt.Errorf(
			"%w: %s is present with an empty specification: name ordinal values and ranges, as "+
				"regions like 0-5,9,12-", ErrBadRedaction, flag)
	}
	regions, err := parseSelectionSpec(trimmed)
	if err != nil {
		// The specification is the caller's own text and may hold any token; the refusal names the
		// grammar instead of repeating it.
		return nil, fmt.Errorf(
			"%w: %s does not spell ordinal values and ranges; a redaction specification uses the "+
				"--select grammar (n, n-m, n-) and names each ordinal once", ErrBadRedaction, flag)
	}
	return regions, nil
}

func checkRedactionRegions(
	regions []selectionRegion, space OrdinalSpace, spelled, flag string,
) error {
	check := func(ordinal int) error {
		if ordinal >= space.Min && ordinal <= space.Max {
			return nil
		}
		return fmt.Errorf(
			"%w: %s names ordinal %d, which the read's own ordinals do not hold: the read returned "+
				"%d record(s) at ordinals %s, and a redaction specification names values from that space",
			ErrBadRedaction, flag, ordinal, space.Records, spelled)
	}
	for _, region := range regions {
		if err := check(region.first); err != nil {
			return err
		}
		if !region.open {
			if err := check(region.last); err != nil {
				return err
			}
		}
	}
	return nil
}
