# Evidence — 0009b (source binding and route isolation)

Increment branch `feat/0009b-source-binding`, worktree
`~/claw/tasks/2026-12-02/call-ccc-0009b/wt/call-ccc`, branched from `origin/main` at `20ff43f`. Contract:
[`docs/goals/0009b-source-binding.md`](../goals/0009b-source-binding.md); plan:
[`docs/plans/0009b-source-binding.md`](../plans/0009b-source-binding.md); citations:
[`0009b-citations.tsv`](0009b-citations.tsv). Host `linux x64`, Go `1.27.4` (the gate's own line names it),
the carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584` (`v0.47.0-181-g83195c8a`). Nothing
here is committed — the index is untouched by instruction and the operator does the mechanical git work.
Output is quoted verbatim; where a run's line is quoted in part, the cut is marked
`…[this record's elision]`.

## 1. What the increment changed, and where

- **`ccc/internal/ccc/binding.go` (new, 400 lines; round 2 refreshed its counts)** — the bound source
  representation: `SourceBinding` with one line answer per record (`holds`, `inactive`, `assumed`, the
  walk's `unresolved` count), one entry per recorded call occurrence (recorded id, lifecycle finality) and
  one per result occurrence (recorded id, pairing *established with a call occurrence* or *unknown*,
  whether its status states an outcome). `bindSource` is the one materialisation pass; it absorbs the line
  walk that used to live in `route_shared.go` (`bindLine`, `sourceLineParent`, `sourceToolResultBefore`)
  and the predicate OpenCode had duplicated (`resultStatesAnOutcome`).
- **Both read paths materialise it** — `reader.go`'s `conversationFromParse` and `archive.go`'s
  `conversationFromArchive` set `Conversation.binding` (unexported), and `Conversation.sourceBinding()`
  answers the carried binding, or materialises one for a document a caller constructed. Each also carries
  a call event's recorded attachment into the document (`ToolResult.attachedCall`), so the binding can pair
  an id-less event with the call the read recorded it on (round 2's finding 1).
- **`ccc/internal/ccc/selection_gate.go` (new, 113 lines; round 2 refreshed its count)** — the flags'
  surface and the pass: `selectionRequested`, `checkSelectionRequest` (a request that names nothing is
  refused), `checkSelectionRequestFor`/`CheckSelectionRequest` (the pair gate, exported so the CLI can ask
  it before it loads a configuration), `selectionPairRefusal` (through `targetRoute.SelectionSource`, set on
  the Codex route to `parser.AgentClaude`), `keepAllDocument`, `keepAllWarning`,
  `ErrSelectionUnsupportedPair`, `ErrBadSelection`, `IsSelectionRefusal`.
- **The routes consume the binding** — Codex (`codex_target.go`) and OpenCode (`opencode_target.go`) take
  their line answers from `conv.sourceBinding().lineAnswers()`; `selectedLeafRefusal` now takes the
  conversation and reads the carried line (`route_shared.go`), which Claude, Pi and OMP (the shared
  Pi-family writer `pi_target.go`, which `ConvertToOMPSession` delegates to) call. Oh My Pi's own
  `omp_target.go` carried no reconstruction of its own and needed no edit.
- **`ccc/internal/ccc/continue.go`** — `SourceReads` (the reader seam the zero-reader-call assertion is
  observable at), the four selection options, the gate at the top of `Continue`
  (`checkSelectionRequestFor`), and the keep-all pass plus its warning in `continueWith`.
- **`ccc/cmd/ccc/main.go`** — `--select`/`--strict-selection` (presence-tracked through `flags.Visit`),
  the usage lines, `newContinueReader`, the refusal → usage exit code mapping, and the core's request/pair
  validation before the configuration is loaded (round 2's finding 6).
- **Tests** — `ccc/internal/ccc/binding_test.go` (new, 848 lines) and
  `ccc/cmd/ccc/selection_route_test.go` (new, 203 lines); round 2 refreshed both counts and added the
  config-ordering and help cases to the CLI file.

## 2. D1 — the keep-all pass is byte-identical on every route (the before/after probe)

The probe is the throw-away `ccc/internal/ccc/zz_0009b_probe_test.go` 0009's own D4 convention names: it
converts six documents through all five routes, each conversion with a pinned session id, printing per
route × document the sha256 of the written bytes **normalized** over the identities a conversion mints for
itself (session ids, record uuids, Claude message ids, Pi entry ids, OpenCode ids), every item line, the
carried counts and the non-zero loss rows. The six documents are two hand-built shapes (a linear
conversation with an id-bearing call/result and an archive-derived summary; a branching one with an
abandoned branch and a compaction boundary), one Pi-shaped document (a projected tool-result chain and an
ID-less call/result), and the three committed fixtures read through the inherited reader. Its sha256:

```console
$ sha256sum ccc/internal/ccc/zz_0009b_probe_test.go
c5e80f358a4ef552f1f410b9c91b6caf4f05baddb42c3d415ef489013793fadf  ccc/internal/ccc/zz_0009b_probe_test.go
```

The run on this tree, and the run on `origin/main` (a detached worktree, the same probe file copied in —
its sha256 equal):

```console
$ cd ccc && go test -count=1 -tags fts5 -run TestZZProbe0009b -v ./internal/ccc/ > /tmp/0009b-probe-after.txt 2>&1
$ echo $?
0
$ grep -c '^PROBE-BYTES' /tmp/0009b-probe-after.txt
30
$ git worktree add --detach /tmp/ccc-0009b-before 20ff43f
Preparing worktree (detached HEAD 20ff43f)
HEAD is now at 20ff43f feat(0009a): freeze the Codex container fact in Go (freeze-only re-cut) (#24)
$ cd /tmp/ccc-0009b-before/ccc && go test -count=1 -tags fts5 -run TestZZProbe0009b -v ./internal/ccc/ > /tmp/0009b-probe-before.txt 2>&1
$ echo $?
0
```

Each tree was probed **twice**, so the normalization is shown stable rather than assumed, and the two
trees' outputs were diffed:

```console
$ diff <(grep -E '^PROBE-(BYTES|ITEM|CARRIED|LOSS)' 0009b-probe-before.txt) <(grep -E '^PROBE-(BYTES|ITEM|CARRIED|LOSS)' 0009b-probe-before2.txt)
$ diff <(grep -E '^PROBE-(BYTES|ITEM|CARRIED|LOSS)' 0009b-probe-after.txt) <(grep -E '^PROBE-(BYTES|ITEM|CARRIED|LOSS)' 0009b-probe-after2.txt)
$ diff <(grep -E '^PROBE-(BYTES|ITEM)' 0009b-probe-before.txt) <(grep -E '^PROBE-(BYTES|ITEM)' 0009b-probe-after.txt)
$ diff <(grep -E '^PROBE-(CARRIED|LOSS)' 0009b-probe-before.txt) <(grep -E '^PROBE-(CARRIED|LOSS)' 0009b-probe-after.txt)
```

(the four commands printed nothing; each exited 0). So the two runs' 120 `PROBE-` lines — 30 conversions
(six documents × five routes), each with its normalized byte digest, its item line, its carried counts and
its non-zero loss rows — are identical: every route × document pair writes the same normalized bytes, the
same items, the same carried counts and the same non-zero report rows on `origin/main` and on this tree.
Four of the lines, verbatim from the two runs (the first three quoted from the before file, the fourth
from the after file; each stands byte for byte in both runs' outputs):

```console
PROBE-BYTES claude/fixture-claude: sha256=e1f8e4588090571a13ffb330d30995dadfc8da5a8beb9d65738cc329a51f7467 bytes=3978
PROBE-CARRIED claude/fixture-claude: {Messages:5 UserMessages:2 AssistantMessages:3 ToolCalls:1 ToolResults:1 CompactionBoundaries:1 Turns:0 Bytes:3978}
PROBE-LOSS claude/fixture-claude: [malformed_source_lines=1 message_model_attribution=2 pre_compaction_history=3 tool_name_vocabulary=1 tool_result_sources=1 unresolved_source_parents=1]
PROBE-ITEM pi/synthetic-projected: [tool_call call=toolu_b tool=Bash input={"command":"ls"} text=""] [assistant_message call= tool= input= text="call"] [tool_result call=toolu_b tool= input= text="out"] [assistant_message call= tool= input= text="after the result"] [tool_call call=ccc2_0 tool=Grep input={} text=""] [assistant_message call= tool= input= text="id-less call"] [tool_result call=ccc2_0 tool= input= text="id-less output"]
```

(the same four lines stand, byte for byte, in the before run and the after run; the first three are the
before run's, the fourth the after run's, quoted from each file).

**Added, run, removed, tree restored.** The probe was removed again, and the restoration is measured:

```console
$ rm ccc/internal/ccc/zz_0009b_probe_test.go
$ diff /tmp/0009b-status-with-probe.txt /tmp/0009b-status-without-probe.txt
16d15
< ?? ccc/internal/ccc/zz_0009b_probe_test.go
$ cat /tmp/0009b-diff-with-probe.sha /tmp/0009b-diff-without-probe.sha
dedfc318455f31efca4e0df225c2d9ec5dd0fda9bb77dce80f05b8819502f8c0  -
dedfc318455f31efca4e0df225c2d9ec5dd0fda9bb77dce80f05b8819502f8c0  -
```

The first diff shows the probe's own untracked line leaving the status and nothing else moving; the two
identical digests are sha256 of the tracked `git diff` output with the probe present and after its
removal, so no tracked file was touched by adding or removing the probe. (The before worktree was removed
with `git worktree remove --force /tmp/ccc-0009b-before` afterwards.)

**Retained for re-derivation (review round 1's finding 7).** The probe source and one complete pair of
runs are committed beside this record: `docs/evidence/0009b-probe/zz_0009b_probe_test.go.txt` is the
probe file exactly as it ran (sha256 `c5e80f35…`, the hash above), and `before-origin-main.txt` /
`after-fixed-tree.txt` are round 2's fresh runs — a detached `origin/main` worktree at `20ff43f` and this
tree under round 2's fixes — which are **byte-identical as files** (each sha256 `fb883c1d…`, 124 lines,
120 `PROBE-` lines each). The `PROBE-` lines are what §2 compares, and they are identical across all four
runs recorded here (round 2's two arms and the Dec-2 pair; the only bytes that move between runs are the
go test timing lines). Re-derivation is a copy of the `.txt` back to `ccc/internal/ccc/zz_0009b_probe_test.go`
and the two commands above: a reviewer's own run can be diffed against the retained receipts, so the
comparison no longer rests on four quoted lines.

## 3. D2 — what the binding carries, and the pins

| decision | what it pins | test | mutation (broken → red) |
| --- | --- | --- | --- |
| occurrence identity, total | every recorded call/result occurrence has an entry keyed by its place, with the id the source recorded (empty where none) | `TestBindingCarriesEveryOccurrenceWithTheIdentityTheSourceRecorded` | — (totality is read directly) |
| ownership link | a result event's recorded attachment first; the result's ancestry second; the exact id's only occurrence third where it stands at or before the result; a repeated id, a later-only id and a non-exact spelling → unknown, with each stored id the recorded spelling verbatim | `TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames` | the pre-fix pairing (trimmed ids, nearest-earlier fallback) → `result {message:10 result:0} pairs with {message:9 call:0}, want no owner: the result's exact recorded id is not the call's exact recorded id`; `result {message:4 result:0} pairs with {message:2 call:0}, want no owner: three calls carry the result's id, so file order establishes none of them`; `the call's entry carries id "toolu_spaced" (present true), want the recorded spelling verbatim` |
| recorded attachment | a result event the read recorded on a call keeps that attachment through both adapters, so the binding pairs an id-less event with that call occurrence and the call's outcome is established | `TestTheReadPathsKeepACallEventsRecordedAttachment` | the pre-fix adapters dropping the link → `the call's own id-less event pairs with {message:0 call:0} (established false), want {message:0 call:0}` + `the call's finality = {id: finality:unknown-undischarged} (present true), want "completed" from the outcome the read attached` (each arm once) |
| the read's unknown | an id-less result has no owner, and the call it could be inferred onto stays `unknown-undischarged` | `TestBindingCarriesAnIdlessResultAsUnknownNeverGuessed` | pairing an id-less result with the sole recorded call → `the id-less result's pairing = "established", want "unknown"` |
| lifecycle | completed/failed/in-progress/interrupted/unknown-undischarged per call, last recorded outcome wins, a lone archive summary states no outcome (`unknown-undischarged`) while a progress event beside the summary decides in-progress, an error word with no later outcome deciding `failed`, a third-meaning word (Poolside's `denied`) carried as not-established rather than completion, no status word at all reading as completion; each recorded result's own outcome-vs-progress answer | `TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes` | the pre-fix summary branch (summary-only read as `completed`) → `call toolu_f finality = "completed", want "unknown-undischarged"`; an error word mapped to `completed` → `call toolu_h finality = "completed", want "failed"`; a word outside the families mapped to `completed` (the pre-fix default) → `call toolu_i finality = "completed", want "unknown-undischarged"` |
| active line | the walk from the read's last record, the inactive flag a record with an identity earns, the identity-less record never inactive, the Pi-family projection step counted, and -- where a relation the read did not record stands on the walk's path -- the per-record answer that the membership is the walk's fallback (record 0 and record 1 assumed, the leaf record 2 not) | `TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut` | the fallback never carried per record (both `sourceLineParent` fallback answers spelled false, the aggregate count kept) → `fallback record 0 assumed = false, want true` + `fallback record 1 assumed = false, want true` |
| materialisation point | both read paths (source and archive) carry the binding | `TestAReadCarriesTheMaterialisedBinding` | — |
| consumption | a carried binding is the writers' answer; a fresh walk over the same messages answers the opposite | `TestTheCarriedBindingIsWhatTheWritersConsumeNotAFreshWalk` | Codex re-walks → `inactive_branch_records = 0, want 1`; OpenCode re-walks → `the OpenCode document holds a record the carried line leaves off it` + `OpenCode inactive_branch_records = 0, want 1`; Claude/Pi/OMP leaf checks re-walk → `claude: error = <nil>, want ErrUnrepresentableLeaf from the carried line` (Pi and OMP the same) |

The mutation probes were run in a `/tmp` copy of this worktree made with `cp -al`. That copy's files are
**hard links**, and `open(…, "w")` writes through a link: the mutations therefore also reached this
worktree's five touched files, and their reversals were the exact inverse replacements. The restoration is
established **behaviourally**, not by a pre-recorded hash (none was taken): `grep -r MUTATION` finds
nothing, the full narrowed Go suites pass on the reverted tree, and a re-run of the D1 probe prints output
byte-identical to the pre-cycle run (`diff <(grep -E '^PROBE-' 0009b-probe-after.txt) <(grep -E '^PROBE-'
0009b-probe-after-restore.txt)` — silent). The five files' final content was read against their intended
diff hunks as well. This is disclosed in the plan's departure section too.

## 4. D3 — the flags' pair gate, before the source is opened

`Continue` runs the request check and then `selectionPairRefusal` (through `checkSelectionRequestFor`)
before `continueWith`, i.e. before any reader, target home or installation. Row D3a's core case drives three pairs (a non-reference source
with the reference target, the reference source with another target, and that pair with the strict arm)
and two nameless requests (a specification that names nothing, the strict flag alone) through `Continue`
with a reader that counts calls (`countingSourceReads`), asserting the refusal and
**zero reader calls**; row D3b drives the same refusals through the CLI with `newContinueReader` replaced
by the counting reader, asserting the core's sentence, `exitUsage`, no report on stdout, zero calls and no
file under the target home. Rows D3c/D3d are the other arm — the reference pair accepts the request, the
run reads exactly once, converts, and the report carries the keep-all sentence naming the specification.
The gate's own mutation (`selectionPairRefusal` returning `nil`) turns the refusal arms red at both
surfaces — `error = the source must not be opened for a refused pair, want a selection is accepted on one
pair only: …` in the core case and, at the CLI, `exit 1, want 2 (stdout "", stderr "ccc: the source must
not be opened for a refused pair\n")` — while the acceptance arm stays green, so the case cannot pass by
refusing the flag everywhere. Round 2's finding 6 is pinned beside them:
`TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad` writes a malformed `config.toml` into the data
directory and requires a refused pair to still answer the named refusal with `exitUsage` (the pre-fix run
printed `exit 1 … ccc: reading the AgentsView configuration: loading config file: parsing config: toml:
line 1: expected '.' or '=', but got 'i' instead`), so a configuration that cannot be loaded cannot mask
the refusal; and the limitation's help surface is pinned by `TestContinueHelpStatesThatASelectionIsNotApplied`
(`--select`/`--strict-selection`, `not applied`, `keep-all pass`, `excludes nothing`).

## 5. D4 — route isolation, from the file list

```
$ git diff --numstat origin/main
26	0	AGENTS.md
65	15	ccc/cmd/ccc/main.go
203	0	ccc/cmd/ccc/selection_route_test.go
6	2	ccc/internal/ccc/archive.go
400	0	ccc/internal/ccc/binding.go
848	0	ccc/internal/ccc/binding_test.go
1	1	ccc/internal/ccc/claude_target.go
1	1	ccc/internal/ccc/codex_target.go
58	7	ccc/internal/ccc/continue.go
12	0	ccc/internal/ccc/conversation.go
4	24	ccc/internal/ccc/opencode_target.go
1	1	ccc/internal/ccc/pi_target.go
9	3	ccc/internal/ccc/reader.go
10	123	ccc/internal/ccc/route_shared.go
113	0	ccc/internal/ccc/selection_gate.go
16	9	ccc/internal/ccc/targets.go
27	0	docs/decisions/OPEN-QUESTIONS.md
1	1	docs/evidence/0009a-native-oracle-v3.md
54	0	docs/evidence/0009b-citations.tsv
589	0	docs/evidence/0009b-source-binding.md
1	1	docs/goals/0009b-source-binding.md
2	2	docs/goals/README.md
6	13	docs/goals/{ => archive}/0009a-native-oracle.md
1	1	docs/plans/0009a-native-oracle-v3.md
1	1	docs/plans/0009a-native-oracle.md
38	1	docs/plans/0009b-source-binding.md
```

plus the files this increment adds — `ccc/internal/ccc/binding.go`, `ccc/internal/ccc/selection_gate.go`,
`ccc/internal/ccc/binding_test.go`, `ccc/cmd/ccc/selection_route_test.go` and this record,
`docs/evidence/0009b-source-binding.md` — which the list holds as additions (round 2's fix-stage
measurement, on the tree the gate judges; this record's row and every count above are its post-refresh
numbers, re-measured after round 2's refresh and after §10 was written), and
`docs/goals/archive/0009a-native-oracle.md`, the archived 0009a goal (the old path's
deletion and the new path's addition are one `mv`). The three retained probe files
(`docs/evidence/0009b-probe/`) are untracked additions in this worktree, so `git diff` — which answers
for tracked paths — does not list them; §10's transcript counts them (`files seen by git: 5786`). The
increment's
changed paths therefore include `targets.go`, `route_shared.go`, `cmd/ccc/main.go` and the three
non-reference format families' writers — Claude (`claude_target.go`), the Pi family's shared writer
(`pi_target.go`, which Oh My Pi delegates to), OpenCode (`opencode_target.go`) — which is what D4 asks the
file list to show. **Recorded policy for goal 0009:** `targets.go`, `route_shared.go`,
`cmd/ccc/main.go` and those three route writers leave every later goal-0009 diff; 0009c's
selection/closure and 0009d's Codex lowering are `selection.go`/`selection_test.go` and the Codex
writer, and a later increment that needs one of the frozen files is an abstraction-boundary failure to
report — the same live-policy form 0009a's oracle freeze has (the gate does not yet enforce it; its
mechanical enforcement is one of goal 0009f's subjects; the rule is stated in `AGENTS.md`). The
decomposition's A2-4 row sketches `cmd/ccc/main.go` among its files; the flag exposure that row asks for
is what this increment wires (parsing, the pair gate's exit code, the keep-all disclosure), so a later
increment's CLI surface is expected to need none of it — a report surface that does is the departure the
policy says to report.

## 6. The gate

```console
gate: /home/azureuser/repos/call-ccc
gate: go=/home/azureuser/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3629 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 11.394s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5783 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 12 row(s) verified
  PASS     secrets     no leaks found in 259 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Exit code 0. This transcript is the apply stage's full gate run on the code that stage finished; review
round 1 (§9) then changed `binding.go` and `binding_test.go` (the lifecycle mapping and its pins), the
two plan files' Contract links, row D2d of the citations file and this record's §1/§3/§5 — and §9 quotes
the fix stage's gate re-run on the resulting tree, so the transcript below is the apply stage's, while
the current tree's verdict is §9's. The suite's record-reading cases (`test_gate_transcript_claims`,
`test_evidence_claims`), run inside the `selftest` step of both runs, read this record as it stood at
each run.

## 7. Bookkeeping and documents this increment carried

- `docs/goals/0009a-native-oracle.md` → `docs/goals/archive/0009a-native-oracle.md` (plain `mv`; the index
  is untouched), with its relative links retargeted for the deeper directory
  (`../0009-selective-context.md`, `../../plans/…`, the 0003 prerequisite beside it) and its status line
  now `Accepted: merged onto \`main\` as \`20ff43f\`; archived` — the shape goal 0008's archived file has.
- `docs/goals/README.md`: the 0009a row reads the same acceptance and points at `archive/…`; the 0009b
  row reads `Implemented on \`feat/0009b-source-binding\`; awaiting operator acceptance`, the status the
  index's own rule gives a goal whose implementation is on a branch.
- `docs/evidence/0009a-native-oracle-v3.md`'s contract link now points at
  `../goals/archive/0009a-native-oracle.md`; `docs/goals/0009b-source-binding.md`'s prerequisite link at
  `archive/0009a-native-oracle.md`.
- `AGENTS.md` gains two binding bullets: the read materialising its cross-record facts into the carried
  binding (with the keep-all pass and the writer-consumption law) and the selection flags' pair gate with
  the post-0009b file list.
- `docs/decisions/OPEN-QUESTIONS.md` gains `Q-0009b-01` (what a requested selection does on the reference
  pair before the selector exists: the keep-all default and its reversal).
- `docs/plans/0009b-source-binding.md`'s "Where the implementation departed" section records the four
  departures: the keep-all default, the consumption scope (line/leaf now; pairing/finality with the
  reference writer's lowering), the "three non-reference targets" reading, and the hard-link mutation
  disclosure.

## 8. What is disclosed, and what was not verified here

- **The keep-all default is disclosed, not silent.** A specification on the reference pair is carried
  through the pass and the report warns — human and `--json` — naming the specification and stating that
  nothing was excluded. `Q-0009b-01` records the alternative and the reversal.
- **The two flags' help texts state the flags' contract semantics** (`--select` names ordinal regions to
  carry; `--strict-selection` refuses a selection that separates a recorded call from its recorded
  result) and deliberately not this build's pass, in the same spirit as the pair gate's wording: the run's
  warning, naming the specification, is where the current behaviour is stated — so a later increment whose
  pass really selects states its own behaviour in the warning and needs no edit to the help text.
- **The gate's `gofmt` step lists `git ls-files '*.go'`**, so its `3629 file(s)` are the tracked files:
  the four Go files this increment adds are tracked in the apply stage's worktree, where the refreshed §6
  transcript was taken, so the gate's own step covers them.
- **Pairing and lifecycle consumption on the non-reference routes is out of this increment's scope**; they
  carry no reduced stream during goal 0009 (the flags are refused there), and 0018–0021 own that fan-out.
- **Not measured on this host:** the `windows-latest` leg (CI's). The new Go cases are host-independent by
  construction — they name a target binary no host has (`ccc-no-such-target-harness`), build their target
  home under `t.TempDir()`, and assert their paths through the rules the CLI resolves them by — and the
  `selftest` step's own no-`PATH` and Windows-simulation cases pass; the platform claim is the CI legs',
  not this record's.
- **No native harness run is claimed**: this increment's subject is the offline half (binding extraction,
  the pass, the gate), and its evidence is the probe, the Go suites and the gate — no target harness is
  needed to make any claim here, and none was run.

## 9. Review round 1 (increment review `20ff43f..3d89369`) — disposition

Report-only review of the whole increment returned 3 findings (3×P2), all **FIXED** here; no P1 and no
other finding was raised. The three, and what changed:

- **P2 `ccc/internal/ccc/binding.go:294` — `finalityOfStatus` answered `completed` for any status word
  outside its two recognized families.** A Poolside `denied` result (an approval the user refused;
  `agentsview/internal/parser/poolside.go:409`, carried verbatim into `ToolResult.Status`) read as a
  successful completion — contradicting D2's "carried as *unknown*, never guessed" and the build's own
  `opencode_target.go` convention that a third-meaning word has no truthful state under `completed`.
  **Fixed**: the default branch answers `callFinalityUnknown`; the completion family is explicit —
  `completed`, and the absence of a status word (the readers' own no-error-marker statement: Claude's
  `is_error` absent or false arrives as `""`, which the reference route depends on, and case `j` pins
  it) — and a word the vocabulary cannot classify is carried as the read's not-established answer. The
  finding's fix clause was read through its own worked example (`denied -> unknown-undischarged`) and
  its rule sentence ("any other word should be carried as an outcome the read did not establish"):
  `denied` is not placed in a family, because *failed* would assert an outcome neither Poolside's word
  nor this build's third-meaning convention names. The clause's census limbs: `errored`/`error` and
  `cancelled` were the words the carried readers actually emit into `ToolResult.Status` for the two
  families and were already recognized, and `declined`/`timeout`/`expired`/`killed` are produced
  nowhere in `agentsview/internal/parser` as a *result status* word (Codex Cloud's item status
  `declined` is mapped to `errored` by its own projection before any result carries it), so no family
  word was added for them.
- **P2 `ccc/internal/ccc/binding_test.go:227` — the D2d case could never yield `callFinalityFailed`:**
  its only errored result belonged to call `a`, overwritten by a later `completed` under the
  last-outcome rule, while the D2d citation already claimed `failed` pinned. **Fixed**: call `h` (one
  errored result, no later outcome) now expects `callFinalityFailed`, so both the error-word mapping and
  its persistence are pinned; `a` stays for last-outcome-wins.
- **P2 `docs/plans/0009a-native-oracle-v3.md:3` and `docs/plans/0009a-native-oracle.md:3` — the
  Contract links still named the goal path this increment archived.** **Fixed**: both now point at
  `../goals/archive/0009a-native-oracle.md`, the spelling the evidence record and the 0009b goal already
  use.

The red lines behind the two lifecycle changes, quoted from the runs (the first case ran against the
pre-fix mapping itself; the second mutated the fixed tree's error-word mapping to `completed`, ran the
case, and was reverted immediately — the full binding suite green after the reversal):

```console
$ # the new third-meaning case against the pre-fix mapping: `denied` read as a completion
$ cd ccc && go test -count=1 -tags fts5 -run TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes ./internal/ccc/
--- FAIL: TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes (0.00s)
    binding_test.go:265: call toolu_i finality = "completed", want "unknown-undischarged"
FAIL
$ # the fixed tree with the error words mapped to `completed`: call h must catch it
$ go test -count=1 -tags fts5 -run TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes ./internal/ccc/
--- FAIL: TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes (0.00s)
    binding_test.go:265: call toolu_h finality = "completed", want "failed"
FAIL
```

The coverage gap finding #3 named was measured the same way before call `h` was added: the same
error-word-to-`completed` mutation left the pre-fix D2d case **green**. On the fixed tree the case is
green (exit 0):

```console
$ go test -count=1 -tags fts5 -run TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes ./internal/ccc/
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.022s
```

§1's line counts, §3's lifecycle row (now carrying the two probes' red lines) and §5's numstat are
refreshed in place for this round; row D2d of the citations file names the third-meaning pin.

The gate re-run for this round — on the tree carrying the fix, before this record's last refresh —
printing `GATE: PASS`, exit 0:

```console
$ python3 scripts/gate.py
gate: /home/azureuser/repos/call-ccc
gate: go=/home/azureuser/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3629 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 11.373s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5783 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 12 row(s) verified
  PASS     secrets     no leaks found in 259 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

and the final re-run after this record's refresh prints `GATE: PASS`, exit 0, with the same steps and
counts.

## 10. Review round 2 (increment review `20ff43f..1c36129`) — disposition

§9's disposition fixed round 1's three findings; the re-review of the resulting head `1c36129` returned
seven more findings (6×P2, 1×P3), all dispositioned **FIX** here — none
was judged invalid — and each fix below is a behavioural, documentary or evidential change. The red lines
are the runs that observed the defect: the pre-fix tree where the behaviour existed there, or — where the
fix added a field no pre-fix tree could exercise — a mutation probe on the fixed tree. Every green line
is a focused `go test` run on the fixed tree, and §10's own gate transcript closes the round.

- **P2 `ccc/internal/ccc/binding.go:225` — both adapters dropped a call event's recorded attachment.**
  `messageFromParsed` and `messageFromArchive` flattened `ResultEvents` into message-level results and
  discarded the call index the event was recorded under (`parser.ParsedToolCall.ResultEvents`;
  `agentsview/internal/db/messages.go` attaches the archive's events by call index), so RooCode's
  ID-less child-completion `completed` event (`agentsview/internal/parser/roocode.go`'s
  `resolveTrailingRooNewTask`) travelled unowned and its call stayed `unknown-undischarged`. **Fixed**:
  `ToolResult.attachedCall` carries the call's own place into the document from both adapters, and
  `bindPairings` pairs an attached event with that call first, id or none; an id-less result recorded as
  a message of its own stays unknown (D2c's pin). Red (mutation probe on the fixed tree: the binding's
  attachment arm disabled; the pre-fix tree reddens both arms with the same two lines):

  ```console
  $ go test -count=1 -tags fts5 -v -run TestTheReadPathsKeepACallEventsRecordedAttachment ./internal/ccc/
      binding_test.go:213: the call's own id-less event pairs with {message:0 call:0} (established false), want {message:0 call:0}
      binding_test.go:213: the call's finality = {id: finality:unknown-undischarged} (present true), want "completed" from the outcome the read attached
      binding_test.go:222: …[this record's elision: the second adapter's arm, the same two lines]
  --- FAIL: TestTheReadPathsKeepACallEventsRecordedAttachment (0.00s)
  FAIL
  ```

- **P2 `binding.go:229` — ambiguous or trimmed ids became established ownership.** The file-order
  fallback gave the nearest earlier occurrence the result's id even where three call occurrences shared
  it, and every id was trimmed before comparison, so a call named `x` matched a result named ` x` while
  the carried readers keep those strings verbatim (`agentsview/internal/parser/content.go`). **Fixed**:
  ids are compared and stored exactly as recorded; the file-order fallback answers only the exact id's
  *only* occurrence, at or before the result; the ancestry walk stops at a message that carries the id
  on more than one call; a repeated id, a later-only occurrence and a non-exact spelling are carried as
  unknown. Red (pre-fix tree, the new expectations):

  ```console
  $ go test -count=1 -tags fts5 -run TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames ./internal/ccc/
  --- FAIL: TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames (0.00s)
      binding_test.go:151: result {message:10 result:0} pairs with {message:9 call:0}, want no owner: the result's exact recorded id is not the call's exact recorded id
      binding_test.go:151: result {message:4 result:0} pairs with {message:2 call:0}, want no owner: three calls carry the result's id, so file order establishes none of them
      binding_test.go:156: the call's entry carries id "toolu_spaced" (present true), want the recorded spelling verbatim
  FAIL
  ```

- **P2 `binding.go:272` — a lone archive summary was reported as successful completion.**
  `derivedResultSummary` accepts a summary with a content length and no text or status, which the archive
  explicitly supports (`agentsview/internal/db/tool_result_dedup_test.go`'s blanked-shape case), and
  `bindFinalities` turned it into `completed` although the archive cannot distinguish success from
  failure or interruption there. **Fixed**: the summary keeps its place as the call's own evidence
  (`ToolCall.ResultContent`) and its branch is removed from `bindFinalities`; a call with no paired
  outcome event stays `unknown-undischarged`, while a progress event beside the summary still decides
  `in-progress`. Red (pre-fix tree, call `f` — the summary-only case):

  ```console
  $ go test -count=1 -tags fts5 -run TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes ./internal/ccc/
  --- FAIL: TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes (0.00s)
      binding_test.go:329: call toolu_f finality = "completed", want "unknown-undischarged"
  FAIL
  ```

- **P2 `binding.go:122` — the line walk could not say which memberships were the read's.** A leaf whose
  parent this read does not hold made the walk step to the record before it and mark that record (and the
  chain above it) `holds`, with only the aggregate `unresolved` count surviving, so a selector could not
  tell the read's own relations from this conversion's fallback. **Fixed**: `boundLine.assumed` +
  `recordAssumed` carry, per record, that the membership was reached with a fallback step on its path
  (`sourceLineParent` now answers the fallback apart from the projection step, which stays in the
  aggregate as the read's own projected relation); the writers' byte-producing decisions still read
  `holds`/`inactive`/`unresolved` alone. Red (mutation probe on the fixed tree: both fallback answers
  spelled false, the aggregate count kept):

  ```console
  $ go test -count=1 -tags fts5 -run TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut ./internal/ccc/
  --- FAIL: TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut (0.00s)
      binding_test.go:417: fallback record 0 assumed = false, want true
      binding_test.go:417: fallback record 1 assumed = false, want true
  FAIL
  ```

- **P2 `ccc/internal/ccc/selection_gate.go:84` — the keep-all warning claimed every source record was in
  the target.** It is appended before the conversion and survives into dry runs and failed installations,
  and a successful Codex conversion omits inactive records independently of selection, so the claim was
  false in every report that carried it. **Fixed**: `keepAllWarning` now says only that the specification
  was not applied and the pass excluded nothing; the limitation (a conversion still omits records for its
  own target's reasons) moved into `ccc continue --help` and the `usage` option list, before a caller can
  install history they expected to exclude. Red (pre-fix tree; the warning as it stood, in the core case
  and at the CLI's help):

  ```console
  --- FAIL: TestSelectionRequestedOnTheReferencePairRunsTheKeepAllPass/the_request_alone (0.01s)
      binding_test.go:756: the report does not state the keep-all pass, the specification and that the request was not applied: ["the selection specification \"0-2\" was carried through this build's keep-all pass: every record the read returned is in the target, and the specification excluded nothing"]
      binding_test.go:761: the warning claims what the target holds: "the selection specification \"0-2\" was carried through this build's keep-all pass: every record the read returned is in the target, and the specification excluded nothing"
  --- FAIL: TestContinueHelpStatesThatASelectionIsNotApplied (0.00s)
      selection_route_test.go:173: ccc continue --help does not state "not applied":
  …[this record's elision: the pre-fix usage block follows these two lines, quoted in full above as the
  old parenthetical]
  ```

- **P3 `ccc/cmd/ccc/main.go:503` — a configuration error masked the named selection refusal.** With a
  malformed AgentsView configuration, `ccc continue pi:<id> --to codex --select 0-` answered the config
  error with the failure exit code before reaching the pair gate. **Fixed**: the core's request and pair
  validation is exported (`ccc.CheckSelectionRequest`) and asked by the CLI before `readConfiguration`;
  a configuration that cannot load no longer masks the named refusal or its usage exit code. Red
  (pre-fix tree) and green (§D3 above and the focused run):

  ```console
  $ go test -count=1 -tags fts5 -run TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad ./cmd/ccc/
  --- FAIL: TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad (0.00s)
      selection_route_test.go:146: exit 1, want 2 (stdout "", stderr "ccc: reading the AgentsView configuration: loading config file: parsing config: toml: line 1: expected '.' or '=', but got 'i' instead\n")
      selection_route_test.go:149: stderr = "ccc: reading the AgentsView configuration: loading config file: parsing config: toml: line 1: expected '.' or '=', but got 'i' instead\n", want the named pair refusal
      selection_route_test.go:152: the configuration was loaded and its error answered instead: "ccc: reading the AgentsView configuration: loading config file: parsing config: toml: line 1: expected '.' or '=', but got 'i' instead\n"
  FAIL
  ```

- **P3 `docs/evidence/0009b-source-binding.md:45` — the D1 before/after result could not be re-derived.**
  §2 gave a hash for the removed probe and four of the 120 comparison lines, with no probe source and no
  complete paired outputs, and the committed in-tree case compares two invocations of each *current*
  writer (green even if both diverge from the base). **Fixed**: the probe source and a complete run pair
  are retained under `docs/evidence/0009b-probe/` (hashes and diff results below), §2 points at them, and
  no probe file is a gate test (nothing the gate's steps run touches it).

  ```console
  $ git worktree add --detach /tmp/ccc-0009b-before-r2 20ff43f
  $ cp /tmp/0009b-probe-file.go /tmp/ccc-0009b-before-r2/ccc/internal/ccc/zz_0009b_probe_test.go && cd /tmp/ccc-0009b-before-r2/ccc && go test -count=1 -tags fts5 -run TestZZProbe0009b -v ./internal/ccc/ > /tmp/0009b-r2-before.txt 2>&1; echo "before rc=$?"
  before rc=0
  $ cd /home/azureuser/repos/call-ccc/ccc && cp /tmp/0009b-probe-file.go internal/ccc/zz_0009b_probe_test.go && go test -count=1 -tags fts5 -run TestZZProbe0009b -v ./internal/ccc/ > /tmp/0009b-r2-after1.txt 2>&1; echo "after1 rc=$?"
  after1 rc=0
  $ go test -count=1 -tags fts5 -run TestZZProbe0009b -v ./internal/ccc/ > /tmp/0009b-r2-after2.txt 2>&1; echo "after2 rc=$?"
  after2 rc=0
  $ rm internal/ccc/zz_0009b_probe_test.go
  $ diff <(grep -E '^PROBE-(BYTES|ITEM|CARRIED|LOSS)' /tmp/0009b-r2-before.txt) <(grep -E '^PROBE-(BYTES|ITEM|CARRIED|LOSS)' /tmp/0009b-r2-after1.txt); echo "diff before/after1 rc=$?"
  diff before/after1 rc=0
  $ diff <(grep -E '^PROBE-' /tmp/0009b-r2-after1.txt) <(grep -E '^PROBE-' /tmp/0009b-r2-after2.txt); echo "diff after1/after2 rc=$?"
  diff after1/after2 rc=0
  $ diff <(grep -E '^PROBE-' /tmp/0009b-r2-after1.txt) <(grep -E '^PROBE-' /tmp/0009b-probe-after.txt); echo "diff r2-after/dec2-after rc=$?"
  diff r2-after/dec2-after rc=0
  $ grep -c '^PROBE-' /tmp/0009b-r2-before.txt /tmp/0009b-r2-after1.txt /tmp/0009b-r2-after2.txt
  /tmp/0009b-r2-before.txt:120
  /tmp/0009b-r2-after1.txt:120
  /tmp/0009b-r2-after2.txt:120
  $ sha256sum docs/evidence/0009b-probe/*
  fb883c1d1695c26413863275818349594f0949e8f3cace6b46245c3cb2c08acb  docs/evidence/0009b-probe/after-fixed-tree.txt
  fb883c1d1695c26413863275818349594f0949e8f3cace6b46245c3cb2c08acb  docs/evidence/0009b-probe/before-origin-main.txt
  c5e80f358a4ef552f1f410b9c91b6caf4f05baddb42c3d415ef489013793fadf  docs/evidence/0009b-probe/zz_0009b_probe_test.go.txt
  ```

  The two retained receipts are byte-identical as files; the `PROBE-` lines are also identical to the
  Dec-2 receipts (`diff r2-after/dec2-after rc=0`), so round 2's fixes moved no route's written bytes.

**The round's green runs.** The focused core and CLI runs on the fixed tree (exit 0 each):

```console
$ go test -count=1 -tags fts5 -v -run 'TestTheReadPathsKeepACallEventsRecordedAttachment|TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames|TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes|TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut|TestSelectionRequestedOnTheReferencePairRunsTheKeepAllPass' ./internal/ccc/
--- PASS: TestBindingPairsEachRecordedResultWithTheCallItsRecordedIdNames (0.00s)
--- PASS: TestTheReadPathsKeepACallEventsRecordedAttachment (0.00s)
--- PASS: TestBindingCarriesEveryCallsFinalityFromTheRecordedOutcomes (0.00s)
--- PASS: TestBindingCarriesTheReadsLineAnswersTakenBeforeAnyCut (0.00s)
--- PASS: TestSelectionRequestedOnTheReferencePairRunsTheKeepAllPass (0.18s)
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.214s
$ go test -count=1 -tags fts5 -v -run 'TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad|TestContinueHelpStatesThatASelectionIsNotApplied|TestTheReferencePairCarriesARequestedSelectionThroughTheKeepAllPass' ./cmd/ccc/
--- PASS: TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad (0.00s)
--- PASS: TestContinueHelpStatesThatASelectionIsNotApplied (0.00s)
--- PASS: TestTheReferencePairCarriesARequestedSelectionThroughTheKeepAllPass (0.13s)
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	0.156s
```

**Numbers and surfaces moved by this round.** The citations manifest gained row D2g (the recorded
attachment) and its D2b/D2d/D2e descriptions now state the fixed rules, so the `citations` step verifies
13 rows where it verified 12. `AGENTS.md`'s binding bullet now states the exact-spelling rule, the
attachment and the per-record membership answer, and its pair-gate bullet states the
before-the-configuration refusal. D4's file list is unchanged in kind: `cmd/ccc/main.go` and the other
frozen paths appear here because this is still 0009b's own increment and its instructed fix round, not a
later increment touching them.

**The gate (run on the tree carrying every fix above, before this record's last refresh), `GATE: PASS`,
exit 0:**

```console
$ python3 scripts/gate.py
gate: /home/azureuser/repos/call-ccc
gate: go=/home/azureuser/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3629 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 11.417s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5786 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 13 row(s) verified
  PASS     secrets     no leaks found in 262 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

and the final re-run after this record's refresh prints `GATE: PASS`, exit 0, with the same steps and
counts (the `selftest` step's record-reading cases read this record as it stands here, and the three
retained probe files are seen by git — `files seen by git: 5786`, three more than §6's `5783`).
