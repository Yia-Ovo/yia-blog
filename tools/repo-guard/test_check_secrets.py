#!/usr/bin/env python3
"""Synthetic regression tests for content rules and immutable Git snapshots."""
from __future__ import annotations

import codecs
import contextlib
import hashlib
import io
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_secrets  # noqa: E402


def synthetic_token() -> str:
    return "ghp_" + "".join(("AbCdEfGhIjKlMnOpQr", "StUvWxYz0123456789"))


def credential() -> str:
    return "".join(("9fK2mP7xQ4vL", "8nR1sT5wY3zB"))


def signature_cases() -> list[tuple[str, str]]:
    # Split source literals keep this test file free of complete signatures.
    body = "".join(("AbCdEfGhIjKlMnOpQr", "StUvWxYz0123456789"))
    cases = [("private key block", "-----BEGIN " + prefix + "PRIVATE KEY-----")
             for prefix in ("", "RSA ", "EC ", "DSA ", "OPENSSH ", "PGP ", "ENCRYPTED ")]
    cases.extend((
        ("Anthropic API key", "sk-" + "ant-" + "api03-" + body),
        ("OpenAI-style secret key", "sk-" + body),
        ("OpenAI-style secret key", "sk-" + "proj-" + body),
        ("OpenAI-style secret key", "sk-" + "svcacct-" + body),
        ("Google/Gemini API key", "AIza" + body[:35]),
        ("GitHub personal access token", "github_" + "pat_" + body),
        ("signed JWT token", ".".join(("eyJ" + body[:20], "eyJ" + body[:20], body))),
    ))
    cases.extend(("GitHub personal access token", prefix + "_" + body)
                 for prefix in ("ghp", "gho", "ghu", "ghs", "ghr"))
    cases.extend(("AWS access key ID", prefix + "0123456789ABCDEF") for prefix in ("AKIA", "ASIA"))
    cases.extend(("Slack token", "xox" + kind + "-" + body) for kind in "baprs")
    return cases


class Assertions(unittest.TestCase):
    def redacted(self, output: object, *values: str) -> None:
        for value in values:
            # assertNotIn would echo the synthetic signature if it failed.
            self.assertTrue(value not in str(output), "diagnostic disclosed synthetic content")

    def rejected(self, findings: list[str], reason: str | None = None) -> None:
        self.assertTrue(bool(findings), "candidate accepted without verification")
        if reason:
            self.assertTrue(any(reason in item for item in findings), "expected failure category missing")


