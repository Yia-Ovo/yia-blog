"""独立归档必须拒绝修改后端后重新计算普通哈希清单的包。"""
import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location('archive_backend_contract', Path(__file__).with_name('archive-release.py'))
ARCHIVE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(ARCHIVE)


class ArchiveBackendContract(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        binaries = {}
        self.actual = {}
        for name in ('blog-server', 'bootstrap-admin', 'devcheck'):
            raw = ('synthetic-' + name).encode()
            (self.root / name).write_bytes(raw)
            digest = hashlib.sha256(raw).hexdigest()
            binaries[name] = {'sha256': digest, 'bytes': len(raw), 'target': 'linux/amd64', 'static': True}
            self.actual[name] = digest
        self.proof = {'schema': 1, 'status': 'BACKEND_CANDIDATE_BUILT', 'passed': True,
                      'configuration': {'target': 'linux/amd64', 'CGO_ENABLED': '0'}, 'binaries': binaries}
        self.bind()

    def bind(self):
        raw = json.dumps(self.proof).encode()
        (self.root / 'BACKEND-BUILD.json').write_bytes(raw)
        digest = hashlib.sha256(raw).hexdigest()
        self.actual['BACKEND-BUILD.json'] = digest
        self.source = {'backend_build_proof_sha256': digest}

    def test_bound_backend_is_accepted(self):
        ARCHIVE.verified_backend(self.root, self.actual, self.source)

    def test_changed_binary_with_regenerated_ordinary_sums_is_rejected(self):
        (self.root / 'blog-server').write_bytes(b'changed binary')
        self.actual['blog-server'] = hashlib.sha256(b'changed binary').hexdigest()
        with self.assertRaisesRegex(ValueError, '二进制发生变化'):
            ARCHIVE.verified_backend(self.root, self.actual, self.source)

    def test_missing_or_failed_backend_proof_is_not_legacy(self):
        with self.assertRaisesRegex(ValueError, '发布来源不一致'):
            ARCHIVE.verified_backend(self.root, {k: v for k, v in self.actual.items() if k != 'BACKEND-BUILD.json'}, self.source)
        self.proof['passed'] = False
        self.bind()
        with self.assertRaisesRegex(ValueError, '有效后端构建证明'):
            ARCHIVE.verified_backend(self.root, self.actual, self.source)

    def test_wrong_target_and_incomplete_binary_set_are_rejected(self):
        self.proof['configuration']['CGO_ENABLED'] = '1'
        self.bind()
        with self.assertRaisesRegex(ValueError, '构建目标不一致'):
            ARCHIVE.verified_backend(self.root, self.actual, self.source)
        self.proof['configuration']['CGO_ENABLED'] = '0'
        del self.proof['binaries']['devcheck']
        self.bind()
        with self.assertRaisesRegex(ValueError, '完整二进制集合'):
            ARCHIVE.verified_backend(self.root, self.actual, self.source)

    def test_existing_frontend_only_legacy_archives_remain_readable(self):
        ARCHIVE.verified_backend(self.root, {}, {})


if __name__ == '__main__':
    unittest.main()
