# Evidence — 0016 — Continue VS Code Copilot history in another harness

Branch `wxxb789/ccc-0016-s1` at base `9cbc58b` (`main` after #39). Contract:
[`docs/goals/archive/0016-vscode-copilot-source-continuation.md`](../goals/archive/0016-vscode-copilot-source-continuation.md);
plan: [`docs/plans/0016-vscode-copilot-source-continuation.md`](../plans/0016-vscode-copilot-source-continuation.md);
citations: [`0016-citations.tsv`](0016-citations.tsv).

Host `win32 x64` (Windows 10.0.26300), Go `1.27.4`, Python `3.12.10`, Codex `0.174.0`, the carried
AgentsView pin `83195c8a6861b8c74a4b6cb87512817fed6f8584`. The Go steps ran with the WinLibs UCRT GCC on
`PATH` and `CGO_ENABLED=1`; the toolchain is outside the repository. Every host path this record quotes is
spelled `<repo>`, `<go tool>`, `<codex.exe>`, `<upstream cache>` or `<scratch>`, as
`docs/conventions.md` requires. Output is quoted verbatim where this record quotes output; a partial quote
is marked.

## 1. What the increment changed

- **`ccc/internal/ccc/vscode_copilot_source_test.go`** (new, 445L) — the source half: the read's identity,
  counts and per-record facts; the provider's own path resolution; the JSONL operation log (the growing
  form) reconstructing the same conversation; the Codex conversion with every loss row and the installed
  file's own records; the refusal when no directory can be recorded.
- **`ccc/internal/ccc/fixturegen/vscode_copilot.go`** (new, 121L) and
  **`ccc/internal/ccc/testdata/fixtures/vscode-copilot/`** — one sanitized chat session in the editor's own
  storage layout (`workspaceStorage/0a1b2c3d4e5f/workspace.json` + `chatSessions/<uuid>.json`): three
  user turns, a hidden invocation sharing its `toolCallId` with the visible one, an `inlineReference`
  between two text parts, and a third request that invokes a tool under the first request's own call id.
- **`ccc/internal/ccc/codex_target.go`, `codex_wire.go`, `codex_losses.go`, `codex_selection.go`,
  `codex_verify.go`, `targets.go`, `continue.go`, `writer_shared.go`** — the Codex route's
  working-directory rule (`FallbackCwd`/`ContinueOptions.WorkingDir`, `session_cwd`), the configuration
  probe's directory, the app server's bounded teardown (§7), the repeated-id count
  (`repeated_tool_ids`), and the format-limit row. `session_meta.cwd` is now written unconditionally:
  Codex's own reader refused the omitted field (see §4).
- **`ccc/cmd/ccc/main.go`** — the process directory as the fallback, the source's registry display name in
  the human block, and the help text's `vscode-copilot` paragraph and example.
- **`ccc/internal/ccc/readeroracle/`** (new, 55L + 228L) — the native arm's expectation oracle: a command
  that prints the inherited reader's own `Conversation` for one source session as JSON, plus the Go cases
  that pin its answer for the committed fixture and for the three shapes the arm must not decide for
  itself (a hidden invocation no visible invocation shares an id with, duplicate visible invocations
  sharing one nonempty `toolCallId`, and a response split into text parts).
- **`scripts/vscode-copilot-native-check.py`** (new, 474L) — the re-runnable native arm; every source
  expectation is the answer `readeroracle` printed for the copied session, so the harness decodes no
  editor format of its own.
- **`scripts/tests/test_vscode_copilot_native_check.py`** (new, 228L) — the arm's pure readers under
  `selftest`: the derivation from the reader's answer, the report's loss rows, the installed records, and
  the printed invocation's shell reading.
- **`ccc/internal/ccc/{codex_target,codex_selection,continue,continue_growth,fixtures}_test.go`** — the
  writer's cwd and repeated-id cases, plus the existing hand-built Codex inputs that recorded no cwd now
  carry one (the writer refuses a document it cannot express); **`codex_verify_test.go`** pins the
  configuration probe's directory, its two arms, and the wiring through `Continue`.
- **Documents** — this record, the citation manifest, the plan, the goal's status, `docs/goals/README.md`,
  `docs/runtime-invariants.md` (a VS Code Copilot source section and the Codex cwd rule), `docs/conventions.md`,
  `docs/harness.md`, `AGENTS.md` (the native-check list), and `docs/decisions/OPEN-QUESTIONS.md`
  Q-0016-01/Q-0016-02.

