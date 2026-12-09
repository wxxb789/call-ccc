# Evidence — 0017 — Continue available Visual Studio Copilot trace history elsewhere

Branch `wxxb789/ccc-0017-s1` at base `5b1bd819` (`main` after #40). Contract:
[`docs/goals/archive/0017-visual-studio-copilot-source-continuation.md`](../goals/archive/0017-visual-studio-copilot-source-continuation.md);
plan: [`docs/plans/0017-visual-studio-copilot-source-continuation.md`](../plans/0017-visual-studio-copilot-source-continuation.md);
citations: [`0017-citations.tsv`](0017-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, Codex `0.174.0`, the carried
AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`. The Go steps ran with the WinLibs UCRT GCC on
`PATH` and `CGO_ENABLED=1`; the toolchain is outside the repository. Every host path this record quotes is
spelled `<repo>`, `<go tool>`, `<codex.exe>`, `<upstream cache>` or `<scratch>`, and the native run's own
thread id is spelled `<thread>`, as `docs/conventions.md` requires. Output is quoted verbatim where this
record quotes output; a partial quote is marked where it is cut.

## 1. What the increment changed

- **`ccc/internal/ccc/fixturegen/visualstudio_copilot.go`** (new, 166L), `fixturegen/main.go` (+3L) and
  **`ccc/internal/ccc/testdata/fixtures/visualstudio-copilot/`** — two sanitized OpenTelemetry JSONL
  traces under the provider's own trace root: one two-turn conversation (each turn a call-producing chat
  span, the `execute_tool` span that ran the call and recorded its result, and the chat span that answered
  after the tool), and one usage-only trace (token counts and a model id, no prompt/response/tool). No
  host path appears in either file.
- **`ccc/internal/ccc/reader.go`** (+24L) and **`inspect.go`** (+6L) — `ErrNoTransferableConversation`,
  wrapped with `ErrNotFound`, for a source the provider resolved and read in full that produced no session
  *because the source records none*: the condition requires the provider's own `SkipNoSession` reason and
  no excluded sessions, so an unsupported source, an all-malformed transcript and a provider failure are
  not reported as it. `inspect` names that answer instead of "no readable source session". No carried file
  changed.
- **`ccc/cmd/ccc/main.go`** (+39/−2) — the help paragraph for `visualstudio-copilot` (the trace, the
  usage-only answer, the three Copilot sources' distinctness, no Visual Studio target), the example, the
  Codex cwd sentence, and the `--json` refusal document
  (`state: "no-transferable-conversation"`).
- **`ccc/internal/ccc/visualstudio_copilot_source_test.go`** (new, 775L) — the read's identity, project,
  no cwd, counts, prompts, plain answers, calls and recorded results; traceability of every text-only
  record to a span's own messages and of every call/result to its `execute_tool` span; the three Copilot
  sources' distinct labels and no target; id and trace-path resolution; the Codex conversion's counted
  loss rows (`unresolved_dialogue`, `unprojected_dialogue`, `session_cwd`), the container boundary, the
  installed file's own records and source immutability; the usage-only refusal through the reader,
  `inspect` and `Continue`; a temp partial trace whose chat step records a call and no `execute_tool` span
  (no invented result, the gap counted); the no-cwd refusal.
- **`ccc/internal/ccc/fixtures_test.go`** (+125L) — the refusal's boundary through a fixed provider: only
  a complete `SkipNoSession` read with no excluded sessions answers it (an unsupported source and an
  all-malformed transcript are absence, source errors a provider failure), and the refusal still travels
  with `ErrNotFound` so a run reads the session from an archive that holds it.
- **`ccc/cmd/ccc/main_test.go`** (+111L) — the CLI's human block (source display name, target id, printed
  resume, loss rows), its JSON identity, the usage-only refusal document, the refused
  `--to visualstudio-copilot`, and the help claims.
- **`ccc/internal/ccc/readeroracle/main_test.go`** (+104L) — the native arm's expectation oracle for this
  source: the reader's own prompts/answers/calls for the committed trace, the wire fields the check reads,
  and the usage-only refusal.
- **`scripts/visualstudio-copilot-native-check.py`** (new, 541L) — the re-runnable native arm; every source
  expectation is the answer `readeroracle` printed for the copied trace, so the harness decodes no span
  itself, and each call's whole input object is compared with the installed arguments as parsed JSON.
- **`scripts/tests/test_visualstudio_copilot_native_check.py`** (new, 272L) — the arm's pure readers under
  `selftest`.
- **Documents** — this record, the citation manifest (16 rows), the plan, the goal's status,
  `docs/goals/README.md`, archived accepted goal 0016 (with its links), `docs/runtime-invariants.md`
  (a Visual Studio Copilot trace section), `docs/conventions.md`, `docs/harness.md`, `AGENTS.md`, and
  decisions Q-0017-01/Q-0017-02.

No carried AgentsView file changed: the read is the inherited `visualstudio-copilot` provider's (`parity`
below). No Visual Studio installation was read, written or required.

## 2. Offline checks — the full local gate

Quoted from a run of this increment's final tree:

```
gate: <repo>
gate: go=<go tool> module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3675 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at <upstream cache> is not a clean checkout of the pin, and this run does not delete a directory it did not create: <upstream cache> is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove <upstream cache> (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 603 tests in 66.403s (rc=0)
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     secrets     no leaks found in 313 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

The two steps this record does not quote (`parity`, `citations`) both printed `PASS`. The citations run
verified every row of every manifest, `docs/evidence/0017-citations.tsv` included (16 row(s)); its line is
one long summary of every manifest, so this record states the row count instead of restating it. The
parity line's detail is a tail the gate itself elides (`… |`), which this record does not reproduce.
`portability` is the optional, networked step: it did not run because the cached upstream checkout is at
another revision, and this run does not delete a directory it did not create.
`git ls-files --eol` over `ccc/`, `scripts/` and `docs/` answers `i/lf` for every new or modified text
file; the only non-`i/lf` entries are the two committed *unterminated* growth fragments, which do not end
in a line feed by design.

`go vet ./...` and `go test -race -tags fts5 -count=1 ./...` were run on the same tree before this gate
run; both exited 0 (`ok` for the module's four packages, including the race detector's run of the new
cases).

## 3. The source read

`ccc inspect visualstudio-copilot:7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35 --json`, with
`VISUALSTUDIO_COPILOT_DIR=<repo>/ccc/internal/ccc/testdata/fixtures/visualstudio-copilot` and an isolated
data directory, answered the inherited provider's own read (selected fields of the command's JSON):

```
"agent": "Visual Studio Copilot",
"identity": {"provider": "visualstudio-copilot", "agent": "Visual Studio Copilot",
             "session_id": "visualstudio-copilot:7f3a9c21-5d64-4e18-9b07-2c6d8a4f1e35",
             "project": "visualstudio"}
"counts": {"messages": 8, "user_messages": 2, "assistant_messages": 6, "tool_calls": 2, "tool_results": 2}
"fidelity": {"read_from": "source"}
```

The identity carries no working directory (the command's JSON omits `cwd`): a trace records none, which
is why §4's Codex metadata records the caller's directory instead.

The read's order is the trace's own: the first prompt, the read step's text, the `get_file` call with its
recorded result, the cap answer, the second prompt, the test-run text, the terminal call with its recorded
result, and the final answer. The native check's evidence line (quoted in §5) lists the same prompts,
answers, calls and results. The provider is the *Visual Studio* one: `TestVisualStudioCopilotSource...`
cases pin the display name `Visual Studio Copilot` beside `VSCode Copilot` and `Copilot`, and pin that this
build lists none of the three as a target. `TestVisualStudioCopilotSourceRecordsOnlyObservedSpanEvidence`
walks the committed traces' own lines and proves every text-only record's `Content` is in a span's
`gen_ai.input.messages`/`gen_ai.output.messages`, every call is a span's own `gen_ai.tool.call.id` and
argument, and every result is text a `gen_ai.tool.call.result` recorded -- the traceability clause, tested
against the file rather than asserted.

## 4. The conversion, the boundary it cannot take, and the contrasting trace

`ccc continue … --to codex --verify none --json` (selected fields; the target directory is the caller's
own because the trace records none):

```
"carried": {"messages": 6, "user_messages": 2, "assistant_messages": 4, "tool_calls": 2,
            "tool_results": 2, "compaction_boundaries": 0, "turns": 2, "bytes": 3815}
"losses": unresolved_dialogue omitted ×2; unprojected_dialogue carried-with-caveat ×6;
          tool_result_outcomes carried-with-caveat ×2; tool_result_sources omitted ×2;
          result_record_instants omitted ×2; tool_name_vocabulary carried-with-caveat ×2;
          provider_binding carried-with-caveat ×1; session_cwd carried-with-caveat ×1;
          every other category ×0
"source.boundary": {"state": "not-taken", "detail": "the source read resolved member
          <conversation id> inside the container <repo>/ccc/internal/ccc/testdata/fixtures/
          visualstudio-copilot/20261209T081500_5f2c8a1e_VSGitHubCopilot_traces.jsonl, and no file
          holds this member's own bytes to compare"}
"installation": {"state": "installed", "source_check_state": "not-verified"}
"target_session": {"provider": "codex", "cwd": "<repo>", "session_id": "<thread>"}
"verification.structure": "verified"
```

The loss rows are the reader's own answers, not this build's guesses: a `execute_tool` span records its
call into the record's `Content` (so that rendering is `unresolved_dialogue`, omitted, and the call plus
result travel instead); every text-only record is the reader's `Content` rather than a source projection
(`unprojected_dialogue`, carried-with-caveat); the span's status spelling is not the target's outcome
vocabulary and the result's source name is not carried (`tool_result_outcomes`, `tool_result_sources`); a
trace records no working directory, so the Codex rollout's always-present `session_meta.cwd` is the
conversion's own observation (`session_cwd`); and the rollout's provider binding is the target home's
(`provider_binding`). The installed file's own records hold all six text records, both calls under the
spans' ids, both outputs, and neither call rendering as the model's words (the native check's §5 lines and
`TestVisualStudioCopilotSourceContinuesIntoCodexWithItsOwnEvidence` both read the file).

A partial recording is the same rule, pinned by
`TestVisualStudioCopilotSourceCarriesAnUnansweredCallWithoutInventingItsResult`: its temp trace's chat
step records a `get_file` call and no `execute_tool` span, the read answers that call with the chat span's
own arguments and no result, and the conversion reports `tool_calls: 1` with `tool_results: 0`, writes one
`function_call` and no `function_call_output`, counts the call-bearing record's text as the
`unresolved_dialogue` omission, and still reads back as what it wrote. No result is invented for the span
the recording lost.

The boundary is `not-taken` for the reason the report states: a conversation is a virtual member
(`<trace>#<id>`), and the trace file holds every conversation's spans, so no file holds this member's bytes
alone. That is decision Q-0017-01; immutability is measured on the trace root's own files (§5) instead of a
single digest.

The contrasting trace (the same provider's usage-only export) answers the no-transferable-conversation
result rather than a synthesized history:

```
$ ccc continue visualstudio-copilot:2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43 --to codex --json
{
  "provider": "visualstudio-copilot",
  "session_id": "2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43",
  "state": "no-transferable-conversation",
  "detail": "no transferable conversation: session not found: visualstudio-copilot:2b8d4f60-3c17-4a95-8e21-6f0b9d5c7a43 resolved, and the provider's own read produced no session (skipped: no session at this source)"
}
exit status 1; the target home named on the command line was not created
```

`ccc inspect` of the same trace prints the same sentence as its warning and reports no source session.
`TestVisualStudioCopilotSourceRefusesATraceWithNoConversation` proves the same answer through
`SourceReader.Read`, `Inspect` and `Continue`, including that the target home holds no session entry, and
that the usage-only trace records none of `gen_ai.input.messages`, `gen_ai.output.messages`,
`gen_ai.tool.name` or `gen_ai.tool.call.id`. Decision Q-0017-02 records why the refusal travels with
`ErrNotFound` (archive fallback stays reachable) and why `ccc` never scans span attributes itself. The
reader answers it only for a complete read that reports the provider's own `SkipNoSession` and excludes
nothing (`TestReadAnswersACompleteEmptyParseByItsSkipReason`): an unsupported source or a transcript whose
every line was malformed stays `ErrNotFound`, an outcome carrying source errors is `ErrProviderFailed`,
and the refusal's `ErrNotFound` still lets a run read the session from an archive that holds it
(`TestContinueFallsBackToTheArchiveWhenTheSourceHoldsNoConversation`).

## 5. Codex loads the installed session and continues from it

`python scripts/visualstudio-copilot-native-check.py --resume-prompt 'Which file holds the cap, and what is
the cap?'` copied both traces into a throw-away trace root, asked `internal/ccc/readeroracle` what the
inherited reader answers for that copy, converted it into a throw-away `CODEX_HOME` seeded with the host's
non-credential model settings, read it back, drove Codex's own app server, and ran one real turn. Every
check passed; every expectation the conversion was judged against is the reader's own answer, and nothing
in the harness decoded a span. The quote below carries the scratch directory, the repository, the Codex
path and the native session id as `<scratch>`/`<repo>`/`<codex.exe>`/`<thread>`; long details are cut at
the check's names (this record's elision):

```
PASS: ccc and its inherited reader's oracle build
PASS: the inherited reader answers the copied trace's conversation — exit 0, 2 prompt(s), 4 answer(s), 2 call(s), 2 record(s) with calls
PASS: the usage-only trace's read answers the no-transferable-conversation refusal — exit 1: readeroracle: no transferable conversation: session not found: … resolved, and the provider's own read produced no session (skipped: no session at this source)
PASS: the source is the trace provider's own conversation, read by its inherited provider — provider=visualstudio-copilot agent=Visual Studio Copilot counts={"messages": 8, "user_messages": 2, "assistant_messages": 6, "system_messages": 0, "tool_messages": 0, "system_records": 0, "sidechain_messages": 0, "compact_boundaries": 0, "tool_calls": 2, "tool_results": 2}
PASS: the conversion converts, installs and reads the session back — exit 0, carried={"messages": 6, "user_messages": 2, "assistant_messages": 4, "tool_calls": 2, "tool_results": 2, "compaction_boundaries": 0, "turns": 2, "bytes": 3815}
PASS: the report prints the command that resumes the installed session — resume: CODEX_HOME='<scratch>\codex-home' '<codex.exe>' resume <thread>
PASS: the source's own losses are counted, not presented as carried — session_cwd=…; unresolved_dialogue=… […]
PASS: the installed rollout is one JSON object per line — rollout-…-<thread>.jsonl: 4654 bytes, 20 record(s)
PASS: the installed session records a working directory the trace never had — the read records no source cwd; the file records '<repo>'
PASS: the installed file holds the read's prompts, answers, calls and results — texts=[…both prompts, the four plain answers…] calls=[["call_cap_read", "{\"file_path\":\"src/Retry/RetryPolicy.cs\",\"filename\":\"src/Retry/RetryPolicy.cs\",\"message\":\"src/Retry/RetryPolicy.cs\",\"path\":\"src/Retry/RetryPolicy.cs\"}"], ["call_retry_tests", "{\"command\":\"dotnet test tests/Retry.Tests --filter FullyQualifiedName~RetryPolicy\"}"]] outputs=["MaxAttempts = 4\nMaxBackoffSeconds = 30", …] […]
PASS: the installed file presents no call rendering as the model's words — renderings=["[Read: get_file]\nsrc/Retry/RetryPolicy.cs", "[Bash: run_command_in_terminal]\n$ dotnet test …"]
PASS: the inherited reader reads the installed file back as what was written — counts={… "user_messages": 2, …, "tool_calls": 2, "tool_results": 2} carried={…}
PASS: the target harness's own loader opens the installed session — thread/resume -> <thread> cwd=<repo>
PASS: the harness's own view holds the conversation the source recorded — 6 item(s): ["agentMessage", "userMessage"]
PASS: a real turn continues from the installed session — exit 0, session 4654 -> 110479 bytes
PASS: a usage-only trace yields the machine-readable no-transferable-conversation refusal — exit 1, stdout={"state": "no-transferable-conversation", …} […]
PASS: this build writes no Visual Studio Copilot session — exit 2: ccc: this build writes codex, claude, pi, omp, opencode, dsh, not "visualstudio-copilot"
PASS: the provider's trace root did not move — 2 file(s) under the copied trace root, unchanged by digest
PASS: the committed fixture did not move — 2 file(s) under ccc\internal\ccc\testdata\fixtures\visualstudio-copilot

19 check(s) passed, 0 failed, 0 skipped
```

The loaded session's own view, as the harness answered `thread/read`:

```
thread <thread> provider=custom cwd=<repo>
  turn rollout-2
    userMessage: Which file holds the retry cap, and what is the cap?
    agentMessage: I'll read the retry policy first.
    agentMessage: The cap is `MaxBackoffSeconds = 30`, read from `src/Retry/RetryPolicy.cs`.
  turn rollout-10
    userMessage: Run the retry tests and report the result.
    agentMessage: Running the retry tests.
    agentMessage: Both retry tests pass: the cap and the attempt limit are asserted.
```

The fresh turn, quoted from the run's output block:

```
the turn's own output (the target's answer, as the harness printed it):
    `src/Retry/RetryPolicy.cs` sets the retry backoff cap to **30 seconds** (`MaxBackoffSeconds = 30`). It also sets `MaxAttempts = 4`.
```

What that answers: the harness's own loader opened the installed rollout, its own view shows both source
prompts and all four source answers as `userMessage`/`agentMessage` items, and the fresh turn ran in the
resumed session after the conversion (the file grew from 4654 to 110479 bytes as the turn appended its
records). The model that ran the turn is the host Codex configuration's own `custom` endpoint; no
credential was copied into the throw-away home, and nothing about it is recorded here.

## 6. The CLI surface

The human block names the source as Visual Studio Copilot -- not VS Code Copilot and not the CLI --
beside the target id, the caller's working directory, the printed resume command and the counted losses
(`ccc/cmd/ccc/main_test.go`'s case asserts these). `ccc continue … --to visualstudio-copilot` exits 2
with:

```
ccc: this build writes codex, claude, pi, omp, opencode, dsh, not "visualstudio-copilot"
```

The help states what the source is (`*_VSGitHubCopilot_traces.jsonl` under the provider's trace
directory), that a usage-only trace holds no transferable conversation, the three Copilot sources'
distinctness, and that no Visual Studio-native session is written. A `--json` caller receives the refusal
document quoted in §4 instead of having to parse stderr. The CLI reads only through
`internal/ccc`; no continuation-core type or decoder appears in `cmd/ccc`.

## 7. Disclosure

- **Trace evidence is committed and sanitized, not captured from this host.** No Visual Studio is
  installed here and none was needed: the provider's declared input is the trace, and the goal's `Stop
  and report` clause is about a *legitimate* trace with conversation bodies. The committed traces are
  native-shaped OTel JSONL exports written by `internal/ccc/fixturegen` with no personal content, no
  secrets and no absolute host paths; their span attributes are exactly the ones the carried provider
  declares it reads. The real Codex loader and a real turn are what prove the transferable arm; the
  usage-only arm proves the contrast.
- **The container boundary is not taken** (Q-0017-01): the trace file holds every conversation's spans, so
  the report names the member and the container and the source check is `not-verified`. The native check
  digests the whole trace root before and after every stage, and the Go case digests the committed fixture
  tree around the conversion; neither claims a per-member digest.
- **The read's own limits travel as loss rows** (§4): the reader's two rendered tool records are omitted
  text (`unresolved_dialogue`), the tool status/source spellings are not carried (`tool_result_outcomes`,
  `tool_result_sources`), the trace records no working directory (`session_cwd`) and the rollout's provider
  binding is the target home's (`provider_binding`). No attempt is made to reconstruct missing spans or
  absent tool results: what the trace holds is what travels, and what it does not hold is counted or
  refused by the reader's own answer.
- **A bodyless `chat`/`invoke_agent` span is the carried reader's summary, not a refusal.** The carried
  parser (`agentsview/internal/parser/visualstudio_copilot.go`, `visualStudioCopilotTraceMessages`) keeps
  messages built from spans with no tool use in `fallbackMessages` and answers them when the trace
  produced no other message; for a `chat <model>` or `invoke_agent` span that carries only usage/model
  attributes it synthesizes a metadata summary as that record's `Content` (`Visual Studio Copilot chat |
  <model>`, `GitHub Copilot turn | mode: … | model: …`). A telemetry-only trace holding such spans is
  therefore a readable conversation whose only records are those summaries, not a `SkipNoSession` source.
  `ccc` trusts the carried reader's own boundary -- the no-transferable-conversation refusal is answered
  only for a complete read that reports `parser.SkipNoSession` and excludes no session -- and never
  decodes OpenTelemetry spans itself, so it converts that summary as the record the reader answered
  instead of refusing or re-deriving what the span held. The committed usage-only fixture avoids the
  shape on purpose (its spans are named `github.copilot.usage`/`github.copilot.session.usage`, neither
  chat nor agent turns), so §4's contrast is the clean `SkipNoSession` case; the summary behaviour is the
  pin's, and a change to it belongs upstream rather than in a local re-parse.
- **No unsupported Visual Studio-native resume claim appears anywhere**: the report's target is Codex, the
  CLI refuses the source as a target, and the help says the build writes no Visual Studio-native session.
- **The source side is untouched**: no `agentsview/` file changed (`parity` passed), and the native arm
  re-checks the committed fixture's and the copied trace root's digests after every stage.
- **No live CI or Codex run identifiers** are recorded: the native session id is `<thread>` here and the
  installed file's name is cut the same way.

## 8. Done-when ledger

| Contract clause | Evidence |
| --- | --- |
| A representative trace with recorded conversation content is continued as a new Codex-native session, demonstrated by Codex's load/resume and a fresh turn | §5: 19 checks passed, `thread/resume` -> `<thread>`, the harness's view holds both prompts and all four answers, the real turn exited 0 and appended to the installed file (4654 -> 110479 bytes) |
| Transferred prompts, responses and tool evidence are traceable to observed span content, and gaps are reported | §3: `TestVisualStudioCopilotSourceRecordsOnlyObservedSpanEvidence`; §4: the installed file's texts/calls/outputs, the counted loss rows, and `TestVisualStudioCopilotSourceCarriesAnUnansweredCallWithoutInventingItsResult` (a call with no `execute_tool` span: no result written, the gap counted) |
| A usage-only or otherwise non-conversational trace yields a clear no-transferable-conversation result instead of invented history | §4: the `no-transferable-conversation` document, exit 1, no target home; §5: the same answer through `readeroracle` and the native arm |
| VS Code Copilot, the Copilot CLI and Visual Studio Copilot remain distinct source identities and capability claims | §3/§6: the three display names pinned distinct, `--to visualstudio-copilot` refused, no VS Code or Visual Studio writer |
| No existing IDE data or user archives are overwritten; no unsupported Visual Studio-native resume claim | §5: trace-root and fixture digests unchanged; §6: the target refusal and the help statement |
| The CLI remains non-interactive and machine-readable; earlier routes and the carried source side remain unchanged | §2: `parity` PASS and the whole gate; §4/§6: `--json` documents; the existing routes' tests stay green in the gate |
