# Plan — 0009c — Selection and closure, pure and offline

Contract: [`docs/goals/archive/0009c-selection-closure.md`](../goals/archive/0009c-selection-closure.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. The umbrella goal file [`docs/goals/archive/0009-selective-context.md`](../goals/archive/0009-selective-context.md)
still carries the increment's `Done when` clauses D1–D7 and the seam's carried-disposition set (D6); this
increment proves the subset named in its own contract, and nothing here re-opens a settled decision (the
reference route, the refusal surface, the ID-less deferral).

## Order and dependency

This is increment **c of 4** of the goal-0009 decomposition. It is dispatched only after its
prerequisite is accepted; the four are strictly ordered because each one removes a class of defect from every
diff that follows it.

0009b (the re-cut) is accepted at `0e32b01`; its binding is the seam this increment lowers from, and the
selector consumes the binding's own answers instead of re-reading the document for a cross-record fact.

## What this increment must not touch

Every target writer; both native checks; the CLI surface beyond the refusals.

## Evidence

`docs/evidence/0009c-citations.tsv` — discrete decisions plus the property-check run. The manifest carries
discrete decisions, not a ∀-shaped claim proved by example (owner Q1 = C, 2026-11-20); the property check
is one gate-runnable Go test whose run the record quotes, and the ledger's header says so.

## Stage order and the convergence rule

`implement → gate → simplify → apply → gate → review → fix → gate → commit → push → PR → CI → machine review
→ merge`. The conductor blocks on a convergence signal (executable-surface churn, a rising P0/P1 count
conjoined with executable churn, or the oracle lock — a round that moves a gate/checker script alongside
production code) and on the absolute review budget; a trip is an **abstraction-boundary failure to report**,
never a budget to raise.

## Where the implementation departed from this plan, and why

Written at implementation time; the accepted plan leaves the plumbing open and these are the choices taken,
all inside the contract's clauses.

### The selector's shape

- **`Select` is `selectFrom` (unexported).** Its product is the closed selection — a seam value naming
  occurrences by the binding's handles — which no caller outside `ccc/internal/ccc` can use; the report
  types are exported because 0009d's `ContinueResult` carries them. The increment wires nothing: the flags
  stay refused by name on every pair (`selection_gate.go`, Q-0009b-02), so the selector is exercised by its
  own tests until 0009d adds the acceptance surface its contract names.
- **The selector runs `keepAll` itself.** `selectFrom(conversation Conversation, spec string, strict bool)`
  takes the read's document, runs the 0009b pass, and answers the closed selection plus the report; the
  established answers the closure consumes come from the binding, never from a second walk over the
  document. A refusal returns no product (zero values).
- **The closed selection is the seam's product:** the carried records in the read's own order (each with
  the read's own frozen value and the requirement that carried it), the `closedUnit`s (one per linked
  call↔result pair, naming **both occurrences** by handle), and one `selectionDecision` per source
  occurrence — the typed triple `established` / `required` / `planned`.
- **`callOccurrence` is keyed by the record's handle** (Q-0009b-05's reversal): the call occurrence is
  `{recordHandle of the carrier, call index}`, so a call the read recorded on a record whose identity the
  read did not attribute (no recorded uuid, a uuid two rows share) still names *this call* exactly. This is
  the handoff 0009b declared for this increment, and it is what lets the closure obligation name both
  occurrences: a `Message`-identity-keyed call occurrence cannot name a call on an identity-less record at
  all, and `Linked: false` would leave a selected pair's half orphaned. The link rule's ambiguity guards are
  unchanged (an empty id, an id two calls share, an id no carried call names — unestablished, permanently).
  0009b's T5b arm "call-bearing rows sharing one uuid" is updated on its second half: the rows' *identity*
  stays unestablished (the ambiguity rule), while the *link* now names the exact occurrence on the
  handle-named row — a stronger answer than the representation could give, and the one the closure needs.
- **The plan's return type changed.** `docs/plans/0009-selective-context.md` §3.1 sketches
  `Select(conv, spec, strict) (Conversation, SelectionReport, error)`; under the 0009b re-cut the product
  must carry the per-occurrence decisions (the contract's D2 triple), and a bare reduced `Conversation`
  cannot carry them. The rendered plan kept the signature; the implementation answers the closed selection.

### The closure's dispositions

- **A linked pair is carried whole, from either direction**, to a fixed point: a carried record whose call
  has a linked result carries the result's record (`pulledBy` = the ordinal that pulled it in, the first in
  read order), and a carried record whose result is linked carries the call's record. The fixed point is
  read-order deterministic; `NecessitiesAdded` lists each addition with the ordinal that pulled it in.
- **`--strict-selection` is the same selection, refused instead of repaired:** a linked pair exactly one of
  whose sides the specification named is refused by name (`ErrStrictSelection`, a typed
  `strictSplitRefusal` naming both occurrences and both ordinals), before any product exists. Pairs the
  specification did not split (both sides named, or neither) do not refuse.
