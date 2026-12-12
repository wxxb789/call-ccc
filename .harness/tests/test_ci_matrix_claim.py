#!/usr/bin/env python3
"""The CI matrix, SHA-pinned actions, and the platform claim in `docs/harness.md` are one statement."""

from __future__ import annotations

import re
import unittest

import yaml

from workflow_reader import (
    GATE_COMMAND,
    GATE_RUN,
    HARNESS,
    JOB,
    JOB_NAME,
    NO_MACOS_RUNNER,
    OS,
    RETIRED_RUNNER,
    ROOT,
    RULES,
    RUNNERS,
    RUNS_ON,
    STEP,
    STEPS,
    STRATEGY,
    TRIGGERS,
    WORKFLOW,
    UnreadableWorkflow,
    Workflow,
    _HISTORY_MARKER,
    _RUNNER_LABEL,
    _YAML_TAG,
    ci_section,
    platform_rules_paragraph,
    read_workflow,
    workflow_files,
    workflow_text,
)

#: The only `cancel-in-progress:` value that cancels a superseded pull-request run without also
#: cancelling a push to `main`: §CI states both halves as one sentence.
SAFE_CANCEL = "${{ github.event_name == 'pull_request' }}"


def safety_findings(workflow: Workflow) -> list[str]:
    """§CI's dispatch, concurrency and timeout sentences as findings the shipped gate must not hold.

    The reader keeps these shapes optional for every workflow file; this is the policy half, so a gate
    workflow that dropped one of the knobs fails a named case instead of passing a vacuous read.
    """
    findings: list[str] = []
    if "workflow_dispatch" not in workflow.triggers:
        findings.append("`workflow_dispatch:` is missing: §CI states a manual dispatch runs the gate")
    if workflow.concurrency is None:
        findings.append("top-level `concurrency:` is missing: a superseded PR run is not cancelled")
    elif workflow.concurrency.cancel_in_progress != SAFE_CANCEL:
        findings.append(
            "`concurrency.cancel-in-progress:` is not the PR-only expression "
            f"({workflow.concurrency.cancel_in_progress!r}): a literal `true` cancels a push to `main` too")
    if workflow.timeout_minutes is None:
        findings.append("`timeout-minutes:` is missing: the job inherits GitHub's 360-minute default")
    elif workflow.timeout_minutes <= 0:
        findings.append(f"`timeout-minutes:` is not positive ({workflow.timeout_minutes})")
    return findings


