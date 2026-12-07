# Evidence — 0020 — Fan the selection seam out to OpenCode

Branch `wxxb789/call-ccc-0020` at base `0fd4a16` (0019's squash merge). Contract:
[`docs/goals/0020-opencode-selection-seam.md`](../goals/0020-opencode-selection-seam.md); plan:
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
  single outcome slot); a result the importer cannot hold truthfully (a progress event, a third status
  word, empty text) refuses the whole selection by name, while a call the source left undischarged is
  omitted and counted. A delivered compaction boundary counts the calls and planned results it accounts
  for (`compaction_record_tool_evidence`). A delivered record the read established off the source's line
  refuses (`ErrUnrepresentableLeaf`). Each result item is attributed to the record it was read on, so the
  disposition table and the plan check count each occurrence where the read found it.
- **`ccc/internal/ccc/opencode_target.go`** — the converter gained its selected mode (`selected`,
  `selection`, `itemPosition`, `dispositions`, `writtenUnitResults`, `unitLossBefore`), the boundary's
  tool-evidence counters, the `selectionLosses` category, and `openCodeCall.Name`/`ResultPosition`/
  `ResultHandle`. Every written item carries its source position; the unflagged path is byte-identical.
- **`ccc/internal/ccc/selection_lowering.go`** — `verifyItemsBelongToSelectionWithDialogue` is the shared
  item check with the route's own dialogue rendering; `verifyItemsBelongToSelection` delegates with the
  source projection, so the Pi/Codex routes are unchanged.
- **`ccc/internal/ccc/opencode_install.go`** — `VerifyOpenCodeSessionStructure` derives the plan check
  (`structure.selection`) from the items the round-trip comparison verified against the installed store;
  an unflagged session has no dispositions and is untouched.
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
  PASS     gofmt       3641 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin, and this run does not delete a directory it did not create: C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 552 tests in 66.295s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5824 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 (its symlink layer stores a link's target with backslashes, so the pin's target was folded to compare; git's own working-tree comparison of those links is the same spelling, and their index entries are still the pin's) | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 18 row(s) verified | docs/evidence/0009d-citations.tsv: 12 row(s) verified | docs/evidence/0009f-citations.tsv: 3 row(s) verified | docs/evidence/0018-citations.tsv: 13 row(s) verified | docs/evidence/0019-citations.tsv: 16 row(s) verified | docs/evidence/0020-citations.tsv: 15 row(s) verified
  PASS     secrets     no leaks found in 249 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

`portability` is the disclosed network step; the cached checkout on this host is a different revision
and the step refuses to delete a directory it did not create. Every required step (`parity`,
`oraclelock`, `citations`, `selftest`) and every Go step passed.

## 3. The OpenCode native selected arm, against the installed harness

