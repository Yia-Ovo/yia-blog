#!/usr/bin/env python3
"""Repository structure, file-size ratchet, and Git hygiene guardrail for yia-blog.

Enforces three engineering invariants without blocking ongoing legacy cleanup:
1. Source file line-count budget: any newly added/normal production source file must stay
   within DEFAULT_MAX_LINES (500). Existing oversized files are explicitly frozen in
   structure_baseline.json so legacy debt can only shrink, never silently grow.
2. Zero empty directories inside tracked source trees (catches stale folders like Vue leftovers).
3. Git tracked-file hygiene: forbids committing local secrets, runtime caches, or backup dirs.
"""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
from pathlib import Path

DEFAULT_MAX_LINES = 500
SOURCE_ROOTS = (
    "blog-server",
    "blog-web/src",
    "tools",
    "deploy",
    "quote-service",
)
EMPTY_DIR_CHECK_ROOTS = (
    "blog-server",
    "blog-web/src",
    "tools",
)
SOURCE_EXTS = {
    ".go",
    ".ts",
    ".tsx",
    ".css",
    ".py",
    ".mjs",
    ".ps1",
}
SKIP_DIRS = {
    ".git",
    ".agents",
    ".claude",
    ".codex",
    ".gocache",
    ".local-backups",
    ".private",
    ".pytest_cache",
    ".review-commit-prep",
    ".venv",
    ".vscode",
    ".wrangler",
    "__pycache__",
    "cdn-build",
    "cdn-dist",
    "data",
    "dist",
    "logs",
    "migrations",
    "node_modules",
    "runtime",
    "uploads",
}

FORBIDDEN_TRACKED_PREFIXES = (
    ".private/",
    ".local-backups/",
    ".review-commit-prep/",
    ".wrangler/",
    "blog-server/logs/",
    "blog-server/uploads/",
    "blog-web/node_modules/",
    "blog-web/dist/",
    "quote-service/.venv/",
)


def is_test_file(name: str) -> bool:
    lower = name.lower()
    if lower.endswith("_test.go"):
        return True
    if lower.startswith("test_") or lower.startswith("test-"):
        return True
    if ".test." in lower or ".spec." in lower:
        return True
    return False


def count_lines(path: Path) -> int:
    with path.open("rb") as fh:
        data = fh.read()
    if not data:
        return 0
    return data.count(b"\n") + (0 if data.endswith(b"\n") else 1)


def collect_source_line_counts(repo_root: Path) -> dict[str, int]:
    counts: dict[str, int] = {}
    for rel_root in SOURCE_ROOTS:
        start = repo_root / rel_root
        if not start.is_dir():
            continue
        for dirpath, dirnames, filenames in os.walk(start):
            dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
            for fname in sorted(filenames):
                if is_test_file(fname):
                    continue
                p = Path(dirpath) / fname
                if p.suffix.lower() not in SOURCE_EXTS:
                    continue
                rel = p.relative_to(repo_root).as_posix()
                counts[rel] = count_lines(p)
    return counts


def find_empty_dirs(repo_root: Path) -> list[str]:
    empty: list[str] = []
    for rel_root in EMPTY_DIR_CHECK_ROOTS:
        start = repo_root / rel_root
        if not start.is_dir():
            continue
        for dirpath, dirnames, filenames in os.walk(start):
            # Ignore skipped subtrees entirely.
            dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
            p = Path(dirpath)
            if p == start:
                continue
            if not dirnames and not filenames:
                # Re-check raw directory entries so we don't flag folders containing only skipped runtime dirs.
                if not any(p.iterdir()):
                    empty.append(p.relative_to(repo_root).as_posix())
    return sorted(empty)


