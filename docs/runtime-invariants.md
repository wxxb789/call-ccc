# Runtime Invariants & Target Contract — call/ccc

Detailed per-harness, dialogue-provenance, snapshot, selection, and source-binding invariants
referenced from [`AGENTS.md`](../AGENTS.md). Every rule here is binding; [`docs/core-design/README.md`](core-design/README.md)
and the active goal remain the higher-order contract.

## Target Writers, Verification States & Native Checks

- Every route (`--to codex`, `--to claude`, `--to pi`, `--to omp`, `--to opencode`) reports
  **converted / installed / natively resumable** as three separate states. "Resumable" is only ever
  `verification.load` or `verification.resume` returning `verified`; every omission or narrowing is
  named in `conversion.losses[]`.
- Native verification needs the target harness installed (and model access for a real turn), so it is
  **not** a gate step. Re-runnable scripts live in `scripts/`: `codex-native-check.py`,
  `claude-native-check.py`, `pi-native-check.py`, `omp-native-check.py`, and
  `opencode-native-check.py` (directions `claude-to-opencode` and `opencode-to-codex`). Goal 0009d adds
  `codex-selected-native-check.py`, the selected arm beside the unflagged Codex check: it converts with
  `--select`, drives Codex's own app server, and asserts the selected markers are in the harness's view
  and the excluded marker is not; it reuses the unflagged harness's app-server client, configuration
  seeding and fixture-copy rule rather than growing a second one. Missing harnesses exit `2`
  (`RESULT: INCOMPLETE` on Pi/OMP/OpenCode; stderr reason on Codex/Claude).
- Pi and OMP checks drive their harness RPC loader against a **throw-away copy** of the converted
  bytes (a load appends records to the opened session) and read `get_state`/`get_messages` beside an
  unknown-id control arm. The OMP check's scratch data directory carries a run-local placeholder
  `apiKey` so load verification needs no caller credential.
- The Codex check also runs goal 0004's repeat scenario: convert a *copy* of the fixture, load it,
  append the committed `ccc/internal/ccc/testdata/growth/` fragment to the copy, convert again, and
  verify Codex's loader opens the second session with the appended turn while the first session's
  bytes did not move (`--repeat-resume-prompt` runs one real turn in the second session).

## Tree & Line Relations, Leaf Checks, and Project Directories

- **Tree targets** (Pi JSONL, Claude Code transcript) preserve the *source's* own tree: each entry
  hangs off the parent the source named, so the target's loader walks the source's active path while
  inactive branches remain off-path history.
- **Linear targets** (Codex rollout) write the source's active line and omit off-line records
  (`inactive_branch_records`). Unresolved parent relations are counted (`unresolved_source_parents`)
  on both tree and linear routes.
- **Pi-family parent projection**: a record the Pi-family readers answer as hanging off a tool-call
  message is chained through the intervening tool result and counted (`unresolved_source_parents`)
  where the projection cannot settle which of the two the record named. Exact answers (e.g. Claude's
  `parentUuid`) are not projected. An omitted record keeps its resolved walk position so descendants
  follow that place.
- **Selected leaf guard**: a source whose selected leaf the target loader would not reach (the last
  written entry is off the line answered by the read's last record) is refused
  (`ErrUnrepresentableLeaf`). For Pi-family sources, `ccc/internal/ccc/pi_source_leaf.go` walks the
  source file's own entry path to reconcile skipped entries (`branch_summary`, `custom_message`) with
  the read's last message; unknown kinds on the active path are refused, and absent source files are
  disclosed in warnings.
- **Working-directory-scoped discovery**: Claude Code and Pi resolve session IDs through the project
  directory spelled from the process `cwd`; a source with no recorded `cwd` is refused
  (`ErrNoTargetCwd`). Oh My Pi uses its own spelling (`OMPProjectDir`: `-…` under home, `-tmp…` under
  temp, `--…--` elsewhere) and relocates Pi-spelled files itself. Pi/OMP resume commands explicitly
  set `PI_CODING_AGENT_SESSION_DIR` so printed commands, verified lookups, and installation agree.

## Dialogue Provenance (`ccc/internal/ccc/dialogue_provenance.go`)

Every target writer reads message text through `dialogueOf`.

- **Projected dialogue**: when the read supplies `parser.ParsedMessage.DialogueText`
  (`Message.DialogueProjected`), that projection is the whole answer—including an explicitly empty
  projection. `Content` is never read beside a projection.
- **No inferred stripping**: readers write thinking traces verbatim between `[Thinking]…[/Thinking]`
  markers (`agentsview/internal/parser/zcode.go` does not escape inner closers), so flattened bytes
  cannot be reliably un-mixed. Nothing is removed from `Content` by inference.
- **Three unprojected states**:
  1. Reader is not in `thinkingRenderingReaders` (keyed by **session label**, one entry per label),
     or the read recorded no trace (`Message.Thinking` empty) and no calls: `Content` travels as-is
     and is counted as `unprojected_dialogue` (carried-with-caveat). Unknown labels take this state.
  2. `Content` is not the record's own bytes (a `thinkingRenderingReaders` label with a trace, or a
     record carrying calls whose renderings may be inlined): nothing is written and nothing is
     deleted. Tool evidence and recorded reasoning still travel; the record is counted as
     `unresolved_dialogue` (omitted).
  3. `Content` is byte-for-byte the reader's rendering of the record's whole trace: the record has no
     dialogue and the trace is not double-carried.
