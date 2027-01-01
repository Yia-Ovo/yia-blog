#!/usr/bin/env python3
"""Content-level secret & credential leak guardrail for yia-blog.

Zero external dependencies (Python stdlib only) for:
- local `.githooks/pre-commit` (`--staged`, inspects blobs from one verified index snapshot)
- local `tools/repo-guard/check_all.ps1`
- GitHub Actions CI (`repo-guard` job)

Deliberately focuses on high-confidence secret signatures + risky DSN/assignment literals
Strict signatures have no inline exemptions. Existing heuristic placeholder rules remain separate.
"""

from __future__ import annotations

import argparse
import codecs
import contextlib
import hashlib
import os
import re
import stat
import subprocess
import sys
import threading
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

# Bound input allocation; oversized candidates fail instead of silently disappearing.
MAX_BLOB_BYTES = 16 * 1024 * 1024


class ScanError(Exception):
    """A candidate cannot be verified or safely inspected."""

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
        for label, pattern in STRICT_PATTERNS:
            for match in pattern.finditer(line):
                findings.append(f"{display_path(rel)}:{line_no}:{match.start() + 1}: potential {label} detected")
        if skip_heuristics:
            continue
        for m in DSN_CREDENTIAL_PATTERN.finditer(line):
            if not looks_like_placeholder(m.group(1)):
                findings.append(f"{display_path(rel)}:{line_no}:{m.start() + 1}: hardcoded credential in connection URI")
        for m in ASSIGNMENT_SECRET_PATTERN.finditer(line):
            if not looks_like_placeholder(m.group(1)):
                findings.append(f"{display_path(rel)}:{line_no}:{m.start() + 1}: hardcoded secret literal assignment")
    return findings


def display_path(rel: str) -> str:
    # Escape control characters without quoting or changing ordinary Unicode names.
    return "".join(c if c.isprintable() else f"\\u{ord(c):04x}" for c in rel)


def git_output(repo_root: Path, *args: str) -> bytes:
    try:
        proc = subprocess.run(["git", "--no-optional-locks", "--no-replace-objects", *args], cwd=repo_root,
                              capture_output=True, check=False, timeout=15,
                              env=dict(os.environ, GIT_NO_LAZY_FETCH="1"))
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise ScanError("git operation unavailable") from exc
    if proc.returncode:
        raise ScanError("git operation failed")
    return proc.stdout


def head_identity(repo_root: Path) -> str:
    # --verify alone cannot distinguish an unborn branch from a damaged HEAD.
    try:
        proc = subprocess.run(["git", "--no-optional-locks", "--no-replace-objects", "rev-parse", "--verify", "--quiet", "HEAD"],
                              cwd=repo_root, capture_output=True, timeout=15)
        if proc.returncode == 0:
            oid = proc.stdout.decode("ascii").strip()
            if re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", oid):
                return oid
        ref = git_output(repo_root, "symbolic-ref", "-q", "HEAD").decode("utf-8").rstrip("\n")
        missing = subprocess.run(["git", "--no-optional-locks", "show-ref", "--verify", "--quiet", ref],
                                 cwd=repo_root, capture_output=True, timeout=15)
        if proc.returncode == 1 and missing.returncode == 1 and ref.startswith("refs/heads/"):
            return "unborn:" + ref
    except (OSError, UnicodeError, subprocess.TimeoutExpired) as exc:
        raise ScanError("cannot identify HEAD") from exc
    raise ScanError("cannot identify HEAD")


def index_digest(index_path: Path) -> str | None:
    try:
        if not stat.S_ISREG(index_path.lstat().st_mode):
            raise ScanError("unsupported index file type")
        fd = os.open(index_path, os.O_RDONLY | getattr(os, "O_NONBLOCK", 0) | getattr(os, "O_NOFOLLOW", 0))
        with os.fdopen(fd, "rb") as stream:
            if not stat.S_ISREG(os.fstat(fd).st_mode):
                raise ScanError("unsupported index file type")
            return hashlib.file_digest(stream, "sha256").hexdigest()
    except FileNotFoundError:
        return None
    except OSError as exc:
        raise ScanError("cannot read index identity") from exc


def index_snapshot(repo_root: Path) -> tuple[Path, str | None, str, bytes]:
    index_path = Path(os.fsdecode(git_output(repo_root, "rev-parse", "--git-path", "index")).removesuffix("\n"))
    if not index_path.is_absolute():
        index_path = repo_root / index_path
    digest, head = index_digest(index_path), head_identity(repo_root)
    listing = git_output(repo_root, "ls-files", "--stage", "-z")
    if digest is None and listing:
        raise ScanError("cannot identify nonempty index")
    if digest != index_digest(index_path) or head != head_identity(repo_root):
        raise ScanError("index or HEAD changed during snapshot")
    return index_path, digest, head, listing


