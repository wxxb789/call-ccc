package ccc

import (
	"errors"
	"fmt"
	"strings"

	"go.kenn.io/agentsview/internal/parser"
)

const (
	ReasoningModeDrop     = "drop"
	ReasoningModePreserve = "preserve"
	ReasoningModeExcerpt  = "excerpt"
	ReasoningModeNote     = "note"
)

const (
	ReasoningActionDropped                = "dropped"
	ReasoningActionPreserved              = "preserved"
	ReasoningActionExcerpted              = "excerpted"
	ReasoningActionNoted                  = "noted"
	ReasoningActionUnchanged              = "unchanged"
	ReasoningActionSkippedNonAssistant    = "skipped_non_assistant"
	ReasoningActionSkippedCompactBoundary = "skipped_compact_boundary"
	ReasoningActionSkippedUnresolved      = "skipped_unresolved_dialogue"
)

const (
	ReasoningDispositionOmitted = "omitted"
	ReasoningDispositionSkipped = "skipped"
)

const (
	reasoningMinMaxBytes          = 64
	reasoningMaxMaxBytes          = 16384
	reasoningDefaultExcerptBytes  = 512
	reasoningExcerptSeparator     = "\n...\n"
	reasoningNoteClosingDelimiter = "[/ccc:reasoning]"
)

const (
	reasoningLossDropped = "reasoning_traces_dropped"
	reasoningLossExcerpt = "reasoning_traces_excerpted"
	reasoningLossDemoted = "reasoning_traces_demoted_to_note"
)

var (
	ErrBadReasoning = errors.New("the reasoning request cannot be honoured")
	// ErrReasoningUnsupported is answered before any source is opened.
	ErrReasoningUnsupported = errors.New(
		"persisted reasoning traces are not handled on this pair by this build")
	// ErrReasoningTargetUnsupported is answered before any source is opened: the route accepts the
	// flag family, and its format has no unsigned plaintext reasoning slot for what was asked.
	ErrReasoningTargetUnsupported = errors.New(
		"the target records reasoning only as its provider's signed or encrypted artifact")
	// ErrReasoningSourceUnsupported is answered after the read: the command line was valid and this
	// read cannot supply the closure's facts.
	ErrReasoningSourceUnsupported = errors.New(
		"persisted reasoning traces are not handled on this read by this build")
)

// A read-dependent refusal is deliberately not in this class.
func IsReasoningRefusal(err error) bool {
	return errors.Is(err, ErrBadReasoning) || errors.Is(err, ErrReasoningUnsupported) ||
		errors.Is(err, ErrReasoningTargetUnsupported)
}

// Never holds a trace body: an ordinal, a role, counts, a digest and an action are the audit's whole
// vocabulary.
type ReasoningReport struct {
	Mode                  string                `json:"mode"`
	MaxBytes              int                   `json:"max_bytes"`
	TargetNativeReasoning bool                  `json:"target_native_reasoning"`
	EligibleRegions       []string              `json:"eligible_regions"`
	PreservedRegions      SelectionClass        `json:"preserved_regions"`
	NotApplicable         *SelectionClass       `json:"not_applicable_regions,omitempty"`
	AffectedOrdinals      []string              `json:"affected_ordinals"`
	Traces                []ReasoningTraceAudit `json:"traces"`
	Totals                ReasoningTotals       `json:"totals"`
	Detail                string                `json:"detail,omitempty"`
}

type ReasoningTraceAudit struct {
	Ordinal        int    `json:"ordinal"`
	Position       int    `json:"position"`
	Role           string `json:"role"`
	ReasoningOnly  bool   `json:"reasoning_only"`
	Action         string `json:"action"`
	RecordOmitted  bool   `json:"record_omitted"`
	Truncated      bool   `json:"truncated"`
	OriginalBytes  int    `json:"original_bytes"`
	OutputBytes    int    `json:"output_bytes"`
	OriginalSHA256 string `json:"original_sha256"`
	OutputSHA256   string `json:"output_sha256,omitempty"`
}