class GitFixture:
    """Every Git mutation is confined to a disposable repo under runner TEMP."""
    def __init__(self, case: Assertions):
        self.case = case
        self.directory = tempfile.TemporaryDirectory(prefix="g123-synthetic-")
        self.root = Path(self.directory.name)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update({"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
                         "GIT_CONFIG_SYSTEM": os.devnull, "GIT_ATTR_NOSYSTEM": "1",
                         "GIT_TERMINAL_PROMPT": "0", "GIT_AUTHOR_NAME": "Synthetic Guard Test",
                         "GIT_AUTHOR_EMAIL": "synthetic@example.invalid",
                         "GIT_COMMITTER_NAME": "Synthetic Guard Test",
                         "GIT_COMMITTER_EMAIL": "synthetic@example.invalid"})
        self.git("init", "--quiet")

    def __enter__(self) -> GitFixture:
        return self

    def __exit__(self, *exc: object) -> None:
        self.directory.cleanup()

    def git(self, *args: str, data: bytes | None = None) -> bytes:
        result = subprocess.run(["git", "-c", "core.autocrlf=false", "-c", "core.quotePath=false", *args],
                                cwd=self.root, input=data, capture_output=True, env=self.env, timeout=20)
        if result.returncode:
            raise AssertionError("isolated synthetic Git operation failed")
        return result.stdout

    def write(self, rel: str, content: str | bytes) -> Path:
        path = self.root / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(content.encode("utf-8") if isinstance(content, str) else content)
        return path

    def stage(self, *paths: str) -> None:
        self.git("add", "--", *paths)

    def commit(self) -> None:
        self.git("-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "Synthetic baseline")

    def blob(self, raw: str | bytes) -> str:
        content = raw.encode("utf-8") if isinstance(raw, str) else raw
        return self.git("hash-object", "-w", "--stdin", data=content).decode("ascii").strip()

    def cache(self, rel: str, oid: str, mode: str = "100644") -> None:
        # NUL index-info represents tabs/newlines even on Windows.
        record = f"{mode} {oid} 0\t{rel}".encode("utf-8") + b"\0"
        self.git("-c", "core.protectNTFS=false", "update-index", "--add", "--info-only", "-z", "--index-info", data=record)
        self.case.assertTrue(record in self.git("ls-files", "--stage", "-z"), "synthetic candidate missing from index")

    def entry(self, rel: str, raw: str | bytes, mode: str = "100644") -> str:
        oid = self.blob(raw)
        self.cache(rel, oid, mode)
        return oid

    def identity(self) -> tuple[bytes | None, bytes]:
        index = self.root / ".git" / "index"
        return (index.read_bytes() if index.exists() else None, self.git("ls-files", "--stage", "-z"))

    def assert_identity(self, identity: tuple[bytes | None, bytes]) -> None:
        self.case.assertTrue(self.identity() == identity, "scanner modified the synthetic index")

    def scan(self, staged: bool = True) -> tuple[list[str], int]:
        before = self.identity()
        result = check_secrets.scan_repository(self.root, staged_only=staged)
        self.assert_identity(before)
        return result

    def directory_link(self, link: Path, target: Path) -> None:
        if os.name == "nt":
            # Native command with fixed disposable paths; no arbitrary command text.
            result = subprocess.run(["cmd", "/c", "mklink", "/J", str(link), str(target)],
                                    capture_output=True, timeout=20)
            self.case.assertEqual(result.returncode, 0, "cannot create synthetic junction")
        else:
            link.symlink_to(target, target_is_directory=True)


class SecretScannerTest(Assertions):
    def test_detects_provider_keys_private_keys_and_jwts_even_in_tests(self) -> None:
        cases = signature_cases()
        findings = check_secrets.scan_text("blog-server/app/service/some_test.go",
                                          "\n".join(value for _, value in cases))
        self.assertEqual(len(findings), len(cases))
        for number, (label, value) in enumerate(cases, 1):
            self.assertTrue(any(f":{number}:1:" in item and label in item for item in findings))
            self.redacted(findings, value)

    def test_every_strict_rule_rejects_low_diversity_and_placeholder_spelling(self) -> None:
        body = "example" + "A" * 36
        cases = ["sk-" + "ant-" + body, "sk-" + body, "AIza" + "A" * 35,
                 "ghp_" + "A" * 36, "github_" + "pat_" + body, "AKIA" + "A" * 16,
                 "xoxb-" + body, ".".join(("eyJ" + "A" * 12, "eyJ" + "A" * 12, "A" * 24)),
                 "-----BEGIN " + "PRIVATE KEY-----"]
        for number, value in enumerate(cases):
            with self.subTest(case=number):
                findings = check_secrets.scan_text("loader.go", value)
                self.assertEqual(len(findings), 1)
                self.redacted(findings, value)

    def test_strict_rules_apply_in_tests_docs_examples_and_normal_source(self) -> None:
        token = synthetic_token()
        for rel in ("src/loader.go", "src/loader_test.go", "tests/config.txt", "testdata/config.txt",
                    "src/test_config.py", "src/a.test.ts", "src/a.spec.ts", "docs/README.md",
                    "config/config.example.yaml", "config/settings.example"):
            with self.subTest(path=rel):
                findings = check_secrets.scan_text(rel, token)
                self.assertEqual(len(findings), 1)
                self.redacted(findings, token)

    def test_strict_rules_report_every_match_and_source_position(self) -> None:
        token = synthetic_token()
        findings = check_secrets.scan_text("file.txt", "prefix " + token + " / " + token + "\n  " + token)
        self.assertEqual(len(findings), 3)
        for line, column in ((1, 8), (1, 8 + len(token) + 3), (2, 3)):
            self.assertTrue(any(f"file.txt:{line}:{column}:" in item for item in findings))
        self.redacted(findings, token)

    def test_first_placeholder_strict_match_does_not_hide_later_match(self) -> None:
        first = "sk-" + "example-" + "A" * 30
        second = "sk-" + "".join(("Q7u9V2w4X6y8Z0aB", "cDeFgHiJkLmNoPqR"))
        findings = check_secrets.scan_text("loader.go", first + " " + second)
        self.assertEqual(len(findings), 2)
        self.redacted(findings, first, second)

    def test_detects_hardcoded_dsn_and_secret_assignment_in_prod_code(self) -> None:
        password = "".join(("Pr0dP@ss", "W0rd987"))
        sample = 'dsn := "mysql://root:' + password + '@10.0.0.5:3306/blog"\n'
        sample += 'jwt_secret = "' + credential() + '"'
        findings = check_secrets.scan_text("blog-server/config/loader.go", sample)
        self.assertEqual(len(findings), 2)
        self.assertTrue(any("connection URI" in item for item in findings))
        self.assertTrue(any("hardcoded secret literal" in item for item in findings))
        self.redacted(findings, password, credential())

    def test_first_heuristic_placeholder_does_not_hide_later_assignment_or_dsn(self) -> None:
        sample = ('jwt_secret="your-placeholder-secret"; jwt_secret="' + credential() + '"\n'
                  'a="mysql://user:change-me-password@localhost/db"; '
                  'b="postgres://user:' + credential() + '@db.invalid/db"')
        findings = check_secrets.scan_text("src/config.py", sample)
        self.assertEqual(len(findings), 2)
        self.redacted(findings, credential())

    def test_allows_placeholders_example_files_but_rejects_old_allow_marker(self) -> None:
        token = synthetic_token()
        sample = ('dsn="mysql://root:change-me-password@127.0.0.1:3306/blog"\n'
                  'jwt_secret="your-local-dev-secret-placeholder"')
        self.assertEqual(check_secrets.scan_text("loader.go", sample), [])
        self.assertEqual(check_secrets.scan_text("config/config.example.yaml",
                                               'jwt_secret="' + credential() + '"'), [])
        findings = check_secrets.scan_text("loader.go", sample + "\n" + token + " // secret-scan: allow")
        self.assertEqual(len(findings), 1)
        self.redacted(findings, token)

    def test_old_markers_and_appended_matches_never_suppress_findings(self) -> None:
        token = synthetic_token()
        for marker in ("secret-scan: allow", "secret-scan: ignore", "secret-scan: disable",
                       "nosec", "gitleaks:allow"):
            with self.subTest(marker=marker):
                findings = check_secrets.scan_text("test_config.py", "// " + marker + "\n" + token +
                                                  " // " + marker + " " + token)
                self.assertEqual(len(findings), 2)
                self.redacted(findings, token)
        self.assertEqual(len(check_secrets.scan_text("loader.go", 'jwt_secret="' + credential() +
                                                    '" # secret-scan: allow')), 1)

    def test_normal_negative_examples_remain_clean(self) -> None:
        short = ("sk-" + "Z" * 23, "sk-" + "ant-" + "Z" * 19, "AIza" + "Z" * 34,
                 "ghp_" + "Z" * 35, "AKIA" + "Z" * 15, "xoxb-" + "Z" * 9,
                 ".".join(("eyJabc", "eyJdef", "Z" * 10)))
        sample = "\n".join(short) + '\nconst timeout = 30\napi_key = os.getenv("YIA_AI_API_KEY")'
        self.assertEqual(check_secrets.scan_text("loader.go", sample), [])
        for value in ("example", "placeholder", "your_", "dummy", "fixture", "redacted", "A" * 24):
            self.assertEqual(check_secrets.scan_text("loader.go", 'jwt_secret="' + value * 4 + '"'), [])
        self.assertEqual(check_secrets.scan_text("docs/README.md", 'jwt_secret="' + credential() + '"'), [])

    def test_path_controls_are_escaped_without_losing_unicode(self) -> None:
        findings = check_secrets.scan_text("  配置\t换\n行.txt", synthetic_token())
        self.assertEqual(len(findings), 1)
        self.assertTrue(findings[0].startswith("  配置\\u0009换\\u000a行.txt:1:1:"))
        self.assertTrue("\n" not in findings[0] and "\t" not in findings[0])
        self.redacted(findings, synthetic_token())


class GitSnapshotTest(Assertions):
    def test_initial_commit_scans_every_staged_blob(self) -> None:
        with GitFixture(self) as repo:
            repo.write("initial.txt", synthetic_token())
            repo.stage("initial.txt")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_empty_unborn_repository_succeeds_for_both_scopes(self) -> None:
        with GitFixture(self) as repo:
            self.assertEqual(repo.scan(), ([], 0))
            self.assertEqual(repo.scan(False), ([], 0))

    def test_staged_scan_reads_exact_index_blob_with_raw_filename(self) -> None:
        with GitFixture(self) as repo:
            rel = "配置 文件.txt"
            repo.write(rel, synthetic_token())
            repo.stage(rel)
            repo.write(rel, "safe working copy")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.assertTrue(findings[0].startswith(rel + ":1:1:"))
            self.redacted(findings, synthetic_token())
            self.assertEqual(repo.scan(False), ([], 1))

    def test_unstaged_secret_cannot_replace_safe_staged_content(self) -> None:
        with GitFixture(self) as repo:
            repo.write("partial.txt", "safe index content")
            repo.stage("partial.txt")
            repo.write("partial.txt", synthetic_token())
            self.assertEqual(repo.scan(), ([], 1))
            findings, scanned = repo.scan(False)
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_nul_git_listing_preserves_unicode_and_leading_spaces(self) -> None:
        with GitFixture(self) as repo:
            rel = "  配置 密钥.txt"
            repo.write(rel, synthetic_token())
            repo.stage(rel)
            for staged in (False, True):
                findings, scanned = repo.scan(staged)
                self.assertEqual((len(findings), scanned), (1, 1))
                self.assertTrue(findings[0].startswith(rel + ":1:1:"))
                self.redacted(findings, synthetic_token())

    def test_index_only_unicode_tabs_newlines_and_spaces_are_preserved(self) -> None:
        with GitFixture(self) as repo:
            rel = "  配置\t换\n行.txt"
            repo.entry(rel, synthetic_token())
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.assertTrue(findings[0].startswith(check_secrets.display_path(rel) + ":1:1:"))
            self.redacted(findings, synthetic_token())

    def test_unchanged_head_blob_is_baseline_for_staged_scope(self) -> None:
        with GitFixture(self) as repo:
            repo.write("old.txt", synthetic_token())
            repo.stage("old.txt")
            repo.commit()
            self.assertEqual(repo.scan(), ([], 0))
            findings, scanned = repo.scan(False)
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_mode_change_is_staged_candidate_even_with_same_blob(self) -> None:
        with GitFixture(self) as repo:
            repo.write("run.sh", synthetic_token())
            repo.stage("run.sh")
            repo.commit()
            repo.git("update-index", "--chmod=+x", "--", "run.sh")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_rename_same_blob_is_scanned_under_new_name(self) -> None:
        with GitFixture(self) as repo:
            repo.write("before.txt", synthetic_token())
            repo.stage("before.txt")
            repo.commit()
            repo.git("mv", "--", "before.txt", "after.txt")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.assertTrue(findings[0].startswith("after.txt:"))
            self.redacted(findings, synthetic_token())

    def test_copy_same_blob_is_scanned_without_rescanning_baseline(self) -> None:
        with GitFixture(self) as repo:
            repo.write("original.txt", synthetic_token())
            repo.stage("original.txt")
            repo.commit()
            repo.write("copy.txt", (repo.root / "original.txt").read_bytes())
            repo.stage("copy.txt")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.assertTrue(findings[0].startswith("copy.txt:"))
            self.redacted(findings, synthetic_token())

    def test_deleted_index_entry_is_not_read(self) -> None:
        with GitFixture(self) as repo:
            repo.write("gone.txt", synthetic_token())
            repo.stage("gone.txt")
            repo.commit()
            repo.git("rm", "--", "gone.txt")
            self.assertEqual(repo.scan(), ([], 0))
            self.assertEqual(repo.scan(False), ([], 0))

    def test_staged_blob_is_read_after_worktree_file_is_removed(self) -> None:
        with GitFixture(self) as repo:
            repo.write("missing.txt", synthetic_token())
            repo.stage("missing.txt")
            (repo.root / "missing.txt").unlink()
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_missing_tracked_file_fails_instead_of_skipping(self) -> None:
        with GitFixture(self) as repo:
            repo.write("missing.txt", "safe")
            repo.stage("missing.txt")
            (repo.root / "missing.txt").unlink()
            findings, scanned = repo.scan(False)
            self.assertEqual(scanned, 0)
            self.rejected(findings, "read")

    def test_real_unmerged_index_fails_before_inspecting_any_blob(self) -> None:
        with GitFixture(self) as repo:
            oid = repo.blob(synthetic_token())
            records = b"".join(f"100644 {oid} {stage}\tconflict.txt".encode() + b"\0" for stage in (1, 2, 3))
            repo.git("update-index", "--add", "-z", "--index-info", data=records)
            for staged in (False, True):
                findings, scanned = repo.scan(staged)
                self.assertEqual(scanned, 0)
                self.rejected(findings, "unmerged")

    def test_symlink_mode_scans_link_blob_without_following_target(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("link.txt", synthetic_token(), "120000")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_gitlink_is_excluded_without_reading_commit_as_blob(self) -> None:
        with GitFixture(self) as repo:
            repo.write("baseline.txt", "safe")
            repo.stage("baseline.txt")
            repo.commit()
            repo.cache("submodule", repo.git("rev-parse", "HEAD").decode().strip(), "160000")
            self.assertEqual(repo.scan(), ([], 0))
            self.assertEqual(repo.scan(False), ([], 1))

    def test_final_and_ancestor_worktree_links_reject_without_decoding_target(self) -> None:
        for ancestor in (False, True):
            with self.subTest(ancestor=ancestor), GitFixture(self) as repo:
                target = repo.root / "target"
                target.mkdir()
                repo.write("target/value.txt", synthetic_token())
                link = repo.root / "linked"
                repo.directory_link(link, target)
                repo.entry("linked/value.txt" if ancestor else "linked", "safe index text")
                with patch.object(check_secrets, "decode_text_bytes", wraps=check_secrets.decode_text_bytes) as decode:
                    findings, scanned = repo.scan(False)
                self.assertEqual(scanned, 0)
                self.rejected(findings)
                decode.assert_not_called()

    def test_binary_magic_with_nul_and_excluded_paths_are_not_text_candidates(self) -> None:
        with GitFixture(self) as repo:
            token = synthetic_token().encode()
            magics = (b"\x89PNG\r\n\x1a\n", b"\xff\xd8\xff", b"GIF87a", b"GIF89a", b"PK\x03\x04", b"\x7fELF")
            paths = []
            for number, magic in enumerate(magics):
                rel = f"binary-{number}.dat"
                repo.write(rel, magic + b"\0" + token)
                paths.append(rel)
            for rel in ("image.png", "archive.zip", "package-lock.json", "go.sum"):
                repo.write(rel, token)
                paths.append(rel)
            repo.stage(*paths)
            self.assertEqual(repo.scan(), ([], 0))
            self.assertEqual(repo.scan(False), ([], 0))

    def test_printable_binary_prefix_without_nul_cannot_hide_signature(self) -> None:
        for prefix in (b"GIF87a ", b"GIF89a ", b"PK\x03\x04 ", b"\x7fELF "):
            text = check_secrets.decode_text_bytes(prefix + synthetic_token().encode())
            findings = check_secrets.scan_text("prefix.txt", text)
            self.assertEqual(len(findings), 1)
            self.redacted(findings, synthetic_token())

    def test_utf8_bom_utf16_and_utf32_are_scanned_in_both_scopes(self) -> None:
        with GitFixture(self) as repo:
            encodings = ((codecs.BOM_UTF8, "utf-8"), (codecs.BOM_UTF16_LE, "utf-16-le"),
                         (codecs.BOM_UTF16_BE, "utf-16-be"), (codecs.BOM_UTF32_LE, "utf-32-le"),
                         (codecs.BOM_UTF32_BE, "utf-32-be"))
            paths = []
            for number, (bom, encoding) in enumerate(encodings):
                rel = f"encoding-{number}.txt"
                repo.write(rel, bom + synthetic_token().encode(encoding))
                paths.append(rel)
            repo.stage(*paths)
            for staged in (False, True):
                findings, scanned = repo.scan(staged)
                self.assertEqual((len(findings), scanned), (len(encodings), len(encodings)))
                self.redacted(findings, synthetic_token())

    def test_invalid_encoding_and_unclassified_nul_fail_closed(self) -> None:
        raws = (b"\xff" + synthetic_token().encode(), codecs.BOM_UTF16_LE + b"x",
                codecs.BOM_UTF32_BE + b"xyz", synthetic_token().encode() + b"\0suffix",
                codecs.BOM_UTF16_LE + (synthetic_token() + "\0").encode("utf-16-le"),
                codecs.BOM_UTF32_BE + (synthetic_token() + "\0").encode("utf-32-be"))
        for number, raw in enumerate(raws):
            with self.subTest(case=number), GitFixture(self) as repo:
                repo.write("invalid.txt", raw)
                repo.stage("invalid.txt")
                for staged in (False, True):
                    findings, scanned = repo.scan(staged)
                    self.assertEqual(scanned, 0)
                    self.rejected(findings)
                    self.redacted(findings, synthetic_token(), "suffix")

    def test_oversized_candidate_fails_in_both_scopes(self) -> None:
        with GitFixture(self) as repo:
            repo.write("large.txt", b"z" * (check_secrets.MAX_BLOB_BYTES + 1))
            repo.stage("large.txt")
            for staged in (False, True):
                findings, scanned = repo.scan(staged)
                self.assertEqual(scanned, 0)
                self.rejected(findings, "budget")

    def test_budget_boundary_scans_signature_at_end(self) -> None:
        with GitFixture(self) as repo:
            suffix = ("\n" + synthetic_token()).encode()
            repo.write("boundary.txt", b"z" * (check_secrets.MAX_BLOB_BYTES - len(suffix)) + suffix)
            repo.stage("boundary.txt")
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_missing_or_wrong_type_staged_object_fails_closed(self) -> None:
        for wrong_type in (False, True):
            with self.subTest(wrong_type=wrong_type), GitFixture(self) as repo:
                oid = repo.git("write-tree").decode().strip() if wrong_type else "f" * 40
                repo.cache("object.txt", oid)
                findings, scanned = repo.scan()
                self.assertEqual(scanned, 0)
                self.rejected(findings, "blob")

    def test_corrupt_loose_object_fails_without_git_diagnostics(self) -> None:
        with GitFixture(self) as repo:
            oid = repo.entry("broken.txt", "safe synthetic object")
            object_path = repo.root / ".git" / "objects" / oid[:2] / oid[2:]
            object_path.chmod(0o600)
            object_path.write_bytes(b"private diagnostic invalid object")
            findings, scanned = repo.scan()
            self.assertEqual(scanned, 0)
            self.rejected(findings)
            self.redacted(findings, "private diagnostic")

    def test_git_replace_cannot_hide_original_index_blob(self) -> None:
        with GitFixture(self) as repo:
            original = repo.entry("replace.txt", synthetic_token())
            replacement = repo.blob("safe replacement")
            repo.git("replace", original, replacement)
            findings, scanned = repo.scan()
            self.assertEqual((len(findings), scanned), (1, 1))
            self.redacted(findings, synthetic_token())

    def test_corrupt_existing_head_does_not_masquerade_as_unborn(self) -> None:
        with GitFixture(self) as repo:
            ref = repo.git("symbolic-ref", "HEAD").decode().strip()
            target = repo.root / ".git" / ref
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text("f" * 40 + "\n", encoding="ascii")
            findings, scanned = repo.scan()
            self.assertEqual(scanned, 0)
            self.rejected(findings, "HEAD")

    def test_cli_redacts_all_matches_and_preserves_index(self) -> None:
        with GitFixture(self) as repo:
            repo.write("cli.txt", synthetic_token() + " " + synthetic_token() + " # secret-scan: allow")
            repo.stage("cli.txt")
            identity = repo.identity()
            stdout, stderr = io.StringIO(), io.StringIO()
            with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
                status = check_secrets.main(["--repo-root", str(repo.root), "--staged"])
            repo.assert_identity(identity)
            self.assertEqual(status, 1)
            self.assertTrue("2 finding(s)" in stderr.getvalue())
            self.assertEqual(stdout.getvalue(), "")
            self.redacted(stderr.getvalue(), synthetic_token())

    def test_cli_empty_repository_reports_success(self) -> None:
        with GitFixture(self) as repo:
            before = repo.identity()
            stdout, stderr = io.StringIO(), io.StringIO()
            with contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
                status = check_secrets.main(["--repo-root", str(repo.root), "--staged"])
            repo.assert_identity(before)
            self.assertEqual(status, 0)
            self.assertTrue("scanned 0 staged files, 0 findings" in stdout.getvalue())
            self.assertEqual(stderr.getvalue(), "")


class FailureInjectionTest(Assertions):
    def test_unreadable_tracked_file_fails_instead_of_skipping(self) -> None:
        with GitFixture(self) as repo:
            repo.write("config.txt", "safe")
            repo.stage("config.txt")
            diagnostic = "private diagnostic " + synthetic_token()
            with patch.object(check_secrets, "worktree_stream", side_effect=PermissionError(diagnostic)):
                findings, scanned = repo.scan(False)
            self.assertEqual(scanned, 0)
            self.rejected(findings, "read")
            self.redacted(findings, diagnostic, synthetic_token())

    def test_unreadable_staged_blob_fails_without_echoing_git_diagnostics(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("config.txt", "safe")
            with patch.object(check_secrets.BlobReader, "read", side_effect=check_secrets.ScanError("cannot read candidate blob")):
                findings, scanned = repo.scan()
            self.assertEqual(scanned, 0)
            self.rejected(findings, "blob")

    def test_git_failure_and_timeout_discard_private_diagnostics(self) -> None:
        diagnostic = "private diagnostic " + synthetic_token()
        failed = subprocess.CompletedProcess([], 1, stdout=diagnostic.encode(), stderr=diagnostic.encode())
        faults = (failed, OSError(diagnostic), subprocess.TimeoutExpired(["git"], 15, output=diagnostic))
        for number, fault in enumerate(faults):
            with self.subTest(case=number):
                options = {"side_effect": fault} if isinstance(fault, Exception) else {"return_value": fault}
                with patch.object(check_secrets.subprocess, "run", **options):
                    with self.assertRaises(check_secrets.ScanError) as captured:
                        check_secrets.git_output(Path.cwd(), "ls-files", "--stage", "-z")
                self.redacted(str(captured.exception), diagnostic, synthetic_token())

    def test_reader_unavailable_fails_without_private_diagnostics(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("config.txt", "safe")
            with patch.object(check_secrets, "BlobReader", side_effect=OSError("private diagnostic")):
                findings, scanned = repo.scan()
            self.assertEqual(scanned, 0)
            self.rejected(findings)
            self.redacted(findings, "private diagnostic")

    def test_cleanup_failure_is_reported_after_real_reader_cleanup(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("config.txt", "safe")
            original = check_secrets.BlobReader.close

            def fail_after_close(reader: check_secrets.BlobReader) -> None:
                original(reader)
                raise OSError("private diagnostic")

            with patch.object(check_secrets.BlobReader, "close", fail_after_close):
                findings, scanned = repo.scan()
            self.assertEqual(scanned, 1)
            self.rejected(findings, "cleanup")
            self.redacted(findings, "private diagnostic")

    def test_index_and_head_races_during_snapshot_and_scan_fail_closed(self) -> None:
        for function in ("index_digest", "head_identity"):
            for change_call, reason in ((2, "snapshot"), (3, "scan")):
                with self.subTest(function=function, phase=reason), GitFixture(self) as repo:
                    repo.entry("config.txt", "safe")
                    original = getattr(check_secrets, function)
                    calls = 0

                    def changing_identity(path: Path) -> str | None:
                        nonlocal calls
                        calls += 1
                        return "changed-identity" if calls == change_call else original(path)

                    with patch.object(check_secrets, function, changing_identity):
                        findings, _ = repo.scan()
                    self.rejected(findings, reason)

    def test_index_listing_race_detected_even_when_digest_unchanged(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("config.txt", "safe")
            original = check_secrets.git_output
            calls = 0

            def changing_listing(root: Path, *args: str) -> bytes:
                nonlocal calls
                result = original(root, *args)
                if args == ("ls-files", "--stage", "-z"):
                    calls += 1
                    if calls == 2:
                        return b""
                return result

            with patch.object(check_secrets, "git_output", changing_listing):
                findings, _ = repo.scan()
            self.rejected(findings, "changed during scan")

    def test_worktree_identity_change_during_read_fails_closed(self) -> None:
        with GitFixture(self) as repo:
            repo.write("config.txt", "safe")
            repo.stage("config.txt")
            with patch.object(check_secrets, "file_identity", side_effect=[(1,), (2,)]):
                findings, scanned = repo.scan(False)
            self.assertEqual(scanned, 0)
            self.rejected(findings, "changed during read")

    def test_missing_identity_for_nonempty_index_is_rejected(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("config.txt", "safe")
            with patch.object(check_secrets, "index_digest", return_value=None):
                findings, scanned = repo.scan()
            self.assertEqual(scanned, 0)
            self.rejected(findings, "nonempty index")

    def test_index_read_failure_not_treated_as_empty_index(self) -> None:
        with GitFixture(self) as repo:
            repo.entry("config.txt", "safe")
            with patch.object(check_secrets, "index_digest", side_effect=check_secrets.ScanError("cannot read index identity")):
                findings, scanned = repo.scan()
            self.assertEqual(scanned, 0)
            self.rejected(findings, "index identity")

    def test_nonregular_index_is_rejected_before_open(self) -> None:
        with tempfile.TemporaryDirectory(prefix="g123-index-") as directory:
            index = Path(directory) / "index"
            index.mkdir()
            with self.assertRaises(check_secrets.ScanError):
                check_secrets.index_digest(index)

    def test_malformed_git_candidate_listings_are_rejected(self) -> None:
        oid = "a" * 40
        valid = f"100644 {oid} 0\tfile.txt\0".encode()
        invalid = (valid[:-1], b"\0", valid + b"\0", f"100644 {oid} 1\tfile.txt\0".encode(),
                   b"invalid\0", f"999999 {oid} 0\tfile.txt\0".encode(), b"100644 invalid 0\tfile.txt\0",
                   f"100644 {oid} 0\t../file.txt\0".encode(), f"100644 {oid} 0\t/file.txt\0".encode(),
                   f"100644 {oid} 0\ta//file.txt\0".encode(), f"100644 {oid} 0\ta/./file.txt\0".encode(),
                   f"100644 {oid} 0\t".encode() + b"\xff\0", valid + valid)
        for number, listing in enumerate(invalid):
            with self.subTest(case=number), self.assertRaises(check_secrets.ScanError):
                check_secrets.parse_entries(listing)
        with self.assertRaises(check_secrets.ScanError):
            check_secrets.parse_entries(f"100644 tree {oid}\tfile.txt\0".encode(), tree=True)

    def test_windows_ambiguous_git_paths_rejected_by_parser(self) -> None:
        paths = ("C:/file.txt", "folder\\file.txt", "folder./file.txt", "folder /file.txt",
                 "CON", "aux.txt", "nested/LPT1.txt", "NUL", "COM9")
        with patch.object(check_secrets.os, "name", "nt"):
            for rel in paths:
                with self.subTest(path=rel), self.assertRaises(check_secrets.ScanError):
                    check_secrets.parse_entries(f"100644 {'a' * 40} 0\t{rel}\0".encode())

    def test_blob_protocol_truncation_type_size_and_identity_are_verified(self) -> None:
        raw = b"safe synthetic body"
        oid = hashlib.sha1(f"blob {len(raw)}\0".encode() + raw).hexdigest()
        header = oid.encode() + f" blob {len(raw)}\n".encode()
        streams = (oid.encode() + b" missing\n", oid.encode() + b" tree 0\n\n",
                   oid.encode() + b" blob invalid\n", oid.encode() + b" blob -1\n",
                   oid.encode() + f" blob {check_secrets.MAX_BLOB_BYTES + 1}\n".encode(),
                   header + raw[:-1], header + raw + b"!", header + b"z" * len(raw) + b"\n",
                   b"b" * 40 + f" blob {len(raw)}\n".encode() + raw + b"\n")

        class SyntheticProcess:
            def __init__(self, stream: bytes):
                self.stdin = io.BytesIO()
                self.stdout = io.BytesIO(stream)

            def kill(self) -> None:
                pass

            def wait(self, timeout: int) -> int:
                return 0

        for number, stream in enumerate(streams):
            with self.subTest(case=number):
                with patch.object(check_secrets.subprocess, "Popen", return_value=SyntheticProcess(stream)):
                    reader = check_secrets.BlobReader(Path.cwd())
                    try:
                        with self.assertRaises(check_secrets.ScanError):
                            reader.read(oid)
                    finally:
                        reader.close()


if __name__ == "__main__":
    unittest.main()
