# Plan — 0015: GitHub Copilot CLI continuation (both directions)

Contract: [`docs/goals/archive/0015-github-copilot-cli-continuation.md`](../goals/archive/0015-github-copilot-cli-continuation.md).
Evidence: [`docs/evidence/0015-github-copilot-cli-continuation.md`](../evidence/0015-github-copilot-cli-continuation.md).
Citations: [`docs/evidence/0015-citations.tsv`](../evidence/0015-citations.tsv).

Tested runtime: **GitHub Copilot CLI 1.0.125** (`copilot --version` → `GitHub Copilot CLI 1.0.125.`), the
mise-installed binary on this host. Sessions live at `<COPILOT_HOME>/session-state/<id>/events.jsonl`
beside `workspace.yaml`; the harness's own derived `session-store.db` is never written.

## What already exists (and is not touched)

- The carried AgentsView `copilot` provider reads the CLI's `events.jsonl` (and the bare
  `<id>.jsonl` form) and archives it through the unchanged SQLite path. The source direction
  (`copilot:<id> --to codex`) is therefore a normal read through `internal/ccc`.
- Copilot CLI is a different product from VS Code Copilot (`0016`) and Visual Studio Copilot
  (`0017`); their providers, labels and tests stay untouched except that `copilot` is now a writable
  target.

## Observed facts (1.0.125)

- `copilot sessions list --json` lists a hand-written `session-state/<id>` whose `workspace.yaml`
  exists, with no `session-store.db`.
- The harness's own loader interface is ACP (`copilot --acp`): `session/load` replays the event log;
  `session/resume` is method-not-found; an unknown id is `-32002` "Resource not found".
- A completion record requires a boolean `success` (a null/string is a load error); `model`,
  `providerId`, `turnId` and `session.shutdown` are optional for loading and resuming.
- `copilot --resume <id> -p <prompt> --output-format json` appends a real turn to the same
  `events.jsonl` and prints a top-level `result` record carrying `exitCode`.
- The inherited reader answers a completion's `ContentRaw` as the raw `result` object, adds an empty
  `started` result per `tool.execution_start`, and emits a blank pairing-echo user record per
  completion; it records no working directory (it derives a project from `context.cwd`).

## Target direction (Claude Code → Copilot CLI)

1. `copilot_target.go`: emit `session.start`, `user.message`, `assistant.message` (source model as
   attribution, content, `toolRequests`), `tool.execution_start` and `tool.execution_complete` per
   carried call, each naming the previous record in `parentId`. No shutdown/usage/model-change/hook
   record. A result with no outcome word is completed (OpenCode's disclosed reading); a progress word
   omits the call; id-less calls and orphan results are counted.
2. `copilot_wire.go`: the observed record shapes and the `workspace.yaml` renderer (quoted scalar for
   `cwd`).
3. `copilot_install.go`: `COPILOT_HOME`/`~/.copilot` resolution, an exclusive session directory with
   hard-linked `events.jsonl` and `workspace.yaml`, and a structural read-back through the inherited
   Copilot reader (including the writer's own `result` object projection).
4. `copilot_verify.go`: probe (`--version`), an ACP load arm (`session/load` on a throw-away copy with
   credentials removed, unknown-id control, replay comparison, installed bytes untouched) and a resume
   arm (`--resume -p`, the harness's own result record, session growth).
5. `acp_client.go`: the DSH load arm's ACP client is shared by both arms instead of duplicated.
6. Route registration, CLI/help text, and `.harness/copilot-native-check.py`.

## Source direction (Copilot CLI → Codex)

1. Commit one sanitized native fixture under
   `ccc/internal/ccc/testdata/fixtures/copilot/session-state/<id>/` (events.jsonl and workspace.yaml),
   written by `internal/ccc/fixturegen`.
2. Read it through the inherited provider; assert identity, label, counts, calls, statuses and the
   raw result-object answer.
3. Convert to Codex with the existing writer; assert the rollout holds the prompts, answers, calls and
   outputs, that the source tree is unchanged, and that the missing cwd is disclosed as `session_cwd`.
4. Native arm: install into a scratch `CODEX_HOME`, open it through Codex's app server
   (`thread/resume` + `thread/read`), and run one real `codex exec resume` turn when the host allows.

## Verification

- `go test -tags fts5 ./internal/ccc ./cmd/ccc`
- `.harness/upstream-parity.py` and `.harness/gate.py` (plus the suite under `.harness/tests/`)
- `.harness/copilot-native-check.py --direction claude-to-copilot --resume-prompt …`
- `.harness/copilot-native-check.py --direction copilot-to-codex --codex-resume-prompt …`

## Bounds carried

No change to the carried tree, the archive schema, the frozen oracle, or the selection seam. Copilot
CLI gets no selection/compaction/summary/redaction/reasoning lowering; those flags are refused on its
pairs by the existing gate. The writer never touches `session-store.db`, never copies credentials, and
never writes a `session.shutdown`/usage record for a runtime that did not run the history.