def check_naming_conventions(counts: dict[str, int]) -> list[str]:
    """Enforce unified directory/file naming across backend DDD layers and frontend folders."""
    errors: list[str] = []
    rules: list[tuple[str, str, set[str], str]] = [
        ("blog-server/api/router/", "_router.go", {"router.go", "pprof.go"}, "router files must end with _router.go"),
        ("blog-server/domain/do/", "_do.go", set(), "domain/do files must end with _do.go"),
        ("blog-server/domain/service/", "_domain_service.go", set(), "domain/service files must end with _domain_service.go"),
        ("blog-server/infra/model/", "_model.go", set(), "infra/model files must end with _model.go"),
        ("blog-server/common/utils/convert/", "_convert.go", set(), "convert files must end with _convert.go"),
    ]
    for rel in sorted(counts):
        base = rel.rsplit("/", 1)[-1]
        for prefix, suffix, allowed, hint in rules:
            if rel.startswith(prefix) and "/" not in rel[len(prefix):] and base.endswith(".go"):
                if base not in allowed and not base.endswith(suffix):
                    errors.append(f"naming convention violation: {rel} ({hint})")
        if rel.startswith("blog-web/src/views/") and "/" not in rel[len("blog-web/src/views/"):]:
            if base.endswith(".tsx") and not base.endswith("View.tsx"):
                errors.append(
                    f"naming convention violation: {rel} (views/ only hosts *View.tsx pages; move subcomponents to src/components/)"
                )
        if rel.startswith("blog-web/src/hooks/") and "/" not in rel[len("blog-web/src/hooks/"):]:
            if base.endswith((".ts", ".tsx")) and not base.startswith("use"):
                errors.append(
                    f"naming convention violation: {rel} (hooks/ files must start with 'use')"
                )
    return errors


def check_forbidden_paths(paths: list[str], label: str = "tracked in git") -> list[str]:
    errors: list[str] = []
    seen: set[str] = set()
    for raw in paths:
        rel = raw.strip().replace("\\", "/")
        if not rel or rel in seen:
            continue
        seen.add(rel)
        for pref in FORBIDDEN_TRACKED_PREFIXES:
            if rel.startswith(pref):
                errors.append(f"forbidden path {label}: {rel}")
        base = rel.rsplit("/", 1)[-1]
        if base == ".env" or (base.startswith(".env.") and base != ".env.example"):
            errors.append(f"secret env file {label}: {rel}")
        if (
            rel.startswith("blog-server/config/config.")
            and rel.endswith(".yaml")
            and rel != "blog-server/config/config.example.yaml"
        ):
            errors.append(f"local config file {label}: {rel}")
        if "/__pycache__/" in f"/{rel}/" or rel.endswith(".pyc"):
            errors.append(f"python bytecode {label}: {rel}")
        if rel.endswith(".exe"):
            errors.append(f"compiled Windows binary {label}: {rel}")
    return sorted(errors)


