# Plan — 0013 Persisted Reasoning Traces

**Goal:** [`docs/goals/archive/0013-persisted-reasoning-traces.md`](../goals/archive/0013-persisted-reasoning-traces.md)
(refined to `Ready` at `dbf331e`).

## Outcome

One deterministic, offline transform over the persisted plaintext reasoning traces the inherited reader
already surfaced (`Message.Thinking`):

- `ccc continue … --reasoning drop|preserve|excerpt|note` (exact, case-sensitive) with
  `--reasoning-regions`, `--reasoning-preserve` and `--reasoning-max-bytes` is accepted only on the five
  selection-seam routes and only over a characterized source read.
- `pi`, `omp` and `opencode` receive an unsigned native `thinking`/`reasoning` block; `codex` and
  `claude` accept `drop` and `note` only, and `preserve`/`excerpt`/`--reasoning-preserve` are refused by
  name before any source is opened rather than fabricated.
- `conversion.reasoning` is a zero-body-leak audit: mode, budget, target capability, regions, affected
  ordinals, one row per trace (action, omission/truncation flags, byte counts, full digests) and
  reconciled totals; `conversion.record_dispositions[].reasoning` and the three reasoning loss rows
  reconcile with it.
- The pipeline is `read → select → redact → reasoning → compact → summarize → lower`, so an active
  redaction pass rewrites secrets/PII inside every surviving trace before it is excerpted, noted,
  compacted or digested.

No LLM, network, credential or cost path is added. Unflagged, `--select`-only, `--redact`-only,
`--compact`-only and `--summary`-only conversions stay on their accepted byte baselines.

## Decomposition

1. `reasoning.go` — sentinel errors and classification, strict request gating (pair first, then
   mode/flag grammar, then target capability), mode/budget/region settings, the audit and totals types,
   and the one `dropsTrace` predicate redaction and the transform share.
2. `reasoning_transform.go` — plan/apply over the bound document, the four modes, provenance headers,
   UTF-8-safe head/tail excerpting, reasoning-only omission, note envelopes through
   `dialogueOf`/`applyDialogueText`, closing/rebinding the delivered stream, disposition reconciliation.
3. `reasoning_report.go` — action/total reconciliation, loss rows, zero-trace and zero-modification
   detail.
4. `redaction.go` / `redaction_apply.go` — reasoning-aware scanning of `Message.Thinking`, the
   `reasoning_trace` span kind, `redacted_reasoning` loss, and the composition detail.
5. `continue.go` / `continue_report.go` — pipeline position, `conversion.reasoning`, reasoning losses and
   the disposition column.
6. `cmd/ccc/main.go` / `cmd/ccc/report.go` — four flags with presence tracking, pre-read gates, usage
   text, the human `reasoning:` block, exit-code mapping.
7. Committed sanitized fixtures (`claude/-home-user-code-reasoning/…`,
   `codex/2026/05/10/…`) and their `fixturegen` producers: assistant dialogue+reasoning, a
   reasoning-only turn, a non-assistant trace, a multi-byte trace above the excerpt budget and a
   synthetic low-entropy assignment in a trace.
8. `scripts/codex-selected-native-check.py` — `--reasoning drop|note [--reasoning-max-bytes N]` arm with
   a pure `reasoning_checks` reader and stdlib cases in `scripts/tests/`.

## Contract decisions

- **Route scope and order:** the same five seam pairs as selection/redaction/compaction/summary. The pair
  is answered before dependent-flag grammar and target capability, which are both answered before a
  configuration load or a source read. An uncharacterized/archive read is refused after the read
  (`ErrReasoningSourceUnsupported`, exit `1`) with no target file written.
- **Regions:** `--reasoning-regions`/`--reasoning-preserve` use the `--select` grammar; a syntactic
  overlap is refused, a named ordinal outside the read's ordinal space is refused after the read, an
  ordinal named but excluded by `--select` is reported in `not_applicable_regions`, and region
  eligibility scopes every mode (Q-0013-01).
- **Target capability:** `WithholdsReasoningOnly` is the route table's own answer. `preserve` and
  `excerpt` target an unsigned plaintext block, so they and `--reasoning-preserve` are refused on
  `codex`/`claude`; `note` writes an explicit visible dialogue envelope instead, and `drop` writes
  nothing.
- **Markers:** `[ccc:reasoning mode=<mode> source=<provider> ordinal=<N> orig_bytes=<B>
  sha256=<8-hex>]`, with `orig_bytes`/`sha256` computed after any redaction and before the transform.
  An excerpt body is a UTF-8-safe 70/30 head+tail inside the byte budget; a note is a closed
  `[/ccc:reasoning]` envelope. Invalid raw UTF-8 in a modified trace is sanitized.
