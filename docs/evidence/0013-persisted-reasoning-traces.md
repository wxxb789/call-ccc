# Evidence — 0013 Persisted Reasoning Traces

**Goal:** [`docs/goals/archive/0013-persisted-reasoning-traces.md`](../goals/archive/0013-persisted-reasoning-traces.md)  
**Plan:** [`docs/plans/0013-persisted-reasoning-traces.md`](../plans/0013-persisted-reasoning-traces.md)  
**Citations:** [`0013-citations.tsv`](0013-citations.tsv)

All Go commands ran in the repository's `ccc/` module with `-tags fts5` and `GOROOT` unset; the host's
`GOROOT` names a different patch release and would otherwise pick the wrong standard library. Source
reads addressed the fixture trees through `CLAUDE_PROJECTS_DIR`/`CODEX_SESSIONS_DIR` with
`AGENTSVIEW_DATA_DIR` at a scratch directory; installs went to scratch target homes, never a real
harness home. Committed fixtures are `claude:3d7f2a91-5c4e-4b16-9f82-6a1d0e4c7b53` (assistant
dialogue+reasoning, a reasoning-only turn, a non-assistant trace, a 1,920-byte multi-byte trace and a
synthetic low-entropy assignment inside two traces) and
`codex:8a5c1e34-7b2d-4f90-a6c3-51e8d0b72f46` (two readable reasoning-summary items, one beside dialogue
and one reasoning-only).

