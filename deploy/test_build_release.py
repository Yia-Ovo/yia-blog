"""运行真实 PowerShell 打包入口，验证缺回执和复制后篡改不能产生归档。"""
import importlib.util
import io
import os
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import unittest
from unittest import mock

import test_release_gate as fixture_module


POWERSHELL = shutil.which('pwsh') or shutil.which('powershell')
HERE = Path(__file__).resolve().parent
ARCHIVE_SPEC = importlib.util.spec_from_file_location('archive_release', HERE / 'archive-release.py')
ARCHIVE = importlib.util.module_from_spec(ARCHIVE_SPEC)
ARCHIVE_SPEC.loader.exec_module(ARCHIVE)


def quoted(value):
    return "'" + str(value).replace("'", "''") + "'"


@unittest.skipUnless(POWERSHELL, 'PowerShell is required for the real packager contract')
class BuildReleaseContractTest(unittest.TestCase):
    def setUp(self):
        self.fixture = fixture_module.ReleaseGateTest('test_check_inputs_has_no_output_or_network')
        self.fixture.setUp()
        self.addCleanup(self.fixture.doCleanups)
        self.repository = self.fixture.root / 'repository with spaces'
        deploy = self.repository / 'deploy'
        deploy.mkdir(parents=True)
        for name in ('build-release.ps1', 'release_gate.py', 'release_common.py', 'release_evidence.py',
                     'release_assets.py', 'archive-release.py', 'build_frontend_candidate.mjs',
                     'build_backend_candidate.py', 'backend_evidence.py'):
            shutil.copyfile(HERE / name, deploy / name)
        (self.repository / 'blog-server').mkdir()
        (self.repository / 'blog-server/go.mod').write_text('module blog-server\ngo 1.25.3\n', encoding='utf-8')
        (self.repository / 'blog-server/go.sum').write_text('', encoding='utf-8')
        (self.repository / 'blog-server/main.go').write_text('package main\nfunc main() {}\n', encoding='utf-8')
        ubuntu_names = (
            'README.md', 'README-quote.md', 'bootstrap-admin.sh', 'check.sh',
            'config.prod.example.yaml', 'install.sh', 'mysql-low-memory.cnf',
            'nginx.conf', 'nginx-preflight.py', 'preflight.sh', 'prepare-secrets.py',
            'redis-low-memory.conf', 'yia-blog.service', 'yia-blog-quote.service',
            'backup.py', 'yia-blog-backup.service', 'yia-blog-backup.timer',
        )
        quote_names = (
            'README.md', 'requirements.prod.txt', 'app/__init__.py', 'app/config.py',
            'app/models.py', 'app/cleaner.py', 'app/main.py', 'app/scheduler.py',
            'app/store.py', 'app/fetchers/__init__.py', 'app/fetchers/base.py',
            'app/fetchers/hitokoto.py', 'app/fetchers/jinrishici.py', 'app/fetchers/wikiquote.py',
        )
        migrations = (
            '20260913_initial_schema.sql', '20261214_add_admin_roles.sql',
            '20261214_merge_admin_roles.sql', 'README.md',
        )
        for directory, names in ((deploy / 'ubuntu', ubuntu_names),
                                 (self.repository / 'quote-service', quote_names),
                                 (self.repository / 'blog-server/migrations', migrations)):
            for name in names:
                destination = directory / name
                destination.parent.mkdir(parents=True, exist_ok=True)
                destination.write_text('fixture input\n', encoding='utf-8')
        self.output = self.repository / 'candidate outputs'
        self.marker = self.fixture.root / 'backend-build-called'

    def run_packager(self, tamper=False, backend_tamper=False, backend_fail=False):
        # Only Go and Git are fixture substitutes. Python, the gate, copying,
        # receipts and archive creation run through the actual release scripts.
        wrapper = self.fixture.root / 'run-packager.ps1'
        runner = self.fixture.root / 'fixture-python.py'
        runner.write_text(f"""
import json
from pathlib import Path
import runpy
import struct
import subprocess
import sys
from unittest import mock

arguments = sys.argv[1:]
if arguments[0] == '-B':
    arguments.pop(0)
script = Path(arguments.pop(0))
sys.path.insert(0, str(script.parent))
if script.name == 'build_backend_candidate.py':
    import build_backend_candidate as producer
    if arguments[0] == 'build':
        def fixture_go(command, stdout, stderr, **unused):
            Path({str(self.marker)!r}).write_text('fixture Go invoked')
            if command[1] == 'version':
                stdout.write(b'go version go1.25.3 fixture/amd64\\n')
            if command[1] == 'test':
                events = [{{'Action':'start','Package':'blog-server'}},
                          {{'Action':'run','Package':'blog-server','Test':'TestFixture'}},
                          {{'Action':'pass','Package':'blog-server','Test':'TestFixture'}},
                          {{'Action':'pass','Package':'blog-server'}}]
                stdout.write((''.join(json.dumps(item) + '\\n' for item in events)).encode())
            if command[1] == 'build':
                raw = bytearray(120)
                raw[:7] = b'\\x7fELF\\x02\\x01\\x01'
                struct.pack_into('<HH', raw, 16, 2, 62)
                struct.pack_into('<Q', raw, 32, 64)
                struct.pack_into('<HH', raw, 54, 56, 1)
                struct.pack_into('<I', raw, 64, 1)
                Path(command[command.index('-o') + 1]).write_bytes(raw)
                if {tamper!r}:
                    for item in Path({str(self.output)!r}).glob('yia-blog-*'):
                        index = item / 'public/index.html'
                        if index.is_file():
                            index.write_text('<html>tampered</html>')
            return subprocess.CompletedProcess(command, 1 if {backend_fail!r} and command[1] == 'vet' else 0)
        arguments += ['--go-executable', str(Path(sys.executable).resolve())]
        with mock.patch.object(producer.subprocess, 'run', fixture_go):
            sys.exit(producer.main(arguments))
    if {backend_tamper!r}:
        package = Path(arguments[arguments.index('--package-dir') + 1])
        binary = package / 'blog-server'
        binary.write_bytes(binary.read_bytes()[:-1] + b'x')
    sys.exit(producer.main(arguments))
sys.argv = [str(script), *arguments]
runpy.run_path(str(script), run_name='__main__')
""", encoding='utf-8')
        code = f"""
$ErrorActionPreference = 'Stop'
function global:python {{ & {quoted(sys.executable)} {quoted(runner)} @args; $global:LASTEXITCODE = $LASTEXITCODE }}
function global:git {{
    if ($args -contains 'rev-parse') {{ Write-Output ('1' * 40) }}
    $global:LASTEXITCODE = 0
}}
& {quoted(self.repository / 'deploy/build-release.ps1')} -OutputRoot {quoted(self.output)} -FrontendBuildDir {quoted(self.fixture.build)} -FrontendBuildProof {quoted(self.fixture.proof_path)} -CdnManifest {quoted(self.fixture.manifest_path)} -CdnAcceptance {quoted(self.fixture.acceptance_path)} -PublicCdnOrigin {quoted(fixture_module.ORIGIN)}
"""
        wrapper.write_text(code, encoding='utf-8-sig')
        return subprocess.run([POWERSHELL, '-NoProfile', '-NonInteractive', '-ExecutionPolicy',
                               'Bypass', '-File', str(wrapper)], cwd=self.repository,
                              env={**os.environ, 'POWERSHELL_TELEMETRY_OPTOUT': '1'},
                              capture_output=True, text=True, encoding='utf-8', errors='replace', timeout=45)

    def test_invalid_cdn_evidence_stops_before_backend_or_output(self):
        self.fixture.accepted['public'][0]['decoded_sha256'] = '0' * 64
        self.fixture.write_acceptance()
        result = self.run_packager()
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertFalse(self.marker.exists())
        self.assertFalse(self.output.exists())

    def test_verified_frontend_is_archived_without_rebuilding(self):
        source_html = (self.fixture.build / 'index.html').read_bytes()
        result = self.run_packager()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        archives = list(self.output.glob('*.tar.gz'))
        self.assertEqual(len(archives), 1)
        with tarfile.open(archives[0]) as archive:
            release = archives[0].name.removesuffix('.tar.gz')
            html = archive.extractfile(release + '/public/index.html').read().decode('utf-8')
            self.assertIn(fixture_module.ORIGIN + '/assets/index-abcd1234.js', html)
            source = json.load(archive.extractfile(release + '/SOURCE.json'))
            self.assertIs(source['frontend_rebuilt_during_packaging'], False)
            self.assertIs(source['backend_binaries_rebuilt_during_packaging'], False)
            backend_raw = archive.extractfile(release + '/BACKEND-BUILD.json').read()
            self.assertEqual(source['backend_build_proof_sha256'], fixture_module.GATE.sha(backend_raw))
            backend = json.loads(backend_raw)
            self.assertEqual(backend['go_tests']['passed'], 1)
            self.assertEqual(set(backend['binaries']), {'blog-server', 'bootstrap-admin', 'devcheck'})
            for name, item in backend['binaries'].items():
                self.assertEqual(fixture_module.GATE.sha(archive.extractfile(release + '/' + name).read()), item['sha256'])
            receipt = json.load(archive.extractfile(release + '/FRONTEND-GATE.json'))
            self.assertEqual(receipt['output_html_sha256'], fixture_module.GATE.sha(html.encode('utf-8')))
            for name, expected in self.fixture.assets.items():
                self.assertEqual(archive.extractfile(release + '/public/' + name).read(), expected)
        self.assertEqual((self.fixture.build / 'index.html').read_bytes(), source_html)

    def test_copied_package_tamper_cannot_be_archived(self):
        result = self.run_packager(tamper=True)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertTrue(self.marker.exists())
        self.assertEqual(list(self.output.glob('*.tar.gz')), [])
        self.assertIn('PACKAGE_ENTRY_NOT_VERIFIED', result.stdout)

    def test_backend_command_failure_cannot_be_archived(self):
        result = self.run_packager(backend_fail=True)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(list(self.output.glob('*.tar.gz')), [])
        failures = list(self.output.glob('*-backend/candidate-failed.json'))
        self.assertEqual(len(failures), 1)
        self.assertIn('BACKEND_COMMAND_FAILED: go-vet', json.loads(failures[0].read_text())['reason'])

    def test_copied_backend_tamper_cannot_be_archived(self):
        result = self.run_packager(backend_tamper=True)
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(list(self.output.glob('*.tar.gz')), [])
        self.assertIn('BACKEND_PACKAGED_BINARY_CHANGED', result.stdout + result.stderr)

    def archive_fixture(self):
        result = self.run_packager()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        release = next(path for path in self.output.glob('yia-blog-*-linux-amd64') if path.is_dir())
        clone = self.fixture.root / 'yia-blog-20300101-000000-linux-amd64'
        shutil.copytree(release, clone)
        return clone

    def test_legacy_checkout_records_only_existing_incremental_migrations(self):
        for name in ('20261214_add_admin_roles.sql', '20261214_merge_admin_roles.sql'):
            (self.repository / 'blog-server/migrations' / name).unlink()
        result = self.run_packager()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        with tarfile.open(next(self.output.glob('*.tar.gz'))) as archive:
            release = archive.getmembers()[0].name
            source = json.load(archive.extractfile(release + '/SOURCE.json'))
            self.assertEqual(source['migration_files'], ['migrations/20260913_initial_schema.sql', 'migrations/README.md'])

    def test_archive_rejects_changed_html_even_with_regenerated_sums(self):
        release = self.archive_fixture()
        (release / 'public/index.html').write_bytes(b'<html>changed after gate</html>')
        files = sorted(path for path in release.rglob('*') if path.is_file() and path.name != 'SHA256SUMS')
        (release / 'SHA256SUMS').write_text(''.join(ARCHIVE.digest(path) + '  ' +
            path.relative_to(release).as_posix() + '\n' for path in files), encoding='utf-8')
        with self.assertRaisesRegex(ValueError, '归档前入口或图标发生变化'):
            ARCHIVE.verified_files(release)

    def test_archive_rechecks_tar_bytes_after_creation(self):
        release = self.archive_fixture()
        original_addfile = tarfile.TarFile.addfile

        def inject_changed_bytes(package, info, fileobj=None):
            if info.name.endswith('/public/index.html'):
                fileobj = io.BytesIO(b'x' * info.size)
            return original_addfile(package, info, fileobj)

        with mock.patch.object(sys, 'argv', ['archive-release.py', str(release)]), \
                mock.patch.object(tarfile.TarFile, 'addfile', inject_changed_bytes):
            with self.assertRaisesRegex(ValueError, '归档内容与已验证发布包不一致'):
                ARCHIVE.main()


if __name__ == '__main__':
    unittest.main()
