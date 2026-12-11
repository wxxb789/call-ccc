# `.harness/` — call/ccc's repo harness

One command decides whether the tree passes. The gate, its checkers, their knobs and their
regression suite live here; the product code (`ccc/`) and the carried tree (`agentsview/`) do not.

## Commands

```bash
python3 .harness/gate.py     # all steps, real exit codes; prints GATE: PASS | GATE: PASS (partial: …) | GATE: FAIL
python3 .harness/gate.py     # Windows: python .harness/gate.py (or `py -3`)
```

Standalone checkers (the gate invokes the same files): `.harness/upstream-parity.py` (offline),
`.harness/portability.py` (network), `.harness/oracle-lock.py`, `.harness/obligation-citations.py`,
and the native checks (`*-native-check.py`, target binaries required, never gate steps).

No groups, no `--json`, no `--list`: the gate runs every step it has, in the order below.

## Steps

| Step | Source | Required |
| --- | --- | --- |
| `gofmt` | whole tree, bounded batches | no |
| `build`, `vet`, `test` | `./cmd/ccc/... ./internal/ccc/...` in `ccc/` | no |
| `portability` | pristine checkout of the upstream pin (network) | no |
| `selftest` | `.harness/tests/` discovery | yes |
| `parity` | carried `agentsview/` against `.harness/upstream-manifest.txt` | yes |
| `oraclelock` | frozen 0009a bytes against `.harness/oracle-lock.txt` | yes |
| `citations` | every `docs/evidence/*-citations.tsv` row runs and passes | yes |
| `secrets` | `gitleaks` over project-owned files | no |

The required set is `.harness/gate-required.txt`; a required step that is not `PASS` is rewritten to
`FAIL` before the verdict, so a skipped required step can never read as a pass.

## Statuses and verdict

`PASS`, `FAIL`, `SKIP` (could not run here), `BOUNDARY` (disclosed platform limit), `N/A` (hook absent
from the tree). A non-required `SKIP`/`BOUNDARY`/`N/A` is named in the verdict line:
`GATE: PASS (partial: …)`. Exit codes: `0` pass, `1` any failure; the gate takes no arguments.

## Knobs

`.harness/gate-targets.txt` (Go package patterns; absent → `./...`), `.harness/gate-goflags.txt`
(extra Go flags, e.g. `-tags fts5`), `.harness/gate-required.txt` (required steps).
`CALLCCC_GATE_ROOT` points the gate at another tree (the suite's throw-away trees).

## Tests and dependencies

`.harness/tests/` is the regression suite, run by `selftest` under the gate's own interpreter
(Python >= 3.11). Runtime code here is standard library only; the suite has one test-only dependency,
`pyyaml>=6`, installed by the gate workflow.

## CI

`.github/workflows/gate.yml` runs `python .harness/gate.py` on `ubuntu-latest` and `windows-latest`
for every pull request and every `push` to `main`. CI calls the gate only; individual steps are never
restated as workflow steps.

## Platform limits

- Windows without a C compiler: the Go steps report `BOUNDARY` (disclosed, not a pass).
- `portability` needs the network and a clean pin checkout; a host that cannot fetch is `SKIP`.
- macOS has no CI leg (owner decision 2026-11-18); macOS-shaped rules are pinned by the suite's host
  simulations only.
- `secrets` is `SKIP` when `gitleaks` is not installed.

## Waivers

None. There is no waiver file and no optional-check list; every disclosed limit is printed in the
verdict line and every required failure fails the gate.

## History

This directory was `scripts/` until 2026-12-11 (a mechanical move; no behavior changed). Append-only
records under `docs/evidence/`, `docs/plans/` and `docs/goals/archive/` keep the old spelling, and
`docs/upstream.md` maps it. The runner keeps its `gate.py` name; renaming it is a separate change.
Extended rationale, knobs and per-step detail: `docs/harness.md`.