## 1. Deterministic core

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestReasoning(Drop|Preserve|Excerpt|Note|Skips|Report|Empty|AllDropped|IsDeterministic)' ./internal/ccc/
--- PASS: TestReasoningPreserveWithoutRegionsIsAnAuditedIdentityPass (0.12s)
--- PASS: TestReasoningDropScansTheTracesItsRegionsLeaveInPlace (0.06s)
--- PASS: TestReasoningNoteTruncationIsCountedAsAnExcerptLoss (0.06s)
--- PASS: TestReasoningDropClearsEveryCarriedTraceAndOmitsReasoningOnlyRecords (0.00s)
--- PASS: TestReasoningPreserveKeepsTracesVerbatimAndDropsOutsideNamedRegions (0.00s)
--- PASS: TestReasoningExcerptBoundsMultiByteTracesAtRuneBoundaries (0.00s)
--- PASS: TestReasoningNoteDemotesTracesIntoVisibleDialogue (0.00s)
--- PASS: TestReasoningSkipsNonAssistantAndCompactBoundaryTraces (0.00s)
--- PASS: TestReasoningReportReconcilesTracesTotalsAndDispositions (0.00s)
--- PASS: TestReasoningEmptySessionIsANoOpAndNamesItsEmptyOrdinalSpace (0.00s)
--- PASS: TestReasoningAllDroppedRefusesAsUnrepresentable (0.00s)
--- PASS: TestReasoningIsDeterministicAndKeepsTheReadBytes (0.00s)
--- PASS: TestReasoningNoteSeparatesOnlyEstablishedDialogue (0.00s)
--- PASS: TestReasoningNoteBoundsMultiByteTracesAtRuneBoundaries (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc
```

`TestReasoningExcerptBoundsMultiByteTracesAtRuneBoundaries` pins the excerpt contract on a
`重试预算🚀` run plus a combining mark and a trace holding an invalid raw byte: the emitted body is
valid UTF-8, at most the `64`-byte budget (separator included), carries
`[ccc:reasoning mode=excerpt source=claude ordinal=1 orig_bytes=… sha256=…]`, and two runs answer the
same bytes. `TestReasoningIsDeterministicAndKeepsTheReadBytes` compares the transformed document and the
audit across two runs and re-checks that the input conversation did not move.

`TestReasoningNoteBoundsMultiByteTracesAtRuneBoundaries` pins the same budget on the note half: a
truncated note body is valid UTF-8, at most `--reasoning-max-bytes`, carries the head/tail separator and
is audited `truncated`; `TestReasoningNoteSeparatesOnlyEstablishedDialogue` pins that a record whose
established dialogue is empty carries the envelope alone (no dangling separator).

The committed fixtures carry assistant dialogue+reasoning, a reasoning-only turn, a non-assistant trace,
the multi-byte trace and the synthetic redactable assignment. A compaction boundary carrying a trace is
exercised synthetically (`TestReasoningSkipsNonAssistantAndCompactBoundaryTraces`): both characterized
readers extract a boundary's summary without a `Thinking` value, so a committed native fixture cannot
hold that combination.

## 2. Request gating and exit classes

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestReasoningMode|TestReasoningDependent|TestReasoningPair|TestReasoningTarget|TestReasoningRefusal|TestReasoningRegions|TestReasoningFlags|TestTheSeamPairs' ./internal/ccc/ ./cmd/ccc/
--- PASS: TestReasoningModeIsRefusedCaseSensitivelyWithoutEchoingTheValue (0.00s)
--- PASS: TestReasoningDependentFlagsAndBudgetsAreRefusedBeforeAnyRead (0.00s)
--- PASS: TestReasoningPairIsAnsweredBeforeDependentGrammarAndMode (0.00s)
--- PASS: TestReasoningTargetCapabilityRefusesPreserveAndExcerptBeforeRead (0.00s)
--- PASS: TestReasoningRefusalClassificationExcludesPostReadRefusals (0.00s)
--- PASS: TestReasoningRegionsNameTheReadsOwnOrdinalSpace (0.00s)
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.608s
--- PASS: TestReasoningFlagsAreRefusedOutsideTheSeamPairsBeforeTheSourceIsOpened (3.02s)
--- PASS: TestTheSeamPairsRefuseABadReasoningRequestBeforeTheSourceIsOpened (0.06s)
--- PASS: TestReasoningFlagsAreNamedByTheHelpSurface (0.00s)
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	3.764s
```

The CLI cases assert exit `2`, no reader call (an injected counting reader) and no file under the
target home for: empty/case-mismatched/unknown modes, dependent flags without `--reasoning`, a budget
with `drop`/`preserve`, out-of-range budgets, malformed/overlapping region specs and
`preserve`/`excerpt`/`--reasoning-preserve` on `codex`/`claude`. They also assert the malformed
specification is not echoed. `TestReasoningRefusesAnArchiveReadBeforeAnyLowering` asserts the
post-read refusal is `ErrReasoningSourceUnsupported`, is not a usage class, writes nothing under the
target home and names the archive read.

## 3. Audit on both surfaces, zero trace bodies

```text
$ ccc continue claude:3d7f2a91-… --to codex --target-home $TARGET_HOME \
    --target-binary ccc-no-such-harness --verify none --reasoning drop
  converted:    codex-rollout-jsonl, 2003 bytes: 4 message(s), 0 tool call(s), 0 tool result(s), 0 boundary(ies), 2 turn(s)
  omitted:      reasoning_traces_dropped ×4
  reasoning:    mode drop, max bytes unlimited, target native reasoning false
  reasoning set: eligible 0-4, preserved 0 [], affected [1-4]
  traces:       found 4, dropped 4, preserved 0, excerpted 0, noted 0, unchanged 0, skipped 0; omitted 1 reasoning-only record(s)
  reasoning bytes: 2180 -> 0 across 5 inspected record(s)
  source file:  unchanged (sha256 ff5b89013ea24a4aebbc247f4816fca051c96223fff5dc729a57bcc433cb5efd, taken before and after the conversion)
```

`--json` with `--reasoning note --reasoning-max-bytes 64`, selected members:

```json
{
  "mode": "note",
  "max_bytes": 64,
  "target_native_reasoning": false,
  "eligible_regions": ["0-4"],
  "preserved_regions": {"count": 0, "regions": []},
  "affected_ordinals": ["1-2", "4"],
  "traces": [
    {"ordinal": 1, "position": 1, "role": "assistant", "reasoning_only": false,
     "action": "noted", "record_omitted": false, "truncated": true,
     "original_bytes": 113, "output_bytes": 202,
     "original_sha256": "e7a27b5a1bc8d0638534750fb4bb91608b8da2bdfabfbe7b30a8fcb7a79146a2",
     "output_sha256": "9216534ec334f9fa89be594dcd06eebb9a88cb059283faa8b49d678eacbe655d"},
    {"ordinal": 3, "position": 3, "role": "user", "action": "skipped_non_assistant",
     "record_omitted": false, "truncated": false, "original_bytes": 79, "output_bytes": 79,
     "original_sha256": "9386aac933c4746684d46ef62b0cbcf2b30a0e4a5fc7169e3f15b3fbac285890",
     "output_sha256": "9386aac933c4746684d46ef62b0cbcf2b30a0e4a5fc7169e3f15b3fbac285890"}
  ],
  "totals": {"records_inspected": 5, "traces_found": 4, "traces_dropped": 0,
             "traces_preserved": 0, "traces_excerpted": 0, "traces_noted": 3,
             "traces_unchanged": 0, "traces_skipped": 1, "reasoning_only_omitted": 0,
             "original_bytes": 2180, "output_bytes": 646}
}
```

`record_dispositions[].reasoning` answered `["unchanged","noted","noted","skipped","noted"]`; the
`--reasoning drop` run answered `["unchanged","dropped","dropped","dropped","dropped"]` with the
reasoning-only row planned `omit`/`omitted`. Neither stdout nor stderr of the human or JSON run holds a
trace body (`TestContinueReportsReasoningWithoutRawTraceText`).

## 4. Pipeline composition and the zero-leak invariant

```text
$ ccc continue claude:3d7f2a91-… --to codex --target-home $TARGET_HOME --target-binary ccc-no-such-harness \
    --verify none --select 0-4 --redact secrets --reasoning note --compact light \
    --compact-max-bytes 512 --protect-recent 0 --summary brief --json
$ jq -c '{reasoning:.conversion.reasoning.totals,
          comp:[.conversion.losses[]|select(.category=="reasoning_traces_demoted_to_note")|.count],
          red:[.conversion.redaction.redacted_spans[]|select(.kind=="reasoning_trace")|.ordinal],
          rows:[.conversion.record_dispositions[]|{o:.ordinal,r:.reasoning,x:.redaction,c:.compaction,s:.summary}]}' report.json
{"reasoning":{"records_inspected":5,"traces_found":4,"traces_dropped":0,"traces_preserved":0,
 "traces_excerpted":0,"traces_noted":3,"traces_unchanged":0,"traces_skipped":1,
 "reasoning_only_omitted":0,"original_bytes":2238,"output_bytes":2598},
 "comp":[3],"red":[1,3],
 "rows":[{"o":0,"r":"unchanged","x":"unchanged","c":"unchanged","s":"summarized_kept"},
         {"o":1,"r":"noted","x":"redacted","c":"unchanged","s":"summarized_kept"},
         {"o":2,"r":"noted","x":"unchanged","c":"unchanged","s":"summarized_kept"},
         {"o":3,"r":"skipped","x":"redacted","c":"unchanged","s":"summarized_kept"},
         {"o":4,"r":"noted","x":"unchanged","c":"compacted","s":"summarized_kept"}]}
$ grep -c 'ccc:reasoning mode=note'               installed.jsonl   # 8
$ grep -c 'ccc:redacted category=secrets'         installed.jsonl   # 2
$ grep -c 'ccc:compacted policy=light'            installed.jsonl   # 4
$ grep -c 'ccc:summary schema=ccc-summary/v1'     installed.jsonl   # 2
$ grep -c 'abcabcabcabcabcabc'                    installed.jsonl   # 0
```

`original_bytes` is 2,238 rather than the unflagged 2,180 because redaction ran first and replaced the
matched assignment with a longer marker; the note/excerpt digests are computed over those
post-redaction bytes.

Zero-leak matrix over the same fixture with `--redact secrets --reasoning MODE`, counting the synthetic
value in JSON stdout, stderr and the installed tree:

| mode | target | JSON stdout | stderr | installed tree | `reasoning_trace` spans | `redacted_reasoning` |
| --- | --- | --- | --- | --- | --- | --- |
| `drop` | codex | 0 | 0 | 0 | 0 | 0 |
| `note` | codex | 0 | 0 | 0 | 2 | 2 |
| `excerpt` | pi | 0 | 0 | 0 | 2 | 2 |
| `preserve` | pi | 0 | 0 | 0 | 2 | 2 |

`drop` scans nothing because every trace is cleared before it can be emitted; the other three scan
every surviving trace, including the non-assistant one, and audit each rewritten record as one
`redacted_reasoning` body.

A region-scoped drop keeps the same invariant: `--reasoning-regions` limits which traces the drop
clears, so an out-of-region assistant trace survives and is written natively.
`TestReasoningDropScansTheTracesItsRegionsLeaveInPlace` converts the fixture to `pi` with
`--redact secrets --reasoning drop --reasoning-regions 2`: ordinal 1's trace stays `unchanged`, its
secret is replaced (a `reasoning_trace` span at ordinal 1, a `redacted_reasoning` loss), and the
installed tree holds no synthetic value. A truncated note is likewise a narrowing the loss report must
name: `TestReasoningNoteTruncationIsCountedAsAnExcerptLoss` runs `--reasoning note
--reasoning-max-bytes 64` and requires `reasoning_traces_excerpted` (disposition `narrowed`) to count
the three `noted`+`truncated` rows, while `totals.traces_excerpted` stays the action count.
`TestReasoningDispositionNamesEveryExcludedRecord` requires an ordinal `--select` excluded to be
`omitted` on `record_dispositions[].reasoning`, as it already is on the redaction column.

## 5. Five-route lowering and source immutability

```text
$ env -u GOROOT go test -count=1 -tags fts5 -v -run 'TestReasoningLowersEverySeamRoute' ./internal/ccc/
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-codex-drop
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-codex-note
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-pi-drop
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-pi-note
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-pi-preserve
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-pi-excerpt
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-omp-drop
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-omp-note
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-omp-preserve
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-omp-excerpt
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-opencode-drop
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-opencode-note
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-opencode-preserve
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/claude-to-opencode-excerpt
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/codex-to-claude-drop
=== RUN   TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact/codex-to-claude-note
--- PASS: TestReasoningLowersEverySeamRouteAndKeepsTheSourceIntact (1.76s)
```

Each sub-case verifies the installed artifact structurally, re-hashes the source file, checks that a
dropped trace's text is absent (and no reasoning marker is written), that `note` writes
`[ccc:reasoning mode=note`, that `preserve` keeps the multi-byte trace verbatim, that `excerpt` writes
the header and no longer holds the 1,920-byte run, and that `codex`/`claude` hold no forged
`"type":"reasoning"`/`"type":"thinking"` block. The same source ordinals answer identical
`original_sha256` digests on every Claude-target route.

Source immutability: the suite's per-case `hashFile` comparison plus
`TestContinueKeepsTheSourceAndItsDirectoryIntactForBothFixtures` (unchanged) cover the fixture tree.

## 6. Native Codex load (not a gate step)

```text
$ env -u GOROOT python scripts/codex-selected-native-check.py --reasoning drop
PASS: ccc builds with the flags upstream ships
PASS: ccc continue converts and installs the selection
PASS: the conversion reports the reasoning transform it performed — mode='drop', traces=4, native=False
PASS: the reasoning totals are the trace rows' own sums
PASS: every source record carries its reasoning disposition — 5 row(s)
PASS: the reasoning losses name what the transform did — dropped=…, demoted=None
PASS: the target's reasoning_text count is exactly the skipped non-assistant traces
PASS: the target harness's own loader opens the selected session — thread/resume -> <id> [legacy]
PASS: the target's own view shows the selected history: 'I will read the persisted trace first.'
PASS: the target's own view omits the excluded marker: "Reading the fixture's own bytes before answering"
PASS: the target's own view omits the excluded marker: 'The trace exists only as persisted reasoning text'
PASS: the target's own view holds no reasoning marker after drop
PASS: the committed fixture tree is unchanged
PASS: the converted source copy is unchanged
29 check(s) passed, 0 failed, 0 skipped

$ env -u GOROOT python scripts/codex-selected-native-check.py --reasoning note
PASS: the conversion reports the reasoning transform it performed — mode='note', traces=4, native=False
PASS: the reasoning losses name what the transform did — demoted={'category':
      'reasoning_traces_demoted_to_note', 'disposition': 'carried-with-caveat', 'count': 3}
PASS: the target's own view carries the reasoning note envelope
PASS: the target's own view shows the demoted trace: "Reading the fixture's own bytes before answering"
PASS: the target's own view shows the demoted trace: 'The trace exists only as persisted reasoning tex'
29 check(s) passed, 0 failed, 0 skipped

$ env -u GOROOT python scripts/codex-selected-native-check.py --reasoning note --reasoning-max-bytes 64
PASS: the report names the effective trace budget — max_bytes=64, expected=64
27 check(s) passed, 0 failed, 0 skipped
```

The loader's own `thread/resume`/`thread/read` accepted both sessions; under `note`, Codex's view held
the visible envelopes and the demoted text, and under `drop` it held the preserved dialogue and none of
the trace text. The source fixture tree and the converted copy answered the same digest before and
after. The stdlib cases in `scripts/tests/test_codex_selected_native_check.py` re-derive the pure
report checks (coherent drop/note pass; wrong mode, null traces, unreconciled totals, short digests,
missing dispositions/losses, a note run carrying a drop loss and a non-exact `reasoning_text` count are
red), and the argument cases refuse `--reasoning-max-bytes` without `note`, with `drop`, and
`--reasoning` combined with another arm.

## 7. Full verification

```text
$ env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	112.859s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	66.794s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	3.148s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	1.883s
```

```text
$ env -u GOROOT python scripts/gate.py
  PASS     gofmt       3711 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability <host cache is not a clean checkout of the pin; not a required step>
  PASS     selftest    Ran 662 tests in 80.059s (rc=0)
  PASS     parity      <carry matches its pin; 5940 files seen by git>
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   … | docs/evidence/0013-citations.tsv: 42 row(s) verified | …
  PASS     secrets     no leaks found in 368 file(s) this repository owns
GATE: PASS (partial: portability did not run — see reasons above)
```

All four required steps (`parity`, `oraclelock`, `citations`, `selftest`) passed; `portability` is the
one optional step and it reported the host's cached upstream checkout is not the pin, so it could not
run. `git ls-files --eol` reports zero `i/crlf` files. The touched Go files carry only 1-2 line why-notes
for hazards, external formats and contracts; no declaration-restating doc comment or phase comment was
added. Goal 0015 and the carried `agentsview/` tree are untouched; `scripts/oracle-lock.txt` and its
frozen baseline are unmodified.

## 8. Review fix round R1

Independent SOTA review R1 (`ghc/gemini-4-neon:high`) at `68cd158` named eight actionable findings.
Each fix below carries the test that now pins it; the red arm is the same test run against `68cd158` in a
detached worktree, which failed on every one of them but the composition guard.

```text
$ git worktree add --detach <scratch>/0013-red 68cd158
$ env -u GOROOT go test -count=1 -tags fts5 -run '<the nine cases below>' ./internal/ccc/
    continue_reasoning_test.go:625: ordinal 6 was audited: map[1:noted 2:noted 4:noted 5:skipped_non_assistant 6:noted]
    continue_reasoning_test.go:637: ordinal 6 was noted and its envelope present = false
    continue_reasoning_test.go:645: 3 note(s) written against reasoning_traces_demoted_to_note = 4
    continue_reasoning_test.go:674: ordinal 5's surviving trace was not scanned
    continue_reasoning_test.go:681: redacted_reasoning = 3, want the four surviving traces
    continue_reasoning_test.go:702: reasoning_traces_dropped = 5, want four
    reasoning_test.go:583: ordinal 6 was audited, want a record the unflagged walk never delivers
    reasoning_test.go:586: ordinal 6's trace was rewritten: ""
    reasoning_test.go:632: the emptied record's dialogue = 0, want unestablished
    reasoning_test.go:673: the rendering-only record's dialogue = ""
    reasoning_test.go:702: the audit row = {… OutputBytes:115 …}, want the 103-byte envelope alone
    reasoning_test.go:725: the sanitized trace is not valid UTF-8: "short \xff trace"
    reasoning_test.go:753: a run whose caller named no --select answered an explicit selection
--- FAIL: TestReasoningWithholdsSidechainAndOffLineRowsBeforeTheTransform
--- FAIL: TestReasoningKeepsTheUnflaggedLossesForWithheldAndOffLineRows
--- FAIL: TestReasoningDropKeepsUnestablishedDialogueAndItsLoss
--- FAIL: TestReasoningNoteEstablishesRenderingAndWhitespaceDialogue
--- FAIL: TestReasoningAuditMeasuresTheNoteEnvelopeAlone
--- FAIL: TestReasoningExcerptSanitizesShortTracesAndBoundsAShortBudget
--- FAIL: TestReasoningRedactsEveryTraceTheTargetsHoldNoNativeSlotFor
--- FAIL: TestReasoningTreatsAMintedSelectionAsNoSelection
--- FAIL: TestReasoningRecomputesUnpairedOverTheRecordsItDelivers
```

1. **P1-1 — withholding order and the implicit handoff.** `continue.go` and the four stream stages now
   answer one `selectWasExplicit` (`selection.go`) instead of `selection == nil`, so a closure an earlier
   stage minted is never read as a specification. `implicitStreamOf` composes the unflagged delivered set
   once (line membership, a linear target's off-line records, the delivery withholding) and `runRedaction`
   and `runReasoning` both call it *before* any trace is read: a sidechain turn or an off-line record is
   neither rewritten nor audited, and the note count matches the notes written.
   `summaryDelivery.reasoningOwnsTraces` hands every reasoning-only row to an active reasoning request.
   Pinned by `TestReasoningWithholdsSidechainAndOffLineRowsBeforeTheTransform` and
   `TestReasoningKeepsTheUnflaggedLossesForWithheldAndOffLineRows`.
2. **P1-2 — `reasoningCleared` and `note()` on unresolved dialogue.** A cleared rendering no longer turns
   into an established empty dialogue or into published words: `Message.ContentRendersClearedThinking`
   keeps `dialogueOf` answering `dialogueUnestablished`, so `unresolved_dialogue` stays counted and
   `Content` is neither rewritten nor deleted. `note()` establishes the envelope as the record's whole
   dialogue for a record whose Content was the reader's own rendering, and never appends a separator
   before whitespace that is not dialogue. Pinned by
   `TestReasoningDropKeepsUnestablishedDialogueAndItsLoss` and
   `TestReasoningNoteEstablishesRenderingAndWhitespaceDialogue`.
3. **P2-1 — `dropsTrace` aligned with the transform.** One predicate (`reasoningSettings.traceAction`)
   answers the per-record decision for both `runReasoning`'s transform and the redaction pass's scan, so
   the traces scanned are exactly the traces that survive, including non-assistant and compaction-boundary
   records. Pinned by `TestReasoningRedactsEveryTraceTheTargetsHoldNoNativeSlotFor` (four surviving traces
   scanned under `note`, none under `drop`) with the region-scoped arm in
   `TestReasoningDropScansTheTracesItsRegionsLeaveInPlace`.
4. **P2-2 — composition and `reasoning.implicit`.** `reasoningRun.implicit` is `!explicitSelect`;
   `summaryDispositionRows` composes over the rows the earlier stages reconciled instead of rebuilding
   from the writer's, so a column an earlier stage wrote survives (a record no writer row reaches keeps
   the compaction column the compaction stage measured). Pinned by
   `TestReasoningComposedWithRedactionAndSummaryKeepsEveryDispositionColumn` (implicit and explicit arms)
   and `TestReasoningTreatsAMintedSelectionAsNoSelection`.
5. **P2-3 — rebinding keeps the closure's omissions.** `unpaired` is the delivered set's own count
   (recomputed by `closeDeliveredStream`) rather than the source closure's; `withheld`,
   `inactiveBranch` and `unresolvedParents` stay the closure's. Pinned by
   `TestReasoningRecomputesUnpairedOverTheRecordsItDelivers`.
6. **P2-4 — the note audit's own bytes.** `newReasoningAudit` measures the text the action produced (the
   note envelope, an excerpt, or the trace it kept), never the record's dialogue with the envelope in
   front of it. Pinned by `TestReasoningAuditMeasuresTheNoteEnvelopeAlone`.
