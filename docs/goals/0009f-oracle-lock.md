# 0009f — The frozen oracle, mechanically enforced and reproducible

**Status:** **Implemented on `feat/0009f-oracle-lock`; awaiting operator acceptance.** Re-cut 2026-11-30
(owner decision): the v3 attempt's remainder, after the freeze-only re-cut landed as goal 0009a. The `oraclegen`
command, its hardening, and the oracle lock's mechanical enforcement are this goal's; the same remainder also
names a gate/harness-portability subject that is **not** part of this increment (see Bounds).
**Context:** the umbrella contract is [`docs/goals/0009-selective-context.md`](0009-selective-context.md); the
decomposition's rationale, the per-increment proof obligations and this increment's re-cut are in
[`docs/plans/0009-decomposition.md`](../plans/0009-decomposition.md); this increment's plan is
[`docs/plans/0009f-oracle-lock.md`](../plans/0009f-oracle-lock.md).

**Prerequisite:** [0009a](archive/0009a-native-oracle.md).

## Intended advance

Goal 0009a's freeze is stated policy with no machine behind it: `ccc/internal/ccc/oracle_test.go` and its
`ccc/internal/ccc/testdata/oracle/` bytes are read-only for the rest of goal 0009, and nothing fails when a
later round moves them. The baseline also has no reproducing producer, so drift between the writer and the
committed bytes can only be read, never re-derived.

This increment supplies both halves as one mechanism: a command that writes the frozen tree from its own
fixture logic, and a gate step that refuses any tree whose frozen bytes differ from the lock recorded beside
them. A later round can no longer move the judge silently, and the operator can regenerate the judge into a
scratch directory and diff it instead of trusting its prose.

## Bounds

- **The frozen bytes do not move.** `ccc/internal/ccc/oracle_test.go` and `ccc/internal/ccc/testdata/oracle/`
  are byte-identical before and after this increment, and the lock records exactly those bytes. No
  behavioural change to the writer; 0009a's "What is frozen" clauses are not restated or weakened here.
- No new persistence, index or schema; no network. The lock is a committed manifest plus a pure file-digest
  check.
- The generator writes only under the explicit `-root` it is given, refuses an existing baseline by name
  before it creates anything, and is not wired into the default fixture generator.
- The lock and its regression case are stdlib Python 3.11 and run on every host the gate runs on. The
  generator is Go and needs the same C compiler the module's inherited SQLite driver needs — the gate's
  disclosed Windows boundary, not a new dependency.
- **Not this increment:** the v3 remainder's gate/harness-portability subject — retiring the nested
  full-suite self-run and the exact skip inventory. It is not silently dropped: the decomposition names it,
  and [`docs/decisions/OPEN-QUESTIONS.md`](../decisions/OPEN-QUESTIONS.md) Q-0009f-01 records that it needs
  its own bounded re-cut rather than riding this one.

## Done when

- **D1 — The frozen tree has one reproducing producer, with a safe CLI.** `go run ./internal/ccc/oraclegen
  -root <dir>` writes `conversation.json`, `artifact.jsonl` and `receipt.json`; the root is required (no
  default), and an existing baseline is refused by name before anything is written. A second run into a
  generated root fails and leaves every byte unchanged.
- **D2 — Reproduction is gate-runnable, not prose.** A Go test in `ccc/internal/ccc/` runs the command into a
  scratch root, compares the generated tree with the committed one by file set and bytes, and asserts the
  committed tree was not written during the run. A writer change or a hand-edited baseline turns
  `go test ./internal/ccc` red.
- **D3 — The freeze is enforced by the gate.** `scripts/oracle-lock.py` compares every frozen path's
  SHA-256 with `scripts/oracle-lock.txt` and refuses — non-zero exit and a receipt naming the path (and,
  for a moved file, the recorded and actual digests) — on a changed, missing, added, symlinked or
  uncovered file, and on a manifest entry outside the frozen set. The gate runs it as a required step,
  `oraclelock`.
- **D4 — The lock's own failure is a must-fail regression.** Cases under `scripts/tests/` mutate each frozen
  shape in a copy of the tree (one byte in the artifact, one line in the frozen test, one added file, one
  deleted file, an outside manifest entry, a malformed and a duplicated entry, a missing manifest, and a
  symlinked frozen file or directory) and
  assert the checker refuses with the receipt naming what moved; the unmutated copy passes; and the whole
  gate over a mutated copy answers `GATE: FAIL` naming `oraclelock`.
- **D5 — The rule and its limit are stated where a later lane reads it.** `docs/harness.md` names the step
  and the knob, and this goal records the lock's limit: a later round can move the frozen bytes by editing
  the manifest, the checker, the gate's step or `scripts/gate-required.txt` in the same change, so the lock
  makes a move visible in review or in the gate's `partial` verdict rather than impossible. Moving the
  frozen bytes is therefore a disclosed act, and the conjunction with production churn remains the external
  conductor's rule over the same receipt.

## Non-scope

- Any change to the Codex writer, the unflagged acceptance path or the frozen test's assertions.
- Regenerating the other fixture trees (`testdata/fixtures`, `testdata/growth`); their generators are
  unchanged.
- The conductor/review-loop instrument itself; the lock is what that instrument can consume, not a
  replacement for it.
- The gate/harness-portability subject named in Bounds.

## Acceptance surface

`docs/evidence/0009f-citations.tsv` — one row per obligation a gate-runnable Go test discharges (D1's CLI
refusals, D2's reproduction), with the Python-only obligations named as deliberately left out; and
`docs/evidence/0009f-oracle-lock.md` — the commands with exit codes, the mutation receipts, and the gate
summary.

## Stop and report

If the generator cannot reproduce the committed bytes from the frozen fixture logic, stop and report the
drift instead of editing the frozen tree or the writer to match it. If the lock cannot be made required
without breaking the gate's own cases, report that boundary rather than relaxing it to optional. Stop on
missing user-only authority or irreversible changes; otherwise use reversible defaults and end with evidence
paired to every clause above.