def parse_entries(listing: bytes, tree: bool = False) -> dict[str, tuple[str, str]]:
    entries: dict[str, tuple[str, str]] = {}
    if listing and not listing.endswith(b"\0"):
        raise ScanError("incomplete Git path listing")
    for record in listing[:-1].split(b"\0") if listing else ():
        if not record:
            raise ScanError("empty Git candidate record")
        try:
            metadata, raw_path = record.split(b"\t", 1)
            mode, kind, third = metadata.decode("ascii").split(" ")
            oid = third if tree else kind
            if not tree and third != "0":
                raise ScanError("unmerged index entries")
            rel = raw_path.decode("utf-8")
            if (not rel or rel.startswith("/") or any(p in ("", ".", "..") for p in rel.split("/"))
                    or (os.name == "nt" and ("\\" in rel or ":" in rel or any(
                        p.endswith((".", " ")) or re.fullmatch(r"(?i)(?:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\..*)?", p)
                        for p in rel.split("/"))))
                    or rel in entries or mode not in ("100644", "100755", "120000", "160000")
                    or not re.fullmatch(r"[0-9a-f]{40}|[0-9a-f]{64}", oid)
                    or (tree and kind != ("commit" if mode == "160000" else "blob"))):
                raise ScanError("invalid Git candidate identity")
            entries[rel] = (mode, oid)
        except (ValueError, UnicodeError) as exc:
            raise ScanError("invalid Git candidate listing") from exc
    return entries


class BlobReader:
    """Read immutable object IDs through one cat-file process, with bounded allocation."""

    def __init__(self, repo_root: Path):
        self.proc = subprocess.Popen(["git", "--no-optional-locks", "--no-replace-objects", "cat-file", "--batch"],
                                     cwd=repo_root, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                     stderr=subprocess.DEVNULL, env=dict(os.environ, GIT_NO_LAZY_FETCH="1"))

    def read(self, oid: str) -> bytes:
        timer = threading.Timer(15, self.proc.kill)
        timer.daemon = True
        timer.start()
        try:
            self.proc.stdin.write(oid.encode("ascii") + b"\n")
            self.proc.stdin.flush()
            header = self.proc.stdout.readline(256).split()
            if len(header) != 3 or header[0] != oid.encode("ascii") or header[1] != b"blob":
                raise ScanError("cannot read candidate blob")
            size = int(header[2])
            if size < 0 or size > MAX_BLOB_BYTES:
                raise ScanError("candidate exceeds text input budget")
            raw = self.proc.stdout.read(size)
            if len(raw) != size or self.proc.stdout.read(1) != b"\n":
                raise ScanError("incomplete candidate blob")
            digest = hashlib.sha1() if len(oid) == 40 else hashlib.sha256()
            digest.update(f"blob {size}\0".encode("ascii"))
            digest.update(raw)
            if digest.hexdigest() != oid:
                raise ScanError("candidate blob identity mismatch")
            return raw
        except (OSError, ValueError) as exc:
            raise ScanError("cannot read candidate blob") from exc
        finally:
            timer.cancel()

    def close(self) -> None:
        self.proc.kill()
        self.proc.stdin.close()
        self.proc.stdout.close()
        self.proc.wait(timeout=5)


@contextlib.contextmanager
def worktree_stream(full: Path):
    # Pin each ancestor. POSIX opens relative to directory FDs; Windows denies
    # shared deletion and opens reparse points themselves, never their targets.
    with contextlib.ExitStack() as stack:
        current = Path(full.anchor)
        parts = (full.anchor, *full.parts[1:])
        parent_fd = None
        for i, part in enumerate(parts):
            directory = i != len(parts) - 1
            if os.name == "nt":
                import ctypes
                import msvcrt
                from ctypes import wintypes
                kernel = ctypes.WinDLL("kernel32", use_last_error=True)
                kernel.CreateFileW.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD,
                                              wintypes.LPVOID, wintypes.DWORD, wintypes.DWORD, wintypes.HANDLE]
                kernel.CreateFileW.restype = wintypes.HANDLE
                kernel.CloseHandle.argtypes = [wintypes.HANDLE]
                kernel.GetFileInformationByHandleEx.argtypes = [wintypes.HANDLE, ctypes.c_int, wintypes.LPVOID, wintypes.DWORD]
                if i:
                    current /= part
                handle = kernel.CreateFileW(str(current), 0x81 if directory else 0x80000000,
                                            3 if directory else 1, None, 3, 0x02200000, None)
                if handle == ctypes.c_void_p(-1).value:
                    raise ScanError("cannot safely read tracked file")
                attrs = (wintypes.DWORD * 2)()
                if not kernel.GetFileInformationByHandleEx(handle, 9, attrs, ctypes.sizeof(attrs)) or attrs[0] & 0x400:
                    kernel.CloseHandle(handle)
                    raise ScanError("linked or unverified worktree path")
                if directory:
                    stack.callback(kernel.CloseHandle, handle)
                    continue
                try:
                    fd = msvcrt.open_osfhandle(handle, os.O_RDONLY | os.O_BINARY)
                except OSError:
                    kernel.CloseHandle(handle)
                    raise
            else:
                flags = os.O_RDONLY | os.O_NOFOLLOW | (os.O_DIRECTORY if directory else os.O_NONBLOCK)
                fd = os.open(part, flags, dir_fd=parent_fd)
                if directory:
                    stack.callback(os.close, fd)
                    parent_fd = fd
                    continue
            stream = stack.enter_context(os.fdopen(fd, "rb"))
            if not stat.S_ISREG(os.fstat(stream.fileno()).st_mode):
                raise ScanError("unsupported worktree file type")
            yield stream