7. **P2-5 — short budgets and short invalid traces.** `reasoningExcerptBody` spends a budget smaller than
   the head/tail separator on the head alone, and `excerpt` writes the sanitized trace back whenever the
   source held invalid UTF-8, even when the budget bound nothing. Pinned by
   `TestReasoningExcerptSanitizesShortTracesAndBoundsAShortBudget`.
8. **P2-6 — the native check's excerpt loss.** `reasoning_checks` now requires
   `reasoning_traces_excerpted` with a `narrowed` disposition and exactly the count of excerpted plus
   truncated-note traces, and stays red for a bounded trace that reports none and for a count with no
   bounded trace behind it. Pinned by `test_a_truncated_note_reports_its_excerpt_loss`,
   `test_a_truncated_note_without_its_excerpt_loss_is_red` and
   `test_an_excerpt_loss_without_a_bounded_trace_is_red` in
   `scripts/tests/test_codex_selected_native_check.py`.

Decisions taken in this round are `docs/decisions/OPEN-QUESTIONS.md` Q-0013-05 (keeping a cleared
rendering unestablished) and Q-0013-06 (one unflagged delivered set for every stage).

## 9. Decisions recorded

`docs/decisions/OPEN-QUESTIONS.md` Q-0013-01–06 record the region/eligibility precedence, the
redaction superset scan, omission of a non-assistant reasoning-only row a drop empties, redaction leaving
reasoning-only delivery to an active reasoning request, keeping a cleared rendering unestablished, and
the one unflagged delivered set every stage composes. Each is reversible without changing the wire
contract.

