# Evidence — 0018 — Fan the selection seam out to Pi

Branch `feat/0018-pi-selection-seam` at base `0075078` (0009f's squash merge). Contract:
[`docs/goals/archive/0018-pi-selection-seam.md`](../goals/archive/0018-pi-selection-seam.md); plan:
[`docs/plans/0018-pi-selection-seam.md`](../plans/0018-pi-selection-seam.md) (its "where the implementation
departed" section names the choices the accepted plan left open); citations:
[`0018-citations.tsv`](0018-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, `pi 1.8.0`, the carried AgentsView
pin `83195c8a6861b8c74a4b6cb87512817fed6f8584` (`v0.47.0-181-g83195c8a`). The Go steps ran with the
WinLibs UCRT GCC `C:\Users\lhan\AppData\Local\Microsoft\WinGet\Packages\BrechtSanders.WinLibs.POSIX.UCRT_Microsoft.Winget.Source_8wekyb3d8bbwe\mingw64\bin\gcc.exe`
on `PATH` and `CGO_ENABLED=1`; the toolchain is outside the repository and is not part of the increment.
Output is quoted verbatim; where a run's line is quoted in part, the cut is marked
`…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/selection_lowering.go` (new)** — the route-independent lowering pieces both writing
  routes share: `ErrUnrepresentableSelection` and its typed refusal (now naming the refusing route),
  `selectionRecordPlan`, the item/call/result counters, `verifyItemsBelongToSelection`, the loss-category
  deltas and the display names, and `applySelectionPlanCheck` used by both structural read-backs. The
  helpers moved out of `codex_selection.go`; one of them gained a rule the reference route had not
  exercised: a call's argument input is compared canonically (a JSON object by its compact bytes, any
  other input by its trimmed bytes, with the empty object the object-requiring writers substitute for
  non-objects accepted for that record) and the call's recorded id is compared where the source stated
  one. The Codex route therefore refuses a call item with a wrong id and accepts a faithful object that
  carries whitespace, both on purpose.
- **`ccc/internal/ccc/codex_selection.go`** — keeps the Codex entry and its record walk; each refusal now
  names `Codex` in the shared value.
- **`ccc/internal/ccc/pi_selection.go` (new)** — `ConvertSelectedToPiSession` builds the family's own
  builder from the selection's binding and walks the read's records in order: delivered records go through
  the shared record walk with a plan, omitted records register their place and write nothing, the boundary
  and per-record accounting above decides refusal, every item is checked against the closure, and the
  leaf rule reads the seam's membership answer (`selectedPiLeafRefusal`).
- **`ccc/internal/ccc/pi_target.go`** — the builder is constructed by one `newPiSessionBuilder` from one
  `newPiSessionIdentity` and answers its own `session(...)`, shared by both paths; `writeMessage`,
  `writeCarriedCalls`, `writeToolEvidence` and `writeCompaction` take the plan; a selected conversion
  writes only a unit's results, skips the archive's derived summary, counts a compaction boundary's tool
  evidence (`compaction_record_tool_evidence`, a selection-only loss row), attributes every item to its
  source record position, and records the disposition table.
- **`ccc/internal/ccc/pi_install.go`** — `VerifyPiSessionStructure` derives the plan check
  (`structure.selection`) from the items the round-trip comparison verified, exactly as the Codex route
  does, through the shared `selectionPlanCheck`.
- **`ccc/internal/ccc/targets.go`** — `targetRoute.ReferenceSource` becomes `SelectionSource`; the Pi
  route sets it and its `ConvertSelected`.
- **`ccc/internal/ccc/selection_gate.go`** — the pair gate accepts a route's lowering when it names the
  read's source (`selectionPair`), refuses every other pair by name, and spells the accepted pairs from
  the route table (`selectionPairNames`).
- **`ccc/internal/ccc/continue.go`** — `convertSelected` refuses a route without a lowering for an
  embedder that reaches it directly, and the selected entry's doc says so; no pipeline change (the
  selection was already resolved before the target facts and handed to the route).
- **`ccc/cmd/ccc/main.go`** — both help surfaces name the two pairs and goals 0019–0021.
- **`scripts/pi-native-check.py`** — `--selection`, `--marker`, `--excluded-marker`; the selected arm
  checks the report's selection block, disposition table and plan check, and asserts the markers against
  the harness's own `get_messages` answer instead of the file walk.
- **`scripts/tests/test_pi_native_check.py`** — the selected arm's report cases and the marker cases, in
  process; the selected arm's loader branch is asserted not to record the mirror comparison.
- **Tests** — `ccc/internal/ccc/pi_selection_test.go` (new), the rewritten pair-gate matrix and route-table
  case, and the CLI matrices/report cases over both selection pairs.
- **Documents** — this record, the citations manifest, the plan; `docs/runtime-invariants.md` (the 0018
  contract, and the scope/“only the reference pair” sentences that the second pair falsified),
  `docs/conventions.md` and `docs/harness.md` (the selected Pi arm), `docs/goals/README.md` and the 0018
  goal (implemented on branch), the 0009b/0009d citation rows whose tests were renamed, and
  `docs/decisions/OPEN-QUESTIONS.md` Q-0018-01/02. The merged 0009f goal moved to `docs/goals/archive/`
  with its status and links retargeted, as its own bookkeeping.

## 2. Offline checks

The final tree's full Go suites, run in `ccc/` with the compiler above:

```
$ go test -tags fts5 -count=1 ./internal/ccc/ ./cmd/ccc/
ok  	go.kenn.io/agentsview/ccc/internal/ccc	33.786s
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	31.139s
```

The frozen 0009a oracle (`ccc/internal/ccc/oracle_test.go` and its `testdata/oracle/`) is unedited and
ran inside that suite; `oraclelock` below re-derives it.

D4's default-path evidence is the keep-all before/after receipts: the receipts were recorded on the tree
that predates the seam (`docs/evidence/0009b-probe/`) for every route and every probe document, and the
gate test re-derives them here. The Pi and OMP unflagged writers go through the same changed functions
(a nil plan), so their bytes are the receipts' own:

```
$ go test -tags fts5 -count=1 -v -run 'TestKeepAllConversionsMatchTheBeforeArmReceipts' ./internal/ccc/
=== RUN   TestKeepAllConversionsMatchTheBeforeArmReceipts
--- PASS: TestKeepAllConversionsMatchTheBeforeArmReceipts (0.03s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.528s
```

D4's own throw-away check converts every fixture document through every route twice and compares the
pre-change tree with this one: one `TestZZProbe0018` test (deleted after the run) printed each route's
keep-all canonical digest, carried counts, written byte count and every non-zero loss row; it ran once
against `git worktree add --detach ../.wt/call-ccc/0018-base 0075078` and once against this tree. The two
transcripts are byte-identical apart from Go's timing line — 62 `PROBE` lines each, and
`diff <(grep -v '^EXIT' \$TEMP/0018-d4-before.log) <(grep -v '^EXIT' \$TEMP/0018-d4-after.log)` prints
nothing:

```
PROBE claude/fixture-claude digest=e476bb6e0543243b249c2184ab11c7e3fdae92876ef333983f98cbd847ae3e08 messages=5 user=2 assistant=3 calls=1 results=1 boundaries=1 bytes=3978
PROBE claude/fixture-claude losses tool_result_sources=1,tool_name_vocabulary=1,message_model_attribution=2,unresolved_source_parents=1,pre_compaction_history=3,malformed_source_lines=1
PROBE omp/fixture-claude digest=3df5cd21f201dbb08c64cacc725243802f14accca1d510c31b299047252ea808 messages=6 user=2 assistant=4 calls=1 results=1 boundaries=1 bytes=3633
PROBE omp/fixture-codex losses unrecorded_token_usage=3,tool_result_sources=1,result_record_instants=1,tool_name_vocabulary=1,message_model_attribution=3,pre_compaction_history=3,target_model_binding=1,title_slot_written=1
```

The unflagged writers, the carry reader and the loss accounting are therefore unchanged by this increment
as observed through every route's own output, beyond the receipts' own comparison.

The new cases and what each clause rests on:

```
$ go test -tags fts5 -count=1 -v -run 'TestPiSelected' ./internal/ccc/
=== RUN   TestPiSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest
--- PASS: TestPiSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest (0.01s)
=== RUN   TestPiSelectedConversionWritesOnlyTheClosureResults
--- PASS: TestPiSelectedConversionWritesOnlyTheClosureResults (0.00s)
=== RUN   TestPiSelectedConversionCarriesTheCounterpartOfASplitPair
--- PASS: TestPiSelectedConversionCarriesTheCounterpartOfASplitPair (0.00s)
=== RUN   TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence
=== RUN   TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence/sidechain
=== RUN   TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence/reasoning-only
=== RUN   TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence/empty-container
--- PASS: TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence (0.00s)
=== RUN   TestPiSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome
--- PASS: TestPiSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome (0.00s)
=== RUN   TestPiSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor
--- PASS: TestPiSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor (0.00s)
=== RUN   TestPiSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree
--- PASS: TestPiSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree (0.00s)
=== RUN   TestPiSelectedConversionChargesTheSameTreeRelationsAsTheUnflaggedWriter
--- PASS: TestPiSelectedConversionChargesTheSameTreeRelationsAsTheUnflaggedWriter (0.00s)
=== RUN   TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary
=== RUN   TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary/call-on-the-boundary
=== RUN   TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary/result-on-the-boundary
--- PASS: TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary (0.00s)
=== RUN   TestPiSelectedConversionRefusesAClosedUnitWhoseResultHasNoOutput
--- PASS: TestPiSelectedConversionRefusesAClosedUnitWhoseResultHasNoOutput (0.00s)
=== RUN   TestPiSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree
--- PASS: TestPiSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree (0.01s)
=== RUN   TestPiSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk
--- PASS: TestPiSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk (0.00s)
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.394s
```

- **D1** — `TestPiSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest` lowers `0-3` of the
  committed Claude Code fixture: four disposition rows are `emitted`, the rest `omitted`, the excluded
  text is absent from the artifact, the carried prompt/answer/result are present, and the installed
  artifact verifies with `structure.selection` (`planned_emit == emitted`, `planned_omit == omitted`).
  `TestPiSelectedConversionWritesOnlyTheClosureResults` pins the omit half (an unlinked result is counted
  and absent). `TestPiSelectedConversionRefusesARecordWithNoPlanCheckedEvidence` pins the refusals: a
  sidechain record and a reasoning-only record (`sidechain_messages`, `reasoning_text`) and an
  all-empty selection ("empty session") refuse by name before installation.
- **D2** — `TestContinueReportsTheSelectionOnBothSurfaces` (`./cmd/ccc`) runs a selected dry run on both
  pairs and reads the JSON document's selection block, eight disposition rows for eight records, the
  `structure.selection` plan check of the installed copy, and the human block. The human report of a Pi
  dry run, verbatim (the selection block and rows):

  ```
    selection:    spec 0-3, ordinals 0-7 (8 record(s), contiguous=true), strict=false
    selected:     4 record(s) [0-3]; 4 excluded [4-7]; 0 counterpart(s); 0 undischarged call(s) []; 0 unpaired result(s) []
    record 0      selected/emit/emitted, 1 item(s)
    record 1      selected/emit/emitted, 1 item(s) (narrowed: unrecorded_token_usage, unresolved_source_parents)
    record 2      selected/emit/emitted, 1 item(s) (narrowed: unrecorded_token_usage, tool_name_vocabulary, message_model_attribution)
    record 3      selected/emit/emitted, 1 item(s) (narrowed: tool_result_sources)
  ```

- **D3** — `TestPiSelectedConversionCarriesTheCounterpartOfASplitPair` selects only the call's record and
  asserts the result record crosses as a necessity (`ordinal 1`, pulled in by `0`), both records are
  written, and the same selection under the strict arm answers `ErrStrictSelection` before anything is
  written.
- **D4** — the keep-all receipts above, the throw-away probe's byte-identical before/after transcripts
  (§2), and the unchanged unflagged Pi native run in §4.
- **D5** — `TestTheSelectionPairsRefuseABadSelectionRequestBeforeTheSourceIsOpened` (`./cmd/ccc`) crosses
  an empty specification, a malformed one and a strict flag without `--select` with both selection pairs:
  usage exit code, no read and no file under the target home. The core's own matrix
  (`TestTheEngineAnswersABadSelectionOnTheReferencePairBeforeAnythingIsRead`) is unchanged.
- **D6** — the four arms below, each with its own red arm inside the case.
- **The unit's write half** — `TestPiSelectedConversionRefusesAClosedUnitWhoseResultHasNoOutput` plans a
  unit whose result holds no text: the refusal names the writer's category (`empty_tool_results`) rather
  than counting a result that never crossed.
  `TestPiSelectedConversionRefusesASplitUnitOnACompactionBoundary` runs both directions of the boundary
  split (call on the boundary, and result on it): the refusal is the same and happens before anything is
  written.
- **The plan check's red arm** — `TestPiSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree` mutates a
  verified session's disposition row and then an item's attributed position: the round-trip comparison
  still holds, and the plan check turns `structure.selection` red with the mismatched positions.
- **The shared item check's spelling rule** — `TestCodexSelectedConversionCanonicalisesOneArgumentObject`
  (`./internal/ccc`) carries a call whose argument object spells insignificant whitespace through the
  Codex route: the Codex writer holds the record's own bytes while this route's Pi sibling compacts them,
  so the check compares canonical bytes on both sides. The first native Pi run failed on the
  uncompacted comparison and this is the regression the fix leaves behind.

## 3. The seam's dispositions on this route

`TestPiSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome` (**D6(a)(b)(c)**) is the
negative case the superseded PR never closed. The selected record keeps a call whose archive-derived
`ResultContent` holds a progress event, while the record the read held that event on is omitted by the
selection. With the carried plan the summary is not written (no `toolResult` entry for the call), the
call stays outstanding (`calls_undischarged` 1) and the omitted event is counted
(`unpaired_tool_results` 1). The case's second arm lowers the same **reduced** document — the records the
closure delivered and nothing else — through the unflagged writer, which has no seam to read: it writes
the summary as the call's completion, so the case fails without the carried disposition.

`TestPiSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor` (**D6(d)**) is the second
negative case. A delivered compaction boundary record accounts for a call and the result it replaced; Pi's
compaction entry carries the summary and no field for either. The selected conversion publishes the
boundary, counts both under `compaction_record_tool_evidence`, and the boundary's disposition row names
the category. The reduced document through the unflagged writer counts nothing — the evidence vanishes,
which is the red arm. The shape is synthetic: the carried readers lower a compaction receipt to
`CompactionLine`/`Message` records, and none emits a `CompactionBoundary`-shaped conversation message
today, so the proof exercises the writer against the route's contract input rather than a harness
document (Q-0018-01).

Two shapes fix the unresolved-relation count's meaning on this route, and
`TestPiSelectedConversionChargesTheSameTreeRelationsAsTheUnflaggedWriter` pins both. A read record with no
stated parent after an entry has been written is charged exactly as the unflagged conversion charges it. A
selection that omits a linked prefix is not: its retained stream starts at its first delivered record, the
source's own order cut at the selection's start, so `tree.parentFor` answers a root for a parent the read
holds but the conversion did not write when no entry stands before it, rather than an invented place. The
branch is gated on the selection having omitted the read's first record (`sourceTree.truncatedPrefix`),
which the selected writer sets and nothing else does: the unflagged writer walks its whole read from the
first record, and its own pinned cycle case (`TestPiSessionEndsAWalkThroughARecordedCycle`, four relations
counted) is what the ungated form broke in the fix round -- the first deliverable entry can name a record
the read holds that a whole-read walk reaches later, and that is a relation the conversion cannot place.
The two conversions agree on both selected shapes, and the unflagged count is untouched.

`TestPiSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree` (**D6(e)**) pins the retained ancestry on
the format's own surface: a delivered record whose source parent is a record the selection omits hangs off
the place the unflagged writer gives that record (the assistant's call entry), not off the entry before it
on the reduced stream (the tool-result entry), and `unresolved_source_parents` stays 0.

`TestPiSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk` (**D6(f)**) pins the pre-cut membership.
The first arm's selection ends on a record the unflagged line walk leaves off the source's line while the
read's own branch verdict establishes it on that line: the selected conversion succeeds from the seam's
answer, and the case asserts that the unflagged rule over the same read would have refused
(`ErrUnrepresentableLeaf`) — the two answers cannot be confused. The second arm hands the leaf rule a
binding whose answer is established-off-line and requires the refusal. The characterized Claude read
surfaces only the selected line, so the production answer can only be on-line or unestablished; the rule
is pinned at the seam's own level rather than by a read the carried parser cannot produce.

`TestPiSelectedConversionRefusesARecordTheTargetTreeCannotPlace` pins the reachability refusal. A
linear-shaped read carries no stated source line, and its ancestry may hold a branch the resumed walk
never returns to: the case writes root, a side branch under the root, the resumed record under the root
and a tail under that, so the side branch's entry sits in the file but off the walk from the last entry
through `Entry.Parent`. The conversion refuses with `ErrUnrepresentableLeaf` instead of reporting the
side record `emitted`; an entry whose source line is stated is not charged (its place is the read's own
statement) and the two map tests that establish the keyed-read case run on every record.

The four mutations that turn these arms red (each applied alone to the final tree, run, then reverted):

| mutation | case | verbatim failure |
| --- | --- | --- |
| the selected path no longer skips the archive summary (`writeToolEvidence`'s `if plan != nil { return }` removed) | `TestPiSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome` | `the selection cannot be carried by this route: the record at ordinal 0 (position 0; the specification named it) has no truthful Pi record: the writer wrote or counted 1 of the closure's 0 planned result(s), so a closed unit did not cross whole [compaction_record_tool_evidence, …, empty_tool_results]; the whole selection is refused before installation` — `FAIL` |
| `writeCompaction` no longer counts the boundary's call/result (`lossCompactionCalls`/`lossCompactionResults` updates removed) | `TestPiSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor` | `the selection cannot be carried by this route: the record at ordinal 1 (position 1; the specification named it) has no truthful Pi record: the writer wrote or counted 0 of the record's 1 recorded call(s), so a recorded invocation has no target record and no counted omission [empty_tool_results, unpaired_tool_results]; the whole selection is refused before installation` — `FAIL` |
| the omitted-record walk is removed (`startRecord`/`endRecord` skipped for omitted records) | `TestPiSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree` | `unresolved_source_parents = 1, want the carried relations to resolve without an invented place` (the child's `parentId` was the tool-result entry) — `FAIL` |
| the leaf rule no longer asks the seam (`leafMembershipRefusal` answers nil) | `TestPiSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk` | `a read establishing the record off its line = <nil>, want ErrUnrepresentableLeaf` — `FAIL` |
| the target-side reachability walk is removed (`selectedReachabilityRefusal` answers nil) | `TestPiSelectedConversionRefusesARecordTheTargetTreeCannotPlace` | `error = <nil>, want ErrUnrepresentableLeaf` — `FAIL` |

## 4. Native acceptance (the Pi loader's own answer)

`python scripts/pi-native-check.py --selection 0-3` builds `ccc`, converts a **copy** of the committed
Claude Code fixture with `--select 0-3` into a throw-away Pi home, and drives that home's own loader
against a throw-away copy of the installed session. Its selected branch reads the markers from
`get_messages`; the file walk the unflagged arm compares against is not recorded at all in this arm. The
run, verbatim in part:

```
PASS: ccc builds with the flags upstream ships
PASS: ccc continue writes one JSON result document
PASS: the conversion reports the conversation it carried and every loss category — carried 3 message(s), 1 call(s), 1 result(s); loss categories named: 37
PASS: the structural read-back verified the installed session
PASS: the conversion reports the selection it performed — state=converted, spec='0-3'
PASS: the selection names the records it carried and the ones it left behind — included=4, excluded=4, necessities=0
PASS: the disposition table accounts for every record the read surfaced — 8 row(s) for the report's 8 record(s)
PASS: the disposition rows name the read's own order — positions 0,1,2,3,4,5,6,7
PASS: every planned-emit record was emitted with at least one target item — 4 planned-emit row(s)
PASS: every planned-omit record produced no target item — 4 planned-omit row(s)
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 8, "planned_emit": 4, "planned_omit": 4, "emitted": 4, "omitted": 4}
PASS: the excluded marker is in the source the selection leaves behind: 'Four attempts with exponential backoff' — 1 occurrence(s) in the copied source
PASS: ccc continue exits 0 for a conversion whose verification ran — exit 0; stderr Warning: No models available. Use /login to log into a provider via OAuth or API key. See:
  C:\Users\lhan\AppData\Local\mise\installs\pi\1.8.0\docs\providers.md
  C:\Users\lhan\AppData\Local\mise\installs\pi\1.8.0\docs\models.md
No session found matching '20bf8c84-c8e3-4aed-a170-ef4b9661c3c2'
PASS: the installed session exists at the reported path — sessions\--Q--.tools-.temp-ccc-pi-native-check-76g0i4wz-workspace--\2026-05-04T09-15-00Z_01a251af-8df3-7825-8a09-bec047e95f2d.jsonl [hard-link]
PASS: the installed file is a Pi session, installed where its working directory spells — sessions\--Q--.tools-.temp-ccc-pi-native-check-76g0i4wz-workspace--\2026-05-04T09-15-00Z_01a251af-8df3-7825-8a09-bec047e95f2d.jsonl; entries {'message': 4, 'role:assistant': 2, 'role:toolResult': 1, 'role:user': 1, 'session': 1}
PASS: the installed file's assistant records carry a usage object — 2 assistant message(s), 0 without a usage object
PASS: the load check verified the installed session natively — the harness's own loader read the session and answered about it (sessionId "01a251af-8df3-7825-8a09-bec047e95f2d", messageCount 4); the same question with an unknown session id answered "No session found matching". The check ran against a throw-away copy of the converted bytes (Q:\.tools\.temp\ccc-pi-load-2248028412\sessions\--Q--.tools-.temp-ccc-pi-native-check-76g0i4wz-workspace--\2026-05-04T09- …[the rest of this output was dropped]
PASS: the harness's own loader answers about the installed session — sessionId '01a251af-8df3-7825-8a09-bec047e95f2d', messageCount 4
PASS: the loader's own view holds the selected history (get_messages answered) — 4 message(s) in the harness's own list
PASS: the loader's own view holds the selected history: 'Summarize the retry policy in internal/retry/policy.go.' — 1 of 18 string(s)
PASS: the loader's own view holds the selected history: 'I will read the retry policy first.' — 1 of 18 string(s)
PASS: the loader's own view holds the selected history: 'const MaxAttempts = 4' — 1 of 18 string(s)
PASS: the loader's own view omits the excluded history: 'Four attempts with exponential backoff' — 0 of 18 string(s)
PASS: the unknown-id control arm reports no such session — No session found matching '01a1c335-dead-beef-0000-000000000000'
PASS: the load check ran against a copy and left the installed file alone
PASS: the printed resume_command reads as a POSIX shell line naming the session — cd 'Q:\.tools\.temp\ccc-pi-native-check-76g0i4wz\workspace' && PI_CODING_AGENT_DIR='Q:\.tools\.temp\ccc-pi-native-check-76g0i4wz\pi-home' PI_CODING_AGENT_SESSION_DIR='Q:\.tools\.temp\ccc-pi-native-che …[the rest of this output was dropped]
PASS: the printed exec_resume_command reads as a POSIX shell line naming the session — cd 'Q:\.tools\.temp\ccc-pi-native-check-76g0i4wz\workspace' && PI_CODING_AGENT_DIR='Q:\.tools\.temp\ccc-pi-native-check-76g0i4wz\pi-home' PI_CODING_AGENT_SESSION_DIR='Q:\.tools\.temp\ccc-pi-native-che …[the rest of this output was dropped]
PASS: the source fixture tree is unchanged — 1 file(s) digested before and after
PASS: the planted unrelated session is unchanged
PASS: every session the home already held is unchanged
PASS: the conversion wrote no id the home already held — 01a251af-8df3-7825-8a09-bec047e95f2d is new among the session id(s) the home's own header lines record
scratch removed (Q:\.tools\.temp\ccc-pi-native-check-76g0i4wz)
RESULT: PASS — 32 check(s), none failed
```

The seeded-provider line above the checks records a `SKIP` with its reason — this host's Pi agent directory
names no provider for a turn, and this run asks for no turn — and the run still passes: the loader stages
need the session alone (`--offline --no-tools`).

The unflagged path was re-run on the same tree and is unchanged (`RESULT: PASS — 22 check(s), none
failed`), which is D4's native half beside the offline receipts.

## 5. What this record does not claim

- The selected native run above is not a gate step; it needs the Pi binary. The gate's offline half is §2
  and §6.
- No real turn was run in the selected session: the arm asks the loader and its own view, not a resumed
  turn (goal 0005 owns the repeat/resume scenario for the baseline route).
- The marker claim is about the history Pi's own `get_messages` shows, searched over the strings that
  answer holds (never a serialized copy of it, where a quote or a line break would be escaped); the tool
  call's argument object and the result's bytes are proven by the offline structural comparison and the
  conversion's own item check, not by the marker text. The excluded marker is first proven present in the
  copied source, so the exclusion is a choice about this run's source rather than a marker the fixture
  never held.
- The recorded native arm selects `0-3` of one small fixture, not a wide range of a real transcript. A
  delivered system record that carries no tool evidence and a trace-only record both refuse by name (the
  same shapes the reference route refuses), so the intended use is a spec that excludes them (or a source
  that holds none).
- The two negative-case arms lower the reduced document through the **unflagged writer** to show what the
  writer would do without the seam. That is the same mutation the superseded PR's finding was stated as;
  it is not a claim that the unflagged writer is wrong about unflagged conversions.
- `structure.selection` is a read-back-gated check of the writer's own item attribution; the independent
  value-level proof is conversion-time (`verifyItemsBelongToSelection`), and both are required before the
  session is installed.

## 6. Gate

The local gate, run on the increment's final tree with the compiler above on `PATH` (the only difference
from a bare `python scripts/gate.py` on this host; the toolchain is disclosed in the header):

```
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0018
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3640 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin, and this run does not delete a directory it did not create: C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 522 tests in 53.167s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5815 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 (its symlink layer stores a link's target with backslashes, so the pin's target was folded to compare; git's own working-tree comparison of those links is the same spelling, and their index entries are still the pin's) | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 18 row(s) verified | docs/evidence/0009d-citations.tsv: 12 row(s) verified | docs/evidence/0009f-citations.tsv: 3 row(s) verified | docs/evidence/0018-citations.tsv: 13 row(s) verified
  PASS     secrets     no leaks found in 265 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

The run quoted is the local one on the review tree; this record's own §6 block is the only edit after
it, and the same `scripts/gate.py` runs on CI's `gate (ubuntu-latest)` / `gate (windows-latest)` legs on
the pull request's exact head.

`portability` is the gate's optional network step: its cached checkout is at `f5020ef6…`, not the pinned
`83195c8a…`, and the step refuses to delete a directory it did not create; `docs/harness.md` documents
that it is optional. The four required steps (`parity`, `oraclelock`, `citations`, `selftest`) and the Go
steps passed on this host.
