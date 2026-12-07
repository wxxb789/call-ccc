#!/usr/bin/env python3
"""Verify the Pi route natively, both directions, against the installed Pi binary.

This is the target-side native verification for goal 0005 (Pi continuation), and it is deliberately
**not** a gate step, exactly like ``scripts/codex-native-check.py`` and ``scripts/claude-native-check.py``:
it needs the target harness installed and, for a real turn, model access. The gate keeps deciding the
offline half (the inherited reader's round trip, the install rules, the reported losses, the CLI shape).

What it does, for the direction it is asked about:

1. copies the source fixture into the run's own scratch tree and rewrites **only** the recorded working
   directory it names to a directory inside that tree, so the session it converts belongs to a path this
   run owns and the target's own lookup can find what it installs;
2. plants an unrelated session in the target home the run will write into;
3. converts through the CLI (``ccc continue … --json``), reading the conversion, installation and the
   structural read-back out of the report rather than trusting them;
   with ``--selection SPEC`` the conversion is a selected one (``--select SPEC``): the report's selection
   block and per-record disposition table are checked, and the marker expectations are asserted against
   the harness's own ``get_messages`` answer -- never against a reader this script re-derives from the
   file;
4. runs Pi's **own loader** offline (``pi --mode rpc``: ``get_state``/``get_messages``) against a
   **throw-away copy** of the installed session, with an unknown-id control arm, and compares what the
   harness answered about the session with what the installed file's own bytes say;
5. with ``--resume-prompt``, runs one real turn through the printed invocation and prints the target's own
   answer under ``native_check_common.TURN_OUTPUT_MARKER``;
6. re-digests the source tree, the planted session and every session the home already held, so "nothing
   else moved" is a measurement rather than a claim.

The Pi home it uses is a scratch directory seeded with the **provider definitions** the host's own
``models.json`` holds, with every credential-bearing field dropped (a provider's ``apiKey``/``headers``,
a ``models`` entry's ``headers`` and a ``modelOverrides`` entry's ``headers``) and the chosen provider's
key taken from the environment through a ``$NAME`` reference; a selected provider whose endpoint URL
itself carries a credential (URL userinfo, a query) is not copied at all, because its address cannot be
scrubbed without sending the harness somewhere the host did not name, and the report names it. Nothing
in a credential store is read, copied or written. A home the caller names with ``--target-home`` is used
exactly as it is found: nothing is seeded into it, so a configuration (and the credential references in
it) the caller put there is not replaced by the seed above -- the converted session this run installs
there is the only file it leaves, and a requested turn grows that. A host with no provider
configured for the chosen model is reported as a named skip with that reason, not as a pass.
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from native_check_common import (  # noqa: E402
    CD_WORD,
    OPERATOR_WORD,
    PROMPT_PLACEHOLDER,
    RESULTS,
    bounded,
    credential_free_url,
    home_holds_id,
    installed_counts,
    print_answer,
    record,
    report,
    reported_invocation as _shared_reported_invocation,
    rewrite_source_cwd,
    rpc_answer,
    run,
    session_id_from_header,
    session_tree,
    sha256,
    shell_words,
    spelled_as_invocation,
    tree_digest,
)

#: Where this repository keeps its committed native-shaped fixtures, and the provider directories under
#: it. A Pi fixture is one session file named by its own header id.
FIXTURE_ROOT = Path("ccc/internal/ccc/testdata/fixtures")
SOURCE_PROVIDER = "claude"
TARGET_PROVIDER = "pi"
SOURCE_SESSION = "9f2c1d47-9c3a-4f8f-9a4a-7b1e5c2d6f10"

#: The same session, read as a *source* by the opposite direction: the committed Pi fixture, converted
#: into a previously supported target harness through the same pipeline every other source uses.
PI_BACK_SOURCE_SESSION = "01a1c335-7098-71c2-a91b-b5295c0464f5"
PI_BACK_TARGET = "claude"

GO_TAGS = "fts5"

#: The selection this harness converts when `--selection` is given without markers of its own, and the
#: marker sets its native assertions use: the committed fixture's records 0-3 are its prompt, the
#: assistant's first answer, the recorded Read call and the result that answers it; record 4 is the
#: answer after them, whose text is the excluded marker.
DEFAULT_SELECTION = "0-3"
DEFAULT_SELECTION_MARKERS = (
    "Summarize the retry policy in internal/retry/policy.go.",
    "I will read the retry policy first.",
    "const MaxAttempts = 4",
)
DEFAULT_SELECTION_EXCLUDED = ("Four attempts with exponential backoff",)

#: The binary this harness builds and drives. It lives under `bin/`, which `.gitignore` covers, so a run
#: leaves the repository exactly as it found it: `scripts/upstream-parity.py` refuses a tree holding a
#: file that is neither carried nor project-owned, and a build output written to the repository root
#: would be exactly that. It is a name of its own, not a sibling route's binary, so two harnesses run
#: side by side cannot overwrite each other's build mid-run.
BINARY = Path("bin", "ccc-native-check-pi")

#: The environment variables that name a source root for the conversion's reader, per provider, and the
#: variable that names the Pi data directory. They mirror the names the configuration resolves.
SOURCE_ROOT_ENV = {"claude": "CLAUDE_PROJECTS_DIR", "pi": "PI_DIR"}
PI_HOME_ENV = "PI_CODING_AGENT_DIR"

#: The variable the printed line and the loader check both use to name the sessions tree inside the data
#: directory. Pi reads it ahead of the agent directory's own default, so naming it is what makes the
#: printed lookup, the verified lookup and the installation location the same directory.
PI_SESSION_DIR_ENV = "PI_CODING_AGENT_SESSION_DIR"

#: How each target harness's printed invocation names its data directory, so this harness reads the
#: assignment out of the route's own line rather than assuming one route's spelling twice. The home
#: variable is the one the harness reads its data directory from: none of them has a flag for it, so it
#: is set as a leading assignment. (The session word itself is not spelled here: the check compares the
#: printed line against the argument vector the report printed, which already carries the route's own
#: session flag.)
TARGET_INVOCATION = {
    "pi": {"home_env": PI_HOME_ENV, "session_dir_env": PI_SESSION_DIR_ENV},
    "claude": {"home_env": "CLAUDE_CONFIG_DIR"},
}

PI_SESSION_SUBDIR = "sessions"
UNRELATED_PROJECT = "unrelated-project"
UNRELATED_SESSION = "00000000-0000-4000-8000-0000000000ff"

#: The workspace the rewritten source session belongs to, relative to the scratch root. It is one segment
#: so the project directory Pi derives from it is a single readable name.
WORKSPACE = "workspace"


def pi_project_dir(cwd: str) -> str:
    """The directory Pi files one working directory's sessions under: the leading separator removed,
    every `/`, `\\` and `:` replaced by `-`, wrapped in `--` on both sides. It mirrors the Go function
    ``PiProjectDir`` (internal/ccc/pi_target.go), which is itself the spelling the installed harness's own
    ``getDefaultSessionDirPath`` computes."""
    trimmed = cwd.replace("\\", "/").lstrip("/")
    for character in ("/", ":"):
        trimmed = trimmed.replace(character, "-")
    return f"--{trimmed}--"


def pi_session_tree(home, workspace) -> str:
    """The sessions tree one working directory's session is installed into and looked up in, below a data
    directory: its own project directory under the default `sessions` root. It mirrors the Go side
    (``internal/ccc/pi_verify.go``'s ``piSessionTree``, which joins the same three names with
    ``filepath.Join``): the join mechanism (including the Windows-shaped separator rule) is
    `session_tree`, and the project directory is Pi's own spelling (``pi_project_dir``)."""
    return session_tree(home, PI_SESSION_SUBDIR, pi_project_dir(str(workspace)))


