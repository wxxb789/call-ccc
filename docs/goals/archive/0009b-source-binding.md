# 0009b — Source binding and route isolation (re-cut: established-only)

**Status:** **Accepted: merged onto `main` as `0e32b01`; archived.** Ready 2026-11-21 (owner fork A2: goal 0009 decomposed into four ordered increments — the
native oracle frozen first, so the verifier can never again be co-mutated with the implementation it judges).
**Re-cut 2026-12-03** — the first attempt (`feat/0009b-source-binding`, head tag
`archive/0009b-source-binding-r2`) tripped the bounded-review rule at round 2 and was re-decomposed instead
of re-budgeted; the account is in [`docs/plans/0009-decomposition.md`](../../plans/0009-decomposition.md),
"A2-2 re-cut, reduced".
**Contract closure 2026-12-03** — on the review at head `1637b5a3` (findings r4) and the operator's ruling
recorded in the dispatch, D2's subject is the read's **surfaced document** (not the raw transcript), the
pre-projection raw-transcript ambiguity of the carried Claude parser is a declared limit, and D2c states the
handle-keyed occurrence representation.
**Context:** the umbrella contract is [`docs/goals/archive/0009-selective-context.md`](0009-selective-context.md); the
decomposition's rationale, the two cross-family consults it came from, and the per-increment proof obligations
are in [`docs/plans/0009-decomposition.md`](../../plans/0009-decomposition.md).

**Prerequisite:** [0009a](0009a-native-oracle.md) (its freeze is read-only for the rest of goal 0009).

## Intended advance

The read's **cross-record facts are materialised once**, into a bound source representation that carries
**only what the read established**; the increment **introduces** the keep-all pass through which every
conversion then runs (today the engine calls each target writer directly, with no pass between them), and that
pass must be behaviour-preserving for every route — nothing downstream has to reconstruct what the read
already knew. The route table learns which pair is the reference pair, and the CLI **refuses the selection
flags by name on every pair** — this build accepts nothing and filters nothing.

## Bounds

No selection semantics in this increment: the keep-all pass must be indistinguishable from today's
unflagged conversion. No writer change beyond consuming the bound representation. **No per-dialect
inference**: a provider whose records do not state a fact contributes `unknown` for it, permanently, until
its own route increment characterizes it.

## Done when

- **D1 — Keep-all is byte-identical.** The **before arm** is today's direct conversion (the existing
  entry point, unchanged), the **after arm** is the same input through the new keep-all path; on every route
  the two produce identical target bytes, proven by a before/after probe (D4 of 0009, inherited). The
  cross-revision before/after receipts are recorded as evidence in their own file beside the manifest, and a
  **gate-runnable Go test** pins the comparator's ability to detect a changed parent edge. The comparison
  must be **structural**: canonicalising the minted identifiers one-to-one and preserving the references
  between them, so that changing a parent edge in a synthetic target turns the comparison red. A
  normalisation that maps two different parent edges to the same bytes does not establish this clause.
