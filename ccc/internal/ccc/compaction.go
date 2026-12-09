package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// Compaction policies: the two deterministic densities goal 0010 defines. Neither calls a model, reads
// a network, or consults a clock; the same document and options answer the same compacted document.
const (
	CompactionPolicyLight = "light"
	CompactionPolicyDense = "dense"
)

const (
	compactionLightMaxBytes        = 1024
	compactionDenseMaxBytes        = 256
	compactionMinMaxBytes          = 64
	compactionDefaultProtectRecent = 2
)

// ErrBadCompaction reports a compaction request this build refuses: an unknown policy, a malformed or
// out-of-range ordinal specification, a threshold outside its range, a dependent flag without --compact,
// or an ordinal named by both --compact-regions and --protect. It is answered before the source is read,
// so the caller's next move is a different command line, not an inspection.
var ErrBadCompaction = errors.New("the compaction request cannot be honoured")

// ErrCompactionUnsupported reports a compaction request on a pair without a selection lowering. The
// closure's call↔result answers exist only on the five characterized routes, and compaction refuses
// rather than compact a stream whose pairing it cannot establish.
var ErrCompactionUnsupported = errors.New("compaction is not performed on this pair by this build")

// ErrCompactionSourceUnsupported reports a compaction request over a read the closure does not
// characterize (an archive projection). It is answered after the read, so it is a failed conversion
// rather than a usage error: the command line was valid; this read is what the build cannot compact.
var ErrCompactionSourceUnsupported = errors.New("compaction is not performed on this read by this build")

// IsCompactionRefusal reports whether a run failed because of the compaction flags on its invocation.
// The CLI answers these with the usage exit code -- the caller's next move is a different command line.
// A read-dependent refusal (an archive projection) is deliberately not in this class.
func IsCompactionRefusal(err error) bool {
	return errors.Is(err, ErrBadCompaction) || errors.Is(err, ErrCompactionUnsupported)
}

// CompactionDisposition* are the per-record compaction states the 0009d disposition table gains. They
// are distinct from that table's own planned/disposition columns: a record may be emitted by the writer
// and compacted here, or emitted untouched because it is protected.
const (
	CompactionDispositionProtected = "protected"
	CompactionDispositionCompacted = "compacted"
	CompactionDispositionUnchanged = "unchanged"
	CompactionDispositionOmitted   = "omitted"
)

// The span kinds and actions the audit reports.
const (
	CompactionSpanDialogue  = "dialogue"
	CompactionSpanToolInput = "tool_call_input"
	CompactionSpanResult    = "tool_result"

	compactionActionNormalized    = "normalized"
	compactionActionExcerpted     = "excerpted"
	compactionActionCondensedJSON = "condensed_json"
)

// The two 0009d plan columns' values on a run with no selection lowering: the identity pass carried every
// record of the read and executed no writer plan, so a row states what that pass did rather than claiming
// an emission count no writer reported.
const (
	compactionPlanKept        = "keep"
	compactionDispositionKept = "kept"
)

// The conversion-loss categories a compacted run adds (docs/goals/archive/0010-selective-compaction.md).
const (
	compactionLossDialogue   = "compacted_dialogue"
	compactionLossResults    = "compacted_tool_results"
	compactionLossToolInputs = "compacted_tool_inputs"
)

// CompactionReport is the machine-readable audit of one compacted conversion
// (conversion.compaction). It never holds a record body, a tool argument or a secret.
type CompactionReport struct {
	Policy           string              `json:"policy"`
	MaxBytes         int                 `json:"max_bytes"`
	DialogueMaxBytes int                 `json:"dialogue_max_bytes,omitempty"`
	ProtectRecent    int                 `json:"protect_recent"`
	EligibleRegions  []string            `json:"eligible_regions"`
	ProtectedRegions CompactionProtected `json:"protected_regions"`
	NotApplicable    *SelectionClass     `json:"not_applicable_regions,omitempty"`
	CompactedSpans   []CompactionSpan    `json:"compacted_spans"`
	Totals           CompactionTotals    `json:"totals"`
	Detail           string              `json:"detail,omitempty"`
}

