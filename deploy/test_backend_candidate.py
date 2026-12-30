"""合成 Go 输出验证后端冻结、失败拦截和字节绑定；不运行真实服务。"""
import argparse
import contextlib
import io
import json
import os
from pathlib import Path
import py_compile
import shutil
import stat
import struct
import subprocess
import sys
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

import backend_evidence as evidence
import build_backend_candidate as producer


def binary_fixture():
    raw = bytearray(120)
    raw[:7] = b'\x7fELF\x02\x01\x01'
    struct.pack_into('<HH', raw, 16, 2, 62)
    struct.pack_into('<Q', raw, 32, 64)
    struct.pack_into('<HH', raw, 54, 56, 1)
    struct.pack_into('<I', raw, 64, 1)
    return bytes(raw)


def events_fixture(kind='pass', reason='fixture skip'):
    package = 'blog-server/app/service'
    events = [{'Action': 'start', 'Package': package},
              {'Action': 'run', 'Package': package, 'Test': 'TestFixture'}]
    if kind == 'child-fail':
        events += [{'Action': 'run', 'Package': package, 'Test': 'TestFixture/child'},
                   {'Action': 'fail', 'Package': package, 'Test': 'TestFixture/child'}]
    if kind in ('unknown-skip', 'allowed-skip'):
        test = 'TestAICloudChatRealSolSmoke' if kind == 'allowed-skip' else 'TestUnknown'
        events += [{'Action': 'run', 'Package': package, 'Test': test},
                   {'Action': 'output', 'Package': package, 'Test': test,
                    'Output': '    fixture_test.go:21: ' + reason + '\n'},
                   {'Action': 'skip', 'Package': package, 'Test': test}]
    if kind != 'incomplete':
        events += [{'Action': 'pass', 'Package': package, 'Test': 'TestFixture'}]
    events += [{'Action': 'pass', 'Package': package}]
    if kind == 'zero':
        events = [{'Action': 'start', 'Package': package},
                  {'Action': 'output', 'Package': package, 'Output': '?\t' + package + '\t[no test files]\n'},
                  {'Action': 'skip', 'Package': package}]
    return ''.join(json.dumps(item) + '\n' for item in events).encode()


class BackendCandidateTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix='backend-proof-')
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.repo = self.root / 'repo'
        self.backend = self.repo / 'blog-server'
        self.backend.mkdir(parents=True)
        for name, body in {'go.mod': 'module blog-server\ngo 1.25.3\n', 'go.sum': '',
                           'main.go': 'package main\nfunc main() {}\n',
                           'config/config.go': 'package config\n',
                           'archtest/legacy_dependencies.json': '{}',
                           'archtest/legacy_ceiling.json': '{}',
                           'assets/appearance/catalog.json': '["00000000000000000000.jpg"]',
                           'assets/appearance/00000000000000000000.jpg': 'fixture JPG',
                           'migrations/20260913_initial_schema.sql': 'CREATE TABLE fixture;\n',
                           'migrations/README.md': 'fixture migration\n'}.items():
            path = self.backend / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(body, encoding='utf-8')
        self.output = self.root / 'candidate'
        # Linux 的 python3 通常是链接；合成 Go 工具使用真实普通文件，保持生产器拒绝链接。
        self.args = argparse.Namespace(repo_root=self.repo, output_dir=self.output, cache_root=None,
                                       temp_root=None, module_cache=None, go_executable=Path(sys.executable).resolve(),
                                       allowed_skips=None)
        self.kind = 'pass'
        self.reason = 'fixture skip'
        self.hook = lambda command, cwd: None
        self.exit_stage = None
        self.commands = []

    def fake_go(self, command, cwd, env, stdout, stderr, **unused):
        self.commands.append((command, Path(cwd), env))
        stage = command[1]
        if stage == 'version':
            stdout.write(b'go version go1.25.3 fixture/amd64\n')
        elif stage == 'test':
            stdout.write(events_fixture(self.kind, self.reason))
        elif stage == 'build':
            Path(command[command.index('-o') + 1]).write_bytes(binary_fixture())
        self.hook(command, Path(cwd))
        return subprocess.CompletedProcess(command, 1 if stage == self.exit_stage else 0)

    def build(self):
        with mock.patch.object(producer.subprocess, 'run', self.fake_go), \
                contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            return producer.build(self.args)

    def failure(self):
        return json.loads((self.output / 'candidate-failed.json').read_text())

    def test_frozen_public_inputs_and_three_binary_proof(self):
        for name in ('config/config.prod.yaml', 'logs/private.go', 'uploads/private.go',
                     'tools/private.go', '.private/private.go', '.agents/private.go', 'config/.env'):
            path = self.backend / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text('private fixture', encoding='utf-8')
        with mock.patch.dict(os.environ, {'YIA_REAL_SOL_SMOKE': '1', 'YIA_AI_API_KEY': 'fixture',
                                           'READ_CACHE_TEST_REDIS_ADDR': 'fixture', 'GOOS': 'linux'}):
            self.assertEqual(self.build(), 0)
        proof = producer.verify(self.output, self.repo)
        self.assertEqual(proof['go_tests']['passed'], 1)
        self.assertEqual(set(proof['binaries']), set(evidence.BINARY_PACKAGES))
        self.assertIn('blog-server/config/config.go', proof['source_files'])
        self.assertIn('blog-server/assets/appearance/00000000000000000000.jpg', proof['source_files'])
        self.assertFalse(any('private' in name for name in proof['source_files']))
        for command, cwd, env in self.commands:
            self.assertEqual(cwd, self.output / 'source/blog-server')
            self.assertEqual(env['CGO_ENABLED'], '0')
            self.assertEqual(env['GOWORK'], 'off')
            self.assertNotIn('YIA_AI_API_KEY', env)
            self.assertNotIn('READ_CACHE_TEST_REDIS_ADDR', env)
            if command[1] == 'build':
                self.assertEqual((env['GOOS'], env['GOARCH']), ('linux', 'amd64'))
            else:
                self.assertNotIn('GOOS', env)

    def test_failed_command_preserves_evidence_and_cannot_reuse_output(self):
        self.exit_stage = 'vet'
        self.assertEqual(self.build(), 1)
        original = (self.output / 'candidate-failed.json').read_bytes()
        self.assertEqual(self.failure()['commands']['go-vet']['exit_code'], 1)
        with self.assertRaisesRegex(ValueError, 'BACKEND_OUTPUT_EXISTS'):
            self.build()
        self.assertEqual((self.output / 'candidate-failed.json').read_bytes(), original)
        self.assertFalse((self.output / 'backend-build-proof.json').exists())

    def test_parent_pass_cannot_hide_child_failure(self):
        self.kind = 'child-fail'
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_GO_TEST_FAILED', self.failure()['reason'])

    def test_zero_test_packages_cannot_replace_real_cases(self):
        self.kind = 'zero'
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_ZERO_TESTS', self.failure()['reason'])

    def test_incomplete_case_cannot_hide_under_package_pass(self):
        self.kind = 'incomplete'
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_TEST_EVENT_INCOMPLETE', self.failure()['reason'])

    def test_unknown_skip_rejected_and_exact_opt_in_skip_recorded(self):
        self.kind = 'unknown-skip'
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_UNEXPECTED_SKIP', self.failure()['reason'])
        self.output = self.root / 'second'
        self.args.output_dir = self.output
        self.kind = 'allowed-skip'
        self.reason = evidence.BASE_SKIPS[('blog-server/app/service', 'TestAICloudChatRealSolSmoke')]
        self.assertEqual(self.build(), 0)
        proof = producer.verify(self.output, self.repo)
        self.assertEqual(proof['go_tests']['allowed_skips'][0]['reason'], self.reason)
        self.assertIn('fixture_test.go:21:', proof['go_tests']['allowed_skips'][0]['diagnostic'])

    def test_skip_reason_change_is_rejected(self):
        self.kind = 'allowed-skip'
        self.reason = 'changed reason'
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_UNEXPECTED_SKIP', self.failure()['reason'])

    def test_source_addition_during_vet_is_rejected(self):
        self.hook = lambda command, cwd: (self.backend / 'new.go').write_text('package main\n') if command[1] == 'vet' else None
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_SOURCE_CHANGED', self.failure()['reason'])

    def test_snapshot_change_during_test_is_rejected(self):
        self.hook = lambda command, cwd: (cwd / 'main.go').write_text('package changed\n') if command[1] == 'test' else None
        self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_FROZEN_SOURCE_CHANGED', self.failure()['reason'])

    def test_binary_and_test_log_tamper_rejected(self):
        self.assertEqual(self.build(), 0)
        binary = self.output / 'bin/blog-server'
        original = binary.read_bytes()
        binary.write_bytes(original[:-1] + b'x')
        with self.assertRaisesRegex(ValueError, 'BACKEND_BINARY_CHANGED'):
            producer.verify(self.output, self.repo)
        binary.write_bytes(original)
        (self.output / 'go-tests.log').write_bytes(b'{}\n')
        with self.assertRaisesRegex(ValueError, 'BACKEND_LOG_CHANGED'):
            producer.verify(self.output, self.repo)

    def test_packaged_binary_and_source_binding_rejected(self):
        self.assertEqual(self.build(), 0)
        package = self.root / 'package'
        package.mkdir()
        proof = (self.output / 'backend-build-proof.json').read_bytes()
        (package / 'BACKEND-BUILD.json').write_bytes(proof)
        migrations = ['migrations/20260913_initial_schema.sql', 'migrations/README.md']
        (package / 'SOURCE.json').write_text(json.dumps({'backend_build_proof_sha256': evidence.sha(proof),
                                                         'migration_files': migrations}))
        for name in evidence.BINARY_PACKAGES:
            (package / name).write_bytes((self.output / 'bin' / name).read_bytes())
        for relative in [*migrations, 'initial_schema.sql']:
            name = Path(relative).name if relative != 'initial_schema.sql' else '20260913_initial_schema.sql'
            target = package / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            raw = (self.backend / 'migrations' / name).read_bytes().decode('utf-8').replace('\r\n', '\n')
            target.write_bytes(raw.encode('utf-8'))
        producer.verify(self.output, self.repo, package)
        readme = package / 'migrations/README.md'
        original = readme.read_bytes()
        readme.write_bytes(b'changed migration')
        with self.assertRaisesRegex(ValueError, 'BACKEND_PACKAGED_MIGRATION_CHANGED'):
            producer.verify(self.output, self.repo, package)
        readme.write_bytes(original)
        (package / 'SOURCE.json').write_text('{}')
        with self.assertRaisesRegex(ValueError, 'BACKEND_PACKAGE_SOURCE_MISMATCH'):
            producer.verify(self.output, self.repo, package)

    def test_dynamic_or_wrong_platform_binary_rejected(self):
        path = self.root / 'binary'
        raw = bytearray(binary_fixture())
        struct.pack_into('<I', raw, 64, 3)
        path.write_bytes(raw)
        with self.assertRaisesRegex(ValueError, 'BACKEND_EXPECTED_STATIC_BINARY'):
            evidence.linux_binary(path)
        raw[:4] = b'MZ00'
        path.write_bytes(raw)
        with self.assertRaisesRegex(ValueError, 'BACKEND_EXPECTED_LINUX_AMD64_ELF'):
            evidence.linux_binary(path)

    def test_source_change_after_build_invalidates_existing_proof(self):
        self.assertEqual(self.build(), 0)
        (self.backend / 'main.go').write_text('package changed\n')
        with self.assertRaisesRegex(ValueError, 'BACKEND_SOURCE_CHANGED'):
            producer.verify(self.output, self.repo)

    def test_public_source_link_is_rejected_without_following_target(self):
        original = Path.lstat
        target = self.backend / 'main.go'
        def linked(path):
            if path == target:
                return SimpleNamespace(st_mode=stat.S_IFLNK, st_file_attributes=0)
            return original(path)
        with mock.patch.object(Path, 'lstat', linked):
            with self.assertRaisesRegex(ValueError, 'BACKEND_LINK_OR_REPARSE_REJECTED'):
                evidence.source_files(self.repo)

    def test_helper_executes_verified_source_despite_stale_pyc_or_module(self):
        directory = self.root / 'deploy'
        directory.mkdir()
        for name in evidence.PRODUCERS:
            shutil.copyfile(producer.HERE / name, directory / name)
        helper = directory / 'backend_evidence.py'
        original = helper.read_bytes()
        previous = helper.stat()
        poisoned = b"raise RuntimeError('stale pyc loaded')\n"
        helper.write_bytes(poisoned + b' ' * (len(original) - len(poisoned)))
        os.utime(helper, ns=(previous.st_atime_ns, previous.st_mtime_ns))
        py_compile.compile(str(helper), doraise=True)
        helper.write_bytes(original)
        os.utime(helper, ns=(previous.st_atime_ns, previous.st_mtime_ns))
        with mock.patch.dict(sys.modules, {'backend_evidence': SimpleNamespace(linux_binary=lambda path: None)}):
            hashes, support = producer._load_support(directory)
        self.assertEqual(hashes['deploy/backend_evidence.py'], evidence.sha(original))
        path = self.root / 'fixture-bin'
        path.write_bytes(binary_fixture())
        self.assertTrue(support.linux_binary(path)['static'])

    def test_loaded_helper_change_cannot_be_claimed_as_new_producer(self):
        directory = self.root / 'deploy'
        directory.mkdir()
        for name in evidence.PRODUCERS:
            shutil.copyfile(producer.HERE / name, directory / name)
        loaded, _ = producer._load_support(directory)
        helper = directory / 'backend_evidence.py'
        helper.write_bytes(helper.read_bytes() + b'\n# changed after import\n')
        with mock.patch.object(producer, 'HERE', directory), mock.patch.object(producer, '_LOADED_TOOL_HASHES', loaded):
            self.assertEqual(self.build(), 1)
        self.assertIn('BACKEND_LOADED_PRODUCER_CHANGED', self.failure()['reason'])

    def windows_events(self, identity, reason):
        package, test = identity
        records = [{'Action': 'start', 'Package': package},
                   {'Action': 'run', 'Package': package, 'Test': 'TestPassing'},
                   {'Action': 'pass', 'Package': package, 'Test': 'TestPassing'},
                   {'Action': 'run', 'Package': package, 'Test': test},
                   {'Action': 'output', 'Package': package, 'Test': test,
                    'Output': '    fixture_test.go:75: ' + reason + '\n'},
                   {'Action': 'skip', 'Package': package, 'Test': test},
                   {'Action': 'pass', 'Package': package}]
        path = self.root / 'windows-go.jsonl'
        path.write_text(''.join(json.dumps(item) + '\n' for item in records), encoding='utf-8')
        return path

    def test_six_exact_windows_symlink_exceptions_are_recorded(self):
        self.assertEqual(len(evidence.WINDOWS_LINK_TESTS), 6)
        for identity in evidence.WINDOWS_LINK_TESTS:
            with self.subTest(identity=identity):
                prefix = 'symbolic link unavailable' if 'BridgeAttachment' in identity[1] else 'symlink unavailable'
                reason = prefix + ': symlink C:\\fixture\\outside C:\\fixture\\link: A required privilege is not held by the client.'
                summary = evidence.test_events(self.windows_events(identity, reason), 'win32')
                self.assertEqual(summary['allowed_skips'][0]['reason'], reason)

    def test_windows_symlink_changed_reason_or_wrong_platform_is_rejected(self):
        identity = ('blog-server/infra/repo', 'TestStudyMemoryFileRejectsLinkedStorageAndMetadata/current')
        changed = 'symlink unavailable: symlink C:\\fixture\\outside C:\\fixture\\link: Access is denied.'
        with self.assertRaisesRegex(ValueError, 'BACKEND_UNEXPECTED_SKIP'):
            evidence.test_events(self.windows_events(identity, changed), 'win32')
        known = changed.replace('Access is denied.', 'A required privilege is not held by the client.')
        with self.assertRaisesRegex(ValueError, 'BACKEND_UNEXPECTED_SKIP'):
            evidence.test_events(self.windows_events(identity, known), 'linux')


if __name__ == '__main__':
    unittest.main()
