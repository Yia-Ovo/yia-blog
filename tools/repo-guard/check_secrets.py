#!/usr/bin/env python3
"""Content-level secret & credential leak guardrail for yia-blog.

Zero external dependencies (Python stdlib only, <0.2s) so it runs identically in:
- local `.githooks/pre-commit` (`--staged`, inspects exact staged index blobs via `git show :path`)
- local `tools/repo-guard/check_all.ps1`
- GitHub Actions CI (`repo-guard` job)

Deliberately focuses on high-confidence secret signatures + risky DSN/assignment literals
while filtering obvious placeholder/test markers so false positives stay at zero.
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
from pathlib import Path

SKIP_EXTS = {
    ".png",
    ".jpg",
    ".jpeg",
    ".webp",
    ".gif",
    ".ico",
    ".woff",
    ".woff2",
    ".ttf",
    ".eot",
    ".pdf",
    ".zip",
    ".gz",
    ".tar",
    ".exe",
    ".dll",
    ".so",
    ".dylib",
    ".bin",
    ".pyc",
}
SKIP_BASENAMES = {
    "package-lock.json",
    "go.sum",
}

ALLOW_MARKER = "secret-scan: allow"

# High-confidence provider & cryptographic signatures (blocked EVERYWHERE, including tests).
STRICT_PATTERNS: list[tuple[str, re.Pattern[str]]] = [
    (
        "private key block",
        re.compile(r"-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY-----"),
    ),
    (
        "Anthropic API key",
        re.compile(r"\bsk-ant-[A-Za-z0-9_-]{20,}\b"),
    ),
    (
        "OpenAI-style secret key",
        re.compile(r"\bsk-(?!ant-)(?:proj-|svcacct-)?[A-Za-z0-9_-]{24,}\b"),
    ),
    (
        "Google/Gemini API key",
        re.compile(r"\bAIza[0-9A-Za-z_-]{35}\b"),
    ),
    (
        "GitHub personal access token",
        re.compile(r"\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}\b|\bgithub_pat_[A-Za-z0-9_]{22,}\b"),
    ),
    (
        "AWS access key ID",
        re.compile(r"\b(?:AKIA|ASIA)[0-9A-Z]{16}\b"),
    ),
    (
        "Slack token",
        re.compile(r"\bxox[baprs]-[0-9A-Za-z-]{10,}\b"),
    ),
    (
        "signed JWT token",
        re.compile(r"\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{20,}\b"),
    ),
]

# Heuristic checks applied to non-test, non-example files to catch hardcoded real passwords/DSNs.
DSN_CREDENTIAL_PATTERN = re.compile(
    r"\b(?:mysql|postgres|postgresql|redis|rediss|mongodb|amqp)://[^/\s:@\"']+:([^/\s\"']{8,})@[^/\s@\"']+"
)
ASSIGNMENT_SECRET_PATTERN = re.compile(
    r"""(?i)\b(?:api[_-]?key|access[_-]?secret|client[_-]?secret|jwt[_-]?secret|custom[_-]?secret|admin[_-]?secret|db[_-]?password|mysql[_-]?password|redis[_-]?password)\b\s*[:=]\s*["']([^"'\s]{16,})["']"""
)

PLACEHOLDER_SUBSTRINGS = (
    "example",
    "placeholder",
    "changeme",
    "change-me",
    "change_me",
    "replace-me",
    "replace_me",
    "your-",
    "your_",
    "dummy",
    "fixture",
    "sample",
    "redacted",
    "test-",
    "test_",
    "fake",
    "mock",
    "localhost",
    "127.0.0.1",
    "${",
    "{{",
    "<",
)


def is_test_or_example_path(rel: str) -> bool:
    lower = rel.lower().replace("\\", "/")
    base = lower.rsplit("/", 1)[-1]
    if base.endswith("_test.go") or base.startswith("test_") or ".test." in base or ".spec." in base:
        return True
    if ".example." in base or base.endswith(".example") or base.endswith(".md"):
        return True
    if "/tests/" in f"/{lower}/" or "/testdata/" in f"/{lower}/":
        return True
    return False


def looks_like_placeholder(value: str) -> bool:
    low = value.lower()
    if any(tok in low for tok in PLACEHOLDER_SUBSTRINGS):
        return True
    # Repeated single character or pure sequential dummy digits/letters (e.g. "aaaaaaaaaaaaaaaa", "1234567890123456").
    if len(set(low)) <= 3:
        return True
    return False


def should_skip_path(rel: str) -> bool:
    rel_norm = rel.replace("\\", "/")
    base = rel_norm.rsplit("/", 1)[-1]
    if base in SKIP_BASENAMES:
        return True
    ext = os.path.splitext(base)[1].lower()
    if ext in SKIP_EXTS:
        return True
    return False


def scan_text(rel: str, text: str) -> list[str]:
    """Scan a single file's text content and return human-readable findings (never echoes raw secret)."""
    findings: list[str] = []
    skip_heuristics = is_test_or_example_path(rel)

    for line_no, line in enumerate(text.splitlines(), 1):
        if ALLOW_MARKER in line:
            continue
        for label, pattern in STRICT_PATTERNS:
            m = pattern.search(line)
            if m and not looks_like_placeholder(m.group(0)):
                findings.append(f"{rel}:{line_no}: potential {label} detected")
        if skip_heuristics:
            continue
        for m in DSN_CREDENTIAL_PATTERN.finditer(line):
            if not looks_like_placeholder(m.group(1)):
                findings.append(f"{rel}:{line_no}: hardcoded credential in connection URI")
        for m in ASSIGNMENT_SECRET_PATTERN.finditer(line):
            if not looks_like_placeholder(m.group(1)):
                findings.append(f"{rel}:{line_no}: hardcoded secret literal assignment")
    return findings


