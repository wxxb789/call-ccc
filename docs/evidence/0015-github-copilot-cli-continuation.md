# Evidence — 0015 — Continue conversations into and out of GitHub Copilot CLI

Branch `wxxb789/call-ccc-0015`, rebased onto `0db5a43` (the pinned gate workflow, #49); the
Stage 1 records below were measured at the earlier `83efd19` base. Contract:
[`docs/goals/archive/0015-github-copilot-cli-continuation.md`](../goals/archive/0015-github-copilot-cli-continuation.md); plan:
[`docs/plans/0015-github-copilot-cli-continuation.md`](../plans/0015-github-copilot-cli-continuation.md);
citations: [`0015-citations.tsv`](0015-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.5` (the mise install; the system `go` 1.27.4 driver
cannot use that GOROOT), Python `3.12.10`, GitHub Copilot CLI `1.0.125` (mise), Codex CLI `0.177.1`,
the carried AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`. Output is quoted verbatim; a
partial quote is marked `…[this record's elision]`.

## 1. What the increment changed

- **`ccc/internal/ccc/copilot_wire.go`, `copilot_target.go`** (new) — the GitHub Copilot CLI writer.
  One session directory holds `events.jsonl` and `workspace.yaml`. The records are the observed native
  shapes: `session.start` (identity, generation 1, producer, version, start instant, `context.cwd`/
  `branch`), `user.message`, `assistant.message` (own `messageId`, the source's model as attribution,
  content, `toolRequests`), `tool.execution_start` and `tool.execution_complete` per carried call, and
  no `session.shutdown`/usage/model-change/hook record (the converted history was never run by the
  target). Every record names the one before it in `parentId`. A completion requires a boolean; an
  empty outcome word is completed (disclosed), a recorded error word is failed, a progress word omits
  the call, and id-less calls / orphan results / duplicate results are counted rather than invented.
  Compaction pre-history and off-line branches are omitted and counted.
- **`ccc/internal/ccc/copilot_install.go`** (new) — `$COPILOT_HOME`/`~/.copilot` resolution, an
  exclusive `session-state/<id>/` directory with hard-linked `events.jsonl` and `workspace.yaml`
  (0600 files, 0700 directory), and a structural read-back through the unchanged inherited Copilot
  reader. The comparison projects the writer's own `{"content":…}` result object and ignores the
  reader's empty start results and blank pairing echoes.
- **`ccc/internal/ccc/copilot_losses.go`** (new) — the route's format limits and loss rows, including
  `session_store`, `session_lifecycle_records`, `tool_result_statuses`, `tool_start_instants` and the
  existing dialogue/reasoning/branch/compaction vocabulary.
- **`ccc/internal/ccc/copilot_verify.go`** (new) — the probe (`--version`), the ACP load arm
  (`copilot --acp`, `session/load` against a throw-away copy with credentials removed, an unknown-id
  control, a replay comparison, installed bytes untouched) and the resume arm (`copilot --resume -p`,
  the harness's own top-level `result` record, session growth).
- **`ccc/internal/ccc/acp_client.go`** (new) — the DSH load arm's ACP stdio client, extracted so both
  ACP arms share one framing rather than growing a second. `dsh_verify.go` lost its copy; the DSH
  test names are unchanged, so 0014's citation manifest still resolves.
- **`ccc/internal/ccc/targets.go`, `continue_report.go`, `ccc/cmd/ccc/main.go`** — the `copilot`
  target, its route entry, facts and format limits, and the CLI/help text (`--to copilot`, examples,
  `COPILOT_HOME`/`copilot` defaults, the load/resume descriptions).
- **`ccc/internal/ccc/codex_install.go`** — the shared round-trip reader gained two optional hooks
  (`resultCarried`, `readResultText`); every other route leaves them nil, so its comparisons are
  unchanged.
- **Fixtures** — `ccc/internal/ccc/testdata/fixtures/copilot/session-state/<id>/` holds one sanitized
  native session (`events.jsonl` + `workspace.yaml`), written by `internal/ccc/fixturegen`
  (`fixturegen/copilot.go`). The fixture has three prompts, two completed calls and one errored call.
- **`.harness/copilot-native-check.py`** (new) — both directions: Claude Code → Copilot CLI (conversion,
  list, inherited read-back, ACP load with control, real CLI turn, source immutability) and Copilot CLI
  → Codex (conversion, inherited read-back, Codex app-server load, optional real Codex turn).
  `.harness/tests/test_copilot_native_check.py` pins the pure comparisons.
- **Documents** — this record, the citations manifest, the plan, the goal status, `AGENTS.md`,
  `docs/harness.md`, `docs/conventions.md`, `docs/runtime-invariants.md` (the Copilot CLI section), and
  `docs/decisions/OPEN-QUESTIONS.md` Q-0015-01…04.

## 2. What GitHub Copilot CLI 1.0.125 answered (observed on this host)

`copilot --version`:

```
GitHub Copilot CLI 1.0.125.
Run 'copilot update' to check for updates.
```

`copilot sessions import --help` (the official semantic import route) advertises
`--dry-run`, `--name`, `--output json` and `--working-directory`, and its document is a *semantic*
JSONL (`{"type":"session","version":1,"externalId":…,"createdAt":…}` plus `message` records whose
`content` accepts only `{type:"text"}` and `{type:"attachment"}`, measured by probing its diagnostics).
That route carries no tool calls (`imported.toolCalls` stayed 0 for every probe), so it cannot satisfy
the goal's tool-bearing requirement. The observed native route used instead:

- `COPILOT_HOME` moves the whole state; a session is `session-state/<id>/events.jsonl` beside
  `workspace.yaml` (the help page documents the same layout).
- `copilot sessions list --json` lists a hand-written session directory with **no** `session-store.db`:
  `{"sessions":[{"resumeId":"1111…","name":null,"cwd":"…"}]}`.
- The harness's own loader is ACP (`copilot --acp`). `initialize` advertises
  `"loadSession": true`; `session/load` replays the log as `session/update` notifications
  (`user_message_chunk`, `tool_call`, `tool_call_update`, `agent_message_chunk`); `session/resume` is
  `-32601 "Method not found"`; an unknown id is `-32002 "Resource not found: Session … not found"`.
  The load changed none of the installed bytes (digest before/after equal).
- `copilot --resume <id> -p <prompt> --output-format json` appends a real turn to that same log and
  prints a top-level `result` record with `exitCode` 0. A hand-written session carrying a tool result
  answered "hi-from-carry" when asked what the earlier tool printed.
- A completion record **requires** `success`; `null` is `invalid type: null, expected a boolean` and a
  string is refused the same way. `model`/`providerId` and `session.shutdown` are optional for
  loading and resuming. A result with no `success` was refused at load, which is the evidence behind
  the boolean rule.

No live `~/.copilot` state was read or written: every probe used a fresh `COPILOT_HOME` under
`<scratch>`. The real turns used the host's stored Copilot login through the harness itself; no token
was printed, copied or placed in an environment by this work.

## 3. Offline checks

`go test -tags fts5 -count=1 ./internal/ccc ./cmd/ccc` (in `ccc/`, `CGO_ENABLED=1`):

```
ok  	go.kenn.io/agentsview/ccc/internal/ccc	61.872s
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	61.435s
```

`.harness/upstream-parity.py` (exit 0): the carried tree still matches the pin; the tail reports the
59th generated input's digest and the platform's own symlink spelling, exactly as on the base commit.

`python .harness/gate.py` (the same file CI runs):

```
gate: <repo>
gate: go=<go 1.27.5> module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3711 file(s) gofmt-clean [4.84s]
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0 [6.87s]
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0 [2.85s]
  PASS     test        4 package(s) ok (in ccc) [61.12s]
  SKIP     portability portability: INCOMPLETE — the cached checkout at <upstream cache> is not a clean checkout of the pin, and this run does not delete a directory it did not create: <upstream cache> is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove <upstream cache> (or point CCC_UPSTREAM_CACHE elsewhere) and re-run [0.48s]
  PASS     selftest    Ran 705 tests in 31.862s (rc=0) [32.45s]
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5982 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | carried link(s) matched in this platform's own spelling: 3 (its symlink layer stores a link's target with backslashes, so the pin's target was folded to compare; git's own working-tree comparison of those links is the same spelling, and their index entries are still the pin's) | owner-executable bits not verified for 5576 file(s): this platform has no POSIX mode bits | declared stored bytes verified: ag… [4.31s]
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match .harness/oracle-lock.txt [0.22s]
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | … | docs/evidence/0014-citations.tsv: 20 row(s) verified | docs/evidence/0015-citations.tsv: 29 row(s) verified [108.13s]
  PASS     secrets     no leaks found in 401 tracked + non-ignored working-tree file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan) [3.57s]
  PASS     hygiene     401 owned file(s) free of corporate mirrors and sha1- lockfile entries [2.58s]

Timing (slowest first):
  108.13s  citations
   61.12s  test
   32.45s  selftest
    6.87s  build
    4.84s  gofmt
    4.31s  parity
    3.57s  secrets
    2.85s  vet
    2.58s  hygiene
    0.48s  portability
    0.22s  oraclelock
10 passed, 0 failed, 1 skipped
GATE: PASS (partial: portability did not run — see reasons above)

## 4. Claude Code → GitHub Copilot CLI, a real load and a real turn

`.harness/copilot-native-check.py --direction claude-to-copilot --resume-prompt "What attempt limit
did the earlier tool output record? Answer with the number only."`:

```
copilot-native-check: Copilot CLI answers 'GitHub Copilot CLI 1.0.125.'
== claude-to-copilot
PASS: conversion — installed <scratch home>\session-state\<session-id>\events.jsonl
PASS: structure
PASS: workspace — workspace.yaml records '<scratch workspace>'
PASS: list — copilot sessions list --json names the session
PASS: read-back — the inherited reader reports 6 assistant message(s), 3 call(s) and 9 result(s)
PASS: load — session/load replayed 12 update(s); the control was refused with: session/load: ACP error -32002: Resource not found: Session 00000000-0000-4000-8000-000000000000 not found
the turn's own output (the target's answer, as the harness printed it):
    4
PASS: turn — the harness resumed the session and completed a turn (result exit code 0; the log went from 5395 to 71876 bytes)
PASS: source-unchanged — the source copy is byte-identical after every arm
RESULT: PASS
```

The installed log's own records were read back by the inherited reader: three calls
(`toolu_01Tooling…01` completed with the policy file's text, `…02` errored, `…03` completed) with the
Claude fixture's prompts and answers in order. The converted session's `workspace.yaml` names the
scratch working directory, and the harness's own `sessions list --json` names the new resume id. The
accumulated `events.jsonl` after the turn is 71876 bytes, from 5395 before it.

A prior Go-level run of the same route (`ccc continue claude:b6d93f07-… --to copilot --target-home …
--target-binary <copilot> --json --verify resume --resume-prompt …`) reported:

```
load   verified — the harness's own ACP loader (session/load) replayed 6 dialogue record(s), 3 tool call(s) and 3 completion(s); the unknown-id control was refused with: ACP error -32002: Resource not found: Session 00000000-0000-4000-8000-000000000000 not found; the loader ran with … as its working directory because the session's recorded directory does not exist on this host
resume verified — the harness resumed the session and completed a turn (result exit code 0; the session went from 5353 to 71681 bytes), output "4"
```

## 5. GitHub Copilot CLI → Codex, read through the unchanged inherited provider

`.harness/copilot-native-check.py --direction copilot-to-codex --codex-resume-prompt "What attempt
limit did the earlier tool output record? Answer with the number only."`:

```
copilot-native-check: Copilot CLI answers 'GitHub Copilot CLI 1.0.125.'
== copilot-to-codex
PASS: conversion — installed <scratch codex home>\sessions\<rollout>.jsonl
PASS: structure
PASS: read-back — the inherited reader reports 6 assistant message(s), 3 call(s) and 3 result(s)
PASS: load — thread/resume answered '01a268c3-b33c-7bd0-b0b6-938db62dfe7a'; thread/read holds every prompt and answer
the turn's own output (the target's answer, as the harness printed it):
    4

PASS: turn — the harness resumed the session and completed a turn
PASS: source-unchanged — the source copy is byte-identical after every arm
RESULT: PASS
```

The source read answered `copilot` / `Copilot`, 12 messages, 3 calls and 9 results, and no working
directory (the provider derives the project `example_api` from the start record's `context.cwd`). The
Codex rollout holds the three prompts, the three assistant answers and each call's recorded output; the
route reported `session_cwd` because the read recorded none. The Codex turn ran only after the
app-server used for the load arm closed (measured: a concurrent `codex exec resume` of the thread the
app server held failed with `codex_core` errors); it answered "4" from the carried tool output. No
Codex login was added or copied; a host without one reports the harness's own `Not logged in` line and
the check records that arm as skipped.

## 6. What the two directions claim, and what they do not

| Source evidence | Converted artifact | Harness's own answer |
| --- | --- | --- |
| Claude Code tooling fixture: two prompts, a system-reminder record, three calls (two completed, one errored), three answers | Copilot CLI `session-state/<id>/` with `events.jsonl` (prompt/assistant/tool records) and `workspace.yaml`, 5395 bytes | `copilot sessions list --json` names the id; `session/load` replays 12 updates; `--resume -p` completed a turn and grew the log to 71876 bytes, answering "4" |
| Copilot CLI fixture: three prompts, three calls (two completed, one errored) with outputs, three answers | Codex rollout, 6 assistant / 3 user records, 3 calls and 3 results read back | `thread/resume` + `thread/read` hold every prompt and answer; `codex exec resume` completed a turn, answering "4" |
| Committed fixture bytes | both directions read the copy only | the source copy's tree digest is identical after every arm |

Not claimed: the semantic `sessions import` route as the tool-bearing writer (it cannot carry tool
calls; measured counters stayed 0); a Copilot `session.shutdown`/usage record (a converted history was
never run); the harness's derived `session-store.db` or per-session `session.db` (never written); a
selection/compaction/summary/redaction/reasoning lowering for this route (the flags are refused on its
pairs); an external model turn for the Copilot CLI (the host's own stored login ran it — the exact
runtime was 1.0.125 and the turn's output is above); more than the tested 1.0.125 record shapes.

## 7. Measured limits

- **ACP teardown:** Copilot CLI 1.0.125's ACP server exits nonzero when its transport closes after
  answering (`ACP standard-stream transport failed: The pipe is being closed`). The verifier treats a
  nonzero exit as an error only when no load completed; a completed load plus the control is the
  evidence, and the diagnostic stays on stderr.
- **Load working directory:** `session/load` refuses a `cwd` that does not exist (measured:
  `session construction failed: Directory does not exist or cannot be accessed`). The load arm uses the
  session's recorded directory when this host has it and the scratch home otherwise, and says so in the
  verification detail; the installed session and its recorded directory are untouched.
- **Tool result shape:** the inherited reader answers a completion's `result` object as its own bytes,
  so the source direction writes `{"content":…}` as the historical output. The goal's source direction
  carries that answer verbatim and discloses it; the target direction's structural comparison reads the
  inner `content` from the writer's own emitted object (a check of this build's bytes, not a second
  decoder).
- **Fixture working directory:** the committed fixture records `/home/user/code/example-api`, which no
  Windows host has; the native check rewrites the `cwd` of a **copy** mechanically so a real turn runs
  from an existing directory. The committed fixture itself is unchanged.

## 8. Stage 3 review fixes

The independent Opus 5.5 review of `aaf7568c77` returned REQUEST_CHANGES with four P1 and four P2/P3
findings. All eight are fixed on this branch after the rebase onto `0db5a43`:

- **Executable resolution (P1).** `VerifyCopilotLoad` and `VerifyCopilotResume` default an empty binary
  to `copilot`, resolve it through `resolveTargetExecutable` (behind the testable
  `copilotExecutableLookup` seam), drive the resolved path, report it as `binary`, and the resume check
  prints the exact `COPILOT_HOME=… <path> --resume <id> -p <prompt>` command it ran.
- **Pre-call results (P1).** `planResults` records each writable call's position first and refuses to
  pair a result that appears before its call. Such a result and its call are omitted and counted under
  the new `pre_call_tool_results` (plus the call's `unpaired_tool_calls`); the same pass records every
  result id so the archive's derived summary cannot silently fill the gap.
- **Failed replay output (P1).** The Go replay comparison and the Python `replay_problems` now compare a
  failed completion's recorded text whenever the harness supplies it. Measured on 1.0.125: a failed
  completion is replayed as `status: failed` with no output member; that measured omission is counted
  and named in the load detail (`the loader replayed 1 failed completion(s) without their recorded
  output`), while any other text is a mismatch.
- **workspace.yaml (P1).** The metadata document is rendered by `go.yaml.in/yaml/v3`, so the id, client
  names, `cwd` and instants are quoted by the serializer rather than concatenated; the load check's
  scratch copy states its own non-zero creation and update instants.
- **ACP bounds (P2).** `acpClient` keeps at most 100,000 updates / 64 MiB, reports a truncated replay as
  not verified, and has an explicit `stopReader` exit plus a bounded `waitForReader`; a reader blocked
  handing an update to a caller that stopped reading now returns, and the assistant text stream stays
  uncapped-by-the-update-bound within its own 1 MiB limit.
- **Stale branch (P2).** This evidence file, the goal and the goal index name
  `wxxb789/call-ccc-0015`.
- **Non-string result blocks (P3).** A JSON object, number or non-empty array that the text channel
  cannot carry now counts as one `unrepresentable_result_blocks` entry instead of only an empty result;
  arrays of image blocks keep their existing block count.
- **Credential deny list (P3).** The Go load environment and the Python scratch load arm deny the same
  complete set of token, provider-key, cloud-credential and credential-file variables (case-insensitive
  in Python), and the Python check has a pure `scrubbed_environment` seam with unit tests.

Verification on the final tree, after the last source edit:

```text
$ go vet -tags fts5 ./...
(no output; rc=0)
$ go test -tags fts5 -count=1 ./internal/ccc ./cmd/ccc
ok  	go.kenn.io/agentsview/ccc/internal/ccc	66.685s
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	65.779s
$ uv run --with pyyaml==6.0.3 python .harness/tests/run_parallel.py
Ran 711 tests in 40.835s
OK
$ uv run python .harness/upstream-parity.py
owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5984
…[this record's elision]
declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
$ uv run --with pyyaml==6.0.3 python .harness/copilot-native-check.py --direction both \
    --resume-prompt "Reply with exactly this single character: 4" \
    --codex-resume-prompt "Reply with exactly this single character: 4"
PASS: load — session/load replayed 12 update(s); the control was refused with: session/load: ACP error -32002: Resource not found: Session 00000000-0000-4000-8000-000000000000 not found; the loader replayed 1 failed completion(s) without their recorded output
PASS: turn — the harness resumed the session and completed a turn (result exit code 0; the log went from 5395 to 71746 bytes)
PASS: load — thread/resume answered '01a26902-1d40-7eb6-ac4d-1a2a3b751bcd'; thread/read holds every prompt and answer
PASS: turn — the harness resumed the session and completed a turn
RESULT: PASS
```

The repository gate on the same tree:

```text
gate: <repo>
gate: go=<go 1.27.5> module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3722 file(s) gofmt-clean [6.12s]
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0 [9.34s]
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0 [2.39s]
  PASS     test        4 package(s) ok (in ccc) [70.10s]
  SKIP     portability portability: INCOMPLETE — the cached checkout at <upstream cache> is not a clean checkout of the pin, and this run does not delete a directory it did not create: <upstream cache> is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove <upstream cache> (or point CCC_UPSTREAM_CACHE elsewhere) and re-run [0.41s]
  PASS     selftest    Ran 711 tests in 30.687s (rc=0) [31.07s]
  PASS     parity      … | ix(es), plus the carry directory's own boundary; files seen by git: 5984 [3.81s]
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match .harness/oracle-lock.txt [0.21s]
  PASS     citations   docs/evidence/0015-citations.tsv: 29 row(s) verified [116.45s]
  PASS     secrets     no leaks found in 403 tracked + non-ignored working-tree file(s) this repository owns [3.01s]
  PASS     hygiene     403 owned file(s) free of corporate mirrors and sha1- lockfile entries [1.93s]

10 passed, 0 failed, 1 skipped
GATE: PASS (partial: portability did not run — see reasons above)
```

## 9. Re-review ordering fix

The automated `@codex` review on PR #50 found that the writer emitted every completion beside its
calling assistant record in request order. A source with parallel calls whose results arrive in the
other order (calls A/B → results B/A), or with dialogue between a call and its result, therefore
presented a reordered history with no disclosed loss.

The writer now records each plan's source record index. `tool.execution_start` stays at the calling
record; `tool.execution_complete` is written when the record that carried its result is written, in
that record's own result order. A completion derived from the archive's `ResultContent` summary has no
source result record and stays beside its call. `TestCopilotSessionEmitsCompletionsAtTheirResults`
pins the A/B → dialogue → B/A case. Measured against a real Copilot CLI 1.0.125 session built from such
a Claude source (`ccc continue ... --verify load`):

```text
events: session.start, user.message "run both", assistant.message, tool.execution_start call_a,
        tool.execution_start call_b, user.message "between", tool.execution_complete call_b,
        tool.execution_complete call_a, assistant.message "done"
load:   verified — session/load replayed 3 dialogue record(s), 2 tool call(s) and 2 completion(s)
replay: user_message_chunk "run both", tool_call call_a, tool_call call_b,
        user_message_chunk "between", tool_call_update call_b, tool_call_update call_a,
        agent_message_chunk "done"
```

The harness preserved the interleaved order, so no ordering loss is recorded: the source sequence is
the target sequence, and `tool_start_instants` continues to name only the start's substituted instant.