- **D2 — The binding carries only what the read established.** For the one source whose semantics this
  increment characterizes — a **Claude Code transcript read through the carried reader**, which is the read
  whose own provenance states the source (`Fidelity.ReadFrom` "source"): an archive projection of the same
  session states the archive, is not that read, and establishes nothing here — every
  cross-record fact the read states about the **surfaced document** (the `ParseResult.Messages` and
  `ParsedSession` metadata the read returned, not the raw transcript the reader walked) is carried once:
  the occurrence identity a record names, a result's link to a call through that call's own
  recorded id, the lifecycle state a result's own status field states, and the active-line membership that
  follows from named parent links **together with the branch selection the read performed**. Membership is
  established only where the read resolved which branch is the active line, and it is pinned by two arms: a
  **resolvable-DAG arm** (exactly one root, every parent resolving) asserting the real prompt is on the
  selected line and the synthetic derived row's membership is `unestablished`; and a **fallback arm** — a
  transcript whose roots do not resolve, so the read takes `parseLinear`
  (`agentsview/internal/parser/claude.go:1721`) — where every record the fallback ordered is `unestablished`.
  The IDE-context fixture above is evidence for the **identity** clause only; on its own it cannot show the
  active-line rule, because its missing parent already forces the fallback. Where the inherited provider
  **joins** several transcripts for one sub-agent (`claude_provider.go:326`), the head's linearity verdict is
  **not** extended to the appended members: `claude_subagent_continuation.go:195` retains the head's verdict
  and `:259` appends companion rows without their own, so joined records are `unestablished` as to membership
  unless the authoritative read supplies the verdict per member. The two arms must be shown on inputs whose
  **projected message graph is the same** while the reader's verdict differs (one resolvable DAG, one
  unresolvable), so a binding that only re-reads the projected graph cannot pass both; the joined case uses a
  DAG-parsed head with a linear-parsed companion. Every fact the read does **not** establish is carried as
  *unknown*/*unestablished* and may not be upgraded anywhere downstream: an id-less event, an ambiguous or
  duplicated id, a parent a reader projected through a visible-ancestor rule, an archived summary with no
  recorded outcome, and a statusless carrier row a parser emits for pairing. **A recorded identity is not the
  same as a reader-generated one**: when the read itself synthesizes a row — Claude's IDE-context envelope
  (the carried fixture at `agentsview/internal/parser/claude_parser_test.go:449`) emits a derived
  `SourceUUID` (`uuid-entry-1:ide-context`) beside the original prompt with the same parent — that row's
  identity and its line membership are `unestablished`. A row whose identity the read cannot attribute to the
  source's own record stays `unestablished`; **no layer in `ccc` may infer the origin from the id's shape or
  suffix**, and the two indistinguishable shapes — a derived envelope whose prompt survived, and a standalone
  envelope whose prompt did not, projecting to the same row — must both be `unestablished` and pinned as a
  pair, so a suffix or shape heuristic cannot make either established. If carrying an origin requires a
  change to the inherited parser, that is a **declared limit** recorded as one, never a heuristic here nor a
  prerequisite this increment silently assumes. That fixture is the negative case this clause is proved
  against. Any other provider dialect is `unestablished` by contract
  until 0018–0021 characterize it — **a finding that names one more parser's quirk is answered by this clause,
  not by a new branch, field or inference.**
- **D2b — Legacy writer behaviour is named and separate.** The pre-existing line-walk the unflagged writers
  use (its fallback on a missing parent, its chain-through-a-tool-result rule) stays, for D1 byte identity,
  and is **named as unflagged writer lowering** — it is not established source truth and no other consumer
  reads it. The two concepts may not share one structure whose fields claim one thing and mean another.
- **D2c — No positional cache beside mutable messages, and no value-keyed occurrence.** No per-slice-index
  answer set is cached beside exported, mutable messages; a writer answers over the document it was handed,
  or rebinding is explicit. The bound snapshot's records and results each carry a handle minted inside the
  keep-all pass, and every query is keyed by such a handle — never by a `Message` or `ToolResult` value and
  never by a hash of one — so a caller-constructed copy, a replaced record, a duplicated equal-valued
  record or a reordered slice is not the bound object and cannot inherit its answers. There must be no
  reachable path where mutating the document after a read panics a writer or applies stale membership
  decisions.
- **D3 — The flags are refused by name on every pair, before the source is opened.** Including the
  reference pair: the selection capability arrives with **0009d**, whose own Bounds state that the flags are
  exposed at that increment, so this build accepts nothing and filters nothing. The refusal happens **before
  the source is opened and before configuration is loaded** (a configuration that cannot be read must not
  mask the named refusal), is asserted as **zero reader calls**, and the reference pair's refusal names the
  increment that adds the capability. Both help surfaces must state that this build performs no selection and
  name where the capability arrives; neither may promise filtering the build does not do. The refusals and
  both surfaces are pinned by tests, and the refusal matrix is driven from the route table rather than
  hand-enumerated.
- **D4 — Route isolation is provable from the file list:** this increment's changed paths include
  `targets.go`, `route_shared.go`, the three non-reference targets and `cmd/ccc/main.go`, and no later
  increment of goal 0009 may touch `targets.go`, `route_shared.go` or those three writers. `cmd/ccc/main.go`
  is the one shared file: this increment freezes its **route-gating and refusal surface**, while 0009d adds
  the selection acceptance surface its own contract names — a later diff touching that file must be the
  acceptance surface and nothing else.

## Declared limits (not defects, never re-reviewed)

- Facts the source never recorded — an archive summary with no outcome, a pairing-only carrier row, a
  projected parent edge, an id-less event — **cannot be established by `ccc`**. Carrying them as
  `unknown`/`unestablished` is the complete answer here; a later increment may only establish them by
  characterizing the dialect that dropped them, in its own goal.
- **Pre-projection raw-transcript ambiguity in the carried Claude parser.** Anything the carried Claude
  reader discards, merges or prunes before it produces `ParseResult` — duplicate `uuid`s hidden on pruned
  `parseDAG` sibling branches (`agentsview/internal/parser/claude.go:1709,1790`) or forked
  `ParseOutcome.Results`, intermediate assistant-chunk `uuid`s collapsed by
  `mergeClaudeAssistantMessageChunksContext` (`claude.go:2208`), and replayed parent `uuid`s trimmed by
  background-fork lineage (`claude_lineage.go:113`) — **cannot be observed or established by `ccc`
  without modifying `agentsview/` or writing a second JSONL scanner** (both forbidden). Uniqueness and
  attribution are therefore defined strictly over the **surfaced `ParseResult.Messages` and
  `ParsedSession` metadata the carried reader hands over**. A pre-projection collision in the raw JSONL
  is a declared source-reader limit, not a defect of this increment.
- Records the read itself did not surface — a same-uuid retry sibling the branch walk superseded, a record
  a chunk merge collapsed, a replayed prefix a lineage trim dropped — are outside what any ccc-side rule can
  see, and no heuristic may reconstruct them: the binding's identity rule is exactly **over the records the
  read surfaced** (a uuid two surfaced records name establishes nothing), and whether the source's own lines
  hold further records naming it is a question only the carried reader can answer by exposing its entry
  inventory. That is a declared limit with its replacement condition, and the boundary is pinned as a pair
  of reads that are asserted identical
  (`TestBindingAnswersTheRecordsTheReadSurfacedNotTheSourcesEntryInventory`): when the authoritative read
  lands, the pruned arm's identity must become `unestablished` while the other arm keeps it.
- The higher-level property the umbrella contract states (`No target writer and no read-back verifier may
  infer a cross-record fact from the reduced stream`) is enforced by inspection and review until 0009c's
  closure makes it structural.

## Rules this increment must carry into `AGENTS.md`

`AGENTS.md` is this project's control file and grows with it. This increment records there:

1. the **established-only binding rule** above, including that a per-dialect inference is an
   abstraction-boundary failure to report rather than a fix, and that the Claude Code transcript is the one
   source this increment characterizes;
2. the **named-and-separate** status of the unflagged writer's line-walk;
3. the **review-bound rule re-measured** (see the plan): the raw readings it states — ">25 % of the whole
   reviewed diff" and "findings fail to decrease strictly" — are measured to fire on this series' own landed
   histories, and what is measured instead is the instrument's records; the class-level signal that decides a
   stalled loop is semantic and stays with the operator. Writing this into the control file **is** the sync:
   until it lands, `AGENTS.md:293` and the conductor can disagree about whether a round should stop.

## Non-scope

Selection semantics (0009c); any target writer's lowering (0009d).

## Acceptance surface

`docs/evidence/0009b-citations.tsv` — **data rows name gate-runnable Go tests only** (`docs/conventions.md`,
`docs/harness.md`), driven from the route table rather than hand-enumerated. Evidence that is not a gate test
— the keep-all byte-identity probe and any native-load output — is recorded in its own file beside the
manifest, and the manifest header names what it excludes and why.

## Stop and report

If the conductor's convergence signal fires, or a source read cannot establish a region a caller named,
report the gap — do not invent a recovered region or a raised bound. Stop on missing user-only authority or
irreversible changes; otherwise use reversible defaults and end with evidence paired to every clause above.
