# Evidence — 0009b (source binding and route isolation), established-only re-cut

Increment branch `feat/0009b-source-binding` at base `20ff43f7747eadc24dae165872591dfaecce83dd`; the
increment is **uncommitted** by instruction (the operator does the mechanical git work). Contract:
[`docs/goals/0009b-source-binding.md`](../goals/0009b-source-binding.md) (re-cut 2026-12-03, the operator
ruling the dispatch carried); plan: [`docs/plans/0009b-source-binding.md`](../plans/0009b-source-binding.md);
citations: [`0009b-citations.tsv`](0009b-citations.tsv). Host `linux x64`, Go `1.27.4` (the gate's own line
names it), Python `3.15.2`, the carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`
(`v0.47.0-181-g83195c8a`). Output is quoted verbatim; where a run's line is quoted in part, the cut is
marked `…[this record's elision]`. Output that names the builder's home or repository root is rewritten to
`<home>` and `<repo>` (the rewrite the earlier evidence records use); the `/tmp/…` scratch paths named
below are the host's, not the tree's.

## 1. What the increment changed

- **`ccc/internal/ccc/binding.go` (new, 266 lines)** — the seam's bound source representation:
  `claudeCodeProvider` (the one characterized label, taken from the inherited registry);
  `claudeEnvelopeSubtypes` (the carried reader's own `source_subtype` values for the rows it repackages
  from an IDE-context envelope); `callOccurrence{MessageID, Call}`; `resultFacts{Call, Linked, Status,
  Stated}`; `recordFacts{Identity, Attributed, OnLine, OnLineKnown, Results}`; `sourceBinding{characterized,
  records}`; the pass `keepAll(conversation) sourceBinding`, which materialises the read's own answers once
  — the identity the read attributed to each record occurrence (a recorded uuid that exactly one record the
  read surfaced names, not a repackaged envelope row), whether the read selected that record on the
  source's own line (never a deferred attachment it splices in afterwards, `claudeDeferredAttachment`), and
  a per-index answer for the record's recorded results (`resolveResult`) — keyed by each record's own
  carried value (`recordFingerprint`), so a cut that keeps a record verbatim keeps its answers and a
  replacement that repeats the record's uuid, an edited field, or the same result value in another record
  answers unestablished; and the queries `occurrenceIdentity`, `onSourceLine`, `resolveResult`. No query
  recomputes a cross-record fact over the document it is asked against, and no answer is keyed by a
  position in the message slice (D2c). The identity rule's scope — exactly the records the read surfaced —
  is a declared limit, not an assumption: the source's own entry inventory is not something the read
  states, and the boundary pair that proves no ccc-side rule can separate the two reads is pinned
  (`TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory`).
- **`ccc/internal/ccc/selection_gate.go` (new, 72 lines)** — `ErrSelectionUnsupported`, `IsSelectionRefusal`,
  `selectionRequested` (presence of a non-nil option pointer is the request), `selectionRefusal` (the
  reference pair's diagnostic names `0009d`; a non-reference pair's names the pair), and the exported
  `CheckSelectionRequest(ContinueOptions) error` both the CLI and an embedder ask.
- **`ccc/internal/ccc/conversation.go` / `reader.go` / `archive.go`** — `Conversation.Branch` (`BranchRead{Resolved,
  Joined}`), set once from the inherited read's own verdict (`ClaudeLinearParse`, and
  `len(ClaudeSubagentSources) > 1` for a joined read), so a binding that only re-reads the projected graph
  cannot answer T2's two arms; and `Message.SourceSubtype`, the reader's own record classification carried
  from `ParsedMessage.SourceSubtype` (source reads) and `db.Message.SourceSubtype` (archive reads), which
  is what the binding asks to tell a repackaged envelope row from a source record (D2).
