#!/usr/bin/env python3
"""Unit tests for tools/repo-guard/check_secrets.py."""

from __future__ import annotations

import sys
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_secrets  # noqa: E402


class SecretScannerTest(unittest.TestCase):
    def test_detects_provider_keys_private_keys_and_jwts_even_in_tests(self) -> None:
        # Construct synthetic patterns dynamically so this test file itself stays clean.
        pem = "-----BEGIN " + "RSA PRIVATE KEY-----\nMIIE..."
        anth = "sk-" + "ant-" + "api03-" + "A1B2C3D4E5F6G7H8I9J0K1L2"
        gh = "ghp_" + "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"
        jwt = "eyJhbGciOiJIUzI1NiJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0." + "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
        sample = "\n".join([pem, anth, gh, jwt])

        findings = check_secrets.scan_text("blog-server/app/service/some_test.go", sample)
        self.assertEqual(len(findings), 4)
        self.assertTrue(any("private key block" in f for f in findings))
        self.assertTrue(any("Anthropic API key" in f for f in findings))
        self.assertTrue(any("GitHub personal access token" in f for f in findings))
        self.assertTrue(any("signed JWT token" in f for f in findings))
        # Ensure raw secrets are never echoed back into stderr logs.
        self.assertFalse(any(gh in f for f in findings))

    def test_detects_hardcoded_dsn_and_secret_assignment_in_prod_code(self) -> None:
        sample = "\n".join(
            [
                'dsn := "mysql://root:Pr0dP@ssW0rd987@10.0.0.5:3306/blog"',
                'jwt_secret = "9fK2mP7xQ4vL8nR1sT5wY3zB"',
            ]
        )
        findings = check_secrets.scan_text("blog-server/config/loader.go", sample)
        self.assertEqual(len(findings), 2)
        self.assertTrue(any("connection URI" in f for f in findings))
        self.assertTrue(any("hardcoded secret literal" in f for f in findings))

    def test_allows_placeholders_example_files_and_explicit_allow_marker(self) -> None:
        sample = "\n".join(
            [
                'dsn := "mysql://root:change-me-password@127.0.0.1:3306/blog"',
                'jwt_secret = "your-local-dev-secret-placeholder"',
                'token := "' + "ghp_" + "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789" + '" // secret-scan: allow',
            ]
        )
        self.assertEqual(check_secrets.scan_text("blog-server/config/loader.go", sample), [])
        self.assertEqual(
            check_secrets.scan_text(
                "blog-server/config/config.example.yaml",
                'jwt_secret: "9fK2mP7xQ4vL8nR1sT5wY3zB"\n',
            ),
            [],
        )

    def test_nul_git_listing_preserves_unicode_and_leading_spaces(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            rel = "  配置 密钥.txt"
            token = "ghp_" + "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"
            (root / rel).write_text(token, encoding="utf-8")
            listed = subprocess.CompletedProcess([], 0, stdout=os.fsencode(rel) + b"\0", stderr=b"")
            with patch.object(check_secrets.subprocess, "run", return_value=listed) as run:
                findings, scanned = check_secrets.scan_repository(root)
            self.assertEqual(scanned, 1)
            self.assertEqual(len(findings), 1)
            self.assertNotIn(token, findings[0])
            self.assertIn("-z", run.call_args.args[0])

    def test_staged_scan_reads_exact_index_blob_with_raw_filename(self) -> None:
        rel = "配置 文件.txt"
        token = "ghp_" + "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"
        listing = subprocess.CompletedProcess([], 0, stdout=os.fsencode(rel) + b"\0", stderr=b"")
        blob = subprocess.CompletedProcess([], 0, stdout=token.encode(), stderr=b"")
        with patch.object(check_secrets.subprocess, "run", side_effect=[listing, blob]) as run:
            findings, scanned = check_secrets.scan_repository(Path.cwd(), staged_only=True)
        self.assertEqual(scanned, 1)
        self.assertEqual(len(findings), 1)
        self.assertIn("-z", run.call_args_list[0].args[0])
        self.assertEqual(run.call_args_list[1].args[0], ["git", "show", ":" + rel])

    def test_unreadable_tracked_file_fails_instead_of_skipping(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "config.txt").write_text("not secret", encoding="utf-8")
            listing = subprocess.CompletedProcess([], 0, stdout=b"config.txt\0", stderr=b"")
            with patch.object(check_secrets.subprocess, "run", return_value=listing), patch.object(Path, "read_bytes", side_effect=PermissionError("private details")):
                findings, scanned = check_secrets.scan_repository(root)
            self.assertEqual(scanned, 0)
            self.assertEqual(len(findings), 1)
            self.assertIn("read", findings[0])
            self.assertNotIn("private details", findings[0])

    def test_missing_tracked_file_fails_instead_of_skipping(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            listing = subprocess.CompletedProcess([], 0, stdout=b"missing.txt\0", stderr=b"")
            with patch.object(check_secrets.subprocess, "run", return_value=listing):
                findings, scanned = check_secrets.scan_repository(Path(directory))
            self.assertEqual(scanned, 0)
            self.assertEqual(len(findings), 1)

    def test_unreadable_staged_blob_fails_without_echoing_git_diagnostics(self) -> None:
        listing = subprocess.CompletedProcess([], 0, stdout=b"config.txt\0", stderr=b"")
        failed = subprocess.CompletedProcess([], 1, stdout=b"", stderr=b"private diagnostic")
        with patch.object(check_secrets.subprocess, "run", side_effect=[listing, failed]):
            findings, scanned = check_secrets.scan_repository(Path.cwd(), staged_only=True)
        self.assertEqual(scanned, 0)
        self.assertEqual(len(findings), 1)
        self.assertNotIn("private diagnostic", findings[0])


if __name__ == "__main__":
    unittest.main()