- Upstream updates that add a trace-rendering reader must add every label it serves to
  `thinkingRenderingReaders` (`docs/upstream.md`).

## Model & Provider Bindings

- Conversions never write the source's provider as the target's own and never copy credentials or
  login stores.
- **Codex**: records the target home's configured model provider (asked of Codex) and no model.
- **Claude Code**: no provider field; reports `model_provider_binding` as a format limit.
- **Pi**: carries each source message's model with no provider (disclosed as unanswerable
  attribution); printed resume command passes no provider/model flags.
- **Oh My Pi**: requires a resolvable `<provider>/<model>` binding (`SessionModelRestoreError`
  otherwise). Queries the target harness for `<provider>/<model>` and writes non-empty `model` and
  `provider` on every assistant record (source model where present, else target default; target
  provider). Dry runs / missing binary omit them and disclose every absence. Opens with the 256-byte
  fixed-width empty title-slot line.

## OpenCode Target & Source Rules

- **Target (`--to opencode`)**: sessions live in `<XDG data home>/opencode/opencode.db`, never
  written via direct SQL. Installs strictly via `opencode session import … --directory <cwd> --standalone`.
  - Measured importer rules (OpenCode 2.2.5): assistant messages require `time.completed` (otherwise
    silently dropped) and a `model` member (empty `id` allowed); tool `state.input` preserves key
    order without whitespace (canonicalized in structural comparison).
  - Tool result timestamps use `ToolResult.Timestamp` when present, else fall back to the containing
    record (`result_completion_fallbacks`); out-of-order timestamps earlier than call `created` clamp
    up to `created` (`result_completion_adjustments`). Routes that state only the containing instant
    also report `result_record_instants`; unrepresentable `tool_result_sources` and
    `subagent_session_links` are counted on every route.
  - Monotonic message clocks (`route_shared.go`'s `entryClock`) count substitutions as
    `substituted_record_instants`; a tool part's completion raises only session `time.updated`, not
    later messages' `created` floor.
  - Load verification uses `session export` (never `run`, which creates missing sessions). Every
    printed/executed OpenCode command places `--standalone` immediately after the subcommand (never
    past `--`) and pins both data root and `OPENCODE_DB`.
  - Failed/timed-out imports are reconciled (check `Imported session: <id>` output, then `session export`),
    reporting `unresolved` unless the store confirms absence. Native check planting follows the same
    reconciliation and only deletes its own exact fixture.
- **Source (`opencode:<id>` or `<db>#<id>`)**: read via the inherited AgentsView OpenCode provider
  (`OPENCODE_DIR`, `opencode_dirs`, else `~/.local/share/opencode`).
  - OpenCode v2 reader renders `reasoning` into `Content` with no trace/projection →
    `unprojected_dialogue`; completed tool parts emit a textless progress event omitted and counted
    (`empty_tool_results` on Codex/Claude); session controls (`idle`, model/agent switches) are not
    returned by the reader.
  - Container-member boundary: `source.boundary` is `not-taken`, `installation.source_check_state` is
    `not-verified`, and immutability is verified via `session export` before/after (not DB file bytes).
  - Committed fixture is an export document (`ccc/internal/ccc/testdata/fixtures/opencode/<id>.json`),
    materialised via `ccc/internal/ccc/opencodefixture` in Go tests and via `session import` in
    `scripts/opencode-native-check.py --direction opencode-to-codex`.

## Snapshots & Repeatable Handoffs

- Every conversion is a snapshot at one source boundary; repeating it writes another fresh target
  session and never merges into an existing target or mutates the source.
- Reports state the source file's sha256, size, `read_coverage` (size match against the read's
  snapshot; mismatches disclosed), and—for declared appended-line transcripts whose bytes match—line
  offset end and `boundary.unterminated_tail_bytes` (disclosed in warnings and human output without
  claiming inclusion or exclusion). Compressed containers report digest and size with no line offsets.