## 10. Review fix round R2 — a zero-op reasoning request still reconciles the implicit selection

`@codex review` on PR #45 (head `eec0c3c`) named one P2 at `reasoning_transform.go`'s zero-op return:
`runRedaction` hands every reasoning-only row to an active reasoning request
(`summaryDelivery.reasoningOwnsTraces`), but `runReasoning` answered its run unfinished whenever its own
totals were unmodified, so that implicit selection reached `codex_selection.go`/`claude_selection.go`
holding a row the target keeps no record for. The writer then refused the whole conversion
(`ErrUnrepresentableSelection`) instead of withholding the row under the unflagged `reasoning_text` loss.

The fix is that early return's own gate: it now answers only a run whose caller named the selection
(`--select`) or a run with no upstream selection at all. An implicit selection minted by redaction flows
through the same delivery refilter the modifying path already ran — `summaryDeliverablePositions` with the
target's own `WithholdsReasoningOnly` rule (never `reasoningOwnsTraces`), then `closeDeliveredStream`, with
the upstream stage's `withheld`/`inactive_branch`/`unresolved_parents` counts carried over.

Red arm — the same test with `ccc/internal/ccc/reasoning_transform.go` reverted to `eec0c3c`:

```text
$ env -u GOROOT go test -count=1 -tags fts5 -run 'TestReasoningZeroOpRequestRefilters' ./internal/ccc/
    --- FAIL: …/claude-to-codex-drop-regions-0
        continuing: the selection cannot be carried by this route: the record at ordinal 2 (position 2;
        the specification named it) has no truthful Codex record: the writer emitted no record for it
        (reasoning_text); the whole selection is refused before installation
    --- FAIL: …/claude-to-codex-note-regions-0
    --- FAIL: …/codex-to-claude-drop-regions-0
        continuing: … the record at ordinal 1 (position 1; the specification named it) has no truthful
        Claude Code record: the writer placed no record the conversion can account for it by
        (reasoning_text); …
    --- FAIL: …/codex-to-claude-note-regions-0
    --- PASS: …/claude-to-codex-drop-regions-1
```

