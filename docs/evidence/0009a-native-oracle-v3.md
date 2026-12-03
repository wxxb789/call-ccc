# Evidence — 0009a (re-cut v3, reduced): the Codex container fact, frozen in Go

Increment branch `feat/0009a-v3-freeze`, worktree `~/claw/tasks/2026-11-30/call-ccc-v3-freeze/wt/call-ccc`,
branched from `origin/main` at `5c2b9c2`. Contract:
[`docs/goals/archive/0009a-native-oracle.md`](../goals/archive/0009a-native-oracle.md) (this increment left
it under `docs/goals/`; increment 0009b archived it with its index row marked *Accepted: merged onto
`main` as `20ff43f`*); plan:
[`docs/plans/0009a-native-oracle-v3.md`](../plans/0009a-native-oracle-v3.md). Nothing here is committed; the
operator does the mechanical git work. This is the 2026-11-30 reduction of the v3 attempt
(`feat/0009a-native-oracle-v3`, PR #23, head `1d29105`) to the freeze only: the four frozen files were
carried byte-for-byte (their sha256 values equal the v3 head's), and the v3 remainder — the generator
subject and the oracle lock's mechanical enforcement — is goal 0009f's, not this tree's. Every command,
exit code, count and SHA-256 below was re-run or re-measured on this reduced tree (2026-11-30); nothing is
transcribed from the v3 record for a file this tree does not carry.

Host-specific path prefixes in the transcripts are replaced by labeled placeholders — `<worktree>`,
`<codex-install>`, `<go-install>`, `<host-config>`, `<scratch-home>`, `<pin-cache>`; nothing else was
altered, and every count, exit code and SHA-256 is as measured.

## 1. The frozen tree

- `ccc/internal/ccc/oracle_test.go` — the D1/D2 test (210 lines), read-only for the rest of goal 0009: it
  anchors the raw byte count before pinning, fails a declared turn identity it could not substitute, and
  normalizes a declared identity only where it is the canonical UUID v7 spelling the writer states.
- `ccc/internal/ccc/testdata/oracle/conversation.json` — the committed conversation fixture (61 lines),
  sha256 `c54921d9e984fd5c704e3f2e7cfc50f64dc6dcd2ce67809fd89753aadc636cb9`.
- `ccc/internal/ccc/testdata/oracle/artifact.jsonl` — the frozen artifact: 10 whole JSONL lines, 2091 bytes,
  sha256 `bcf0d1f71426116687cb7ae0bbc94389126cb8ff86e95b370968d835e3fff9b4`.
- `ccc/internal/ccc/testdata/oracle/receipt.json` — the frozen expectation: the replay inputs and the
  container anchors, sha256 `9ff4e81c41c1209b15b0792a166641112c476200bed36589b6eb8faf0ec26d57`.
- The one member the artifact cannot hold as written: a turn identity is generated fresh (uuid v7) by every
  conversion — re-measured on this tree (2026-11-30): two conversions of the committed fixture differed in
  exactly the `turn_context` line's `turn_id` (`01a22c97-d2f5-7d8e-ae53-f199c64706d0` against
  `01a22c97-d2f5-7eb7-af74-d9d30d884d81`), and each conversion's decoded records equalled the frozen
  artifact's modulo that member. The artifact pins it to the value the receipt names
  (`00000000-0000-7000-8000-000000000000`); every other byte is the writer's.

## 2. D1/D2 — the named test, green

```
$ cd ccc && go test -count=1 -run '^TestCodexContainerFactsMatchTheFrozenReceipt$' ./internal/ccc/ -v
=== RUN   TestCodexContainerFactsMatchTheFrozenReceipt
--- PASS: TestCodexContainerFactsMatchTheFrozenReceipt (0.00s)
PASS
ok  	go.kenn.io/agentsview/ccc/internal/ccc	0.026s
```

The whole gate-runnable module, with the gate's own flags (the inherited parity suite needs the `fts5`
tag the gate's flags carry, so this tagged run is the one that decides):

```
$ cd ccc && go test -count=1 -tags fts5 ./cmd/ccc/... ./internal/ccc/...
ok  	go.kenn.io/agentsview/ccc/cmd/ccc	6.622s
ok  	go.kenn.io/agentsview/ccc/internal/ccc	17.827s
?   	go.kenn.io/agentsview/ccc/internal/ccc/fixturegen	[no test files]
?   	go.kenn.io/agentsview/ccc/internal/ccc/opencodefixture	[no test files]
ok  	go.kenn.io/agentsview/ccc/internal/ccc/parity	1.551s
?   	go.kenn.io/agentsview/ccc/internal/ccc/parity/oracle	[no test files]
```

Both runs exit 0. The reduced tree carries no generator package, which is why the module's rows are these
six.

## 3. D3 — mutation probes (run from the operator's side)

Method: each probe inserts a small temporary patch before `return rollout, nil` in
`ccc/internal/ccc/codex_target.go` (P10, P12 and P13 one line of `startTurn`; P8 and P9 one byte of a
frozen file), runs the named test, then restores from a byte snapshot taken before the series and proves
the restore with sha256. Baseline hashes: writer
`bcbc99978a46601253ba396b29f2b2e0786c9b3fba3c2e4a82d9c3310739d17c`, receipt
`9ff4e81c41c1209b15b0792a166641112c476200bed36589b6eb8faf0ec26d57`, artifact
`bcf0d1f71426116687cb7ae0bbc94389126cb8ff86e95b370968d835e3fff9b4`. Every restore printed `…: OK` in
`sha256sum -c`, every probe left `git status --short` holding only this increment's own files, and the named
test ran `ok` again after the series. The failing assertions below are each probe's own printed output on
this tree, 64-hex digests shortened to their first 12 digits and marked `…`; the line numbers are
`oracle_test.go`'s own. P2's run printed the same per-line anchor failure for every line; the row records
its first and last as printed.

| probe | clause | mutation | observed (failing assertions, as printed) |
| --- | --- | --- | --- |
| P1 | D1 UTF-8 | one byte of a written key replaced with `\xff` (same length) | `oracle_test.go:166: the converted bytes are not valid UTF-8`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2091 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is 5c96629dfd86…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 1's sha256 is d0a3959e5e6c…, the receipt states 71d41991bb92…` |
| P2 | D1 no CR, whole LF lines | every `\n` replaced with `\r\n` | `oracle_test.go:151: the writer's raw output holds 2101 byte(s), the receipt states 2091`; `oracle_test.go:169: the converted bytes hold a CR at offset 385`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2101 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is 160220714834…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 1's sha256 is 770a7e120e4c…, the receipt states 71d41991bb92…` — and the same failure for every line, the last as printed being `oracle_test.go:203: line 10's sha256 is 3d536a0d175f…, the receipt states c846a7f1b266…` |
| P3 | D1 no trailing partial line | the final byte dropped | `oracle_test.go:151: the writer's raw output holds 2090 byte(s), the receipt states 2091`; `oracle_test.go:173: the converted bytes end with a partial line: 223 byte(s) after the last line feed` |
| P4 | D1 no empty trailing element | one `\n` appended | `oracle_test.go:151: the writer's raw output holds 2092 byte(s), the receipt states 2091`; `oracle_test.go:182: line 11 is not a JSON object: unexpected end of JSON input`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2092 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is 8aa2b6005b74…, the receipt states bcf0d1f71426…`; `oracle_test.go:196: the artifact holds 11 line(s), the receipt states 10` |
| P5 | D1 one JSON object per line | line 1 replaced by a valid JSON array `[]` | `oracle_test.go:151: the writer's raw output holds 1708 byte(s), the receipt states 2091`; `oracle_test.go:182: line 1 is not a JSON object: json: cannot unmarshal array into Go value of type map[string]jsontext.Value`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (1708 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is 1cbf39d84328…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 1's sha256 is 37517e5f3dc6…, the receipt states 71d41991bb92…` |
| P6 | D1 byte count, whole-file and per-line anchors | the first record appended again | `oracle_test.go:151: the writer's raw output holds 2477 byte(s), the receipt states 2091`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2477 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is c6d2aa6ed57b…, the receipt states bcf0d1f71426…`; `oracle_test.go:196: the artifact holds 11 line(s), the receipt states 10` |
| P7 | D1 whole-file and per-line SHA-256 | same-length in-place flip (`Summarize` → `Summarizf`) | `oracle_test.go:187: the converted bytes differ from the frozen artifact (2091 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is 678a5392116e…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 3's sha256 is 4d36db75f4f2…, the receipt states 000dc41b5efb…` |
| P8 | D2 the expectation is the committed receipt | one hex digit of `artifact_sha256` flipped in `receipt.json` | `oracle_test.go:190: the artifact's whole-file sha256 is bcf0d1f71426…, the receipt states acf0d1f71426…`; `oracle_test.go:207: the committed artifact is not the bytes the receipt froze: sha256 bcf0d1f71426… against acf0d1f71426…, 2091 against 2091 byte(s)` |
| P9 | D2 the artifact is frozen bytes | one byte flipped (`"originator":"ccc"` → `"ccd"`) | `oracle_test.go:187: the converted bytes differ from the frozen artifact (2091 byte(s) written, 2091 frozen)`; `oracle_test.go:207: the committed artifact is not the bytes the receipt froze: sha256 980cc69cee90… against bcf0d1f71426…, 2091 against 2091 byte(s)` |
| P10 | D1 the raw byte count anchors the writer's output | the generated identity one character wide (`startTurn`: `turnID = turnID[:1]`) | `oracle_test.go:151: the writer's raw output holds 2056 byte(s), the receipt states 2091`; `oracle_test.go:156: declared turn identity line 2: "0" is not the canonical UUID v7 spelling the writer states it produces: 36-character 8-4-4-4-12 lowercase hex with hyphens, version nibble 7, variant nibble in [89ab]`; `oracle_test.go:162: the conversion substituted 0 turn identity(ies), the frozen artifact holds 1`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2056 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is b286a1476a6b…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 2's sha256 is 836f6b0a4c71…, the receipt states f3ecd853e0d4…` |
| P11 | D1 a declared identity the pin could not substitute fails | `payload.turn_id` rewritten to a 38-digit number (same length) | `oracle_test.go:159: line(s) [2] carry a turn identity the pin did not substitute`; `oracle_test.go:162: the conversion substituted 0 turn identity(ies), the frozen artifact holds 1`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2091 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is eb08a169f731…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 2's sha256 is db68d4459380…, the receipt states f3ecd853e0d4…` |
| P12 | D1 a same-width identity is normalized only in the canonical UUID v7 shape | `startTurn`: `turnID = turnID[:35] + "x"` (36 bytes, one non-hex character) | `oracle_test.go:156: declared turn identity line 2: "01a22c97-79ed-742b-b4e5-f9887a4a9fcx" is not the canonical UUID v7 spelling the writer states it produces: 36-character 8-4-4-4-12 lowercase hex with hyphens, version nibble 7, variant nibble in [89ab]`; `oracle_test.go:162: the conversion substituted 0 turn identity(ies), the frozen artifact holds 1`; `oracle_test.go:187: the converted bytes differ from the frozen artifact (2091 byte(s) written, 2091 frozen)`; `oracle_test.go:190: the artifact's whole-file sha256 is 4a717164b612…, the receipt states bcf0d1f71426…`; `oracle_test.go:203: line 2's sha256 is 48b6eda04ae9…, the receipt states f3ecd853e0d4…` — the raw byte count matched (no `oracle_test.go:151` failure) |
| P13 | D1 shape-only control: a fixed valid v7 constant is normalized | `startTurn`: the generated identity replaced by the fixed valid v7 `0198c3f4-5a6b-7c8d-ae0f-1a2b3c4d5e6f` (variant nibble `a`) | `ok` (exit 0) — a constant identity of the canonical v7 shape is normalized to the pinned value and every anchor passes. This control demonstrates the identity's **shape**, not its freshness: freshness is the writer's own `uuid.NewV7` call, which this test does not measure. |

## 4. D4 — the unflagged Codex acceptance, unchanged

```
$ python3 scripts/codex-native-check.py
repo:        <worktree>
codex:       <codex-install>/bin/codex
codex home:  <scratch-home>/codex-home
seeded from: <host-config> — copied model; not copied (the throw-away home is not a copy of the host's configuration: it is seeded with the settings that answer the loader's question, never with one that can hold a credential, so a provider whose credential is written there must take it from the environment): [model_providers.tencent-litellm], model_reasoning_effort, plan_mode_reasoning_effort, approvals_reviewer, model_post_turn_compact_threshold_percent, model_auto_compact_token_limit, [projects], [features] and 1 more
source:      ccc/internal/ccc/testdata/fixtures/claude/-home-user-code-example-api/9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl
copy:        source/-home-user-code-example-api/9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl (the fixture's bytes; this is what grows)
growth:      ccc/internal/ccc/testdata/growth/claude-complete-turn.jsonl (489 bytes)
scratch:     <scratch-home>

PASS: ccc builds with the flags upstream ships
PASS: the conversion reports carried evidence and a non-zero loss category — 5 message(s), 1 tool call(s), 31 loss categories
PASS: the conversion reports the boundary of the source copy it read — boundary={"state": "taken", "detail": "the conversation's own source file, read after the session and before anything was written", "path": "<scratch-home>/source/-home-user-code-example-api/9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl", "bytes": 2051, "sha256": "2bd510821d4abf83235752eff81e0e9824d0c41b3d2d4b84956d1130992467b6", "read_bytes": 2051, "read_coverage": "size-match", "read_coverage_detail": "the read's own snapshot of this file is 2051 byte(s) and the file holds 2051: the file is the size the read recorded, which is a size match and not a byte-identity check -- the read's own record holds no digest of the bytes it opened, so a same-length replacement of the file after it is not ruled out", "record_offsets": "claimed", "terminated_records_end_bytes": 2051}; 9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl is 2051 bytes, sha256 2bd510821d4abf83…
PASS: the source copy is unchanged by the conversion — sha256 2bd510821d4abf83…, 2051 bytes, taken before and after
PASS: the session is installed under the target's own sessions tree — sessions/2026/05/04/rollout-2026-05-04T09-15-00-01a22c98-0676-7048-af8a-5b9645829f58.jsonl [hard-link]
PASS: the target identity is new and is not the source's — 01a22c98-0676-7048-af8a-5b9645829f58, not one of the 1 id(s) already in the home
PASS: the installed file is one JSON object per line — 3928 bytes (the target's own read of it is the load check)
PASS: the inherited reader reads the installed file back as what was written — ccc inspect codex:01a22c98-0676-7048-af8a-5b9645829f58: {"messages": 7, "user_messages": 2, "assistant_messages": 5, "system_messages": 0, "tool_messages": 0, "system_records": 1, "sidechain_messages": 0, "compact_boundaries": 1, "tool_calls": 1, "tool_results": 1}; conversion carried: 2 user message(s), 1 tool call(s), 1 tool result(s), 1 boundary(ies)
PASS: the target harness's own loader opens the installed session — thread/resume -> 01a22c98-0676-7048-af8a-5b9645829f58 [legacy] cwd=/home/user/code/example-api

the target harness's own view of the installed session:
    thread 01a22c98-0676-7048-af8a-5b9645829f58 [legacy] provider=openai
      turn rollout-2
        userMessage: Summarize the retry policy in internal/retry/policy.go.
        agentMessage: I will read the retry policy first.
        agentMessage: Four attempts with exponential backoff, capped at 30s between attempts.
      turn rollout-11
        userMessage: Now check where the backoff cap is configured.
        agentMessage: The cap is configured in internal/retry/config.go as maxBackoffSeconds.
PASS: the target's own view lists the converted turns — 5 item(s) in the reply's own turn list
PASS: the reported resume command selects the installation home — resume_command='CODEX_HOME=<scratch-home>/codex-home <codex-install>/bin/codex resume 01a22c98-0676-7048-af8a-5b9645829f58' exec_resume_command="CODEX_HOME=<scratch-home>/codex-home <codex-install>/bin/codex exec resume 01a22c98-0676-7048-af8a-5b9645829f58 '<prompt>'" environment={'CODEX_HOME': '<scratch-home>/codex-home'}
SKIP: a real turn continues from the installed session — not attempted: pass --resume-prompt to run one
PASS: the source copy still holds the bytes the first conversion read — sha256 2bd510821d4abf83…, 2051 bytes, against the 2bd510821d4abf83…, 2051 bytes taken before the first conversion
PASS: the source copy grew by exactly the appended turn — 2051 -> 2540 bytes (+489 from ccc/internal/ccc/testdata/growth/claude-complete-turn.jsonl), sha256 e2921e995915855d…
PASS: the second conversion reports the boundary of the grown source copy — boundary={"state": "taken", "detail": "the conversation's own source file, read after the session and before anything was written", "path": "<scratch-home>/source/-home-user-code-example-api/9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl", "bytes": 2540, "sha256": "e2921e995915855d41b1b945e847ed751a8e92d9d053ae19e5c05ac19c81a02f", "read_bytes": 2540, "read_coverage": "size-match", "read_coverage_detail": "the read's own snapshot of this file is 2540 byte(s) and the file holds 2540: the file is the size the read recorded, which is a size match and not a byte-identity check -- the read's own record holds no digest of the bytes it opened, so a same-length replacement of the file after it is not ruled out", "record_offsets": "claimed", "terminated_records_end_bytes": 2540}; 9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl is 2540 bytes, sha256 e2921e995915855d…; the first conversion's boundary was {"state": "taken", "detail": "the conversation's own source file, read after the session and before anything was written", "path": "<scratch-home>/source/-home-user-code-example-api/9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10.jsonl", "bytes": 2051, "sha256": "2bd510821d4abf83235752eff81e0e9824d0c41b3d2d4b84956d1130992467b6", "read_bytes": 2051, "read_coverage": "size-match", "read_coverage_detail": "the read's own snapshot of this file is 2051 byte(s) and the file holds 2051: the file is the size the read recorded, which is a size match and not a byte-identity check -- the read's own record holds no digest of the bytes it opened, so a same-length replacement of the file after it is not ruled out", "record_offsets": "claimed", "terminated_records_end_bytes": 2051}
PASS: the second conversion's identity is new, not the source's and not the first session's — 01a22c98-081e-7068-9df1-b011a656637d at sessions/2026/05/04/rollout-2026-05-04T09-15-00-01a22c98-081e-7068-9df1-b011a656637d.jsonl
PASS: the second installed file is one JSON object per line — 4878 bytes
PASS: the second conversion carries the history the source gained — carried user messages 2 -> 3, assistant messages 3 -> 4; the appended turn's own words are in the second document and not in the first
PASS: the first conversion's session is unchanged by the second — sha256 5c37f2450c05323b… before and after the second conversion
PASS: the source copy is unchanged by the second conversion — sha256 e2921e995915855d…, 2540 bytes, taken before and after the second conversion
PASS: the inherited reader reads the second installed file back as what was written — ccc inspect codex:01a22c98-081e-7068-9df1-b011a656637d: {"messages": 9, "user_messages": 3, "assistant_messages": 6, "system_messages": 0, "tool_messages": 0, "system_records": 1, "sidechain_messages": 0, "compact_boundaries": 1, "tool_calls": 1, "tool_results": 1}; conversion carried: 3 user message(s), 1 tool call(s), 1 tool result(s), 1 boundary(ies)
PASS: the target harness's own loader opens the second installed session — thread/resume -> 01a22c98-081e-7068-9df1-b011a656637d [legacy] cwd=/home/user/code/example-api

the target harness's own view of the second installed session:
    thread 01a22c98-081e-7068-9df1-b011a656637d [legacy] provider=openai
      turn rollout-2
        userMessage: Summarize the retry policy in internal/retry/policy.go.
        agentMessage: I will read the retry policy first.
        agentMessage: Four attempts with exponential backoff, capped at 30s between attempts.
      turn rollout-11
        userMessage: Now check where the backoff cap is configured.
        agentMessage: The cap is configured in internal/retry/config.go as maxBackoffSeconds.
      turn rollout-15
        userMessage: What budget do retries share per session?
        agentMessage: The retry budget is 120 seconds per session, held in internal/retry/budget.go.
PASS: the target's own view of the second session lists the appended turn — 7 item(s) in the reply's own turn list; the appended turn's own words are in its own view
PASS: the first session's own view does not hold the appended turn — the first session's own view holds 5 item(s), none of them the turn the source gained after it was converted
SKIP: a real turn continues from the second installed session — not attempted: pass --repeat-resume-prompt to run one

conversions: 2 session(s) installed (01a22c98-0676-7048-af8a-5b9645829f58 then 01a22c98-081e-7068-9df1-b011a656637d); real turn(s) run: 0
PASS: the source session is unchanged — sha256 2bd510821d4abf83… (fixture tree identical, ccc/internal/ccc/testdata/growth/claude-complete-turn.jsonl identical; the converted copy identical too: sha256 e2921e995915855d…, 2540 bytes)
PASS: the unrelated session in the target home is unchanged — sha256 59ff49ca30baf622…
PASS: no pre-existing session in the target home changed — 0 pre-existing session file(s)

26 check(s) passed, 0 failed, 2 skipped
exit=0
```

The run is on the reduced tree; the increment adds the frozen tree and documentation and touches no file
this check exercises (the writer, the fixtures and `scripts/codex-native-check.py` carry no diff — §6), so
the acceptance path the check reports on is the one the tree already had. The 2 skips are the two real-turn
checks, not requested by `--resume-prompt`/`--repeat-resume-prompt`.

## 5. Gate

```
$ python3 scripts/gate.py
gate: <worktree>
gate: go=<go-install>/bin/go module=ccc targets=./cmd/ccc/... ./internal/ccc/...
  PASS     gofmt       3625 file(s) gofmt-clean
  PASS     build       go build ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     vet         go vet ./cmd/ccc/... ./internal/ccc/... (in ccc) -> rc=0
  PASS     test        3 package(s) ok (in ccc)
  PASS     portability pin 83195c8a6861b8c74a4b6cb87512817fed6f8584 (v0.47.0-181-g83195c8a) | module ccc built and tested against the pristine checkout at <pin-cache>/83195c8a6861b8c74a4b6cb87512817fed6f8584 | ran with -modfile=portability.mod (replace -> <pin-cache>/83195c8a6861b8c74a4b6cb87512817fed6f8584) and portability.sum beside it | go build ./cmd/ccc/... ./internal/ccc/... -> rc=0 | 3 package(s) ok
  PASS     selftest    Ran 489 tests in 8.648s (rc=0)
  PASS     parity      … | : 83195c8a6861b8c74a4b6cb87512817fed6f8584 | layout: carry root agentsview/, this repository's module ccc | carried: 5579 file(s) identical to the pinned revision (compared through git's own object store) | deviations: 1 upstream path(s) declared (1 of them carried with the bytes this tree stores) + 1 generated input(s), all present as declared | owned: 0 project-owned prefix(es), plus the carry directory's own boundary; files seen by git: 5777 | inputs: agentsview/internal/pricing/snapshot/litellm_snapshot.json.gz sha256=75097ea1199a3f53590ccbf6ec61aa05a0c471ffc2f44018925d4a895ab5a3e8 (pinned by agentsview/internal/pricing/cmd/litellm-snapshot/main.go) | symlinks hashed by their link target: 4 | declared stored bytes verified: agentsview/frontend/src/lib/utils/__fixtures__/retained-tool-image-1735.json
  PASS     citations   docs/evidence/0002-citations.tsv: 36 row(s) verified | docs/evidence/0007-citations.tsv: 37 row(s) verified | docs/evidence/0008-citations.tsv: 13 row(s) verified | docs/evidence/0009a-citations.tsv: 3 row(s) verified
  PASS     secrets     no leaks found in 223 file(s) this repository owns (the carried upstream tree is covered by the parity step, not by this scan)
GATE: PASS
gate-exit=0
```

Every step PASS, exit 0 — the required `parity`, `citations` and `selftest` included; `portability` ran
against the pin (network was available) rather than skipping. **This transcript is the operator's run on the
staged head.** `gofmt` enumerates the *indexed* Go files (`scripts/gate.py`), so it reads **3,625** here — the
new `ccc/internal/ccc/oracle_test.go` is staged, while the authoring agent's earlier run, with that file still
untracked, printed the base count (`3624 file(s)`). The `secrets` step does not read the index: it walks the
working tree, untracked files included, so its count (223 here, against the earlier run's `197`) is not a
staging effect and is not explained by one — the two runs differ in the files present on disk.

## 6. LOC

`git diff --numstat origin/main` on the head this record travels with — the index untouched, the operator
staging nothing before the measurement:

```
210	0	ccc/internal/ccc/oracle_test.go
10	0	ccc/internal/ccc/testdata/oracle/artifact.jsonl
61	0	ccc/internal/ccc/testdata/oracle/conversation.json
22	0	ccc/internal/ccc/testdata/oracle/receipt.json
33	0	docs/evidence/0009a-citations.tsv
291	0	docs/evidence/0009a-native-oracle-v3.md
54	38	docs/goals/0009a-native-oracle.md
4	1	docs/goals/0009d-codex-lowering.md
1	1	docs/goals/README.md
16	2	docs/plans/0009-decomposition.md
80	0	docs/plans/0009a-native-oracle-v3.md
```

- **Totals: 11 files. +782/−42.** The Go side adds 210 lines against the ≤350 aim; the prose and docs side
  (added lines less the Go test and the three frozen-fixture files, 93 lines) nets 437 against the ≤400 aim —
  a 37-line overrun, this record's own review-disposition sections (§8–§10), which the plan's own budget text
  calls a dispatch-side aim rather than a bound; the delta is record-keeping, not implementation.
- Nothing outside `ccc/internal/ccc/` on the Go side: `codex_target.go` carries no diff; `fixtures_test.go`
  is byte-identical to `origin/main`.
- The frozen expectation is 93 fixture lines (10 of them the artifact's own JSONL records), deliverable
  rather than prose.

## 7. Not verified on this host

- No `windows-latest` leg ran here. The new Go test uses no host-specific path, tool or separator (its only
  inputs are committed files and the writer), but that is a property by inspection, not a Windows
  measurement.
- The two real-turn Codex checks were not run (`--resume-prompt`): the D4 acceptance is the load-level run,
  and a turn needs model access; it is deliberately not part of this increment.
- `scripts/portability.py` needs network; its status on this run is reported in §5 as the gate printed it.
- D5's mechanical enforcement — a conductor rejection receipt for a round that moves the frozen test with
  production code — **does not exist in this tree** (deferred to goal 0009f, owner-approved 2026-11-30);
  nothing here measures such a block, and this record does not claim one.

## 8. Review round 1 (PR #24, head `dd6389e`) — disposition

Cross-family review round 1 returned 2 findings (1×P2 + 1×P3), both documentation-consistency failures, both
**FIXED** here; the reviewed implementation (the Go freeze and its frozen tree) drew no finding.

- **P2 `docs/goals/README.md:18` — the goal index still declared the operator-enforced hold** and the
  superseded Python freeze target, contradicting this goal file's live status. **Fixed**: the index row now
  reads *Re-cut v3, live (2026-11-30): the freeze only*, names the Go test, marks the implementation as on
  `feat/0009a-v3-freeze` awaiting operator acceptance, and points the remainder at goal 0009f; the A2-1 row of
  `docs/plans/0009-decomposition.md` is marked *superseded 2026-11-30*. The goal's `Bounds` records this
  widening by disclosure.
- **P3 `docs/evidence/0009a-native-oracle-v3.md:175` — the recorded formatting pass omitted the new test**
  (§5 was the authoring agent's run on the *unstaged* tree, `gofmt 3624`). **Fixed**: §5 now quotes the
  operator's staged run (`gofmt 3625`) and states why the count moved.

## 9. Review round 2 (PR #24, head `75e538b`) — disposition

Cross-family review round 2 (`gpt-6.2-sol` over `ghc-proxy`'s Responses route; report and prompt under
`~/claw/tasks/2026-11-30/call-ccc-v3-freeze/review-lane-r2/review-2/`) returned 2 findings (1×P2 + 1×P3), both
documentation-consistency failures, both **FIXED** here. The reviewed implementation — the Go freeze and its
frozen tree — again drew no finding, and the reviewer independently re-verified carried-tree parity (5,579
carried paths) and the frozen receipt's byte count, line count and digests.

- **P2 `docs/plans/0009-decomposition.md:36` — the re-cut left 0009d depending on a validator that no longer
  exists.** `docs/goals/0009d-codex-lowering.md` D2 required the **frozen** oracle to validate the *installed*
  artifact, but `ccc/internal/ccc/oracle_test.go` converts one committed conversation in memory and takes no
  installed artifact, so a 0009d lane cannot discharge that clause by running it. **Fixed**: the 0009d D2
  clause and the decomposition's A2-4 row now separate baseline preservation from selected-artifact
  verification — the freeze protects the **unflagged** baseline as a separate regression obligation, while the
  selected artifact's offline validation (against the planned dispositions) and Codex's own loader stay
  0009d's own obligations.
- **P3 `docs/evidence/0009a-native-oracle-v3.md:187` — the evidence misattributed the scan-count change and
  reported the previous head's diff totals.** **Fixed**: §5 no longer explains the `secrets` count by staging
  (that step walks the working tree, untracked files included, so the index cannot explain it); §6 now quotes
  `git diff --numstat origin/main` on the head this record travels with, rather than a pre-fix head's totals.
- **Widened by disclosure**: the goal's `Bounds` now also name the 0009d D2 clause and the decomposition's
  A2-4 row.

## 10. Review round 3 (PR #24, head `9268076`) — disposition

Cross-family review round 3 (`gpt-6.2-sol` @ `ghc-proxy`; report and prompt under
`~/claw/tasks/2026-11-30/call-ccc-v3-freeze/review-lane-r3/review-3/`) returned **1 finding (1×P3)** — no P1 or
P2, and again no finding on the implementation (the Go freeze and its frozen tree). The reviewer independently
re-verified the carried tree (all upstream entries against the pinned Git tree; the local entries against HEAD,
the index and the working tree) and recomputed the frozen artifact's byte count, its ten LF-terminated
JSON-object lines and its whole-file/per-line SHA-256 values.

- **P3 `docs/plans/0009-decomposition.md:71` — the live re-cut never states the read-only rule.** D5 requires
  both the goal and the decomposition to say that `oracle_test.go` and `testdata/oracle/` are read-only for the
  rest of goal 0009; the decomposition's live section named the files and described only the enforcement
  deferred to 0009f, while its one explicit read-only clause sat in the superseded Python row. **Fixed**: the
  re-cut section now states the rule as live policy and says plainly that the gate does not enforce it yet —
  policy and deferred enforcement stated separately, so a later lane reading the decomposition does not have to
  infer either.
- Findings by round: 2 → 2 → 1; severity 1×P2 + 1×P3 → 1×P2 + 1×P3 → **1×P3**. Every round's findings have been
  on the documentation surface; the reviewed implementation has drawn none in any round.