def check_git_hygiene(repo_root: Path, include_staged: bool = False) -> list[str]:
    if not (repo_root / ".git").exists():
        return []
    proc = subprocess.run(
        ["git", "ls-files"],
        cwd=repo_root,
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        return [f"git ls-files failed (rc={proc.returncode}): {proc.stderr.strip()}"]
    errors = check_forbidden_paths(proc.stdout.splitlines(), label="tracked in git")
    if include_staged:
        staged = subprocess.run(
            ["git", "diff", "--cached", "--name-only", "--diff-filter=ACMR"],
            cwd=repo_root,
            capture_output=True,
            text=True,
            check=False,
        )
        if staged.returncode != 0:
            errors.append(f"git diff --cached failed (rc={staged.returncode}): {staged.stderr.strip()}")
        else:
            errors.extend(check_forbidden_paths(staged.stdout.splitlines(), label="staged for commit"))
    return sorted(set(errors))


def evaluate_structure(
    repo_root: Path,
    baseline_path: Path,
    check_git: bool = True,
    include_staged: bool = False,
) -> tuple[list[str], dict[str, int]]:
    counts = collect_source_line_counts(repo_root)
    errors: list[str] = []

    if not baseline_path.is_file():
        return [f"missing structure baseline file: {baseline_path}"], counts

    baseline = json.loads(baseline_path.read_text(encoding="utf-8"))
    max_lines = int(baseline.get("default_max_lines", DEFAULT_MAX_LINES))
    allowlist: dict[str, int] = {
        str(k): int(v) for k, v in baseline.get("oversized_allowlist", {}).items()
    }

    for rel, lines in sorted(counts.items()):
        if rel in allowlist:
            ceiling = allowlist[rel]
            if lines > ceiling:
                errors.append(
                    f"{rel}: grew to {lines} lines (frozen baseline max is {ceiling}); "
                    "split the file instead of growing legacy monoliths"
                )
            elif lines <= max_lines:
                errors.append(
                    f"{rel}: shrunk to {lines} lines (<= {max_lines})! "
                    "Remove it from tools/repo-guard/structure_baseline.json to lock in the win"
                )
        elif lines > max_lines:
            errors.append(
                f"{rel}: {lines} lines exceeds limit {max_lines}; "
                "split into cohesive files instead of adding a new monolith"
            )

    for rel in sorted(allowlist):
        if rel not in counts:
            errors.append(
                f"{rel}: listed in structure_baseline.json but file no longer exists; "
                "remove stale baseline entry"
            )

    for empty_dir in find_empty_dirs(repo_root):
        errors.append(f"empty source directory found: {empty_dir}")

    errors.extend(check_naming_conventions(counts))

    if check_git:
        errors.extend(check_git_hygiene(repo_root, include_staged=include_staged))

    return errors, counts


def build_baseline_payload(repo_root: Path, default_max_lines: int = DEFAULT_MAX_LINES) -> dict:
    counts = collect_source_line_counts(repo_root)
    oversized = {
        rel: lines for rel, lines in sorted(counts.items()) if lines > default_max_lines
    }
    return {
        "default_max_lines": default_max_lines,
        "oversized_allowlist": oversized,
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Check yia-blog repository structure guardrails.")
    parser.add_argument(
        "--repo-root",
        type=Path,
        default=Path(__file__).resolve().parents[2],
        help="Repository root directory.",
    )
    parser.add_argument(
        "--baseline",
        type=Path,
        default=Path(__file__).resolve().with_name("structure_baseline.json"),
        help="Path to structure_baseline.json.",
    )
    parser.add_argument(
        "--write-baseline",
        action="store_true",
        help="Regenerate structure_baseline.json from current repository state.",
    )
    parser.add_argument(
        "--skip-git",
        action="store_true",
        help="Skip git ls-files hygiene check.",
    )
    parser.add_argument(
        "--staged",
        action="store_true",
        help="Also validate git staged files (for pre-commit hooks).",
    )
    args = parser.parse_args(argv)

    repo_root = args.repo_root.resolve()
    baseline_path = args.baseline.resolve()

    if args.write_baseline:
        payload = build_baseline_payload(repo_root)
        baseline_path.write_text(
            json.dumps(payload, indent=2, sort_keys=False) + "\n",
            encoding="utf-8",
        )
        print(
            f"Wrote baseline to {baseline_path} "
            f"({len(payload['oversized_allowlist'])} oversized files frozen, default max {payload['default_max_lines']} lines)."
        )
        return 0

    errors, counts = evaluate_structure(
        repo_root,
        baseline_path,
        check_git=not args.skip_git,
        include_staged=args.staged,
    )
    if errors:
        print(f"STRUCTURE GUARDRAIL FAILED ({len(errors)} issue(s)):", file=sys.stderr)
        for item in errors:
            print(f"  - {item}", file=sys.stderr)
        return 1

    baseline = json.loads(baseline_path.read_text(encoding="utf-8"))
    print(
        f"STRUCTURE GUARDRAIL OK: scanned {len(counts)} source files "
        f"(default max {baseline['default_max_lines']} lines, "
        f"{len(baseline['oversized_allowlist'])} frozen legacy files tracked)."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
