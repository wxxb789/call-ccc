# Plan — 0009a — Freeze the Codex container fact (re-cut v3, reduced)

Contract: [`docs/goals/archive/0009a-native-oracle.md`](../goals/archive/0009a-native-oracle.md).
Rationale and the full decomposition: [`docs/plans/0009-decomposition.md`](0009-decomposition.md).
Governing design: [`docs/core-design/README.md`](../core-design/README.md).

Written before implementation. This file re-cuts increment **A2-1** of the goal-0009 decomposition after the
first two attempts were closed unmerged (the closed head is tag `archive/0009a-native-oracle-v2-r12b`:
+6,147/−293, 0 lines of Go product change, 10 review rounds, 0 clean). The operator's cross-family consult
and its adjudication classified that design as an **abstraction-boundary failure with an unbounded bound**
and recommended the Go-first fork adopted here: the surviving purpose of A2-1 — a frozen judge of the Codex
artifact that later increments cannot co-mutate — moves to the side of the Go/Python boundary where the
artifact itself is produced, and nothing else is built.

Re-cut again 2026-11-30 (owner decision): the v3 attempt (PR #23, head `1d29105`) stopped at review round 5
(findings 6 → 2 → 2 → 2 → 5, a severity rise against the repository's contraction rule), and the increment
was reduced to the **freeze only**. The generator/reproducibility subject and the oracle lock's mechanical
enforcement are goal **0009f**'s; this plan and the tree carry neither.

## What proves what

- **The container fact has one Go producer** (`ccc/internal/ccc/oracle_test.go`): the bytes
  `ConvertToCodexRollout` returns for the committed conversation fixture
  (`ccc/internal/ccc/testdata/oracle/conversation.json`) are valid UTF-8, a sequence of whole
  LF-terminated JSONL lines (no CR, no trailing partial line, no empty trailing element), one JSON object
  per line, and they carry the frozen byte count, whole-file SHA-256 and per-line SHA-256 anchors of
  `testdata/oracle/receipt.json`.
- **The expectation is frozen data, not a second reader**: `testdata/oracle/artifact.jsonl` is the artifact
  the writer produced for the fixture and `testdata/oracle/receipt.json` holds the replay inputs
  (session id, instant, provider) and the container anchors. The test replays the frozen conversion and
  compares the writer's bytes against the committed files; it derives no expectation from the writer.
- **The freeze is read where a later lane looks** (D5): the goal file and the decomposition name
  `ccc/internal/ccc/oracle_test.go` and `ccc/internal/ccc/testdata/oracle/` as read-only for the rest of
  goal 0009. The mechanical enforcement — a conductor rejection receipt for a round that moves them
  alongside production code — is deferred to goal 0009f (owner-approved 2026-11-30) and is not claimed here.

## Acceptance surface

`docs/evidence/0009a-citations.tsv` — rows for the goal's D1–D5/B1–B2 id spaces that a gate-runnable Go
test discharges — and `docs/evidence/0009a-native-oracle-v3.md` (commands with exit codes, the D3 mutation
probes and their outcomes, the D4 verbatim acceptance output, the LOC counts).

## Mutation probes (D3, run from the operator's side, then restored byte-identically)

Each container clause is broken by a small temporary patch to `ConvertToCodexRollout`'s own output and the
named test is run to observe the failure: an invalid UTF-8 byte; CRLF line endings; a truncated final line;
an appended blank line; one line turned into a JSON array; one whole extra record; a same-length in-place
byte flip; plus a mutated committed receipt for D2. Each probe's restore is proved by a sha256 comparison
of the writer file before and after.

## Budget

The dispatch's aim: ≤350 lines of net-new Go (the test); ≤400 lines of net-new prose and docs (goal, this
plan, evidence, citations); nothing outside `ccc/internal/ccc/` plus this increment's own
plan/evidence/citations files and the goal file; **zero Python changes**. The aim was dispatch-side, not a
measured estimate; this reduced increment is what the honest increment is after the 2026-11-30 re-cut, and
the measured line counts are stated once in
[`docs/evidence/0009a-native-oracle-v3.md`](../evidence/0009a-native-oracle-v3.md) §6 — the index is
untouched here, so that section gives the tracked edits' `git diff --numstat origin/main` table and the new
files' own line counts.

## Stage order

`implement → verify (gate) → report`. The authoring agent does not commit, push or open a PR; the operator
does the mechanical git work.

## Where the implementation departed from this plan

Two things the plan did not foresee:

- A conversion's turn identity is generated fresh (uuid v7) on every call, so the artifact is **not**
  byte-reproducible as written — measured: two conversions of the same fixture differed in exactly the
  `turn_context` line's `turn_id`. The frozen artifact therefore pins that one member to a fixed value named
  in the receipt, while every other byte is the writer's own; the test pins the writer's fresh identity the
  same way before comparing. This is disclosed in the goal's "What is frozen" and in the receipt's pinned
  value, not hidden.
- The increment was re-cut to the freeze only (2026-11-30, owner decision): the v3 plan's
  generator/reproducibility clause — the `oraclegen` sub-command and `TestFixturesMatchTheirGenerator`'s
  coverage of the oracle tree — is withdrawn with that subject, which moves to goal **0009f** together with
  the oracle lock's mechanical enforcement. The tree carries neither, so nothing here claims either.