`scripts/opencode-native-check.py --selection 0-3` (no `--resume-prompt`, so no model turn) ran against
the installed OpenCode binary. The selected conversion carried records 0–3 (the opening prompt, two
assistant records and the call's recorded result), left record 4's answer behind, and the harness's own
`session export --standalone` answered the three messages the conversion wrote:

```
repo:        Q:\wd\orca\workspaces\call-ccc\call-ccc-0020
direction:   claude:9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10 → opencode
target:      opencode (C:\Users\lhan\AppData\Local\mise\installs\aqua-anomalyco-opencode\latest\opencode.EXE; opencode v2.4.5)
…
PASS: the conversion reports the conversation it carried and every loss category — carried 3 message(s), 1 call(s), 1 result(s); loss categories named: 46
PASS: the conversion reports the selection it performed — state=converted, spec='0-3'
PASS: the selection names the records it carried and the ones it left behind — included=4, excluded=4, necessities=0
PASS: the disposition table accounts for every record the read surfaced — 8 row(s) for the report's 8 record(s)
PASS: the disposition rows name the read's own order — positions 0,1,2,3,4,5,6,7
PASS: every planned-emit record was emitted with at least one target item — 4 planned-emit row(s)
PASS: every planned-omit record produced no target item — 4 planned-omit row(s)
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 8, "planned_emit": 4, "planned_omit": 4, "emitted": 4, "omitted": 4}
PASS: the route's own load check verified the installed session natively — the harness's own reader resolved the installed session and answered with its own id and 3 message(s); the same command with an unknown session id refused it, naming ses_unknown_control_0000000000. The check ran with a scratch configuration and state directory and without the credential names the harness could read, and it billed no model turn
PASS: the harness's own reader answers the installed session's document — exit 0; id 'ses_Aa01rGG31kxULvbj65hnnRu8oF', 3 message(s)
PASS: the harness's own reader holds every message the conversion wrote — the store's own document holds 3 message(s); the conversion carried 3
PASS: the installed session holds the source's own first prompt — 'Summarize the retry policy in internal/retry/policy.go.'
PASS: the installed session holds the source's tool call and its recorded result — toolu_01Example0000000000000000 Read [completed] input {"file_path": "/home/user/code/example-api/internal/retry/policy.go"} result 'package retry\n\nconst MaxAttempts = 4'
PASS: the exported selected history holds exactly the boundaries the conversion carried — 0 compaction message(s); the conversion carried 0
PASS: the harness's own exported records hold the selected history: 'Summarize the retry policy' — 25 string(s) in the harness's own answer
PASS: the harness's own exported records hold the selected history: 'const MaxAttempts = 4' — 25 string(s) in the harness's own answer
PASS: the harness's own exported records omit the excluded history: 'Four attempts with exponential backoff' — absent from the harness's own answer
PASS: every exported assistant record carries the importer's own time.completed — 2 assistant record(s), 0 without time.completed
PASS: the exported selected history holds the source's tool evidence for the carried parts — toolu_01Example0000000000000000 Read [completed] input {"file_path": "/home/user/code/example-api/internal/retry/policy.go"} result 'package retry\n\nconst MaxAttempts = 4'
PASS: the excluded marker is in the source the selection leaves behind: 'Four attempts with exponential backoff' — 45 string(s) in the source copy
PASS: the installed session's own records are unchanged by the check (session export records, not the database file's bytes) — exit 0; the harness's own document is identical before and after
PASS: the source fixture tree is unchanged — 1 file(s) digested before and after
PASS: the planted unrelated session is unchanged — exit 0; its document is byte-identical before and after
RESULT: PASS — 46 check(s), none failed
```

The run's elided lines are the identity, path and printed-invocation checks, all `PASS` in the full
transcript. The measured facts this arm rests on are goal 0007's: an assistant message without
`time.completed` is silently dropped; the importer accepts only `completed`/`error` tool states; and
`session export` answers the same records while the database file's bytes move with the harness's WAL
handling.

## 4. The citations, row by row

`docs/evidence/0020-citations.tsv` carries fifteen rows, one gate-runnable Go test each. The two negative
cases are D6-identity and D6-status: a progress event and a third status word have no truthful outcome
slot, so the selected conversion refuses the whole selection, while the unflagged writer over the same
document leaves the call out and publishes neither a completed outcome nor the progress text. D6-boundary
is the compaction ledger (`compaction_record_tool_evidence`, counted and repeated in the record's
disposition row). D1-lowering and D2-plan-check run over an installed store built by
`internal/ccc/opencodefixture` (a fixture, not a writer): the plan check turns red on a mutated row or a
misplaced item and verifies on the matching artifact. The native arm is not a row because it needs the
harness; its run is §3.

## 5. Defaults taken, recorded rather than asked

- **Q-0020-01** — a result occurrence is attributed to the record it was read on, even though the
  harness's part lives in the call's message.
- **Q-0020-02** — a closed unit whose result has no truthful state refuses; an undischarged call is
  omitted and counted, never completed.
- **Q-0020-03** — a flat target refuses a delivered record the read established off-line.
- **Q-0020-04** — source-kind immutability is measured on `session export` records, never the database
  file's bytes.

All four are reversible defaults inside the contract, disclosed in `docs/decisions/OPEN-QUESTIONS.md`.

---

The transcript in §2 is one full gate run of this tree; every required step passed on every run this
increment made. The citations step's 15 rows and the selftest's 552 cases include this increment's tests.
