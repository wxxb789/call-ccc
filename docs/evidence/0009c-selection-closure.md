# Evidence — 0009c (selection and closure), pure and offline

Increment branch `feat/0009c-selection-closure` at base `0e32b01a5dbabbc8d1041c5d78297f6b77f50363`; the
increment is **uncommitted** by instruction (the operator does the mechanical git work). Contract:
[`docs/goals/0009c-selection-closure.md`](../goals/0009c-selection-closure.md); plan:
[`docs/plans/0009c-selection-closure.md`](../plans/0009c-selection-closure.md) (its "where the
implementation departed" section records the choices the accepted plan left open); citations:
[`0009c-citations.tsv`](0009c-citations.tsv). Host `linux x64`, Go `1.27.4` (the gate's own line names it),
Python `3.15.2`, the carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`
(`v0.47.0-181-g83195c8a`). Output is quoted verbatim; where a run's line is quoted in part, the cut is
marked `…[this record's elision]`; pointer addresses in quoted failure output are `0x…[this record's
elision]` because they differ run to run.

## 1. What the increment changed

- **`ccc/internal/ccc/selection.go` (new, 718 lines)** — the selector and closure pass: `ErrBadSelection`
  and `ErrStrictSelection` (the latter as the typed `strictSplitRefusal`, naming both occurrences and
  carrying the pass they resolve against); the report types (`OrdinalSpace`, `SelectionClass`,
  `SelectionNecessity`, `SelectionNecessities`, `SelectionReport` with its `unpaired_tool_results` class);
  the carried decision (`selectionDecision`: `established`/`required`/`planned`, one per source
  occurrence); the closure's product (`closedSelection` with its binding, carried `closedRecord`s,
  `closedUnit`s and the decisions); `selectFrom(conversation, spec, strict)` — spec parsing and the three
  refusals, the read-order deterministic closure to a fixed point, the strict arm, the unlinked-result
  omission and the undischarged count. Pure: no I/O, no clock, no globals, no production wiring.
- **`ccc/internal/ccc/binding.go`** — `callOccurrence` is keyed by the record's handle
  (`{Record recordHandle, Call int}`) instead of the record's recorded identity, and the link no longer
  requires the carrier's identity to be attributed: the Q-0009b-05 handoff, whose reversal named exactly
  this ("0009c keys `callOccurrence` by the `recordHandle` the bound snapshot already mints for every
  surfaced record (no new inference)"). The ambiguity guards are unchanged (an empty id, an id two calls
  share, an id no carried call names stay unestablished, permanently), the `attributed` map the old gate
  needed is deleted, and the affected docs updated.
- **`ccc/internal/ccc/binding_test.go`** — T5b's second arm now pins the stronger answer: the rows' shared
  uuid still establishes no identity or membership, while the link names the exact call occurrence on the
  carrier's own handle; `occurrenceOfCall` takes the binding and answers handle-keyed occurrences;
  `boundRecordByHandle` added; T6's baseline expectation follows the keying.
- **`ccc/internal/ccc/continue_test.go`** — the seam-crossing walk (`TestConvertWithBindingHandsThe
  KeepAllSnapshotToTheWriter`) expects the call occurrence on the carrier's handle, found by walking the
  handed handle set.
- **`ccc/internal/ccc/selection_test.go` (new, 977 lines)** — the clause tests (D1's refusals, D2's pair,
  chain and facts, D4's strict refusal, the handoff, the ID-less omission, the undischarged count) and
  D3's property check over the generated catalogue.
- **Documents** — the plan's implementation section; `AGENTS.md` (the closure rule appended to the
  selection-seam bullet, its ID-less phrase scoped to the re-cut, and `selection.go` named in the core's
  file list); `docs/goals/README.md` (0009b archived, 0009c implemented-on-branch); the 0009b goal moved
  to `docs/goals/archive/` with its status line and links retargeted, and every link other files made to
  it retargeted (`AGENTS.md`, `docs/goals/0009c-selection-closure.md`, `docs/plans/0009b-source-binding.md`,
  this increment's sibling evidence record); `docs/decisions/OPEN-QUESTIONS.md` (`Q-0009c-01`); this
  record and the citations manifest.

## 2. The contract's clauses, each with its command and exit code

One invocation exercised every cited test at once (it ran in `ccc/`, the module directory):

```
$ go test -count=1 -tags fts5 -v -run 'TestSelect|TestKeepAllConversionsMatchTheBeforeArmReceipts|TestBindingRequiresAnUnambiguousOccurrence|TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses' ./internal/ccc/
--- PASS: TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses (0.00s)
--- PASS: TestBindingRequiresAnUnambiguousOccurrence (0.00s)
--- PASS: TestKeepAllConversionsMatchTheBeforeArmReceipts (0.02s)
--- PASS: TestSelectCarriesTheCounterpartOfASeparatedPair (0.00s)
--- PASS: TestSelectCarriesTheReadsOwnFactsPerOccurrence (0.00s)
--- PASS: TestSelectClosesAChainOfPairs (0.00s)
--- PASS: TestSelectClosesAPairOnARecordWithNoAttributableIdentity (0.00s)
--- PASS: TestSelectClosurePropertiesOverSmallEventGraphs (0.05s)
--- PASS: TestSelectCountsUndischargedCallsAndKeepsThemOutOfUnits (0.00s)
--- PASS: TestSelectMatchesTheOrdinalValuesTheReadSupplied (0.00s)
--- PASS: TestSelectOmitsAnUnlinkedResultExplicitly (0.00s)
--- PASS: TestSelectRefusesABadSpecificationByName (0.00s)
--- PASS: TestSelectRefusesAReadWithNoRecords (0.00s)
--- PASS: TestSelectRefusesASeparatedPairUnderStrictSelection (0.00s)
--- PASS: TestSelectRefusesASpecThatSelectsNothing (0.00s)
--- PASS: TestSelectRefusesAnOrdinalOutsideTheReadsSpace (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.097s
```

`rc=0`. The clause→test mapping is the citation manifest's rows; clause by clause:

| clause | test (citation row) |
| --- | --- |
| D1 — ordinal values, not positions | `TestSelectMatchesTheOrdinalValuesTheReadSupplied` (D1-ordinals) |
| D1 — malformed refusal | `TestSelectRefusesABadSpecificationByName` (D1-malformed) |
| D1 — outside the space | `TestSelectRefusesAnOrdinalOutsideTheReadsSpace` (D1-space) |
| D1 — selects nothing | `TestSelectRefusesASpecThatSelectsNothing` (D1-nothing) |
| D1 — a read with no records | `TestSelectRefusesAReadWithNoRecords` (D1-empty) |
| D2 — the obligation names both occurrences | `TestSelectCarriesTheCounterpartOfASeparatedPair` (D2-pair) |
| D2 — the closure's chain to a fixed point | `TestSelectClosesAChainOfPairs` (D2-chain) |
| D2 — established facts carried once | `TestSelectCarriesTheReadsOwnFactsPerOccurrence` (D2-facts) |
| D2 — the Q-0009b-05 handoff | `TestSelectClosesAPairOnARecordWithNoAttributableIdentity` (D2-handoff) |
| D4 — strict refuses the same selection | `TestSelectRefusesASeparatedPairUnderStrictSelection` (D4-strict) |
| ID-less deferral — explicit omission | `TestSelectOmitsAnUnlinkedResultExplicitly` (IDless) |
| undischarged calls travel and are counted | `TestSelectCountsUndischargedCallsAndKeepsThemOutOfUnits` (D6-undischarged) |
| D3 — closure by property | `TestSelectClosurePropertiesOverSmallEventGraphs` (D3-property) |
| default path untouched (0009b T1b) | `TestKeepAllConversionsMatchTheBeforeArmReceipts` |
| the touched binding arms | `TestBindingRequiresAnUnambiguousOccurrence`, `TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses` |

The property check's own run line (the claim's machine half; the ledger's row cites the test, the counts
are here):

```
$ go test -count=1 -tags fts5 -v -run 'TestSelectClosurePropertiesOverSmallEventGraphs' ./internal/ccc/
=== RUN   TestSelectClosurePropertiesOverSmallEventGraphs
    selection_test.go:582: closure properties held over 180 graph(s) × 8 spec(s): 960 successful selection(s), 63 strict refusal(s), 480 bad-spec refusal(s)
--- PASS: TestSelectClosurePropertiesOverSmallEventGraphs (0.05s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.068s
```

The property test's `selection_test.go:582` line above is the same test's log line inside the batch run
(the line number is the settled file's). The default path's byte identity is **not re-derived** by this
increment: no writer, no conversion entry and no CLI path changed, so 0009b's cross-revision receipts
stand and its gate-run T1b re-check is the live check (`--- PASS` above).

## 3. Mutation sweep — every obligation's red arm

One mutation applied to the settled tree, one targeted run, the tree restored (verified `diff -q` against
backups of both source files; the restored tree's `TestSelect*` run is `ok`). Each receipt is the run's own
first failure line; line numbers are the settled files'.

| mutation | applied to | test that failed | receipt (rc=1) |
| --- | --- | --- | --- |
| M1 malformed — the inverted-range refusal removed (`if last < first` → `if false`) | `selection.go` | `TestSelectRefusesABadSpecificationByName` | `selection_test.go:161: Select("5-3")'s refusal does not say "runs backwards": the selection cannot be honoured: the selection names ordinal 5, which the read's own ordinals do not hold: the read returned 3 record(s) at ordinals 0-2, and a specification names values from that space` |
| M2 outside — `checkSelectionOrdinal`'s bounds check removed (`if true { return nil }`) | `selection.go` | `TestSelectRefusesAnOrdinalOutsideTheReadsSpace` | `selection_test.go:189: Select("3")'s refusal does not name the space: … every ordinal the specification names falls between the read's own ordinal values (0-2), so no record would be carried` |
| M3 nothing — the `selectedCount == 0` refusal removed | `selection.go` | `TestSelectRefusesASpecThatSelectsNothing` | `selection_test.go:201: Select("1"): err = <nil>, want ErrBadSelection` |
| M4 strict — the strict arm removed (`if strict` → `if false`) | `selection.go` | `TestSelectRefusesASeparatedPairUnderStrictSelection` | `selection_test.go:308: Select("1", strict): err = <nil>, want ErrStrictSelection` |
| M5 handoff — the carrier-attributed gate put back on the link table | `binding.go` | `TestSelectClosesAPairOnARecordWithNoAttributableIdentity` | `selection_test.go:379: the read established no link for the id it recorded on both sides: {Call:{Record:{occurrence:<nil> index:0} Call:0} Linked:false Status:completed Stated:true} (held true)` |
| M6 property — the closure fixed point removed (`for changed := true` → `for changed := false`) | `selection.go` | `TestSelectClosurePropertiesOverSmallEventGraphs` | `selection_test.go:550: the read's pair {call:{Record:{occurrence:0x…[elision] index:1} Call:0} result:{occurrence:0x…[elision] index:0}} is split by the closure: call carried true, result carried false` |
| M7 property — the call side of a pair never carried (the first closure case deleted) | `selection.go` | `TestSelectClosurePropertiesOverSmallEventGraphs` | `selection_test.go:550: an emitted result's call is not emitted: {call:{Record:{occurrence:0x…[elision] index:1} Call:0} result:{occurrence:0x…[elision] index:0}}` |
| M8 ID-less — unlinked results planned emitted (`if carried[index] && facts.Linked` → `if carried[index]`) | `selection.go` | `TestSelectOmitsAnUnlinkedResultExplicitly` | `selection_test.go:434: a result naming no carried call: the unlinked result's plan = 2, want omitted` |
| M9 ordinals — the match by ordinal value replaced by a match by position (`regionsName(regions, ordinal)` → `regionsName(regions, index)`) | `selection.go` | `TestSelectMatchesTheOrdinalValuesTheReadSupplied` | `selection_test.go:100: carried ordinals = [2 3 4 5], want all five` |

M5's red arm is also this increment's expected-failure observation for the binding change: the handoff's
new behaviour was observed red under the old gate (the receipt above) and green after the keying landed,
on the same test.

## 4. Where closure eligibility landed (Q-0009c-01)

The umbrella's "a counterpart the source's line leaves *inactive* is never activated" has no input over
the read's own answers: a resolved read's attributed records are all on its selected line (the branch walk
surfaces that line), a fallback or joined read establishes no membership, and the walk that produced an
`inactive` verdict is what 0009b named **unflagged writer lowering** and forbade other consumers to read.
The decisions therefore carry membership exactly as the read answered it, and the route-truthfulness half
of the clause stays with 0009d's writer (its D1: a truthful representation or the conversion refuses).
The default taken and its reversal are recorded as `Q-0009c-01` in
[`docs/decisions/OPEN-QUESTIONS.md`](../decisions/OPEN-QUESTIONS.md).

## 5. Gate

```
$ cd /home/azureuser/repos/call-ccc && python3 scripts/gate.py
gate: /home/azureuser/repos/call-ccc
gate: go=/home/azureuser/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | …[this record's elision]
  PASS     selftest    Ran 489 tests in 8.338s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5793 | …[this record's elision]
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 13 row(s) verified
  PASS     secrets     no leaks found in 270 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

`rc=0`, all nine steps ran (no `partial:` verdict), 77.86 s wall. The transcript above is from the run on
the tree at this stage; the record's own §2/§3/§5 text was completed after that run. Two re-runs followed
on the completed record — gate run 4 after §2/§5 were written, gate run 5 after §3's M9 row — and each
ended with the same nine `PASS` steps, `docs/evidence/0009c-citations.tsv: 13 row(s) verified`, and
**`GATE: PASS`** (`rc=0`; 72.24 s and 73.41 s wall). Only this final block's text was written after run 5.

## 6. Disclosure

- The pointer addresses in M6's and M7's quoted lines are elided; every other quoted byte is verbatim.
- The property check's catalogue is deterministic, not randomized: "generative" here means an enumerated
  space of small event graphs (180 graphs × 8 specs × both arms), not random sampling.
- `selectFrom` is unexported and nothing in production calls it; the CLI's flags stay refused by name on
  every pair (0009b's `selection_gate.go`), so this increment's product is exercised by its own tests
  until 0009d wires the acceptance surface its contract names.
