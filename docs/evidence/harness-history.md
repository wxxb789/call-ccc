# Harness History & Platform Repair Log — call/ccc

Archived per-goal measurements, platform CI failure archaeology, and detailed native-check
implementation notes moved out of [`docs/harness.md`](../harness.md) to keep the operational
harness reference concise. Frozen per-goal evidence records remain in their respective
`docs/evidence/<goal>-*.md` files.

## `parity` Performance Measurements

- Hashing every carried file's working-tree bytes reads ~63 MB on the import host (5,553 carried
  files) and completes well under a second: goal 0001 round 3 measured ~0.8 s; round 8 re-measured
  the full check (hashes + git queries, `time python3 scripts/upstream-parity.py`) at 0.40 s.

## `citations` Performance Measurements

- With `docs/evidence/0002-citations.tsv` (36 rows across `./cmd/ccc` and `./internal/ccc`),
  `scripts/obligation-citations.py` runs two `go test` invocations: measured at 38.4 s with a cold
  build cache and 4.5 s immediately after a gate run (whose `test` step warms the build cache).

## Python 3.11 Floor Incident

- Review round 4 of goal 0008 caught a 3.12-only f-string in `scripts/tests/` that broke discovery
  on Python 3.11 while CI's pinned 3.13 leg stayed green. `scripts/tests/test_python_floor.py` was
  added to enforce `ast.parse(..., feature_version=(3, 11))` plus the four PEP 701 f-string
  relaxations (measured against CPython 3.11.14's verdicts).

## Historical Platform & CI Repair Log

- **Windows `CreateProcess` `FileNotFoundError`**: Windows omits the filename on `FileNotFoundError`;
  `gate.py` records the command name with `rc=127`, pinned by raising that error shape in tests.
- **Windows `mingw_create_symlink` target re-spelling**: Git for Windows rewrites `/` to `\` in
  symlink targets; `upstream-parity.py` folds separators only for carried `120000` links on Windows,
  tested via `platform_name` and `symlink_target` seams.
- **Windows shell-quoting of paths with backslashes**:
  - At head `37c0a10`, `gate (windows-latest)` failed `test` because a resume-command assertion used
    the host's raw temp path; repaired to install into a space-containing home (`shellUnsafeHome`).
  - At head `1a476e0`, `gate (windows-latest)` failed `selftest` (`FAILED (failures=4)`) because
    `ProtectedArtifactsAfterNativeVerification` joined fabricated command words bare instead of
    shell-quoting Windows binary paths. Reproducible with `TMPDIR='/tmp/ccc-win\temp'`.
  - At head `6fe0f14`, `gate (windows-latest)` failed on OpenCode-source route tests that hand-spelled
    unquoted `CODEX_HOME=<home>` lines; repaired via `codex_invocation` in
    `scripts/tests/test_opencode_native_check.py` and space-holding homes in
    `ccc/cmd/ccc/opencode_source_route_test.go`.
- **Cross-platform `pathlib` & symlinked temp-root resolution**:
  - At head `524a20f`, `windows-latest` failed on `/tmp/…` fixtures (`Path('/tmp/x')` renders
    `\tmp\x` on Windows); `test_codex_native_check.py` now tests both host `Path` and
    `PureWindowsPath`.
  - At head `4cd0567`, `macos-latest` failed `selftest` (`FAILED (failures=4)`) while the leg ran
    because `tempfile.mkdtemp()` returned `/var/folders/…` while `codex-native-check.py` resolved
    `/private/var/folders/…`; repaired by resolving the scratch root once before deriving paths.
  - At head `6fe0f14`, `SourceInvocationReading` compared POSIX-spelled lines against Windows `Path`
    and Go CLI tests compared raw `t.TempDir()` (`…\RUNNER~1\…`) against resolved roots
    (`…\runneradmin\…`); repaired via `PATH_FLAVOURS` and `pathutil.ResolveAbsolute`.
- **Platform-specific `filepath.IsAbs`**:
  - At head `a2670d1`, `gate (windows-latest)` failed `test` because a test passed `/opt/tools/claude`
    (not absolute on Windows); repaired to derive the probe answer from the host temp root with a
    space component.
- **CI `portability` on `windows-latest`**:
  - Measured at head `5331725` (CI run
    [44987938577](https://github.com/wxxb789/call-ccc/actions/runs/44987938577)): `ubuntu-latest`
    ran all 9 steps (`GATE: PASS`); `windows-latest` hit `Filename too long` during
    `git checkout --detach` (no `core.longpaths` in workflow), disclosing `portability` as `SKIP`
    and passing the other 8 steps.

## Detailed Native-Check Implementation Notes

The five native verification scripts (`scripts/{codex,claude,pi,omp,opencode}-native-check.py`) are
deliberately outside `gate.py` because they require target binaries (and model access for real
turns). Shared helpers live in `scripts/native_check_common.py` (`sha256`, `tree_digest`, `record`,
`run`, `shell_words`, `spelled_as_invocation`, JSONL validation, `rewrite_source_cwd`,
`bounded_block`, `credential_free_url`).

- **`scripts/codex-native-check.py`** (Claude → Codex + goal 0004 repeat scenario): seeds an
  isolated `config.toml` setting-by-setting without credentials; converts a scratch copy of the
  fixture, verifies resume invocations as a POSIX shell parses them, re-reads via `ccc inspect`,
  loads via Codex app-server (`thread/resume` / `thread/read`, bounded `APP_SERVER_TIMEOUT` and
  bounded stderr drainer `APP_SERVER_DIAGNOSTICS_MAX=200` × `2000` chars), appends
  `testdata/growth/claude-complete-turn.jsonl` to the copy, converts a second time, and verifies
  boundary attribution, growth visibility, and source/first-session immutability after all native
  stages finish.
- **`scripts/claude-native-check.py`** (Codex → Claude): drives `claude --bare -p --output-format
  json --resume <id>` against a throw-away copy of the converted session with model env vars stripped
  plus an unknown-id control arm (`No conversation found with session ID: <id>`). Optional
  `--resume-prompt` runs one real turn through an explicit POSIX shell (`/bin/sh` or `sh`/`bash` on
  `PATH`; skips with reason if unavailable, never `cmd.exe`).
- **`scripts/pi-native-check.py`** (`claude-to-pi` and `pi-to-claude`): rewrites fixture `cwd` into
  scratch space; drives Pi RPC (`pi --mode rpc --session <id> --offline --no-tools`,
  `get_state`/`get_messages`) against a throw-away copy (RPC appends `thinking_level_change`) beside
  an unknown-id control arm. Sets `PI_CODING_AGENT_SESSION_DIR` explicitly; strips all credential
  fields and credential-bearing URLs when seeding scratch `models.json` (never seeds `--target-home`).
  Exits `2` (`RESULT: INCOMPLETE`) when the required harness is absent.
- **`scripts/omp-native-check.py`** (`claude-to-omp` and `omp-to-claude`): verifies `OMPProjectDir`
  placement, 256-byte fixed-width title slot, non-empty per-assistant `model`+`provider`, and RPC
  load against a throw-away copy (load appends `custom`/`session_exit`) with `ompLoadEnvDenied`
  stripped. Seeds only loopback providers from the host OMP home with a placeholder `apiKey` and
  headers removed, using a fail-closed YAML subset parser that drops any unrecognized/flow/block-scalar
  or credential-bearing URL definition. Exits `2` (`RESULT: INCOMPLETE`) when absent.
- **`scripts/opencode-native-check.py`** (`claude-to-opencode` and `opencode-to-codex`):
  - `claude-to-opencode`: plants an unrelated fixture via `opencode session import`, reconciles any
    failed/timed-out import via `Imported session:` output and `session export`, only deletes exact
    fixture matches (normalizing `info.projectID` and `info.time.updated`), verifies `session export`,
    unknown-id control arm, directory-scoped `session list`, and `--standalone` placement + `OPENCODE_DB`
    pinning on `exec_resume_arguments`.
  - `opencode-to-codex`: plants `testdata/fixtures/opencode/<session>.json` via `session import`,
    converts at `--verify load`, compares installed Codex rollout records byte-for-byte against the
    fixture (user texts, tool calls/inputs/outputs paired by `call_id`, rendered reasoning, omitted
    mixed-record dialogue, container-member `not-taken`/`not-verified` boundary), and verifies source
    immutability via `session export` before/after.
