# Evidence — 0009d (Codex lowering and native acceptance)

Increment branch `feat/0009d-codex-lowering` at base `ff487e9c9a08c3728652a8c5a2ba6a218f24b547`
(`docs: trim AGENTS.md and docs/harness.md bloat (#29)`). Contract:
[`docs/goals/0009d-codex-lowering.md`](../goals/archive/0009d-codex-lowering.md); plan:
[`docs/plans/0009d-codex-lowering.md`](../plans/0009d-codex-lowering.md) (its "where the implementation
departed" section names the choices the accepted plan left open); citations:
[`0009d-citations.tsv`](0009d-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, `codex-cli 0.174.0`, the carried
AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584` (`v0.47.0-181-g83195c8a`). The host has no C
compiler on `PATH`; the Go steps ran with a MinGW-w64 GCC 16.2.0 (UCRT, POSIX threads) unpacked under
`Q:\.scratch\call-ccc\0009d\tools\mingw\mingw64\bin`, `CC` pointing at its `gcc.exe`, `CGO_ENABLED=1`.
That toolchain is outside the repository and is not part of the increment; the Windows compiler boundary
in [`docs/harness.md`](../harness.md#platform-boundary) is what a gate run without it reports. Output is
quoted verbatim; where a run's line is quoted in part, the cut is marked `…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/selection_gate.go`** — the pair gate now accepts a selection request on the
  reference pair (the route table's own `ReferenceSource` designation) and refuses every other pair by
  name, naming goals 0018–0021; `--strict-selection` without `--select`, an empty specification and a
  malformed one are answered before any read; `IsSelectionRefusal` also answers the selector's parse and
  strict refusals. The request is checked before `CheckVerifyOptions` on both seams (Q-0009b-06).
- **`ccc/internal/ccc/binding.go`** — `characterizedRead` is the one predicate the keep-all pass and the
  selection acceptance share; no fact rule changed.
- **`ccc/internal/ccc/targets.go`** — `targetRoute.ConvertSelected` is set only on the Codex route.
- **`ccc/internal/ccc/continue.go`** — `Continue` resolves the selection after the read and before any
  target fact or write; an archive projection or another provider is refused by name; the selected
  conversion hands the closure's product to the route's lowering instead of running the unflagged
  conversion; `ConversionReport` carries `selection` and `record_dispositions`.
- **`ccc/internal/ccc/codex_selection.go` (new)** — `ErrUnrepresentableSelection` and its typed refusal;
  `ConvertSelectedToCodexRollout`; the record walk that refuses a delivered record producing no target
  item (naming the writer's own loss categories) and a closed unit whose call/result did not both cross;
  the per-record disposition table.
- **`ccc/internal/ccc/codex_target.go`** — one shared builder constructor for both paths; `writeMessage`
  and `writeToolEvidence` take a selected plan (only a unit's linked result is written; the archive
  derived summary is not); `toolResult` answers whether the target could hold the result;
  `TargetItem.SourceOrdinal`/`SourcePosition` attribute items to the record they came from (unserialized,
  zero for the unflagged writer).
- **`ccc/internal/ccc/codex_install.go`** — `StructureVerification.Selection` (the plan check) is
  derived from the written items after the round-trip comparison verified the installed file holds them.
- **`ccc/cmd/ccc/main.go`** — both help surfaces describe the shipped acceptance surface; the selection
  request precedes the verification-option check and the configuration read; a selection refusal exits
  usage; the human report prints the selection classes and each required record's disposition.
- **`scripts/codex-selected-native-check.py` (new)** — the re-runnable selected native arm (D3), importing
  `scripts/codex-native-check.py` by file location for the app-server client, credential-free
  configuration seeding and fixture-copy rule; `scripts/codex-native-check.py` is not edited.
- **`scripts/tests/test_codex_selected_native_check.py` (new)** — the selected report-reading cases the
  gate's `selftest` runs.
- **Tests** — `ccc/internal/ccc/codex_selection_test.go` (new), the rewritten
  `selection_gate_test.go`, and the rewritten `cmd/ccc/selection_route_test.go`.
- **Documents** — the plan's implementation section; `docs/runtime-invariants.md` (the 0009d contract);
  `docs/conventions.md` and `docs/harness.md` (the new native arm); `docs/goals/README.md` (0009c archived,
  0009d implemented-on-branch); the 0009c goal moved to `docs/goals/archive/` with its status and links
  retargeted, and the direct links to it updated; `docs/evidence/0009b-citations.tsv`'s two renamed CLI /
  core refusal rows; `docs/decisions/OPEN-QUESTIONS.md` (Q-0009b-06 settled, Q-0009d-01 recorded); this
  record and the citations manifest.

## 2. Offline checks

The final tree's full Go suites, run in `ccc/` with the compiler above:

```
$ go test -tags fts5 -count=1 ./internal/ccc/ ./cmd/ccc/
ok      go.kenn.io/agentsview/ccc/internal/ccc      113.271s
ok      go.kenn.io/agentsview/ccc/cmd/ccc          43.969s
```

The frozen 0009a oracle (`ccc/internal/ccc/oracle_test.go` and its `testdata/oracle/`) is unedited and
ran inside that suite. The unflagged writer's bytes are unchanged: `ConvertToCodexRollout` still calls
`writeConversation`, whose only change is passing a nil plan down the same rules.

The new cases and what each clause rests on:

- **D1** — `TestCodexSelectedConversionCarriesTheClosedRecordsAndExcludesTheRest` lowers `0-3` of the
  committed Claude Code fixture: four disposition rows are `emitted`, the rest `omitted`, the artifact
  does not hold the excluded record's text, and the installed copy verifies. The refusal arms are
  `TestCodexSelectedConversionRefusesARecordWithNoTruthfulRepresentation` (sidechain and reasoning-only
  records: `ErrUnrepresentableSelection`, the ordinal and `sidechain_messages` / `reasoning_text`),
  `TestCodexSelectedConversionRefusesAClosedUnitWhoseResultCannotBeWritten` (a result with no output
  text), `TestCodexSelectedConversionRefusesARecordWhoseTextCannotBeCarried` (a system record that also
  carries a tool call: the text still refuses), `TestCodexSelectedConversionRefusesACallTheWriterSkips`
  (a compaction boundary carrying a call the unflagged record rule does not walk), and
  `TestCodexSelectedConversionRefusesAnEmptySelection` (every delivered record an empty container: no
  session is installed). `TestCodexSelectedConversionUsesBoundMembershipNotTheLineWalk` pins the 0009b
  boundary: a linear-fallback read's unestablished sibling is emitted, not refused by the unflagged
  line walk. `TestCodexSelectedConversionWritesOnlyTheClosureResults` pins the omit half: an
  unpaired result is counted by the selection and absent from the artifact.
- **D2** — the online structural check is the existing round-trip comparison (the installed file holds
  exactly the written items, both directions) followed by `structure.selection`: every planned-emit row
  holds exactly the item count the row names, every planned-omit row none, an unknown plan or an item at
  an unnamed position is a mismatch, and a failed read-back answers no plan block. The plan block alone
  still reads the writer's item labels; the independent proof is conversion-time,
  `verifyItemsBelongToSelection`, which checks each item's own value against the closure's carried
  records and units (`TestCodexSelectedItemsMustBelongToTheSelection` rejects an item attributed to an
  omitted record, a text the record does not hold, and an unplanned result).
  `TestSelectionStructureTurnsRedWhenThePlanAndTheArtifactDisagree` mutates only the plan of an artifact
  that already verified; the round-trip stays green and the plan check turns the structure block red with
  the mismatched positions, while a corrupted artifact's failed read-back leaves `Selection` absent. The
  unflagged path is covered by 0009a's oracle, not by this block (`Selection` is absent when no selection
  ran).
- **D4** — `TestSelectedConversionReportAccountsForEverySourceRecord` runs the core dry run and asserts
  the report's selection block, one disposition row per source record in read order, and the structural
  plan check; `TestContinueReportsTheSelectionOnBothSurfaces` decodes the CLI's JSON document (selection
  classes, eight rows for eight source records, plan check) and the human block; the pair gate and bad
  requests are pinned by the four `selection_gate_test.go` cases and the CLI's two matrices; Q-0009b-06's
  ordering is pinned by `TestSelectionRefusalsPrecedeVerificationOptionErrors`.
- **Selection acceptance is only over the characterized read** — `selectRequested` refuses an archive
  projection or another provider by name; the control
  `TestTheEngineAcceptsAValidSelectionOnTheReferencePair` shows the same request reaching the reader.

## 3. Native acceptance (D3)

The selected arm is re-runnable:

```
$ python scripts/codex-selected-native-check.py
```

It built `ccc`, converted a **copy** of the committed Claude Code fixture with `--select 0-3` into a
throw-away Codex home, and drove that home's own app server. Full reported checks, verbatim:

```
repo:        Q:\wd\orca\workspaces\call-ccc\hogfish
codex:       C:\Users\lhan\AppData\Local\mise\installs\codex\latest\bin\codex.EXE
codex home:  Q:\.tools\.temp\ccc-selected-native-check-zdly32he\codex-home
seeded from: C:\Users\lhan\.codex\config.toml — copied model, model_provider, [model_providers.custom].name, [model_providers.custom].base_url, [model_providers.custom].wire_api; not copied (the throw-away home is not a copy of the host's configuration: it is seeded with the settings that answer the loader's question, never with one that can hold a credential, so a provider whose credential is written there must take it from the environment): [model_providers.opencode], [model_providers.opendesign], [model_providers.tencent-litellm], approval_policy, model_auto_compact_token_limit_scope, model_catalog_json, model_reasoning_effort, model_reasoning_summary and 22 more
source:      ccc\internal\ccc\testdata\fixtures\claude\-home-user-code-example-api\9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl
copy:        source\-home-user-code-example-api\9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl
selection:   0-3
scratch:     Q:\.tools\.temp\ccc-selected-native-check-zdly32he

PASS: ccc builds with the flags upstream ships
PASS: ccc continue converts and installs the selection
PASS: the conversion reports the selection it performed — state=converted, spec='0-3', included=4, excluded=4
PASS: the disposition table accounts for every source record — 8 row(s) for the report's 8 record(s)
PASS: the disposition rows name the read's own order — positions 0..n-1
PASS: every planned-emit record was emitted with at least one target item — 4 planned-emit row(s)
PASS: every planned-omit record produced no target item — 4 planned-omit row(s)
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 8, "planned_emit": 4, "planned_omit": 4, "emitted": 4, "omitted": 4}
PASS: the selected session is installed under the target's own sessions tree — Q:\.tools\.temp\ccc-selected-native-check-zdly32he\codex-home\sessions\2026\05\04\rollout-2026-05-04T09-15-00-01a2504f-79ef-7a51-a0f9-9c109af1bcb5.jsonl
PASS: the installed file is one JSON object per line
PASS: the inherited reader reads the selected file back as what was written — ccc inspect codex:01a2504f-79ef-7a51-a0f9-9c109af1bcb5: {"messages": 3, "user_messages": 1, "assistant_messages": 2, "system_messages": 0, "tool_messages": 0, "system_records": 0, "sidechain_messages": 0, "compact_boundaries": 0, "tool_calls": 1, "tool_results": 1}; conversion carried: 1 user message(s), 1 tool call(s), 1 tool result(s), 0 boundary(ies)
PASS: the reported resume invocation names the installed data directory and the session — resume: CODEX_HOME='Q:\.tools\.temp\ccc-selected-native-check-zdly32he\codex-home' 'C:\Users\lhan\AppData\Local\mise\installs\codex\latest\bin\codex.EXE' resume 01a2504f-79ef-7a51-a0f9-9c109af1bcb5
PASS: the target harness's own loader opens the selected session — thread/resume -> 01a2504f-79ef-7a51-a0f9-9c109af1bcb5 [legacy] path=\\?\Q:\.tools\.temp\ccc-selected-native-check-zdly32he\codex-home\sessions\2026\05\04\rollout-2026-05-04T09-15-00-01a2504f-79ef-7a51-a0f9-9c109af1bcb5.jsonl

the target harness's own view of the selected session:
    thread 01a2504f-79ef-7a51-a0f9-9c109af1bcb5 [legacy] provider=custom
      turn rollout-2
        userMessage: Summarize the retry policy in internal/retry/policy.go.
        agentMessage: I will read the retry policy first.
PASS: the target's own view lists the selected turns — 2 item(s) in the reply's own turn list
PASS: the target's own view shows the selected history: 'Summarize the retry policy in internal/retry/policy.go.' — 212 characters of view
PASS: the target's own view shows the selected history: 'I will read the retry policy first.' — 212 characters of view
PASS: the target's own view omits the excluded marker: 'Four attempts with exponential backoff' — 212 characters of view
PASS: the committed fixture tree is unchanged — identical
PASS: the converted source copy is unchanged — sha256 2bd510821d4abf83…

19 check(s) passed, 0 failed, 0 skipped
```

The two tiers the clause names are separate lines above: the target's loader opened the selected session
(`thread/resume`, its own id and path), and its own view (`thread/read`) showed the selected prompt and
first answer while the excluded answer's marker did not appear. The committed fixture tree and the
converted copy were compared after the loader ran.

## 4. Pair gate and report behaviour end to end

`ccc continue claude:… --to codex --select 0-3 --dry-run --json` (the CLI case) produced a document whose
`conversion.selection` names the spec, the ordinal space and the classes, whose
`conversion.record_dispositions` holds one row per source record, and whose `verification.structure`
carries `state: verified` with `selection: {records, planned_emit, planned_omit, emitted, omitted}`. The
same command line without `--json` prints `selection:` / `selected:` and one `record <n>
<requirement>/<plan>/<disposition>` line per required record. On every other pair, and for a bad request
on the reference pair, the CLI exits usage before the configuration is read, naming the flags and the
pair.

## 5. What this record does not claim

- The native arm's run above is not a gate step; it needs Codex and a configured provider. The gate's
  offline half is §2 and §6.
- No real turn was run in the selected session: D3 asks the loader and its view, not a resumed turn
  (goal 0004 owns the repeat/resume scenario for the unflagged baseline).
- The selected view above lists the user and agent messages; this Codex version's `thread/read` does not
  list the tool call as an item. The call and its result are in the installed file and are counted by the
  inherited reader (`tool_calls: 1, tool_results: 1` above), and the conversion's own structural check
  compared them item by item; the view claim is limited to the history it showed.
- The other three target routes still refuse the flags by name (goals 0018–0021).
- The recorded native arm selects `0-3` of one small fixture, not a wide range of a real transcript. A
  wide Claude Code transcript normally holds system-flagged records; under D1's text rule any selected
  system record refuses the whole selection by name, so the intended use is a spec that excludes them
  (or a source that holds none). The tests exercise the refusal over the tooling fixture's sidechain and
  reasoning-only records and over crafted system/compaction records; no real-transcript wide run is
  claimed here.
- `structure.selection` is a read-back-gated check of the writer's own item attribution; the
  independent value-level proof is conversion-time (`verifyItemsBelongToSelection`), and both are
  required before the session is installed.

## 6. Gate

The local gate, run on the increment's final tree with the compiler above on `PATH` (the only difference
from a bare `python scripts/gate.py` on this host; the toolchain is disclosed in the header):

```
gate: Q:\wd\orca\workspaces\call-ccc\hogfish
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3635 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is not a clean checkout of the pin, and this run does not delete a directory it did not create: C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove C:\Users\lhan\AppData\Local\ccc-upstream\83195c8a6861b8c74a4b6cb87512817fed6f8584 (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 497 tests in 47.878s (rc=0)
  PASS     parity      …[this record's elision] files seen by git: 5800 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: …
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 18 row(s) verified | docs/evidence/0009d-citations.tsv: 12 row(s) verified
  PASS     secrets     no leaks found in 227 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

The run quoted is the local one on the review-fix tree; the final two review-fix commits
(`58bb43e7a6a8765b4d2efdd0e2553ae4a3c6e280` and `f813a9ef297f3a729c0346bac31dfe5615b3e0af`) are covered by
CI's `gate (ubuntu-latest)` / `gate (windows-latest)` on the same `scripts/gate.py` (both PASS), and this
record's own gate block is the only edit after the final one. The run on the first shipping commit
(`453d846a41d29b318da96360770712962f5984c0`) passed with the same verdict before the review fixes. `portability` is the gate's optional
network step: its cached upstream checkout is at `f5020ef6…`, not the pinned `83195c8a…`, and the step
refuses to delete a directory it did not create; an earlier attempt on this host also hit the platform's
path-length limit in a carried test-data directory. Neither is a repository failure — the gate reports a
disclosed partial verdict, and `docs/harness.md` documents that `portability` is optional. The three
required steps (`parity`, `citations`, `selftest`) passed, and the Go steps ran on this host rather than
reporting the C-compiler boundary.
