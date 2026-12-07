# Evidence — 0020 — Fan the selection seam out to OpenCode

Branch `wxxb789/call-ccc-0020` at base `0fd4a16` (0019's squash merge). Contract:
[`docs/goals/archive/0020-opencode-selection-seam.md`](../goals/archive/0020-opencode-selection-seam.md); plan:
[`docs/plans/0020-opencode-selection-seam.md`](../plans/0020-opencode-selection-seam.md) (its "where the
implementation departed" section names the choices the accepted plan left open); citations:
[`0020-citations.tsv`](0020-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, OpenCode `2.4.5` (the route's pinned
format version is `2.2.5`; the host's installed harness answered `opencode v2.4.5`, and every member this
increment reads was measured on 2.2.5 by goal 0007), the carried AgentsView pin
`83195c8a6861b8c74a4b6cb87512817fed6f8584`. The Go steps ran with the WinLibs UCRT GCC
`C:\Users\lhan\AppData\Local\Microsoft\WinGet\Packages\BrechtSanders.WinLibs.POSIX.UCRT_Microsoft.Winget.Source_8wekyb3d8bbwe\mingw64\bin\gcc.exe`
on `PATH` and `CGO_ENABLED=1`; the toolchain is outside the repository and is not part of the increment.
Output is quoted verbatim; where a run's line is quoted in part, the cut is marked
`…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/opencode_selection.go`** (new) — `convertSelectedToOpenCodeTarget` and
  `ConvertSelectedToOpenCodeSession` lower a closed selection into the harness's own import document. The
  read's whole record stream is walked: only the closure's records write messages, every surfaced record
  keeps a disposition row, and an omitted record writes nothing. The plan is built from the closure's
  units, not from the unflagged two-pass result pairing, so a result the selection left behind never
  answers a carried call. A closed unit's result is written only inside its call's tool part (the call's
  single outcome slot); a result the importer cannot hold truthfully (no stated outcome, a progress event,
  a third status word, empty or whitespace-only text) refuses the whole selection by name from the plan,
  before any message is written, while a call the source left undischarged is omitted and counted. A
  delivered compaction boundary counts the calls and planned results it accounts
  for (`compaction_record_tool_evidence`); a unit whose call and result are both read on the boundary is
  counted rather than written, so it needs no outcome word — the writability rule is the rule of a written
  part. A delivered record the read established off the source's line refuses (`ErrUnrepresentableLeaf`).
  Each result item is attributed to the record it was read on, so the disposition table and the plan check
  count each occurrence where the read found it.
- **`ccc/internal/ccc/opencode_target.go`** — the converter gained its selected mode (`selected`,
  `plannedResultsOnRecord`, `itemPosition`, `dispositions`, `writtenUnitResults`), the boundary's
  tool-evidence counters, the `selectionLosses` category, and `openCodeCall.Name`/`ResultPosition`/
  `ResultHandle`. Every written item carries its source position and, for a result, the outcome word the
  part states; the unflagged path's bytes are unchanged.
- **`ccc/internal/ccc/selection_lowering.go`** — `verifyItemsBelongToSelectionWithDialogue` is the shared
  item check with the route's own dialogue rendering; `verifyItemsBelongToSelection` delegates with the
  source projection, so the Pi/Codex routes are unchanged.
- **`ccc/internal/ccc/opencode_install.go`** — `VerifyOpenCodeSessionStructure` derives the plan check
  (`structure.selection`) from the items the round-trip comparison verified against the installed store;
  a selected session's read-back also compares each part's outcome word, while an unflagged session has
  no dispositions and keeps the text-only comparison.
- **`ccc/internal/ccc/targets.go`** — the OpenCode route names the characterized Claude Code transcript as
  its `SelectionSource` and sets `ConvertSelected`; the pair gate and its refusal sentence are spelled
  from the route table.
- **`ccc/internal/ccc/selection_gate.go`, `ccc/internal/ccc/continue.go`, `ccc/cmd/ccc/main.go`** — the
  refusal and both help surfaces name the four pairs (Codex, Pi, OMP, OpenCode) and goal 0021.
- **`scripts/opencode-native-check.py`** — `--selection SPEC`, `--marker` and `--excluded-marker`: the
  selected arm converts with `--select`, checks the report through the shared
  `native_check_common.check_selection_report`, asserts the markers against the harness's own
  `session export --standalone` answer, asserts every exported assistant record carries `time.completed`,
  compares the store's tool evidence with the copied source's own bytes for the carried parts, proves the
  excluded markers present in the copied source's decoded records, and exports the installed session
  twice around the reads to assert the records are unchanged — never the database file's bytes.
- **Tests** — `ccc/internal/ccc/opencode_selection_test.go` (new), the pair-gate matrix and route-table
  case, the CLI selection matrices and the report case over four pairs, and the native check's selected
  arm (`scripts/tests/test_opencode_native_check.py`).
- **Documents** — this record, the citations manifest, the plan; `docs/runtime-invariants.md` (the 0020
  contract and scope), `docs/conventions.md` and `docs/harness.md` (the selected OpenCode arm),
  `docs/goals/` (0019 archived at `0fd4a16` with its links retargeted; 0020's prerequisite pointed at
  accepted 0009d/0009f and its status set to the branch), `docs/decisions/OPEN-QUESTIONS.md`
  Q-0020-01/02/03/04.

## 2. Offline checks — the full local gate

The final tree's gate, run from the repository root with the compiler above:

```
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0020
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3643 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin, and this run does not delete a directory it did not create: C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 557 tests in 74.320s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5824 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 (its symlink layer stores a link's target with backslashes, so the pin's target was folded to compare; git's own working-tree comparison of those links is the same spelling, and their index entries are still the pin's) | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 18 row(s) verified | docs/evidence/0009d-citations.tsv: 12 row(s) verified | docs/evidence/0009f-citations.tsv: 3 row(s) verified | docs/evidence/0018-citations.tsv: 13 row(s) verified | docs/evidence/0019-citations.tsv: 16 row(s) verified | docs/evidence/0020-citations.tsv: 19 row(s) verified
  PASS     secrets     no leaks found in 249 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

`portability` is the disclosed network step; the cached checkout on this host is a different revision
and the step refuses to delete a directory it did not create. Every required step (`parity`,
`oraclelock`, `citations`, `selftest`) and every Go step passed.

## 3. The OpenCode native selected arm, against the installed harness

`scripts/opencode-native-check.py --selection 0-1,4-7` (no `--resume-prompt`, so no model turn) ran
against the installed OpenCode binary. The selected conversion carried records 0–1 and 4–7 (the opening
prompt, its first answer, the answer after the call, the compaction boundary and the closing exchange) and
left records 2–3 — the fixture's tool pair, whose result records no status word — behind. The harness's
own `session export --standalone` answered the six messages the conversion wrote:

```
repo:        Q:\wd\orca\workspaces\call-ccc\call-ccc-0020
direction:   claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 → opencode
target:      opencode (C:\Users\lhan\AppData\Local\mise\installs\aqua-anomalyco-opencode\latest\opencode.EXE; opencode v2.4.5)
…
PASS: the conversion reports the conversation it carried and every loss category — carried 6 message(s), 0 call(s), 0 result(s); loss categories named: 46
PASS: the conversion reports the selection it performed — state=converted, spec='0-1,4-7'
PASS: the selection names the records it carried and the ones it left behind — included=6, excluded=2, necessities=0
PASS: the disposition table accounts for every record the read surfaced — 8 row(s) for the report's 8 record(s)
PASS: the disposition rows name the read's own order — positions 0,1,2,3,4,5,6,7
PASS: every planned-emit record was emitted with at least one target item — 6 planned-emit row(s)
PASS: every planned-omit record produced no target item — 2 planned-omit row(s)
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 8, "planned_emit": 6, "planned_omit": 2, "emitted": 6, "omitted": 2}
PASS: the route's own load check verified the installed session natively — the harness's own reader resolved the installed session and answered with its own id and 6 message(s); the same command with an unknown session id refused it, naming ses_unknown_control_0000000000. The check ran with a scratch configuration and state directory and without the credential names the harness could read, and it billed no model turn
PASS: the harness's own reader answers the installed session's document — exit 0; id 'ses_6hm1M4vJWqpp9O1zoL9yFUvOT7', 6 message(s)
PASS: the harness's own reader holds every message the conversion wrote — the store's own document holds 6 message(s); the conversion carried 6
PASS: the exported selected history holds exactly the boundaries the conversion carried — 1 compaction message(s); the conversion carried 1
PASS: the harness's own exported records hold the selected history: 'Summarize the retry policy' — 6 string(s) in the harness's own answer
PASS: the harness's own exported records hold the selected history: 'Four attempts with exponential backoff' — 6 string(s) in the harness's own answer
PASS: the harness's own exported records hold the selected history: 'The cap is configured in internal/retry/config.go' — 6 string(s) in the harness's own answer
PASS: the harness's own exported records omit the excluded history: 'const MaxAttempts = 4' — absent from the harness's own answer
PASS: the harness's own exported records omit the excluded history: 'toolu_01Example0000000000000000' — absent from the harness's own answer
PASS: every exported assistant record carries the importer's own time.completed — 3 assistant record(s), 0 without time.completed; the conversion carried 3
PASS: the exported selected history holds the source's tool evidence for the carried parts — 0 part(s); the conversion carried 0
PASS: the excluded marker is in the source the selection leaves behind: 'const MaxAttempts = 4' — 16 string(s) in the source copy
PASS: the excluded marker is in the source the selection leaves behind: 'toolu_01Example0000000000000000' — 16 string(s) in the source copy
PASS: the installed session's own records are unchanged by the check (session export records, not the database file's bytes) — exit 0; the harness's own document is identical before and after
PASS: the source fixture tree is unchanged — 1 file(s) digested before and after
PASS: the planted unrelated session is unchanged — exit 0; its document is byte-identical before and after
RESULT: PASS — 47 check(s), none failed
```

The run's elided lines are the identity, path and printed-invocation checks, all `PASS` in the full
transcript. The measured facts this arm rests on are goal 0007's: an assistant message without
`time.completed` is silently dropped; the importer accepts only `completed`/`error` tool states; and
`session export` answers the same records while the database file's bytes move with the harness's WAL
handling.

On this default selection the arm carries no tool parts — the fixture's only pair records no outcome
word, which the selected plan refuses — so its evidence line reports `0 part(s); the conversion carried
0`: that receipt proves the pair's exclusion, not a positive native carriage. The tool part's write and
import path is proved by the unflagged arm's own check (the installed session holds the source's call and
its recorded result) and by the Go fixture tests (D1-lowering, D2-plan-check, D2-read-back-status); a
selected arm that carries a part needs a source record whose result states an outcome.

## 4. The citations, row by row

`docs/evidence/0020-citations.tsv` carries nineteen rows, one gate-runnable Go test each. Four rows pin
the refusals the selected plan decides before any message is written: a progress event (D6-identity), a
third status word (D6-status), no recorded status word at all (D2-unstated) and a call/result pair split
across a compaction boundary (D1-split-unit). The first three pair the refusal with the unflagged writer
over the same document: the progress event and the third status word leave the call out, and the unstated
result is written under the unflagged writer's own `completed` default — the state the selected plan
refuses to invent. D1-split-unit has no unflagged arm, because a boundary message carries no tool part in
either mode. D2-one-slot refuses a second result the read links to one call (`repeated_tool_results`)
rather than choose one silently; D2-read-back-status makes the selected round trip compare each part's
outcome word — naming the word beside the text's digest when the two differ — so a store that states
`error` where the document wrote `completed` fails verification with unchanged text. D6-boundary is the
compaction ledger (`compaction_record_tool_evidence`, counted and repeated in the record's disposition
row; a unit whose call and result are both read on the boundary is counted rather than written, so no
outcome word is required of it). D1-lowering and D2-plan-check run over an installed store built by
`internal/ccc/opencodefixture` (a fixture, not a writer): the plan check turns red on a mutated row or a
misplaced item and verifies on the matching artifact. The native arm is not a row because it needs the
harness; its run is §3.

## 5. Defaults taken, recorded rather than asked

- **Q-0020-01** — a result occurrence is attributed to the record it was read on, even though the
  harness's part lives in the call's message.
- **Q-0020-02** — a closed unit whose result has no truthful state (no recorded status word, a progress
  event, a third status word, empty or whitespace-only text) refuses while planning; an undischarged call
  is omitted and counted, never completed. A unit whose call and result are both read on a compaction
  boundary is exempt: the boundary writes no part and counts the pair. The carried Claude Code parser
  records no status word for a non-error result, so a successful pair is refused by this default; the
  consequence and its reversal are recorded in Q-0020-02.
- **Q-0020-03** — a flat target refuses a delivered record the read established off-line.
- **Q-0020-04** — source-kind immutability is measured on `session export` records, never the database
  file's bytes.

All four are reversible defaults inside the contract, disclosed in `docs/decisions/OPEN-QUESTIONS.md`.

---

The transcript in §2 is one full gate run of this tree; every required step passed on every run this
increment made. The citations step's 19 rows and the selftest's 557 cases include this increment's tests.
