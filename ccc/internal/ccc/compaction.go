package ccc

import (
	"errors"
	"fmt"
	"strings"
)

// Deterministic and offline: no model, network or clock, so the same document and options answer the same
// compacted document.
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

var ErrBadCompaction = errors.New("the compaction request cannot be honoured")

var ErrCompactionUnsupported = errors.New("compaction is not performed on this pair by this build")

// Answered after the read, so it is a failed conversion rather than a usage error.
var ErrCompactionSourceUnsupported = errors.New("compaction is not performed on this read by this build")

// A read-dependent refusal (ErrCompactionSourceUnsupported) is deliberately not in this class.
func IsCompactionRefusal(err error) bool {
	return errors.Is(err, ErrBadCompaction) || errors.Is(err, ErrCompactionUnsupported)
}

const (
	CompactionDispositionProtected = "protected"
	CompactionDispositionCompacted = "compacted"
	CompactionDispositionUnchanged = "unchanged"
	CompactionDispositionOmitted   = "omitted"
)

const (
	CompactionSpanDialogue  = "dialogue"
	CompactionSpanToolInput = "tool_call_input"
	CompactionSpanResult    = "tool_result"

	compactionActionNormalized    = "normalized"
	compactionActionExcerpted     = "excerpted"
	compactionActionCondensedJSON = "condensed_json"
)

// The identity pass executed no writer plan, so a row states what it did rather than claiming an emission
// count no writer reported.
const (
	compactionPlanKept        = "keep"
	compactionDispositionKept = "kept"
)

const (
	compactionLossDialogue   = "compacted_dialogue"
	compactionLossResults    = "compacted_tool_results"
	compactionLossToolInputs = "compacted_tool_inputs"
)

// Never holds a record body, a tool argument or a secret.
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

// A record protected for more than one reason appears in each reason's class: the classes are not disjoint.
type CompactionProtected struct {
	ExplicitProtect SelectionClass `json:"explicit_protect"`
	RecentTail      SelectionClass `json:"recent_tail"`
	CompactBoundary SelectionClass `json:"compact_boundary"`
	SystemRecord    SelectionClass `json:"system_record"`
}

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

type CompactionTotals struct {
	RecordsInspected int `json:"records_inspected"`
	RecordsProtected int `json:"records_protected"`
	RecordsCompacted int `json:"records_compacted"`
	RecordsUnchanged int `json:"records_unchanged"`
	OriginalBytes    int `json:"original_bytes"`
	CompactedBytes   int `json:"compacted_bytes"`
	BytesSaved       int `json:"bytes_saved"`
}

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

// A `--compact ""` is still the caller asking; reading it as the flag's absence is how a run would silently
// convert without the transform.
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

func CheckCompactionRequest(opts ContinueOptions) error {
	if !compactionRequested(opts) {
		return nil
	}
	route, err := targetRouteFor(strings.ToLower(strings.TrimSpace(opts.Target)))
	if err != nil {
		return err
	}
	supplied := compactionFlags(opts)
	// The pair is answered before the flags' own grammar, as the selection gate answers it: a pair that
	// performs no compaction refuses every flag with the same name.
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
	// Light bounds dialogue only when the caller set an explicit threshold; dense uses the same one as
	// everything else.
	if settings.policy == CompactionPolicyDense || opts.CompactMaxBytes != nil {
		settings.dialogueBytes = settings.maxBytes
	}
	return settings, nil
}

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

type compactionProtection struct {
	explicit   bool
	recentTail bool
	boundary   bool
	system     bool
}

func (p compactionProtection) protected() bool {
	return p.explicit || p.recentTail || p.boundary || p.system
}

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

func recordOrdinals(read Conversation) []int {
	ordinals := make([]int, len(read.Messages))
	for index, message := range read.Messages {
		ordinals[index] = message.Ordinal
	}
	return ordinals
}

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
	// A count of carried records, never an allocation size: N beyond the stream names nothing.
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

func allPositions(binding boundSource) []int {
	handles := binding.recordHandles()
	positions := make([]int, len(handles))
	for index := range handles {
		positions[index] = index
	}
	return positions
}

// identityPositions answers the position->source mapping of a document that keeps every record it read.
func identityPositions(records int) []int {
	positions := make([]int, records)
	for index := range positions {
		positions[index] = index
	}
	return positions
}

// Bound to the read's own ordinals, not 0..n-1: a source that numbers its own ordinals must stay carried.
func wholeReadSelection(read Conversation) (closedSelection, error) {
	selection, _, err := selectFrom(read, strings.Join(spellOrdinalRuns(recordOrdinals(read)), ","), false)
	return selection, err
}
