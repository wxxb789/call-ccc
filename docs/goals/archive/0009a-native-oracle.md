# 0009a — Freeze the Codex container fact

**Status:** **Accepted: merged onto `main` as `20ff43f`; archived (re-cut v3, live 2026-11-30: the freeze only).** The goal was held 2026-11-21 pending a
re-scope: the offline-oracle premise (a standalone Python specification of the Codex format, with
hand-constructed fixtures and a mutation DSL) is superseded, and the re-cut **replaces** the held clauses
rather than reactivating them. What is frozen now is the **container fact** of the artifact this build's own
writer produces, established by one gate-runnable **Go** test (`ccc/internal/ccc/oracle_test.go`) against a
committed expectation beside it — no Python oracle, no mutation DSL, no prose ledger. The v3 attempt's
remainder — its generator and the oracle lock's mechanical enforcement — was re-cut into goal **0009f**
(owner decision 2026-11-30; recorded in the decomposition).
**Context:** the umbrella contract is [`docs/goals/archive/0009-selective-context.md`](0009-selective-context.md);
the decomposition's rationale, the per-increment proof obligations and this increment's re-cut are in
[`docs/plans/0009-decomposition.md`](../../plans/0009-decomposition.md); this increment's plan is
[`docs/plans/0009a-native-oracle-v3.md`](../../plans/0009a-native-oracle-v3.md).

**Prerequisite:** [0003 — Continue a Codex session in Claude Code](0003-codex-to-claude-continuation.md).

## What is frozen

The Codex container fact of one conversion: the byte string `ConvertToCodexRollout` returns for a committed
conversation fixture, its whole-line JSONL framing, and its byte count and digests.
`ccc/internal/ccc/oracle_test.go` and the expectation it reads (`ccc/internal/ccc/testdata/oracle/`) are
read-only for the rest of goal 0009. A conversion's generated turn identity is the one member the frozen
artifact cannot hold as written — it is generated fresh by every conversion (uuid v7) — so the receipt
names the fixed value it is pinned to, and every other byte of the artifact is the writer's own.

## Done when

- **D1 — The container fact has one Go producer.** A gate-runnable Go test in `ccc/internal/ccc/`
  establishes, over the bytes `ConvertToCodexRollout` returns for a committed fixture, every container fact
  named above (UTF-8; whole LF-terminated JSONL lines; one JSON object per line; byte count; whole-file and
  per-line SHA-256).
- **D2 — The expectation is frozen data, not a second reader.** The expected container facts come from a
  committed artifact/receipt beside the test, and the test compares the writer's own bytes against it.
- **D3 — Breaking the rule turns the named test red.** Each clause has a mutation that must kill it, probed
  from the operator's side (broken → the named test fails; restored → byte-identical). The probes and their
  outcomes are recorded.
- **D4 — The existing acceptance path is unchanged.** The unflagged Codex acceptance still reports the same
  verdict, with the command and its verbatim output in the evidence record.
- **D5 — The freeze is stated where a later lane reads it.** A later lane reads it here and in
  [`docs/plans/0009-decomposition.md`](../../plans/0009-decomposition.md): `ccc/internal/ccc/oracle_test.go` and
  its frozen data are read-only for the rest of goal 0009. Its mechanical enforcement — a conductor
  rejection receipt for a round that moves the frozen test together with production code — is **deferred to
  goal 0009f** (owner-approved 2026-11-30) and does not exist in this tree.

## Bounds

No behavioural change to the writer; no change outside `ccc/internal/ccc/` (plus this increment's own
plan/evidence/citations files, the goal file, and — **widened by disclosure on review round 1, 2026-11-30** —
the goal's index row in `docs/goals/README.md` and the A2-1 supersession marker in
`docs/plans/0009-decomposition.md`, both required so the registry stops contradicting this file's live status;
**widened again on review round 2, 2026-12-01** — the 0009d handoff clause in
`docs/goals/0009d-codex-lowering.md` D2 and the A2-4 row of `docs/plans/0009-decomposition.md`, required so a
later increment's contract stops naming a validator this re-cut removed).
Non-scope: any Python check, any harness/gate portability
work, the other routes, the manifest receipt's producer (0009c/0009d).

## Acceptance surface

`docs/evidence/0009a-citations.tsv` — one row per clause above that a gate-runnable Go test discharges —
and `docs/evidence/0009a-native-oracle-v3.md` (the commands with exit codes, the D3 mutation probes, the D4
verbatim acceptance output, the LOC counts).

## Stop and report

If the honest increment cannot fit its budget, stop and report that instead of growing the surface. Stop on
missing user-only authority or irreversible changes; otherwise use reversible defaults and end with evidence
paired to every clause above.
