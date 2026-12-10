# Evidence — 0012 Minimal Content Redaction

**Goal:** [`docs/goals/archive/0012-minimal-content-redaction.md`](../goals/archive/0012-minimal-content-redaction.md)  
**Plan:** [`docs/plans/0012-minimal-content-redaction.md`](../plans/0012-minimal-content-redaction.md)  
**Citations:** [`0012-citations.tsv`](0012-citations.tsv)

All Go commands ran in the repository's `ccc/` module with `-tags fts5` and `GOROOT` unset; the host's
`GOROOT` names a different patch release and would otherwise pick the wrong standard library. The
committed fixture is `claude:1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46` (synthetic assignment, URL userinfo,
email, Luhn card, formatted phone, a custom marker and multi-byte CJK/emoji) and
`codex:3f8b1d24-6a9c-4e07-b52d-8c1f70a9e3d6` (the source-direction shape). Source reads addressed the
fixture trees through `CLAUDE_PROJECTS_DIR`/`CODEX_SESSIONS_DIR` with `AGENTSVIEW_DATA_DIR` at a scratch
directory; installs went to scratch target homes, never a real harness home.

## 1. Deterministic core

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedaction(Builtin|Markers|Resolution|IsDeterministic|JSON|MultiByte|Report|Preserve)' ./internal/ccc/
=== RUN   TestRedactionBuiltinRulesReplaceHighSignalSpansWithoutFalsePositives
--- PASS: TestRedactionBuiltinRulesReplaceHighSignalSpansWithoutFalsePositives (0.00s)
--- PASS: TestRedactionMarkersKeepThePrefixAndHashTheMatchedBytes (0.00s)
--- PASS: TestRedactionResolutionIsLeftmostLongestAndNeverDoubleRedacts (0.00s)
--- PASS: TestRedactionIsDeterministicAcrossMatchersAndRuns (0.00s)
--- PASS: TestRedactionJSONToolPayloadsStayValidAndCatchEscapedSecrets (0.00s)
--- PASS: TestRedactionMultiByteContextSurvivesWithoutSplittingARune (0.00s)
--- PASS: TestRedactionReportReconcilesSpansTotalsAndDispositions (0.00s)
--- PASS: TestRedactionReportSerializesEmptyCollectionsAsArrays (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc
```

The first test's 29 sub-cases include the false-positive arms the goal names: a UUID-shaped SHA, an ISO
timestamp, `localhost:8080`, a non-Luhn 16-digit number, a bare 16-digit number, a short assignment, two
placeholder assignments and `Basic authentication` prose all answer no match. Its positive arms answer
the marker shape and rule ids (`secrets:github_token`, `secrets:bearer_token`, `pii:email`,
`pii:payment_card`, …), and `TestRedactionMarkersKeepThePrefixAndHashTheMatchedBytes` pins that
`Authorization: Bearer ` stays legible while the credential value is replaced by the digest of its own
bytes.

`TestRedactionCustomPatternsAreStandaloneAndAuditedByIndex` pins a request with no built-in category:
two supplied expressions answer `custom:1`, `custom:2`, `custom:1`, and the report lists both pattern
digests in the supplied order.

## 2. Zero-leak audit on both surfaces

```text
$ ccc continue claude:1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46 --to codex \
    --target-home "$TARGET_HOME" --target-binary ccc-no-such-target-harness --verify none \
    --redact secrets,pii --redact-pattern 'CCC-CUSTOM-[0-9a-f]{6}'
  narrowed:     redacted_dialogue ×2
  narrowed:     redacted_tool_results ×1
  narrowed:     redacted_tool_inputs ×1
  redaction:    categories pii,secrets,custom, custom patterns 1, eligible [0-4], preserved 0 []
  redacted:     secrets 2, pii 5, custom 1; 4 record(s), 8 span(s), 183 -> 355 bytes
  redaction set: inspected 5, preserved 0, redacted 4, unchanged 1; affected [0-3]
```

The three loss rows count the bodies each rewrite reached — two dialogue messages, one tool-call input
and one tool result — while the eight audited spans are the matches inside those four bodies.

The `--json` document's block, selected members:

```json
{
  "categories": ["pii", "secrets", "custom"],
  "custom_pattern_count": 1,
  "custom_pattern_sha256": ["33917eba310db9ce5880bba42bc9b1d62d54fd6a4a4ee26a61b08a8fdc5f139e"],
  "eligible_regions": ["0-4"],
  "preserved_regions": {"count": 0, "regions": []},
  "category_counts": {"custom": 1, "pii": 5, "secrets": 2},
  "affected_ordinals": ["0-3"],
  "totals": {"records_inspected": 5, "records_preserved": 0, "records_redacted": 4,
             "records_unchanged": 1, "spans_redacted": 8, "original_bytes": 183,
             "replacement_bytes": 355},
  "redacted_spans": [{"ordinal": 0, "position": 0, "kind": "dialogue", "category": "secrets",
                      "rule_id": "secrets:assignment", "original_bytes": 18,
                      "replacement_bytes": 47,
                      "redacted_sha256": "916f4626f2d02e07085873c17f8115790840519094e94114b706573c9749331f",
                      "marker": "[ccc:redacted category=secrets sha256=916f4626]"}]
}
```

`record_dispositions[].redaction` answered `["redacted","redacted","redacted","redacted","unchanged"]`.
Every empty collection is `[]` and `category_counts` is `{}` (pinned by
`TestRedactionReportSerializesEmptyCollectionsAsArrays`).

Negative assertion over the four streams (JSON stdout, human stdout, stderr of the JSON run and stderr
of the human run), each count is `grep -c`:

| fixture value | JSON stdout | human stdout | JSON stderr | human stderr |
| --- | --- | --- | --- | --- |
| `abcabcabcabcabcabc` | 0 | 0 | 0 | 0 |
| `hunter2hunter2` | 0 | 0 | 0 | 0 |
| `redaction.fixture@example.invalid` | 0 | 0 | 0 | 0 |
| `4111 1111 1111 1111` | 0 | 0 | 0 | 0 |
| `202 555 0147` | 0 | 0 | 0 | 0 |
| `CCC-CUSTOM-7f3a9c` | 0 | 0 | 0 | 0 |
| the raw custom expression | 0 | 0 | 0 | 0 |

## 3. Pipeline composition

`TestRedactionComposesWithSelectionCompactionAndSummary` runs `--select 0-3 --redact-regions 0-4
--redact secrets,pii --redact-pattern … --compact light --compact-max-bytes 64 --summary brief` in one
invocation and verifies the installed Codex artifact carries the `[ccc:redacted …]`, `[ccc:compacted
…]` and `[ccc:summary schema=ccc-summary/v1` markers, holds none of the fixture values, reports
`not_applicable_regions = 4`, and leaves the source byte-identical.
`TestRedactionRedactsAnExternalSummaryBody` writes a plain-text handoff holding an assignment and an
email, supplies it through `--summary-file`, and verifies two `kind: "summary_body"` spans with
`ordinal: -1`, `position: -1`, the `redacted_summary_body` loss count 1, the surviving `Handoff:` prose,
and no plaintext in the installed envelope. `TestRedactionZeroMatchIdentityFallbackKeepsTheUnflaggedBytes`
compares the installed artifact of a zero-match `--redact secrets` run with the unflagged baseline
through `keepAllCanonicalForm` (fresh identifiers ignored) and requires ordinary identity bytes.

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedaction(Composes|RedactsAnExternalSummaryBody|ZeroMatch)'
--- PASS: TestRedactionZeroMatchIdentityFallbackKeepsTheUnflaggedBytes (0.22s)
--- PASS: TestRedactionComposesWithSelectionCompactionAndSummary (0.06s)
--- PASS: TestRedactionRedactsAnExternalSummaryBody (0.06s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.864s
```

## 4. Five-route measurements

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run TestRedactionLowersEverySeamRouteAndKeepsTheSourceIntact ./internal/ccc/
    continue_redaction_test.go:194: claude-to-codex: spans=8 categories=map[custom:1 pii:5 secrets:2] totals={RecordsInspected:5 RecordsPreserved:0 RecordsRedacted:4 RecordsUnchanged:1 SpansRedacted:8 OriginalBytes:183 ReplacementBytes:355} artifact=2696 bytes
    continue_redaction_test.go:194: claude-to-pi: spans=8 categories=map[custom:1 pii:5 secrets:2] totals={RecordsInspected:5 RecordsPreserved:0 RecordsRedacted:4 RecordsUnchanged:1 SpansRedacted:8 OriginalBytes:183 ReplacementBytes:355} artifact=2584 bytes
    continue_redaction_test.go:194: claude-to-omp: spans=8 categories=map[custom:1 pii:5 secrets:2] totals={RecordsInspected:5 RecordsPreserved:0 RecordsRedacted:4 RecordsUnchanged:1 SpansRedacted:8 OriginalBytes:183 ReplacementBytes:355} artifact=2840 bytes
    continue_redaction_test.go:194: claude-to-opencode: spans=8 categories=map[custom:1 pii:5 secrets:2] totals={RecordsInspected:5 RecordsPreserved:0 RecordsRedacted:4 RecordsUnchanged:1 SpansRedacted:8 OriginalBytes:183 ReplacementBytes:355} artifact=28672 bytes
    continue_redaction_test.go:194: codex-to-claude: spans=6 categories=map[custom:1 pii:4 secrets:1] totals={RecordsInspected:3 RecordsPreserved:0 RecordsRedacted:2 RecordsUnchanged:1 SpansRedacted:6 OriginalBytes:132 ReplacementBytes:265} artifact=2129 bytes
--- PASS: TestRedactionLowersEverySeamRouteAndKeepsTheSourceIntact (0.62s)
```

The four Claude-target routes answer the same span set, rule ids, ordinals and digests; the Codex route's
three records are its own read's count (the reader folds a `function_call_output` onto the call). Each
route's structural read-back is `state=verified`, its source check `unchanged`, and its source file hash
is identical before and after. `TestRedactionCoalescesACodexApplyPatchUnit` covers the projected
`apply_patch`: one `tool_call_input` span and one marker for a call the reader projects across two file
rows.

## 5. Native Codex load (not a gate step)

```text
$ env -u GOROOT python scripts/codex-selected-native-check.py --redact secrets,pii
source:      ccc\internal\ccc\testdata\fixtures\claude\-home-user-code-redaction\1e5a7c90-2b4d-4f61-8a3e-7c9d0b1f2a46.jsonl
selection:   0-
redaction:   categories secrets,pii, patterns 1
PASS: ccc builds with the flags upstream ships
PASS: ccc continue converts and installs the selection
PASS: the conversion reports the redaction it performed — categories=['pii', 'secrets', 'custom'], spans=8, totals={'records_inspected': 5, 'records_preserved': 0, 'records_redacted': 4, 'records_unchanged': 1, 'spans_redacted': 8, 'original_bytes': 183, 'replacement_bytes': 355}
PASS: every redaction collection is a JSON array
PASS: the audit's totals are the spans' own sums
PASS: every span names its full digest and the marker it wrote
PASS: every source record carries its redaction disposition
PASS: every redaction loss category is reported as narrowed — redacted_dialogue=2, redacted_tool_results=1, redacted_tool_inputs=1
PASS: the audit counts its custom patterns without echoing them — count=1, digests=1
PASS: the report holds no redacted plaintext or raw pattern — clean
PASS: the target harness's own loader opens the selected session — thread/resume -> 01a25d22-19cb-7360-8bb1-b91226d474cb [legacy]
      userMessage: Check the redaction fixture: password = "[ccc:redacted category=secrets sha256=916f4626]" and the contact [ccc:redacted category=pii sha256=ceb1a046]; 重试预算 🚀 stays beside them.
      agentMessage: The fixture also records card [ccc:redacted category=pii sha256=6a7e0e79] and phone [ccc:redacted category=pii sha256=9a3a64ea] for the redaction test.
PASS: the target's own view omits the excluded marker: 'abcabcabcabcabcabc'
PASS: the target's own view omits the excluded marker: 'hunter2hunter2'
PASS: the target's own view omits the excluded marker: 'redaction.fixture@example.invalid'
PASS: the target's own view omits the excluded marker: '4111 1111 1111 1111'
PASS: the target's own view omits the excluded marker: '202 555 0147'
PASS: the target's own view omits the excluded marker: 'CCC-CUSTOM-7f3a9c'
PASS: the target's own view carries the redaction provenance marker — 522 characters of view
PASS: the committed fixture tree is unchanged — identical
PASS: the converted source copy is unchanged — sha256 c72c77b5c3f91451…
33 check(s) passed, 0 failed, 0 skipped
```

The view lines are the harness's own `thread/read` answer: markers and surrounding multi-byte prose are
present, the synthetic values are absent, and the source copy is unchanged. The pure report reading is
re-derived in the gate by `scripts/tests/test_codex_selected_native_check.py` (50 cases, including one
red arm per assertion).

## 6. Round-1 independent review repairs

Stage 4's first independent review raised eight findings against `d8b9af3`; each is repaired here with a
red-to-green Go test, and the red half was measured rather than asserted:

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestScratch' ./internal/ccc/
    zz_scratch_test.go:26: the raw whole-read selection was refused by the writer: the selection cannot be carried by this route: the record at ordinal 5 (position 5; the specification named it) has no truthful Codex record: the target has no truthful record for the record's own text; the text is system/other-role, unestablished, non-dialogue or whitespace-only evidence that the Codex format cannot carry; the whole selection is refused before installation
    zz_scratch_test.go:42: blocks=1, decoded text="the screenshot names redaction.fixture@example.invalid": the previous pass skipped exactly this payload
```

The first line is `wholeReadSelection` over the shape conversation — the construction the implicit
`--redact` path used — refused with `ErrUnrepresentableSelection` by the Codex lowering. The second is the
reader's own answer for a mixed text-plus-image result, which the previous `blocks > 0` skip dropped
whole. Both scratch arms were deleted after the measurement; the committed arms are the tests below.

| finding | repair | test |
| --- | --- | --- |
| P1 mixed text + non-text `ToolResult` | the text blocks of a block payload are scanned in place; every block that is not text keeps its bytes, and the payload stays valid JSON for all five targets (`redactResultBlocks`) | `TestRedactionRedactsMixedTextAndImageToolResult`, and the shape conversation's own block result end to end |
| P1 implicit `--redact` over the raw read | the implicit path now carries the summary's own delivered set (`summaryLinePositions` → `summaryLinearInactivePositions` for `codex`/`opencode` → `summaryDeliverablePositions`), closes it over the rewritten document through `closeDeliveredStream` (one decision per handle, only delivered records become carried), and hands `withheld`/`inactiveBranch`/`unresolvedParents` to the writer; `carrySourceFacts` keeps the read's pairing answers | `TestRedactionImplicitRunCarriesTheShapesUnflaggedConversionAccepts` (codex, codex + `--compact light`, opencode, pi, omp), `TestRedactionImplicitRunOmitsWithheldRecords` |
| P1 forged markers and per-candidate slicing | `redactionMarkerRanges` answers only what `newRedactionFact` emits (`\[ccc:redacted category=(?:secrets\|pii\|custom) sha256=[0-9a-f]{8}\]`); all candidates are clipped against those ranges and then resolved together leftmost-longest, with an overlapping tail clipped rather than dropped | `TestRedactionRefusesAForgeMarkerPrefix`, `TestRedactionResolvesOverlapsAcrossACanonicalMarker` |
| P2 disposition requirement and zero-match warning | an implicit redaction clears `SelectionDisposition.Requirement`, as an implicit compaction does, and `spans_redacted == 0` appends `redaction: <detail>` to `result.Warnings` | `TestRedactionZeroMatchWarnsAndImplicitRowsCarryNoRequirement` |
| P2 JSON assignment values, keys and re-encoding | an assignment value runs the full rule set first (a `github_token`/`jwt` value keeps its own rule), a whole canonical marker is skipped, and a value that merely starts with the reserved prefix is still rewritten; object keys are scanned with the same matcher; a marshal failure is a named failure instead of a raw-text fallback | `TestRedactionJSONAssignmentValuesNameTheTokenTheyHold` |
| P2 projected `apply_patch` rows and id-less loss keys | every projected row carries the unit head's rewritten input while the audit counts the unit once, and loss rows key on `(position, occurrence slot)` instead of the tool id | `TestRedactionRedactsEveryProjectionRowOfOneInvocation`, `TestRedactionLossesCountTwoIdLessCallsOnOneRecord` |
| P2 `ToolCall.FilePath` and phone rules | the call's recorded path is scanned during record redaction under `kind: "tool_call_input"`, so a `decisions` summary prints the marker; `pii:phone` requires matched parentheses and `pii:phone_intl` a leading non-identifier byte | `TestRedactionRedactsAToolCallsFilePath`, `TestRedactionPhoneRulesRequireAWholeNumber` |
| P3 preserve/`not_applicable`, ordinal order, imported summaries | a `--redact-preserve` ordinal the selection excluded is reported in `not_applicable_regions`; `eligible` is collected in record order; `--summary-file` bodies are redacted in both the artifact and envelope shapes | `TestRedactionPreserveNamesAUnitExcludedBySelect`, `TestRedactionRedactsAnImportedSummaryFile` |

Two disclosures. The review's suggested marker expression spells `[ccc:redacted <category>:<rule>
sha256=<12 hex> bytes=<n>]`, which is not the grammar this build emits — the goal's contract and every
marker written are `[ccc:redacted category=<secrets|pii|custom> sha256=<8 hex>]` — so the strict validator
pins the emitted grammar and the finding's intent (only a genuine marker shields bytes) is what ships.
Second, the implicit arm's loss parity is compared category by category: an OpenCode selected lowering
states `compaction_record_tool_evidence` at zero where its unflagged walk states no row at all, which is
that writer's own selected-path accounting (`opencode_selection_test.go` pins the asymmetry) and not a
redaction omission.

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedaction(ImplicitRun|RedactsMixed|RefusesAForge|ResolvesOverlaps|ZeroMatchWarns|JSONAssignment|RedactsEveryProjection|LossesCountTwo|RedactsAToolCalls|PhoneRules|PreserveNames|RedactsAnImported)' ./internal/ccc/
--- PASS: TestRedactionImplicitRunCarriesTheShapesUnflaggedConversionAccepts (0.77s)
--- PASS: TestRedactionImplicitRunOmitsWithheldRecords (0.06s)
--- PASS: TestRedactionRedactsMixedTextAndImageToolResult (0.00s)
--- PASS: TestRedactionRefusesAForgeMarkerPrefix (0.00s)
--- PASS: TestRedactionResolvesOverlapsAcrossACanonicalMarker (0.00s)
--- PASS: TestRedactionZeroMatchWarnsAndImplicitRowsCarryNoRequirement (0.07s)
--- PASS: TestRedactionJSONAssignmentValuesNameTheTokenTheyHold (0.00s)
--- PASS: TestRedactionRedactsEveryProjectionRowOfOneInvocation (0.00s)
--- PASS: TestRedactionLossesCountTwoIdLessCallsOnOneRecord (0.00s)
--- PASS: TestRedactionRedactsAToolCallsFilePath (0.06s)
--- PASS: TestRedactionPhoneRulesRequireAWholeNumber (0.00s)
--- PASS: TestRedactionPreserveNamesAUnitExcludedBySelect (0.07s)
--- PASS: TestRedactionRedactsAnImportedSummaryFile (0.13s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	1.649s
```

## 7. Round-2 independent review repairs

Stage 4's second independent review raised four findings against `01e6545` (one P1, three P2). Each is
repaired with its own red-to-green Go test, and the red half was measured by stashing only the three
source files the repairs touch:

```text
$ git stash push -- ccc/internal/ccc/redaction_rules.go ccc/internal/ccc/redaction_json.go ccc/internal/ccc/compaction_rebind.go
$ env -u GOROOT go test -count=1 -tags fts5 -run 'TestRedaction(AssignmentForgedMarkerValue|BlockTextKeys|JSONAssignmentPartialMatch|ImplicitCompactionKeeps)' ./internal/ccc/
--- FAIL: TestRedactionImplicitCompactionKeepsTheUnflaggedOmissions (0.11s)
    redaction_review_test.go:300: inactive_branch_records: redacted run reported 0, unflagged run reported 1
    redaction_review_test.go:300: system_records: redacted run reported 0, unflagged run reported 1
    redaction_review_test.go:300: sidechain_messages: redacted run reported 0, unflagged run reported 1
    redaction_review_test.go:300: unpaired_tool_results: redacted run reported 0, unflagged run reported 1
    redaction_review_test.go:307: unresolved_source_parents: redacted run reported 0, unflagged run reported 1
    redaction_review_test.go:307: whitespace_only_dialogue: redacted run reported 0, unflagged run reported 1
--- FAIL: TestRedactionBlockTextKeysAreCaseInsensitiveAndWalkedAsJSON (0.00s)
    redaction_review_test.go:447: the redacted payload still holds "redaction.fixture@example.invalid"
    redaction_review_test.go:447: the redacted payload still holds "abcdefgh12345678"
--- FAIL: TestRedactionAssignmentForgedMarkerValueIsRedactedWholly (0.00s)
    --- FAIL: …/unquoted-remainder: original_bytes = 13, want the whole value's 30 bytes
        the rewritten value still holds "REAL_SECRET": "api_key=[ccc:redacted category=secrets …] fake]REAL_SECRET"
    --- FAIL: …/quoted-token-value: "token=\"[ccc:redacted nope\"" answered [], want the assignment rule
--- FAIL: TestRedactionJSONAssignmentPartialMatchRedactsTheWholeValue (0.00s)
    --- FAIL: …/pii-before-assignment: facts = [{category:pii ruleID:pii:email …}], want the one assignment span the key states
```

| finding | repair | test |
| --- | --- | --- |
| P1 a forged `[ccc:redacted ` prefix in a plaintext assignment | `redactionPlaceholder` treats only the whole marker `newRedactionFact` emits as already redacted; the assignment rule widens a value that opens with the reserved prefix to the value's own end (`redactionAssignmentSpan`), so the bytes a forged prefix sat in front of are rewritten with it, and `token` joins the assignment names | `TestRedactionAssignmentForgedMarkerValueIsRedactedWholly` |
| P2-a `--redact` composed with a compaction that rewrites a record | `rebindSelection` carries `withheld`, `inactiveBranch`, `unresolvedParents` and `unpaired` from the selection it re-binds: a rewrite that preserves record, call and result counts and order cannot make those omissions untrue | `TestRedactionImplicitCompactionKeepsTheUnflaggedOmissions` |
| P2-b a block whose text key is not lowercase, and a text block holding JSON | `redactResultBlocks` selects `text`/`result` members with `strings.EqualFold` (the writer's own reading) and walks each value through `redactJSONText`, which answers non-JSON text exactly as before | `TestRedactionBlockTextKeysAreCaseInsensitiveAndWalkedAsJSON` |
| P2-c a partial match inside an assignment's JSON value | `redactJSONMember` lets a value's own rule stand only when the rewritten value is one whole canonical marker; any other match names only part of the value, so the assignment replaces the whole of it | `TestRedactionJSONAssignmentPartialMatchRedactsTheWholeValue` |

The shape conversation the implicit arm uses now carries a dialogue longer than every compaction
threshold and an orphan tool result, so the composed run has a real compaction span
(`compacted_spans` ≥ 1, `records_compacted` ≥ 1) and an unpaired result to account for; the test
compares the four classes the repair restores, and then the whole loss set with the requested
compaction's own `compacted_*` rows filtered out, against a plain unflagged conversion of the same
session.

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedaction(AssignmentForgedMarkerValue|BlockTextKeys|JSONAssignmentPartialMatch|ImplicitCompactionKeeps|ImplicitRunCarries|RedactsMixed|JSONAssignmentValuesName|RefusesAForgeMarkerPrefix|LowersEverySeamRoute)' ./internal/ccc/
--- PASS: TestRedactionLowersEverySeamRouteAndKeepsTheSourceIntact (0.73s)
--- PASS: TestRedactionImplicitRunCarriesTheShapesUnflaggedConversionAccepts (0.74s)
--- PASS: TestRedactionImplicitCompactionKeepsTheUnflaggedOmissions (0.14s)
--- PASS: TestRedactionRedactsMixedTextAndImageToolResult (0.00s)
--- PASS: TestRedactionBlockTextKeysAreCaseInsensitiveAndWalkedAsJSON (0.00s)
--- PASS: TestRedactionRefusesAForgeMarkerPrefix (0.00s)
--- PASS: TestRedactionAssignmentForgedMarkerValueIsRedactedWholly (0.00s)
--- PASS: TestRedactionJSONAssignmentValuesNameTheTokenTheyHold (0.00s)
--- PASS: TestRedactionJSONAssignmentPartialMatchRedactsTheWholeValue (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	2.026s
```

Three disclosures. The value extension stops at a line break, a double or single quote, a comma, a
semicolon or a closing parenthesis — the value's own end in text — so a forged prefix inside a quoted
assignment (`token="[ccc:redacted nope"`) is rewritten without eating the closing quote. A value that
opens with the marker this build emits is left to the marker clipping, so an already-redacted value is
never re-marked. And `token` is now an assignment name in both the plaintext rule and the JSON key list
because the review's second example was spelled that way; `\btoken` never matches a suffixed name
(`my_token=` has no word boundary before `token`, and the test pins that arm), and the ordinary text
cases the first test keeps (`token ` followed by a token, `Basic authentication` prose) answer what
they answered before. A text block that is itself a JSON document is re-encoded only when the walk
matched inside it, so such a block's own spacing is normalized while its values stay the tool's.

## 8. PR-review repairs (Stage 5b)

`@codex review` on PR #44 raised two findings against `a2724e5` (one P1, one P2), both in
`redaction_rules.go`. Each is repaired with its own red-to-green Go test, and the red half was measured
by stashing that one source file:

```text
$ git stash push -- ccc/internal/ccc/redaction_rules.go
$ env -u GOROOT go test -count=1 -tags fts5 -run 'TestRedaction(PlaceholderExemptionIsWholeValueOnly|PiecesPastOneMarkerStartAtTheCursor)' ./internal/ccc/
--- FAIL: TestRedactionPlaceholderExemptionIsWholeValueOnly (0.00s)
    redaction_test.go:122: "your_api_key_here" is a whole stand-in, want the exemption
    redaction_test.go:122: "placeholder" is a whole stand-in, want the exemption
    redaction_test.go:122: "xxx" is a whole stand-in, want the exemption
    redaction_test.go:128: "v3ry$ecret123" holds a stand-in's punctuation but is not one
    redaction_test.go:128: "a{b}c<d>123456" holds a stand-in's punctuation but is not one
    redaction_test.go:128: "abc$defgh" holds a stand-in's punctuation but is not one
    redaction_test.go:128: "pa{ss}word123" holds a stand-in's punctuation but is not one
    redaction_test.go:128: "<not-a-placeholder" holds a stand-in's punctuation but is not one
    redaction_test.go:135: "password=\"v3ry$ecret123\"" answered [], want the labeled value's own span
    redaction_test.go:139: the labeled value survived: "password=\"v3ry$ecret123\""
    redaction_test.go:135: "api_key=\"a{b}c<d>123456\"" answered [], want the labeled value's own span
    redaction_test.go:139: the labeled value survived: "api_key=\"a{b}c<d>123456\""
    redaction_test.go:155: {"password":"v3ry$ecret123"} answered [] over "{\"password\":\"v3ry$ecret123\"}", want one assignment span in valid JSON
    redaction_test.go:159: the JSON value survived: "{\"password\":\"v3ry$ecret123\"}"
    redaction_test.go:155: {"api_key":"a{b}c<d>123456"} answered [] over "{\"api_key\":\"a{b}c<d>123456\"}", want one assignment span in valid JSON
    redaction_test.go:159: the JSON value survived: "{\"api_key\":\"a{b}c<d>123456\"}"
--- FAIL: TestRedactionPiecesPastOneMarkerStartAtTheCursor (0.00s)
    redaction_test.go:252: facts = [{category:custom ruleID:custom:1 originalBytes:60 replacementBytes:46 sha256:67793dc430a4f500c921cff2c84a2b074ccd030a526945d10b871f2eccf9203b marker:[ccc:redacted category=custom sha256=67793dc4]} {category:custom ruleID:custom:1 originalBytes:5 replacementBytes:46 sha256:304b4a90a76a1cbe4c112e074b30e75181f54df43d60f883597457844293b341 marker:[ccc:redacted category=custom sha256=304b4a90]}] over "[ccc:redacted category=custom sha256=67793dc4][ccc:redacted category=pii sha256=3fc4ccfe][ccc:redacted category=custom sha256=304b4a90]", want one piece per unmarked segment
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.411s
FAIL
```

The 60-byte piece of the second failure is the P2 finding itself: it opens at the match's start rather
than at the cursor past the first marker, so it holds that marker and replaces it with a digest
computed over the marker's own bytes.

| finding | repair | test |
| --- | --- | --- |
| P1 `4866688776` an overbroad `redactionPlaceholderName` exempting any value holding `$`, `{`, `}`, `<` or `>` | the exemption reads the whole value against the stand-in shapes alone — `$NAME`, `${NAME}` (a `:-` default included), `{{name}}`, `<name>` — plus the plain stand-in words (`changeme`, `example`, `placeholder`, `redacted`, `xxx`, a `your_`/`your-` prefix, …). A value that merely holds one of those bytes is the value, so `password="v3ry$ecret123"`, `{"password":"v3ry$ecret123"}` and `{"api_key":"a{b}c<d>123456"}` each answer the assignment span | `TestRedactionPlaceholderExemptionIsWholeValueOnly` |
| P2 `4866688784` `redactionUnmarkedPieces` opening each piece at the match's start | every emitted piece starts at `cursor` and `cursor` advances past each marker, so a match spanning two markers answers the three strictly disjoint segments around them and both markers stay byte-identical | `TestRedactionPiecesPastOneMarkerStartAtTheCursor` |

Three disclosures. The capture class of the assignment rule moved with the exemption:
`[^\s"',;)\]}>]` became `[^\s"',;)\]]`, because `<redacted>`, `<YOUR_TOKEN>`, `${API_KEY}` and
`{{API_KEY}}` all end in a byte the old class cut off, and a value read one byte short of its closing
bracket is not the stand-in it spells. The old exemption hid that truncation — a capture of
`<redacted` still held a `<` — so reading whole values is what makes the capture reach a stand-in's
own `}` and `>`. `)` and `]` stay out of the class for the reasons Stage 4's disclosure gives: a `]`
closes the marker text the widening rule carries, and both close a prose or shell argument. Nothing
outside an assigned value changes: the stand-in words are whole values (`example`, `changeme`,
`placeholder`, `redacted`, `xxx`, a `your_`/`your-` prefix), a shape a random credential does not take,
and every other value is redacted even when it holds the stand-in punctuation — the residue this
repair risks is a redacted stand-in, never a published secret.

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedaction(PlaceholderExemptionIsWholeValueOnly|PiecesPastOneMarkerStartAtTheCursor|BuiltinRulesReplaceHighSignalSpansWithoutFalsePositives|RedactsTheBytesAMatchHoldsOutsideAnExistingMarker|ResolvesOverlapsAcrossACanonicalMarker|AssignmentForgedMarkerValueIsRedactedWholly|JSONToolPayloadsStayValidAndCatchEscapedSecrets|JSONAssignmentValuesNameTheTokenTheyHold)' ./internal/ccc/
--- PASS: TestRedactionAssignmentForgedMarkerValueIsRedactedWholly (0.00s)
--- PASS: TestRedactionResolvesOverlapsAcrossACanonicalMarker (0.00s)
--- PASS: TestRedactionJSONAssignmentValuesNameTheTokenTheyHold (0.00s)
--- PASS: TestRedactionBuiltinRulesReplaceHighSignalSpansWithoutFalsePositives (0.00s)
--- PASS: TestRedactionPlaceholderExemptionIsWholeValueOnly (0.00s)
--- PASS: TestRedactionRedactsTheBytesAMatchHoldsOutsideAnExistingMarker (0.00s)
--- PASS: TestRedactionPiecesPastOneMarkerStartAtTheCursor (0.00s)
--- PASS: TestRedactionJSONToolPayloadsStayValidAndCatchEscapedSecrets (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.410s
```

## 9. Re-review R1b: an assignment value's own end

Neon's R1b pass on `136666b` raised one P2 against the assignment rule, and it supersedes §8's
capture-class disclosure. Reading whole values had widened that class to `[^\s"',;)\]]` so a stand-in's
own `}` and `>` could be captured, and the same class then handed the value the closing delimiter of the
brace or tag around it: `{api_key=secret123}` became `{api_key=[ccc:redacted …]` without its `}`, and
`{api_key=${API_KEY}}` captured `${API_KEY` one byte short of the stand-in, so the exemption could not
see the shape and the value was redacted.

The repair reads a value by the shape that states its own end. An unquoted value stops at `}` and `>`;
a stand-in carrying one of those bytes is matched as the whole shape it is before the plain run can cut
it short; and a value inside quotes is read to its own quote pair, so `{`, `}` and `<`/`>` inside it are
ordinary bytes. The three arms share one label list and one `secrets:assignment` identity. Red half,
measured by stashing `redaction_rules.go` alone:

```text
$ git stash push -- ccc/internal/ccc/redaction_rules.go
$ env -u GOROOT go test -count=1 -tags fts5 -run 'TestRedactionAssignmentKeepsTheTextsDelimiters' ./internal/ccc/
--- FAIL: TestRedactionAssignmentKeepsTheTextsDelimiters (0.00s)
    --- FAIL: TestRedactionAssignmentKeepsTheTextsDelimiters/braced-value (0.00s)
        redaction_review_test.go:565: original_bytes = 10, want the value's 9 bytes
        redaction_review_test.go:569: "{api_key=secret123}" became "{api_key=[ccc:redacted category=secrets sha256=d18206f4]", want the delimiter around the value kept
    --- FAIL: TestRedactionAssignmentKeepsTheTextsDelimiters/tagged-value (0.00s)
        redaction_review_test.go:565: original_bytes = 10, want the value's 9 bytes
        redaction_review_test.go:569: "<env api_key=secret123>" became "<env api_key=[ccc:redacted category=secrets sha256=b3feebbd]", want the delimiter around the value kept
    --- FAIL: TestRedactionAssignmentKeepsTheTextsDelimiters/forged-prefix-in-a-brace (0.00s)
        redaction_review_test.go:565: original_bytes = 31, want the value's 30 bytes
        redaction_review_test.go:569: "{api_key=[ccc:redacted fake]tail-secret}" became "{api_key=[ccc:redacted category=secrets sha256=21ff8e5a]", want the delimiter around the value kept
    redaction_review_test.go:578: "{api_key=${API_KEY}}" is a whole stand-in, want it and its delimiter kept: "{api_key=[ccc:redacted category=secrets sha256=7e434cf6]" (1 fact(s))
    redaction_review_test.go:578: "<env api_key=<YOUR_TOKEN>>" is a whole stand-in, want it and its delimiter kept: "<env api_key=[ccc:redacted category=secrets sha256=ae181aab]" (1 fact(s))
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.555s
```

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedactionAssignmentKeepsTheTextsDelimiters' ./internal/ccc/
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters/braced-value
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters/tagged-value
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters/double-quoted-value
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters/single-quoted-value
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters/stand-in-with-a-tail
=== RUN   TestRedactionAssignmentKeepsTheTextsDelimiters/forged-prefix-in-a-brace
--- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters (0.00s)
    --- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters/braced-value (0.00s)
    --- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters/tagged-value (0.00s)
    --- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters/double-quoted-value (0.00s)
    --- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters/single-quoted-value (0.00s)
    --- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters/stand-in-with-a-tail (0.00s)
    --- PASS: TestRedactionAssignmentKeepsTheTextsDelimiters/forged-prefix-in-a-brace (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.596s
```

| finding | repair | test |
| --- | --- | --- |
| P2 an unquoted assignment value runs past the `}` or `>` that closes the brace or tag around it, and a stand-in one byte short of its own end loses the exemption | the unquoted arm stops at `}` and `>` and reads `${NAME}`, `{{name}}` and `<name>` as the shapes they are; two quoted arms read a value to its own quote pair, so those bytes are ordinary inside it | `TestRedactionAssignmentKeepsTheTextsDelimiters` |

Four disclosures. An unquoted value now ends at `}` and `>`, so an assignment whose bytes stop before
the rule's eight is not matched where the old class would have read past the delimiter; a quoted value
is the spelling that carries those bytes. A value that opens with a stand-in and continues
(`api_key=${API_KEY}tail-secret`) is read as one value and redacted, because the stand-in arm carries the
plain run after it and the exemption needs the whole value to be the stand-in. The forged-prefix
extension (`redactionAssignmentSpan`) stops at the same two bytes, so the braced forged value in the
test keeps its `}`; `]` still does not stop it, because that is the marker's own bracket and the bytes
behind it are what a forged prefix was written to shield. The two quoted arms are separate rules with
the same identity, so a value both arms reach answers one span and the audit names one rule.

## 10. PR #44 Codex review repairs (Stage 5b Round 2)

Codex review `6273245679` raised two P2 findings against `c9776f3`; each was reproduced red before the
fix and verified green afterward:

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedactionJSON(NumbersAndScalarResultsAreScanned|DuplicateKeysAreNeverShadowed)' ./internal/ccc/
    redaction_review_test.go:997: the scalar tool result reported ... SpansRedacted:0 ..., want one span
--- FAIL: TestRedactionJSONNumbersAndScalarResultsAreScanned (0.06s)
    redaction_review_test.go:1073: facts = [] over "{\"api_key\":\"sk-proj-REAL_SECRET_1234567890\",\"api_key\":\"placeholder\"}", want one secrets:api_key span
    redaction_review_test.go:1073: facts = [] over "{\"outer\":{\"token\":\"REAL_SECRET_XYZ123\",\"token\":\"changeme\"}}", want one secrets:assignment span
    redaction_review_test.go:1073: facts = [] over "{\"api_key\":\"abcdefgh123456789\",\"api_key\":\"placeholder\"}", want one secrets:assignment span
    redaction_review_test.go:1109: the duplicate-key tool input reported ... SpansRedacted:0 ..., want one span
--- FAIL: TestRedactionJSONDuplicateKeysAreNeverShadowed (0.06s)
FAIL
```

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestRedactionJSON(NumbersAndScalarResultsAreScanned|DuplicateKeysAreNeverShadowed)' ./internal/ccc/
=== RUN   TestRedactionJSONNumbersAndScalarResultsAreScanned
=== RUN   TestRedactionJSONNumbersAndScalarResultsAreScanned/object-number
=== RUN   TestRedactionJSONNumbersAndScalarResultsAreScanned/array-number
--- PASS: TestRedactionJSONNumbersAndScalarResultsAreScanned (0.06s)
    --- PASS: TestRedactionJSONNumbersAndScalarResultsAreScanned/object-number (0.00s)
    --- PASS: TestRedactionJSONNumbersAndScalarResultsAreScanned/array-number (0.00s)
=== RUN   TestRedactionJSONDuplicateKeysAreNeverShadowed
=== RUN   TestRedactionJSONDuplicateKeysAreNeverShadowed/top-level-duplicate
=== RUN   TestRedactionJSONDuplicateKeysAreNeverShadowed/nested-duplicate
=== RUN   TestRedactionJSONDuplicateKeysAreNeverShadowed/top-level-assignment-duplicate
--- PASS: TestRedactionJSONDuplicateKeysAreNeverShadowed (0.06s)
    --- PASS: TestRedactionJSONDuplicateKeysAreNeverShadowed/top-level-duplicate (0.00s)
    --- PASS: TestRedactionJSONDuplicateKeysAreNeverShadowed/nested-duplicate (0.00s)
    --- PASS: TestRedactionJSONDuplicateKeysAreNeverShadowed/top-level-assignment-duplicate (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.615s
```

| finding | repair | test |
| --- | --- | --- |
| P2 lone numeric tool-result text (`4111111111111111`) and `json.Number` leaves bypass redaction | `isStructuredJSON` restricts JSON-AST walking to `{...}` / `[...]` so scalar payloads run through `matcher.redactText` directly; inside structured JSON, `redactJSONValue` scans `json.Number` leaves and replaces matches with the canonical marker string while keeping valid JSON | `TestRedactionJSONNumbersAndScalarResultsAreScanned` |
| P2 duplicate JSON object keys overwrite earlier secrets when decoded into `map[string]any` | `decodeOrderedJSON` / `encodeOrderedJSON` walk objects as ordered member slices (`redactionJSONObject`), scanning and preserving every occurrence of duplicate keys in both `redactJSONText` and `redactResultBlocks` | `TestRedactionJSONDuplicateKeysAreNeverShadowed` |

## 11. Gate and race

```text
$ env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	123.955s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	76.140s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	3.449s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	1.974s

$ env -u GOROOT python scripts/gate.py
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0012
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3704 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin, and this run does not delete a directory it did not create: ... is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked
  PASS     selftest    Ran 645 tests in 69.112s (rc=0)
  PASS     parity      … | files seen by git: 5928 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   ... | docs/evidence/0012-citations.tsv: 54 row(s) verified | ...
  PASS     secrets     no leaks found in 355 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)

$ { git ls-files --eol; git ls-files --eol --others --exclude-standard; } | grep -c 'i/crlf'
0
```

The portability SKIP is the host's pre-existing cached checkout at another revision, named by the
checker itself; it is not a step this increment changed. Every required step (`parity`, `oraclelock`,
`citations`, `selftest`) is `PASS`, the `test` step runs all four Go packages, the citation manifest
verifies 54 rows for this increment, and the secrets scan finds no leak in the 355 project-owned files.
The EOL command covers tracked and untracked project files and reports zero `i/crlf`; the tracked-only
`git ls-files --eol` reports the same zero.