def file_identity(info: os.stat_result) -> tuple[int, ...]:
    return info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns, info.st_ctime_ns


def read_worktree_file(repo_root: Path, rel: str) -> bytes:
    full = Path(os.path.abspath(repo_root / rel))
    try:
        with worktree_stream(full) as stream:
            before = os.fstat(stream.fileno())
            raw = stream.read(MAX_BLOB_BYTES + 1)
            # Windows fstat/stat expose different ctime semantics; compare ctime
            # only between handles and use inode/size/mtime for the pinned path.
            path_fields = 4 if os.name == "nt" else 5
            if (file_identity(before) != file_identity(os.fstat(stream.fileno()))
                    or file_identity(before)[:path_fields] != file_identity(full.stat(follow_symlinks=False))[:path_fields]):
                raise ScanError("worktree file changed during read")
        if len(raw) > MAX_BLOB_BYTES:
            raise ScanError("candidate exceeds text input budget")
        return raw
    except OSError as exc:
        raise ScanError("cannot read tracked file") from exc


def decode_text_bytes(raw: bytes) -> str | None:
    for bom, encoding in ((codecs.BOM_UTF32_LE, "utf-32"), (codecs.BOM_UTF32_BE, "utf-32"),
                          (codecs.BOM_UTF16_LE, "utf-16"), (codecs.BOM_UTF16_BE, "utf-16")):
        if raw.startswith(bom):
            try:
                text = raw.decode(encoding)
                if "\x00" in text:
                    raise ScanError("NUL-containing text")
                return text
            except UnicodeError as exc:
                raise ScanError("invalid text encoding") from exc
    if b"\x00" in raw[:8192] and raw.startswith((b"\x89PNG\r\n\x1a\n", b"\xff\xd8\xff", b"GIF87a", b"GIF89a", b"PK\x03\x04", b"\x7fELF")):
        return None
    try:
        text = raw.decode("utf-8-sig")
    except UnicodeError as exc:
        raise ScanError("invalid text encoding") from exc
    if "\x00" in text:
        raise ScanError("unclassified NUL-containing content")
    return text


def scan_repository(repo_root: Path, staged_only: bool = False) -> tuple[list[str], int]:
    findings: list[str] = []
    scanned = 0
    reader = None
    try:
        index_path, digest, head, listing = index_snapshot(repo_root)
        entries = parse_entries(listing)
        try:
            baseline = {} if head.startswith("unborn:") else parse_entries(
                git_output(repo_root, "ls-tree", "-r", "-z", head), tree=True)
        except ScanError as exc:
            raise ScanError("cannot read HEAD tree") from exc
        if staged_only:
            entries = {rel: item for rel, item in entries.items() if baseline.get(rel) != item}
            reader = BlobReader(repo_root)
        for rel, (mode, oid) in entries.items():
            if mode == "160000" or should_skip_path(rel):
                continue
            try:
                raw = reader.read(oid) if staged_only else read_worktree_file(repo_root, rel)
                text = decode_text_bytes(raw)
                if text is not None:
                    scanned += 1
                    findings.extend(scan_text(rel, text))
            except ScanError as exc:
                findings.append(f"{display_path(rel)}: {exc}")
                break
        if (digest != index_digest(index_path) or head != head_identity(repo_root)
                or listing != git_output(repo_root, "ls-files", "--stage", "-z")):
            findings.append("index or HEAD changed during scan")
    except (ScanError, OSError) as exc:
        findings.append(str(exc) if isinstance(exc, ScanError) else "candidate reader unavailable")
    finally:
        if reader is not None:
            try:
                reader.close()
            except (OSError, subprocess.TimeoutExpired):
                findings.append("candidate reader cleanup failed")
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
            "  Remove the secret; construct synthetic test signatures at runtime.",
            file=sys.stderr,
        )
        return 1

    scope = "staged files" if args.staged else "tracked files"
    print(f"SECRET SCANNER OK: scanned {scanned} {scope}, 0 findings.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