// CompactionProtected is the protected set broken down by the reason each region carries. A record
// protected for more than one reason appears in each reason's class; the classes are not disjoint.
type CompactionProtected struct {
	ExplicitProtect SelectionClass `json:"explicit_protect"`
	RecentTail      SelectionClass `json:"recent_tail"`
	CompactBoundary SelectionClass `json:"compact_boundary"`
	SystemRecord    SelectionClass `json:"system_record"`
}

// CompactionSpan is one text value compaction changed, named by the record it sits on.
type CompactionSpan struct {
	Ordinal        int    `json:"ordinal"`
	Position       int    `json:"position"`
	Kind           string `json:"kind"`
	ToolUseID      string `json:"tool_use_id,omitempty"`
	OriginalBytes  int    `json:"original_bytes"`
	CompactedBytes int    `json:"compacted_bytes"`
	OriginalSHA256 string `json:"original_sha256"`
	Action         string `json:"action"`
}

// CompactionTotals reconciles the report: records_compacted counts records with at least one span, and
// the byte totals are the spans' own sums.
type CompactionTotals struct {
	RecordsInspected int `json:"records_inspected"`
	RecordsProtected int `json:"records_protected"`
	RecordsCompacted int `json:"records_compacted"`
	RecordsUnchanged int `json:"records_unchanged"`
	OriginalBytes    int `json:"original_bytes"`
	CompactedBytes   int `json:"compacted_bytes"`
	BytesSaved       int `json:"bytes_saved"`
}

// compactionSettings is one request's validated shape: the policy, its effective limits, the tail guard,
// and the two ordinal specifications as parsed regions.
type compactionSettings struct {
	policy        string
	maxBytes      int
	dialogueBytes int
	protectRecent int
	regions       []selectionRegion
	regionsSet    bool
	protect       []selectionRegion
	protectSet    bool
}

// compactionRequested answers whether the invocation asked for compaction at all: the presence of any
// of the five flags, whatever it named. A `--compact ""` is still the caller asking, and reading it as
// the flag's absence is how a run would silently convert without the transform.
func compactionRequested(opts ContinueOptions) bool {
	return opts.Compact != nil || opts.CompactRegions != nil || opts.Protect != nil ||
		opts.ProtectRecent != nil || opts.CompactMaxBytes != nil
}

func compactionFlags(opts ContinueOptions) string {
	var supplied []string
	for _, flag := range []struct {
		name string
		set  bool
	}{
		{"--compact", opts.Compact != nil},
		{"--compact-regions", opts.CompactRegions != nil},
		{"--protect", opts.Protect != nil},
		{"--protect-recent", opts.ProtectRecent != nil},
		{"--compact-max-bytes", opts.CompactMaxBytes != nil},
	} {
		if flag.set {
			supplied = append(supplied, flag.name)
		}
	}
	return strings.Join(supplied, ", ")
}

// CheckCompactionRequest answers the compaction request's own refusals before anything is read: the
// dependent flags' presence, the pair, and the flags' grammar and values. The core asks this again
// before it resolves a home or opens a source, and after the read for what only the read can answer.
func CheckCompactionRequest(opts ContinueOptions) error {
	if !compactionRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	supplied := compactionFlags(opts)
	// Compaction depends on the same call↔result closure and active-line answers selection does, so it
	// is performed on exactly the pairs the route table gives a selection lowering. The pair is answered
	// before the flags' own grammar, as the selection gate answers it: a pair that performs no compaction
	// refuses every flag with the same name, dependent or not.
	if !selectionPair(route, opts.Ref) {
		return fmt.Errorf("%w: %s is refused on this pair (this run reads %q and writes %q). "+
			"Compaction is performed on the pairs with a selection lowering (%s), and every other pair "+
			"is refused by name", ErrCompactionUnsupported, supplied, opts.Ref.Provider, route.Name,
			selectionPairSentence(selectionPairNames()))
	}
	if opts.Compact == nil {
		return fmt.Errorf("%w: %s is refused without --compact: the policy is what enables the "+
			"transform, and every other compaction flag is one of its settings", ErrBadCompaction, supplied)
	}
	_, err = newCompactionSettings(opts)
	return err
}

