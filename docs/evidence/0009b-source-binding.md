# Evidence — 0009b (source binding and route isolation), established-only re-cut

Increment branch `feat/0009b-source-binding` at base `20ff43f7747eadc24dae165872591dfaecce83dd`; the
increment is **uncommitted** by instruction (the operator does the mechanical git work). Contract:
[`docs/goals/0009b-source-binding.md`](../goals/0009b-source-binding.md) (re-cut 2026-12-03, the operator
ruling the dispatch carried); plan: [`docs/plans/0009b-source-binding.md`](../plans/0009b-source-binding.md);
citations: [`0009b-citations.tsv`](0009b-citations.tsv). Host `linux x64`, Go `1.27.4` (the gate's own line
names it), Python `3.15.2`, the carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`
(`v0.47.0-181-g83195c8a`). Output is quoted verbatim; where a run's line is quoted in part, the cut is
marked `…[this record's elision]`. Scratch paths (`/tmp/…`) are the host's, not the tree's.

## 1. What the increment changed

- **`ccc/internal/ccc/binding.go` (new, 123 lines)** — the seam's bound source representation:
  `claudeCodeProvider` (the one characterized label, taken from the inherited registry);
  `callOccurrence`; `resultFacts{Call, Linked, Status, Stated}`; `sourceBinding{characterized, resolved,
  joined}`; the pass `keepAll(conversation) sourceBinding`; and the three queries `occurrenceIdentity`,
  `onSourceLine`, `resolveResult`. The binding holds **no per-record answers**: every query takes the record
  (or the document) it answers over (D2c).
- **`ccc/internal/ccc/selection_gate.go` (new, 69 lines)** — `ErrSelectionUnsupported`, `IsSelectionRefusal`,
  `selectionRequested` (presence of a non-nil option pointer is the request), `selectionRefusal` (the
  reference pair's diagnostic names `0009d`; a non-reference pair's names the pair), and the exported
  `CheckSelectionRequest(ContinueOptions) error` both the CLI and an embedder ask.
- **`ccc/internal/ccc/conversation.go` / `reader.go`** — `Conversation.Branch` (`BranchRead{Resolved,
  Joined}`), set once from the inherited read's own verdict (`ClaudeLinearParse`, and
  `len(ClaudeSubagentSources) > 1` for a joined read), so a binding that only re-reads the projected graph
  cannot answer T2's two arms.
- **`ccc/internal/ccc/continue.go`** — `SourceReads` (the reader seam the zero-reader-call assertion is
  observable at), `ContinueOptions.Reader`/`Selection`/`StrictSelection`, the refusal at the top of
  `Continue`, and the pass: `bound := keepAll(conversation)` handed to `route.Convert`.
- **`ccc/internal/ccc/targets.go`** — `targetRoute.ReferenceSource` (the Codex route carries
  `claudeCodeProvider`), `Convert` takes the binding, and the per-route conversion entries moved out of the
  table into each target file: `convertToCodexTarget`, `convertToClaudeTarget`, `convertToPiTarget`,
  `convertToOMPTarget`, `convertToOpenCodeTarget` (the five `*_target.go` diffs are those moves, verbatim).