class CiMatrixAndThePlatformClaim(unittest.TestCase):
    """§CI's claim and the matrix are read from the shipped files, so one cannot move alone."""

    def setUp(self) -> None:
        self.harness = HARNESS.read_text(encoding="utf-8")
        self.section = ci_section(self.harness)
        self.texts = {path: path.read_text(encoding="utf-8") for path in workflow_files()}
        self.workflows = {path: read_workflow(path, text) for path, text in self.texts.items()}
        self.assertIn(
            WORKFLOW, self.workflows,
            f"the gate workflow {WORKFLOW.relative_to(ROOT)} is not among the workflow files this pin "
            f"read (found: {sorted(str(path.relative_to(ROOT)) for path in self.workflows)})")

    def test_the_matrix_is_exactly_the_platforms_the_claim_names(self) -> None:
        """Every leg runs the whole gate; a leg added or dropped here is a changed platform claim."""
        self.assertEqual(
            list(self.workflows[WORKFLOW].legs), list(RUNNERS),
            "the matrix's legs are the platforms docs/harness.md §CI claims: the `os:` list with every "
            "`include:`/`exclude:` entry is read in GitHub's own order (`(os − exclude) ∪ include`: "
            "`exclude` removes, then `include` adds back), so the two files move in the same increment "
            "(owner decision 2026-11-18 removed the macOS leg), or this check and the "
            "docs/plans/harness-ci-matrix.md decision change together")
        for path, workflow in sorted(self.workflows.items()):
            if path == WORKFLOW:
                continue
            self.assertEqual(
                sorted(set(workflow.legs) - set(RUNNERS)), [],
                f"{path.relative_to(ROOT)} runs a matrix leg outside the runners the claim names "
                f"({RUNNERS!r}): every workflow file is read, not only the gate's")

    def test_the_gate_job_runs_the_gate_file_itself(self) -> None:
        """§CI claims CI runs the gate file: a step of the gate job must be that command, whole."""
        runs = self.workflows[WORKFLOW].runs
        self.assertIn(
            GATE_COMMAND, runs,
            f"the gate job has no step whose whole `run:` value is {GATE_COMMAND!r} (steps' run values: "
            f"{list(runs)!r}): §CI claims CI runs that file, and a commented-out command, a spelling the "
            f"Windows runner cannot run, a block scalar or a longer line that merely contains the text "
            f"is not a step that runs it")

    def test_the_gate_declares_the_safety_knobs_this_section_states(self) -> None:
        """§CI's manual trigger, cancellation scope and bound are read from the shipped workflow.

        The reader accepts a workflow without these shapes; this case makes their absence in the gate
        workflow a failure, so §CI cannot describe a workflow that dropped one.
        """
        workflow = self.workflows[WORKFLOW]
        self.assertIn(
            "workflow_dispatch", workflow.triggers,
            "docs/harness.md §CI states a manual dispatch; the gate workflow must declare the bare trigger")
        self.assertIsNotNone(
            workflow.concurrency,
            "docs/harness.md §CI states PR-scoped cancellation; the gate workflow declares no concurrency")
        self.assertEqual(
            workflow.concurrency.cancel_in_progress, SAFE_CANCEL,
            "§CI's cancellation sentence needs the PR-only expression; a literal `true` cancels a push to "
            "`main` too, and a literal `false` never cancels a superseded pull-request run")
        self.assertIsNotNone(
            workflow.timeout_minutes,
            "docs/harness.md §CI bounds the job; the gate job declares no timeout")
        self.assertGreater(workflow.timeout_minutes, 0, "a job timeout must be positive")
        self.assertEqual(safety_findings(workflow), [], "the shipped gate workflow must hold every §CI safety claim")

    def test_the_safety_claims_refuse_a_workflow_that_breaks_them(self) -> None:
        """Each §CI safety sentence has a case that removes or inverts it, so none passes vacuously."""
        concurrency = ("concurrency:\n"
                       "  group: gate-${{ github.event.pull_request.number || github.ref }}\n"
                       "  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n")
        timeout = "    timeout-minutes: 25\n"
        safe = (workflow_text(triggers=TRIGGERS + "  workflow_dispatch:\n")
                .replace(RULES, RULES + concurrency)
                .replace(RUNS_ON, RUNS_ON + timeout))
        self.assertEqual(safety_findings(read_workflow(WORKFLOW, safe)), [], "the safe shape must read clean")
        cases = {
            "a missing `workflow_dispatch:`": (safe.replace("  workflow_dispatch:\n", ""),
                                               "`workflow_dispatch:` is missing"),
            "a missing `concurrency:`": (safe.replace(concurrency, ""),
                                         "top-level `concurrency:` is missing"),
            "a literal `cancel-in-progress: true`": (
                safe.replace("cancel-in-progress: ${{ github.event_name == 'pull_request' }}",
                             "cancel-in-progress: true"),
                "is not the PR-only expression"),
            "a missing `timeout-minutes:`": (safe.replace(timeout, ""), "`timeout-minutes:` is missing"),
        }
        for shape, (text, reason) in cases.items():
            with self.subTest(shape=shape):
                findings = safety_findings(read_workflow(WORKFLOW, text))
                self.assertTrue(
                    any(reason in finding for finding in findings),
                    f"{shape}: findings were {list(findings)!r}, none naming {reason!r}")

    def test_the_claim_names_exactly_the_matrix_s_runners(self) -> None:
        """§CI names the runners the matrix holds — no runner it does not run, none left out."""
        named = set(_RUNNER_LABEL.findall(self.section))
        self.assertEqual(
            named, set(RUNNERS),
            "docs/harness.md §CI must name exactly the runners the workflow's matrix holds; a section "
            "naming a runner the matrix lacks (or omitting one it has) is a claim CI does not verify")

    def test_the_section_states_the_platform_the_matrix_does_not_cover(self) -> None:
        """A two-legged matrix leaves macOS unverified, and §CI must say so where a reader looks."""
        self.assertIn(
            NO_MACOS_RUNNER, self.section,
            "docs/harness.md §CI must state the gap while the matrix has no macOS leg: a green run "
            f"covers the runners above only, and the section has to say so ({NO_MACOS_RUNNER!r})")

    def test_the_platform_rules_state_the_gap_and_the_runners_too(self) -> None:
        """The platform rules' paragraph is the claim's other live copy, and it moves with the matrix.

        A runner outside the matrix may stay in that paragraph only in a sentence carrying a history
        marker — the leg's own red at a past head, the repair it forced: a present-tense mention is a
        claim about CI the matrix does not support, and presence alone must not pass.
        """
        paragraph = platform_rules_paragraph(self.harness)
        named = set(_RUNNER_LABEL.findall(paragraph))
        self.assertTrue(
            named - set(RUNNERS) <= {RETIRED_RUNNER},
            "docs/harness.md §Platform boundary's paragraph names a runner the matrix does not hold "
            f"(only the retired `{RETIRED_RUNNER}`, kept by a history sentence, may remain): a matrix "
            f"change cannot leave the platform rules stating a state CI no longer has")
        self.assertTrue(
            set(RUNNERS) <= named,
            "docs/harness.md §Platform boundary's paragraph must name every runner the matrix holds "
            "(the same list §CI names), so the claim's two live copies state one thing")
        for sentence in re.split(r"(?<=[.;])\s+", paragraph):
            foreign = set(_RUNNER_LABEL.findall(sentence)) - set(RUNNERS)
            if not foreign:
                continue
            self.assertTrue(
                _HISTORY_MARKER.search(sentence),
                f"docs/harness.md §Platform boundary names {sorted(foreign)} in a sentence with no "
                f"history marker ({sentence!r}): only a mention recording what a past run did (its red "
                f"at a past head, `while the leg ran`) may stay; a present-tense mention is a claim CI "
                f"does not verify")

    def test_the_trigger_key_is_read_by_its_text_not_its_yaml_type(self) -> None:
        """``on:`` is a YAML 1.1 boolean tag and a trigger here: the reader holds the key's own text.

        PyYAML resolves the bare key ``on:`` to ``tag:yaml.org,2002:bool``; a reader that wanted a
        string key would silently lose the trigger block. This case pins the composition the reader
        relies on, so a resolver change is a failure here rather than a matrix read as triggerless.
        """
        on_key = next(key for key, _ in yaml.compose(workflow_text()).value if key.value == "on")
        self.assertEqual(on_key.tag, _YAML_TAG + "bool")
        self.assertEqual(list(read_workflow(WORKFLOW, workflow_text()).legs), list(RUNNERS))

    def test_the_reader_reads_the_shapes_it_accepts(self) -> None:
        """The accepted shapes are exercised here, not only the refused ones: a case that only drives
        refusals would pass with its accepting branch disabled."""
        flow_job = ("  gate: {name: \"gate (${{ matrix.os }})\", runs-on: \"${{ matrix.os }}\", "
                    "strategy: {fail-fast: false, matrix: {os: [ubuntu-latest, windows-latest]}}, "
                    "steps: [{name: Gate, run: uv run --with pyyaml==6.0.3 python .harness/gate.py}]}\n")
        included = "        include:\n          - os: macos-latest\n"
        excluded = "        exclude:\n          - os: ubuntu-latest\n"
        both = "        os: [ubuntu-latest, macos-latest, windows-latest]\n"
        macos_out, macos_in = "        exclude:\n          - os: macos-latest\n", "        include:\n          - os: macos-latest\n"
        accepted = {
            "`include:`/`exclude:` before `os:`": (workflow_text(matrix=included + excluded + OS), ("windows-latest", "macos-latest")),
            "the same blocks after `os:`": (workflow_text(matrix=OS + included + excluded), ("windows-latest", "macos-latest")),
            "a label both excluded and included (the include is processed after the exclude)":
                (workflow_text(matrix=both + macos_out + macos_in), ("ubuntu-latest", "windows-latest", "macos-latest")),
            "the same overlap with `include:` before `exclude:` (key order does not matter)":
                (workflow_text(matrix=macos_in + macos_out + both), ("ubuntu-latest", "windows-latest", "macos-latest")),
            "the `include:`/`exclude:` entries as flow lists":
                (workflow_text(matrix=OS + "        include: [{os: macos-latest}]\n        exclude: [{os: ubuntu-latest}]\n"),
                 ("windows-latest", "macos-latest")),
            "an `os:` written as a block list": (workflow_text(matrix="        os:\n          - ubuntu-latest\n          - windows-latest\n"), RUNNERS),
            "a quoted label list": (workflow_text(matrix="        os: ['ubuntu-latest', \"windows-latest\"]\n"), RUNNERS),
            "a `push:` `branches:` list holding `main` beside another branch":
                (workflow_text(triggers="  pull_request:\n  push:\n    branches: [release/x, main]\n"), RUNNERS),
            "a `push:` `branches:` list quoting `main`": (workflow_text(triggers="  pull_request:\n  push:\n    branches: ['main']\n"), RUNNERS),
            "a `push:` trigger written as a flow mapping": (workflow_text(triggers="  pull_request:\n  push: {branches: [main]}\n"), RUNNERS),
            "a `push:` `branches:` list written as a block list": (workflow_text(triggers="  pull_request:\n  push:\n    branches:\n      - main\n"), RUNNERS),
            "a bare `workflow_dispatch:` beside the other triggers":
                (workflow_text(triggers=TRIGGERS + "  workflow_dispatch:\n"), RUNNERS),
            "a `permissions:` flow mapping": (workflow_text().replace(RULES, "permissions: {contents: read}\n"), RUNNERS),
            "a top-level `concurrency:` block":
                (workflow_text().replace(RULES, RULES + "concurrency:\n  group: gate-${{ github.event.pull_request.number || github.ref }}\n  cancel-in-progress: ${{ github.event_name == 'pull_request' }}\n"),
                 RUNNERS),
            "a `concurrency:` block without `cancel-in-progress:`":
                (workflow_text().replace(RULES, RULES + "concurrency:\n  group: gate\n"), RUNNERS),
            "a job `timeout-minutes:`": (workflow_text().replace(RUNS_ON, RUNS_ON + "    timeout-minutes: 25\n"), RUNNERS),
            "the `strategy:` block as a flow mapping":
                (workflow_text().replace(STRATEGY + OS, "    strategy: {fail-fast: false, matrix: {os: [ubuntu-latest, windows-latest]}}\n"), RUNNERS),
            "the `steps:` list as a flow list":
                (workflow_text().replace(STEPS + STEP, "    steps: [{name: Gate, run: uv run --with pyyaml==6.0.3 python .harness/gate.py}]\n"), RUNNERS),
            "the whole job as a flow mapping": (workflow_text().replace(JOB, flow_job), RUNNERS),
            "a quoted key and a space before a key's colon": (workflow_text().replace(RUNS_ON, "    'runs-on' : ${{ matrix.os }}\n"), RUNNERS),
            "inline comments after the values the pin reads":
                (workflow_text().replace(RUNS_ON, RUNS_ON.rstrip("\n") + "  # the matrix's\n").replace(OS, OS.rstrip("\n") + "  # the claim's legs\n"), RUNNERS),
            "an anchored value and the alias that names it":
                (workflow_text().replace(JOB_NAME, "    name: &job-name gate (${{ matrix.os }})\n").replace(STEP, "      - name: *job-name\n" + GATE_RUN), RUNNERS),
            "the gate command as a fully quoted scalar": (workflow_text(steps="      - name: Gate\n        run: \"uv run --with pyyaml==6.0.3 python .harness/gate.py\"\n"), RUNNERS),
            "the `runs-on:` reference as a fully quoted scalar": (workflow_text().replace(RUNS_ON, "    runs-on: \"${{ matrix.os }}\"\n"), RUNNERS),
            "a fully quoted workflow `name:`": (workflow_text().replace("name: gate\n", "name: \"gate\"\n"), RUNNERS),
            "a fully quoted `permissions:` scope": (workflow_text().replace("  contents: read\n", "  contents: \"read\"\n"), RUNNERS),
            "a `uses:` step with its `with:` block, beside the gate step":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          go-version-file: \"go.mod\"\n" + STEP), RUNNERS),
            "a `uses:` step whose `with:` is a flow mapping":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with: {go-version-file: go.mod}\n" + STEP), RUNNERS),
        }
        for shape, (text, legs) in accepted.items():
            with self.subTest(shape=shape):
                workflow = read_workflow(WORKFLOW, text)
                self.assertEqual(list(workflow.legs), list(legs),
                                 f"{shape}: legs read as {list(workflow.legs)!r}, want {list(legs)!r}")
                self.assertEqual(list(workflow.runs), [GATE_COMMAND],
                                 f"{shape}: the step's whole `run:` value must be read as the command")

    def test_the_reader_refuses_a_shape_it_cannot_certify(self) -> None:
        """A shape the pin cannot read is refused, never read past: the reader's own contract.

        One entry per refusing branch of the walk, so a mutation that disables a branch leaves a named
        case red here: a repeated key, an unread key, a collection or block scalar where one scalar
        stands, a tag outside YAML's standard set, a merge key, a null scalar and a stream no
        single-document reader can hold.
        """
        shapes = {
            "a second job (and with it a second `strategy.matrix`)": (workflow_text() + "  other:\n    runs-on: ${{ matrix.os }}\n", "a second job (`other:`)"),
            "a top-level key this pin does not read": (workflow_text() + "env:\n  FOO: bar\n", "a top-level key this pin does not read (`env:`)"),
            "a workflow whose root is a list": ("- name: stray\n- on: push\n", "the workflow this pin cannot read (a list)"),
            "a top-level key repeated": (workflow_text() + "on: push\n", "a second `on:` inside the workflow"),
            "a key repeated inside the job": (workflow_text().replace(RUNS_ON, RUNS_ON + RUNS_ON), "a second `runs-on:` inside the job `gate`"),
            "a workflow without `jobs:`": ("name: gate\non:\n" + TRIGGERS, "a workflow without `jobs:`"),
            "an empty workflow file": ("", "an empty workflow file"),
            "a file holding no YAML document": ("# only a comment\n", "an empty workflow file"),
            "a second YAML document": (workflow_text() + "---\nname: other\n", "a second YAML document"),
            "a workflow the YAML parser refuses": ("- name: stray\n" + workflow_text(), "a workflow this pin cannot parse as YAML"),
            "a line that is not part of a node": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main]\n      extra-branch\n"), "a workflow this pin cannot parse as YAML"),
            "an `on:` with no trigger": (workflow_text(triggers=""), "an `on:` with no trigger"),
            "an `on:` written as a list": (workflow_text().replace("on:\n" + TRIGGERS, "on: [pull_request, push]\n"), "the `on:` block this pin cannot read (a list)"),
            "an `on:` without `push:`": (workflow_text(triggers="  pull_request:\n"), "an `on:` without `push:`"),
            "a trigger this pin does not read": (workflow_text(triggers=TRIGGERS + "  schedule:\n    - cron: '0 0 * * *'\n"), "a trigger this pin does not read (`schedule:`)"),
            "a `workflow_dispatch:` with inputs":
                (workflow_text(triggers=TRIGGERS + "  workflow_dispatch:\n    inputs:\n      ref:\n        type: string\n"),
                 "a `workflow_dispatch:` with a value or a block"),
            "a `pull_request:` with a block (a filter narrows 'every pull request')":
                (workflow_text(triggers="  pull_request:\n    paths-ignore: ['docs/**']\n  push:\n    branches: [main]\n"),
                 "a `pull_request:` with a value or a block"),
            "a `push:` with no `branches:`": (workflow_text(triggers="  pull_request:\n  push:\n"), "a `push:` with no `branches:`"),
            "a `push:` whose `branches:` list does not hold `main`": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [dev]\n"), "does not hold `main`"),
            "a `push:` `branches:` list taking `main` back with a `!` pattern": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main, '!main']\n"), "a `!`-prefixed branch pattern ('!main')"),
            "a `push:` `branches:` list holding a glob pattern": (workflow_text(triggers="  pull_request:\n  push:\n    branches: ['releases/**', main]\n"), "a branch pattern with a glob character ('releases/**')"),
            "a `push:` `branches:` value that is one scalar, not a list": (workflow_text(triggers="  pull_request:\n  push:\n    branches: main\n"), "a `push:` `branches:` list this pin cannot read ('main')"),
            "a `push:` key this pin does not read": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main]\n    tags: ['v*']\n"), "a `push:` key this pin does not read"),
            "a `permissions:` with no scopes": (workflow_text().replace(RULES, "permissions:\n"), "a `permissions:` with no scopes"),
            "a `permissions:` written as one scalar": (workflow_text().replace(RULES, "permissions: read-all\n"), "the `permissions:` block this pin cannot read ('read-all')"),
            "a top-level `concurrency:` written as one scalar": (workflow_text().replace(RULES, RULES + "concurrency: gate\n"),
                                                                  "the `concurrency:` block this pin cannot read ('gate')"),
            "an empty `concurrency:` block": (workflow_text().replace(RULES, RULES + "concurrency:\n"),
                                              "a `concurrency:` with no keys"),
            "a `concurrency:` block with no `group:`": (workflow_text().replace(RULES, RULES + "concurrency:\n  cancel-in-progress: true\n"),
                                                         "a `concurrency:` block without `group:`"),
            "a `concurrency:` key this pin does not read": (workflow_text().replace(RULES, RULES + "concurrency:\n  group: gate\n  cancel: true\n"),
                                                            "a `concurrency:` key this pin does not read (`cancel:`)"),
            "a null where `concurrency.group:` is read": (workflow_text().replace(RULES, RULES + "concurrency:\n  group:\n"),
                                                           "`concurrency.group:` with no value"),
            "a `cancel-in-progress:` written as a list": (workflow_text().replace(RULES, RULES + "concurrency:\n  group: gate\n  cancel-in-progress: [true]\n"),
                                                          "`concurrency.cancel-in-progress:` this pin cannot read (a list)"),
            "a job key this pin does not read": (workflow_text().replace(RUNS_ON, RUNS_ON + "    env:\n      FOO: bar\n"), "a job key this pin does not read (`env:`)"),
            "a `timeout-minutes:` written as a quoted scalar": (workflow_text().replace(RUNS_ON, RUNS_ON + "    timeout-minutes: \"25\"\n"),
                                                                "a `timeout-minutes:` this pin cannot read ('25')"),
            "a `timeout-minutes:` of zero": (workflow_text().replace(RUNS_ON, RUNS_ON + "    timeout-minutes: 0\n"),
                                             "a `timeout-minutes:` this pin cannot read ('0')"),
            "a `timeout-minutes:` written as a list": (workflow_text().replace(RUNS_ON, RUNS_ON + "    timeout-minutes: [25]\n"),
                                                       "a `timeout-minutes:` this pin cannot read (a list)"),
            "a null `timeout-minutes:`": (workflow_text().replace(RUNS_ON, RUNS_ON + "    timeout-minutes:\n"),
                                          "a `timeout-minutes:` with no value"),
            "a job-level `if:`": (workflow_text().replace(RUNS_ON, RUNS_ON + "    if: github.event_name == 'push'\n"), "a job-level `if:`"),
            "a job-level `continue-on-error:`": (workflow_text().replace(RUNS_ON, RUNS_ON + "    continue-on-error: true\n"), "a job-level `continue-on-error:`"),
            "a `uses:` job": (workflow_text().replace(RUNS_ON, "    uses: ./.github/workflows/gate.yml\n"), "a `uses:` job"),
            "a job without `runs-on:`": (workflow_text().replace(RUNS_ON, ""), "a job without `runs-on:`"),
            "a job without `strategy:`": (workflow_text().replace(STRATEGY + OS, ""), "a job without `strategy:`"),
            "a job without `steps:`": (workflow_text().replace(STEPS + STEP, ""), "a job without `steps:`"),
            "a job defined as one scalar": (workflow_text().replace(JOB, "  gate: gate\n"), "the job `gate` this pin cannot read ('gate')"),
            "a `runs-on:` that is not exactly the matrix reference": (workflow_text().replace(RUNS_ON, "    runs-on: macos-latest\n"), "a `runs-on:` that is not exactly"),
            "a `runs-on:` written as a list": (workflow_text().replace(RUNS_ON, "    runs-on: [self-hosted, linux]\n"), "a `runs-on:` that is not exactly"),
            "a `runs-on:` written as a block scalar (its text would be the reference)": (workflow_text().replace(RUNS_ON, "    runs-on: >-\n      ${{ matrix.os }}\n"), "a `runs-on:` written as a block scalar"),
            "a `runs-on:` whose plain scalar continues on an indented line": (workflow_text().replace(RUNS_ON, RUNS_ON + "      extra-label\n"), "a `runs-on:` that is not exactly"),
            "a `strategy:` written as one scalar": (workflow_text().replace(STRATEGY + OS, "    strategy: 3\n"), "`strategy:` this pin cannot read ('3')"),
            "a `strategy:` key this pin does not read": (workflow_text().replace("      fail-fast: false\n", "      fail-fast: false\n      max-parallel: 2\n"), "a `strategy:` key this pin does not read (`max-parallel:`)"),
            "a `strategy:` with no `matrix:`": (workflow_text().replace("      matrix:\n" + OS, ""), "a `strategy:` with no `matrix:`"),
            "a `matrix:` written as one scalar": (workflow_text().replace("      matrix:\n" + OS, "      matrix: 3\n"), "the `matrix:` block this pin cannot read ('3')"),
            "a `matrix:` written as a list": (workflow_text().replace(OS, "        - os: ubuntu-latest\n"), "the `matrix:` block this pin cannot read (a list)"),
            "a matrix with no `os:`": (workflow_text(matrix="        include:\n          - os: ubuntu-latest\n"), "a `matrix:` with no `os:`"),
            "a key inside the matrix this pin does not read": (workflow_text(matrix="        os: [ubuntu-latest]\n        python: ['3.12']\n"), "a key inside the matrix this pin does not read (`python:`)"),
            "a second `os:` inside the matrix": (workflow_text(matrix="        os: [ubuntu-latest]\n        os: [windows-latest]\n"), "a second `os:` inside the `matrix:` block"),
            "an `os:` outside the matrix": (workflow_text().replace(RUNS_ON, RUNS_ON + "    os: [macos-latest]\n"), "an `os:` outside the matrix"),
            "an `os:` written as one scalar": (workflow_text(matrix="        os: ubuntu-latest\n"), "an `os:` this pin cannot read ('ubuntu-latest')"),
            "an `os:` list holding no label": (workflow_text(matrix="        os: []\n"), "an `os:` list that holds no label"),
            "a quoted scalar holding a comma read as one label": (workflow_text(matrix="        os: ['ubuntu-latest, windows-latest']\n"), "this pin cannot read ('ubuntu-latest, windows-latest')"),
            "an `os:` label whose quotes are literal characters of a plain scalar": (workflow_text(matrix="        os: [ubuntu-latest, windows-'latest']\n"),
                                                                                     "this pin cannot read (\"windows-'latest'\")"),
            "an `os:` list naming a runner twice": (workflow_text(matrix="        os: [ubuntu-latest, ubuntu-latest, windows-latest]\n"), "an `os:` list naming a runner twice ('ubuntu-latest')"),
            "an `include:` entry naming a runner that is already a leg": (workflow_text(matrix=OS + "        include:\n          - os: windows-latest\n"), "an `include:` naming a runner that is already a leg ('windows-latest')"),
            "an `include:` entry whose label only an earlier entry added":
                (workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - os: macos-latest\n          - os: macos-latest\n"),
                 "an `include:` naming a runner that is already a leg ('macos-latest')"),
            "an `include:` written as one scalar": (workflow_text(matrix=OS + "        include: macos-latest\n"), "an `include:` this pin cannot read ('macos-latest')"),
            "an `include:` block with no entries": (workflow_text(matrix=OS + "        include:\n"), "an `include:` block with no entries"),
            "an `include:` entry that is not `- os:`": (workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - python: '3.12'\n"), "an `include:` entry this pin cannot read (`python:`)"),
            "an `include:` entry with a nested value":
                (workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - os: macos-latest\n            python: '3.12'\n"),
                 "an `include:` entry with a nested value"),
            "a matrix whose effective legs are empty": (workflow_text(matrix="        os: [ubuntu-latest]\n        exclude:\n          - os: ubuntu-latest\n"),
                                                         "a matrix whose effective legs are empty"),
            "a `steps:` block written as a mapping": (workflow_text(steps="      name: Gate\n"), "the `steps:` block this pin cannot read (a mapping)"),
            "a `steps:` entry written as one scalar": (workflow_text(steps="      - Gate\n"), "a step this pin cannot read ('Gate')"),
            "a `steps:` block with no steps": (workflow_text().replace(STEPS + STEP, STEPS), "a `steps:` block with no steps"),
            "a step key this pin does not read": (workflow_text(steps=STEP + "        shell: bash\n"), "a step key this pin does not read (`shell:`)"),
            "a step-level `if:`": (workflow_text(steps="      - if: runner.os != 'Windows'\n" + GATE_RUN), "a step-level `if:`"),
            "a step-level `continue-on-error:`": (workflow_text(steps="      - continue-on-error: true\n" + GATE_RUN), "a step-level `continue-on-error:`"),
            "a block scalar `run:`": (workflow_text(steps="      - name: Gate\n        run: >-\n          python .harness/gate.py\n"), "a step's `run:` written as a block scalar"),
            "a `run:` carrying a tag YAML did not resolve": (workflow_text(steps="      - name: Gate\n        run: !gate python .harness/gate.py\n"), "a step's `run:` carrying the tag `!gate`"),
            "a step with both `uses:` and `run:`": (workflow_text(steps="      - uses: actions/checkout@v4\n" + GATE_RUN), "both a `uses:` step and a `run:` step"),
            "a step with neither `uses:` nor `run:`": (workflow_text(steps="      - name: Gate\n"), "neither a `uses:` nor a `run:` step"),
            "a step whose `uses:` names a workflow file": (workflow_text(steps="      - uses: ./.github/workflows/gate.yml\n"),
                                                           "a step whose `uses:` names a workflow file"),
            "a `with:` written as one scalar": (workflow_text(steps="      - uses: actions/setup-go@v5\n        with: go.mod\n"), "a step's `with:` block this pin cannot read ('go.mod')"),
            "a `with:` with no inputs": (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n"), "a `with:` with no inputs"),
            "a `with:` input with a block value":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          go-version-file:\n            file: go.mod\n"),
                 "a `with:` input (`go-version-file`) this pin cannot read (a mapping)"),
            "a merge key the pin refuses by name": (workflow_text().replace("  gate:\n", "  gate: &job\n").replace(GATE_RUN, "        <<: *job\n" + GATE_RUN), "a merge key (`<<`) inside a step"),
            "a `%TAG` directive that would rename a tag": ("%TAG ! tag:yaml.org,2002:\n---\n" + workflow_text(), "a `%TAG` directive"),
            "a custom tag on the workflow mapping": ("!workflow\n" + workflow_text(), "the workflow carrying the tag `!workflow`"),
            "a custom tag on the `steps:` list":
                (workflow_text().replace(STEPS + STEP, "    steps: !steps [{name: Gate, run: python .harness/gate.py}]\n"),
                 "the `steps:` block carrying the tag `!steps`"),
            "an explicit `!!binary` tag on a step's `run:`": (workflow_text(steps="      - name: Gate\n        run: !!binary cHl0aG9u\n"),
                                                             "a step's `run:` carrying the tag `tag:yaml.org,2002:binary`"),
            "a null where a step's `run:` is read": (workflow_text(steps="      - name: Gate\n        run:\n"), "a step's `run:` with no value"),
            "a null where a step's `uses:` is read": (workflow_text(steps="      - uses:\n        run: python .harness/gate.py\n"),
                                                     "a step's `uses:` with no value"),
            "a null where the job's `name:` is read": (workflow_text().replace(JOB_NAME, "    name:\n"), "the job `gate`'s `name:` with no value"),
            "a null where `strategy.fail-fast:` is read": (workflow_text().replace("      fail-fast: false\n", "      fail-fast:\n"), "`strategy.fail-fast:` with no value"),
            "a null where a `permissions:` scope is read": (workflow_text().replace("  contents: read\n", "  contents:\n"), "a `permissions:` scope (`contents`) with no value"),
            "a null `with:` input": (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          go-version-file:\n" + STEP),
                                     "a `with:` input (`go-version-file`) with no value"),
            "a null item in a `push:` `branches:` list": (workflow_text(triggers="  pull_request:\n  push:\n    branches: [main, null]\n"),
                                                         "a `push:` branch pattern with no value"),
            "a merge key inside `permissions:`": (workflow_text().replace(RULES, "permissions:\n  <<: {contents: read}\n"),
                                                  "a merge key (`<<`) inside the `permissions:` block"),
            "a merge key inside a step's `with:`":
                (workflow_text(steps="      - uses: actions/setup-go@v5\n        with:\n          <<: {go-version-file: go.mod}\n" + STEP),
                 "a merge key (`<<`) inside a step's `with:` block"),
        }
        for shape, (text, reason) in shapes.items():
            with self.subTest(shape=shape):
                with self.assertRaises(UnreadableWorkflow) as refused:
                    read_workflow(WORKFLOW, text)
                self.assertIn(reason, str(refused.exception),
                              f"{shape}: refusal was {str(refused.exception)!r}")

    def test_a_refusal_names_the_line_the_shape_stands_on(self) -> None:
        """Every refusal carries the file line its node starts on, not the first line of the file."""
        text = workflow_text()
        duplicated = text.replace(RUNS_ON, RUNS_ON + RUNS_ON, 1)
        line = text.splitlines().index(RUNS_ON.rstrip("\n")) + 2
        with self.assertRaises(UnreadableWorkflow) as refused:
            read_workflow(WORKFLOW, duplicated)
        self.assertIn(f"{WORKFLOW}: line {line}: a second `runs-on:` inside the job `gate`", str(refused.exception))
        broken = workflow_text().replace(JOB_NAME, "    name: [gate\n", 1)
        with self.assertRaises(UnreadableWorkflow) as refused:
            read_workflow(WORKFLOW, broken)
        self.assertIn(f"{WORKFLOW}: line 11: a workflow this pin cannot parse as YAML", str(refused.exception))

    def test_a_refusal_names_the_offending_list_element(self) -> None:
        """An element's refusal names the element's line, not the header the list hangs under."""
        cases = (
            ("a glob branch pattern",
             workflow_text(triggers="  pull_request:\n  push:\n    branches:\n      - main\n      - 'releases/**'\n"),
             "      - 'releases/**'", "a branch pattern with a glob character ('releases/**')"),
            ("a duplicate `os:` label", workflow_text(matrix="        os:\n          - ubuntu-latest\n          - ubuntu-latest\n"),
             "          - ubuntu-latest", "an `os:` list naming a runner twice ('ubuntu-latest')"),
            ("a duplicate `include:` leg",
             workflow_text(matrix="        os: [ubuntu-latest]\n        include:\n          - os: macos-latest\n          - os: macos-latest\n"),
             "          - os: macos-latest", "an `include:` naming a runner that is already a leg ('macos-latest')"),
        )
        for shape, text, needle, reason in cases:
            with self.subTest(shape=shape):
                lines = [number for number, line in enumerate(text.splitlines(), start=1) if line == needle]
                with self.assertRaises(UnreadableWorkflow) as refused:
                    read_workflow(WORKFLOW, text)
                self.assertIn(f"{WORKFLOW}: line {lines[-1]}: {reason}", str(refused.exception))

    def test_every_action_in_workflows_is_sha_pinned(self) -> None:
        """Every third-party GitHub Action `uses:` reference must pin a full 40-hex commit SHA."""
        sha_ref = re.compile(r"^[^@]+@[0-9a-f]{40}$")
        for path, workflow in sorted(self.workflows.items()):
            for target in workflow.uses:
                if target.startswith("./"):
                    continue
                self.assertRegex(
                    target, sha_ref,
                    f"{path.relative_to(ROOT)}: action `{target}` must be pinned to a full 40-char commit SHA",
                )


if __name__ == "__main__":
    unittest.main()