// newCompactionSettings validates the flags' own values and answers their effective settings.
func newCompactionSettings(opts ContinueOptions) (compactionSettings, error) {
	settings := compactionSettings{protectRecent: compactionDefaultProtectRecent}
	policy := *opts.Compact
	switch policy {
	case CompactionPolicyLight:
		settings.policy = policy
		settings.maxBytes = compactionLightMaxBytes
	case CompactionPolicyDense:
		settings.policy = policy
		settings.maxBytes = compactionDenseMaxBytes
	default:
		return compactionSettings{}, fmt.Errorf(
			"%w: --compact names %q; the policies are %s and %s (case-sensitive)",
			ErrBadCompaction, *opts.Compact, CompactionPolicyLight, CompactionPolicyDense)
	}
	if opts.CompactRegions != nil {
		regions, err := parseCompactionSpec("--compact-regions", *opts.CompactRegions)
		if err != nil {
			return compactionSettings{}, err
		}
		settings.regions, settings.regionsSet = regions, true
	}
	if opts.Protect != nil {
		regions, err := parseCompactionSpec("--protect", *opts.Protect)
		if err != nil {
			return compactionSettings{}, err
		}
		settings.protect, settings.protectSet = regions, true
	}
	for _, region := range settings.regions {
		for _, guard := range settings.protect {
			if !region.overlaps(guard) {
				continue
			}
			return compactionSettings{}, fmt.Errorf(
				"%w: --compact-regions region %q and --protect region %q name a common ordinal; "+
					"an explicit conflict is refused rather than resolved", ErrBadCompaction,
				region.spell(), guard.spell())
		}
	}
	if opts.ProtectRecent != nil {
		if *opts.ProtectRecent < 0 {
			return compactionSettings{}, fmt.Errorf(
				"%w: --protect-recent names %d; it is a count of carried records at or above 0",
				ErrBadCompaction, *opts.ProtectRecent)
		}
		settings.protectRecent = *opts.ProtectRecent
	}
	if opts.CompactMaxBytes != nil {
		if *opts.CompactMaxBytes < compactionMinMaxBytes {
			return compactionSettings{}, fmt.Errorf(
				"%w: --compact-max-bytes names %d; the threshold is at least %d bytes",
				ErrBadCompaction, *opts.CompactMaxBytes, compactionMinMaxBytes)
		}
		settings.maxBytes = *opts.CompactMaxBytes
	}
	// Dense condenses dialogue at the same threshold as everything else; light bounds dialogue only when
	// the caller set an explicit threshold.
	if settings.policy == CompactionPolicyDense || opts.CompactMaxBytes != nil {
		settings.dialogueBytes = settings.maxBytes
	}
	return settings, nil
}

// parseCompactionSpec reads one ordinal specification with --select's grammar; a malformed one is a
// compaction refusal rather than a selection one, because that is the flag the caller wrote.
func parseCompactionSpec(flag, spec string) ([]selectionRegion, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, fmt.Errorf(
			"%w: %s is present with an empty specification: name ordinal values and ranges, as "+
				"regions like 0-5,9,12-", ErrBadCompaction, flag)
	}
	regions, err := parseSelectionSpec(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %s cannot be read: %v", ErrBadCompaction, flag, err)
	}
	return regions, nil
}

// compactionProtection is the set of reasons one carried record is protected, if any.
type compactionProtection struct {
	explicit   bool
	recentTail bool
	boundary   bool
	system     bool
}

func (p compactionProtection) protected() bool {
	return p.explicit || p.recentTail || p.boundary || p.system
}

// compactionPlan is one request resolved against one read: the carried stream the transform may touch,
// the protected set with its reasons, and the eligible set the policy acts on.
type compactionPlan struct {
	settings      compactionSettings
	read          Conversation
	binding       boundSource
	handles       []recordHandle
	carried       map[int]bool
	protected     map[int]compactionProtection
	eligible      map[int]bool
	notApplicable []int
}

// recordOrdinals answers the read's own ordinal values in document order.
func recordOrdinals(read Conversation) []int {
	ordinals := make([]int, len(read.Messages))
	for index, message := range read.Messages {
		ordinals[index] = message.Ordinal
	}
	return ordinals
}