- **Emptying records:** a drop that leaves a carried record with no trace, no dialogue and no linked
  result omits it from the delivered stream (`record_omitted: true`, `reasoning: dropped`,
  `disposition: omitted`) while the boundary/dialogue/evidence of every other record stays intact; an
  empty delivered set refuses before install. A non-assistant trace emptied this way is omitted too
  (Q-0013-03).
- **Implicit runs:** without `--select`, the carried set is the unflagged conversion's own line/delivery
  filter; a modification yields a `closeDeliveredStream` product carrying the withheld set and the
  inactive/unresolved counts, and an explicit selection is re-bound rather than re-derived. Zero
  modifications fall back to the identity lowering and still report the audit.
- **Zero leak:** when `--redact` is active with `--reasoning`, every trace the transform does not drop is
  scanned before it is excerpted/noted/carried, and redaction's implicit delivery filter leaves
  reasoning-only rows to the reasoning transform (Q-0013-02, Q-0013-04).

## Verification matrix

| Area | Commands / tests |
| --- | --- |
| Drop/preserve/excerpt/note semantics | `TestReasoningDropClearsEveryCarriedTraceAndOmitsReasoningOnlyRecords`, `TestReasoningPreserveKeepsTracesVerbatimAndDropsOutsideNamedRegions`, `TestReasoningExcerptBoundsMultiByteTracesAtRuneBoundaries`, `TestReasoningNoteDemotesTracesIntoVisibleDialogue`, `TestReasoningNoteSeparatesOnlyEstablishedDialogue`, `TestReasoningNoteBoundsMultiByteTracesAtRuneBoundaries` |
| Shape and boundary edges | `TestReasoningSkipsNonAssistantAndCompactBoundaryTraces`, `TestReasoningPreserveFlagProtectsTracesFromNoteAndDrop`, `TestReasoningAllDroppedRefusesAsUnrepresentable`, `TestReasoningEmptySessionIsANoOpAndNamesItsEmptyOrdinalSpace` |
| Audit and determinism | `TestReasoningReportReconcilesTracesTotalsAndDispositions`, `TestReasoningIsDeterministicAndKeepsTheReadBytes`, `TestReasoningNoteTruncationIsCountedAsAnExcerptLoss`, `TestReasoningDispositionNamesEveryExcludedRecord` |
| Request gating | `TestReasoningModeIsRefusedCaseSensitivelyWithoutEchoingTheValue`, `TestReasoningDependentFlagsAndBudgetsAreRefusedBeforeAnyRead`, `TestReasoningPairIsAnsweredBeforeDependentGrammarAndMode`, `TestReasoningTargetCapabilityRefusesPreserveAndExcerptBeforeRead`, `TestReasoningRefusalClassificationExcludesPostReadRefusals`, `TestReasoningRegionsNameTheReadsOwnOrdinalSpace` |
| CLI surface | `TestReasoningFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened`, `TestTheSeamPairsRefuseABadReasoningRequestBeforeTheSourceIsOpened`, `TestReasoningFlagsAreNamedByTheHelpSurface`, `TestContinueReportsReasoningWithoutRawTraceText` |
| Composition and zero leak | `TestReasoningComposesWithSelectionRedactionCompactionAndSummary`, `TestReasoningRedactsSurvivingTracesBeforeNoteAndExcerpt`, `TestReasoningDropScansTheTracesItsRegionsLeaveInPlace`, `TestReasoningZeroTraceIdentityFallbackKeepsTheUnflaggedBytes`, `TestReasoningPreserveWithoutRegionsIsAnAuditedIdentityPass` |
| Routes and source immutability | `TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact`, `TestReasoningRefusesAnArchiveReadBeforeAnyLowering` |
| Native (not a gate step) | `python scripts/codex-selected-native-check.py --reasoning drop`, `--reasoning note`, `--reasoning note --reasoning-max-bytes 64` |
| Full gate | `env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...`, `env -u GOROOT python scripts/gate.py` |

## Risks

- The committed reasoning fixtures carry synthetic low-entropy values (`abcabcabcabcabcabc`) rather than
  credential-shaped tokens, because the gate's `secrets` scanner reads the fixture tree.
- `note` intentionally makes historical reasoning visible as dialogue; the envelope and the
  `reasoning_traces_demoted_to_note` loss disclose that it is not native target reasoning.
- Compaction runs after the transform, so a compacted note or excerpt can truncate a provenance header
  the same way it truncates any dialogue; the audit and the reasoning loss rows remain the authority on
  what the transform wrote.
- Codex's own `thread/read` view truncates very long single messages in the check's printed view; the
  native arm asserts the envelope and the short demoted traces rather than a full 1900-byte body.
