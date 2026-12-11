"""Shared fixtures and helpers for OMP native-check tests."""

from __future__ import annotations

import json
import os
import re
from pathlib import Path

from native_test_helpers import load_harness_module

SCRIPTS = Path(__file__).resolve().parents[1]

LOOPBACK_SECRET = "sk-loopback-value-that-must-not-be-written"
REMOTE_SECRET = "sk-remote-value-that-must-not-be-written"
USERINFO_SECRET = "sk-userinfo-value-that-must-not-be-written"
HEADER_VALUE = "Bearer a-header-value-that-must-not-be-written"

LOOPBACK = "loopback-proxy"
REMOTE = "remote-endpoint"

TITLE_SLOT_BYTES = 256
AMBIGUOUS_YAML_SCALARS = ("123", "-1", "1e3", "0x1f", "1_000", "null", "~", "true", "yes", "no", "on", ".inf", "2026-11-18")


def abs_host_path(path: str) -> str:
    """One spelled path resolved the way the rule resolves a working directory: ``os.path.abspath``.

    The rule resolves the working directory (and, inside ``omp_within``, each base) before it compares
    them, so a base or a case left as a POSIX literal pins the wrong answer on a platform whose rooted
    paths carry a volume (Windows): a base spelled ``/tmp`` there has no relative spelling to the
    resolved path at all, both shortened branches become unreachable, and the absolute branch of the
    literal spells a name that host's rule never produces (its own drive letter is part of the spelling).
    On this host ``os.path.abspath`` is the identity of the literals below, which keeps this table the
    same cases its Go twin pins (``internal/ccc/omp_target_test.go``, ``absHostPath``).
    """
    return os.path.abspath(path)


def outside_spelling(path: str) -> str:
    """The ``--…--`` branch's own spelling of an absolute path: its leading separators removed, every
    separator and drive colon spelled ``-``, wrapped in ``--`` on both sides. Which is Pi's spelling too:
    that branch is the one case where the two harnesses agree.

    Spelled here rather than through the shipped ``omp_separator_spelling``, so the expectation is the
    rule's own words rather than the code under test's.
    """
    return "--" + re.sub(r"[/\\:]", "-", path.lstrip("/\\")) + "--"



def load_native_check():
    return load_harness_module("shipped_omp_native_check", "omp-native-check.py")


NATIVE_CHECK = load_native_check()


def session_file(directory: Path, name: str, text: str) -> Path:
    # Bytes rather than text: a text-mode write translates "\n" into the platform's own line separator
    # (CRLF on Windows), and the cases below measure the file's own bytes -- the fixed-width title slot's
    # length included -- so a translated line feed would break the reading they are about.
    path = directory / name
    path.write_bytes(text.encode("utf-8"))
    return path


def entry(**fields) -> str:
    return json.dumps(fields) + "\n"


def title_slot_line(entry_text: str) -> str:
    """One title slot line padded to the harness's own width, line feed included."""
    padded = entry_text + " " * (TITLE_SLOT_BYTES - 1 - len(entry_text))
    assert len(padded) + 1 == TITLE_SLOT_BYTES
    return padded + "\n"