// newCompactionPlan validates the request against the read's own ordinal space and resolves the
// protected, eligible and not-applicable sets. positions is the carried stream in the read's order.
func newCompactionPlan(
	read Conversation, binding boundSource, positions []int, settings compactionSettings,
) (*compactionPlan, error) {
	if len(read.Messages) == 0 && (settings.regionsSet || settings.protectSet) {
		return nil, fmt.Errorf(
			"%w: the read returned no records, so --compact-regions and --protect have no ordinal to "+
				"name (the read's ordinal space is empty)", ErrBadCompaction)
	}
	ordinals := recordOrdinals(read)
	space := ordinalSpaceOf(ordinals)
	spelled := strings.Join(spellOrdinalRuns(ordinals), ",")
	if settings.regionsSet {
		if err := checkCompactionRegions(settings.regions, space, spelled, "--compact-regions"); err != nil {
			return nil, err
		}
	}
	if settings.protectSet {
		if err := checkCompactionRegions(settings.protect, space, spelled, "--protect"); err != nil {
			return nil, err
		}
	}
	handles := binding.recordHandles()
	carried := make(map[int]bool, len(positions))
	for _, position := range positions {
		carried[position] = true
	}
	plan := &compactionPlan{
		settings:  settings,
		read:      read,
		binding:   binding,
		handles:   handles,
		carried:   carried,
		protected: make(map[int]compactionProtection, len(positions)),
		eligible:  make(map[int]bool, len(positions)),
	}
	// The tail guard is a count of carried records, so it is read as one: only the smaller of the
	// caller's N and the stream's own length can name a record, and N itself sizes nothing.
	tail := 0
	if settings.protectRecent > 0 {
		tail = settings.protectRecent
		if tail > len(positions) {
			tail = len(positions)
		}
	}
	for index, position := range positions {
		message := read.Messages[position]
		protection := compactionProtection{
			explicit:   settings.protectSet && regionsName(settings.protect, message.Ordinal),
			recentTail: index >= len(positions)-tail,
			boundary:   message.IsCompactBoundary,
			system:     message.IsSystem,
		}
		if protection.protected() {
			plan.protected[position] = protection
			continue
		}
		if settings.regionsSet && !regionsName(settings.regions, message.Ordinal) {
			continue
		}
		plan.eligible[position] = true
	}
	for position, message := range read.Messages {
		if carried[position] {
			continue
		}
		named := (settings.regionsSet && regionsName(settings.regions, message.Ordinal)) ||
			(settings.protectSet && regionsName(settings.protect, message.Ordinal))
		if named {
			plan.notApplicable = append(plan.notApplicable, message.Ordinal)
		}
	}
	return plan, nil
}

// checkCompactionRegions refuses a specification against the read's own ordinal values, naming the space
// the caller has to write against rather than a min..max range that would claim values no record holds.
func checkCompactionRegions(
	regions []selectionRegion, space OrdinalSpace, spelled, flag string,
) error {
	check := func(ordinal int) error {
		if ordinal >= space.Min && ordinal <= space.Max {
			return nil
		}
		return fmt.Errorf(
			"%w: %s names ordinal %d, which the read's own ordinals do not hold: the read returned "+
				"%d record(s) at ordinals %s, and a compaction specification names values from that space",
			ErrBadCompaction, flag, ordinal, space.Records, spelled)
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

// carriedPositions answers the carried stream's positions in the read's own order: every record when no
// selection ran, else the delivered records' positions in the binding.
func carriedPositions(binding boundSource, selection *closedSelection) ([]int, error) {
	if selection == nil {
		return allPositions(binding), nil
	}
	handles := binding.recordHandles()
	positionOf := make(map[recordHandle]int, len(handles))
	for index, handle := range handles {
		positionOf[handle] = index
	}
	positions := make([]int, 0, len(selection.records))
	for _, record := range selection.records {
		position, placed := positionOf[record.id]
		if !placed {
			return nil, errBindingGap
		}
		positions = append(positions, position)
	}
	return positions, nil
}

// allPositions answers every surfaced record's position in the read's order.
func allPositions(binding boundSource) []int {
	handles := binding.recordHandles()
	positions := make([]int, len(handles))
	for index := range handles {
		positions[index] = index
	}
	return positions
}

// wholeReadSelection is the implicit closed selection a compaction run needs when the caller named no
// --select: the read's own ordinal values, carried whole. Binding it to the read's ordinals (rather than
// to 0..n-1) keeps a source whose ordinals are its own numbering carried correctly.
func wholeReadSelection(read Conversation) (closedSelection, error) {
	selection, _, err := selectFrom(read, strings.Join(spellOrdinalRuns(recordOrdinals(read)), ","), false)
	return selection, err
}