`TestReasoningZeroOpRequestRefiltersTheImplicitSelectionForTheTarget` is the green arm. It runs
`--redact secrets` alone against `--redact secrets --reasoning MODE --reasoning-regions REGIONS` on all
five seam routes, and asserts per route:

- the exact `reasoning_text` loss the `--redact secrets` run reports, and — on `codex`/`claude`, the two
  routes whose writer keeps no row for an assistant reasoning-only record — the same canonical bytes: a
  request that rewrote no trace lowers precisely the unflagged conversion;
- the assistant reasoning-only record planned `omit`/`omitted` on `codex`/`claude` and `emit`/`emitted` on
  `pi`/`omp`/`opencode`, i.e. the target's own `WithholdsReasoningOnly` rule rather than the request's
  ownership;
- no synthetic secret in the installed artifact or the JSON report;
- `--reasoning drop --reasoning-regions 1` (claude→codex) as the sibling shape: a request that rewrote one
  trace still leaves the reasoning-only row to the delivery rule.

Byte parity is asserted only on `codex`/`claude`: on a route that writes the trace itself, an active
request widens the redaction pass's own scan (Q-0013-02), so those bytes legitimately differ from a
redaction-only run's, and the arm asserts the delivery rule and the zero-leak invariant there instead.

No new decision is recorded: Q-0013-06's one unflagged delivered set now also holds when the later stage
rewrites nothing, which is what that record already states the set is for.

## 11. Re-verification after the R2 fix

```text
$ env -u GOROOT go test -race -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	199.156s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	127.781s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/oraclegen	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	4.966s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/readeroracle	2.915s
```

```text
$ env -u GOROOT python scripts/gate.py
  PASS     gofmt       3711 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability <host cache is not a clean checkout of the pin; not a required step>
  PASS     selftest    Ran 662 tests in 86.899s (rc=0)
  PASS     parity      <carry matches its pin; 5940 files seen by git>
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   … | docs/evidence/0013-citations.tsv: 43 row(s) verified | …
  PASS     secrets     no leaks found in 368 file(s) this repository owns
GATE: PASS (partial: portability did not run — see reasons above)
```

`git ls-files --eol` reports zero `i/crlf` files. The R2 change touches two Go files: the early return's
gate in `reasoning_transform.go` (one predicate plus a three-line why-note) and the regression test.
