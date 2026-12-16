"""运行真实 PowerShell 打包入口，验证缺回执和复制后篡改不能产生归档。"""
import importlib.util
import io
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
        for name in ('build-release.ps1', 'release_gate.py', 'archive-release.py', 'build_frontend_candidate.mjs'):
            shutil.copyfile(HERE / name, deploy / name)
        (self.repository / 'blog-server').mkdir()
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

    def run_packager(self, tamper=False):
        # Only Go and Git are fixture substitutes. Python, the gate, copying,
        # receipts and archive creation run through the actual release scripts.
        wrapper = self.fixture.root / 'run-packager.ps1'
        code = f"""
$ErrorActionPreference = 'Stop'
$taskMockMarker = {quoted(self.marker)}
$taskMockOutput = {quoted(self.output)}
$taskMockTamper = {'$true' if tamper else '$false'}
function global:python {{ & {quoted(sys.executable)} @args; $global:LASTEXITCODE = $LASTEXITCODE }}
function global:git {{
    if ($args -contains 'rev-parse') {{ Write-Output ('1' * 40) }}
    $global:LASTEXITCODE = 0
}}
function global:go {{
    [IO.File]::WriteAllText($taskMockMarker, 'fixture Go invoked')
    $taskPosition = [Array]::IndexOf($args, '-o')
    [IO.File]::WriteAllText($args[$taskPosition + 1], 'fixture Linux binary')
    if ($taskMockTamper) {{
        $taskPublicIndex = Get-ChildItem -LiteralPath $taskMockOutput -Directory -Filter 'yia-blog-*' |
            Where-Object {{ Test-Path -LiteralPath (Join-Path $_.FullName 'public/index.html') }} |
            Select-Object -First 1
        [IO.File]::WriteAllText((Join-Path $taskPublicIndex.FullName 'public/index.html'), '<html>tampered</html>')
    }}
    $global:LASTEXITCODE = 0
}}
& {quoted(self.repository / 'deploy/build-release.ps1')} -OutputRoot {quoted(self.output)} -FrontendBuildDir {quoted(self.fixture.build)} -FrontendBuildProof {quoted(self.fixture.proof_path)} -CdnManifest {quoted(self.fixture.manifest_path)} -CdnAcceptance {quoted(self.fixture.acceptance_path)} -PublicCdnOrigin {quoted(fixture_module.ORIGIN)}
"""
        wrapper.write_text(code, encoding='utf-8-sig')
        return subprocess.run([POWERSHELL, '-NoProfile', '-NonInteractive', '-ExecutionPolicy',
                               'Bypass', '-File', str(wrapper)], cwd=self.repository,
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
