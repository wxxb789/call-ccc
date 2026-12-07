# Evidence — 0019 — Fan the selection seam out to Oh My Pi (OMP)

Branch `wxxb789/call-ccc-0019` at base `6371db2` (0018's squash merge). Contract:
[`docs/goals/archive/0019-omp-selection-seam.md`](../goals/archive/0019-omp-selection-seam.md); plan:
[`docs/plans/0019-omp-selection-seam.md`](../plans/0019-omp-selection-seam.md) (its "where the
implementation departed" section names the choices the accepted plan left open); citations:
[`0019-citations.tsv`](0019-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, OMP `19.4.8` (the route's pinned
format version is `18.18.7`; the host's installed harness answered `omp/19.4.8`), the carried AgentsView
pin `83195c8a6861b8c74a4b6cb87512817fed6f8584` (`v0.47.0-181-g83195c8a`). The Go steps ran with the
WinLibs UCRT GCC
`C:\Users\lhan\AppData\Local\Microsoft\WinGet\Packages\BrechtSanders.WinLibs.POSIX.UCRT_Microsoft.Winget.Source_8wekyb3d8bbwe\mingw64\bin\gcc.exe`
on `PATH` and `CGO_ENABLED=1`; the toolchain is outside the repository and is not part of the increment.
Output is quoted verbatim; where a run's line is quoted in part, the cut is marked
`…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/pi_selection.go`** — the family lowering is now one entry,
  `convertSelectedToFamilySession(selection, opts, family)`, which builds the family's identity, clock,
  tree and record walk from the route's own `piFamilyConversion`; `ConvertSelectedToPiSession` passes
  Pi's, `ConvertSelectedToOMPSession` passes OMP's. `writeClosedSelection` takes the route's display name,
  so an `ErrUnrepresentableSelection` on this path names `OMP`; the `ErrUnrepresentableLeaf` refusals name
  the record, its ordinal and its place and stay route-neutral, as they already were on Pi.
- **`ccc/internal/ccc/pi_target.go`** — `piFamilyConversion` gained `RouteName` (the selection refusals'
  own name for the route); `ConvertToPiSession` names `Pi`. The Pi path's bytes and sentences are unchanged.
  The `compaction_record_tool_evidence` detail now names the harness whose format it describes
  (`Pi's`/`OMP's`) rather than Pi's on both routes.
- **`ccc/internal/ccc/omp_target.go`** — `ompTargetAsPi` is the option translation both OMP paths use;
  `convertSelectedToOMPTarget` and `ConvertSelectedToOMPSession` are the route's selection entry, running
  the family walk with `ompFamilyConversion` (title slot, session model binding, the target home's
  provider and model answers) and reporting the disposition table.
- **`ccc/internal/ccc/omp_install.go`** — `VerifyOMPSessionStructure` derives the plan check
  (`structure.selection`) from the items the round-trip comparison verified, as the Codex and Pi read-backs
  do; an unflagged session has no dispositions and is untouched.
- **`ccc/internal/ccc/targets.go`** — the OMP route names the characterized Claude Code transcript as its
  `SelectionSource` and sets `ConvertSelected`; the pair gate and its refusal sentence are spelled from the
  route table, so the accepted pairs grow without a second list.
- **`ccc/internal/ccc/route_shared.go`** — the truncated-prefix rule keys on whether a source entry was
  written (`lastEntryID == nil`) rather than on whether a place to hang off exists (`priorEntry() == nil`):
  a family's own preamble is a place, not a source record written before the retained stream, so on OMP
  the old condition was dead and the relation was charged as invented while Pi charged nothing. The
  branch still answers the preamble (nil on Pi, the binding entry on OMP), so the binding stays on the
  loader's walk. The unflagged writer never sets `truncatedPrefix`, so its bytes and counts are untouched.
- **`ccc/internal/ccc/selection_gate.go`** — the refusal names goals 0020–0021 as the routes still to
  arrive, and spells the accepted pairs as one English list ("a, b and c").
- **`ccc/internal/ccc/continue.go`** — the `Selection` field's contract comment names the three routes.
- **`ccc/cmd/ccc/main.go`** — both help surfaces name the three pairs (Codex, Pi, OMP) and goals 0020–0021.
- **`scripts/native_check_common.py`** — `check_selection_report` is the route-independent report reader
  (selection classes, one disposition row per record, plan check); Pi's `_check_selection` and OMP's
  delegate to it.
- **`scripts/omp-native-check.py`** — `--selection`, `--marker`, `--excluded-marker`: the selected arm
  converts with `--select`, checks the report through the shared reader, proves every assistant record's
  provider is the target home's answer named by the file's `model_change` record (never the source's
  label, and never the message-pair fallback `session_binding` keeps for its other job), requires both
  provider claims to see at least one assistant record, requires `get_messages` to answer with messages
  before the marker/exclusion claims run (a failed, empty or null answer records its own failing check and
  runs neither claim), requires `get_state`'s message count to agree with the `get_messages` list, and
  takes the count from the loader rather than the role walk the unflagged arm uses. The excluded-marker
  source claim searches the copied source's decoded records, so a marker holding a quote or a line break
  is not missed by a JSON-escaping mismatch.
- **Tests** — `ccc/internal/ccc/omp_selection_test.go` (new), the pair-gate matrix and route-table case,
  the CLI selection matrices and report cases over three pairs, and the OMP native check's report, native
  and argument cases (`scripts/tests/test_omp_native_check.py`).
- **Documents** — this record, the citations manifest, the plan; `docs/runtime-invariants.md` (the 0019
  contract and scope), `docs/conventions.md` and `docs/harness.md` (the selected OMP arm), `docs/goals/`
  (0018 archived at `6371db25` with its links retargeted; 0019's prerequisite pointed at accepted
  0009d/0009f and its status set to the branch), `docs/decisions/OPEN-QUESTIONS.md` Q-0019-01/02.
  The fix round added `docs/decisions/OPEN-QUESTIONS.md` Q-0019-03 for the prefix rule and the plan's
  departure bullets for it and the native hardening.

## 2. Offline checks

The final tree's full Go suites, run in `ccc/` with the compiler above:

```
$ go test -tags fts5 -count=1 ./internal/ccc/ ./cmd/ccc/
ok  	go.kenn.io/agentsview/ccc/internal/ccc	36.022s
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	26.467s
```

The frozen 0009a oracle (`ccc/internal/ccc/oracle_test.go` and its `testdata/oracle/`) is unedited and ran
inside that suite; `oraclelock` below re-derives it.

D4's default-path evidence is the keep-all before/after receipts: the receipts were recorded on the tree
that predates the seam (`docs/evidence/0009b-probe/`) for every route and every probe document, and the
gate test re-derives them here. The OMP unflagged writer is the same family cell with a nil plan, so its
bytes are the receipts' own:

```
$ go test -tags fts5 -count=1 -v -run 'TestKeepAllConversionsMatchTheBeforeArmReceipts' ./internal/ccc/
=== RUN   TestKeepAllConversionsMatchTheBeforeArmReceipts
--- PASS: TestKeepAllConversionsMatchTheBeforeArmReceipts (0.10s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	1.050s
```

D4's own throw-away check converts every probe document through every route twice and compares the base
tree (`6371db2`, in a detached sibling worktree `../.wt/call-ccc/0019-base`) with this one: the in-tree
`TestZZProbe0009b` (environment-gated, not a gate step) printed each route's keep-all canonical digest,
carried counts, written byte count and every non-zero loss row. The two transcripts are byte-identical
apart from Go's timing lines — 90 `PROBE` lines each, and
`diff <(grep -v '^ok' "$TEMP/0019-d4-before.log") <(grep -v '^ok' "$TEMP/0019-d4-after.log")` prints
nothing:

```
PROBE-CANON omp/fixture-claude: sha256=3df5cd21f201dbb08c64cacc725243802f14accca1d510c31b299047252ea808 bytes=3633
PROBE-CARRIED omp/fixture-claude: {Messages:6 UserMessages:2 AssistantMessages:4 ToolCalls:1 ToolResults:1 CompactionBoundaries:1 Turns:0 Bytes:3633}
PROBE-LOSS omp/fixture-claude: [malformed_source_lines=1 message_model_attribution=4 pre_compaction_history=4 target_model_binding=1 title_slot_written=1 tool_name_vocabulary=1 tool_result_sources=1 unrecorded_token_usage=4 unresolved_source_parents=1]
PROBE-CANON omp/fixture-codex: sha256=ac70e2cc531166902dfdbfb443448219f09a1b9645b1bb778a19b85b70855096 bytes=3043
PROBE-CANON omp/fixture-pi: sha256=f89a34450704406b34275a7a37b3ad688cd7886114fbf9e0da6341bfa88d1525 bytes=2673
PROBE-CANON omp/synthetic-branching: sha256=45af6e8306ddf3e5ff1a4667736102c303e41da19bbb25e1642052da9f7bdc38 bytes=2269
PROBE-CANON omp/synthetic-linear: sha256=2f4a73b8e4dde7f603095b53817ee6ef59bd9b62afc22c86ce8ac8a4876b160c bytes=2744
PROBE-CANON omp/synthetic-projected: sha256=54da564a77891d7921c7defb7fcd32ad4fb00b505e6ba10ea87e7c835c4e83e5 bytes=2555
```

The unflagged writers, the carry reader and the loss accounting are therefore unchanged by this increment
as observed through every route's own output, beyond the receipts' own comparison.

The new cases and what each clause rests on:

```
$ go test -tags fts5 -count=1 -v -run '^TestOMPSelected' ./internal/ccc/
=== RUN   TestOMPSelectedConversionCarriesTheClosedRecordsIntoOMPSOwnShape
--- PASS: TestOMPSelectedConversionCarriesTheClosedRecordsIntoOMPSOwnShape (0.02s)
=== RUN   TestOMPSelectedConversionWritesOnlyTheClosureResults
--- PASS: TestOMPSelectedConversionWritesOnlyTheClosureResults (0.00s)
=== RUN   TestOMPSelectedConversionCarriesTheCounterpartOfASplitPair
--- PASS: TestOMPSelectedConversionCarriesTheCounterpartOfASplitPair (0.00s)
=== RUN   TestOMPSelectedConversionRefusesARecordWithNoPlanCheckedEvidence
--- PASS: TestOMPSelectedConversionRefusesARecordWithNoPlanCheckedEvidence (0.01s)
=== RUN   TestOMPSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome
--- PASS: TestOMPSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome (0.00s)
=== RUN   TestOMPSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor
--- PASS: TestOMPSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor (0.00s)
=== RUN   TestOMPSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree
--- PASS: TestOMPSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree (0.00s)
=== RUN   TestOMPSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk
--- PASS: TestOMPSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk (0.00s)
=== RUN   TestOMPSelectedConversionRefusesARecordTheTargetTreeCannotPlace
--- PASS: TestOMPSelectedConversionRefusesARecordTheTargetTreeCannotPlace (0.00s)
=== RUN   TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary
=== RUN   TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary/call-on-the-boundary
=== RUN   TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary/result-on-the-boundary
--- PASS: TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary (0.00s)
=== RUN   TestOMPSelectedConversionStatesTheTargetsOwnModelAndProviderOnEveryAssistantRecord
--- PASS: TestOMPSelectedConversionStatesTheTargetsOwnModelAndProviderOnEveryAssistantRecord (0.00s)
=== RUN   TestOMPSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree
--- PASS: TestOMPSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree (0.05s)
=== RUN   TestOMPSelectedConversionStartsTheRetainedStreamAtTheBinding
--- PASS: TestOMPSelectedConversionStartsTheRetainedStreamAtTheBinding (0.00s)
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.784s
```

- **D1** — `TestOMPSelectedConversionCarriesTheClosedRecordsIntoOMPSOwnShape` lowers `0-3` of the
  committed Claude Code fixture: four disposition rows are `emitted`, the rest `omitted`, the excluded
  text is absent, the carried prompt/answer/result are present, the file opens with the 256-byte title
  slot and carries the target's `home-proxy/home-model` binding on the walk, and the installed artifact
  verifies with `structure.selection` (`planned_emit == emitted`, `planned_omit == omitted`). The refusals
  are `TestOMPSelectedConversionRefusesARecordWithNoPlanCheckedEvidence` (a sidechain record names `OMP`
  and `sidechain_messages`; an all-empty selection names the empty-session refusal and the route) and
  `TestOMPSelectedConversionRefusesASplitUnitOnACompactionBoundary` (both directions).
- **D2** — `TestContinueReportsTheSelectionOnBothSurfaces` (`./cmd/ccc`) runs a selected dry run on all
  three pairs and reads the JSON document's selection block, eight disposition rows for eight records, the
  `structure.selection` plan check of the installed copy, and the human block.
  `TestOMPSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree` pins the verifier's red arm.
- **D3** — `TestOMPSelectedConversionCarriesTheCounterpartOfASplitPair` selects only the call's record and
  asserts the result record crosses as a necessity (`ordinal 1`, pulled in by `0`), both records are
  written, and the same selection under the strict arm answers `ErrStrictSelection` before anything is
  written.
- **D4** — the keep-all receipts above, the throw-away probe's identical before/after transcripts (§2), and
  the unchanged unflagged OMP native path.
- **D5** — `TestTheSelectionPairsRefuseABadSelectionRequestBeforeTheSourceIsOpened` (`./cmd/ccc`) crosses
  an empty specification, a malformed one and a strict flag without `--select` with all three selection
  pairs: usage exit code, no read and no file under the target home.
- **D6** — the four arms below, each with its own red arm inside the case.
- **OMP's projection clause** — `TestOMPSelectedConversionStatesTheTargetsOwnModelAndProviderOnEveryAssistantRecord`
  is the OMP-only half: a source answer's entry and the writer's synthesized carried-call entry both state
  `home-proxy`, the source's recorded model stays on the record that recorded it, the target home's model
  fills the record that recorded none, and the source's label is never a provider. Two control arms make
  the case discriminate: the same selection through the Pi family writes no provider at all, and an OMP
  conversion with no target answer writes none either.
- **The shared item check's spelling rule** — the Pi route's
  `TestCodexSelectedConversionCanonicalisesOneArgumentObject` and
  `TestPiSelectedConversionAcceptsANonObjectArgumentInput` remain in the same suite; the OMP route calls
  the same `verifyItemsBelongToSelection`, and the fixture's real argument object travels through it in
  every case above.

## 3. The seam's dispositions on this route

`TestOMPSelectedConversionDoesNotPublishAnOmittedProgressEventAsTheCallsOutcome` (**D6(a)(b)(c)**): the
selected record keeps a call whose archive-derived `ResultContent` holds a progress event, while the
record the read held that event on is omitted. With the carried plan the summary is not written (no
`toolResult` entry for the call), the call stays outstanding (`calls_undischarged` 1) and the omitted
event is counted (`unpaired_tool_results` 1). The second arm lowers the same **reduced** document through
the unflagged writer, which writes the summary as the call's completion, so the case fails without the
carried disposition. Every assistant record in the artifact still carries the target home's provider and
a non-empty model.

`TestOMPSelectedConversionCountsTheToolEvidenceACompactionBoundaryAccountsFor` (**D6(d)**): a delivered
compaction boundary record accounts for a call and the result it replaced; OMP's compaction entry has no
field for either. The selected conversion publishes the boundary, counts both under
`compaction_record_tool_evidence`, and the boundary's disposition row names the category. The reduced
document through the unflagged writer counts nothing. The shape is synthetic for the same reason 0018
records: no carried reader emits a `CompactionBoundary`-shaped conversation message today, so the proof
exercises the writer against the route's contract input rather than a harness document (Q-0018-01's
disposition applies to this route unchanged).

`TestOMPSelectedConversionKeepsAnOmittedRecordsPlaceInTheTree` (**D6(e)**): a delivered record whose
source parent is omitted hangs off the place the unflagged writer gives that record (the assistant's call
entry), not off the entry before it on the reduced stream (the tool-result entry); the
`unresolved_source_parents` count stays 0, and the loader's walk from the file's last entry still reaches
OMP's model binding.

`TestOMPSelectedConversionStartsTheRetainedStreamAtTheBinding` pins the prefix cut the review round found:
a selection that omits the read's first record — here a record whose source parent is itself, the cycle a
source may record — starts the retained stream at the place the writer resolved (OMP's `model_change`
entry) without charging the relation as invented (`unresolved_source_parents` 0, the Pi route's own answer
for the same document asserted beside it), and the binding stays on the loader's walk. The shared rule now
keys on whether a source entry was written (`lastEntryID == nil`), not on whether a place to hang off
exists: a family's preamble is a place, not a source record, and the old test made the branch dead on OMP
while Pi took it.

`TestOMPSelectedConversionTakesTheLeafFromTheSeamNotTheLineWalk` (**D6(f)**): the selection ends on a
record the unflagged line walk leaves off the source's line while the read's branch verdict establishes it
on that line; the selected conversion succeeds from the seam's answer and the case asserts the unflagged
rule over the same read would have refused (`ErrUnrepresentableLeaf`). The second arm hands the leaf rule
a binding whose answer is established-off-line and requires the refusal.

`TestOMPSelectedConversionRefusesARecordTheTargetTreeCannotPlace` pins the target-side reachability
walk: a linear-shaped read whose ancestry puts a delivered entry off the walk from the last written entry
refuses `ErrUnrepresentableLeaf` instead of reporting the record `emitted`.

## 4. Native acceptance (the OMP loader's own answer)

`python scripts/omp-native-check.py --selection 0-3 --target-home "$TEMP/ccc-omp-0019-target-home"` builds
`ccc`, converts a **copy** of the committed Claude Code fixture with `--select 0-3` into a caller-named
OMP home outside the repository, and drives that home's own loader against a throw-away copy of the
installed session. Its selected branch reads the markers from `get_messages`; the file-role walk the
unflagged arm compares against is not recorded at all in this arm. It also asserts every assistant
record's provider against the provider the file's own `model_change` binding names, and that the source's
label never appears there; and it requires `get_messages` to answer with messages before those marker
claims run. The run, verbatim in part:

```
omp:         C:\Users\lhan\AppData\Local\mise\installs\oh-my-pi\latest\omp.EXE (omp/19.4.8)
PASS: the conversion reports the selection it performed — state=converted, spec='0-3'
PASS: the selection names the records it carried and the ones it left behind — included=4, excluded=4, necessities=0
PASS: the disposition table accounts for every record the read surfaced — 8 row(s) for the report's 8 record(s)
PASS: the disposition rows name the read's own order — positions 0,1,2,3,4,5,6,7
PASS: every planned-emit record was emitted with at least one target item — 4 planned-emit row(s)
PASS: every planned-omit record produced no target item — 4 planned-omit row(s)
PASS: the offline read-back verified the selected artifact against its plan — state=verified, plan={"records": 8, "planned_emit": 4, "planned_omit": 4, "emitted": 4, "omitted": 4}
PASS: the excluded marker is in the source the selection leaves behind: 'Four attempts with exponential backoff' — 1 occurrence(s) in the copied source's decoded records
PASS: the caller's home names a model role its loader can start from — the harness's own get_state answer resolved probe/probe-model
PASS: the installed session is filed under this run's own OMP spelling of the workspace — sessions\-tmp-ccc-omp-native-check-suhwwufh-workspace\2026-05-04T09-15-00Z_01a251f1-73c8-79b8-a4a6-f049483c3b8c.jsonl; this run's OMP spelling of Q:\.tools\.temp\ccc-omp-native-check-suhwwufh\workspace is -tmp-ccc-omp-native-check-suhwwufh-workspace
PASS: the installed file is an OMP session — entries {'message': 4, 'model_change': 1, 'role:assistant': 2, 'role:toolResult': 1, 'role:user': 1, 'session': 1, 'title': 1}
PASS: the installed file opens with a 256-byte title slot record — first line 256 byte(s) including its line feed, type title
PASS: every assistant record carries a non-empty model and provider — 2 assistant message(s), 0 without the pair
PASS: every assistant record's provider is the target home's own answer — 2 assistant record(s), provider(s) ['probe']; the session binding's model_change names probe
PASS: no assistant record carries the source's harness label as its provider — provider(s) ['probe'], the source's own label is 'claude'
PASS: the load check verified the installed session natively — the harness's own loader read the session and answered about it (sessionId "01a251f1-73c8-79b8-a4a6-f049483c3b8c", messageCount 4); the same question with an unknown session id was answered "not found". …[this record's elision]
PASS: the harness's own loader answers about the installed session — sessionId '01a251f1-73c8-79b8-a4a6-f049483c3b8c', messageCount 4 (get_messages answered 4), sessionFile 'the copy this check installed'
PASS: the loader's own view holds the selected history (get_messages answered) — 4 message(s) in the harness's own list
PASS: the loader's own view holds the selected history: 'Summarize the retry policy in internal/retry/policy.go.' — 1 of 21 string(s)
PASS: the loader's own view holds the selected history: 'I will read the retry policy first.' — 1 of 21 string(s)
PASS: the loader's own view holds the selected history: 'const MaxAttempts = 4' — 1 of 21 string(s)
PASS: the loader's own view omits the excluded history: 'Four attempts with exponential backoff' — 0 of 21 string(s)
PASS: the load ran against a copy and left the installed file alone
RESULT: PASS — 36 check(s), none failed
```

The caller-named home and its model role are this run's own fixture, outside the repository: the host's
own OMP home could not be seeded by the script, because its `models.yml` spells its model entries in YAML's
flow form, which the seeder refuses rather than copy unread — the script's documented policy, recorded
here as the host's condition rather than hidden. A first run against the host home (no model role, no
binding) failed the load and the pair checks exactly as that policy predicts (`SessionModelRestoreError:
Could not restore model unde…`, 8 checks failed); the recorded run is the one with the model role the
harness named for itself. The selected arm's own suite
(`python -m unittest scripts.tests.test_omp_native_check scripts.tests.test_pi_native_check`) ran 113
cases with no failure, the gate's `selftest` step re-runs them.

## 5. Mutations that turn these arms red

Each was applied alone to the final tree, run, then reverted.

| mutation | case | verbatim failure |
| --- | --- | --- |
| the OMP selected entry passes Pi's family conversion (the collapse the goal forbids) | `TestOMPSelectedConversionStatesTheTargetsOwnModelAndProviderOnEveryAssistantRecord` | `an assistant record carries no model/provider pair (model "claude-sonnet-4-5", provider ""): OMP's request builder fails to build the next turn from one record without it:` … `FAIL` |
| the OMP read-back no longer derives the plan check (`applySelectionPlanCheck` removed) | `TestOMPSelectedPlanCheckTurnsRedWhenThePlanAndTheFileDisagree` | `the matching artifact = {State:verified … Selection:<nil>}, want it verified with every planned row matched` — `FAIL` |
| the same mutation, observed through the CLI | `TestContinueReportsTheSelectionOnBothSurfaces/omp` | `structure = {State:verified Selection:<nil>}, want a verified artifact with its plan check` — `FAIL` |
| the shared truncated-prefix rule keys on a place existing (`priorEntry() == nil`) rather than on a source entry having been written | `TestOMPSelectedConversionStartsTheRetainedStreamAtTheBinding` | `unresolved_source_parents = 1, want the truncated prefix to start at the resolved place rather than charge an invented relation` — `FAIL` |

## 6. Local gate

The final tree's gate, run from the repository root with a fresh portability cache
(`CCC_UPSTREAM_CACHE="$TEMP/ccc-upstream-0019-cache"`), exited `0`:

```
gate: Q:\wd\orca\workspaces\call-ccc\call-ccc-0019
gate: go=C:\Program Files\Go\bin\go.EXE module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3641 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — no pinned checkout is available: git checkout --detach 83195c8a6861b8c74a4b6cb87512817fed6f8584 failed (rc=128): fatal: cannot create directory at 'internal/parser/testdata/data-version-corpus/cowork/org/ws/local_50000000-0000-4000-8000-000000000001/.claude/projects/-sessions-demo/c0000000-0000-4000-8000-000000000001': Filename too long — not checked: fetch 83195c8a6861b8c74a4b6cb87512817fed6f8584 into Q:\.tools\.temp\ccc-upstream-0019-cache\83195c8a6861b8c74a4b6cb87512817fed6f8584 by hand, or pass --upstream DIR with a clean checkout of it
  PASS     selftest    Ran 542 tests in 103.565s (rc=0)
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5819 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 (its symlink layer stores a link's target with backslashes, so the pin's target was folded to compare; git's own working-tree comparison of those links is the same spelling, and their index entries are still the pin's) | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified | docs/evidence/0009c-citations.tsv: 18 row(s) verified | docs/evidence/0009d-citations.tsv: 12 row(s) verified | docs/evidence/0009f-citations.tsv: 3 row(s) verified | docs/evidence/0018-citations.tsv: 13 row(s) verified | docs/evidence/0019-citations.tsv: 16 row(s) verified
  PASS     secrets     no leaks found in 248 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

Every required step (`parity`, `oraclelock`, `citations`, `selftest`) is `PASS`. The optional
`portability` step could not be checked on this host: git cannot check out the pinned upstream's own
`internal/parser/testdata/data-version-corpus/...` path on Windows (the platform's path length), so the
step reports `INCOMPLETE` with that reason and the verdict discloses it rather than claiming a full pass.
This §6 block and a comment-only trim of the new tests and wrappers (a Codex review finding) are the only
edits after that gate run; neither changes behavior. The evidence-reading and transcript-claim selftest
cases were re-run against the block and pass, and CI runs the full gate on the final tree.