type ReasoningTotals struct {
	RecordsInspected     int `json:"records_inspected"`
	TracesFound          int `json:"traces_found"`
	TracesDropped        int `json:"traces_dropped"`
	TracesPreserved      int `json:"traces_preserved"`
	TracesExcerpted      int `json:"traces_excerpted"`
	TracesNoted          int `json:"traces_noted"`
	TracesUnchanged      int `json:"traces_unchanged"`
	TracesSkipped        int `json:"traces_skipped"`
	ReasoningOnlyOmitted int `json:"reasoning_only_omitted"`
	OriginalBytes        int `json:"original_bytes"`
	OutputBytes          int `json:"output_bytes"`
}

type reasoningSettings struct {
	mode        string
	maxBytes    int
	maxBytesSet bool
	regions     []selectionRegion
	regionsSet  bool
	preserve    []selectionRegion
	preserveSet bool
}

func reasoningRequested(opts ContinueOptions) bool {
	return opts.Reasoning != nil || opts.ReasoningRegions != nil ||
		opts.ReasoningPreserve != nil || opts.ReasoningMaxBytes != nil
}

func reasoningFlags(opts ContinueOptions) string {
	var supplied []string
	for _, flag := range []struct {
		name string
		set  bool
	}{
		{"--reasoning", opts.Reasoning != nil},
		{"--reasoning-regions", opts.ReasoningRegions != nil},
		{"--reasoning-preserve", opts.ReasoningPreserve != nil},
		{"--reasoning-max-bytes", opts.ReasoningMaxBytes != nil},
	} {
		if flag.set {
			supplied = append(supplied, flag.name)
		}
	}
	return strings.Join(supplied, ", ")
}

// The pair is answered before the flags' own grammar, exactly as selection, redaction, compaction and
// summary answer it: a pair that performs no reasoning transform refuses every flag with the same name.
func CheckReasoningRequest(opts ContinueOptions) error {
	if !reasoningRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	if !selectionPair(route, opts.Ref) {
		return fmt.Errorf("%w: %s is refused on this pair (this run writes %q). Persisted "+
			"reasoning-trace handling is performed on the pairs with a selection lowering (%s), and "+
			"every other pair is refused by name", ErrReasoningUnsupported, reasoningFlags(opts),
			route.Name, selectionPairSentence(selectionPairNames()))
	}
	settings, err := newReasoningSettings(opts)
	if err != nil {
		return err
	}
	if route.WithholdsReasoningOnly &&
		(settings.mode == ReasoningModePreserve || settings.mode == ReasoningModeExcerpt ||
			settings.preserveSet) {
		return fmt.Errorf("%w: %s asks for a native plaintext reasoning operation, and %s keeps "+
			"reasoning only as its provider's signed or encrypted artifact, so it has no unsigned "+
			"plaintext slot to write one into. Use --reasoning note to demote the traces into explicit "+
			"visible dialogue, or --reasoning drop to omit them; a signature or encrypted payload is "+
			"never fabricated", ErrReasoningTargetUnsupported, reasoningFlags(opts), route.Name)
	}
	return nil
}