def pi_session_file_name(timestamp: str, session_id: str) -> str:
    """The name Pi's own writer gives a session file, from an ISO 8601 instant: separators replaced by
    dashes and the session id appended."""
    stamp = timestamp.replace(":", "-").replace(".", "-")
    return f"{stamp}_{session_id}.jsonl"


def host_pi_providers(host_agent_dir: Path) -> dict:
    """The provider definitions the host's own Pi ``models.json`` holds, or an empty mapping when the
    host has none.

    "A host with no provider configured for the chosen model" is a state the module docstring promises to
    report as a named skip, not a crash: a missing file, or a file that holds no ``providers`` object (its
    own schema is all-or-nothing), is that state, and a run that meets one still has to reach its
    ``RESULT:`` line. The read is guarded here so every caller -- the seeding below and the run's own
    provider selection -- answers the same document rather than each re-reading the file.
    """
    models_path = host_agent_dir / "models.json"
    if not models_path.is_file():
        return {}
    try:
        document = json.loads(models_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return {}
    providers = document.get("providers") if isinstance(document, dict) else None
    return providers if isinstance(providers, dict) else {}


#: The fields a Pi provider definition resolves as a credential: the provider's own ``apiKey`` and
#: ``headers``, and the ``headers`` a ``models`` entry or a ``modelOverrides`` entry may carry (Pi's own
#: reference -- docs/models-configuration.md -- says a header's values "resolve like apiKey", at all three
#: levels). They are named once here and dropped wherever they appear in a definition, so a level Pi's
#: schema adds later cannot leave a literal secret in a document this harness copies.
CREDENTIAL_FIELDS = ("apiKey", "headers")

#: The fields a Pi provider definition resolves as an endpoint: the provider's own ``baseUrl`` and the
#: ``baseUrl`` a ``models`` entry may carry. A definition holding one of these that is not credential-free
#: is refused whole (``carries_credential_endpoint``) rather than copied with its endpoint removed, the
#: same policy the Codex checker applies to ``base_url``: half a provider definition would send the
#: harness to Pi's own default address instead of the one the host named.
ENDPOINT_FIELDS = ("baseUrl",)


def scrub_credentials(value):
    """One provider definition with every credential-bearing field dropped, at any depth.

    A filter that looked only at the provider's own level would keep a literal ``Authorization`` header
    inside a ``models`` entry or a ``modelOverrides`` entry -- both supported by Pi 1.5.2, and both
    written into the scratch ``models.json`` -- so the walk is by shape rather than by a fixed list of
    paths, and a definition embedded anywhere in the document is scrubbed the same way.
    """
    if isinstance(value, dict):
        return {key: scrub_credentials(item) for key, item in value.items()
                if key not in CREDENTIAL_FIELDS}
    if isinstance(value, list):
        return [scrub_credentials(item) for item in value]
    return value


def carries_credential_endpoint(value) -> bool:
    """Whether one provider definition names an endpoint URL that carries a credential, at any depth.

    A credential can be written into a URL the same way it is written into a header -- as userinfo
    (``https://user:token@host/v1``) or as a query (``?token=…``) -- and the field scrubbed here is not
    one this walk drops: it is the address the harness itself would call, so silently rewriting it to a
    credential-free spelling would send the run somewhere the host did not name. The provider is instead
    left out of the scratch ``models.json`` whole, and the run's report names it. The policy is the Codex
    checker's own (``credential_free_url``, shared through ``native_check_common``).
    """
    if isinstance(value, dict):
        for key, item in value.items():
            if key in ENDPOINT_FIELDS and isinstance(item, str) and not credential_free_url(item):
                return True
            if carries_credential_endpoint(item):
                return True
    elif isinstance(value, list):
        for item in value:
            if carries_credential_endpoint(item):
                return True
    return False


def seed_pi_home(
    home: Path, host_agent_dir: Path, providers: list[str],
) -> tuple[list[str], list[str], list[str]]:
    """Seed a scratch Pi agent directory with the host's provider definitions, minus every credential.

    Pi's ``models.json`` is read as a whole document and its schema is all-or-nothing, so a provider the
    host holds that this run does not need is left out rather than copied and hoped about; a provider whose
    ``apiKey`` is dropped must still resolve a credential from the environment, which is why the key is
    written back as an ``$ENV`` reference. Every definition is scrubbed at every level (``scrub_credentials``
    -- the provider's own fields, its ``models`` entries and its ``modelOverrides`` entries), so a literal
    header a model-level definition carries is dropped like the provider's own. A selected provider whose
    endpoint URL carries a credential is not copied at all (``carries_credential_endpoint``), because its
    address cannot be scrubbed without changing where the harness would call. Answers the provider names
    seeded, the ones left out as not needed, and the ones left out for their endpoint's credential.
    """
    host_models = host_pi_providers(host_agent_dir)
    seeded: dict[str, object] = {}
    left_out: list[str] = []
    refused_endpoints: list[str] = []
    for name, provider in host_models.items():
        if name not in providers:
            left_out.append(name)
            continue
        if carries_credential_endpoint(provider):
            refused_endpoints.append(name)
            continue
        kept = scrub_credentials(provider)
        reference = provider.get("apiKey")
        if isinstance(reference, str) and reference.startswith("$"):
            kept["apiKey"] = reference
        else:
            # The host names its credential in the auth store instead; the environment variable Pi's own
            # provider-id convention derives is the one this run points at, and it is named in the report.
            kept["apiKey"] = "$" + name.upper().replace("-", "_") + "_API_KEY"
        seeded[name] = kept
    if not seeded:
        return [], left_out, refused_endpoints
    home.mkdir(parents=True, exist_ok=True)
    (home / "models.json").write_text(json.dumps({"providers": seeded}, indent=1), encoding="utf-8")
    return sorted(seeded), sorted(left_out), sorted(refused_endpoints)


def first_user_text(session: Path) -> str:
    """The first user prompt one session file records, whatever transcript shape wrote it.

    The two shapes this harness reads spell the role differently -- a Pi session writes a `message` entry
    whose payload carries `role: "user"`, a Claude transcript a record whose own `type` is `user` -- so
    the role is read from either place and the prompt's text is taken from the record's content. That is
    the whole reader a source fixture needs here; nothing else about either format is interpreted.
    """
    for line in session.read_text(encoding="utf-8").splitlines():
        stripped = line.strip()
        if not stripped:
            continue
        try:
            entry = json.loads(stripped)
        except json.JSONDecodeError:
            continue
        message = entry.get("message")
        if not isinstance(message, dict):
            continue
        role = message.get("role") or entry.get("type")
        if role != "user":
            continue
        content = message.get("content")
        if isinstance(content, str):
            return content
        if isinstance(content, list):
            for block in content:
                if isinstance(block, dict) and block.get("type") == "text":
                    return block.get("text", "")
    return ""


def installed_entry_counts(session: Path) -> dict[str, int]:
    """What one installed Pi session file holds, from its own bytes: entries by record type, and the
    message roles. The body is the sibling harnesses' shared `installed_counts`."""
    return installed_counts(session)


def assistant_messages_without_usage(session: Path) -> tuple[int, int]:
    """How many `message` records one session file holds whose role is `assistant`, and how many of them
    lack a `usage` object.

    Pi's own loader indexes `message.usage` on every assistant message it reads, so an assistant record
    without one is a file the target would not read as written. The count is taken from the parsed
    records, the same walk `installed_entry_counts` makes: a whole-file substring search for `usage` is
    satisfied by a *message text* that happens to spell the word, which is not a usage object and is not
    what the target's loader reads.
    """
    assistants = 0
    without = 0
    for line in session.read_text(encoding="utf-8").splitlines():
        stripped = line.strip()
        if not stripped:
            continue
        try:
            entry = json.loads(stripped)
        except json.JSONDecodeError:
            continue
        if entry.get("type") != "message":
            continue
        message = entry.get("message")
        if not isinstance(message, dict) or message.get("role") != "assistant":
            continue
        assistants += 1
        if not isinstance(message.get("usage"), dict):
            without += 1
    return assistants, without


def pi_tool_names(session: Path) -> list[str]:
    """Every tool name one session file's call blocks record, in order."""
    names: list[str] = []
    for line in session.read_text(encoding="utf-8").splitlines():
        stripped = line.strip()
        if not stripped:
            continue
        try:
            entry = json.loads(stripped)
        except json.JSONDecodeError:
            continue
        if entry.get("type") != "message":
            continue
        content = (entry.get("message") or {}).get("content")
        if not isinstance(content, list):
            continue
        for block in content:
            if isinstance(block, dict) and block.get("type") == "toolCall":
                names.append(block.get("name", ""))
    return names


def ask_pi_loader(pi: str, home: Path, cwd: Path, session_id: str, timeout: int = 90) -> tuple[str, str]:
    """Ask Pi's own loader for one session's state and messages, offline, and answer its stdout and
    stderr. The session is resolved by id through the sessions tree the printed line names -- the project
    directory the conversion installed it under -- and the process runs from the session's own working
    directory, exactly as ``internal/ccc/pi_verify.go`` runs it.

    The caller points this at a **copy** of the session, never at the installed file: measured on 1.5.2,
    an RPC run appends its own records (a `thinking_level_change` among them) to the session it opens, so
    driving the loader against the installed file would alter what the conversion published. The
    installed file's own digest is compared around the whole load stage, which is what makes that
    measurement an assertion rather than a note."""
    commands = "\n".join([
        json.dumps({"id": "state", "type": "get_state"}),
        json.dumps({"id": "messages", "type": "get_messages"}),
    ]) + "\n"
    environment = dict(os.environ)
    environment[PI_HOME_ENV] = str(home)
    # The sessions tree is named explicitly, as the printed line names it: Pi reads this variable ahead of
    # the agent directory's own default, so removing it (as this check once did) verified a lookup the
    # printed command does not make when the caller's own shell holds the variable.
    environment[PI_SESSION_DIR_ENV] = pi_session_tree(home, cwd)
    completed = subprocess.run(
        [pi, "--mode", "rpc", "--session", session_id, "--no-tools", "--offline"],
        input=commands, cwd=str(cwd), env=environment, capture_output=True, text=True, timeout=timeout,
    )
    return completed.stdout, completed.stderr


def model_visible_roles(session: Path) -> list[str]:
    """The roles the harness's own loader builds from one session file, in order: the latest compaction
    entry **on the path the loader walks** (reported as ``compactionSummary``), then every message entry
    after it on that path, and nothing off the path. It mirrors the Go function ``piModelVisibleRoles``
    (internal/ccc/pi_verify.go).

    The walk is the harness's own, re-derived from its answer rather than assumed (measured on 1.5.2): the
    loader starts at the file's **last** entry, follows ``parentId`` back to the tree's root and rebuilds
    the reversed path, so an entry the file holds but no later record hangs off is recorded history and
    not context, and a compaction entry standing off that path is not a boundary anything is rebuilt from.
    The path is read from the file's own ``parentId`` values, never from file order: a parentId the file
    does not hold, a record naming itself and a loop each end the walk where they are reached, which is the
    same partial path the loader would have. Reading the latest compaction in file order instead is only
    accidentally right for single-chain files -- the committed branch fixture's compaction entry and the
    turn after it stand off its last entry's path, and the loader answers ``[user, assistant, assistant]``
    (no ``compactionSummary``).
    """
    records: list[dict] = []
    for line in session.read_text(encoding="utf-8").splitlines():
        stripped = line.strip()
        if not stripped:
            continue
        try:
            entry = json.loads(stripped)
        except json.JSONDecodeError:
            continue
        if entry.get("type") in ("", "session"):
            continue
        records.append(entry)
    if not records:
        return []
    index_by_id = {entry.get("id"): index for index, entry in enumerate(records) if entry.get("id")}
    reversed_path: list[dict] = []
    visited: set[int] = set()
    index = len(records) - 1
    while index not in visited:
        visited.add(index)
        entry = records[index]
        reversed_path.append(entry)
        parent = entry.get("parentId")
        if not isinstance(parent, str) or parent not in index_by_id:
            break
        index = index_by_id[parent]
    path = list(reversed(reversed_path))
    boundary = -1
    for index, entry in enumerate(path):
        if entry.get("type") == "compaction":
            boundary = index
    roles: list[str] = []
    if boundary >= 0:
        roles.append("compactionSummary")
    for entry in path[boundary + 1:]:
        if entry.get("type") != "message":
            continue
        message = entry.get("message")
        roles.append(message.get("role", "") if isinstance(message, dict) else "")
    return roles


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", type=Path, default=Path(__file__).resolve().parent.parent)
    parser.add_argument("--pi", default="pi", help="the Pi binary to verify against")
    parser.add_argument("--claude", default="claude",
                        help="the Claude Code binary to verify against for the pi-to-claude direction "
                             "(default: claude on PATH)")
    parser.add_argument("--direction", choices=("claude-to-pi", "pi-to-claude"), default="claude-to-pi",
                        help="which route to verify (default: the Pi target)")
    parser.add_argument("--source", default=None,
                        help=f"the source session to convert (default: the committed "
                             f"{SOURCE_SESSION} Claude fixture, or the Pi fixture for pi-to-claude)")
    parser.add_argument("--target-home", type=Path,
                        help="the target harness's data directory (default: a scratch one)")
    parser.add_argument("--resume-prompt",
                        help="run one real turn in the installed session with this prompt")
    parser.add_argument("--expect", help="require the resume turn's answer to contain this text")
    parser.add_argument("--selection", default=None,
                        help="convert with --select SPEC and assert the selected history against the "
                             f"harness's own get_messages answer (default markers: the committed "
                             f"fixture's records {DEFAULT_SELECTION})")
    parser.add_argument("--marker", action="append", default=[],
                        help="a text the selected history must show in the harness's own get_messages "
                             "answer (repeatable; with --selection)")
    parser.add_argument("--excluded-marker", action="append", default=[],
                        help="a text the selected history must not show in the harness's own "
                             "get_messages answer (repeatable; with --selection)")
    parser.add_argument("--pi-dir", type=Path,
                        help="the host's Pi agent directory to seed provider definitions from "
                             "(default: $PI_CODING_AGENT_DIR, else ~/.pi/agent)")
    parser.add_argument("--keep", action="store_true", help="keep the scratch directory and say where it is")
    parser.add_argument("--json", action="store_true", help="also print a machine-readable summary")
    args = parser.parse_args(argv)
    if args.selection is not None and not args.marker and not args.excluded_marker:
        if args.selection != DEFAULT_SELECTION:
            print(f"--selection {args.selection} names no markers: pass --marker/--excluded-marker for a "
                  f"specification other than the committed fixture's default ({DEFAULT_SELECTION})",
                  file=sys.stderr)
            return 2
        args.marker = list(DEFAULT_SELECTION_MARKERS)
        args.excluded_marker = list(DEFAULT_SELECTION_EXCLUDED)
    if args.selection is None and (args.marker or args.excluded_marker):
        print("--marker/--excluded-marker describe a selection and need --selection SPEC", file=sys.stderr)
        return 2
    if args.selection is not None and args.direction != "claude-to-pi":
        print(f"--selection describes the Claude Code → Pi route, and --direction {args.direction} is "
              f"not that route: this build performs no selection on it", file=sys.stderr)
        return 2

    repo = args.repo.resolve()
    fixture_root = repo / FIXTURE_ROOT
    pi = shutil.which(args.pi)
    # The Pi binary is this direction's target harness only where the Pi target is the one driven; the
    # pi-to-claude direction's source is a committed fixture read by the inherited reader, and its native
    # half is Claude's own loader, so a host without Pi can still verify it.
    if pi is None and args.direction == "claude-to-pi":
        print(f"RESULT: INCOMPLETE — 0 check(s) ran; {args.pi} is not on PATH, so the native half of "
              f"{args.direction} (whose target harness is Pi) could not run")
        return 2
    go = shutil.which("go")
    if go is None:
        print("go is not on PATH: this harness builds ccc with the Go toolchain", file=sys.stderr)
        return 2

    host_pi_dir = args.pi_dir or (
        Path(os.environ[PI_HOME_ENV]) if os.environ.get(PI_HOME_ENV) else Path.home() / ".pi" / "agent")

    scratch = Path(tempfile.mkdtemp(prefix="ccc-pi-native-check-")).resolve()
    workspace = scratch / WORKSPACE
    workspace.mkdir(parents=True, exist_ok=True)

    if args.direction == "claude-to-pi":
        source_provider, target_provider = SOURCE_PROVIDER, TARGET_PROVIDER
        source_session = args.source or SOURCE_SESSION
        candidates = sorted((fixture_root / source_provider).rglob(f"*{source_session}.jsonl"))
    else:
        source_provider, target_provider = "pi", PI_BACK_TARGET
        source_session = args.source or PI_BACK_SOURCE_SESSION
        candidates = sorted((fixture_root / source_provider).glob(f"{source_session}.jsonl"))
    if len(candidates) != 1:
        print(f"expected exactly one {source_provider} fixture for {source_session} below "
              f"{fixture_root / source_provider}, found {len(candidates)}", file=sys.stderr)
        return 2
    source = candidates[0]

    source_root = scratch / f"{source_provider}-source"
    destination = source_root / source.relative_to(fixture_root / source_provider)
    recorded_cwd = rewrite_source_cwd(source, destination, workspace)

    named_home = args.target_home is not None
    home = args.target_home.resolve() if args.target_home else scratch / f"{target_provider}-home"
    home.mkdir(parents=True, exist_ok=True)
    seeded_providers: list[str] = []
    left_out: list[str] = []
    refused_endpoints: list[str] = []
    configured_providers: list[str] = []
    if target_provider == TARGET_PROVIDER and not named_home:
        wanted = [reference for reference in [os.environ.get("CCC_PI_NATIVE_PROVIDER")] if reference]
        if not wanted:
            wanted = sorted(host_pi_providers(host_pi_dir))
        seeded_providers, left_out, refused_endpoints = seed_pi_home(home, host_pi_dir, wanted)
        if not wanted:
            # The module docstring's promise: a host with no provider configured for the chosen model is
            # a named skip with that reason, not a crash and not a pass. The conversion can still run --
            # the provider is what a *turn* needs -- so the run continues and records the skip beside its
            # other checks rather than stopping at the first state this host cannot satisfy.
            record("a Pi provider is configured for the chosen model", False,
                   f"no provider configured: {host_pi_dir / 'models.json'} names no provider and "
                   f"$CCC_PI_NATIVE_PROVIDER is unset, so no provider definition was seeded for this run",
                   skipped=True)
        elif not seeded_providers:
            # The same promise for the refusal below: a provider this run will not copy is a state with
            # a reason, and the reason is recorded rather than left for a turn to fail over.
            refused = ", ".join(refused_endpoints)
            record("a Pi provider is configured for the chosen model", False,
                   f"no provider definition was seeded for this run: {host_pi_dir / 'models.json'} "
                   f"defines none of the selected provider(s)"
                   + (f", and the one(s) it does define that were selected ({refused}) name an endpoint "
                      f"URL carrying a credential, which this run does not copy"
                      if refused else ""),
                   skipped=True)
    elif target_provider == TARGET_PROVIDER:
        # A home the caller named is the caller's data directory and the seed does not touch it: seeding
        # `models.json` there would replace provider definitions and credential references the caller put
        # in it, and the comparisons this run makes cover session files only, so the loss would be
        # invisible. What a real turn needs is a provider the home already defines, and that is what the
        # check below reports.
        configured_providers = sorted(host_pi_providers(home))
        record("a Pi provider is configured for the chosen model", bool(configured_providers),
               f"the caller's home already names {len(configured_providers)} provider(s): "
               f"{', '.join(configured_providers)}" if configured_providers else
               f"the caller's home {home} names no provider in its models.json, and this run does not "
               f"write one there: a home the caller named is not seeded, so a turn "
               f"(--resume-prompt) needs a provider that home already defines",
               skipped=not configured_providers)

    unrelated = home / PI_SESSION_SUBDIR / f"--{UNRELATED_PROJECT}--" / \
        pi_session_file_name("2026-01-01T00-00-00-000Z", UNRELATED_SESSION)
    if unrelated.exists():
        print(f"{unrelated} already exists: this harness plants its own fabricated session under that name "
              f"and will not overwrite one that is there", file=sys.stderr)
        return 2
    unrelated.parent.mkdir(parents=True, exist_ok=True)
    unrelated.write_text(json.dumps({
        "type": "session", "version": 3, "id": UNRELATED_SESSION,
        "timestamp": "2026-01-01T00:00:00.000Z", "cwd": f"/home/user/{UNRELATED_PROJECT}",
        "records": "a session this run must not touch",
    }) + "\n", encoding="utf-8")

    # The pi-to-claude direction's target harness is named by `--claude` (the sibling's own flag), so a
    # Claude Code binary that is not on PATH can be named directly; every other direction drives the Pi
    # binary the `--pi` flag resolves. The same word is passed to the CLI as `--target-binary` and read
    # back out of the report, so the invocation this run checks is the one it drove.
    # The executable this run resolved is the one the conversion is driven through: a bare name handed to
    # the CLI would be searched for again by its own process, so an installation outside PATH could not
    # verify its conversion at all and a second installation on PATH would be exercised by one stage and
    # not the other.
    target_binary = args.claude if target_provider == PI_BACK_TARGET else pi
    assert target_binary is not None
    target_path = shutil.which(target_binary)

    print(f"repo:        {repo}")
    print(f"direction:   {args.direction} ({source_provider}:{source_session} → {target_provider})")
    print(f"target:      {target_binary} ({target_path or 'not on PATH'})")
    if target_provider == PI_BACK_TARGET:
        print(f"claude:      {target_binary}")
    if target_provider == TARGET_PROVIDER:
        print(f"pi:          {pi}" + (f" ({run([pi, '--version']).stdout.strip()[:40]})" if pi else ""))
    print(f"source:      {source.relative_to(repo)} (copied to {destination})")
    if target_provider == TARGET_PROVIDER:
        print(f"workspace:   {workspace} -> project dir {pi_project_dir(str(workspace))}")
    else:
        # The installed path here is the target's own spelling, not Pi's, so naming Pi's project
        # directory for this direction would name a directory that does not exist.
        print(f"workspace:   {workspace}")
    print(f"target home: {home}")
    if target_provider == TARGET_PROVIDER and not named_home:
        print(f"pi models:   seeded provider(s) {', '.join(seeded_providers) or '(none)'} from {host_pi_dir}"
              + (f"; left out (not needed here): {', '.join(left_out)}" if left_out else "")
              + (f"; left out (their endpoint URL carries a credential): {', '.join(refused_endpoints)}"
                 if refused_endpoints else "")
              + "; every credential field dropped, keys resolved from the environment")
    elif target_provider == TARGET_PROVIDER:
        print(f"pi models:   the caller's home names {len(configured_providers)} provider(s); nothing was "
              f"seeded into it (a home the caller named is not seeded; the installed session is the file "
              f"this run leaves there)")
    print(f"the source fixture's recorded working directory ({recorded_cwd or 'none recorded'}) is rewritten "
          f"to the workspace, so the session belongs to a path this run owns and the target's own lookup "
          f"can find what it installs")
    print()

    source_root_before = tree_digest(source_root)
    planted_before = sha256(unrelated)
    existing_sessions = {path: sha256(path) for path in home.rglob("*.jsonl") if path != unrelated}

    # Everything below runs inside a `finally` that removes the fabricated unrelated session this harness
    # planted: it is removed however the run ends -- after every check, or from any of the branches that
    # return early -- so a caller-named `--target-home` is left as it was found apart from the converted
    # session this run installed, and a second run against the same home plants its own session instead of
    # meeting its own leftover.
    try:
        build_parent = (repo / BINARY).parent
        build_parent.mkdir(parents=True, exist_ok=True)
        build = run([go, "build", f"-tags={GO_TAGS}", "-o", str(repo / BINARY), "./cmd/ccc"],
                    cwd=repo / "ccc")
        if build.returncode != 0:
            record("ccc builds with the flags upstream ships", False, build.stderr.strip()[:400])
            return 2
        record("ccc builds with the flags upstream ships", True)

        env = {SOURCE_ROOT_ENV[source_provider]: str(source_root)}
        command = [str(repo / BINARY), "continue", f"{source_provider}:{source_session}", "--to",
                   target_provider, "--target-home", str(home), "--target-binary", target_binary, "--json"]
        if args.selection is not None:
            command += ["--select", args.selection]
        if args.resume_prompt:
            command += ["--verify", "resume", "--resume-prompt", args.resume_prompt]
        convert = run(command, cwd=repo, env=env)

        document: dict = {}
        try:
            document = json.loads(convert.stdout)
        except json.JSONDecodeError:
            record("ccc continue writes one JSON result document", False,
                   bounded(convert.stdout or convert.stderr, 400))
            return 1
        record("ccc continue writes one JSON result document", True)

        conversion = document.get("conversion") or {}
        installation = document.get("installation") or {}
        target = document.get("target_session") or {}
        verification = document.get("verification") or {}
        losses = {loss.get("category"): loss.get("count") for loss in conversion.get("losses") or []}
        carried = conversion.get("carried") or {}

        record("the conversion reports the conversation it carried and every loss category",
               conversion.get("state") == "converted" and carried.get("messages", 0) > 0 and bool(losses),
               f"carried {carried.get('messages')} message(s), {carried.get('tool_calls')} call(s), "
               f"{carried.get('tool_results')} result(s); loss categories named: {len(losses)}")
        record("the structural read-back verified the installed session",
               (verification.get("structure") or {}).get("state") == "verified",
               bounded((verification.get("structure") or {}).get("detail", ""), 300))
        if args.selection is not None:
            _check_selection(args, document)
            source_text = destination.read_text(encoding="utf-8", errors="replace")
            for marker in args.excluded_marker:
                record(f"the excluded marker is in the source the selection leaves behind: {marker!r}",
                       marker in source_text,
                       f"{source_text.count(marker)} occurrence(s) in the copied source")
        load_state = (verification.get("load") or {}).get("state", "")
        load_detail = (verification.get("load") or {}).get("detail", "")
        if target_path is None:
            # The target harness is not installed: its own loader cannot run, and this harness says so
            # with the CLI's own words instead of reading the absent verification as a failed conversion.
            record(f"the target harness ({target_binary}) is installed", False,
                   f"not on PATH; the CLI reported the load check as {load_state or 'absent'}"
                   + (f": {bounded(load_detail, 200)}" if load_detail else ""))
            record("ccc continue exits 0 for a conversion whose conversion and read-back ran",
                   convert.returncode == 0,
                   f"exit {convert.returncode}; stderr {bounded(convert.stderr, 300)}")
        else:
            record("ccc continue exits 0 for a conversion whose verification ran", convert.returncode == 0,
                   f"exit {convert.returncode}; stderr {bounded(convert.stderr, 300)}")
        session_id = target.get("session_id", "")
        installed = Path(target.get("path", ""))
        if not session_id or not installed.is_file():
            record("the installed session exists at the reported path", False,
                   f"session_id={session_id!r} path={target.get('path')!r}")
            _report(args, scratch, document)
            return 1
        record("the installed session exists at the reported path", True,
               f"{installed.relative_to(home)} [{(installation or {}).get('mechanism')}]")

        counts = installed_entry_counts(installed)
        if target_provider == TARGET_PROVIDER:
            record("the installed file is a Pi session, installed where its working directory spells",
                   installed.parent == home / PI_SESSION_SUBDIR / pi_project_dir(str(workspace))
                   and counts.get("session") == 1,
                   f"{installed.relative_to(home)}; entries {dict(sorted(counts.items()))}")
            if args.selection is None:
                # These two read the whole source against the file, which only the unflagged arm
                # converts: a selection may legitimately leave the first prompt or the tool record out.
                prompt = first_user_text(destination)
                record("the installed file carries the source's own first prompt",
                       bool(prompt) and prompt.strip() in installed.read_text(encoding="utf-8"),
                       f"{prompt[:60]!r}")
                tools = pi_tool_names(installed)
                record("the installed file holds the source's tool call and its result",
                       bool(tools) and counts.get("role:toolResult", 0) >= 1
                       and carried.get("tool_calls", 0) == len(tools),
                       f"call block(s) {tools}, toolResult record(s) {counts.get('role:toolResult', 0)}")
            assistants, without_usage = assistant_messages_without_usage(installed)
            record("the installed file's assistant records carry a usage object",
                   assistants > 0 and without_usage == 0,
                   f"{assistants} assistant message(s), {without_usage} without a usage object")

        # The report's own load state, and then Pi's loader asked again by this harness: the report is one
        # read of the harness's answer, and this is another, against the file rather than against the
        # report.
        if target_provider == TARGET_PROVIDER:
            report = verification.get("load") or {}
            record("the load check verified the installed session natively",
                   report.get("state") == "verified", bounded(report.get("detail", ""), 400))
            _check_pi_loader(pi, home, workspace, session_id, installed,
                             selection=args.selection is not None,
                             markers=tuple(args.marker), excluded=tuple(args.excluded_marker))
        else:
            # The target here is not Pi: the CLI's own verification ran that harness's loader
            # (`verification.load`), and its state is recorded so a PASS for this direction rests on the
            # loader's own answer and not only on the CLI's exit code. When the harness is absent there is
            # no loader answer to verify, and the dedicated check above already says why -- so this one is
            # recorded only when the harness was there to answer.
            if target_path is not None:
                record("the load check verified the installed session natively",
                       load_state == "verified", bounded(load_detail, 400))

        resume = verification.get("resume") or {}
        if args.resume_prompt:
            record("the resume check verified one real turn through the printed invocation",
                   resume.get("state") == "verified", bounded(resume.get("detail", ""), 400))
            print_answer(resume.get("output", ""))
            if args.expect:
                record(f"the turn's answer contains {args.expect!r}",
                       args.expect in (resume.get("output") or ""),
                       bounded(resume.get("output", ""), 160))

        _check_invocation(target, target_provider, workspace, home)

        source_root_after = tree_digest(source_root)
        record("the source fixture tree is unchanged", source_root_after == source_root_before,
               f"{len(source_root_before)} file(s) digested before and after")
        record("the planted unrelated session is unchanged", sha256(unrelated) == planted_before)
        moved = [str(path) for path, digest in existing_sessions.items()
                 if not path.exists() or sha256(path) != digest]
        record("every session the home already held is unchanged", not moved, "; ".join(moved[:3]))
        if target_provider == TARGET_PROVIDER:
            record("the conversion wrote no id the home already held",
                   not home_holds_id(home, session_id, exclude=installed),
                   f"{session_id} is new among the session id(s) the home's own header lines record")

        _report(args, scratch, document)
        failures = [name for name, state, _ in RESULTS if state == "FAIL"]
        missing_target = f"the target harness ({target_binary}) is installed"
        if failures == [missing_target]:
            # Everything this harness can check without the target harness's own loader passed, and the
            # one check that needs it says why it could not run. That is an INCOMPLETE run, not a failed
            # one: it is the same distinction scripts/upstream-parity.py draws for a tree it cannot
            # enumerate, and a reader of the verdict must not take it for either a pass or a defect.
            print(f"RESULT: INCOMPLETE — {len(RESULTS) - 1} check(s) ran, none failed; "
                  f"{target_binary} is not on PATH, so the native half of {args.direction} could not run")
            return 2
        if failures:
            print(f"RESULT: FAIL — {len(failures)} check(s) failed: {', '.join(failures)}")
            return 1
        print(f"RESULT: PASS — {len(RESULTS)} check(s), none failed")
        return 0
    finally:
        # The fabricated session belongs to this harness and no one else: it is removed even from a home
        # the caller named with `--target-home`, so the home is left as it was found apart from the
        # converted session this run installed, and a second run does not meet this harness's own
        # leftover.
        unrelated.unlink(missing_ok=True)


def _json_strings(value):
    """Every string one decoded JSON value holds, in order.

    The selected arm's marker checks read these rather than a serialized copy: `json.dumps` escapes a
    quote, a backslash or a line break, so a marker holding one would never match -- and an exclusion
    check written that way would pass without looking at the text the harness reported."""
    if isinstance(value, str):
        yield value
    elif isinstance(value, dict):
        for item in value.values():
            yield from _json_strings(item)
    elif isinstance(value, list):
        for item in value:
            yield from _json_strings(item)


def _check_pi_loader(pi: str, home: Path, workspace: Path, session_id: str, installed: Path,
                     selection: bool = False, markers: tuple[str, ...] = (),
                     excluded: tuple[str, ...] = ()) -> None:
    """Ask Pi's own loader about the installed session and about an unknown id, and compare its answers
    with the installed file's own bytes.

    The loader home holds the check's copy of the session and **no configuration of the caller's**: a
    caller-named ``--target-home`` may hold a ``models.json`` with literal API keys or authorization
    headers, and copying that document into another directory would copy credentials the conversion
    contract never copies. Measured on 1.5.2: with the sessions tree named through
    ``PI_SESSION_DIR_ENV``, `get_state`/`get_messages` answer from a home holding the session alone --
    an RPC run is started with ``--offline --no-tools`` -- so no provider configuration is needed for
    the question this check asks."""
    before = sha256(installed)
    loader_home = Path(tempfile.mkdtemp(prefix="ccc-pi-loader-home-"))
    try:
        relative = installed.relative_to(home)
        copy = loader_home / relative
        copy.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(installed, copy)
        try:
            stdout, stderr = ask_pi_loader(pi, loader_home, workspace, session_id)
        except subprocess.TimeoutExpired:
            record("the harness's own loader answers about the installed session", False,
                   "the loader did not answer inside its deadline")
            return
    finally:
        shutil.rmtree(loader_home, ignore_errors=True)
    state = rpc_answer(stdout, "get_state")
    messages = rpc_answer(stdout, "get_messages")
    if state is None or not state.get("success"):
        record("the harness's own loader answers about the installed session", False,
               bounded(stderr or stdout, 300))
        return
    data = state.get("data") or {}
    record("the harness's own loader answers about the installed session",
           data.get("sessionId") == session_id,
           f"sessionId {data.get('sessionId')!r}, messageCount {data.get('messageCount')}")
    if selection:
        # The selected arm's expectations are the harness's own answer, not a re-derivation of the file:
        # `get_messages` holds the messages the loader built from the session, so a marker found there is
        # the loader's view of the history rather than this script's reading of the bytes. The search runs
        # over the answer's own strings, never over a serialized copy of them: a marker holding a quote or
        # a line break is escaped there, and an exclusion check against that spelling would pass without
        # ever looking at the text the harness reported.
        data = (messages or {}).get("data") or {}
        strings = list(_json_strings(data))
        count = len(data.get("messages") or [])
        record("the loader's own view holds the selected history (get_messages answered)",
               count > 0, f"{count} message(s) in the harness's own list")
        for marker in markers:
            record(f"the loader's own view holds the selected history: {marker!r}",
                   any(marker in text for text in strings),
                   f"{sum(1 for text in strings if marker in text)} of {len(strings)} string(s)")
        for marker in excluded:
            record(f"the loader's own view omits the excluded history: {marker!r}",
                   not any(marker in text for text in strings),
                   f"{sum(1 for text in strings if marker in text)} of {len(strings)} string(s)")
    else:
        roles = [(message or {}).get("role", "")
                 for message in ((messages or {}).get("data") or {}).get("messages", [])]
        record("the loader's own message list is the file's model-visible history",
               roles == model_visible_roles(installed),
               f"loader {roles} vs file {model_visible_roles(installed)}")

    unknown = "01a1c335-dead-beef-0000-000000000000"
    control_home = Path(tempfile.mkdtemp(prefix="ccc-pi-loader-control-"))
    try:
        control_out, control_err = ask_pi_loader(pi, control_home, workspace, unknown)
    finally:
        shutil.rmtree(control_home, ignore_errors=True)
    record("the unknown-id control arm reports no such session",
           "No session found matching" in (control_err or "") and rpc_answer(control_out, "get_state") is None,
           bounded(control_err or control_out, 200))
    # Measured: an RPC run appends its own records to the session it opens, so this comparison is what
    # makes the check's own copy the mechanism rather than a preference.
    record("the load check ran against a copy and left the installed file alone",
           sha256(installed) == before)


def _check_selection(args: argparse.Namespace, document: dict) -> None:
    """Check the report of a selected conversion: the selection's own classes, one disposition row per
    source record in the read's order, and the plan check the offline structural read-back performed
    against the installed file.

    The checks read the report rather than the artifact's bytes: what the conversion says it carried is
    compared with the selection it says it performed, and the native half (the loader's own answer) is
    asserted separately in ``_check_pi_loader`` so neither verdict can stand for the other.
    """
    conversion = document.get("conversion") or {}
    selection = conversion.get("selection")
    if not selection:
        record("the conversion reports the selection it performed", False,
               "the JSON document holds no selection block")
        return
    record("the conversion reports the selection it performed",
           selection.get("spec") == args.selection,
           f"state={conversion.get('state')}, spec={selection.get('spec')!r}")
    included = selection.get("included") or {}
    excluded = selection.get("excluded") or {}
    record("the selection names the records it carried and the ones it left behind",
           included.get("count", 0) > 0,
           f"included={included.get('count')}, excluded={excluded.get('count')}, "
           f"necessities={(selection.get('necessities_added') or {}).get('count')}")

    rows = conversion.get("record_dispositions") or []
    space = (selection.get("ordinal_space") or {}).get("records", 0)
    record("the disposition table accounts for every record the read surfaced",
           len(rows) == space and space > 0, f"{len(rows)} row(s) for the report's {space} record(s)")
    in_order = all(row.get("position") == index for index, row in enumerate(rows))
    record("the disposition rows name the read's own order", in_order,
           "positions " + ",".join(str(row.get("position")) for row in rows[:8]) if rows else "no rows")
    emitted = [row for row in rows if row.get("planned") == "emit"]
    omitted = [row for row in rows if row.get("planned") == "omit"]
    record("every planned-emit record was emitted with at least one target item",
           all(row.get("disposition") == "emitted" and row.get("items", 0) > 0 for row in emitted)
           and bool(emitted),
           f"{len(emitted)} planned-emit row(s)")
    record("every planned-omit record produced no target item",
           all(row.get("disposition") == "omitted" and row.get("items", 0) == 0 for row in omitted),
           f"{len(omitted)} planned-omit row(s)")

    structure = (document.get("verification") or {}).get("structure") or {}
    plan = structure.get("selection")
    ok = (plan is not None and plan.get("records") == len(rows)
          and plan.get("emitted") == plan.get("planned_emit")
          and plan.get("omitted") == plan.get("planned_omit")
          and not plan.get("mismatched"))
    record("the offline read-back verified the selected artifact against its plan",
           ok, f"state={structure.get('state')}, plan={bounded(json.dumps(plan), 200)}")


def reported_invocation(command: str, workspace, home, home_env: str, arguments: list[str],
                        session_dir_env: str | None = None) -> bool:
    """Whether `command` is the invocation as a POSIX shell reads it: the `cd`, the environment
    assignments, then `arguments`.

    The target's loader finds a session through the working directory it is started in (Pi resolves a
    session id through the project directory of the process's own working directory), and it takes its
    agent directory from the environment alone -- it has no flag for either -- so a pasted line that names
    neither resumes nothing, or resumes the caller's own session, rather than the one this run installed.
    Pi also reads the sessions tree from ``session_dir_env`` ahead of the agent directory's own default,
    so this wrapper names that tree explicitly (``pi_session_tree``, the project directory the installer
    filed the session under); a leftover setting of the caller's would otherwise send the line looking in
    another tree. The body it wraps is the sibling harnesses' shared
    `native_check_common.reported_invocation`, which compares the full word vector and reads the spelling
    too (``spelled_as_invocation``).
    """
    session_dir = pi_session_tree(home, workspace) if session_dir_env else ""
    return _shared_reported_invocation(command, workspace, home, home_env, arguments,
                                       session_dir_env, session_dir)


def _check_invocation(target: dict, target_provider: str, workspace, home) -> None:
    """Check the printed resume commands by reading them the way a POSIX shell reads them: word by word,
    against the working directory and the data directory this run used and the argument vector the report
    itself printed, with nothing a shell would split or act on left bare (the spelling
    `spelled_as_invocation` reads, the same rule the sibling harness applies)."""
    spec = TARGET_INVOCATION[target_provider]
    for field, arguments_field in (("resume_command", "resume_arguments"),
                                   ("exec_resume_command", "exec_resume_arguments")):
        command = target.get(field, "")
        arguments = target.get(arguments_field) or []
        ok = (bool(command) and bool(arguments)
              and reported_invocation(command, workspace, home, spec["home_env"], arguments,
                                      spec.get("session_dir_env")))
        record(f"the printed {field} reads as a POSIX shell line naming the session", ok,
               bounded(command, 200))


def _report(args: argparse.Namespace, scratch: Path, document: dict) -> None:
    """The body is the sibling harnesses' shared `native_check_common.report`; Pi's own payload carries
    no extra key."""
    report(args, scratch, document)


if __name__ == "__main__":
    sys.exit(main())