- **A result the read's own answers link to no call is explicitly omitted, counted** (`unpaired_results`,
  the writer's `unpaired_tool_results` class): the goal's non-scope ("an ambiguous shape is refused or
  explicitly omitted, never inferred") is honoured by omission, the record's own text still travels, and no
  pairing is invented from adjacency, order or id shape. The occurrence's decision keeps
  `required = selected/counterpart` beside `planned = omit`, which is the triple's own point: the caller
  asked, the read's answer cannot close it, and the plan says so.
- **A required record whose plan holds nothing is an empty container, and it is explicitly omitted**
  (`recordCarriesNothing`: no dialogue the shared rule establishes, no call, no linked result, no recorded
  trace): its decision keeps its requirement beside `planned = omit`, its ordinal is counted in the
  report's excluded class, and no writer is handed it. The review's R1-1 found the shape D3's "no empty
  container" names: the carried Claude reader's explicitly empty projection on a tool_result-only record
  (`agentsview/internal/parser/content.go:68`, `claude.go:1496`) crossed `planEmit` with its sole result
  omitted. Omission -- not refusal -- preserves the ID-less deferral's own answer (the result was already
  explicitly omitted and counted; refusing would turn one unpaired occurrence into a whole-selection
  failure), and the record's ordinal stays reconcileable (included + excluded + necessities).
- **A linked pair the read ordered result-before-call is refused by name in both arms**
  (`ErrUnrepresentableOrder`, a typed `unrepresentableOrderRefusal` naming both occurrences by handle and
  both ordinals): the carried records keep the read's own order, and no target holds a result standing
  before its call it answers (the Codex writer's `toolResult` treats such an output as unpaired). Moving
  the call up would leave the read's own order and dropping a side would state something the read did not,
  so the whole selection is refused -- the review's R1-2, the umbrella D3's own disposition for a pair no
  route can carry truthfully.
- **A carried call with no linked result is not an orphan:** it is the source's own undischarged state, it
  travels (its decision plans `emit`), and it is counted (`calls_undischarged`).
- **The carried decision never upgrades the read.** Every decision's `established` element is the binding's
  answer for the occurrence (identity/membership for a record and a call's carrier; link/status beside them
  for a result); where the read answered nothing, the decision carries the zero answer.

### Closure eligibility, and where it lands (recorded in `docs/decisions/OPEN-QUESTIONS.md`, Q-0009c-01)

The umbrella's D3 adds: *a counterpart the source's line leaves inactive is never activated to satisfy
closure; where the route cannot carry it truthfully the whole selection is refused by name, by default as
well as under `--strict-selection`.* Under the 0009b re-cut that fact is not establishable by `ccc`: the
read's own answers place every attributed record of a resolved read **on** its selected line (the branch
walk surfaces that line; off-line records live in separate `ParseResult`s the read does not return), the
fallback/joined read establishes no membership at all, and the walk that produced an `inactive` verdict on
the superseded attempt is the writers' line-walk, which 0009b named **unflagged writer lowering** and no
other consumer may read. A rule over a state the read cannot establish is the per-dialect inference the
re-cut forbids. So the route-truthfulness half of the clause stays with the route's own writer in 0009d —
whose D1 is exactly "every required occurrence has a truthful native representation, or the conversion
refuses before installation — no third outcome" — and this increment's decisions carry the read's own
membership answer (established-on-line / unestablished) for every occurrence, never an upgrade. The
default taken is recorded as Q-0009c-01 with its reversal.

### The property check (D3)

`TestSelectClosurePropertiesOverSmallEventGraphs` enumerates a deterministic catalogue of small event
graphs (five records with call sets and result sets over a small id alphabet, empty and duplicated ids
included, one record an empty container; two providers; ordinal bases 0 and 1; recorded statuses; all four
branch verdicts; both payload orders -- half the graphs place the result's record before its call's) and
runs the selector over a spec set under both arms. For every successful selection it asserts, from the
product and the binding alone:

1. **no orphan half** — for every linked pair the read answered, the two sides' records are carried or
   excluded together; every emitted result names its linked call and both are emitted; every emitted call's
   linked results are emitted;
2. **no empty container** — every carried record's decision is `emit` and its value is the read's own
   record, byte for byte; every unit's two occurrences exist in the decisions and are emitted; every record
   carried as a counterpart is named by at least one unit (the closure adds no record no obligation
   demands); and a required record is delivered exactly when it holds something -- a call, a linked result,
   a dialogue text or a trace -- so the explicitly omitted empty container and a record omitted with
   something to hold are both red (the emptiness rule is restated from the binding's own answers, not read
   back from the production predicate);
3. **no illegal adjacency, no upgraded element** — every decision's `established` equals the binding's own
   answer for that occurrence kind (a result's link included, never a nearer occurrence), every call/result
   decision's `required` equals its carrier record's, the named call occurrence exists on its record at its
   own index, the carried records are a subsequence of the read's record handles in the read's order, and
   every closed unit's call record stands at or before its result's record;
4. **exact conservation** — exactly one decision per source occurrence; the exact `(call occurrence,
   result handle)` unit set equals the read's linked pairs whose two records the selection delivers (a unit
   omitted for a pair both of whose records were selected is red); `included + necessities + excluded ==
   the read's records` with included the delivered spec-named records and excluded everything else; the
   record requirements partition (selected/counterpart/either absent); the undischarged count is exactly
   the emitted calls with no linked result; the unpaired count is exactly the omitted results of required
   records the read did not link; every remaining occurrence is omitted.

The strict arm is asserted beside it: a refusal is exactly a refused pair (both occurrences exist, exactly
one side spec-named) or a carried pair the read ordered result-first (the typed order refusal, both
occurrences and the reversed order checked against the pass), and a non-refusal's carried set is the
default's (no additions happen under strict). Determinism is asserted by running each selection twice.
Floors on the success, strict-refusal and order-refusal counts keep the check from passing vacuously; the
record quotes the run's own counts, and the evidence's mutation sweep shows the properties turn red when
the closure is broken (the fixed point removed or reduced to one sweep; the call side never carried; a unit
omitted for a both-selected pair; the order check removed; the empty-container omission removed; the
predicate's linked-result clause dropped; contiguity counted over occurrences).