- **`ccc/internal/ccc/route_shared.go`** — the pre-existing line-walk is renamed and re-typed as the named
  thing it is: `inactiveSourceRecords` → `loweredLine` returning `unflaggedLoweredLine` (D2b), consumed by
  `codex_target.go:442`, `opencode_target.go:597` and `selectedLeafRefusal` (`route_shared.go:633`); no
  behaviour changes (D1's receipts).
- **`ccc/cmd/ccc/main.go`** — `--select`/`--strict-selection` registered and presence-tracked through
  `flags.Visit`, `CheckSelectionRequest` asked **before** `readConfiguration`, the `newContinueReader` seam,
  `takesValue`, and the usage text of both surfaces.
- **Tests (new)** — `ccc/internal/ccc/binding_test.go` (370 lines; T2–T6, T9),
  `ccc/internal/ccc/selection_gate_test.go` (97 lines; the core refusal and its no-flag control),
  `ccc/internal/ccc/keepall_compare_test.go` (429 lines; the comparator, its mutation case T1a, the receipts
  case T1b, and the skipped-by-default probe), `ccc/cmd/ccc/selection_route_test.go` (215 lines; T7a/T7b,
  T8).
- **Documents** — the goal file replaced by the re-cut text; the plan, `docs/plans/0009-decomposition.md` and
  `docs/decisions/OPEN-QUESTIONS.md` (`Q-0009b-01`, `Q-0009b-02`) landed from the accepted prep branch;
  `docs/goals/README.md`'s 0009b row and the 0009a archive move the fix lane carried
  (`docs/goals/archive/0009a-native-oracle.md`, the three retargeted `0009a` links —
  `docs/plans/0009a-native-oracle.md`, `docs/plans/0009a-native-oracle-v3.md` and
  `docs/evidence/0009a-native-oracle-v3.md` — and `0009a-citations.tsv`'s header edit); `AGENTS.md`'s three
  bullets — the established-only rule (line 289), the named-and-separate lowering (line 302), and the
  re-measured review bound (line 312). This record, the manifest, and the probe copies in §2.

**Apply-stage refresh (2026-12-03).** The apply stage applied this increment's accepted simplify findings:
the unreachable post-`continueRun` selection branch deleted from `cmd/ccc/main.go`, the five
conversion-entry doc blocks trimmed to each route's increment reference, the probe traversal deduplicated
behind `keepAllProbeTargets`, the two help surfaces' `--select` meta-variable unified, and T3's
arm-equality check widened to the whole message. Every number those edits move is re-derived here: this
section's per-file sizes; the line numbers §2's mutation receipts and the D2b consumer citations quote (the
receipts keep their implement-stage failure messages, re-located to the post-edit files); §2's retained
probe copies, outputs and digests, with both arms re-run on the apply tree; §5's numstat; and §6's re-run
transcript.

**Fix-stage refresh (2026-12-03, review round 1).** The fix stage applied the review round's four accepted
findings: the presence arms (`--select ""`, `--strict-selection=false`) added to the refusal matrix and the
core refusal pin; the manifest's left-out list extended to name D2b and D4; the comparator's comment and §2.1
corrected to the whole-string rewrite the canonicaliser implements; and the plan's pending-sync paragraph
replaced by the record that the `AGENTS.md` sync landed. Every number those edits move is re-derived here:
§1's per-file sizes; §2's probe copies, re-derived from the settled file with both arms re-run (90 `PROBE-`
lines each, all three diffs rc=0, the retained outputs' digests unchanged); §4's matrix count and its re-run
mutation receipt; §5's numstat; and §6's re-run.

**CI-repair refresh (2026-12-03, PR #27).** The hosted gate failed on this increment's head, both legs
(`gate (ubuntu-latest)`, `gate (windows-latest)`), on `TestTheEngineLeavesARunWithoutFlagsAlone`: the
control reached `Continue` without a target home, so on a runner with no `~/.codex` the engine answered
`ErrTargetHomeMissing` before the reader (`selection_gate_test.go:93: a run without selection flags did
not reach the reader`), and the `portability` step failed on the same case in its pristine-module
scratch. The control now names its own target home and binary (`TargetHome: t.TempDir()`,
`TargetBinary: missingTargetBinary`, the seam its sibling conversion cases use), so reaching the read is
the engine's property and not the host's. The reproduction and its repair, with `HOME` at an empty
directory and `CODEX_HOME` unset (the runner's shape; cache pinned to the host's own):

```
$ HOME=<empty> CODEX_HOME= go test -count=1 -tags fts5 ./internal/ccc/ ./cmd/ccc/   # before the repair
--- FAIL: TestTheEngineLeavesARunWithoutFlagsAlone (0.00s)
    selection_gate_test.go:93: a run without selection flags did not reach the reader
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	40.775s
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	13.152s
```

```
$ HOME=<empty> CODEX_HOME= go test -count=1 -tags fts5 ./internal/ccc/ ./cmd/ccc/   # after the repair
ok  	go.kenn.io/agentsview/ccc/internal/ccc	18.467s
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	6.799s
```

and the mutation that keeps the control sensitive: `selectionRequested` answering `true` turns it red
(`selection_gate_test.go:92: a run without selection flags was refused by the selection gate`). Every
number the edit moves is re-derived here: §1's per-file size for `selection_gate_test.go`; §5's numstat.

## 2. D1 — the keep-all conversion is byte-identical on every route

The probe is `ccc/internal/ccc/keepall_compare_test.go`'s `TestZZProbe0009b` (run only when
`CCC_0009B_PROBE=1`, so the gate's `test` step never pays for it). The before arm is a detached worktree of
the base revision (`/tmp/ccc-0009b-before`, `20ff43f`) carrying the **same file one line changed** — the
base `Convert` signature, which has no binding parameter:

```
$ diff docs/evidence/0009b-probe/probe-before.go.txt docs/evidence/0009b-probe/probe-after.go.txt
266c266
< 	return route.Convert(conversation, targetConvertInput{
---
> 	return route.Convert(conversation, keepAll(conversation), targetConvertInput{
```

Both copies are retained (`probe-before.go.txt` sha256 `9258babedb9db13aed7c42b5f82c414e8bd2ca0c4b2c67e5d644ad6a56646d57`;
`probe-after.go.txt` sha256 `853a88e5f01e8d4db5af15c66393fab3c9f4fe087326c0e87bf2052840e4cf43`, equal to
`ccc/internal/ccc/keepall_compare_test.go`'s own digest). The one-line derivation is mechanical:

```
$ sed 's/route\.Convert(conversation, keepAll(conversation), targetConvertInput{/route.Convert(conversation, targetConvertInput{/' \
    ccc/internal/ccc/keepall_compare_test.go > /tmp/probe-before-final.go && diff ccc/internal/ccc/keepall_compare_test.go /tmp/probe-before-final.go
266c266
< 	return route.Convert(conversation, keepAll(conversation), targetConvertInput{
---
> 	return route.Convert(conversation, targetConvertInput{
source diff rc=1
```

The comparator's own block is identical between the two arms — the before arm's run compares **the same
structural form** the after arm compares, so the receipts are comparable:

```
$ sed -n '/^\/\/ keepAllIdentifierKey answers/,/^\/\/ keepAllProbeAt/p' probe-before.go.txt > /tmp/cmp-before.txt
$ sed -n '/^\/\/ keepAllIdentifierKey answers/,/^\/\/ keepAllProbeAt/p' probe-after.go.txt > /tmp/cmp-after.txt
$ diff /tmp/cmp-before.txt /tmp/cmp-after.txt && echo "comparator region identical"
comparator region identical          # 112-line region
```

Both arms ran the same command, each in its own tree:

```
$ cd <tree>/ccc && CCC_0009B_PROBE=1 go test -count=1 -tags fts5 -run '^TestZZProbe0009b$' -v ./internal/ccc/
```

with the outputs retained beside this record: [`0009b-probe/before-20ff43f.txt`](0009b-probe/before-20ff43f.txt),
[`0009b-probe/after-tree.txt`](0009b-probe/after-tree.txt) and [`0009b-probe/after-tree-rerun.txt`](0009b-probe/after-tree-rerun.txt)
(sha256 `2d08f7bbf753e3539bfa82c82ee19e1355816963c6655ba2b5317f38d0149dee`, the three retained outputs are
byte-identical on this host). Each output holds 30 receipts
(5 target routes × 6 committed source sessions) plus 30 carried-record lines and 30 loss lines — 90
`PROBE-` lines; the verdict is the receipts:

```
$ diff <(grep -E '^PROBE-' before-20ff43f.txt) <(grep -E '^PROBE-' after-tree.txt); echo "cross-revision rc=$?"
cross-revision rc=0
$ diff <(grep -E '^PROBE-' after-tree.txt) <(grep -E '^PROBE-' after-tree-rerun.txt); echo "rerun rc=$?"
rerun rc=0
```

so on every route the keep-all conversion's bytes canonicalise exactly as the base revision's direct
conversion did: *keep-all is byte-identical on every route* (D1), and the rerun on the settled tree puts the
same bytes behind both.

### 2.1 the comparison is structural, not a digest of fresh identifiers

Each route's target bytes decode to records (a JSONL transcript line by line; the OpenCode import document
as one object, since it is one document, not a line per record). Every member whose name, `_`/`-` removed
and case folded, ends in `id` defines an identifier where its value is a non-empty string; the canonical
form replaces each defined value wherever it occurs as a whole string — a reference member — with a
positional alias assigned in deterministic first-appearance order, then hashes the canonical JSON
(`keepAllCanonicalForm`). Two conversions of one input therefore canonicalise alike although their
fresh identities differ, while a changed parent edge names a different definition and changes the form.

The **comparator is committed and gate-run**: `TestKeepAllComparatorDetectsAChangedParentEdge` (T1a) drives
a changed parent edge through the very function the receipts use. Its mutation — collapsing every alias to
one placeholder (`aliases[text] = "#id"`) — must turn it red, and does:

```
--- FAIL: TestKeepAllComparatorDetectsAChangedParentEdge (0.00s)
    keepall_compare_test.go:387: the canonical form is identical across a changed parent edge (ca8ea7afe21d48945038f2acf5416e0ade9ace1e103c575d170c515a36f5efde): it cannot detect one
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.025s
```

and the receipts themselves are re-derived on every run of the gate's `test` step by
`TestKeepAllConversionsMatchTheBeforeArmReceipts` (T1b), whose mutation — one byte moved in the Codex
writer's `CLIVersion` — turns every Codex receipt red:

```
--- FAIL: TestKeepAllConversionsMatchTheBeforeArmReceipts (0.02s)
    keepall_compare_test.go:335: codex/fixture-pi: canonical sha256 9574ab870e8e6a025e6abfee0fd870224cd77715795990783f1dfc38cc641968, the before arm's receipt says aac3bff729af4b66d9d268cbc3565fd6369782970e0f852a975d1b16385b42be
    …[this record's elision: five more codex receipts]
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.041s
```

Every mutation run in this record restored the file it patched, verified by the sha256 manifest of the five
touched files (`sha256sum -c baseline.sha256` → all five lines `OK` after every batch).

## 3. D2 / D2b — the established-only binding, and the named lowering

The binding answers four facts, once: the occurrence identity a record names, a result's link to a call
through that call's own recorded id, the lifecycle state a result's own status states, and active-line
membership as the read's own branch verdict states it. Everything the read does not state is unestablished:

| obligation | test (gate-run) | mutation applied | observed |
|---|---|---|---|
| T2 resolvable DAG | `TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished` | the attributed-identity requirement dropped in `onSourceLine` | `binding_test.go:109: the synthesized row's membership is established, want unestablished` |
| T3 fallback arm | `TestBindingLeavesAFallbackReadsMembershipUnestablished` | the `resolved` requirement dropped | `binding_test.go:145: message 1 of a fallback read has an established membership, want unestablished` (×2) |
| T4 joined read | `TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts` | the `joined` requirement dropped | `binding_test.go:176: joined message 1 has an established membership, want unestablished (the head's verdict is no per-member verdict)` (×4) |
| T5 synthesized rows | `TestBindingCarriesNoIdentityOriginForSynthesizedRows` | the `IsSystem` guard dropped | `binding_test.go:227: a standalone envelope with its own uuid: identity established as "uuuuuuuu-0000-4000-8000-00000000000b", want unestablished` (×6 lines over three rows) |
| T6 call link + status | `TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses` | the unique-occurrence check relaxed (`count == 1` → `count >= 1`) | `binding_test.go:292: a result whose id two calls share linked to {message:0 call:1}, want unestablished` |
| T9 answers over the handed document | `TestBindingAnswersOverTheDocumentItWasHanded` | a positional snapshot reintroduced (queries answered from the document captured at bind time) | `binding_test.go:326: after the identity was cleared the binding answers "uuuuuuuu-0000-4000-8000-000000000001" (established), want unestablished` |

T2 and T3 are the discriminating pair the clause demands: two inputs whose **projected message graph is the
same**, one parsed as a resolvable DAG and one through the reader's file-order fallback
(`agentsview/internal/parser/claude.go:1721`), where only the resolvable arm establishes membership — so a
binding that re-reads the projected graph cannot pass both. T4 adds the joined case (a DAG-parsed head with
a linear-parsed companion); T5 pins the **pair** of indistinguishable IDE-envelope shapes — a derived
envelope whose prompt survived and a standalone envelope whose prompt did not — beside a third row whose
recorded uuid spells the derived value, all unestablished, so no shape or suffix heuristic can make either
established.

The mechanism for "the read attributes the identity to the source's own record" is the inherited reader's
own **`Message.IsSystem`** flag: the reader marks the IDE-context envelope row it synthesizes, and the
binding attributes identity only to rows the reader did **not** flag that way. This is a reading of a field
the reader sets — not an inspection of the id's shape or suffix, which no layer here performs (the clause's
own prohibition). No inherited-parser change is needed for the clause: the read says no origin for the rows
it repackages, and the contract's declared limit is what stands — a fact the source never recorded cannot
be established by `ccc`, and carrying it as `unestablished` is the complete answer here.

D2b: the two concepts are one structure no longer. `route_shared.go`'s walk is `loweredLine`, typed
`unflaggedLoweredLine`, and its doc states it is the **unflagged writer lowering** — the writers' fallback
for byte identity, not established source truth; `binding.go` says it does not consult it. No other consumer
reads it (grep: `codex_target.go:442`, `opencode_target.go:597`, `route_shared.go:633`).

## 4. D3 — the refusal before anything is opened (T7a–T7c, T8)

`TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened` (T7a) is driven from the tables rather
than enumerated: `ccc.NewSourceReader(cfg).Providers()` × `ccc.Targets()`, each flag independently, in a
non-empty and an empty-or-false spelling —
**1620 subtests = 81 accepted source spellings × 5 targets × 4 arms**, all passing in one run, each an
executed CLI process whose reader seam was reached zero times and whose target home stayed empty:

```
--- PASS: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (0.39s)
--- PASS: TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad (0.00s)
--- PASS: TestSelectionIsStatedOnBothHelpSurfaces (0.01s)
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	0.420s
```

T7a's mutation — `CheckSelectionRequest` answering `nil` — turns the whole matrix red (1620 failing
subtests, re-run at the fix stage), each naming the path it took instead:

```
--- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (164.03s)
    --- FAIL: …/aider-to-codex-select (0.01s)
        selection_route_test.go:116: exit 1, want 2 (stdout "", stderr "ccc: a refused selection must not open the source\n")
        selection_route_test.go:119: stderr = "ccc: a refused selection must not open the source\n", want the named selection refusal
        selection_route_test.go:122: stderr = "ccc: a refused selection must not open the source\n", want it to name --select
        selection_route_test.go:131: the refused run read the source 1 time(s)
    …[this record's elision: 1619 more failing subtests, head to zencoder-to-opencode-strict-selection-false]
```

`TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad` (T7b) points the CLI's configuration read at a
directory that cannot be loaded and shows the refusal still arrives first, named. The core's own pin,
`TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead` (T7c, with
`TestTheEngineLeavesARunWithoutFlagsAlone` as its control), drives `Continue` directly: the refusal comes
before any read (the counting reader is never called) and before any conversion is reported, the reference
pair's diagnostic names `0009d` and says it includes the reference pair, every non-reference diagnosis names
the source it read, and a call without the flags is untouched (it reaches the reader and no selection error
comes back). T8 pins both help surfaces (`ccc help` and `ccc continue --help`): each names both flags, says
no selection is performed, names `0009d`, and states the build "accepts nothing and filters nothing" — no
surface promises filtering this build does not do. Its mutation — dropping the increment from
`continueUsage` — turns it red on exactly that surface:

```
--- FAIL: TestSelectionIsStatedOnBothHelpSurfaces (0.01s)
    --- PASS: TestSelectionIsStatedOnBothHelpSurfaces/ccc_help (0.01s)
    --- FAIL: TestSelectionIsStatedOnBothHelpSurfaces/ccc_continue_--help (0.00s)
    selection_route_test.go:210: [continue --help] does not state "0009d":
        …[this record's elision: the usage block as printed, without the increment's name]
```

## 5. D4 — route isolation, from the changed-path list

The changed paths this increment owns, in the shape the clause names them:

- `ccc/internal/ccc/targets.go` — the route table: `ReferenceSource`, the binding-carrying `Convert`
  signature, the per-route entries now in their target files.
- `ccc/internal/ccc/route_shared.go` — the named lowering (`loweredLine`/`unflaggedLoweredLine`).
- `ccc/internal/ccc/codex_target.go`, `ccc/internal/ccc/claude_target.go`, `ccc/internal/ccc/pi_target.go`,
  `ccc/internal/ccc/omp_target.go`, `ccc/internal/ccc/opencode_target.go` — the conversion entry homes
  (`convertTo<X>Target`); the three non-reference writers' bodies are moved verbatim, and the receipts above
  are what proves no byte moved.
- `ccc/cmd/ccc/main.go` — the one shared file: this increment freezes its route-gating and refusal surface
  (flags parsed, presence-tracked, refused before configuration); 0009d's diff touching this file must be
  the acceptance surface and nothing else.
- the new files of §1 (binding, gate, four test files), the documents of §1, and this record's own evidence
  files (`0009b-citations.tsv`, `0009b-probe/`).

`git diff --numstat 20ff43f…` on the working tree at this record's refresh — the whole increment as it
stands (committed at `e9bbeb9`, plus the apply and fix stages' edits, uncommitted by instruction); everything is
tracked, so the new files appear as additions and the 0009a archiving move as a rename, and this record's
own row is its line count at measurement (after the operator's commit the same numbers come from
`git diff --numstat 20ff43f <commit>`):

```
35	5	AGENTS.md
62	15	ccc/cmd/ccc/main.go
215	0	ccc/cmd/ccc/selection_route_test.go
123	0	ccc/internal/ccc/binding.go
370	0	ccc/internal/ccc/binding_test.go
24	0	ccc/internal/ccc/claude_target.go
28	3	ccc/internal/ccc/codex_target.go
44	9	ccc/internal/ccc/continue.go
20	0	ccc/internal/ccc/conversation.go
429	0	ccc/internal/ccc/keepall_compare_test.go
27	0	ccc/internal/ccc/omp_target.go
34	4	ccc/internal/ccc/opencode_target.go
24	0	ccc/internal/ccc/pi_target.go
12	0	ccc/internal/ccc/reader.go
32	21	ccc/internal/ccc/route_shared.go
69	0	ccc/internal/ccc/selection_gate.go
97	0	ccc/internal/ccc/selection_gate_test.go
26	125	ccc/internal/ccc/targets.go
60	0	docs/decisions/OPEN-QUESTIONS.md
1	1	docs/evidence/0009a-citations.tsv
3	1	docs/evidence/0009a-native-oracle-v3.md
32	0	docs/evidence/0009b-citations.tsv
94	0	docs/evidence/0009b-probe/after-tree-rerun.txt
94	0	docs/evidence/0009b-probe/after-tree.txt
94	0	docs/evidence/0009b-probe/before-20ff43f.txt
429	0	docs/evidence/0009b-probe/probe-after.go.txt
429	0	docs/evidence/0009b-probe/probe-before.go.txt
429	0	docs/evidence/0009b-source-binding.md
108	16	docs/goals/0009b-source-binding.md
2	2	docs/goals/README.md
5	5	docs/goals/{ => archive}/0009a-native-oracle.md
67	8	docs/plans/0009-decomposition.md
1	1	docs/plans/0009a-native-oracle-v3.md
1	1	docs/plans/0009a-native-oracle.md
134	8	docs/plans/0009b-source-binding.md
```

## 6. The gate

`python3 scripts/gate.py`, run alone on this tree (the increment uncommitted), exit code `0` — the
transcript verbatim (12 lines; the gate's own elisions are its `…`):

```
gate: /home/azureuser/repos/call-ccc
gate: go=/home/azureuser/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3625 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> /home/azureuser/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 11.356s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5789 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 12 row(s) verified
  PASS     secrets     no leaks found in 265 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

The tree this run measured carried every changed path of §5 and the evidence files under `0009b-probe/`
and the manifest; this record itself landed after it. The only gate step that reads an evidence record is
`selftest`'s claims rule (§5 of every record), and re-running that step's reading on the settled tree —
this record included — prints:

```
$ python3 -m unittest discover -s scripts/tests -p 'test_evidence_claims.py' 2>&1 | tail -4
----------------------------------------------------------------------
Ran 3 tests in 0.048s

OK
```

Re-run at the apply stage, on the settled tree — this record, every evidence file and the apply stage's
edits in place — exit code `0` again, `GATE: PASS` again. The lines that differ from the block above are
the ones the commit and this record move: the `gofmt` count (the step counts tracked files; the base
revision's 3625 grew to 3631 when the increment's six new Go files were committed), the parity walk's
count of files seen by git, and the secrets scan's file count; the selftest's duration moves between runs.
Those lines, verbatim from the re-run:

```
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     selftest    Ran 489 tests in 11.554s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5790 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 12 row(s) verified
  PASS     secrets     no leaks found in 266 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Re-run at the fix stage, on the settled tree — the fix round's four accepted findings applied — exit code
`0` again, `GATE: PASS` again; every line the apply-stage re-run quotes repeats verbatim (the same file
counts, row counts and parity walk), apart from the selftest's duration, which moves between runs:

```
  PASS     selftest    Ran 489 tests in 11.616s (rc=0)
GATE: PASS
```

Re-run at the CI repair, on the settled tree — the repaired control and this refresh's edits in place —
exit code `0`, `GATE: PASS`; every line the apply-stage re-run quotes repeats verbatim (the same file
counts, row counts and parity walk), apart from the selftest's duration, which moves between runs:

```
  PASS     selftest    Ran 489 tests in 12.653s (rc=0)
GATE: PASS
```

## 7. What this increment does not establish, and what it discloses

- **No target harness was driven.** This increment is offline by design: the selection flags are refused on
  every pair, so no route gains a capability, and the native checks (`scripts/*-native-check.py`) remain the
  later increments' re-derivations. Nothing here claims a harness accepts anything.
- **The binding is not consumed by any writer yet.** It is handed to, and only to, each route's conversion
  entry (that is the seam 0009c/0009d lower from); a conversion's bytes are unchanged, and §2's receipts are
  the proof of exactly that.
- **The Windows leg is CI's.** The gate ran on this host (`linux x64`); its `selftest` re-runs the suite in
  a tool-less `PATH` child and, once, with the platform probe answering Windows-without-a-compiler, so the
  host-dependent cases were exercised here, but the `windows-latest` runner itself was not.
- **The review disposition is the stage report's.** Nothing in this record is a review disposition; the fix
  round's per-finding receipts live in the stage report, and this record re-derives the numbers that round
  moved.
- **Scratch is not evidence.** The before arm's worktree (`/tmp/ccc-0009b-before`) and the mutation scripts
  (`/tmp/0009b-mutations/`) are host scratch: the retained probe copies and outputs above are the parts of
  them this record depends on, and the tree carries no scratch plan.