No carried AgentsView file changed: the read is the inherited provider's (`parity` below).

## 2. Offline checks — the full local gate

Quoted from a run of this increment's final tree (Stage 5b added the expectation oracle and re-ran the
gate after its edits; the earlier stages' runs printed the same verdicts):

```
gate: <repo>
gate: go=<go tool> module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3673 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        4 package(s) ok (in ccc)
  SKIP     portability portability: INCOMPLETE — the cached checkout at <upstream cache> is not a clean checkout of the pin, and this run does not delete a directory it did not create: <upstream cache> is at f5020ef69dd4e5cda3dbef818572e00c0ec77bf6, not the pinned 83195c8a6861b8c74a4b6cb87512817fed6f8584 — not checked: remove <upstream cache> (or point CCC_UPSTREAM_CACHE elsewhere) and re-run
  PASS     selftest    Ran 579 tests in 78.577s (rc=0)
  PASS     oraclelock  oracle-lock: PASS — 4 frozen file(s) match scripts/oracle-lock.txt
  PASS     secrets     no leaks found in 306 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS (partial: portability did not run — see reasons above)
```

The two steps this record does not quote (`parity`, `citations`) both printed `PASS`. The citations run
verified every row of every manifest, `docs/evidence/0016-citations.tsv` included (15 row(s)); its line is
one long summary of every manifest, so this record states the row count instead of restating it. The
parity line's detail is a tail the gate itself elides (`… |`), which this record does not reproduce.
`portability` is the optional, networked step: it did not run because the cached upstream checkout is at
another revision, and this run does not delete a directory it did not create.
`git ls-files --eol` over `ccc/`, `scripts/` and `docs/` answers `i/lf` for every new or modified text
file; the only non-`i/lf` entries are the two committed *unterminated* growth fragments, which do not end
in a line feed by design.

## 3. The source read

The fixture is the editor's own storage layout, and the read is the inherited provider's:

```
vscode-copilot:aa11bb22-cc33-4dd4-ee55-ff6677889900
  agent:        VSCode Copilot
  session id:   vscode-copilot:aa11bb22-cc33-4dd4-ee55-ff6677889900
  source:       <repo>\ccc\internal\ccc\testdata\fixtures\vscode-copilot\workspaceStorage\0a1b2c3d4e5f\chatSessions\aa11bb22-cc33-4dd4-ee55-ff6677889900.json
  project:      example-api
  conversation: 6 message(s), 3 user, 3 assistant, 2 tool call(s)
  tools:        copilot_runInTerminal
  recorded:     2026-05-08T09:13:20Z .. 2026-05-08T09:14:40Z
  first prompt: Which file holds the retry cap, and what is the cap?
```

- **Identity.** The provider id is `vscode-copilot` and the registry's display name is `VSCode Copilot`;
  the Copilot CLI (`copilot`, displayed `Copilot`) and Visual Studio Copilot (`visualstudio-copilot`) are
  different registry entries, and no name is shared. `TestVSCodeCopilotSourceReadAnswersItsOwnProviderAndRecords`
  pins it, `TestHelpDistinguishesTheVSCodeCopilotSource` pins the help's claim.
- **Discovery.** `vscode-copilot` is one of the providers the configuration enables, and a caller holding
  only the document's path resolves the same session through the provider's own find path
  (`TestVSCodeCopilotSourceResolvesByItsOwnPath`).
- **Hidden invocations.** Each of the two tool-bearing requests persists *two* `toolInvocationSerialized`
  items under one `toolCallId` (a hidden placeholder, then the visible invocation the editor rendered).
  The read answers one call per record — the visible one — so the conversion never writes the
  intermediate duplicate (§4). `TestReaderOracleAnswersTheCommittedFixture` pins that answer, and the
  oracle's shape cases pin the other two: a hidden invocation that no visible invocation shares an id
  with is kept, and two visible invocations sharing one nonempty `toolCallId` are deduplicated to the
  first (`TestReaderOracleKeepsAHiddenInvocationWithNoVisibleSibling`,
  `TestReaderOracleDeduplicatesVisibleInvocationsSharingAnID`).