func newReasoningSettings(opts ContinueOptions) (reasoningSettings, error) {
	var settings reasoningSettings
	if opts.Reasoning == nil {
		return reasoningSettings{}, fmt.Errorf(
			"%w: %s requires --reasoning: --reasoning-regions, --reasoning-preserve and "+
				"--reasoning-max-bytes are settings of a reasoning request and cannot name one by "+
				"themselves", ErrBadReasoning, reasoningFlags(opts))
	}
	switch mode := *opts.Reasoning; mode {
	case ReasoningModeDrop, ReasoningModePreserve, ReasoningModeExcerpt, ReasoningModeNote:
		settings.mode = mode
	default:
		return reasoningSettings{}, fmt.Errorf(
			"%w: --reasoning names no mode this build performs; the modes are %s, %s, %s and %s "+
				"(case-sensitive)", ErrBadReasoning, ReasoningModeDrop, ReasoningModePreserve,
			ReasoningModeExcerpt, ReasoningModeNote)
	}
	if opts.ReasoningRegions != nil {
		regions, err := parseReasoningSpec("--reasoning-regions", *opts.ReasoningRegions)
		if err != nil {
			return reasoningSettings{}, err
		}
		settings.regions, settings.regionsSet = regions, true
	}
	if opts.ReasoningPreserve != nil {
		regions, err := parseReasoningSpec("--reasoning-preserve", *opts.ReasoningPreserve)
		if err != nil {
			return reasoningSettings{}, err
		}
		settings.preserve, settings.preserveSet = regions, true
	}
	for _, region := range settings.regions {
		for _, guard := range settings.preserve {
			if !region.overlaps(guard) {
				continue
			}
			return reasoningSettings{}, fmt.Errorf(
				"%w: --reasoning-regions region %q and --reasoning-preserve region %q name a common "+
					"ordinal; an explicit conflict is refused rather than resolved", ErrBadReasoning,
				region.spell(), guard.spell())
		}
	}
	if opts.ReasoningMaxBytes != nil {
		value := *opts.ReasoningMaxBytes
		if settings.mode == ReasoningModeDrop || settings.mode == ReasoningModePreserve {
			return reasoningSettings{}, fmt.Errorf(
				"%w: --reasoning-max-bytes is a setting of %s or %s; it is refused with --reasoning %s",
				ErrBadReasoning, ReasoningModeExcerpt, ReasoningModeNote, settings.mode)
		}
		if value < reasoningMinMaxBytes || value > reasoningMaxMaxBytes {
			return reasoningSettings{}, fmt.Errorf(
				"%w: --reasoning-max-bytes names %d; the budget is between %d and %d bytes",
				ErrBadReasoning, value, reasoningMinMaxBytes, reasoningMaxMaxBytes)
		}
		settings.maxBytes, settings.maxBytesSet = value, true
	}
	if settings.mode == ReasoningModeExcerpt && !settings.maxBytesSet {
		settings.maxBytes = reasoningDefaultExcerptBytes
	}
	return settings, nil
}

func parseReasoningSpec(flag, spec string) ([]selectionRegion, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, fmt.Errorf(
			"%w: %s is present with an empty specification: name ordinal values and ranges, as "+
				"regions like 0-5,9,12-", ErrBadReasoning, flag)
	}
	regions, err := parseSelectionSpec(trimmed)
	if err != nil {
		// The specification is the caller's own text and may hold any token; the refusal names the
		// grammar instead of repeating it.
		return nil, fmt.Errorf(
			"%w: %s does not spell ordinal values and ranges; a reasoning specification uses the "+
				"--select grammar (n, n-m, n-) and names each ordinal once", ErrBadReasoning, flag)
	}
	return regions, nil
}

func checkReasoningRegions(
	regions []selectionRegion, space OrdinalSpace, spelled, flag string,
) error {
	check := func(ordinal int) error {
		if ordinal >= space.Min && ordinal <= space.Max {
			return nil
		}
		return fmt.Errorf(
			"%w: %s names ordinal %d, which the read's own ordinals do not hold: the read returned "+
				"%d record(s) at ordinals %s, and a reasoning specification names values from that space",
			ErrBadReasoning, flag, ordinal, space.Records, spelled)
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

// traceAction answers what the settings alone do to one record's trace, which is the one predicate both
// the transform and the redaction pass read: the traces redaction scans are exactly the traces the
// transform leaves in place, whatever the record's role or whether it is a compaction boundary.
func (settings reasoningSettings) traceAction(message Message) string {
	if settings.preserveSet && regionsName(settings.preserve, message.Ordinal) {
		return ReasoningActionPreserved
	}
	eligible := !settings.regionsSet || regionsName(settings.regions, message.Ordinal)
	if !eligible {
		if settings.mode == ReasoningModePreserve {
			return ReasoningActionDropped
		}
		return ReasoningActionUnchanged
	}
	if message.IsCompactBoundary || parser.RoleType(message.Role) != parser.RoleAssistant {
		if settings.mode == ReasoningModeDrop {
			return ReasoningActionDropped
		}
		if message.IsCompactBoundary {
			return ReasoningActionSkippedCompactBoundary
		}
		return ReasoningActionSkippedNonAssistant
	}
	switch settings.mode {
	case ReasoningModeDrop:
		return ReasoningActionDropped
	case ReasoningModePreserve:
		return ReasoningActionPreserved
	case ReasoningModeExcerpt:
		return ReasoningActionExcerpted
	default:
		return ReasoningActionNoted
	}
}

// dropsTrace answers whether the transform clears this record's trace before lowering, so the redaction
// pass scans every surviving trace and skips exactly the ones that emit nothing.
func (settings reasoningSettings) dropsTrace(message Message) bool {
	return settings.traceAction(message) == ReasoningActionDropped
}
