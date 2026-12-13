# Plan — 0009b — Source binding and route isolation (re-cut: established-only)

Contract: [`docs/goals/0009b-source-binding.md`](../goals/archive/0009b-source-binding.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal file [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
still carries the increment's `Done when` clauses D1–D7 and the seam's carried-disposition set (D6); this
increment proves the subset named in its own contract, and nothing here re-opens a settled decision (the
reference route, the refusal surface, the ID-less deferral).

## Order and dependency

This is increment **b of 4** of the goal-0009 decomposition. It is dispatched only after its
prerequisite is accepted; the four are strictly ordered because each one removes a class of defect from every
diff that follows it.

## Why this increment was re-cut (2026-12-03)

The first attempt (`feat/0009b-source-binding`, now tag `archive/0009b-source-binding-r2`, PR #25 closed
unmerged) reached the review loop's trip conditions: findings `3 → 7 → 7` across its internal review and two
PR rounds, never a strict decrease, and the fix round that followed round 1 **retired three findings while
re-siting two of their classes and creating two new defects of its own** (a position-indexed answer set cached
beside exported mutable messages, and regressions that do not pin what they were added for). Two
cross-family consults — a tools lane (`gemini-4-carbon`, read-only, cwd = repo) and a closed-book lane
(`grok-4.6`) — independently classified this as an **abstraction-boundary failure, unbounded within the review
cap**: the increment asked the binding for closed-world cross-record answers across the whole inherited parser
set, while the read boundary had already flattened the structural facts, so the binding had become a second
reader adjudicating what it could not establish. Both named the same remedy: **re-cut the claim to what the
read can establish; never add another per-dialect inference.** Dossier, question, answers and the
claim→verdict→evidence adjudication: `~/claw/tasks/2026-12-03/call-ccc-0009b/consult/`.

Consequently:

- **D2 is scoped to the characterized source** (the Claude Code transcript), with everything the read does not
  state carried as `unknown`/`unestablished`, permanently, until the dialect that dropped it gets its own
  route increment.
- **The positional answer cache is retired** (D2c) and the unflagged writer's line-walk is a named, separate
  concept (D2b) rather than one structure whose fields claim two things.
- **The evidence becomes structural** (D1's canonicalisation must preserve references; the refusal matrix is
  driven from the route table; a regression that can pass on a hard-coded index is not evidence).
- **The declared limits go in writing** and are not re-reviewed: facts the source never recorded cannot be
  established here.

## What this increment must not touch

Selection semantics (0009c); any target writer's lowering (0009d).

## Evidence

`docs/evidence/0009b-citations.tsv` holds **data rows that name gate-runnable Go tests only** — the discrete
decisions and the refusal matrix, driven from the route table (`docs/conventions.md`, `docs/harness.md`): the
matrix is generated over every **accepted source** × every target, so each source that can name a selection is
exercised against each writer rather than one pair standing in for the set. Evidence that is not a gate test —
the keep-all byte-identity probe's before/after receipts and any native-load output — lives in its own file
beside the manifest, and the manifest header names what it excludes and why. The manifest carries discrete
decisions, not a ∀-shaped claim proved by example (owner
Q1 = C, 2026-11-20): a row that cites an example test as proof of a universal claim is replaced by an executed
invariant in the gate, or the claim is narrowed in the contract.

## Test obligations (the discrete items this increment must pin)

The clauses above are universal in form; **the review loop cannot prove a universal claim by re-reading prose**,
so each obligation below is a discrete item a lane can be held to and a gate can execute. Every obligation
becomes a named Go test with a failing mutation of its own (a test that passes when the rule is inverted is not
evidence), and the citation manifest cites that test — nothing here is discharged by an example that merely
mentions the rule.

- **T1** — keep-all byte identity on every route: before arm = today's direct conversion, after arm = the same
  input through the new pass; the cross-revision receipts prove byte identity, and a **gate-runnable Go test**
  pins the comparator's ability to detect a changed parent edge; structural canonicalisation (bijective ids,
  references preserved) so changing a parent edge in a synthetic target turns the comparison red.
- **T2** — resolvable-DAG arm: the real prompt is on the selected line, and the reader-synthesized row's
  membership is `unestablished`.
- **T3** — fallback arm: an input whose **projected message graph equals T2's** while its roots do not resolve,
  so the read takes `parseLinear`; every record that fallback ordered is `unestablished`.
- **T4** — joined read: a DAG-parsed head joined with a linear-parsed companion; the head's verdict is not
  extended, and the companion's rows are `unestablished` as to membership.
- **T5** — identity origin over the surfaced document, including the two indistinguishable envelope
  shapes (a derived envelope whose prompt survived, and a standalone envelope whose prompt did not,
  projecting to the same row): the two projections are asserted equal as whole `Message` values before
  either answer is read, and both are `unestablished` — pinned as a pair, with no shape or suffix
  heuristic able to make either established and no content tweak able to leave the pair half-checked.
- **T6** — the positive arm first: over an inherited Claude read, the handle the binding minted for the
  read's own result occurrence carries the exact call occurrence it belongs to and its explicit `errored`
  status; then the negative arms: removing, duplicating or un-recording an id/status — or editing the
  value after the read — never yields `established`/`completed`.
- **T7** — refusal matrix, generated from the route table over **every accepted source × every target**: named
  error, usage exit code, **zero reader calls**, no files written under the target home, the refusal
  happening before a configuration that cannot be read can mask it, and the reference-pair diagnostic itself
  — not the usage text — naming `0009d`.
- **T8** — both help surfaces state that the build performs no selection and name the increment that adds it.
- **T9** — no positional cache and no value-keyed occurrence: every query takes a handle the keep-all pass
  minted (`recordHandle`/`resultHandle`), so mutating, reordering or truncating a read document cannot
  panic a writer, move an answered fact, apply stale membership, or mint a handle the read never surfaced;
  mutating the snapshot's own record value is impossible to observe through a handle because the snapshot
  holds its own copy.
- **T10** — a caller-forged, replaced, duplicated or reordered record cannot be attributed anything:
  value-cloning is unrepresentable by type (a compile-time interface assertion binds the query method
  names to handle parameters, so a value-keyed method under one of those names cannot compile), a handle
  minted by another read's pass is answered by nothing, and one handle names exactly one surfaced
  occurrence.

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → commit → push → PR → CI → machine review
→ merge`. The conductor blocks on a convergence signal — as implemented in `conductor.py:contractive_breach`,
which is the operative predicate: the whole reviewed diff growing past its threshold **and** its byte floor
(128 KiB); the **executable** surface (implementation + gate/checker scripts, tests discounted) growing past
25 % **and** 30 KiB; a P0/P1 count that rises while the executable surface also grew at least 16 KiB; the
**oracle lock** — the checker portion growing by **more than 50 % and at least 4 KiB**, with no
production-change prerequisite, so a checker-only round can trip it; and a harness-only increment's checker
measured against its own lower floor — and on the absolute review budget. A trip is an
**abstraction-boundary failure to report**, never a budget to raise.

The clause's two raw readings were re-measured against this series' own recorded histories:

- "the reviewed diff grows more than 25 % in a fix round" fires on a round whose growth is **evidence-heavy**,
  not evidence-only: 0009b round 2 grew +78.0 % on whole-diff bytes, and the same round also changed
  production and test patch bodies (52 039 → 62 156 B and 37 150 → 44 962 B, measured from the archived
  patches), while the *executable* surface grew only a few KiB. The instrument measures the executable surface
  for exactly this reason, and the lesson is the same either way: the whole-diff percentage cannot decide the
  round.
- "findings fail to decrease strictly" fires on histories that landed: `pr9`'s counts run
  `8 → 7 → 4 → 4 → 2 → 2 → 2 → 2 → 3 → 2 → 2 → 2 → 2` across its 13 recorded rounds (a *rise* at round 9) and
  PR #9 merged on 2026-11-19; `pr4` and `pr20` show the same shape. Read literally, the clause would have
  blocked `pr9` at round 4.

A candidate mechanical replacement — *a round N finding that names a (path, line) the immediately preceding fix
round added* ("self-excitation") — was measured over all 124 recorded rounds on disk
(`~/claw/tasks/2026-11-14/call-ccc/probes/self-excitation-probe.py`; the run's output is
`probes/self-excitation-probe-output.txt`). **Every variant fires on histories that landed**: on production
paths conjoined with "the finding count did not strictly decrease" it fires on `pr7`, `pr8`, `pr9` and `pr12`;
requiring at least two findings of which one is on a production path narrows that to `pr7` and `pr9` (and keeps
the pathology, `pr25`). It is therefore
not added as a breaker, and the class-level question — is the fix operator retiring *classes* or re-siting
them? — is semantic: it stays with the operator, decided on a cross-family consult (the two 0009b consults are
the worked example) and executed as a re-cut. What stops a stalled loop mechanically is `gdd`'s per-stage cap,
which blocks and asks what would change the outcome, plus the instrument's churn, severity and oracle rules.

**Landed with this increment:** `AGENTS.md` now states the instrument's predicates
(`conductor.py:contractive_breach`, instrument v2) in place of the retired raw readings, together with the
established-only binding rule and the named-and-separate status of the unflagged writer's line-walk — the
three rules the goal file lists. The control file and the conductor now state the same rule.

## Where the implementation departed from this plan

The accepted re-cut left the plumbing open; these are the choices the implementation took, all inside the
clauses above:

- **The pass and the seam.** `keepAll` (binding.go) runs in the production route boundary
  (`convertWithBinding`, the one conversion entry `continueWith` calls) between the read and the route's
  conversion entry, and its product — the binding — is the **writer's whole input**: `targetRoute.Convert`
  takes the binding and `targetConvertInput`, each entry lowers from `bound.snapshot()`, and no raw,
  mutable conversation reaches a writer (round-5 fix: a document edited after the pass cannot move the
  bytes a conversion writes). Each
  route's conversion entry moved out of the route table into its own target file (`convertToCodexTarget`,
  `convertToClaudeTarget`, `convertToPiTarget`, `convertToOMPTarget`, `convertToOpenCodeTarget`), which is
  what puts the three non-reference targets in this increment's changed paths (D4). The pass freezes an
  immutable snapshot of the records the read surfaced — each carrying an unforgeable handle minted inside
  the pass (`recordHandle` per record, `resultHandle` per result), the record's own value with its slices
  copied, the identity the read attributed, whether the read selected it on the source's own line, and its
  per-result answers — and every query takes such a handle, never a `Message`/`ToolResult` value and never
  a hash of one: a caller-constructed copy, a replacement that repeats the record's uuid, an edited field,
  a duplicated equal-valued record, a reordered slice and a query over a different read all answer
  unestablished or not-held rather than inheriting another occurrence's answers (D2c). The seam also
  enumerates those handles in the snapshot's own order (`recordHandles`, a fresh slice per call, from
  which each record's facts and its attached results' handles are reachable), so a consumer handed only
  the `boundSource` surface reaches every occurrence without naming the concrete binding; the compile-time
  interface assertion in `binding_test.go` binds the query method names — and the enumeration entry — to
  handle-shaped signatures, so a value-keyed lookup under one of those names cannot compile.
- **What the reader states, carried once.** `Conversation.Branch` (reader.go's `conversationFromParse`)
  carries the inherited Claude reader's own verdict — resolved DAG against `parseLinear` fallback — and
  whether the read joined several transcripts; the binding is its only consumer. Membership itself is the
  walk's, not the verdict's: a deferred attachment the reader splices into a result after the walk (a hook
  payload, named by the reader's own `parser.IsClaudeHookSubtype`) keeps its recorded identity but gains no
  membership from the branch verdict, however the reader routed it.
- **Identity origin is not inferred.** The read's own record classification decides: `Message.SourceSubtype`
  (the carried reader's `ParsedMessage.SourceSubtype`, carried for source and archive reads alike) names the
  IDE-context envelope rows the reader repackages — the standalone shape
  (`classifyClaudeSystemMessage`) and the row split out of a mixed entry
  (`claudeIDEEnvelopeMessage`), whose `SourceUUID` the reader derives — so those rows are never
  attributed, and the read must hold a record's uuid exactly once **among the records it surfaced** for it to
  name an occurrence at all (a uuid two surfaced records name establishes nothing, for either row), while
  every other record with a unique recorded uuid is attributed (a compaction boundary included). The
  derived envelope row, the standalone envelope, the standalone row whose recorded uuid spells the
  derived value, and the real child spelling a derived value all fall out of that one rule; no shape or
  suffix is read. The scope word is load-bearing and a **declared limit**, not an unstated assumption: the
  branch walk supersedes a same-uuid retry sibling, a chunk merge and a lineage trim drop records before the
  pass sees anything, and no ccc-side rule can separate such a read from one whose transcript never held the
  dropped record (both arms are asserted identical) — a file-level uniqueness answer needs the carried reader
  to expose its entry inventory (an upstream change), and until then the answer is exactly the read's own
  records, pinned by `TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory`.
- **Result facts.** A result links to the call occurrence a unique carried call names through the result's
  own recorded id (no trimming, no order rule, no fallback), and only where that call travels on a record
  whose identity the read attributed; the answer comes from the table `keepAll` materialised over the read
  — one entry per result, named by the handle minted for that occurrence — rather than recomputed over
  whatever document a query is asked against; its lifecycle is the word its own status field stated where
  the read held that occurrence, and a result value the read never held (a replacement, an edited field,
  the same value in another record) answers unestablished rather than inheriting either fact.
- **The refusal surface.** `ContinueOptions.Selection`/`StrictSelection` are presence pointers, the core's
  `CheckSelectionRequest` is asked by the CLI before the configuration is loaded and by `Continue` before a
  home is resolved, and `SourceReads` was introduced so the zero-reader-call assertion has a seam
  (`newContinueReader`). The reference pair's diagnostic carries its own marker (`) itself included`) and
  every other pair's the generic one (`(this run reads `), so the refusal matrices assert which branch
  answered and the route table's designation is pinned directly
  (`TestTheRouteTablePinsTheReferencePair`).
- **The evidence.** The comparator the receipts rest on is committed and gate-run (`T1a`), and the gate
  also re-derives every conversion against the before arm's receipts (`T1b`); the cross-revision probe
  receipts — the before arm's outputs and this tree's two runs — live under `docs/evidence/0009b-probe/`,
  the gate-run test is the comparator's single source (no duplicated probe source copies), and that test
  carries the tables. The comparator knows a format's identity slots from an **explicit per-route
  `(definition, reference)` schema**, not from key-name heuristics: a string in a definition slot that
  differs between two runs of one input is a fresh mint and is aliased one-to-one; a reference slot is
  rewritten only where its value names a minted definition and never mints itself, so a changed or
  dangling parent edge stays a form difference; a value outside the schema's slots is compared byte for
  byte; each record line (and the OpenCode document) must hold exactly one JSON object with nothing after
  it, so trailing JSON is refused rather than silently skipped; and numbers are decoded as their own
  literals (`UseNumber`), so a one-digit change in a large integer tool argument cannot round away.