## Selection, Closure & Source Binding (0009 Series)

- **Read → binding seam (`0009b`)**: for the characterized Claude Code surfaced document (and only
  when that provenance is stated), freezes the snapshot and mints **unforgeable handles** per
  surfaced record and result. Production writers consume only the binding; every accessor returns
  detached values. Any fact the read does not establish is permanently `unknown`/`unestablished`—no
  downstream layer may upgrade it or infer origin from ID shape/suffix. Non-surfaced records
  (superseded retry siblings, merged chunks, trimmed prefixes, pre-projection collisions) are a
  declared limit (`docs/goals/archive/0009b-source-binding.md`). Uncharacterized providers remain
  `unestablished` until their own route increments (`0018`–`0021`); adding per-dialect inference in
  the binding is an abstraction-boundary failure.
- **Unflagged writer lowering**: the legacy line-walk used by unflagged writers remains separate
  writer lowering for D1 baseline compatibility; the binding must not read it and no structure may
  conflate lowering with established source truth.
- **Selection & closure (`0009c`)**: `ccc/internal/ccc/selection.go` resolves invocation closure by
  construction before any writer sees the stream—carried calls and linked results cross together,
  unlinked results and empty planned records are explicitly omitted and counted, and result-before-call
  ordering is refused (`ErrUnrepresentableOrder`). Each occurrence carries one typed triple
  (established / required / planned).
- **Codex lowering & acceptance (`0009d`)**: the flags are performed **only** on the reference pair
  (Claude Code → Codex) and only over the characterized transcript read; an archive projection or any
  other provider is refused by name, because the closure's facts exist only for that read. The Codex
  route's `ConvertSelected` lowers the closure's `closedRecord`s and `closedUnit`s directly (never a
  second selector pass or conversion): only carried records are written, a record's **established**
  off-line membership is refused while unestablished membership is not reconstructed from the unflagged
  line walk, only a unit's linked result is written, and a
  required record that yields no target item, drops its own text, loses a recorded call, or a unit whose
  result has no truthfully writable output refuses the **whole selection** before installation
  (`ErrUnrepresentableSelection`, naming the ordinal and the writer's own loss category). Every written
  item is checked against the closure's own records and units before installation, so an orphan or
  misattributed item is refused independently of the writer's labels. The conversion report carries the
  selection's classes and one `record_dispositions` row per source record (position, ordinal,
  requirement, plan, disposition, item count, narrowed categories); the structural read-back verifies
  the installed file against the written items and, only then, the plan (`structure.selection`). The strict arm is the selector's, unchanged; the other three target
  routes arrive with goals `0018`–`0021`.
- **Scope**: goal 0009's reference route is Claude Code → Codex; Pi, OMP, OpenCode, and Codex-as-source
  are separate later increments.

## Contractive Review Bound

- Operative predicate: `conductor.py:contractive_breach` (instrument v2). A fix round trips it when:
  whole diff grows > 25% and > 128 KiB; executable surface (implementation + gate/checker scripts,
  tests discounted) grows > 25% and > 30 KiB; P0/P1 count rises while executable surface grows >= 16 KiB;
  checker portion grows > 50% and >= 4 KiB (oracle lock); or a harness-only increment breaches its
  lower checker floor.
- A trip is an **abstraction-boundary failure** to report and re-decompose, never a budget to raise.
  Older raw rules ("whole diff > 25%", "findings must strictly decrease") are retired as mechanical
  predicates; class-level convergence stays an operator/consult judgment.

## Comments & Test Discipline

- **Comments: zero by default, never an excuse.** Express *what* through names, types, small
  functions, and assertions; strip doc-comment boilerplate, `Arrange/Act/Assert` banners, step
  labels, commented-out code, and drifted comments in touched hunks. Keep only 1–2 line *why*
  comments for blast-radius hazards, external magic values/quirks, published contract links, or
  machine/build directives.
- **Platform & Python-floor test rules**: `scripts/tests/` must be host-independent, stdlib-only
  Python >= 3.11 (enforced by `test_python_floor.py` and empty-`PATH` / simulated-Windows child
  reruns). Go tests must drive target harnesses through seams rather than requiring installed
  binaries, resolve configured roots via `pathutil.ResolveAbsolute`, and assert rendered resume lines
  with shell-unsafe homes (e.g. `shellUnsafeHome` in `ccc/cmd/ccc/main_test.go`).
