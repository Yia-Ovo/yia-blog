#!/usr/bin/env python3
"""Unit tests for tools/repo-guard/check_secrets.py."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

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


if __name__ == "__main__":
    unittest.main()
