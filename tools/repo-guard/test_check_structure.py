#!/usr/bin/env python3
"""Unit tests for tools/repo-guard/check_structure.py."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_structure  # noqa: E402


class StructureGuardrailTest(unittest.TestCase):
    def _write_lines(self, path: Path, n: int) -> None:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text("line\n" * n, encoding="utf-8")

    def test_passes_clean_repo_and_frozen_baseline(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_lines(root / "blog-server/domain/service/ok.go", 120)
            self._write_lines(root / "blog-server/domain/service/legacy.go", 650)
            self._write_lines(root / "blog-server/domain/service/huge_test.go", 900)
            baseline = root / "structure_baseline.json"
            payload = check_structure.build_baseline_payload(root, default_max_lines=500)
            self.assertEqual(payload["oversized_allowlist"], {"blog-server/domain/service/legacy.go": 650})
            baseline.write_text(json.dumps(payload), encoding="utf-8")

            errors, counts = check_structure.evaluate_structure(root, baseline, check_git=False)
            self.assertEqual(errors, [])
            self.assertIn("blog-server/domain/service/ok.go", counts)
            self.assertNotIn("blog-server/domain/service/huge_test.go", counts)

    def test_rejects_new_oversized_file_and_grown_legacy_file(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_lines(root / "blog-web/src/views/NewBig.tsx", 520)
            self._write_lines(root / "blog-server/app/service/legacy.go", 610)
            baseline = root / "structure_baseline.json"
            baseline.write_text(
                json.dumps(
                    {
                        "default_max_lines": 500,
                        "oversized_allowlist": {"blog-server/app/service/legacy.go": 600},
                    }
                ),
                encoding="utf-8",
            )

            errors, _ = check_structure.evaluate_structure(root, baseline, check_git=False)
            self.assertEqual(len(errors), 2)
            self.assertTrue(any("NewBig.tsx" in e for e in errors))
            self.assertTrue(any("legacy.go" in e and "grew to 610" in e for e in errors))

    def test_requires_ratchet_tightening_when_legacy_file_shrinks(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            self._write_lines(root / "blog-server/app/service/legacy.go", 320)
            baseline = root / "structure_baseline.json"
            baseline.write_text(
                json.dumps(
                    {
                        "default_max_lines": 500,
                        "oversized_allowlist": {"blog-server/app/service/legacy.go": 600},
                    }
                ),
                encoding="utf-8",
            )

            errors, _ = check_structure.evaluate_structure(root, baseline, check_git=False)
            self.assertEqual(len(errors), 1)
            self.assertIn("shrunk to 320", errors[0])

    def test_detects_empty_source_directories(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "blog-web/src/composables").mkdir(parents=True)
            self._write_lines(root / "blog-web/src/main.tsx", 20)
            baseline = root / "structure_baseline.json"
            baseline.write_text(
                json.dumps({"default_max_lines": 500, "oversized_allowlist": {}}),
                encoding="utf-8",
            )

            errors, _ = check_structure.evaluate_structure(root, baseline, check_git=False)
            self.assertEqual(errors, ["empty source directory found: blog-web/src/composables"])


if __name__ == "__main__":
    unittest.main()
