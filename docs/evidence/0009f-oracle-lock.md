# Evidence — 0009f — The frozen oracle, mechanically enforced and reproducible

Branch `feat/0009f-oracle-lock` at base `df20848` (0009d's squash merge). Contract:
[`docs/goals/0009f-oracle-lock.md`](../goals/0009f-oracle-lock.md); plan:
[`docs/plans/0009f-oracle-lock.md`](../plans/0009f-oracle-lock.md); citations:
[`0009f-citations.tsv`](0009f-citations.tsv).

## 1. The frozen bytes did not move

The four frozen paths' SHA-256, before the increment (measured at base) and after it (the lock's own
recording) — identical, which is the clause this increment's bounds put first:

| path | sha256 (before and after) |
| --- | --- |
| `ccc/internal/ccc/oracle_test.go` | `262a7232a806f24b104a4a6d8291b3f3bb986b5f2217b7b98a6aa97449ade556` |
| `ccc/internal/ccc/testdata/oracle/artifact.jsonl` | `bcf0d1f71426116687cb7ae0bbc94389126cb8ff86e95b370968d835e3fff9b4` |
| `ccc/internal/ccc/testdata/oracle/conversation.json` | `c54921d9e984fd5c704e3f2e7cfc50f64dc6dcd2ce67809fd89753aadc636cb9` |
| `ccc/internal/ccc/testdata/oracle/receipt.json` | `9ff4e81c41c1209b15b0792a166641112c476200bed36589b6eb8faf0ec26d57` |

## 2. The generator reproduces the baseline (D1/D2)

From `ccc/` on the implementation host (Windows, MinGW-w64 16.2.0 as the C compiler):

```text
$ CGO_ENABLED=1 GOFLAGS=-mod=mod go run ./internal/ccc/oraclegen -root <scratch>
wrote <scratch>\artifact.jsonl
wrote <scratch>\conversation.json
wrote <scratch>\receipt.json
rc=0

$ diff -r internal/ccc/testdata/oracle <scratch>
(no output)
```

The scratch digests are the receipt's own (`bcf0d1f7…`, `c54921d9…`, `9ff4e81c…`). The generator refuses
a second run into the same root (`oraclegen: refusing to overwrite the existing baseline <path>…`, exit 1,
and the tree's digests are unchanged) and refuses a missing `-root` (exit 2, `-root is required`); both
refusals are pinned by Go tests rather than quoted here alone.

```text
$ CGO_ENABLED=1 go test -count=1 -tags fts5 -run 'TestOracleGen|TestCodexContainerFactsMatchTheFrozenReceipt' -v ./internal/ccc
=== RUN   TestCodexContainerFactsMatchTheFrozenReceipt
--- PASS: TestCodexContainerFactsMatchTheFrozenReceipt (0.02s)
=== RUN   TestOracleGenReproducesTheFrozenTree
--- PASS: TestOracleGenReproducesTheFrozenTree (13.43s)
=== RUN   TestOracleGenRefusesToOverwriteTheBaseline
--- PASS: TestOracleGenRefusesToOverwriteTheBaseline (11.56s)
=== RUN   TestOracleGenRequiresAnExplicitRoot
--- PASS: TestOracleGenRequiresAnExplicitRoot (3.89s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	30.165s
```

`TestCodexContainerFactsMatchTheFrozenReceipt` is 0009a's frozen test, unedited and re-run: its green line
is the control that this increment did not weaken the oracle it locks.

## 3. The lock's receipt (D3/D4)

Hand run on a scratch copy of the frozen tree, one byte flipped at offset 1045 of `artifact.jsonl`:

```text
$ python <copy>/scripts/oracle-lock.py --root <copy>
oracle-lock: FAIL — the frozen 0009a oracle moved, or its lock no longer covers it
  moved: ccc/internal/ccc/testdata/oracle/artifact.jsonl recorded sha256 bcf0d1f71426116687cb7ae0bbc94389126cb8ff86e95b370968d835e3fff9b4, actual 80ce5d4d2d5ac254265f3fe6b7fa556f58e98a83bb898daef2ba16100a9d0ec0
  the frozen oracle is read-only for goal 0009 (docs/goals/archive/0009a-native-oracle.md); moving a byte is a deliberate, disclosed act that rewrites scripts/oracle-lock.txt in the same change
rc=1
```

The committed tree answers `oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt` (exit 0).
The suite (`scripts/tests/test_oracle_lock.py`, seven cases) turns each frozen shape red in a copy — the
artifact byte, a line appended to the frozen test, an added file under `testdata/oracle/`, and the
manifest removed — and requires the shipped gate's own `main()` over a mutated copy to print
`GATE: FAIL — oraclelock`, with the unmutated copy printing `GATE: PASS`. The gate's rule that a failing
hook is a FAIL rather than N/A is pinned separately in `scripts/tests/test_gate.py`
(`test_oraclelock_hook_that_fails_fails_the_gate`).

## 4. The lock is required, and what that rests on

`scripts/gate-required.txt` lists `oraclelock`, so a missing/failing lock can only be a gate failure, not
a partial pass. The limit is disclosed in the goal, `docs/harness.md` and the checker: a caller can edit
`scripts/oracle-lock.txt` in the same change, so the lock makes a moved judge visible and attributable,
not impossible; the production-churn conjunction stays the external conductor's rule (Q-0009f-02). The
v3 remainder's gate/harness-portability subject is split out with its own recorded decision (Q-0009f-01).

## 5. Measured size

`git diff --cached --numstat` against `df20848`: **944 added / 30 removed** across 19 paths. By kind:
301 lines of Go (the command and its test), 374 lines of Python (the checker, its suite, the gate's step
and the gate-suite cases), and 269 lines of docs/manifest. No change to the Codex writer, the frozen
test's assertions, the other fixtures, or any carried file.

## 6. Cross-family review

The increment's dispatch requires an adversarial read from two families other than the implementer's
(`neon-reviewer`, `opus-reviewer`) before the PR. Their findings, and the fix round's answer to each, are
the final content of this section before the branch is pushed.
