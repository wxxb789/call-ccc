# `.harness/` — call/ccc's repo harness

One command decides whether the tree passes. The gate, its checkers, shared
plumbing (`lib/proc.py`), knobs, and regression suite live here; product code
(`ccc/`) and the carried tree (`agentsview/`) do not.

## Commands

```bash
python .harness/gate.py                  # all steps; prints GATE: PASS | GATE: PASS (partial: …) | GATE: FAIL
python .harness/gate.py --group <name>   # run a group (all, ci, go, static, fast) or single step id
python .harness/gate.py --list           # list steps and groups
python .harness/gate.py --json           # machine output (schema_version: 1), same exit codes
```

Standalone checkers: `.harness/upstream-parity.py` (offline), `.harness/portability.py`
(network), `.harness/oracle-lock.py`, `.harness/obligation-citations.py`, and target-side
native checks (`*-native-check.py`, never gate steps; missing binary exits `2`).

## Steps

| Step | Source | Required |
| --- | --- | --- |
| `gofmt` | whole tree, bounded batches (`GOFMT_BATCH_CHARS = 8000`) | no |
| `build`, `vet`, `test` | `./cmd/ccc/... ./internal/ccc/...` in `ccc/` | no |
| `portability` | pristine checkout of the upstream pin (network) | no |
| `selftest` | `.harness/tests/run_parallel.py` (parallel `unittest` suite) | yes |
| `parity` | carried `agentsview/` against `.harness/upstream-manifest.txt` | yes |
| `oraclelock` | frozen 0009a bytes against `.harness/oracle-lock.txt` | yes |
| `citations` | every `docs/evidence/*-citations.tsv` row runs and passes | yes |
| `secrets` | `gitleaks` with `.gitleaks.toml` over owned tracked/working-tree files | no (`FAIL` on `CI=true`) |
| `hygiene` | bans corporate package mirrors and `sha1-` lockfile entries | yes |

Required steps are listed in `.harness/gate-required.txt`; any non-`PASS` status on a
required step rewrites to `FAIL` before the verdict.

## Statuses and exit codes

Four statuses only: `PASS`, `FAIL`, `SKIP`, `BOUNDARY`. Any non-required `SKIP` or
`BOUNDARY` is named in `GATE: PASS (partial: …)`. Exit codes: `0` pass, `1` failure,
`2` usage/invalid CLI flags (to stderr). Slowest-first timing summary prints on every run.

## Knobs

`.harness/gate-targets.txt`, `.harness/gate-goflags.txt`, `.harness/gate-required.txt`,
`.gitleaks.toml` (fail-closed if missing), and `CALLCCC_GATE_ROOT` (alternate tree root).

## Tests and dependencies

`.harness/tests/` runs in parallel via `.harness/tests/run_parallel.py` under Python >= 3.11.
Runtime scripts are stdlib-only; `pyyaml>=6` is the sole test-only dependency (CI parity).

## CI & platform limits

`.github/workflows/gate.yml` (100% SHA-pinned actions) runs `python .harness/gate.py` on
`ubuntu-latest` and `windows-latest` for every PR and `push` to `main`.

- Windows without a C compiler: Go steps report `BOUNDARY` (disclosed, not a pass).
- `portability` requires network access; offline hosts report `SKIP`.
- macOS has no CI leg (owner decision 2026-11-18); rules are pinned by host simulations.
- `secrets` is `SKIP` locally when `gitleaks` is absent and `FAIL` when `CI=true`.

## Waivers

None. Extended rationale, knobs, and per-step detail live in `docs/harness.md`.