def read_staged_blob(repo_root: Path, rel: str) -> bytes | None:
    proc = subprocess.run(
        ["git", "show", f":{rel}"],
        cwd=repo_root,
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        return None
    return proc.stdout


def decode_text_bytes(raw: bytes) -> str | None:
    # Skip binary blobs containing NUL bytes.
    if b"\x00" in raw[:8192]:
        return None
    return raw.decode("utf-8", errors="replace")


def scan_repository(repo_root: Path, staged_only: bool = False) -> tuple[list[str], int]:
    if staged_only:
        proc = subprocess.run(
            ["git", "diff", "--cached", "--name-only", "-z", "--diff-filter=ACMR"],
            cwd=repo_root,
            capture_output=True,
            check=False,
        )
    else:
        proc = subprocess.run(
            ["git", "ls-files", "-z"],
            cwd=repo_root,
            capture_output=True,
            check=False,
        )
    if proc.returncode != 0:
        return [f"git file listing failed (rc={proc.returncode})"], 0

    findings: list[str] = []
    scanned = 0
    # -z 保留中文、空格与换行文件名，不会产生 Git 的 C 风格引号转义。
    for raw_rel in proc.stdout.split(b"\0"):
        rel = os.fsdecode(raw_rel)
        if not rel or should_skip_path(rel):
            continue
        if staged_only:
            raw = read_staged_blob(repo_root, rel)
            if raw is None:
                findings.append(f"{rel}: cannot read staged file")
                continue
        else:
            full = repo_root / rel
            try:
                raw = full.read_bytes()
            except OSError:
                findings.append(f"{rel}: cannot read tracked file")
                continue
        text = decode_text_bytes(raw)
        if text is None:
            continue
        scanned += 1
        findings.extend(scan_text(rel, text))
    return findings, scanned


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Scan repository or staged files for leaked secrets.")
    parser.add_argument(
        "--repo-root",
        type=Path,
        default=Path(__file__).resolve().parents[2],
        help="Repository root directory.",
    )
    parser.add_argument(
        "--staged",
        action="store_true",
        help="Scan only staged index blobs (for pre-commit hooks).",
    )
    args = parser.parse_args(argv)

    repo_root = args.repo_root.resolve()
    findings, scanned = scan_repository(repo_root, staged_only=args.staged)
    if findings:
        print(f"SECRET SCANNER FAILED ({len(findings)} finding(s)):", file=sys.stderr)
        for item in findings:
            print(f"  - {item}", file=sys.stderr)
        print(
            f"  Remove the secret or mark verified synthetic fixtures with '{ALLOW_MARKER}'.",
            file=sys.stderr,
        )
        return 1

    scope = "staged files" if args.staged else "tracked files"
    print(f"SECRET SCANNER OK: scanned {scanned} {scope}, 0 findings.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
