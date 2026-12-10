# Plan — 0012 Minimal Content Redaction

**Goal:** `docs/goals/archive/0012-minimal-content-redaction.md` (refined to `Ready` at `328f267`).

## Outcome

One deterministic, offline redaction pass over the bound conversation document:

- `ccc continue … --redact secrets|pii|all [--redact-pattern REGEX]... [--redact-regions SPEC]
  [--redact-preserve SPEC]` rewrites matched spans in place with
  `[ccc:redacted category=… sha256=…]` markers and lowers the result through the target writer.
- `conversion.redaction` is a zero-leak audit: categories, custom-pattern digests, regions, per-record
  dispositions, per-span rule/byte/digest facts, and reconciled totals, never the matched bytes.
- The pipeline is `read → select → redact → compact → summarize → lower`, so compaction excerpts and
  generated summaries see only redacted text, and an external `--summary-file` body is redacted under
  span kind `summary_body`.

No LLM, network, credential or cost path is added. Every unflagged conversion, and every `--select`,
`--compact`, or `--summary` conversion without redaction flags, stays on its accepted byte baseline.

## Decomposition

1. `redaction.go` — sentinel errors and classification, strict request gating, category/pattern/region
   settings, report types (`RedactionReport`, `RedactionSpan`, `RedactionTotals`).
2. `redaction_rules.go` — built-in RE2 tables (`secrets`, `pii`), custom compilation, Luhn validation,
   placeholder rejection, marker construction, leftmost-longest overlap resolution, existing-marker
   protection.
3. `redaction_json.go` — JSON leaf walk for tool inputs/results, including assignment keys whose value
   has no key text inside the string leaf.
4. `redaction_apply.go` — plan, per-record rewrite through `dialogueOf`, invocation-unit coalescing,
   linked-result rule, audit/disposition/totals construction, summary-body absorption.
5. `continue.go` / `continue_report.go` / `summary.go` — pipeline order, `conversion.redaction`, the
   `redaction` disposition column, redaction losses, external-summary-body pass.
6. `cmd/ccc/main.go` / `cmd/ccc/report.go` — repeatable `--redact-pattern`, presence tracking, help
   text, pre-read gates, human `redaction:` block, exit-code mapping.
7. Committed sanitized fixtures (`claude/-home-user-code-redaction/…`, `codex/2026/05/09/…`) and their
   `fixturegen` producers.
8. `scripts/codex-selected-native-check.py` — `--redact` / `--redact-pattern` arm with a pure
   `redaction_checks` reader and stdlib cases in `scripts/tests/`.

## Contract decisions

- **Route scope:** the same five seam pairs as selection, compaction and summary. The pair is answered
  before dependent-flag grammar, pattern compilation, configuration loading and any source read.
- **Regions:** `--redact-regions`/`--redact-preserve` use the `--select` grammar; a syntactic overlap is
  refused, a named ordinal outside the read's ordinal space is refused after the read, and a named
  ordinal excluded by `--select` is reported in `not_applicable_regions` rather than revived.
- **Zero-span fallback:** a rule that matches nothing leaves the writer on its ordinary identity path;
  only `conversion.redaction` and the `redaction: unchanged|preserved|omitted` disposition column are
  added.
- **JSON:** valid JSON tool payloads are walked leaf by leaf, preserving object keys, numbers and
  structure, and re-encoded as valid JSON. Assignment keys (`api_key`, `password`, …) redact their
  string value because the key text is not part of the leaf.
- **Markers:** `[ccc:redacted category=<category> sha256=<first 8 hex>]`; the marker is the replacement,
  so a non-empty record never becomes empty, and surrounding prose, headers and UTF-8 context stay.
- **Zero leak:** errors name flags, indexes, byte counts and RE2 error classes only; reports carry
  ordinals, rule ids, byte lengths, markers and full digests, never plaintext or raw patterns.
- **Dialogue provenance:** text is read through `dialogueOf` and written back through the same authority
  slot (`Dialogue` when projected/non-empty, else `Content`); `Message.Thinking` is untouched and its
  presence is disclosed in `detail`.

## Verification matrix

| Area | Commands / tests |
| --- | --- |
| Rules, markers, overlap, determinism | `TestRedactionBuiltinRulesReplaceHighSignalSpansWithoutFalsePositives`, `TestRedactionMarkersKeepThePrefixAndHashTheMatchedBytes`, `TestRedactionResolutionIsLeftmostLongestAndNeverDoubleRedacts`, `TestRedactionIsDeterministicAcrossMatchersAndRuns` |
| JSON, multi-byte, report contract | `TestRedactionJSONToolPayloadsStayValidAndCatchEscapedSecrets`, `TestRedactionMultiByteContextSurvivesWithoutSplittingARune`, `TestRedactionReportReconcilesSpansTotalsAndDispositions`, `TestRedactionReportSerializesEmptyCollectionsAsArrays` |
| Gating and classification | `TestRedactionCategoriesAreRefusedCaseSensitivelyAndWithoutDuplicates`, `TestRedactionPatternsAreRefusedBeforeAnyRead`, `TestRedactionDependentFlagsAndOverlappingRegionsAreRefused`, `TestRedactionPairIsAnsweredBeforeDependentGrammarAndPatterns`, `TestRedactionEmptySessionNamesItsEmptyOrdinalSpace` |
| CLI surface | `TestRedactionFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened`, `TestTheSeamPairsRefuseABadRedactionRequestBeforeTheSourceIsOpened`, `TestContinueReportsARedactionWithNoPlaintext`, `TestRedactionFlagsAreNamedByTheHelpSurface` |
| Composition | `TestRedactionComposesWithSelectionCompactionAndSummary`, `TestRedactionRedactsAnExternalSummaryBody`, `TestRedactionZeroMatchIdentityFallbackKeepsTheUnflaggedBytes` |
| Provenance and routes | `TestRedactionKeepsDialogueProvenanceAndThinkingUntouched`, `TestRedactionCoalescesACodexApplyPatchUnit`, `TestRedactionLowersEverySeamRouteAndKeepsTheSourceIntact`, `TestRedactionRefusesAnArchiveReadBeforeAnyLowering` |
| Native (not a gate step) | `python scripts/codex-selected-native-check.py --redact secrets,pii` |
| Full gate | `env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...`, `env -u GOROOT python scripts/gate.py` |

## Risks

- The gate's `secrets` scanner reads committed fixtures; the synthetic values are low-entropy invented
  shapes (`abcabc…`, `hunter2hunter2`) rather than credential-shaped high-entropy tokens.
- JSON re-encoding canonicalizes key order and escapes, so a tool input that held a match is valid JSON
  but not byte-identical to the source; the audit names each rewritten span and the read-back verifies
  the target.
- `--summary-file` bodies can grow when a short secret is replaced by a longer marker; the body is
  validated before redaction and the envelope/report state the emitted byte count.
- Redaction does not strip `Message.Thinking`; the audit discloses that boundary rather than implying
  the target carries no reasoning.
