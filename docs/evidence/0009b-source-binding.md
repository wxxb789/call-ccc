# Evidence — 0009b (source binding and route isolation), established-only re-cut

Increment branch `feat/0009b-source-binding` at base `20ff43f7747eadc24dae165872591dfaecce83dd`; the
increment is **uncommitted** by instruction (the operator does the mechanical git work). Contract:
[`docs/goals/0009b-source-binding.md`](../goals/archive/0009b-source-binding.md) (re-cut 2026-12-03, the operator
ruling the dispatch carried); plan: [`docs/plans/0009b-source-binding.md`](../plans/0009b-source-binding.md);
citations: [`0009b-citations.tsv`](0009b-citations.tsv). Host `linux x64`, Go `1.27.4` (the gate's own line
names it), Python `3.15.2`, the carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`
(`v0.47.0-181-g83195c8a`). Output is quoted verbatim; where a run's line is quoted in part, the cut is
marked `…[this record's elision]`. Output that names the builder's home or repository root is rewritten to
`<home>` and `<repo>` (the rewrite the earlier evidence records use); the `/tmp/…` scratch paths named
below are the host's, not the tree's.

## 1. What the increment changed

- **`ccc/internal/ccc/binding.go` (new, 360 lines)** — the seam's bound source representation:
  `claudeCodeProvider` (the one characterized label, taken from the inherited registry) and
  `transcriptRead` (the provenance a carried reader's own read states, `Fidelity.ReadFrom` "source": an
  archive projection or a document stating none establishes nothing);
  `claudeEnvelopeSubtypes` (the carried reader's own `source_subtype` values for the rows it repackages
  from an IDE-context envelope); the handles `recordHandle`/`resultHandle` (opaque occurrences: each is
  the token `keepAll` allocated for exactly one surfaced record or result, and a query answers only where
  the very token is the one the binding's own snapshot slot holds — pointer identity, never a field
  value, so a token a consumer constructs for an occurrence it was not handed is answered not-held, and
  no process-global name exists to reconstruct an accepted one); `callOccurrence{MessageID, Call}`;
  `resultFacts{Call, Linked, Status, Stated}`; `recordFacts{Identity, Attributed, OnLine, OnLineKnown}`;
  `boundRecord{id, message, facts, results}`; `boundResult{occurrence, facts}`;
  `sourceBinding{characterized, document, records, results}` and its writer surface `boundSource` — the
  interface a route's conversion entry names, exposing the ordered minted handle set (`recordHandles`,
  the entry a consumer with no handle yet has, from which every occurrence is reachable) beside the five
  handle-keyed queries and nothing of the backing state; and the pass
  `keepAll(conversation) sourceBinding`, which freezes an immutable snapshot of the document the read
  returned — every message's own slices copied (`frozenConversation`/`frozenRecord`), each bound record's
  message frozen into its own slices beside the document's (a write into one slot's result cannot move the
  document another answer reads from), the branch verdict
  copied by value — mints one occurrence per record and per result for **every** source, and (for the
  characterized read only) materialises the read's own answers once: the identity the read attributed to
  each record occurrence (a recorded uuid that exactly one record the read surfaced names, not a
  repackaged envelope row), whether the read selected that record on the source's own line (never a
  deferred attachment it splices in afterwards, `claudeDeferredAttachment`), and a per-result answer (the
  call occurrence a unique carried call names, and the word the result's own status field states),
  answered by the queries `record`, `occurrenceIdentity`, `onSourceLine` and `result` — every one of them
  keyed by a handle the snapshot minted, never by a `Message`/`ToolResult` value and never by a digest of
  one, with `binding_test.go`'s compile-time interface assertion binding those method names — and the
  enumeration entry — to their handle-shaped signatures. `snapshot()` answers the frozen document the
  writers lower from; it, `recordHandles()` and `record()` each
  return values detached from the snapshot's own, so a consumer that edits what it was handed cannot move
  the snapshot under another handle. No query recomputes a cross-record fact over the document it is
  asked against, no answer is keyed by a position in the message slice, and mutating the read document
  after the pass moves nothing (D2c). The
  identity rule's scope — exactly the records the read surfaced — is a declared limit, not an assumption:
  the source's own entry inventory is not something the read states, and the boundary pair that proves no
  ccc-side rule can separate the two reads is pinned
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
  `Continue`, the production route boundary `convertWithBinding` (the keep-all pass's product handed to
  `route.Convert` as the writer's whole input — no raw conversation reaches a writer — the seam
  `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter` observes), `readForConversion`'s exact
  provenance classification (the document's own fidelity statement, read without trimming, is the one
  answer the report, the boundary checks and the binding all compare against), and
  `resetReader`, which reads a typed-nil `*SourceReader` as the unset spelling it meant while the option
  was a `*SourceReader` (the control's own arm).
- **`ccc/internal/ccc/targets.go`** — `targetRoute.ReferenceSource` (the Codex route carries
  `claudeCodeProvider`), `Convert` takes the binding through its writer surface (`func(bound boundSource,
  in targetConvertInput)`), and the per-route conversion entries moved out of the
  table into each target file: `convertToCodexTarget`, `convertToClaudeTarget`, `convertToPiTarget`,
  `convertToOMPTarget`, `convertToOpenCodeTarget` — each lowers from `bound.snapshot()` (the route
  tables' entries are those moves, verbatim, plus the one-line input change).
- **`ccc/internal/ccc/route_shared.go`** — the pre-existing line-walk is renamed and re-typed as the named
  thing it is: `inactiveSourceRecords` → `loweredLine` returning `unflaggedLoweredLine` (D2b), consumed by
  `codex_target.go:442`, `opencode_target.go:597` and `selectedLeafRefusal` (`route_shared.go:633`); no
  behaviour changes (D1's receipts).
- **`ccc/cmd/ccc/main.go`** — `--select`/`--strict-selection` registered and presence-tracked through
  `flags.Visit`, `CheckSelectionRequest` asked **before** `readConfiguration`, the `newContinueReader` seam,
  `takesValue`, and the usage text of both surfaces.
- **Tests (new)** — `ccc/internal/ccc/binding_test.go` (1017 lines; T2–T6, T9, T10, T2c, T5b, the archive
  provenance pin, the compile-time handle assertion, the reconstructed-token pin
  (`TestBindingRefusesReconstructedOccurrenceTokens`), the backing-state coherence arms, and the
  declared-limit boundary pair), `ccc/internal/ccc/selection_gate_test.go`
  (161 lines; the core refusal and its no-flag control, the typed-nil reader arm, the route-table
  reference-pair pin, and the core refusal's own nonexistent-binary pin beside the CLI matrices'),
  `ccc/internal/ccc/keepall_compare_test.go` (1473 lines; the explicit per-route
  schemas with each slot's identity kind, the kind-keyed correspondence that canonicalises both runs
  under one alias mapping and refuses their disagreement, its sensitivity case T1a (the cross-kind
  dangling-parent arms, Claude's and the Pi family's),
  the framing case T1c, the schema-coverage case
  T1d and the receipts case T1b, and the skipped-by-default probe),
  `ccc/internal/ccc/continue_test.go`'s `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter` (the
  production boundary's observation seam: the instrumented route walks the handed binding's ordered
  record handles, each record's facts and each attached result's facts through the `boundSource` surface
  alone, with no reach into the concrete binding, edits the read's document after the pass and requires
  the writer's bytes unmoved -- a leak turns the comparison red or makes it refuse, and both are the
  writer having moved) beside `TestContinueWithHandsThePassProductToTheRouteWriter` (the production
  entry's own crossing: `continueWith` hands its route writer the pass's binding, a raw conversation or
  an unminted copy answers no handle set and turns it red) beside
  `TestContinueReportsTheReadsOwnProvenance` (the read->report provenance
  pin: the document's own fidelity statement classifies the conversion report, the classification is
  exact -- a padded spelling is refused beside the unstated one -- an archive projection
  measures no file, and an unstated provenance is refused by name),
  `ccc/cmd/ccc/selection_route_test.go` (233 lines; T7a/T7b, T8, both matrices pinning the nonexistent
  target binary so a bypassed refusal fails offline).
- **Documents** — the goal file replaced by the re-cut text; the plan, `docs/plans/0009-decomposition.md` and
  `docs/decisions/OPEN-QUESTIONS.md` (`Q-0009b-01`, `Q-0009b-02`) landed from the accepted prep branch;
  `docs/goals/README.md`'s 0009b row and the 0009a archive move the fix lane carried
  (`docs/goals/archive/0009a-native-oracle.md`, the three retargeted `0009a` links —
  `docs/plans/0009a-native-oracle.md`, `docs/plans/0009a-native-oracle-v3.md` and
  `docs/evidence/0009a-native-oracle-v3.md` — and `0009a-citations.tsv`'s header edit); `AGENTS.md`'s three
  bullets — the established-only rule (line 289, whose round-5 edit states the read's own provenance and
  the snapshot-as-writer's-input rule), the named-and-separate lowering (line 319), and the
  re-measured review bound (line 329), the first also stating the handle-keyed seam and the
  surfaced-document scope. This record, the manifest, and the probe receipts in §2.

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

**Fix-stage refresh (2026-12-03, the contract-closure round).** The operator ruled the re-cut to an
**established-only binding scoped to the surfaced document** (the dispatch's ruling section), and this
round is its implementation against the review head `1637b5a3`. The binding's occurrence identity is
**structural**: `keepAll` freezes an immutable snapshot of the records the read surfaced and mints a
handle per record and per result (`recordHandle`/`resultHandle`, opaque, under a monotonic binding
serial); every query (`record`, `occurrenceIdentity`, `onSourceLine`, `result`) takes such a handle, never
a `Message`/`ToolResult` value and never a digest of one, and `binding_test.go`'s compile-time interface
assertion binds the method names to handle parameters — so a caller-constructed copy, a replacement, a
duplicated equal-valued record, a reordered slice and a different read are not the bound object and cannot
inherit its answers (the record-value fingerprinting of the previous round is deleted, not patched). The
D1 comparator's key-name heuristics are deleted too and replaced by an **explicit `(definition,
reference)` schema per route** for the five targets, a **framing requirement** (exactly one JSON object
per record line, or per OpenCode document), and a schema-coverage test; the production route boundary is
extracted as `convertWithBinding` and observed by `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter`,
so substituting an empty binding there turns a gate test red. The goal file's D2 now says the **surfaced
document**, its declared limits carry the pre-projection raw-transcript ambiguity of the carried Claude
parser (pruned same-uuid siblings, chunk merges, lineage trims), and D2c states the handle rule; the plan's
T5/T6/T9 are restated over the surfaced document and T10 names the unforgeable-handle obligation. The
probe receipts are re-derived on both arms with the substituted copy (one line: `convertWithBinding` →
the base's `route.Convert`), and the duplicated probe source copies
(`probe-before.go.txt`/`probe-after.go.txt`) are dropped — the gate-run test is the comparator's single
source. Every number those edits move is re-derived here: §1's per-file sizes; §2's procedure, retained
outputs and hashes; §2.1's comparator text and mutation receipts; §3's table and mechanism; §5's numstat;
and §6's re-run.

**Fix-stage refresh (2026-12-03, review round 5).** The fix stage applied the review round's five
accepted findings against head `5e2cebec8ee05fb4b6141a2d76ec335a9962da19`. The keep-all snapshot is now
the **writer's whole input**: `targetRoute.Convert` takes the binding and nothing else, each of the five
conversion entries lowers from `bound.snapshot()`, and `convertWithBinding` hands `route.Convert` the
pass's product — `route.Convert(keepAll(conversation), in)`, with no second, mutable copy of the document
in the signature — so a document edited after the pass cannot move the bytes a conversion writes, and the
binding mints records (and result handles) for **every** source, with a dialect this increment does not
characterize answering unestablished rather than being dropped. The binding's accessors each return
values detached from the snapshot (`record` copies the message's slices and its result handles,
`snapshot` copies the document), so a consumer that replaces a `ToolResults` entry or a result handle on
what it was handed can no longer move the snapshot under another handle. Established facts are gated on
the read's **own provenance**: `characterized` requires `Fidelity.ReadFrom == "source"`, so an archive
projection of the same session — whose pairing and carrier removal can move a fact the transcript read
withheld — establishes no identity, membership, link or status (`TestBindingWithholdsAnArchiveReadsFacts`,
whose source arm shows the same identifiers established, so the gate and not an empty projection is what
withholds them). The D1 comparator's identifier correspondence is **one-to-one or refused**:
`keepAllAliases.register` records a conflict when one run's minted value would pair with two of the
other's (or the reverse) and `keepAllCanonicalForm` returns the refusal rather than collapsing two
distinct identities onto one alias — the round's shape, two first-run uuids paired with one rerun uuid,
used to canonicalise a child hanging off either parent to the same bytes; the regression pins the
refusal. The comparator's **framing is validated before canonicalisation**: a blank line standing in for
a record, a transcript that does not end at a line feed (the receipt case the round measured, the final
feed moved into a blank line), and a `null` record or document are all refused rather than digested as
the clean transcript. The mutation sweep was re-run on the settled tree (§2.1, §3), every quoted receipt
re-located to the post-edit files; the sweep exposed one masking: the round's own receipt cases were
refused by *either* framing rule alone (with the blank-line refusal dropped, the final-line-feed check
still refused the moved-feed case, and with the final-line-feed refusal dropped, the chopped line failed
to parse and the blank-line check still refused it), so one rule could be removed without its named case
turning red — a rule that survives its mutation is unpinned — and a **final line feed replaced by a
space** reframed case was added, which only the final-line-feed rule refuses: the final-LF mutation now
turns red on it (`keepall_compare_test.go:962`), while the blank-line mutation turns red on the
trailing-blank-line case (`:965`).
Every number those edits move is re-derived here: §1's per-file sizes; §2's procedure (the substitution
now stands at the settled file's line 583), both arms re-run (90 `PROBE-` lines each, all diffs rc=0,
the retained outputs' `PROBE-` lines unchanged); §2.1's comparator text and mutation receipts; §3's
table; §5's numstat; §6's re-run; and §7's disclosure.

**Fix-stage refresh (2026-12-03, review round 6).** The fix stage applied the review round's four
accepted findings against head `ed311a81c08fac8cff0d8f9a1500c2fbeb1dc8e0`. The handle types became
**opaque occurrence tokens**: `recordHandle`/`resultHandle` carry the `*recordOccurrence`/
`*resultOccurrence` node `keepAll` allocated (`boundResult{occurrence, facts}` holds each result slot's
token), a query answers only where the token is the very one its slot holds — pointer identity, checked
against the snapshot's own slot — and the process-global binding serial is deleted, so a token a
consumer constructs for an occurrence it was not handed is answered not-held
(`TestBindingRefusesReconstructedOccurrenceTokens`, whose mutation — the minted-token check dropped —
turns it and the cross-read pin red; §3's T10 rows). The D1 comparator now **canonicalises both runs
under the one correspondence and requires them to agree byte for byte before a receipt is emitted**, and
the canonical form is **the run's own bytes with exactly the minted identifier literals replaced**:
`keepAllRewriteIdentifierBytes` locates each schema-slot literal from the decoder's own offsets, decoded
maps survive only for framing validation, identifier collection and the coverage case, and whitespace,
member order, number literals and the OMP title slot's width travel into the receipt verbatim (§2.1) —
the receipt can no longer accept a byte change outside the identifier spans, nor a rerun whose parent
edges disagree with the target's. The non-Claude arm of T6 now states the reader's own provenance, so
only the provider guard leaves that dialect uncharacterized — dropping the guard turns the arm red, the
round's third finding — and the byte preservation, both-run agreement and `UseNumber` rules each have
their executed mutation (§2.1, §3). The framing case gained two refusal-requiring arms (a blank line
between terminated records, a final record no line feed terminates) because byte preservation alone
would let a skip-through or drop-the-check mutation pass the digest arms; the comparator's mutation sweep
was re-run in full on the settled tree, including a mutation that drops every parent reference from the
form to prove the changed-parent-edge arm can fail (§2.1). Every number these edits move is re-derived
here: §1's per-file sizes; §2's procedure (the substitution now stands at the settled file's line 680),
both arms re-run (90 `PROBE-` lines each, all diffs rc=0, receipts re-derived under the fresh
comparator); §2.1's comparator text and mutation receipts; §3's table; §5's numstat; §6's re-run; and
§7's disclosure.

**Fix-stage refresh (2026-12-04, review round 7).** The fix stage applied the review round's four
accepted findings against head `94432025782637da337d9e812a2eafa50718b327`. The conversion's reported
provenance is now the **document's own fidelity statement**, never the reader's success
(`readForConversion`): a caller-supplied reader that answers an archive projection reports
`read_from: archive` in agreement with its fidelity block, the boundary pass and the source comparison
measure no file, and a document stating neither of the two provenances this build reports is refused by
name (`TestContinueReportsTheReadsOwnProvenance`; the reverted classification turns the report, the
boundary and the comparison red — `continue_test.go:1039`/`:1046`/`:1050`/`:1053` — and the
empty-provenance mutation turns the refusal arm red at `:1067`). The D1 comparator's Codex schema now
**separates the call's definition from its output's reference**: each `payload.call_id` pattern is
selected by the record's own `payload.type` (`keepAllSchemaForRecord`), so a `function_call_output`'s
value never mints an alias and a differing dangling output reference stays a difference — disabling the
kind filter turns the new arm red (`keepall_compare_test.go:1072`, §2.1), and selecting the definition by
the output's kind breaks the minted-call control (`:1062`). The binding's handles now **carry the
snapshot slot in the handle value** (`recordHandle`/`resultHandle{occurrence, index}`) and read nothing
through the token pointer, so a consumer writing through a token it was handed cannot invalidate a handle
the snapshot minted (the record query's slot reverted to the token's index turns
`binding_test.go:872` red, §3); the reconstruction pin now constructs the strongest token — the minted
slot's own index beside a fresh occurrence — and still answers not-held (`:271`/`:285`). The typed-nil
reader-arm test pins `missingTargetBinary`, so the offline case no longer probes a host `codex` (measured
with a stub `codex` first on `PATH`: the unpinned arm executes it — the stub's marker receipt — while the
pinned arm does not). The D1 measurement was re-derived in full: the before worktree carries the settled
probe file (the one-line substitution now at its line 778, §2's diff above), both arms re-ran with all 90
`PROBE-` lines byte-identical to each other and to the retained outputs (`cross-revision rc=0`,
`rerun rc=0`), and `keepAllBeforeArmReceipts` is unchanged — this round's comparator edits move no
receipt. Every number those edits move is re-derived here: §1's per-file sizes and this round's new pin;
§2's substitution line; §2.1's and §3's quoted receipt numbers (re-located to the current failing
lines); §3's two new rows; and §6's re-run.

**Fix-stage refresh (2026-12-04, review round 8).** The fix stage applied the review round's three
accepted findings against head `b750ca1bbfebe88ae9f077a3f3cba74abddcd0ca`. The D1 comparator's
identifier correspondence is now **keyed by identity kind beside the value**: every schema slot declares
the kind of identity it defines or references (`keepAllJSONPattern.identity`), a definition registers
under its own kind, and a reference resolves only through a definition of its own kind — so a dangling
parent whose spelling happens to equal the run's own session id is not the session it appears to name,
and stays a difference. The new cross-kind arm pins it (`keepall_compare_test.go:985`); dropping the kind
from the keys — the pre-fix shape — turns it red (`:986` under the mutation's own added line, the two
runs' parents canonicalising to the session's alias, `6043bb5c…`; §2.1). The binding's provenance gate
and the report now make the **same exact comparison** of the document's fidelity: `readForConversion`
classifies `Fidelity.ReadFrom` without trimming (`continue.go:970`), so a padded spelling is neither of
the two provenances this build reports and stops the run by name, rather than being reported as a source
read the binding then withholds every fact of. The padded arm pins it (`continue_test.go:1083`);
reintroducing the trim turns it red (§3). The selection refusal's two CLI matrices pin a **nonexistent
target binary** (`selection_route_test.go:114`/`:186`), so a bypassed refusal fails offline: measured
with a stub `codex` first on `PATH`, the unpinned matrix arm under the `CheckSelectionRequest`-answers-
`nil` mutation executed the stub (its marker receipt, `codex 9.9.9-stub`), while the pinned arm under the
same mutation executed nothing — the stub's marker absent — and the full 1620-subtest matrix failed in
9.114 s with the host harnesses untouched (§4). The core's own refusal pin carries the same field
(`selection_gate_test.go`'s `opts.TargetBinary = missingTargetBinary`): its unpinned arm executed the
stub eight times under the same mutation where the pinned one executed nothing, both measured beside the
matrix's receipts (§4). The D1 measurement was re-derived in full: the before
worktree carries the settled probe file with the one-line substitution now at its line 778 (§2's diff),
both arms re-ran with all 90 `PROBE-` lines byte-identical to each other and to the retained outputs
(`cross-revision rc=0`, `rerun rc=0`, and the fresh after run against the retained output
`vs-retained rc=0`), and `keepAllBeforeArmReceipts` is unchanged — this round's comparator edits move no
receipt. The comparator's **whole mutation sweep was re-run on the settled tree** — the alias-keying
rules the refactor touched and every other rule's receipt, each re-located to the current failing line
(§2.1) — and the provenance rules' mutations re-ran with their receipts (§3), as did the refusal
surface's (T7a's stub measurement beside T7d's cleared/moved designation and T8's dropped increment,
§4). Every number those edits
move is re-derived here: §1's per-file sizes; §2's substitution line; §2.1's quoted receipts and the
alias-keying text; §3's D2 conversion-provenance row and its new exact-classification row; §4's matrix
mutation receipt; §5's numstat; §6's re-run; and §7's scratch.

**Fix-stage refresh (2026-12-04, review round 9).** The fix stage applied the review round's two
accepted findings against head `381f510981a0909975a9c81f39b3d8d8a67ee7c3`. The T9 handle-detachment
assertion now compares the record query's returned result handle against **the minted handle captured
before the consumer's overwrite** (`mintedResultHandle`): the pre-fix comparison read
`toolBinding.records[…].results[0]`, which under the very mutation it claims to catch — the result-handle
slice copy dropped from `record` — is the same zeroed element the returned slice aliases, so it passed;
the mutation now turns the arm red (`binding_test.go:901: a consumer replacing a result handle on the
record it was returned moved the snapshot's own handles: [{occurrence:<nil> index:0}]`, §3), and the full
detach beside it stays red at `:897`/`:901`. The bounds checks in `record` and `result` now compare the
handle's `uint32` index **without narrowing** (`uint64(id.index) >= uint64(len(…))`,
`binding.go:280`/`:321`): the pre-fix `int(id.index) >= len(…)` maps indexes at `1<<31` and above onto
negative ints on a 32-bit build (there `int(uint32(0xffffffff)) == -1 >= 13` is false), letting an
out-of-range handle past the check to panic in the slice access. The reconstructed-token pin gained the
out-of-range arms for both handle types — the last `uint32` index and the first slot past each snapshot —
so a handle the snapshot did not mint is answered not-held for every index the slot does not hold. Two
receipt classes for the check: the **`>=` boundary** is pinned on this host (the `>=`→`>` mutation panics
the first-past-end record arm at `binding_test.go:306: index out of range [13] with length 13`); the
**narrowing itself** is host-blind (amd64's `int(uint32)` is lossless, so the narrowed shape stays green —
the `m3-narrowed-host-blind.log` receipt) and is executed under `GOARCH=386` on a scratch program
carrying the exact two expressions, because the carried tree does not compile for 386
(`agentsview/internal/parser/codex_index_change_time_linux.go:15: cannot use stat.Ctim.Sec *
1_000_000_000 + stat.Ctim.Nsec (value of type int32) as int64 value in return statement` and
`copilot.go:524: undefined: sqlite3.Error`): there `old-narrowed: not refused; the slice access panicked:
runtime error: index out of range [18446744073709551615] with length 13` beside `new-widened: refused
(answered not-held)` (§3). Every number those edits move is re-derived here: §1's per-file sizes; §3's
receipts below the insertion (re-located; the rules' code is unchanged this round), the D2c
returned-values row and the new out-of-range row; §5's numstat; §6's re-run; and §7's scratch.

**Fix-stage refresh (2026-12-04, review round 10).** The fix stage applied the review round's two
accepted findings against head `d8c9d9aa8969dbdb6c4fe81a3245aa4342380a81`. The D1 comparator's
Pi-family schema now **separates the session header's identity from the tree entries' identity**: the
header line's own `id` (`pi_target.go`'s `piSessionHeader`) takes the `session` kind, selected by the
record's own `type` (`piEntrySession`), so a `parentId` spelled like each run's own header id is dangling
and never resolves through the header pair. The pre-fix schema classified every top-level `id` — the
header included — as an entry definition, so two runs whose dangling parents named their own header ids
canonicalised onto one alias and emitted a matching receipt; the new negative arms pin both routes the
family writes (Pi and OMP) beside two controls (a parent naming each run's own minted entry, and one
naming a recorded entry both runs agree on), and dropping the header's own kind turns both red
(`keepall_compare_test.go:1014`, §2.1). The route boundary is now the **`boundSource` interface**:
`targetRoute.Convert` and the five conversion entries declare `func(bound boundSource, …)`, so a writer
receives the binding through its five queries — each answering a value detached from the binding's state
(a fresh snapshot copy, a fresh record copy, a value-type fact, opaque handles), with round 11's ordered
handle set beside them (below) — and the concrete `sourceBinding`
is no longer the declared writer surface: a conversion entry reverted to naming it fails to compile at
the route table (`targets.go:484`, §3). Behind the interface the backing state is **no longer aliased
across answers**: each bound record's message is frozen into its own slices at the pass (`frozenRecord`),
so a write into `records[i].message.ToolResults[0]` — the write a route could reach only by naming the
concrete binding — moves neither the next `snapshot()` nor the read's facts for that slot; the new arms
in `TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache` pin it beside the returned-copy
detachment (dropping the per-record freeze turns the slot arm red at `binding_test.go:919`, and returning
the backing document from `snapshot` turns the copy arm red at `:933`, §3). The D1 measurement was
re-derived in full under the settled comparator: the before worktree carries the settled probe file with
the one-line substitution now at its line 782 (§2's diff), both arms re-ran with all 90 `PROBE-` lines
byte-identical to each other and to the retained outputs (`cross-revision rc=0`, `vs-retained rc=0`,
`rerun rc=0`), and `keepAllBeforeArmReceipts` is unchanged — this round's comparator edit moves no
receipt. Every number those edits move is re-derived here: §1's per-file sizes; §2's substitution line;
§2.1's schema text and new mutation receipt; §3's two new rows; §5's numstat; §6's re-run; and §7's
scratch.

**Fix-stage refresh (2026-12-04, review round 11).** The fix stage applied the review round's one
accepted finding against head `3e46f4731a88861a62da63de3ad855e078e78e6d`: the writer surface could not
obtain the handles it needs. `snapshot()` answered a document with no handles and every other
`boundSource` method took a handle as input, so a consumer handed only the surface could not ask even
whether the first record was on the source line, or reach the results attached to a record — and the seam
test passed by asserting the concrete `sourceBinding` and indexing `handed.records[1]`, which proved the
facts existed behind the boundary rather than being usable through it. The surface now exposes
`recordHandles()` — the snapshot's own ordered handle set, a fresh slice on every call, from which a
record's facts (`record`, `occurrenceIdentity`, `onSourceLine`) and each attached result's facts
(`record().results` → `result`) are reachable — and the seam test uses the interface alone: no
`sourceBinding` assertion and no backing-slice reach, the ordered set checked against the read's own
records handle by handle, the result walk over the crafted transcript's recorded call and errored result
(constructed by `craftedClaudeToolCallEntry`/`craftedClaudeToolResultEntry`), and a consumer's edit to
the returned set proven not to move the binding's own. The close-out sweep re-measured every rule the
seam surface claims, one executed mutation per rule (§3), and found one unpinned: the production entry
itself. Reverting `continueWith`'s call to a `route.Convert` over an unminted
`sourceBinding{document: conversation}` left the whole suite green, so the seam test's own claim that the
crossing is what "the conversion entry continueWith calls" does was a static argument;
`TestContinueWithHandsThePassProductToTheRouteWriter` now drives `continueWith` with an instrumented
route and turns that mutation red (`continue_test.go:2735`, §3). The compile-time assertion's mutation
(class `occurrenceIdentity` renamed) is reported the same round: `go vet ./internal/ccc/` fails with
`cannot use sourceBinding{} … (missing method occurrenceIdentity)`. Every number those edits move is
re-derived here: §1's per-file sizes and test descriptions; §3's re-measured seam receipts and three new
rows; §5's numstat; §6's re-run; and the citations row.

## 2. D1 — the keep-all conversion is byte-identical on every route

The probe is `ccc/internal/ccc/keepall_compare_test.go`'s `TestZZProbe0009b` (run only when
`CCC_0009B_PROBE=1`, so the gate's `test` step never pays for it), and that file is the comparator's
single committed source: the retired `probe-before.go.txt`/`probe-after.go.txt` copies (a full second and
third copy of the test in evidence) are deleted. The before arm is a detached worktree of the base
revision (`/tmp/ccc-0009b-before`, `20ff43f`) carrying the **same file one line changed** — the base
`Convert` signature, which has no binding parameter, for this tree's production route boundary:

```
$ diff /tmp/ccc-0009b-before/ccc/internal/ccc/keepall_compare_test.go ccc/internal/ccc/keepall_compare_test.go
782c782
< 	return route.Convert(conversation, targetConvertInput{
---
> 	return convertWithBinding(route, conversation, targetConvertInput{
```

Both arms ran the same command, each in its own tree:

```
$ cd <tree>/ccc && CCC_0009B_PROBE=1 go test -count=1 -tags fts5 -run '^TestZZProbe0009b$' -v ./internal/ccc/
```

with the outputs retained beside this record: [`0009b-probe/before-20ff43f.txt`](0009b-probe/before-20ff43f.txt)
(sha256 `8413c09b5d3b85764d20e62a0f99a6acd47b4bff8011957cabf4b04b7fa4c770`),
[`0009b-probe/after-tree.txt`](0009b-probe/after-tree.txt) (sha256
`5ed99a364f956f98156f6400641b589c7e9bcaf0a5800ef4032cde98d56ff808`) and
[`0009b-probe/after-tree-rerun.txt`](0009b-probe/after-tree-rerun.txt) (sha256
`a8c3e9efae9e318788fc4bff185cb64c2d39e21264ee9fcad8d6b8cd1a924897`). Each output holds 30 receipts
(5 target routes × 3 committed fixtures + 3 synthetic documents) plus 30 carried-record lines and 30
loss lines — 90 `PROBE-` lines; the verdict is the receipts:

```
$ diff <(grep -E '^PROBE-' before-20ff43f.txt) <(grep -E '^PROBE-' after-tree.txt); echo "cross-revision rc=$?"
cross-revision rc=0
$ diff <(grep -E '^PROBE-' after-tree.txt) <(grep -E '^PROBE-' after-tree-rerun.txt); echo "rerun rc=$?"
rerun rc=0
```

so on every route the keep-all conversion's bytes canonicalise exactly as the base revision's direct
conversion did: *keep-all is byte-identical on every route* (D1), and the rerun on the settled tree puts
the same bytes behind both. The three retained outputs are byte-identical in their 90 `PROBE-` lines; the
only lines on which they differ at all are the framework's two duration lines (the test's own PASS
duration and the package's elapsed time), so every receipt — and the before arm's and after arm's receipts
this time — is byte-identical, the fresh comparator included. Re-run at the round-5 fix stage on the
settled tree (the fresh comparator: the one-to-one refusal and the strict framing), both arms again
`rc=0` with 90 `PROBE-` lines each:

```
$ diff <(grep -E '^PROBE-' /tmp/probe5/before-final.txt) <(grep -E '^PROBE-' /tmp/probe5/after-final.txt); echo "cross-revision rc=$?"
cross-revision rc=0
$ diff <(grep -E '^PROBE-' /tmp/probe5/after-final.txt) <(grep -E '^PROBE-' after-tree.txt); echo "vs-retained rc=$?"
vs-retained rc=0
```

so the round's comparator edits leave every receipt (and the retained outputs) exactly where they were:
the settled comparator refuses none of the writers' own bytes, accepts every definition/reference
correspondence as one-to-one, and digests the same forms.

**Re-derived at the round-6 fix stage.** The comparator's canonical form changed (byte-preserving, both
runs under one correspondence; §2.1), so every receipt moved: the before arm was re-run on the same
worktree carrying the settled file's one-line substitution (now standing at its line 778, the diff
above),
the constants in `keepAllBeforeArmReceipts` are exactly that run's `PROBE-CANON` digests, and this tree's
arm plus its rerun were re-run after the last edit to the file — all three outputs held beside this
record are those runs, with 90 `PROBE-` lines each and both diffs `rc=0` (the commands above; the
`after-tree.txt` outputs are byte-identical in their 90 `PROBE-` lines, the two duration lines apart).
The settled comparator still refuses none of the writers' own bytes and finds every minted
correspondence one-to-one; the fresh digests differ from the round-5 ones only because the form they
canonicalise is the writer's own bytes now.

### 2.1 the comparison is structural, and normalises only what the writer mints

Each route's target bytes decode to records (a JSONL transcript line by line; the OpenCode import document
as one object, since it is one document, not a line per record), and each line — and the document — must
hold **exactly one non-null JSON object with nothing after it**: a trailing second value is malformed
framing that a single `Decode` would silently leave unread, a `null` decodes into a map as a nil map
without an error, so both are refused and a receipt cannot certify the first value while the line holds
two. The framing is validated before anything else: every record line must be terminated by a line feed
(the transcript ends at one, and no line may be blank), so moving the final line feed into a blank line
between records, replacing it with a space, or dropping it altogether is a framing difference rather than
a digest of the clean transcript. Numbers are kept as their own literals (`json.Decoder.UseNumber`) so a
literal outside float64's range — a legitimate tool argument the byte form carries verbatim — is accepted
rather than refused as malformed framing. The canonical form is decided against a **second conversion of
the same input** (`keepAllCanonicalForm` takes both runs) and against each route's **explicit
`(definition, reference)` schema** for the five targets (`keepAllSchemas`): a non-empty string standing in
a definition slot (a Claude `sessionId`/`uuid`/`message.id`/tool-use block `id`; a Codex
`payload.id`/`turn_id`/`call_id`; a Pi/OMP entry `id` or block `id`, and the session header's own `id`
under the separate `session` kind its record's `type` selects; an OpenCode `info.id` or
message/part `id`) that differs between the two runs is an identifier the writer minted fresh; a reference
slot (a Claude `parentUuid`/`tool_use_id`; a Pi/OMP `parentId`/`firstKeptEntryId`/`toolCallId`) names a
minted definition of the reference's own identity kind and never mints itself — the correspondence is
keyed by `(identity kind, value)`, so `parentUuid` resolves the record-uuid kind and a dangling parent
spelled like the run's own `sessionId` stays verbatim rather than resolving through the session alias;
the same rule on the Pi family's header (`parentId` is entry-keyed, the header's `id` session-keyed, so a
dangling parent spelled like each run's own header id stays verbatim too).
The form itself is **the run's own bytes with exactly those
minted literals replaced**: `keepAllRewriteIdentifierBytes` walks the decoder's tokens, locates each
schema-slot string literal's raw span from the decoder's own offsets (an object key is not a value), and
substitutes whichever value the correspondence minted for *that run's side* — its positional alias,
assigned in deterministic first-appearance order — splicing every other byte through untouched.
Whitespace, member order, framing, number literals and the complement of the schema's spans therefore
travel into the receipt verbatim, so a change there is a form difference; the decoded trees survive only
for framing validation, identifier collection and the coverage case. A value the two runs agree on stays
verbatim, and a member whose name merely looks like an identifier mints nothing and stays verbatim. Both
runs are canonicalised under the one correspondence and **must agree byte for byte before a receipt is
emitted**: a parent reference that differs between the two runs of one conversion is not a minted identity
but a nondeterministic conversion, refused rather than digested as the first run's alone — so a rerun whose
child hangs off a different minted parent than the target's cannot hide behind the first artifact's digest.
The correspondence must be **one-to-one** (`keepAllAliases.register`): a second first-run value paired
with an already-paired rerun value, or the reverse, is recorded as a conflict and `keepAllCanonicalForm`
returns the refusal instead of mapping two distinct identities onto one alias — a collapse under which a
child hanging off either of two distinct parents would canonicalise to the same bytes. An alias is
reserved out of the preserved values'
namespace before it is used (`keepAllAssignAliases`): a preserved string that merely spells the alias is
never rewritten into one, so a dangling reference spelled `#1` and a reference to each run's own minted
root stay different. Two conversions of one input therefore canonicalise alike although their fresh
identities differ, while a changed parent edge (between the two runs of a pair, between two documents, or
dropped from the form entirely), a changed dangling reference (stable within a pair of runs or differing
between them — no definition backs it, so it stays verbatim), a dangling parent whose spelling equals the
run's own minted session id (a value-keyed correspondence aliases it through the session's pair; the
kind-keyed one refuses) — and the Pi family's header-id spelling of the same arm, whose pre-round-10
schema classified the header id as an entry definition and aliased the dangling parent through it — a
changed recorded identifier both runs
agree on, a changed identifier-looking value outside the schema, a changed large integer or out-of-range
number literal, a changed whitespace byte, a changed member order, a changed OMP title-slot byte, a
dangling reference spelled like an alias, and a non-one-to-one correspondence each change or refuse the
form — the change arms — and
this file's `keepAllBeforeArmReceipts` is the same canonicalisation of each before-run conversion, pinned
per route and document. `TestKeepAllSchemasCoverEveryMintedValueInTheProbe` (T1d) guards the tables from
the other side: every leaf that differs between two conversions of one probe input must stand in a slot the
route's schema names, so a writer that starts minting in a new place fails until the table names it.

The **comparator is committed and gate-run**: the T1a sensitivity case drives every change arm through the
very function the receipts use, the T1c framing case refuses malformed output on every route, the T1d
coverage case holds the schema tables to the probe's own conversions, and the T1b receipts case re-derives
every conversion. Mutations, each applied and reverted on the settled round-8 tree (the captured mutation
diff reversed through `git apply -R`, the file's digest matched against its pre-sweep one afterwards, so
the settled files are the ones measured; every quoted receipt below is that sweep's, with the failing
line's current number):

- A reference resolving through a definition of another identity kind — one value-keyed alias map — turns
  the cross-kind arm red: a dangling parent spelled like the run's own session id canonicalises through
  the session's alias:

```
== m-a1-kind-drop (the correspondence keys dropping the identity kind; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:986: a dangling parent spelled like the run's own session id canonicalised as 6043bb5c6970d709c797b12268a7da3a2912ee0dbcbefbd84b84c47f40e8d7bf: a reference must not resolve through a definition of another identity kind
```

- The Pi family's own instance of the same rule — the header's `id` classified as an entry definition,
  the pre-round-10 schema — turns the two new family arms red: each run's dangling `parentId`
  canonicalises through the header pair's alias:

```
== m-r10-pi-header-kind (the header `id` pattern's `session` kind dropped; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1014: pi: a dangling parent spelled like each run's own session header id canonicalised as 8addced8f87dbcae7d8a3d4be1b416fd90ceed9828c535047ab1c35d6ec29f28: a reference must not resolve through a definition of another identity kind
    keepall_compare_test.go:1014: omp: a dangling parent spelled like each run's own session header id canonicalised as 8addced8f87dbcae7d8a3d4be1b416fd90ceed9828c535047ab1c35d6ec29f28: a reference must not resolve through a definition of another identity kind
```

- Collecting minted values from reference slots too turns the differing-dangling-reference arm red:

```
== m11-refs-mint (re-run; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:978: a differing dangling parent canonicalised as c1141b4f9b49a5c8ca646486e0ca648cf8705eab0ea18a68da99972126ad0e84 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:978: a differing dangling parent on the other spelling canonicalised as c1141b4f9b49a5c8ca646486e0ca648cf8705eab0ea18a68da99972126ad0e84 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
```

- Minting every definition value regardless of whether the runs agree turns the recorded-identifier arm red:

```
== m12-mint-all (re-run; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1091: the canonical form is identical across two unchanged-but-different recorded identifiers (1c0dceafe914f20f2202d418b185559c93d774480488f1918b137d92889088a8): only values the two runs disagree on are minted
```

- Treating every path as a schema slot (the old key-name heuristic's effect) turns the differing-dangling
  arm and the unlisted-identifier arm red:

```
== m13-match-all (re-run; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:969: a differing dangling parent canonicalised as c1141b4f9b49a5c8ca646486e0ca648cf8705eab0ea18a68da99972126ad0e84 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:969: a differing dangling parent on the other spelling canonicalised as c1141b4f9b49a5c8ca646486e0ca648cf8705eab0ea18a68da99972126ad0e84 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:1114: an unlisted identifier-looking member whose two runs differ canonicalised as e769939dbb03f66fd4962aef6d7c86c9c88cb71a6bce5ad84c833cc0beb279a6: a value outside the route's schema must never be aliased as if minted
```

- Dropping the alias reservation turns the dangling-reference-vs-real-edge arm red:

```
== m14-reservation (re-run; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1227: the canonical form is identical across a dangling reference and a real parent edge (91f562f50de132fc088fe807bbb11f4d0626d6108c47da641af1ff5d0651982f): an alias must not collide with a preserved value
```

- Decoding numbers without their own literals (`UseNumber` dropped) turns the out-of-range-literal arm red:

```
== m15-usenumber (re-run; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1147: canonicalising an out-of-float64-range number literal: line 1 is not one JSON object: json: cannot unmarshal number 1e999 into Go struct field .tool_input.offset of type float64
```

- Canonicalising only the first artifact (the one-sided digest the round-5 comparator emitted) turns the
  rerun-edged and the refusal arms red — the rerun's references must participate:

```
== m-new-one-sided (test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:971: a differing dangling parent canonicalised as 5ac951a545997872cf598b5225dab0237f6bf3d95b7764b3b177a3f798b5ddf7 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:971: a differing dangling parent on the other spelling canonicalised as 5e640cd0d4ddab9ebef1581d493b4a293cab542d78818c70476fee6027ed969a although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:1010: the rerun's child hangs off the other minted parent canonicalised as b19f0b6537711bdea53fdb65da9c9af69e7d051b370a6375bc0c198fb129e52c although the runs' minted parent edges differ: the rerun's reference must not be dropped from the comparison
    keepall_compare_test.go:1010: the target's child hangs off the other minted parent canonicalised as 144566ee922d61028467ee2036cc374d1b73ed164966f6c28e72a85a77ea68bb although the runs' minted parent edges differ: the rerun's reference must not be dropped from the comparison
    keepall_compare_test.go:1116: an unlisted identifier-looking member whose two runs differ canonicalised as 1f364f56e8753523d8bb6f534693499507299cd75d8ff0fcfb3b9d39d0b7a964: a value outside the route's schema must never be aliased as if minted
```

- Re-marshalling the decoded records instead of preserving their bytes turns the byte-preservation arms
  red — the whitespace, the member order and the OMP title slot under the literal-preserving variant, and
  the large integer under the variant that also decodes numbers as float64 (the out-of-range literal is
  then refused, the same mutation's second effect):

```
== m-remarshal-usenumber (test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1188: the canonical form is identical across two records differing in whitespace (98e045529ef376dd41ac04adb7b011f1b1f58955e6cd667fb40b1ce3dca08d35): the writer's own bytes outside the identifier spans must be preserved
    keepall_compare_test.go:1204: the canonical form is identical across two records differing in member order (d6418016d956a6a2eae14cb393e6e603fbe4f3c48e45d9b24cecdbbeedf2056d): the writer's own bytes outside the identifier spans must be preserved
    keepall_compare_test.go:1220: the canonical form is identical across two OMP title records whose fixed-width slots differ by one byte (2317231fa12aebe9125b2ae055649c4452652296da948f86ec5cccb14eaa63f7): the slot's bytes outside the identifier spans must be preserved
== m-remarshal-nousenumber (the same re-marshal with UseNumber dropped; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1158: the canonical form is identical across two distinct large integer arguments (3fcc682b5d273936549b2b7e176bba9dcdc7db6ae21b0c0dd6b7d6385e1dadb8): a number literal must stay the writer's own bytes, never a float64
    keepall_compare_test.go:1163: canonicalising an out-of-float64-range number literal: line 1 is not one JSON object: json: cannot unmarshal number 1e999 into Go struct field .tool_input.offset of type float64
```

- Dropping every parent reference from the form (the "two different parent edges map to the same bytes"
  normalisation this clause forbids) turns the changed-parent-edge arm and the reference arms red:

```
== m-new-drop-references (test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:937: the canonical form is identical across a changed parent edge (39f120ad637c22e73da2b9e033c2a049e12a411fc478de84f1cf95a22cdbebe0): it cannot detect one
    keepall_compare_test.go:956: the canonical form is identical across a changed dangling reference (40bae9ed509ed7aa7939452406176834a302acaca8f1fc9e36f4334c0c2f41e0): a value no definition backs must stay verbatim
    keepall_compare_test.go:974: a differing dangling parent canonicalised as 40bae9ed509ed7aa7939452406176834a302acaca8f1fc9e36f4334c0c2f41e0 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:974: a differing dangling parent on the other spelling canonicalised as 40bae9ed509ed7aa7939452406176834a302acaca8f1fc9e36f4334c0c2f41e0 although the runs' parent references differ: a reference the correspondence did not mint must not be aliased as if minted
    keepall_compare_test.go:1013: the rerun's child hangs off the other minted parent canonicalised as 1772f74b43fb2a6fd7d00901bb69593848f6fef6d1bbb9224446afe9e14baf59 although the runs' minted parent edges differ: the rerun's reference must not be dropped from the comparison
    keepall_compare_test.go:1013: the target's child hangs off the other minted parent canonicalised as 1772f74b43fb2a6fd7d00901bb69593848f6fef6d1bbb9224446afe9e14baf59 although the runs' minted parent edges differ: the rerun's reference must not be dropped from the comparison
```

- Accepting a second JSON value after the first (the trailing check dropped) turns the framing case red on
  every route:

```
== m10-trailing (re-run; test TestKeepAllCanonicalisationRefusesMalformedFraming): rc=1
--- FAIL: TestKeepAllCanonicalisationRefusesMalformedFraming (0.00s)
    keepall_compare_test.go:1265: codex: a second object follows the record on its line canonicalised as ace2a9058e3073c5951d3d052834f1cd25c12ece66c8e22d7466d9eea5fdaf8e, want a refusal
    keepall_compare_test.go:1265: claude: a second object follows the record on its line canonicalised as ace2a9058e3073c5951d3d052834f1cd25c12ece66c8e22d7466d9eea5fdaf8e, want a refusal
    keepall_compare_test.go:1265: pi: a second object follows the record on its line canonicalised as ace2a9058e3073c5951d3d052834f1cd25c12ece66c8e22d7466d9eea5fdaf8e, want a refusal
    keepall_compare_test.go:1265: omp: a second object follows the record on its line canonicalised as ace2a9058e3073c5951d3d052834f1cd25c12ece66c8e22d7466d9eea5fdaf8e, want a refusal
    keepall_compare_test.go:1265: opencode: a second object follows the record on its line canonicalised as ace2a9058e3073c5951d3d052834f1cd25c12ece66c8e22d7466d9eea5fdaf8e, want a refusal
```

- The Codex output reference is a reference **only through the record's own kind**: the definitions and
  references tables hold the same `payload.call_id` path, and `keepAllSchemaForRecord` keeps each pattern
  only where the record's own `payload.type` selects it. Disabling that filter (every pattern kept for
  every record — the round-6 table's shape, where the output's `call_id` was a second definition) turns
  the output-reference arm red, and selecting the definition by the output's kind instead of the call's
  breaks the minted-call control:

```
== m-round7-unscoped (the record-kind filter disabled; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1072: a Codex pair whose output references differ canonicalised as c13fbcbea5ba57cd4e1ac5b2277382dfa2560296d6379401c39f07442b1e7840: a function_call_output's call_id references the call's own definition and must never mint an alias for its own value
== m-round7-scope-flip (the definition pattern's kindValue flipped to the output kind; test TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1062: canonicalising the Codex pair whose output references each run's own minted call: canonicalising codex: the two runs' bytes differ outside the minted identifiers
```

- The remaining rules each have their own mutation, applied and reverted on the settled tree:

```
== m29-register (the one-to-one refusal replaced by re-binding the collapsed correspondence): rc=1
--- FAIL: TestKeepAllComparatorDetectsChangedValuesAndMintedIdentities (0.00s)
    keepall_compare_test.go:1029: a child hanging off mint-b canonicalised as c11a2ba0c3d67e42afc2f324b998419f92fe2e63507b1f6bf13a8a03567c7d7b although two distinct first-run identifiers pair with one rerun identifier: the correspondence is not one-to-one and must be refused
    keepall_compare_test.go:1029: a child hanging off mint-a canonicalised as c11a2ba0c3d67e42afc2f324b998419f92fe2e63507b1f6bf13a8a03567c7d7b although two distinct first-run identifiers pair with one rerun identifier: the correspondence is not one-to-one and must be refused
== m30a-blank-line (the blank-line refusal replaced by a skip): rc=1
--- FAIL: TestKeepAllCanonicalisationRefusesMalformedFraming (0.00s)
    keepall_compare_test.go:1324: claude: a blank line between two terminated records canonicalised as 90ed2d482f2f32a33e956efc84c277b69078266789e3a0d9c35639129a539022, want a refusal
    keepall_compare_test.go:1324: codex: a blank line between two terminated records canonicalised as 90ed2d482f2f32a33e956efc84c277b69078266789e3a0d9c35639129a539022, want a refusal
    keepall_compare_test.go:1324: pi: a blank line between two terminated records canonicalised as 90ed2d482f2f32a33e956efc84c277b69078266789e3a0d9c35639129a539022, want a refusal
    keepall_compare_test.go:1324: omp: a blank line between two terminated records canonicalised as 90ed2d482f2f32a33e956efc84c277b69078266789e3a0d9c35639129a539022, want a refusal
== m30b-final-lf (the final-line-feed refusal dropped): rc=1
--- FAIL: TestKeepAllCanonicalisationRefusesMalformedFraming (0.00s)
    keepall_compare_test.go:1321: claude: a final record no line feed terminates canonicalised as 5e573107b83dad3611bc9d51ad67986bc4b1cfc9af9869db4fd3dcb0dcc10726, want a refusal
    keepall_compare_test.go:1321: codex: a final record no line feed terminates canonicalised as 5e573107b83dad3611bc9d51ad67986bc4b1cfc9af9869db4fd3dcb0dcc10726, want a refusal
    keepall_compare_test.go:1321: pi: a final record no line feed terminates canonicalised as 5e573107b83dad3611bc9d51ad67986bc4b1cfc9af9869db4fd3dcb0dcc10726, want a refusal
    keepall_compare_test.go:1321: omp: a final record no line feed terminates canonicalised as 5e573107b83dad3611bc9d51ad67986bc4b1cfc9af9869db4fd3dcb0dcc10726, want a refusal
== m31-null (the nil-map refusal dropped): rc=1
--- FAIL: TestKeepAllCanonicalisationRefusesMalformedFraming (0.00s)
    keepall_compare_test.go:1270: codex: a record spelled null canonicalised as 38e0b9de817f645c4bec37c0d4a3e58baecccb040f5718dc069a72c7385a0bed, want a refusal
    keepall_compare_test.go:1270: claude: a record spelled null canonicalised as 38e0b9de817f645c4bec37c0d4a3e58baecccb040f5718dc069a72c7385a0bed, want a refusal
    keepall_compare_test.go:1270: pi: a record spelled null canonicalised as 38e0b9de817f645c4bec37c0d4a3e58baecccb040f5718dc069a72c7385a0bed, want a refusal
    keepall_compare_test.go:1270: omp: a record spelled null canonicalised as 38e0b9de817f645c4bec37c0d4a3e58baecccb040f5718dc069a72c7385a0bed, want a refusal
    keepall_compare_test.go:1270: opencode: a record spelled null canonicalised as 38e0b9de817f645c4bec37c0d4a3e58baecccb040f5718dc069a72c7385a0bed, want a refusal
```

- Dropping one schema slot (Codex's `payload.turn_id`) turns the coverage case red on every Codex document:

```
== m18-schema-drop (re-run; test TestKeepAllSchemasCoverEveryMintedValueInTheProbe): rc=1
--- FAIL: TestKeepAllSchemasCoverEveryMintedValueInTheProbe (0.01s)
    keepall_compare_test.go:1407: codex/fixture-claude: 2 differing path(s) stand outside the route's schema: .payload.turn_id (01a23cee-1f38-70f6-9928-39c9d069e4b7), .payload.turn_id (01a23cee-1f38-71c1-9ecb-8708b7d261cc)
    keepall_compare_test.go:1407: codex/fixture-codex: 2 differing path(s) stand outside the route's schema: .payload.turn_id (01a23cee-1f39-70e4-a5ab-2ccb04e2644c), .payload.turn_id (01a23cee-1f39-7164-8379-7e95c1d8a6a8)
    keepall_compare_test.go:1407: codex/fixture-pi: 1 differing path(s) stand outside the route's schema: .payload.turn_id (01a23cee-1f3a-76f1-bc2f-7cbd478574ce)
    keepall_compare_test.go:1407: codex/synthetic-branching: 1 differing path(s) stand outside the route's schema: .payload.turn_id (01a23cee-1f3b-7211-a2b2-4beba98645f9)
    keepall_compare_test.go:1407: codex/synthetic-linear: 1 differing path(s) stand outside the route's schema: .payload.turn_id (01a23cee-1f3b-7aa4-919f-945166fcd3cb)
    keepall_compare_test.go:1407: codex/synthetic-projected: 1 differing path(s) stand outside the route's schema: .payload.turn_id (01a23cee-1f3c-74e8-9913-62cc4d273b4f)
```

- The receipts themselves are re-derived on every run of the gate's `test` step by
`TestKeepAllConversionsMatchTheBeforeArmReceipts` (T1b), whose mutation — one byte moved in the Codex
writer's originator literal (`"ccc"` → `"ccd"`) — turns every Codex receipt red:

```
== m17-originator (re-run; test TestKeepAllConversionsMatchTheBeforeArmReceipts): rc=1
--- FAIL: TestKeepAllConversionsMatchTheBeforeArmReceipts (0.01s)
    keepall_compare_test.go:859: codex/fixture-claude: canonical sha256 08a3612330e50ebc2b8c5724a32c0c2b2c61121f4ea4f3eecdedba465e733a0f, the before arm's receipt says dded3fe0402b52609643f8f0c60ed8a42f2eb27e9029b0c7810cfbf4ae900a15
    keepall_compare_test.go:859: codex/fixture-codex: canonical sha256 3bd03ceaef35051003677cd9d66662430e74f1bf4a4e7762ca205941ef1a1ab0, the before arm's receipt says b4ce4357da671d5690512b2f1fcb34cc2e726a19ae8f05988b27a5e3f12e0d15
    keepall_compare_test.go:859: codex/fixture-pi: canonical sha256 8035f32da3c921691862585c82d6f9755bfc69c455fe2177655b3a45a02e749e, the before arm's receipt says cceb7260365658b8b568c39142c5691abffa8dec3719d39ab7939657c8407fb2
    keepall_compare_test.go:859: codex/synthetic-branching: canonical sha256 39a56e6b7f4a40e283f423e50bf94248876d25d5ffd90470170732df68cfae8f, the before arm's receipt says bc117d24478a71031f80beef1d030a8696f9201c08ae4ca7d04e9eb2490c5831
    keepall_compare_test.go:859: codex/synthetic-linear: canonical sha256 aba856f968c8143f17bd580c42cd42ee1402bd9a47cfc168df253cd03d3b46f6, the before arm's receipt says 3b7d9f4bfee1aad5a853fdf90350192fd2244a46ca70a765bffdafe13ec5cb90
    keepall_compare_test.go:859: codex/synthetic-projected: canonical sha256 daaf206ff107e589a74650602ac07d76d9dff54bd8a2459e8950a3b753e3c6a2, the before arm's receipt says 36c451ef522903c71811efc88c17fb7a822cff94b30a83f97a786e4654ca7c2b
```

- The same sweep covers the production route boundary and the binding's own rules (§3's table): putting an
  empty binding into `convertWithBinding` turns the boundary test red, and every binding rule's mutation
  appears beside its obligation below.

## 3. D2 / D2b — the established-only binding, and the named lowering

The binding answers four facts, once: the occurrence identity a record names, a result's link to a call
through that call's own recorded id, the lifecycle state a result's own status states, and active-line
membership as the read's own branch verdict states it. Everything the read does not state is unestablished:

| obligation | test (gate-run) | mutation applied | observed |
|---|---|---|---|
| T2 resolvable DAG | `TestBindingEstablishesTheResolvedLineAndLeavesTheSynthesizedRowUnestablished` | the envelope exclusion dropped (`attributedIdentity` attributing every recorded uuid) | `binding_test.go:163: the synthesized row's identity is established as "uuuuuuuu-0000-4000-8000-000000000001:ide-context", want unestablished` and `:166: the synthesized row's membership is established, want unestablished` |
| T2b recorded compaction boundary | `TestBindingEstablishesARecordedCompactionBoundary` | a blanket rejection of every system row (`!message.IsSystem` added in place of the subtype exclusion) | `binding_test.go:553: the boundary's identity = ("", false), want "u2" established` and `:556: the boundary's membership = (false, false), want established on the selected line` (re-located; the rule's code is unchanged this round) |
| T2c deferred attachment | `TestBindingLeavesADeferredAttachmentsMembershipUnestablished` | the deferred-attachment exclusion dropped (`claudeDeferredAttachment` answering `false`) | `binding_test.go:347: the hook row's membership is established, want unestablished (the reader spliced the row in by timestamp after its branch walk and routed its unresolved parent to the main result by default)` (re-located; the rule's code is unchanged this round) |
| T3 fallback arm | `TestBindingLeavesAFallbackReadsMembershipUnestablished` | the `Resolved` requirement dropped in `keepAll` | `binding_test.go:202: record 1 of a fallback read has an established membership, want unestablished` (×2) |
| T4 joined read | `TestBindingDoesNotExtendAHeadsVerdictToJoinedTranscripts` | the `Joined` requirement dropped in `keepAll` | `binding_test.go:382: joined record 1 has an established membership, want unestablished (the head's verdict is no per-member verdict)` (×4; re-located, the rule's code is unchanged this round) |
| T5 synthesized rows | `TestBindingCarriesNoIdentityOriginForSynthesizedRows` | the envelope exclusion dropped (the same mutation as T2's); and, as the pair assertion's own arm, the standalone fixture's timestamp moved while its uuid, subtype and system flag stayed put | `binding_test.go:438` / `:441` × three arms — the derived envelope row, a standalone envelope with its own uuid, and a standalone envelope spelled like the derived value: `identity established as "…", want unestablished` / `membership established, want unestablished` — so the asserted-equal pair and the third shape each turn red independently; the fixture arm: `binding_test.go:420: the pair is not indistinguishable: the derived row and the standalone row spelled like its uuid differ:` (re-located; the rules' code is unchanged this round) |
| T5b ambiguous identity | `TestBindingRequiresAnUnambiguousOccurrence` (`a recorded uuid colliding with a derived envelope value`, `call-bearing rows sharing one uuid`) | the uniqueness filter dropped (`named[identity] == 1` removed from the fact assignment) | `binding_test.go:479` / `:482` (the real child naming the derived value twice: identity and membership established) and `:508` (×2, `a call-bearing row's identity is established although two records name it`) (re-located; the rule's code is unchanged this round) |
| T5b ambiguous call occurrence | the same test, `call-bearing rows sharing one uuid` arm | the call-placement attribution requirement dropped (`attributable` guard removed) | `binding_test.go:519: the result "toolu_shared_1" linked to {MessageID:cccccccc-0000-4000-8000-00000000000a Call:0}, want unestablished: its call rides a uuid two rows share` (×2; re-located, the rule's code is unchanged this round) |
| T6 call link + status | `TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses` | the unique-occurrence check relaxed (`callCounts == 1` → `>= 1`) | `binding_test.go:656: a result whose id two calls share linked to {MessageID:a1 Call:1}, want unestablished` and `:660: the duplicated pair's link = {Call:{MessageID:a1 Call:1} Linked:true Status:errored Stated:true}, want unestablished before the cut` (re-located; the rule's code is unchanged this round) |
| T6 provider guard | the same test, the other-dialect arm | the provider condition dropped from `characterized` (the provenance kept) | `binding_test.go:690: a provider dialect this increment does not characterize is characterized`, `:693: a provider dialect this increment does not characterize established the identity "a1"`, `:703: a provider dialect this increment does not characterize established result facts: {Call:{MessageID:a1 Call:0} Linked:true Status:errored Stated:true}` (re-located; the rule's code is unchanged this round) |
| T6/T9 result occurrence | the same test | the result table read without its reading binding's identity (the minted-token check dropped in `result`) | `binding_test.go:646: a second read's binding answered the first read's result handle` and, with the same check dropped, the reconstruction pin answers the minted slot (`TestBindingRefusesReconstructedOccurrenceTokens:285`); the zero handle stays not-held (`binding_test.go:707`, re-located) |
| T9 record occurrence | `TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache` | every handle minted at index 0 (a token whose slot is not its own) | `binding_test.go:810: the prompt's identity = ("", false) before the mutation, want established` (re-located; the rule's code is unchanged this round) |
| T9 frozen snapshot | the same test; T6's frozen-status arm | `frozenRecord` returning the record without copying its slices | `binding_test.go:642: the bound snapshot's own record moved with the document: status "completed", want "errored"` (re-located; the rule's code is unchanged this round) |
| T10 cross-read handles | `TestBindingDoesNotCarryFactsAcrossReads` | the minted-token check dropped in `record` (any token whose index is in range answers) | `binding_test.go:234: the fallback binding answers the DAG read's prompt handle: a handle names an occurrence of the read that minted it` and four `:239` lines (`the DAG binding answers the fallback read's record N …`) and `:247` (the fallback prompt's identity) |
| T10 reconstructed tokens | `TestBindingRefusesReconstructedOccurrenceTokens` | the minted-token check dropped in `record`/`result` (a fresh token carrying the minted slot's own index answers) | `binding_test.go:271: the binding answered a reconstructed record token for the minted slot 6: {…}` and `:285: the binding answered a reconstructed result token for the minted slot 1: {Call:{MessageID:bbbbbbbb-0000-4000-8000-000000000003 Call:0} Linked:true Status:errored Stated:true}` |
| T10 out-of-range slots | the same test | the index checks narrowed back (`int(id.index) >= len(…)` at both sites), and, separately, `>=` widened to `>` at each site | the narrow is host-blind on amd64 (`int(uint32)` is lossless there, so the arm stays green — receipt below) and is executed under `GOARCH=386` on a scratch program carrying the exact two expressions, because the carried tree does not compile for 386 (`agentsview/internal/parser/codex_index_change_time_linux.go:15: cannot use stat.Ctim.Sec * 1_000_000_000 + stat.Ctim.Nsec (value of type int32) as int64 value in return statement`, `copilot.go:524: undefined: sqlite3.Error`): `old-narrowed: not refused; the slice access panicked: runtime error: index out of range [18446744073709551615] with length 13` beside `new-widened: refused (answered not-held)`; the `>=`→`>` mutations, one site at a time: the record arm panics at `binding_test.go:306: index out of range [13] with length 13`, the result arm at `:311: index out of range [3] with length 3` |
| D2 archive provenance | `TestBindingWithholdsAnArchiveReadsFacts` | the read's own provenance dropped from `characterized` (the `Fidelity.ReadFrom == "source"` requirement removed) | `binding_test.go:732: the archive-labelled transcript is characterized as the carried reader's own transcript read` beside its record/result lines (`record 1 has an established identity "bbbbbbbb-…"`, `record 6 states result facts {… Linked:true Status:errored Stated:true} (held true)`), and the real archive arm reports the same closure at `:784` (re-located; the rule's code is unchanged this round) |
| D2c returned values | `TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache` | the detach dropped in `record` (the returned record sharing the snapshot's message slices and result handles), and, as the handle assertion's own arm, only the result-handle slice copy dropped while the message copy stays | the full detach: `binding_test.go:897: a consumer replacing a result on the record it was returned moved the snapshot's own record:` (the snapshot's result shows the replacement `toolu_replaced`/`completed` where the read's own is `toolu_occurrence`/`errored`); the result-handle-only drop: `binding_test.go:901: a consumer replacing a result handle on the record it was returned moved the snapshot's own handles: [{occurrence:<nil> index:0}]` — the pre-fix assertion compared the returned handle against the snapshot slot it aliases, so it passed under this mutation; it now compares against the minted handle captured before the overwrite — measured both ways: with the pre-fix assertion (and its capture line) restored beside the same mutation the arm passes (rc=0), which is the finding, and with the settled assertion it is red |
| D2c backing state | `TestBindingBindsFactsToSourceOccurrencesWithoutAPositionalCache` (the slot-write arm) | the per-record freeze dropped in `keepAll` (`message: message`, the bound record sharing its tool-result slice with the document) | `binding_test.go:919: a write into the binding's own record slot moved the snapshot's document:` (the snapshot carries the replacement `toolu_replaced`/`completed` where the read's own is `toolu_occurrence`/`errored`), beside the returned-copy arm red at `:933: a write through a returned snapshot copy moved the next snapshot:` when `snapshot` returns the backing document |
| D2c returned token writes | the same test | the record query's slot read back through the shared occurrence token (`b.records[id.occurrence.index]`) instead of the handle's own index | `binding_test.go:893: the binding stopped answering the carrier's handle after a consumer wrote through the tokens it returned` (the token the returned record carries is the one the binding's own slot holds; a query that reads through it moves with the write) (re-located; the rule's code is unchanged this round) |
| D2 conversion provenance | `TestContinueReportsTheReadsOwnProvenance` (`./internal/ccc`) | the successful read classified by the reader's success (`return conversation, "source", …`), and the empty provenance accepted as a source read | `continue_test.go:1039: the report's provenance = "source" beside fidelity "archive", want both to state the archive` with `:1046`/`:1050` the boundary hashed over the file the run never opened and `:1053` the comparison "unchanged" over it; the empty-provenance mutation: `:1067: a document whose fidelity states no provenance converted` |
| D2 exact classification | the same test | the fidelity read with its padding trimmed (`strings.TrimSpace` reintroduced in `readForConversion`) | `continue_test.go:1083: a document whose fidelity pads its provenance converted: the classification must read the fidelity exactly, as the binding and the boundary checks do` |
| D2c writer input | `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter` | the freeze dropped in `frozenConversation` (the read's message slice shared with the snapshot), and the snapshot copy dropped (`snapshot` returning `b.document`) | `continue_test.go:2635: the writer's bytes moved with the read's own document after the pass: the writer did not lower from the keep-all snapshot ( vs ; canonicalising codex: the two runs' bytes differ outside the minted identifiers; canonicalising codex: the two runs' bytes differ outside the minted identifiers)` and `:2692: the writer's snapshot is not the read's own document:`; the snapshot arm: `:2697: a consumer editing the snapshot moved the binding's own record:` (re-measured, review round 11) |
| D2c keep-all keeps every record | `TestBindingCarriesLinkedCallOccurrencesAndRecordedStatuses` | the early return placed before the record handles (a dialect this increment does not characterize minting none, the review head's shape) | `binding_test.go:686: a provider dialect this increment does not characterize kept 0 record(s), want the read's 2 (the pass keeps every record)` (re-located; the rule's code is unchanged this round) |
| D2 declared limit | `TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory` | a rule keyed off the source's bytes instead of the read's records (a file-size threshold standing in for any out-of-read signal): `if conversation.Source.FileSize > 700 { … }` in `keepAll` | `binding_test.go:935: a read's binding holds no records: pruned 0, siblingless 3` (re-located; the rule's code is unchanged this round) |
| D2-seam wiring | `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter` | an empty binding at the production boundary (`route.Convert(sourceBinding{}, in)` in `convertWithBinding`) | `continue_test.go:2643: the writer's handle set holds 0 record(s) for the read's 5 message(s)` (re-measured, review round 11: the assertion that answers first is now the handle set's) |
| D2c handle set | `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter` | `recordHandles` answering nothing; answering the minted handles in reverse order; answering a cached slice the binding keeps (a consumer's edit then moves the binding's own order) | `continue_test.go:2643` (the nil arm above); `:2653: the handle set is not the read's own order: handle 0 answers {… SourceUUID:uuuuuuuu-0000-4000-8000-000000000005 …}, want {… SourceUUID:uuuuuuuu-0000-4000-8000-000000000001 …}`; `:2687: a consumer editing the handle set moved the binding's own: [{occurrence:<nil> index:0} {occurrence:0x… index:1} …]` |
| D2c writer facts | the same test | the record identity materialisation skipped (`_ = identity` in place of the fact assignment); the per-result answer written as the zero facts | `continue_test.go:2677: the handed snapshot answers the prompt's identity as ("", false), want "uuuuuuuu-0000-4000-8000-000000000001" established` beside `:2681: the handed snapshot answers the prompt's membership as (false, false), want it established on the selected line`; the result arm: `:2663: the result of record 4 links to {MessageID: Call:0} (linked false), want the recorded call occurrence` beside `:2667: the result of record 4 states ("", false), want the recorded status` |
| D2-seam entry | `TestContinueWithHandsThePassProductToTheRouteWriter` | `continueWith` calling `route.Convert(sourceBinding{document: conversation}, …)` in place of `convertWithBinding` | `continue_test.go:2735: the production entry handed its writer 0 record handle(s) for the read's 8 message(s)`; the whole suite otherwise stays green under this mutation (the arm is what pins the production entry's own crossing) |
| D2 writer surface | the compile boundary at `targets.go`'s route table; `TestConvertWithBindingHandsTheKeepAllSnapshotToTheWriter` observes the handed value | one conversion entry reverted to the concrete binding (`func convertToPiTarget(bound sourceBinding, …)`) | `targets.go:484: cannot use convertToPiTarget (value of type func(bound sourceBinding, in targetConvertInput) (convertedTarget, error)) as func(bound boundSource, in targetConvertInput) (convertedTarget, error) value in struct literal` (build rc=1; the restored build rc=0) |

T2 and T3 are the discriminating pair the clause demands: two inputs whose **projected message graph is the
same**, one parsed as a resolvable DAG and one through the reader's file-order fallback
(`agentsview/internal/parser/claude.go:1721`), where only the resolvable arm establishes membership — so a
binding that re-reads the projected graph cannot pass both. T4 adds the joined case (a DAG-parsed head with
a linear-parsed companion); T5 pins the **pair** of indistinguishable IDE-envelope shapes — a derived
envelope whose prompt survived and a standalone envelope whose prompt did not — beside a third row whose
recorded uuid spells the derived value, all unestablished, so no shape or suffix heuristic can make either
established; the pair is asserted equal as whole `Message` values **before** either answer is read, so a
projection that changed content without changing the uuid cannot leave the pair half-checked. T2b is T5's
positive control: the mutation that makes the envelope rows established (or the one that makes every
system row unestablished) cannot pass both. T2c pins the other side of the walk's
reach: a deferred attachment the reader splices into a result afterwards keeps its recorded identity but
never gains a membership, even though the branch verdict is `resolved` and the reader routed the row into
the main result — with the resolved prompt beside it as the control arm that the exclusion is per-row and
not a retreat. T6's negative arms are run against a binding materialised over the read — the ambiguity
stays unestablished when a *copy of the document* has one of the two same-id calls removed, where the
review head's per-query recount answered `Linked:true` (the finding's measurement). The occurrence binding
itself is pinned by **handles**, not values: every query takes a handle the read's own pass minted, so a
cut that keeps a record's occurrence keeps its answers (`binding_test.go`'s kept-prompt and kept-result
arms), while a record replaced, edited, reordered or duplicated, and the same value in another record, are
not the bound object at all — they have no handle, a write through the occurrence token a returned handle
carries moves nothing the binding reads, and a handle minted by another read's pass is answered by
nothing (T9, T10; the compile-time interface assertion binds the query names to handle parameters, so a
value-keyed lookup under one of those names cannot compile). T5b pins the uniqueness rule at both ends of
the seam: a uuid two read records name establishes no identity, membership or call occurrence — for either
row — including the derived envelope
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
--- PASS: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (0.42s)
--- PASS: TestSelectionRefusalsPrecedeAConfigurationThatCannotLoad (0.00s)
--- PASS: TestSelectionIsStatedOnBothHelpSurfaces (0.01s)
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	0.448s
```

Both CLI matrices pin a **nonexistent target binary** (`--target-binary ccc-no-such-target-harness`,
`selection_route_test.go:114`/`:186`), so the refusal surface stays offline by construction even when the
refusal itself regresses: the probe would otherwise resolve the default harness on `PATH` and run
`--version` before the counting reader stops the run. Measured with a stub `codex` first on `PATH` under
T7a's mutation — `CheckSelectionRequest` answering `nil` — the pre-pin tree executed the stub (the
marker's receipt), while the settled tree executed nothing. Both receipts, and the settled mutation's
re-run:

```
== T7a unpinned (the pre-pin test file; stub `codex` first on PATH): rc=1
--- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (0.05s)
    --- FAIL: …/claude-to-codex-select (0.05s)
        selection_route_test.go:116: exit 1, want 2 (stdout "", stderr "ccc: a refused selection must not open the source\n")
        selection_route_test.go:119: stderr = "ccc: a refused selection must not open the source\n", want the named selection refusal
        selection_route_test.go:122: stderr = "ccc: a refused selection must not open the source\n", want it to name --select
        selection_route_test.go:131: the refused run read the source 1 time(s)
$ cat /tmp/ccc-stub-marker
codex 9.9.9-stub
== T7a pinned (the settled test file, the same mutation, the same stub on PATH): rc=1
--- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (9.114s)
    --- FAIL: …/claude-to-codex-select (0.05s)
        selection_route_test.go:118: exit 1, want 2 (stdout "", stderr "ccc: a refused selection must not open the source\n")
        selection_route_test.go:121: stderr = "ccc: a refused selection must not open the source\n", want the named selection refusal
        selection_route_test.go:124: stderr = "ccc: a refused selection must not open the source\n", want it to name --select
        selection_route_test.go:133: the refused run read the source 1 time(s)
$ cat /tmp/ccc-stub-marker
cat: /tmp/ccc-stub-marker: No such file or directory
```

so the matrix still turns red under the mutation — 1620 failing subtests, each naming the path it took
instead — and its failure costs no host harness, which is what makes the regression test safe to run on a
host that has one installed. The core's own refusal pin carries the same field
(`selection_gate_test.go`'s `opts.TargetBinary = missingTargetBinary`): under the bypassed guard on a
host whose Codex home resolves, the pre-pin test executed the stub `codex` eight times (its marker
receipt), while the pinned test executed nothing and failed only its own assertions — measured with the
same stub first on `PATH` and `CODEX_HOME` at a throwaway directory:

```
== T7c unpinned (the pre-pin test file; stub `codex` first on PATH, CODEX_HOME set): rc=1
--- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead (4.61s)
    --- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead/select-claude-codex (0.00s)
        selection_gate_test.go:49: error = a refused selection must not open the source, want ErrSelectionUnsupported
$ cat /tmp/ccc-stub-marker
codex 9.9.9-stub   (×8)
== T7c pinned (the settled test file, the same mutation, the same stub): rc=1
--- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead (0.01s)
    --- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead/select-claude-codex (0.00s)
        selection_gate_test.go:52: error = a refused selection must not open the source, want ErrSelectionUnsupported
$ cat /tmp/ccc-stub-marker
cat: /tmp/ccc-stub-marker: No such file or directory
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
    selection_gate_test.go:113: the codex route's reference source = "", want "claude"          # cleared
    selection_gate_test.go:113: the claude route's reference source = "claude", want ""         # moved
--- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead (0.01s)
    --- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead/select-claude-codex (0.00s)
        selection_gate_test.go:73: the reference pair's refusal is not the reference-specific diagnostic (the marker `) itself included` is absent): "selection is not performed by this build: --select is refused by name on every pair in this build (this run reads \"claude\" and writes \"codex\"): the selection capability arrives on the reference pair (claude:… --to codex) with goal 0009d (selection and closure); this build accepts nothing and filters nothing"
        selection_gate_test.go:77: the reference pair's refusal answered with the generic diagnostic: …[this record's elision: the same text]
    --- FAIL: TestTheEngineRefusesSelectionRequestsBeforeAnythingIsRead/select-claude-claude (0.00s)
        selection_gate_test.go:84: the refusal for claude→claude is not the generic diagnostic (the marker `(this run reads ` is absent): "selection is not performed by this build: --select is refused by name on every pair in this build, the reference pair (claude:… --to codex) itself included: the selection capability arrives with goal 0009d (selection and closure), whose Bounds expose the flags; this build accepts nothing and filters nothing"
        selection_gate_test.go:88: the refusal for claude→claude answered with the reference-specific diagnostic: …[this record's elision: the same text]
--- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened (0.05s)
    --- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened/claude-to-codex-select (0.00s)
        selection_route_test.go:148: the reference pair's refusal is not the reference-specific diagnostic (the marker `) itself included` is absent): …[this record's elision: the same text]
        selection_route_test.go:152: the reference pair's refusal answered with the generic diagnostic: …[this record's elision: the same text]
    --- FAIL: TestSelectionFlagsAreRefusedOnEveryPairBeforeTheSourceIsOpened/claude-to-claude-select (0.00s)
        selection_route_test.go:156: the refusal for claude→claude is not the generic diagnostic (the marker `(this run reads ` is absent): "ccc: selection is not performed by this build: --select is refused by name on every pair in this build, the reference pair (claude:… --to codex) itself included: …"
        selection_route_test.go:160: the refusal for claude→claude answered with the reference-specific diagnostic: …[this record's elision: the same text]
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
        selection_route_test.go:228: [continue --help] does not state "0009d":
        …[this record's elision: the usage block as printed, without the increment's name]
```

## 5. D4 — route isolation, from the changed-path list

The changed paths this increment owns, in the shape the clause names them:

- `ccc/internal/ccc/targets.go` — the route table: `ReferenceSource`, the binding-only `Convert`
  signature (the writer's whole input), the per-route entries now in their target files.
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
stands (committed through the round-10 fix, plus the round-11 fix stage's edits, uncommitted by
instruction); everything is tracked, so the new files appear as additions and the
0009a archiving move as a rename, and this record's own row is its line count at measurement (after
the operator's commit the same numbers come from `git diff --numstat 20ff43f <commit>`):

```
52	5	AGENTS.md
62	15	ccc/cmd/ccc/main.go
233	0	ccc/cmd/ccc/selection_route_test.go
1	0	ccc/internal/ccc/archive.go
360	0	ccc/internal/ccc/binding.go
1017	0	ccc/internal/ccc/binding_test.go
25	0	ccc/internal/ccc/claude_target.go
29	3	ccc/internal/ccc/codex_target.go
86	14	ccc/internal/ccc/continue.go
249	0	ccc/internal/ccc/continue_test.go
25	0	ccc/internal/ccc/conversation.go
1473	0	ccc/internal/ccc/keepall_compare_test.go
28	0	ccc/internal/ccc/omp_target.go
35	4	ccc/internal/ccc/opencode_target.go
2	2	ccc/internal/ccc/pi_source_leaf.go
25	0	ccc/internal/ccc/pi_target.go
13	0	ccc/internal/ccc/reader.go
32	21	ccc/internal/ccc/route_shared.go
72	0	ccc/internal/ccc/selection_gate.go
161	0	ccc/internal/ccc/selection_gate_test.go
26	125	ccc/internal/ccc/targets.go
88	0	docs/decisions/OPEN-QUESTIONS.md
1	1	docs/evidence/0009a-citations.tsv
3	1	docs/evidence/0009a-native-oracle-v3.md
48	0	docs/evidence/0009b-citations.tsv
94	0	docs/evidence/0009b-probe/after-tree-rerun.txt
94	0	docs/evidence/0009b-probe/after-tree.txt
94	0	docs/evidence/0009b-probe/before-20ff43f.txt
1433	0	docs/evidence/0009b-source-binding.md
139	16	docs/goals/0009b-source-binding.md
2	2	docs/goals/README.md
1	1	docs/goals/archive/0002-claude-to-codex-continuation.md
1	1	docs/goals/archive/0003-codex-to-claude-continuation.md
6	6	docs/goals/{ => archive}/0009a-native-oracle.md
68	8	docs/plans/0009-decomposition.md
1	1	docs/plans/0009a-native-oracle-v3.md
1	1	docs/plans/0009a-native-oracle.md
190	8	docs/plans/0009b-source-binding.md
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

Re-run at the contract-closure round (2026-12-03, the round the review at `1637b5a3` dispatched), on the
settled tree — the amendment implemented, the handle-keyed binding, the explicit comparator schemas, the
re-derived probe receipts and this refresh's edits in place — exit code `0`, `GATE: PASS`, the transcript
verbatim (12 lines; the gate's own elisions are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.441s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5790 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 21 row(s) verified
  PASS     secrets     no leaks found in 266 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the previous re-run quotes repeats verbatim, apart from the selftest's duration and the
`citations` row count (21: the T1c, T1d, T10 and D2-seam rows added); `gofmt` counts the same tracked files,
the parity walk the same git-visible set and the secrets scan the same file count.

Re-run at the round-5 fix stage (2026-12-03, the round the review at
`5e2cebec8ee05fb4b6141a2d76ec335a9962da19` dispatched), on the settled tree — the five accepted findings
applied, the re-derived probe receipts, the re-located mutation receipts and this refresh's edits in place
— exit code `0`, `GATE: PASS`; the transcript verbatim (12 lines; the gate's own elisions are its `…`). The
round's first run failed `gofmt` on `binding.go` (one struct-literal alignment the fix introduced), which
was repaired and the whole gate re-run; the transcript below is the passing run:

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.192s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5788 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 22 row(s) verified
  PASS     secrets     no leaks found in 266 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the contract-closure re-run quotes repeats verbatim, apart from the selftest's duration and the
`citations` row count (22: the D2-archive row added); `gofmt` counts the same tracked files, the parity
walk the same git-visible set and the secrets scan the same file count.

Re-run at the round-6 fix stage (2026-12-03, the round the review at
`ed311a81c08fac8cff0d8f9a1500c2fbeb1dc8e0` dispatched), on the settled tree — the four accepted findings
applied, the re-derived probe receipts, the re-run mutation sweep's re-located receipts, the widened
citations and this refresh's edits in place — exit code `0`, `GATE: PASS`, the transcript verbatim (12
lines; the gate's own elisions are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.222s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5788 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 23 row(s) verified
  PASS     secrets     no leaks found in 266 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the round-5 re-run quotes repeats verbatim, apart from the selftest's duration, the `citations`
row count (23: the T10 row split into the reconstruction pin and the cross-read pin) and the parity
walk's file count (5788, the working tree's own shape); `gofmt` counts the same tracked files and the
secrets scan the same file count.

Re-run at the round-7 fix stage (2026-12-04, the round the review at
`94432025782637da337d9e812a2eafa50718b327` dispatched), on the settled tree — the four accepted findings
applied, the re-derived probe arms, the re-located receipts, the widened citations (the D2-readFrom row)
and this refresh's edits in place — exit code `0`, `GATE: PASS`, the transcript verbatim (12 lines; the
gate's own elisions are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.211s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5788 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 24 row(s) verified
  PASS     secrets     no leaks found in 266 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the round-7 re-run quotes repeats verbatim, apart from the selftest's duration, the `citations`
row count (24: the D2-readFrom row added) and the gate's own `…` elisions; `gofmt` counts the same
tracked files, the parity walk the same git-visible set and the secrets scan the same file count.

Re-run at the round-8 fix stage (2026-12-04, the round the review at
`b750ca1bbfebe88ae9f077a3f3cba74abddcd0ca` dispatched), on the settled tree — the three accepted findings
applied, the kind-keyed comparator, the exact provenance classification, the pinned refusal surface (the
CLI matrices and the core's own pin), the
re-derived probe arms, the re-located receipts and this refresh's edits in place — exit code `0`,
`GATE: PASS`, the transcript verbatim (12 lines; the gate's own elisions are its `…`):

```
gate: <repo>
gate: go=<home>/.local/share/mise/installs/go/1.27.4/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3631 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <home>/.cache/ccc-upstream/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.198s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5788 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 24 row(s) verified
  PASS     secrets     no leaks found in 266 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
```

Every line the round-5 re-run quotes repeats verbatim, apart from the selftest's duration, which moves
between runs; `gofmt` counts the same tracked files, the parity walk the same git-visible set, the
`citations` the same 24 rows and the secrets scan the same file count.

Re-run at the round-9 fix stage (2026-12-04, the round the review at
`381f510981a0909975a9c81f39b3d8d8a67ee7c3` dispatched), on the settled tree — the two accepted findings
applied, the out-of-range arms added, the receipts re-located and this refresh's edits in place — exit
code `0`, `GATE: PASS`; every line of the round-8 transcript above repeats verbatim (same `gofmt` file
count, same parity walk, same 24 citation rows, same secrets scan), apart from the selftest's duration,
which moves between runs. The differing lines, verbatim (12-line runs; the round-9 run's log is
`/tmp/ccc-0009b-mutations/r9/gate-r9-final.log`):

```
  PASS     selftest    Ran 489 tests in 8.184s (rc=0)
GATE: PASS
```

Re-run at the round-10 fix stage (2026-12-04, the round the review at
`d8c9d9aa8969dbdb6c4fe81a3245aa4342380a81` dispatched), on the settled tree — the two accepted findings
applied, the Pi-family header's own identity kind, the `boundSource` writer surface and the per-record
freeze, the receipts re-located and this refresh's edits in place — exit code `0`, `GATE: PASS`; every
line of the round-8 transcript above repeats verbatim (same `gofmt` file count, same parity walk, same 24
citation rows, same secrets scan), apart from the selftest's duration, which moves between runs. The
differing line, verbatim (12-line run; the run's log is `/tmp/r10probe/gate-r10-final.log`):

```
  PASS     selftest    Ran 489 tests in 8.254s (rc=0)
GATE: PASS
```

Re-run at the round-11 fix stage (2026-12-04, the round the review at
`3e46f4731a88861a62da63de3ad855e078e78e6d` dispatched), on the settled tree — the accepted finding
applied, the enumeration entry on the writer surface, the interface-only seam walk, the production
entry's own crossing pin, the receipts re-measured and this refresh's edits in place — exit code `0`,
`GATE: PASS`, run twice on the tree with every edit but this block's own final quotation; every line of
the round-8 transcript above repeats verbatim in both runs (same `gofmt` file count, same parity walk,
same secrets scan), apart from the selftest's duration and the citations row count (25: the
D2-seam-entry row added), which the differing lines carry verbatim (12-line runs):

```
  PASS     selftest    Ran 489 tests in 8.299s (rc=0)
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified | docs/evidence/0009b-citations.tsv: 25 row(s) verified
GATE: PASS
```

## 7. What this increment does not establish, and what it discloses

- **No target harness was driven.** This increment is offline by design: the selection flags are refused on
  every pair, so no route gains a capability, and the native checks (`scripts/*-native-check.py`) remain the
  later increments' re-derivations. Nothing here claims a harness accepts anything.
- **The binding is every writer's input, and no selection lowers from it yet.** `convertWithBinding` hands
  each route's conversion entry the keep-all pass's product and nothing else, and the writer lowers from
  `bound.snapshot()`; no consumer reads the established facts to drop or reduce a record yet — that is the
  seam 0009c/0009d lower from — so a conversion's bytes are unchanged, and §2's receipts are the proof of
  exactly that.
- **The Windows leg is CI's.** The gate ran on this host (`linux x64`); its `selftest` re-runs the suite in
  a tool-less `PATH` child and, once, with the platform probe answering Windows-without-a-compiler, so the
  host-dependent cases were exercised here, but the `windows-latest` runner itself was not.
- **The review disposition is the stage report's.** Nothing in this record is a review disposition; the fix
  round's per-finding receipts live in the stage report, and this record re-derives the numbers that round
  moved.
- **Scratch is not evidence.** The before arm's worktree (`/tmp/ccc-0009b-before`) — holding the one-line
  substituted probe (the round-10 file since this refresh) and nothing else this record depends on — the
  round-10 probe outputs and gate log (`/tmp/r10probe/`), the round-7 probe outputs
  (`/tmp/ccc-0009b-probe7/`), the round-9 mutation logs and the 386 mirror program
  (`/tmp/ccc-0009b-mutations/r9/`), the round-8 mutation logs, patches and captured diffs
  (`/tmp/ccc-0009b-mutations/`, the stub `codex` in `/tmp/ccc-stub-bin/`), and the earlier rounds'
  mutation logs (`/tmp/mut/`, `/tmp/probe6/mut/`)
  are host scratch: the retained probe receipts above are the parts of them this record depends on, and the
  tree carries no scratch path.
