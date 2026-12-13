# Runtime Invariants & Target Contract — call/ccc

Detailed per-harness, dialogue-provenance, snapshot, selection, and source-binding invariants
referenced from [`AGENTS.md`](../AGENTS.md). Every rule here is binding; [`docs/core-design/README.md`](core-design/README.md)
and the active goal remain the higher-order contract.

## Target Writers, Verification States & Native Checks

- Every route (`--to codex`, `--to claude`, `--to pi`, `--to omp`, `--to opencode`, `--to dsh`,
  `--to copilot`) reports
  **converted / installed / natively resumable** as three separate states. "Resumable" is only ever
  `verification.load` or `verification.resume` returning `verified`; every omission or narrowing is
  named in `conversion.losses[]`.
- Native verification needs the target harness installed (and model access for a real turn), so it is
  **not** a gate step. Re-runnable scripts live in `.harness/`: `codex-native-check.py`,
  `claude-native-check.py`, `pi-native-check.py`, `omp-native-check.py`, and
  `opencode-native-check.py` (directions `claude-to-opencode` and `opencode-to-codex`),
  `dsh-native-check.py` (goal 0014's DeepSeek Harness ACP load and turn),
  `copilot-native-check.py` (goal 0015's two GitHub Copilot CLI directions: Claude Code into the CLI's
  own session-state with an ACP load and a fresh CLI turn, and the committed CLI fixture into Codex
  with its app-server load and turn),
  `vscode-copilot-native-check.py` (goal 0016's editor-session source into Codex), and
  `visualstudio-copilot-native-check.py` (goal 0017's trace source into Codex, including the
  usage-only refusal). Goal 0009d adds
  `codex-selected-native-check.py`, the selected arm beside the unflagged Codex check: it converts with
  `--select`, drives Codex's own app server, and asserts the selected markers are in the harness's view
  and the excluded marker is not; it reuses the unflagged harness's app-server client, configuration
  seeding and fixture-copy rule rather than growing a second one. Missing harnesses exit `2`
  (`RESULT: INCOMPLETE` on Pi/OMP/OpenCode; stderr reason on Codex/Claude).
- `.harness/claude-native-check.py --selection SPEC` is goal 0021's selected arm beside the unflagged
  Claude check: it converts the committed Codex rollout with `--select`, checks the report through the
  shared report reader, asserts the markers against the installed transcript's own decoded records and
  proves each excluded marker present in the copied source. The check's conversion and its `ccc inspect`
  read run against an archive isolated to the run's scratch directory (`AGENTSVIEW_DATA_DIR`), so a host
  archive of another data version cannot decide the verdict.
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
  The Codex route resolves no directory: a rollout's metadata always records one, so a source that
  recorded none takes the conversion's own directory (`ContinueOptions.WorkingDir`) and reports
  `session_cwd`, and a conversion with neither refuses (see *VS Code Copilot Source Rules*).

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
     A transform that clears the trace a reader rendered keeps this state:
     `Message.ContentRendersClearedThinking` says the rendering is still in `Content` with no trace to
     hold it, so those bytes are neither published as words nor deleted and the loss stays counted.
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

## DeepSeek Harness Target & Source Rules

- **Tested runtime:** DSH `0.1.2-alpha.4`. Its JSONL persistence writes format generation 0
  (`session.jsonl[.zstd]`, header `version: 0`); the inherited reader also reads generations 1–4, but
  this writer emits generation 0 only. A generation-4 source is read through the inherited provider
  (the model/selection, system/message and role-tool shapes are the reader's own) and is converted
  through the same route; a test pins that the written header stays 0 and no generation-4-only event
  is copied.
- **Target layout:** `<DSH_HOME>/sessions/<project-key>/<encoded-session-id>/session.jsonl.zstd`,
  where the project key and id segment are the harness's own spellings (separator runs collapse to a
  dash, other UTF-16 code units escape as `~XXXX`, the slug is bounded to 251 bytes). The first
  Zstandard frame holds exactly the header line; event lines follow in complete frames. The installer
  is exclusive (hard link) and never replaces an existing session. Because the harness's backend
  refuses a sessions root that mixes its two physical encodings (`checkRootEncoding`), an install into
  a home whose root already holds a plaintext `session.jsonl` is refused before anything is published;
  the writer emits the default zstd generation only.
- **Envelope:** each source prompt opens a turn; each assistant record is one step; a call and its
  recorded result are written inside that step (`tool/call`, then `tool/result`). A call whose result
  has no writable text is omitted and counted (`unpaired_tool_calls`) so the resumed provider never
  sees an unanswered call; a result with no pending call is counted (`unpaired_tool_results`).
- **Compaction:** DSH expresses compaction as surface replacement plus its own compaction events; this
  writer does not synthesize that pair. Records before the last boundary are not written
  (`pre_compaction_history`), the boundary is counted (`compaction_boundaries`), and post-boundary
  records continue — inactive history is not revived as active turns.
- **Provenance:** an assistant record's `source` names the route and model the read answered for that
  message (never a target endpoint); the resumed turn's model comes from the target home's own
  configuration. A source record with no model is written with the placeholder `unrecorded` and
  counted (`model_attribution_absent`).
- **Native resume:** 0.1.2-alpha.4 ships no profile with a resume flag. The native interface is the
  ACP profile (`dsh --profile acp`): `session/resume`, then `session/prompt`. The load arm drives a
  throw-away copy in a scratch home (a resume appends `session/end-seed` to the opened log) with the
  model-reaching variables removed and an unknown-id control. The load process starts in the scratch
  home, not the source workspace, so the harness's launcher cannot read a workspace `.env`; the resume
  request still names the session's recorded cwd. The control must initialize and answer
  `session/resume` with the harness's own invalid-params refusal; a crash, timeout or launch error is
  not a refusal. The turn arm uses the caller's environment and requires a completed stop reason plus
  visible log growth. The printed invocation starts that profile, and a format limit (`resume_interface`) and
  a report notice say the session id is resumed by the protocol.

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
  - Monotonic message clocks (`writer_shared.go`'s `entryClock`) count substitutions as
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
    `.harness/opencode-native-check.py --direction opencode-to-codex`.

## GitHub Copilot CLI Target & Source Rules (goal 0015)

- **Tested runtime:** GitHub Copilot CLI `1.0.125` (`copilot --version` prints `GitHub Copilot CLI
  1.0.125.`). A session is `<home>/session-state/<session-id>/`: `events.jsonl`, `workspace.yaml`, and
  the harness's own derived files. `COPILOT_HOME` selects the data directory (default `~/.copilot`).
  Copilot CLI is a different product and format from VS Code Copilot (`vscode-copilot`) and Visual
  Studio Copilot (`visualstudio-copilot`); none of the three shares a writer.
- **Target (`--to copilot`)**: writes `events.jsonl` and `workspace.yaml`, creates the session
  directory exclusively, and never touches `session-store.db` or a session's own `session.db`. The
  events are the observed native records this writer emits: `session.start` (identity, version,
  producer, start instant, `context.cwd`/`branch`), `user.message`, `assistant.message` (own
  `messageId`, the source's model as attribution, content and `toolRequests`), `tool.execution_start`
  and `tool.execution_complete` for each carried call, each record naming the one before it in
  `parentId`. A start sits at its calling record; a completion sits at the record that carried its
  source result, so parallel calls whose results arrive in the other order, and dialogue between a
  call and its result, keep their recorded sequence. Measured on 1.0.125, the ACP loader accepts
  `tool.execution_complete` after intervening records and replays that order. It emits no
  `session.shutdown`, usage, model-change or hook record: those are facts of a runtime that ran the
  session, and the converted history did not.
- **Tool outcomes:** a completion record requires a boolean `success`. A recorded success word is
  true, a recorded error word is false, and a result with no outcome word is written as completed (the
  source recorded no error; the same reading the unflagged OpenCode writer takes) and disclosed in the
  `tool_result_statuses` limit. A progress word (`started`) is not representable: its call is omitted
  and counted rather than completed under an invented outcome. A call with no recorded id, a result
  naming no written call, and a duplicate result the read answers twice are counted and never given
  identifiers this build invented; a start record is stamped with the call record's own instant and
  counted (`tool_start_instants`), and a completion is written only at its result record's position
  (or beside the call when the read supplies only a derived summary).
- **Loading and resuming:** the loader's own interface is ACP (`copilot --acp`): `session/load` replays
  the event log (measured: `session/resume` is method-not-found on 1.0.125; an unknown id is `-32002`
  "Resource not found"). The load arm drives a throw-away copy in a scratch home with credentials
  removed, asserts the replay holds every written text, call and completion, and requires the
  unknown-id control to be that refusal. The session's recorded working directory is required for
  filing, but the load request's `cwd` falls back to the scratch directory when the recorded directory
  does not exist on the verifying host, and the detail says so. The resume arm runs `copilot --resume
  <id> -p <prompt> --output-format json` and requires the harness's own `result` record, a completed
  exit and growth of the installed `events.jsonl`; it uses the caller's environment (the host's login
  is not copied). The printed invocation is `cd <cwd> && COPILOT_HOME=<home> copilot --resume <id>`,
  and its exec form adds `-p <prompt>`.
- **Source (`copilot:<id>` or the event log's path)**: read exclusively through the inherited AgentsView
  provider for `session-state/<id>/events.jsonl` (and the bare `<id>.jsonl` form), with its own
  registered root (`COPILOT_DIR`, `copilot_dirs`, else `~/.copilot`). The read answers the provider
  `copilot` (display name `Copilot`) and derives a project from `context.cwd` but records **no**
  working directory, so the Codex route fills it from the conversion's own directory and reports
  `session_cwd`. A completion's `ContentRaw` is the raw `result` object the record holds (the reader
  does not descend into it), a `tool.execution_start` is answered as an empty `started` result beside
  the terminal one, and every completion also yields a blank pairing-echo user record; the Codex route
  omits those empties and counts `empty_tool_results`. Call-bearing assistant records answer no
  dialogue projection and their Content is the reader's call rendering, so their text is
  `unresolved_dialogue`; text-only answers travel as `unprojected_dialogue`.

## VS Code Copilot Source Rules (goal 0016)

- **Source only (`vscode-copilot:<uuid>` or the document's path)**: read exclusively through the
  inherited AgentsView provider for VS Code's `workspaceStorage/<hash>/chatSessions/<uuid>.json` and its
  JSONL operation log (the growing form: a snapshot then property sets and array pushes), plus the
  `globalStorage` windows. **No VS Code target exists**: nothing writes a chat session back into the
  editor, and `--to vscode-copilot` is refused as an unsupported target.
- **Distinct identity**: the provider id `vscode-copilot` (display name `VSCode Copilot`) is a different
  source from the GitHub Copilot CLI (`copilot`, displayed `Copilot`) and Visual Studio Copilot
  (`visualstudio-copilot`). No reader, parser or archive path is shared by name.
- **What the read establishes**: no record answers a dialogue projection and no record carries a
  reasoning trace; a hidden invocation that shares its `toolCallId` with the visible one is answered
  once (the visible invocation the editor rendered), and the invocation's persisted display text and
  terminal `command` become the call's input. A chat-session document records a workspace name, never a
  working directory (`SourceIdentity.Cwd` is empty).
- **Dialogue**: an assistant record that carries calls has its `Content` built from the call's own
  rendering, so its text is `unresolved_dialogue` (omitted) and only the call travels; every text-only
  record travels as the reader's `Content` under `unprojected_dialogue` (carried-with-caveat).
- **Repeated tool ids**: the read can answer one `toolUseId` on two records. Both calls are written in
  the read's order under the source's id and counted (`repeated_tool_ids`, carried-with-caveat); no id
  is rewritten and no call is merged.
- **Working directory**: a Codex rollout's `session_meta` always records one, so the Codex route writes
  the directory the conversion ran from (`ContinueOptions.WorkingDir`, the CLI's process directory) when
  the source recorded none, and reports it as `session_cwd` (carried-with-caveat). With neither, the
  conversion refuses (`ErrNoTargetCwd`) before a file exists.

## Visual Studio Copilot Trace Source Rules (goal 0017)

- **Source only (`visualstudio-copilot:<conversation id>` or the trace file's path)**: read exclusively
  through the inherited AgentsView provider for Visual Studio Copilot's OpenTelemetry JSONL trace
  (`*_VSGitHubCopilot_traces.jsonl`, root from `VISUALSTUDIO_COPILOT_DIR` /
  `visualstudio_copilot_dirs`, else the provider's default `VSGitHubCopilotLogs/traces`). **No Visual
  Studio target exists**: nothing writes a Visual Studio-native session, and `--to
  visualstudio-copilot` is refused as an unsupported target.
- **Distinct identity**: the provider id `visualstudio-copilot` (display name `Visual Studio Copilot`) is
  a different source from VS Code Copilot (`vscode-copilot`, `VSCode Copilot`) and the GitHub Copilot CLI
  (`copilot`, `Copilot`); the three keep different provider ids, display names and session ids.
- **What the read establishes**: a user prompt from a chat span's `gen_ai.input.messages` (deduplicated
  per `copilot_chat.root_request_id`, so a multi-step turn records it once), assistant text from
  `gen_ai.output.messages`, a tool call from the chat part that names it, and that call's result from the
  `execute_tool` span carrying the same `gen_ai.tool.call.id`. No record answers a dialogue projection or
  a reasoning trace, and a trace records no working directory.
- **Dialogue**: a record the reader renders from a tool call is `unresolved_dialogue` (omitted) -- the
  conversion writes the call and its result, never the rendering as the model's words; every text-only
  record travels as the reader's `Content` under `unprojected_dialogue` (carried-with-caveat).
- **No transferable conversation**: a resolved source the provider reads in full whose complete parse
  produces no session (usage-only spans: token counts and a model id, no prompt/response/tool) is refused
  with `ErrNoTransferableConversation` (wrapped with `ErrNotFound`, so an archive may still answer the
  reference). `ccc continue --json` reports `state: "no-transferable-conversation"` and writes no target
  session; `inspect` names the same answer. `ccc` never derives turns from token counts or span metadata.
- **Container boundary**: a conversation is a virtual member of the trace file (`<trace>#<id>`), so
  `source.boundary` is `not-taken` and `installation.source_check_state` is `not-verified`; immutability
  is checked on the trace root's own files by digest (the native check), because no single file holds the
  member's bytes alone.
- **Working directory**: the Codex route fills the trace's missing directory from
  `ContinueOptions.WorkingDir` and reports `session_cwd` (carried-with-caveat); with neither, the
  conversion refuses (`ErrNoTargetCwd`) before a file exists.

## Snapshots & Repeatable Handoffs

- Every conversion is a snapshot at one source boundary; repeating it writes another fresh target
  session and never merges into an existing target or mutates the source.
- Reports state the source file's sha256, size, `read_coverage` (size match against the read's
  snapshot; mismatches disclosed), and—for declared appended-line transcripts whose bytes match—line
  offset end and `boundary.unterminated_tail_bytes` (disclosed in warnings and human output without
  claiming inclusion or exclusion). Compressed containers report digest and size with no line offsets.

## Selection, Closure & Source Binding (0009 Series)

- **Read → binding seam (`0009b`; the Codex rollout from `0021`)**: for the characterized Claude Code
  surfaced document (and, from goal 0021, the Codex rollout's own transcript read) when that provenance
  is stated, freezes the snapshot and mints **unforgeable handles** per
  surfaced record and result. Production writers consume only the binding; every accessor returns
  detached values. Any fact the read does not establish is permanently `unknown`/`unestablished`—no
  downstream layer may upgrade it or infer origin from ID shape/suffix. Non-surfaced records
  (superseded retry siblings, merged chunks, trimmed prefixes, pre-projection collisions) are a
  declared limit (`docs/goals/archive/0009b-source-binding.md`). Uncharacterized providers remain
  `unestablished` until their own route increments (`0019`–`0021`); adding per-dialect inference in
  the binding is an abstraction-boundary failure. The Codex characterization links a record's folded
  output to the invocation unit that record holds (one non-empty id's per-file `apply_patch` rows are
  one unit; a repeated id across records stays ambiguous), and establishes no identity or branch
  membership, because the carried Codex reader states neither.
- **Unflagged writer lowering**: the legacy line-walk used by unflagged writers remains separate
  writer lowering for D1 baseline compatibility; the binding must not read it and no structure may
  conflate lowering with established source truth.
- **Selection & closure (`0009c`)**: `ccc/internal/ccc/selection.go` resolves invocation closure by
  construction before any writer sees the stream—carried calls and linked results cross together,
  unlinked results and empty planned records are explicitly omitted and counted, and result-before-call
  ordering is refused (`ErrUnrepresentableOrder`). Each occurrence carries one typed triple
  (established / required / planned).
- **Codex lowering & acceptance (`0009d`)**: the flags are performed on the reference pair (Claude Code
  → Codex; and, from `0018`/`0019`, on Claude Code → Pi and Claude Code → OMP below) and only over the
  characterized transcript read; an archive projection or any other provider is refused by name, because
  the closure's facts exist only for that read. The Codex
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
  the installed file against the written items and, only then, the plan (`structure.selection`). The strict arm is the selector's, unchanged.
- **Pi lowering (`0018`)**: the flags are performed on Claude Code → Pi beside the reference pair and only
  over the same characterized transcript read. `ConvertSelectedToPiSession` walks the read's records in
  order (the records the selection omits register their place and write nothing), so each delivered entry
  hangs off the source's own parent through the records the conversion did write — the place the
  unflagged writer gives an omitted record — and never off the entry before it on the reduced stream.
  Only a unit's linked result is written and the archive's derived summary is not, so a call whose
  progress event the selection omitted stays counted outstanding instead of being published as a
  completed outcome. A delivered compaction boundary publishes the boundary alone and counts the calls
  and planned results it accounts for (`compaction_record_tool_evidence`), repeated in the record's
  disposition row; a closed unit with one side on the boundary and the other outside it refuses. After
  every delivered record the writer checks that each recorded call and each planned result was written
  or counted and that at least one item was placed, refusing the whole selection by name otherwise; every
  item is checked against the closure's own records and units, and the structural read-back derives the
  same plan check from the installed file. The entry written last is asked of the seam's membership
  answer, so a read establishing it off the source's line refuses (`ErrUnrepresentableLeaf`) and the
  unflagged line walk is never consulted on this path. Every delivered record is also asked of the tree
  the writer built: an entry that does not sit on the chain from the last written entry through
  `Entry.Parent`, with no stated source line for its place, refuses the same way (`ErrUnrepresentableLeaf`)
  — a linear-parse read may be a projection whose ancestry places the record on a branch the reduced
  stream does not hold.
- **OMP lowering (`0019`)**: the flags are performed on Claude Code → OMP beside the reference and Pi
  routes and only over the same characterized transcript read. `ConvertSelectedToOMPSession` is the same
  family walk `0018` established — the read's whole record stream is walked, only the closure's records
  produce entries, the source's own relations place them, and a delivered record that places no evidence,
  loses a recorded call or splits a boundary unit refuses the whole selection by name, naming OMP as the
  route that refused. What is OMP's own is not shared with Pi and is not weakened either way: the file
  opens with its title slot, a session-level `model_change` binding carries the target home's own
  `<provider>/<model>` answer and stands on the walk the loader makes from the file's leaf, and every
  assistant record — a source answer's entry and the entry the writer synthesizes for carried calls alike
  — states the target home's own provider and a non-empty model (the source's model where the record
  recorded one, the target home's configured id where it recorded none). The source's harness label
  (`claude`) is never written as an endpoint. The structural read-back derives the same plan check
  (`structure.selection`) from the installed file, and the native arm asserts the selected history
  against OMP's own `get_messages` answer and the target-projection provider on every assistant record.
- **OpenCode lowering (`0020`)**: the flags are performed on Claude Code → OpenCode beside the other
  three routes and only over the same characterized transcript read. `ConvertSelectedToOpenCodeSession`
  walks the read's whole record stream and writes one message per carried record into the harness's own
  import document; each surfaced record keeps a disposition row. The harness's tool part is the call's
  **single outcome slot**: only a closed unit's recorded result is written, and a unit whose result has
  no truthfully writable state (no recorded status word, a progress event, a third status word, empty or
  whitespace-only text) refuses the whole selection by name while planning, before any message is
  written, rather than publish the call under an invented state; a unit whose call and result are both
  read on a compaction boundary is instead counted by that message's evidence category, because the
  boundary writes no tool part; a call the source left undischarged is omitted and counted, never
  completed. A result occurrence crosses inside the call's message while the item is attributed to the
  record it was read on, so each row's item count is the occurrence's own. Every assistant message — a
  source answer's and the synthesized carried-call message alike — carries `time.completed` (the
  importer silently drops one that does not). A delivered compaction boundary publishes the boundary
  alone and counts the calls and planned results it accounts for
  (`compaction_record_tool_evidence`); a boundary-split unit refuses. A delivered record the read
  established off the source's line refuses (`ErrUnrepresentableLeaf`) because a flat conversation has
  no branch to hold it. The structural read-back derives `structure.selection` from the installed
  store and, on a selected conversion, compares each part's outcome word, naming the word beside the
  text's digest when they differ. The route's source-kind immutability is asserted on `session export`
  records, never the database file's bytes (its WAL handling moves them); the native arm asserts the
  selected history and `time.completed` against `opencode session export --standalone`'s own answer.
- **Codex source direction (`0021`)**: the flags are performed on Codex → Claude Code, the source
  direction of the reference pair. `ConvertSelectedToClaudeTranscript` walks the read's whole record
  stream — the records the selection omits register their place and write nothing — so each delivered
  entry hangs off the entry of the record the source named as its parent, and only the closure's results
  are written (the archive's derived summary never is). A delivered record the read establishes off the
  source's own line is omitted and counted (`inactive_branch_records`), its row planned `omit` and its
  lost category named; writing it would chain it to the place its raw relation resolves to, and where
  that place is a compaction boundary's synthesized summary record the abandoned branch would read as
  post-compaction history. A closed unit recorded on a boundary refuses, because the transcript's
  boundary pair carries the summary and no tool evidence. A delivered record whose own text has no
  truthful record (system/other-role, unestablished, non-dialogue, whitespace-only) refuses the whole
  selection by name; every written item carries its source position and the structural read-back derives
  `structure.selection` from the installed transcript. The source's pairing is carried by the binding:
  a record's folded `function_call_output` links to the invocation unit that record holds (the
  per-file `apply_patch` rows are one unit), and a result recorded elsewhere falls back to an id exactly
  one unit carries. An event the read surfaces without a call id (for example a `subagent_notification`)
  is a declared ID-less limit: it crosses as its own record with no occurrence to link, and the closure
  never invents one. The native arm (`.harness/claude-native-check.py --selection`) asserts the selected
  history against the installed transcript's own decoded records; the off-line shape is synthetic and
  declared (`Q-0021-01`), because the carried Codex reader states no branch membership.
- **Scope**: goal 0009's reference route is Claude Code → Codex, and goal 0018 carries the same flags to
  Claude Code → Pi; goal 0019 carries them to Claude Code → OMP; goal 0020 carries them to Claude Code →
  OpenCode; goal 0021 carries them to the source direction, Codex → Claude Code.

## Persisted Reasoning Traces (0013)

- **Opt-in, five seam routes, characterized read.** `--reasoning drop|preserve|excerpt|note` (exact,
  case-sensitive) plus `--reasoning-regions`, `--reasoning-preserve` and `--reasoning-max-bytes` are
  accepted only on `claude → codex|pi|omp|opencode` and `codex → claude`, and only over a characterized
  transcript read (`read_from == "source"`). Pair, mode/flag grammar and target capability are answered
  before any source is opened; an archive projection is refused after the read
  (`ErrReasoningSourceUnsupported`, exit `1`) with nothing written.
- **Target capability is honest.** `pi`, `omp` and `opencode` persist an unsigned plaintext trace, so all
  four modes apply. `codex` and `claude` keep reasoning only as provider-encrypted items or
  provider-signed `thinking` blocks: `drop` and `note` are supported, and `preserve`, `excerpt` or
  `--reasoning-preserve` are refused by name (`ErrReasoningTargetUnsupported`, exit `2`). No signature
  or encrypted payload is ever fabricated.
- **Transform core.** It acts only on `Message.Thinking` already surfaced by the inherited reader,
  never reads source bytes for a trace, never mutates the source, and writes through `dialogueOf` /
  `applyDialogueText`. `drop` clears the trace (and withholds a reasoning-only record it empties);
  `preserve` keeps eligible traces verbatim (and drops those outside `--reasoning-regions` under
  `preserve`); `excerpt` bounds a trace with a `[ccc:reasoning mode=excerpt …]` header at a UTF-8 rune
  boundary; `note` moves it into visible assistant dialogue inside
  `[ccc:reasoning mode=note …]…[/ccc:reasoning]` and clears `Thinking`. Non-assistant traces and
  compaction boundaries are skipped except for `drop`, which clears a non-assistant trace and clears a
  boundary's trace while keeping the boundary itself intact.
- **Pipeline order.** `read → select → redact → reasoning → compact → summarize → lower`. With
  `--redact` also active, redaction scans every carried `Message.Thinking` the reasoning request does
  not drop (respecting `--redact-regions` / `--redact-preserve`), records the spans under
  `kind: "reasoning_trace"` with a `redacted_reasoning` loss, and computes the note/excerpt digest over
  the post-redaction bytes. A dropped trace is never scanned because it is emitted nowhere. Standalone
  `--redact` without `--reasoning` keeps Goal 0012's behavior and disclosure unchanged.
- **Implicit runs reuse the delivery machinery.** Without `--select`, the carried set is the unflagged
  conversion's own active-line/withheld filtering; a modification yields a `closeDeliveredStream`
  product (withheld records, inactive-branch and unresolved-parent counts preserved) and an explicit
  selection is `rebindSelection`-ed, so no writer re-derives call↔result pairing. A run that modifies
  zero traces falls back to the ordinary identity lowering and still emits `conversion.reasoning`.
- **Audit.** `conversion.reasoning` carries the mode, effective budget, target capability, eligible /
  preserved / not-applicable regions, affected ordinals, one row per carried trace (ordinal, position,
  role, reasoning-only, action, omission/truncation flags, byte counts and full digests) and reconciled
  totals. No field, warning or diagnostic ever holds raw trace text; empty collections are `[]`.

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
- **Platform, Python-floor & import test rules**: `.harness/tests/` must be host-independent, Python
  >= 3.11, and standard library only except the suite's declared test-only parser (`yaml`, PyYAML,
  installed by the gate workflow); `.harness/*.py` stay standard library only (enforced by
  `test_python_floor.py` and empty-`PATH` / simulated-Windows child reruns). Go tests must drive
  target harnesses through seams rather than requiring installed
  binaries, resolve configured roots via `pathutil.ResolveAbsolute`, and assert rendered resume lines
  with shell-unsafe homes (e.g. `shellUnsafeHome` in `ccc/cmd/ccc/main_helpers_test.go`).