- **`ccc/internal/ccc/continue.go`** — `SourceReads` (the reader seam the zero-reader-call assertion is
  observable at), `ContinueOptions.Reader`/`Selection`/`StrictSelection`, the refusal at the top of
  `Continue`, the pass (`bound := keepAll(conversation)` handed to `route.Convert`), and `resetReader`,
  which reads a typed-nil `*SourceReader` as the unset spelling it meant while the option was a
  `*SourceReader` (the control's own arm).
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
- **Tests (new)** — `ccc/internal/ccc/binding_test.go` (660 lines; T2–T6, T9, T2c, T5b, and the
  declared-limit boundary pair), `ccc/internal/ccc/selection_gate_test.go` (157 lines; the core refusal
  and its no-flag control, the typed-nil reader arm and the route-table reference-pair pin),
  `ccc/internal/ccc/keepall_compare_test.go` (657 lines; the two-run comparator, its mutation case T1a, the
  receipts case T1b, and the skipped-by-default probe), `ccc/cmd/ccc/selection_route_test.go` (231 lines;
  T7a/T7b, T8).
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

**Fix-stage refresh (2026-12-03, review round 2).** The fix stage applied the review round's five accepted
findings: the binding materialises the read's own per-occurrence answers once (`keepAll`), keyed by source
occurrence names rather than positions in the message slice, so a reduction after the read can neither
upgrade an ambiguous result to a linked one nor extend the selected-line answer to a replacement row; the
identity rule consumes the carried reader's own record classification (`Message.SourceSubtype`), so a
recorded compaction boundary's identity and membership are established while both IDE-envelope shapes stay
unestablished; the D1 comparator normalises only the identifiers two conversions of one input mint fresh
(receipts and both probe arms re-derived); a typed-nil `*SourceReader` handed as `ContinueOptions.Reader`
is read as the unset spelling it meant while the option was a `*SourceReader` (`resetReader`, with the
control's own arm); and the archived `0009a` goal now states it was accepted — the same status-class sweep
also fixed `docs/goals/archive/0002-…` and `0003-…`, whose status lines still described themselves as
awaiting acceptance/ready while the index row had them accepted (the finding's class, on sibling paths).
The mutations that keep the new arms sensitive, the re-derived §2 receipts, §3's table and mechanism, §5's
numstat and §6's re-run are all below.

**Fix-stage refresh (2026-12-03, review round 3).** The fix stage applied the review round's five accepted
findings: a deferred attachment the reader splices into a result after its branch walk now keeps its
recorded identity but never gains an established membership (T2c), so a hook whose parent does not resolve
is no longer read as standing on the selected line; a recorded uuid establishes a fact only where exactly
one read record names it, and a call occurrence only where its containing record's identity is that
unambiguous recorded one (T5b), so a derived envelope value a real child also spells, and two call-bearing
rows sharing one uuid, no longer establish anything through each other; result facts are bound to the
read's own result occurrence by its carried value (T6), so an edited status word and a same-id replacement
answer unestablished instead of inheriting the read's lifecycle and link; the D1 comparator reserves its
aliases out of the preserved values' namespace (T1a), so a dangling reference spelled `#1` and a reference
to each run's minted root no longer canonicalise alike; and this record's §2 receipt framing, §4's matrix
description and its own host paths are corrected (the probe's set is 5 routes × 3 committed fixtures + 3
synthetic documents; the refusal matrix drives `run` in-process; the transcripts carry `<repo>`/`<home>`).
Every number those edits move is re-derived here: §1's per-file sizes; §2's probe copies (re-derived from
the settled file by the same one-line substitution), both arms re-run (90 `PROBE-` lines each, all diffs
rc=0, the receipts' digests unchanged), retained outputs and hashes; §2.1's comparator text and the three
T1a mutation receipts; §3's table; §5's numstat; and §6's re-run.

**Fix-stage refresh (2026-12-03, review round 4).** The fix stage applied the review round's four
findings against head `7ca8e3d5`. The binding now materialises its answers **per record occurrence**,
keyed by the record's own carried value (`recordFingerprint`): a cut that keeps a record verbatim keeps
its answers, while a replacement that repeats the record's uuid, an edited field, or the same result
value in another record answers unestablished instead of inheriting the read's (T6, T9). The D1
comparator mints aliases only for identifier slots that define an identity — a `parent…` slot mints
nothing, so two conversions that each wrote a different dangling parent stay a form difference — and
decodes numbers as their own literals (`UseNumber`), so a one-digit change in a large integer tool
argument cannot round away (T1a). The reference pair's refusal and every other pair's carry exclusive
markers (`) itself included` / `(this run reads `), and the route table's designation is pinned directly
(T7d), so clearing it or moving it onto another route turns the refusal matrices red. The round-3
finding's one shape no read can separate — a UUID the branch walk left unique by pruning a same-uuid
retry sibling — is recorded as a **declared limit** with a machine-checked boundary pair (the pruned
read and the siblingless read are asserted message-for-message identical; the pin flips when the carried
reader exposes its entry inventory), rather than answered by a transcript heuristic. Every number those
edits move is re-derived here: §1's per-file sizes; §2's probe copies, both arms re-run on the settled
comparator (90 `PROBE-` lines each, all diffs rc=0, the receipts' digests unchanged) with the retained
outputs and hashes; §2.1's comparator text and its mutation receipts; §3's table; §4's designation pin;
§5's numstat; and §6's re-run.

## 2. D1 — the keep-all conversion is byte-identical on every route

The probe is `ccc/internal/ccc/keepall_compare_test.go`'s `TestZZProbe0009b` (run only when
`CCC_0009B_PROBE=1`, so the gate's `test` step never pays for it). The before arm is a detached worktree of
the base revision (`/tmp/ccc-0009b-before`, `20ff43f`) carrying the **same file one line changed** — the
base `Convert` signature, which has no binding parameter:

```
$ diff docs/evidence/0009b-probe/probe-before.go.txt docs/evidence/0009b-probe/probe-after.go.txt
369c369
< 	return route.Convert(conversation, targetConvertInput{
---
> 	return route.Convert(conversation, keepAll(conversation), targetConvertInput{
```

Both copies are retained (`probe-before.go.txt` sha256 `9bd8efda1fd6b9661a49fb6e597352f6d21fae785195049d02e55be531b9808f`;
`probe-after.go.txt` sha256 `8760ae362012fe5c682a62c3badef45357404409d2e62e938bc343a68a4df3ef`, equal to
`ccc/internal/ccc/keepall_compare_test.go`'s own digest). The one-line derivation is mechanical:

```
$ sed 's/route\.Convert(conversation, keepAll(conversation), targetConvertInput{/route.Convert(conversation, targetConvertInput{/' \
    ccc/internal/ccc/keepall_compare_test.go > /tmp/probe-before-final.go && diff ccc/internal/ccc/keepall_compare_test.go /tmp/probe-before-final.go
369c369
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
comparator region identical          # 213-line region
```

Both arms ran the same command, each in its own tree:

```
$ cd <tree>/ccc && CCC_0009B_PROBE=1 go test -count=1 -tags fts5 -run '^TestZZProbe0009b$' -v ./internal/ccc/
```

with the outputs retained beside this record: [`0009b-probe/before-20ff43f.txt`](0009b-probe/before-20ff43f.txt)
(sha256 `a745bdcec14d7880f31ab7eac427cce17877952b603c1c8c797330623451a80e`),
[`0009b-probe/after-tree.txt`](0009b-probe/after-tree.txt) (sha256
`88307be1e7f7076213633ba1a69dd85d39af62e0c99607dc5dcf6a0e7aa6d709`) and
[`0009b-probe/after-tree-rerun.txt`](0009b-probe/after-tree-rerun.txt) (sha256
`4132246be348cee9abfab727556ec5b9c8a6daed22a084247ec3c9e938b43e43`). Each output holds 30 receipts
(5 target routes × 3 committed fixtures + 3 synthetic documents) plus 30 carried-record lines and 30
loss lines — 90 `PROBE-` lines; the verdict is the receipts:

```
$ diff <(grep -E '^PROBE-' before-20ff43f.txt) <(grep -E '^PROBE-' after-tree.txt); echo "cross-revision rc=$?"
cross-revision rc=0
$ diff <(grep -E '^PROBE-' after-tree.txt) <(grep -E '^PROBE-' after-tree-rerun.txt); echo "rerun rc=$?"
rerun rc=0
```

so on every route the keep-all conversion's bytes canonicalise exactly as the base revision's direct
conversion did: *keep-all is byte-identical on every route* (D1), and the rerun on the settled tree puts the
same bytes behind both. The three retained outputs are byte-identical in their 90 `PROBE-` lines; the
framework's closing line carries the run's own elapsed time, which is the only line on which the three runs
differ at all — the before run's `0.049s` against the two after runs' `0.051s` and `0.048s`, so the rerun is
byte-identical to the first after run except for that line.

### 2.1 the comparison is structural, and normalises only what the writer mints

Each route's target bytes decode to records (a JSONL transcript line by line; the OpenCode import document
as one object, since it is one document, not a line per record), with numbers kept as their own literals
(`json.Decoder.UseNumber`): decoding into float64 would round two distinct large integers of equal byte
length onto one value, and a changed raw tool argument would then canonicalise as unchanged. The canonical
form is decided against a **second conversion of the same input** (`keepAllCanonicalForm` takes both runs):
a non-empty string in an identifier slot that **defines** an identity — a member whose name, `_`/`-`
removed and case folded, ends in `id` and does not start `parent` — that differs between the two runs is an
identifier the writer minted fresh (a turn identity, a session id), and is replaced, at every occurrence as
a whole string, by a positional alias assigned in deterministic first-appearance order; a `parentUuid`/
`parentId` slot is a reference and mints nothing of its own, so it is rewritten only by matching an alias a
definition minted. Every value the two runs agree on stays verbatim. An alias is reserved out of the
preserved values' namespace before it is used (`keepAllReserveAliases`): a preserved string that merely
spells the alias is never rewritten into one, so a dangling reference spelled `#1` and a reference to each
run's own minted root stay different. Two conversions of one input therefore canonicalise alike although
their fresh identities differ, while a changed parent edge, a changed dangling reference (stable within a
pair of runs or differing between them — no definition backs it, so it stays verbatim), a changed stable
value (the probe's fixed provider name, which travels under an identifier-ish key), a changed large integer
tool argument, and a dangling reference spelled like an alias each change the form — the change arms — and
this file's `keepAllBeforeArmReceipts` is the same canonicalisation of each before-run conversion, pinned
per route and document.

The **comparator is committed and gate-run**:
`TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities` (T1a) drives every change arm through the
very function the receipts use. Five mutations, each run against the settled tree and restored after:

- Minting aliases from parent references too (`!keepAllReferenceKey(key)` dropped, the round-4 finding's
  shape) turns the differing-dangling-reference arm red:

```
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:559: the canonical form is identical across two conversions that each wrote a different dangling parent (7355187dc847e5560c561ac3e16f2dff14795b360004fd8db2b159ac25ce9cfa): a parent reference differs and must not be aliased as if minted
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.028s
FAIL
```

- Decoding numbers as float64 (`UseNumber` dropped) turns the large-integer arm red:

```
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:578: the canonical form is identical across two distinct large integer arguments (264f65d3d90160e979a112b8f5310b28832ddd82c8431cd5323517f915701891): numbers must stay their own literals, not float64
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.026s
FAIL
```

- Skipping the minted-identifier collection (both runs' fresh identities left verbatim) turns the
  repeated-conversion arm red:

```
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:623: two conversions of one document canonicalise differently (d0347c72e8e6e975af1f349755fd8c0208a13136f437ce6f54614c3b0d8caf8d and 08ec2be25b6dde4542fcb2a9985332ca59dd90f057607e2eb56aecfe07a703a1): the comparator leaks a minted identity
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.025s
FAIL
```

- Skipping the alias reservation (the review round 3 finding's shape) turns the dangling-reference-vs-real-
  edge arm red:

```
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:603: the canonical form is identical across a dangling reference and a real parent edge (28351cd17f94680dadd07d8c74b8abba46e67640088e8913bcac37e746fa4b3f): an alias must not collide with a preserved value
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.026s
FAIL
```

- The receipts themselves are re-derived on every run of the gate's `test` step by
`TestKeepAllConversionsMatchTheBeforeArmReceipts` (T1b), whose mutation — one byte moved in the Codex
writer's originator literal (`"ccc"` → `"ccd"`) — turns every Codex receipt red:

```
--- FAIL: TestKeepAllConversionsMatchTheBeforeArmReceipts (0.03s)
    keepall_compare_test.go:450: codex/synthetic-projected: canonical sha256 f7f33713463a26845bbe9d88725e947caed1c1d92a276452ccfc58b766e01cff, the before arm's receipt says 86514285ba12621568d54e02715aedbedf247b2b671eef81a98ccc4ae88ebb01
    keepall_compare_test.go:450: codex/fixture-pi: canonical sha256 7a623e82a02d94a37420ec49c5b2fad58961c63c72a1b09e94aa8a15273b5176, the before arm's receipt says 00a5f3bdf9107f073e8eeca2d5d830e6133c47a22247f04f772913908fbed2e1
    keepall_compare_test.go:450: codex/synthetic-linear: canonical sha256 152aa4407e6ded36eaed3b4420b69ad7fb7efd4c44b58dcacb33272642989860, the before arm's receipt says 0477f7c135551b882c765e2913e54405d6ded1e13a9bc74084cc086d06761d6d
    …[this record's elision: codex/synthetic-branching, codex/fixture-codex and codex/fixture-claude]
FAIL
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	0.048s
FAIL
```

Every mutation run in this record restored the file it patched, verified by diffing the touched files
against their pre-mutation copies (`diff` rc=0 each).

## 3. D2 / D2b — the established-only binding, and the named lowering

The binding answers four facts, once: the occurrence identity a record names, a result's link to a call
through that call's own recorded id, the lifecycle state a result's own status states, and active-line
membership as the read's own branch verdict states it. Everything the read does not state is unestablished:

| obligation | test (gate-run) | mutation applied | observed |
|---|---|---|---|
| T2 resolvable DAG | `TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished` | the envelope exclusion dropped (`attributedIdentity` attributing every recorded uuid) | `binding_test.go:124: the synthesized row's identity is established as "uuuuuuuu-0000-4000-8000-000000000001:ide-context", want unestablished` and `:127: the synthesized row's membership is established, want unestablished` |
| T2b recorded compaction boundary | `TestBindingEstablishesARecordedCompactionBoundary` | a blanket rejection of every system row (`message.IsSystem` in place of the subtype exclusion) | `binding_test.go:394: the boundary's identity = ("", false), want "u2" established` and `:397: the boundary's membership = (false, false), want established on the selected line` |
| T2c deferred attachment | `TestBindingLeavesADeferredAttachmentsMembershipUnestablished` | the deferred-attachment exclusion dropped in `keepAll` (`claudeDeferredAttachment` answering `false`); and, as the over-correction's own arm, those rows excluded from `attributedIdentity` too | `binding_test.go:198: the hook row's membership is established, want unestablished (the reader spliced the row in by timestamp after its branch walk and routed its unresolved parent to the main result by default)`; `binding_test.go:195: the hook row's identity = ("", false), want its recorded uuid established` |
| T3 fallback arm | `TestBindingLeavesAFallbackReadsMembershipUnestablished` | the `Resolved` requirement dropped in `keepAll` | `binding_test.go:163: message 1 of a fallback read has an established membership, want unestablished` (×2) |
| T4 joined read | `TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts` | the `Joined` requirement dropped in `keepAll` | `binding_test.go:233: joined message 1 has an established membership, want unestablished (the head's verdict is no per-member verdict)` (×4) |
| T5 synthesized rows | `TestBindingCarriesNoIdentityOriginForSynthesizedRows` | the envelope exclusion dropped (the same mutation as T2's) | `binding_test.go:286: the derived envelope row: identity established as "uuuuuuuu-0000-4000-8000-000000000001:ide-context", want unestablished` + `:289` (×6 lines over three rows) |
| T5b ambiguous identity | `TestBindingRequiresAnUnambiguousOccurrence` (`a recorded uuid colliding with a derived envelope value`, `call-bearing rows sharing one uuid`) | the uniqueness filter dropped (`named[identity] != 1` removed) | `binding_test.go:324` / `:327` (the synthesized row and the real child spelling the derived value, both established) and `binding_test.go:353: a call-bearing row's identity is established although two records name it` + `:361` (×2) |
| T5b ambiguous call occurrence | the same test, `call-bearing rows sharing one uuid` arm | the call-placement attribution requirement dropped (`attributable` guard removed) | `binding_test.go:361: the result "toolu_shared_1" linked to {MessageID:cccccccc-0000-4000-8000-00000000000a Call:0}, want unestablished: its call rides a uuid two rows share` (×2) |
| T6 call link + status | `TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses` | the unique-occurrence check relaxed (`callCounts == 1` → `>= 1`) | `binding_test.go:474: a result whose id two calls share linked to {MessageID:a1 Call:1}, want unestablished` and `:478: the duplicated pair's link = {Call:{MessageID:a1 Call:1} Linked:true Status:errored Stated:true}, want unestablished before the cut` |
| T6 result occurrence | the same test, the same-binding arms | the result located by its recorded id instead of the record's held value | `binding_test.go:460: a status word the read never held is answered as stated: {Call:{MessageID:a1 Call:0} Linked:true Status:errored Stated:true}` and `:464: a replacement result occurrence the read never held answered {Call:{MessageID:a1 Call:0} Linked:true Status:errored Stated:true}, want unestablished` |
| T9 record occurrence | `TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache` | the record keyed by its uuid alone (`recordFingerprint` hashing `SourceUUID`) | `binding_test.go:525: a replacement row repeating the prompt's recorded uuid has an established identity "uuuuuuuu-0000-4000-8000-000000000001"`, `:528` (its membership), and `:577` (a replacement record repeating the carrier's uuid answered `{… Linked:true Status:errored Stated:true}`, want unestablished) |
| T9 result occurrence | the same test, `a result occurrence is the record the read held` | a value-keyed result lookup over the read (the review round 2 finding's shape); and, second run, the result located by its recorded id | `binding_test.go:572: an equal-valued result in another record answered {Call:{MessageID:e1111111-0000-4000-8000-000000000002 Call:0} Linked:true Status:errored Stated:true}, want unestablished` and `:577`; the id-keyed run: `:582: an edited result value answered {… Linked:true Status:errored Stated:true}, want unestablished` |
| D2 declared limit | `TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory` | a rule keyed off the source's bytes instead of the read's records (a file-size threshold standing in for any out-of-read signal): `if conversation.Source.FileSize > 700 { … }` in `keepAll` | `binding_test.go:620: the two identical reads answered differently (pruned "" established false, siblingless "uuuuuuuu-0000-4000-8000-00000000d001" established true): no ccc-side rule can separate them, so a one-sided answer is a transcript heuristic rather than a read fact` and `:625` (the survivor's membership) |

T2 and T3 are the discriminating pair the clause demands: two inputs whose **projected message graph is the
same**, one parsed as a resolvable DAG and one through the reader's file-order fallback
(`agentsview/internal/parser/claude.go:1721`), where only the resolvable arm establishes membership — so a
binding that re-reads the projected graph cannot pass both. T4 adds the joined case (a DAG-parsed head with
a linear-parsed companion); T5 pins the **pair** of indistinguishable IDE-envelope shapes — a derived
envelope whose prompt survived and a standalone envelope whose prompt did not — beside a third row whose
recorded uuid spells the derived value, all unestablished, so no shape or suffix heuristic can make either
established. T2b is T5's positive control: the mutation that makes the envelope rows established (or the
one that makes every system row unestablished) cannot pass both. T2c pins the other side of the walk's
reach: a deferred attachment the reader splices into a result afterwards keeps its recorded identity but
never gains a membership, even though the branch verdict is `resolved` and the reader routed the row into
the main result — with the resolved prompt beside it as the control arm that the exclusion is per-row and
not a retreat. T6's negative arms are run against a binding materialised over the read — the ambiguity
stays unestablished when a *copy of the document* has one of the two same-id calls removed, where the
review head's per-query recount answered `Linked:true` (the finding's measurement). The occurrence binding
itself is pinned by record *value*: a cut that keeps a record verbatim keeps its answers (`binding_test.go`'s
kept-prompt and kept-result arms), while a record replaced with any other value — one repeating the read's
uuid included — answers unestablished for identity, membership and every result (T9), and a result is
answered only at its own index of the record the read held, so a status word written into the result, a
replacement with the same recorded id, and the same value in another record all leave the read's answers
behind (T6, T9). T5b pins the uniqueness rule at both ends of the seam: a uuid two read records name
establishes no identity, membership or call occurrence — for either row — including the derived envelope
value a real child also spells, which the native DAG never sees as a duplicate because the reader mints it
after branch selection.

The one shape no read can separate is pinned as a **declared limit**, not left unstated: a transcript whose
branch walk superseded a same-uuid retry sibling and one that never held the sibling produce reads whose
messages are asserted **identical**, so no ccc-side rule can answer them differently without inspecting the
transcript outside the read — the limit test asserts the binding answers the read alike and its mutation
(a rule keyed off the source's bytes) turns it red. The authoritative answer — the source's own entry
inventory — would take a change to the carried reader, and the goal file's declared limits carry that as
the replacement condition; the binding's identity rule is exactly over the records the read surfaced.

The mechanism for "the read attributes the identity to the source's own record" is the inherited reader's
own **record classification**, carried as `Message.SourceSubtype`: the reader gives the rows it builds from
an IDE-context envelope one of two subtypes — the standalone shape promoted by
`classifyClaudeSystemMessage` and the row split out of a mixed entry by `claudeIDEEnvelopeMessage`, whose
`SourceUUID` it derives from the entry's own (`agentsview/internal/parser/claude.go`'s
`claudeIDEEnvelopeTags`) — and the binding attributes identity to a record only where that classification
does not name an envelope row and the read holds that uuid exactly once **among the records it surfaced** (a
uuid two surfaced records name is no occurrence name, whichever rows name it; whether the source's own lines
hold further records naming it is the declared limit its own table row and the goal file pin, not
something this mechanism can see). The same reader surface answers the walk's other edge: the
reader's own hook-subtype predicate (`parser.IsClaudeHookSubtype`) names the deferred attachment rows the
attachment pass splices into a result after the walk, and the binding withholds membership from exactly
those rows — their recorded identity stays established, because the reader never wrote it — so a hook whose
parent did not resolve is not read as standing on the selected line merely because the reader routed it to
the main result. This is a reading of fields and predicates the reader writes and exports — not an
inspection of the id's shape or suffix, which no layer here performs (the clause's own prohibition) — and no
inherited-parser change is needed for the clause: the read says which rows it repackaged and which it
spliced, and the contract's declared limit is what stands for a source that never recorded the fact. The
classification travels on both read paths (the source parse and the archive projection's stored
`source_subtype`).

D2b: the two concepts are one structure no longer. `route_shared.go`'s walk is `loweredLine`, typed
`unflaggedLoweredLine`, and its doc states it is the **unflagged writer lowering** — the writers' fallback
for byte identity, not established source truth; `binding.go` says it does not consult it. No other consumer
reads it (grep: `codex_target.go:442`, `opencode_target.go:597`, `route_shared.go:633`).

## 4. D3 — the refusal before anything is opened (T7a–T7d, T8)

`TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened` (T7a) is driven from the tables rather
than enumerated: `ccc.NewSourceReader(cfg).Providers()` × `ccc.Targets()`, each flag independently, in a
non-empty and an empty-or-false spelling —
**1620 subtests = 81 accepted source spellings × 5 targets × 4 arms**, all passing in one run, each an
in-process CLI invocation (`runCLI` → `run`, `ccc/cmd/ccc/main_test.go:106`) whose reader seam was reached
zero times and whose target home stayed empty:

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
comes back). Both refusal matrices assert **which** diagnostic answered, by markers the two are exclusive in
— the reference branch's `) itself included` against the generic branch's `(this run reads ` — and
`TestTheRouteTablePinsTheReferencePair` (T7d) pins the designation itself: the Codex route carries
`claudeCodeProvider` and every other route carries none. Clearing the designation turns T7d, T7c's
reference arms and T7a's claude→codex arms red, each quoting the generic diagnostic where the
reference-specific one belongs; moving it onto another route turns T7d red naming that route and the moved
route's arms red quoting the reference-specific diagnostic:

```
--- FAIL: TestTheRouteTablePinsTheReferencePair (0.00s)
    selection_gate_test.go:110: the codex route's reference source = "", want "claude"          # cleared
    selection_gate_test.go:110: the claude route's reference source = "claude", want ""         # moved
--- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead (0.01s)
    --- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead/select-claude-codex (0.00s)
        selection_gate_test.go:70: the reference pair's refusal is not the reference-specific diagnostic (the marker `) itself included` is absent): "selection is not performed by this build: --select is refused by name on every pair in this build (this run reads \"claude\" and writes \"codex\"): the selection capability arrives on the reference pair (claude:… --to codex) with goal 0009d (selection and closure); this build accepts nothing and filters nothing"
        selection_gate_test.go:74: the reference pair's refusal answered with the generic diagnostic: …[this record's elision: the same text]
--- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (0.38s)
    --- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened/claude-to-codex-select (0.00s)
        selection_route_test.go:146: the reference pair's refusal is not the reference-specific diagnostic (the marker `) itself included` is absent): …[this record's elision: the same text]
    --- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened/claude-to-claude-select (0.00s)
        selection_route_test.go:154: the refusal for claude→claude is not the generic diagnostic (the marker `(this run reads ` is absent): "ccc: selection is not performed by this build: --select is refused by name on every pair in this build, the reference pair (claude:… --to codex) itself included: …"
```

The same control carries the reader-seam arm the review round's finding 4 asked for: a
`var reader *SourceReader` handed as `ContinueOptions.Reader` is still the unset spelling it meant while the
option was a `*SourceReader`, so the engine builds the default reader from the configuration and converts
(the dry-run arm reads the committed fixture through the built reader, `Conversion.State == converted`).
Its mutation — `resetReader` returning the interface as handed — panics exactly as the finding measured,
inside the default-reader path the typed nil used to mean:

```
--- FAIL: TestTheEngineLeavesARunWithoutFlagsAlone (0.01s)
panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
…[this record's elision: the harness frames]
go.kenn.io/agentsview/ccc/internal/ccc.(*SourceReader).resolveFactory(0x0, {0x1310013, _})
	<repo>/ccc/internal/ccc/reader.go:276 +0x27e
…[this record's elision: the call path through Read and readForConversion]
FAIL	go.kenn.io/agentsview/ccc/internal/ccc	…
```

T8 pins both help surfaces (`ccc help` and `ccc continue --help`): each names both flags, says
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
stands (committed at `e9bbeb9`, plus the apply and the four fix rounds' edits, uncommitted by
instruction); everything is tracked, so the new files appear as additions and the 0009a archiving move as
a rename, and this record's own row is its line count at measurement (after the operator's commit the same
numbers come from `git diff --numstat 20ff43f <commit>`):

```
41	5	AGENTS.md
62	15	ccc/cmd/ccc/main.go
231	0	ccc/cmd/ccc/selection_route_test.go
1	0	ccc/internal/ccc/archive.go
266	0	ccc/internal/ccc/binding.go
660	0	ccc/internal/ccc/binding_test.go
24	0	ccc/internal/ccc/claude_target.go
28	3	ccc/internal/ccc/codex_target.go
57	10	ccc/internal/ccc/continue.go
25	0	ccc/internal/ccc/conversation.go
657	0	ccc/internal/ccc/keepall_compare_test.go
27	0	ccc/internal/ccc/omp_target.go
34	4	ccc/internal/ccc/opencode_target.go
24	0	ccc/internal/ccc/pi_target.go
13	0	ccc/internal/ccc/reader.go
32	21	ccc/internal/ccc/route_shared.go
72	0	ccc/internal/ccc/selection_gate.go
157	0	ccc/internal/ccc/selection_gate_test.go
26	125	ccc/internal/ccc/targets.go
88	0	docs/decisions/OPEN-QUESTIONS.md
1	1	docs/evidence/0009a-citations.tsv
3	1	docs/evidence/0009a-native-oracle-v3.md
40	0	docs/evidence/0009b-citations.tsv
94	0	docs/evidence/0009b-probe/after-tree-rerun.txt
94	0	docs/evidence/0009b-probe/after-tree.txt
94	0	docs/evidence/0009b-probe/before-20ff43f.txt
657	0	docs/evidence/0009b-probe/probe-after.go.txt
657	0	docs/evidence/0009b-probe/probe-before.go.txt
699	0	docs/evidence/0009b-source-binding.md
117	16	docs/goals/0009b-source-binding.md
2	2	docs/goals/README.md
1	1	docs/goals/archive/0002-claude-to-codex-continuation.md
1	1	docs/goals/archive/0003-codex-to-claude-continuation.md
6	6	docs/goals/{ => archive}/0009a-native-oracle.md
67	8	docs/plans/0009-decomposition.md
1	1	docs/plans/0009a-native-oracle-v3.md
1	1	docs/plans/0009a-native-oracle.md
165	8	docs/plans/0009b-source-binding.md
```

## 6. The gate

`python3 scripts/gate.py`, run alone on this tree (the increment uncommitted), exit code `0` — the
transcript verbatim (12 lines; the gate's own elisions are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3625 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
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
Ran 3 tests in 0.049s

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

Re-run at the fix stage's second round (2026-12-03, review round 2), on the settled tree — the five
accepted findings applied, the re-derived probe evidence and this refresh's edits in place — exit code `0`,
`GATE: PASS`, the transcript verbatim (12 lines; the gate's own elisions are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.983s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5790 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 13 row(s) verified
  PASS     secrets     no leaks found in 268 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the apply-stage re-run quotes repeats verbatim, apart from the selftest's duration, the
`citations` row count (13: the T1a row was renamed and the T2b row added) and the secrets scan's file count
(the two new citations-bearing edits); `gofmt` counts the same tracked files and the parity walk the same
git-visible set as the apply-stage re-run.

Re-run at the fix stage's third round (2026-12-03, review round 3), on the settled tree — the five
accepted findings applied, the re-derived probe evidence, the two new citations rows and this refresh's
edits in place — exit code `0`, `GATE: PASS`, the transcript verbatim (12 lines; the gate's own elisions
are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.453s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5790 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 15 row(s) verified
  PASS     secrets     no leaks found in 268 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the second-round re-run quotes repeats verbatim, apart from the selftest's duration, the
`citations` row count (15: the T2c and T5b rows added) and the secrets scan's file count (unchanged at 268:
this round added no file the scan counts); `gofmt` counts the same tracked files and the parity walk the
same git-visible set.

Re-run at the fix stage's fourth round (2026-12-03, review round 4), on the settled tree — the four
accepted findings applied, the re-derived probe evidence, the two new citations rows and this refresh's
edits in place — exit code `0`, `GATE: PASS`, the transcript verbatim (12 lines; the gate's own elisions
are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.509s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5790 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 17 row(s) verified
  PASS     secrets     no leaks found in 268 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the third-round re-run quotes repeats verbatim, apart from the selftest's duration and the
`citations` row count (17: the T7d and D2-limit rows added); `gofmt` counts the same tracked files, the
parity walk the same git-visible set and the secrets scan the same file count.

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
- **Scratch is not evidence.** The before arm's worktree (`/tmp/ccc-0009b-before`) and the mutation
  copies/patches (`/tmp/…`, round 4's under `/tmp/probe-before-final.go` and the copied probe file in the
  before worktree) are host scratch: the retained probe
  copies and outputs above are the parts of them this record depends on, and the tree carries no scratch
  plan.