- **Growing responses.** The same document as a JSONL operation log (kind 0 snapshot, kind 1 set, kind 2
  pushes, the first request's response array grown in two pushes) is read through the same provider and
  answers the same conversation record for record
  (`TestVSCodeCopilotSourceJSONLOperationLogReadsTheSameConversation`).
- **What the read does not establish.** No record answers a dialogue projection and no record records a
  reasoning trace; a chat-session document records a workspace name, never a working directory
  (`SourceIdentity.Cwd` is empty), which is the fact §4's directory rule is about.

## 4. The conversion, what it cannot carry, and the defect this source exposed

```
  boundary:     2656 byte(s) read
  records:      no line-record offsets claimed: the provider's own declarations do not make this source a transcript of appended line records
  converted:    codex-rollout-jsonl, 2920 bytes: 4 message(s), 2 tool call(s), 0 tool result(s), 0 boundary(ies), 3 turn(s)
  omitted:      unresolved_dialogue ×2
  carried-with-caveat: unprojected_dialogue ×4
  carried-with-caveat: repeated_tool_ids ×1
  carried-with-caveat: tool_name_vocabulary ×1
  carried-with-caveat: provider_binding ×1
  carried-with-caveat: session_cwd ×1
  carried-with-caveat: unresolved_source_parents ×5
```

- **Dialogue.** The two assistant records that carry calls have their `Content` built by the reader from
  the call's own rendering (`[Bash: copilot_runInTerminal]\n$ grep …\n\n…`), so the bytes the model wrote
  are not established and only the call travels (`unresolved_dialogue`, omitted). Every text the
  conversion does write is the reader's `Content` rather than a source projection
  (`unprojected_dialogue`, carried-with-caveat, counted per written message).
- **The defect.** The first run of this conversion by the pre-change writer produced a rollout whose
  `session_meta` held no `cwd` — the provider answers none — and Codex 0.174.0 refused it:
  `rollout at … does not start with session metadata`. The field is required to deserialize that record,
  so the Codex route now records a directory on every conversion: the source's own when the read recorded
  one, else the directory the conversion runs from (`ContinueOptions.WorkingDir`, the CLI's process
  directory), reported as `session_cwd` (carried-with-caveat) because the value is this run's observation
  rather than the source's. With neither, the conversion refuses with `ErrNoTargetCwd` before a file
  exists. `TestCodexRolloutRecordsTheWorkingDirectoryItIsGiven`,
  `TestVSCodeCopilotSourceContinuesIntoCodexWithItsOwnEvidence` and
  `TestVSCodeCopilotSourceRefusesWithoutADirectoryToRecord` pin the three arms; a conversion whose source
  recorded a directory is byte-identical to before (the frozen oracle and the before-arm receipts are
  unchanged).
- **The configuration probe.** Codex matches a session's recorded provider against the configuration the
  session's own directory sees, so the probe that answers which provider a new session of it would use is
  asked from the directory the rollout records: the source's own when the read recorded one, else the
  caller's directory. A project-level `.codex/config.toml` under one directory therefore cannot answer
  for a session installed into another.
  `TestCodexFactsAskTheConfigProbeFromTheDirectoryTheRolloutRecords` pins both arms and
  `TestContinueAsksTheCodexConfigProbeFromTheDirectoryTheSessionRecords` pins the wiring through
  `Continue`.
- **Repeated tool ids.** The first and third requests invoke a tool under one `toolCallId`. Both calls are
  written in the read's order under the source's id (`repeated_tool_ids`, carried-with-caveat); no call is
  merged and no id is rewritten. Measured: Codex loads and resumes a rollout holding two calls with one
  id. `TestCodexRolloutKeepsRepeatedToolIDsApart` pins it.
- **Evidence in the installed file.** The conversion's items were checked against the *inherited
  reader's answer for the fixture* and the *installed file's own records* rather than against its report
  (`TestVSCodeCopilotSourceContinuesIntoCodexWithItsOwnEvidence`): three prompts, the plain answer, and
  both calls with the document's own `toolCallId` and commands.
- **Source intact.** The read's boundary is the document's own sha256 (2656 bytes, taken before and after
  the conversion; `source file: unchanged …`) and every test compares the fixture tree's digests before
  and after.

## 5. Codex loads the installed session and continues from it

`python scripts/vscode-copilot-native-check.py --codex <codex.exe> --resume-prompt '…'` copied the
fixture into a throw-away editor storage root, asked `internal/ccc/readeroracle` what the inherited
reader answers for that copy, converted it into a throw-away `CODEX_HOME` seeded with the host's
non-credential model settings, read it back, and drove Codex's own app server. Every check passed; every
expectation the conversion was judged against is the reader's own answer, and nothing in the harness
decoded the editor's document. The quote below carries the scratch directory, the repository and the
Codex path as `<scratch>`/`<repo>`/`<codex.exe>`, and two long details (the loss rows, and the installed
file's own texts and calls) are cut at the check's names; the report's `conversion.losses[]` and the
installed file carry them whole:

```
PASS: ccc and its inherited reader's oracle build
PASS: the inherited reader answers the copied source session — exit 0, 3 prompt(s), 2 call(s), 2 record(s) with calls
PASS: the source is the editor's own chat session, read by its inherited provider — provider=vscode-copilot agent=VSCode Copilot counts={"messages": 6, "user_messages": 3, "assistant_messages": 3, "system_messages": 0, "tool_messages": 0, "system_records": 0, "sidechain_messages": 0, "compact_boundaries": 0, "tool_calls": 2, "tool_results": 0}
PASS: the conversion converts, installs and reads the session back — exit 0, carried={"messages": 4, "user_messages": 3, "assistant_messages": 1, "tool_calls": 2, "tool_results": 0, "compaction_boundaries": 0, "turns": 3, "bytes": 2920}
PASS: the report prints the command that resumes the installed session — resume: CODEX_HOME='<scratch>\codex-home' '<codex.exe>' resume 01a25662-d39a-781b-911c-2f5e20f77557
PASS: the source's own losses are counted, not presented as carried
PASS: the installed rollout is one JSON object per line — rollout-2026-05-08T09-13-20-01a25662-d39a-781b-911c-2f5e20f77557.jsonl: 3759 bytes, 15 record(s)
PASS: the installed session records a working directory the source never had — the read records no source cwd; the file records '<repo>'
PASS: the installed file holds the read's prompts, its plain answers and its calls
PASS: the inherited reader reads the installed file back as what was written
PASS: the target harness's own loader opens the installed session — thread/resume -> 01a25662-d39a-781b-911c-2f5e20f77557 cwd=<repo>
PASS: the harness's own view holds the conversation the source recorded — 4 item(s): ["agentMessage", "userMessage"]
PASS: a real turn continues from the installed session — exit 0, session 3759 -> 123096 bytes
PASS: this build writes no VS Code chat session back into the editor — exit 2: ccc: this build writes codex, claude, pi, omp, opencode, dsh, not "vscode-copilot"
PASS: the editor's chat session and its workspace manifest did not move — 2 file(s) under the copied editor storage, unchanged by digest
PASS: the committed fixture did not move — 2 file(s) under ccc\internal\ccc\testdata\fixtures\vscode-copilot

16 check(s) passed, 0 failed, 0 skipped
```

The loaded session's own view, as the harness answered `thread/read`:

```
thread 01a25662-d39a-781b-911c-2f5e20f77557 provider=custom cwd=<repo>
  turn rollout-2
    userMessage: Which file holds the retry cap, and what is the cap?
  turn rollout-5
    userMessage: And how many attempts does the policy allow?
    agentMessage: Four attempts, and thirty seconds of backoff between them.
  turn rollout-9
    userMessage: Which test covers that cap?
```

The fresh turn, quoted from the run's own output:

```
the turn's own output (the target's answer, as the harness printed it):
    I previously said **four attempts**, but that was unverified. The earlier lookup for `internal/retry/config.go` didn’t complete, and the workspace blocked the follow-up search, so I can’t confirm either the file or the attempt limit.
```

What that answers: the resumed session continued from the *converted* history (it refers to its earlier
answer of four attempts, which is the converted assistant record's claim); the blocked workspace search is
its own new turn's read-only sandbox, not a missing part of the source.

## 6. The CLI surface

The human block names the source's provider in the run's first line, the source's display name beside it,
the target, the printed resume command, and every loss. The run below used a scratch archive directory
and the same isolated home the native arm seeds:

```
vscode-copilot:aa11bb22-cc33-4dd4-ee55-ff6677889900 → codex
  source:       <repo>\ccc\internal\ccc\testdata\fixtures\vscode-copilot\workspaceStorage\0a1b2c3d4e5f\chatSessions\aa11bb22-cc33-4dd4-ee55-ff6677889900.json
  source agent: VSCode Copilot
  read from:    source
  conversation: 6 message(s), 3 user, 3 assistant, 2 tool call(s)
  boundary:     2656 byte(s) read
  records:      no line-record offsets claimed: the provider's own declarations do not make this source a transcript of appended line records
  converted:    codex-rollout-jsonl, 2920 bytes: 4 message(s), 2 tool call(s), 0 tool result(s), 0 boundary(ies), 3 turn(s)
  omitted:      unresolved_dialogue ×2
  carried-with-caveat: unprojected_dialogue ×4
  carried-with-caveat: repeated_tool_ids ×1
  carried-with-caveat: tool_name_vocabulary ×1
  carried-with-caveat: provider_binding ×1
  carried-with-caveat: session_cwd ×1
  carried-with-caveat: unresolved_source_parents ×5
  installed:    <scratch>\codex\sessions\2026\05\08\rollout-2026-05-08T09-13-20-01a255cd-357a-75f3-a478-13c6990983aa.jsonl [hard-link]
  source file:  unchanged (sha256 6ee9f2d19389fe653eeb12cae13155a673a75da78e1fab826227100b7c97b45b, taken before and after the conversion)
  target id:    01a255cd-357a-75f3-a478-13c6990983aa
  working dir:  <repo>
  resume:       CODEX_HOME='<scratch>\codex' '<codex.exe>' resume 01a255cd-357a-75f3-a478-13c6990983aa
  non-interactive resume: CODEX_HOME='<scratch>\codex' '<codex.exe>' exec resume 01a255cd-357a-75f3-a478-13c6990983aa '<prompt>'
  cli_version:  0.174.0 (probe)
  structure:    verified (the inherited AgentsView Codex reader over the installed session)
  native load:  verified (the target harness's own loader (codex app-server, thread/resume))
                the harness's loader answered with this session's own id and path; opening a session makes the harness record its own settings in it (measured: one thread_settings_applied record), and no session other than the one it opened is touched
  native resume: not-requested (one turn in the installed session through the target harness's non-interactive resume)
                not requested (--verify load)
  carried:      AgentsView 83195c8a6861b8c74a4b6cb87512817fed6f8584, unmodified (scripts/upstream-parity.py)
```

`ccc help` states where the sessions live, that `vscode-copilot` is a different source from the Copilot
CLI and Visual Studio Copilot, and that nothing writes a chat session back into the editor
(`TestHelpDistinguishesTheVSCodeCopilotSource`). `--to vscode-copilot` is refused as an unsupported target
by name (`TestContinueFromAVSCodeCopilotSessionNamesItsSourceAndRecordsTheCallersDirectory` and the native
arm's own check).

## 7. Disclosure

- **Not proven:** that the *original editor* would show any converted history — out of scope by contract,
  and nothing writes into editor storage (the native arm's own copy of the storage tree is unchanged by
  digest). VS Code Copilot is a source only.
- **Not gate steps:** the native arm (it needs Codex) and the model turn inside it (it bills one turn). Its
  run is quoted above; `scripts/vscode-copilot-native-check.py` re-runs it. `portability` did not run (§2).
- **Counted, not guessed:** two assistant answers travel as tool evidence only (`unresolved_dialogue`),
  because the reader builds their `Content` from the call's rendering; the conversion says so rather than
  writing that rendering as the model's words.
- **The expectation oracle is a reader, not a second parser.** `internal/ccc/readeroracle` prints
  `internal/ccc`'s `SourceReader` answer for one reference as JSON; it decodes no format itself, and its
  answer for the committed fixture and for the three shapes above is pinned by rows E1-E5 (gate-run Go
  tests). The native arm derives its expectations from that answer alone; its own Python cases under
  `selftest` cover the derivation and the report readers.
- **The app server's teardown is bounded (measured).** Codex 0.174.0's app server starts helpers of its
  own that inherit the pipes this build gives it (measured: a `git rev-parse` from its workspace
  detection, left *suspended* when the server died), and `exec.Cmd.Wait` then does not return after the
  server is killed: the native arm hung after every one of its checks had answered, and the pre-fix tree
  at `845ca78` hung the same way on the same command. `Close` waits at most `codexAppServerExitGrace`
  (5s) after the kill, and `TestCodexAppServerCloseIsBoundedWhenTheHarnessLeavesItsPipesOpen` pins the
  bound.
- **Defaults taken:** the session working directory the source never records is the conversion's own
  directory, reported (`session_cwd`, Q-0016-01); one tool-use id on two records is carried twice and
  counted (`repeated_tool_ids`, Q-0016-02).
