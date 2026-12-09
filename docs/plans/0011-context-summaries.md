# Plan — 0011 Context Summaries

**Goal:** `docs/goals/archive/0011-context-summaries.md` (refined to `Ready` at `519057f`).

## Outcome

One deterministic, offline summary representation (`ccc-summary/v1`) with two surfaces:

- `ccc summarize <provider>:<session>` inspects and exports `brief`, `evidence` or `decisions` as a
  Markdown envelope or JSON artifact, without converting or installing anything.
- `ccc continue ... --summary STYLE|--summary-file PATH` carries one explicitly marked
  `[ccc:summary …]` handoff record into a target continuation, in `prepend` or `replace` mode.

No LLM, network, credential or cost path is added. External prose enters only through an explicit
`--summary-file`, is labelled `origin: external-file`, and is size/UTF-8/schema/source validated. Every
unflagged conversion, `--select`-only conversion and `--compact`-only conversion stays on its accepted
byte baseline.

## Decomposition

1. `summary_artifact.go` — `SummaryArtifact`, coverage, provenance, sections, canonical digest and the
   summary span walk. All slices are `[]` when empty.
2. `summary_render.go` — the three deterministic body styles, UTF-8-safe excerpts, body bounding and the
   machine-parseable envelope/marker.
3. `summary_file.go` — external text and `ccc-summary/v1` JSON validation, size bound, UTF-8 and source
   match.
4. `summary.go` — sentinel errors, pre-read gating, settings, region and replace/closure planning,
   combined stream construction, report accretion and disposition merge.
5. `summarize.go` — standalone read-only core API over the inherited reader.
6. `cmd/ccc/summarize.go`, `cmd/ccc/main.go`, `cmd/ccc/report.go` — thin CLI surfaces and human block.
7. `continue.go` / `continue_report.go` — pipeline order `read → select → compact → summarize → lower`,
   `conversion.summary`, the `summary` disposition column and summary losses.
8. `scripts/codex-selected-native-check.py` — `--summary`, `--summary-mode`, `--summary-file` and the
   artifact round trip, with stdlib cases in `scripts/tests/`.

## Contract decisions

- **Route scope:** the same five seam pairs as selection and compaction; the pair is answered before
  dependent-flag grammar, before configuration and before any source read.
- **Tree linkage:** with no delivered compaction boundary the summary record is the first written
  record and the first kept record hangs off it; with one, the handoff follows the last delivered
  boundary and, when that boundary is on the line of the last kept record, the record carrying that
  line past it hangs off the handoff. A resumed harness rebuilds its context from the last boundary it
  reads, so either way a tree loader's active path reaches the handoff; a boundary off that line leaves
  the handoff a plain file-order predecessor rather than moving kept records to another branch. A
  retained record whose source parent lies in the replaced prefix and that no splice covers is counted
  as an unresolved source parent rather than re-parented.
- **Replace closure:** the default retained tail is the last two carried records. When a call and its
  result fall on opposite sides of the retained/replaced boundary, the counterpart is pulled into the
  retained tail (`retained_closure_regions`); `--strict-selection` refuses the split instead.
- **Regions:** `--summary-regions` names summarized carried ordinals; a named ordinal excluded by
  `--select` is reported in `not_applicable_regions` and never revived.
- **External files:** the file must be non-empty valid UTF-8 and no larger than the reader's 16 MiB
  container cap; plain text is additionally at or below `--summary-max-bytes`, and a JSON artifact's
  decoded body is too, because provenance carries one entry per summarized record. A JSON artifact must
  name `ccc-summary/v1` and the converted provider/session. The body is emitted under
  `origin=external-file` and the declared style (or `external`).
- **Bounded output:** excerpts and the whole body snap to UTF-8 rune boundaries; `truncated` is stated
  only when the budget actually cut the generated body.
- **Digests:** `source_records_sha256` hashes the summarized records' raw source fields (length-prefixed,
  OS-independent); `summary_sha256` hashes the emitted body bytes. Invalid source UTF-8 is sanitized in
  the body but not in the digest.

## Verification matrix

| Area | Commands / tests |
| --- | --- |
| Core artifact | `TestSummaryStylesAreDeterministicAndDistinct`, `TestSummaryArtifactSerializesEmptySlicesAsArrays`, `TestSummaryInvalidUTF8IsSanitizedWhileTheDigestHashesSourceBytes` |
| Dialogue provenance | `TestSummaryRespectsDialogueProvenance` |
| Bounds & edge sessions | `TestSummaryBoundedUTF8NeverSplitsRunes`, `TestSummarySingleTurn…`, `TestSummaryEmptySessionConvertsWithZeroRecords` |
| External files | `TestSummaryExternalFileIsValidatedAndStamped`, `TestSummaryExternalFileRefusals`, `TestSummaryArtifactContainerOutgrowsTheBodyBudget` |
| Gating | `TestSummaryGate…`, `TestSummaryFlagsAreRefusedOutside…`, `TestTheSeamPairsRefuseABadSummaryRequest…` |
| Composition | `TestSummaryComposesWithSelectionAndCompaction`, `TestSummaryNamesNotApplicableRegions…` |
| Multi-route | `TestSummaryLowersEverySeamRouteAndKeepsTheSourceIntact`, `TestSummaryReplacePullsAClosureCounterpartOnEverySeamRoute`, `TestSummaryHandoffFollowsTheLastCompactionBoundary` |
| Native (not a gate step) | `python3 scripts/codex-selected-native-check.py --summary brief --summary-mode replace` |
| Full gate | `env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...`, `env -u GOROOT python scripts/gate.py` |

## Risks

- Tree targets can expose the summary on a sibling root unless the first kept record is linked to it;
  the writer's source-tree mapping is used for the link, and the target's own structural read-back is
  the check.
- `replace` changes record counts; every writer's plan check is run against the combined stream, while
  the report's disposition table stays one row per source record.
- An external JSON artifact is larger than its body; the default 4096-byte budget can reject a JSON
  artifact that holds a long body. The message names the file size and the effective budget.
