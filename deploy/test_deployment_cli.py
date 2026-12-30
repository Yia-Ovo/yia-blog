"""离线部署/回滚与合成会话合同；不连接 SSH，不运行真实服务命令。"""
import contextlib
import io
import json
from pathlib import Path
import subprocess
import struct
import stat
import tarfile
import tempfile
import time
import unittest
from unittest import mock

import deployment_cli as cli

P, R, T = cli.PLAN, cli.REMOTE, cli.TRANSPORT
NEW = 'yia-blog-20300102-000000-linux-amd64'
OLD = 'yia-blog-20300101-000000-linux-amd64'


def archive_fixture(path, extra=None, changes=None, omitted=()):
    files = {'public/index.html': b'<html>new</html>', 'public/favicon.svg': b'<svg/>',
             'public/assets/app.js': b'fixture javascript'}
    for name in ('blog-server', 'bootstrap-admin', 'devcheck'):
        raw = bytearray(128)
        raw[:7] = b'\x7fELF\x02\x01\x01'
        struct.pack_into('<HH', raw, 16, 2, 62)
        struct.pack_into('<Q', raw, 32, 64)
        struct.pack_into('<HH', raw, 54, 56, 1)
        struct.pack_into('<I', raw, 64, 1)
        files[name] = bytes(raw) + name.encode()
    backend = {'schema': 1, 'status': 'BACKEND_CANDIDATE_BUILT', 'passed': True,
               'configuration': {'target': 'linux/amd64', 'CGO_ENABLED': '0'},
               'binaries': {name: {'target': 'linux/amd64', 'static': True, 'sha256': P.sha(files[name]),
                                  'bytes': len(files[name])} for name in ('blog-server', 'bootstrap-admin', 'devcheck')}}
    frontend = {'schema': 1, 'status': 'RELEASE_GATE_ENTRY_VERIFIED', 'passed': True,
                'output_html_sha256': P.sha(files['public/index.html']), 'favicon_sha256': P.sha(files['public/favicon.svg']),
                'asset_files': {'assets/app.js': {'sha256': P.sha(files['public/assets/app.js']),
                                                'bytes': len(files['public/assets/app.js'])}},
                'manifest_sha256': 'e' * 64, 'cdn_acceptance_sha256': 'f' * 64, 'build_proof_sha256': 'a' * 64}
    files['BACKEND-BUILD.json'] = P.encoded(backend).encode()
    files['FRONTEND-GATE.json'] = P.encoded(frontend).encode()
    source = {'backend_build_proof_sha256': P.sha(files['BACKEND-BUILD.json']),
              'frontend_gate_receipt_sha256': P.sha(files['FRONTEND-GATE.json']),
              'frontend_cdn_manifest_sha256': frontend['manifest_sha256'],
              'frontend_cdn_acceptance_sha256': frontend['cdn_acceptance_sha256'],
              'frontend_build_proof_sha256': frontend['build_proof_sha256']}
    files['SOURCE.json'] = P.encoded(source).encode()
    files.update(changes or {})
    for name in omitted:
        files.pop(name)
    sums = ''.join(P.sha(body) + '  ' + name + '\n' for name, body in sorted(files.items())).encode()
    files['SHA256SUMS'] = sums
    with tarfile.open(path, 'x:gz') as archive:
        directory = tarfile.TarInfo(NEW)
        directory.type = tarfile.DIRTYPE
        archive.addfile(directory)
        for name, body in files.items():
            member = tarfile.TarInfo(NEW + '/' + name)
            member.size = len(body)
            archive.addfile(member, io.BytesIO(body))
        if extra:
            member, body = extra
            archive.addfile(member, io.BytesIO(body) if body else None)
    return files


class DeploymentContractTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix='deployment-contract-')
        self.addCleanup(temporary.cleanup)
        self.run = Path(temporary.name)
        self.archive = self.run / (NEW + '.tar.gz')
        self.files = archive_fixture(self.archive)
        self.plan = {'schema': 1, 'release_name': NEW, 'tarball_path': str(self.archive),
                     'tarball_sha256': P.sha(self.archive.read_bytes()),
                     'tarball_bytes': self.archive.stat().st_size,
                     'binary_sha256': P.sha(self.files['blog-server']), 'index_sha256': P.sha(self.files['public/index.html']),
                     'old_release': '/srv/yia-blog/releases/' + OLD, 'old_binary_sha256': 'a' * 64,
                     'old_index_sha256': 'b' * 64, 'stage_dir': '/root/staging-yia-blog-20300102-000000',
                     'protected_hashes': {'/etc/yia-blog/config.prod.yaml': 'c' * 64,
                                          '/etc/systemd/system/yia-blog.service': 'd' * 64},
                     'baseline_at': time.time(), 'baseline_max_age_seconds': 3600}
        self.plan_path = self.run / 'plan.json'
        self.write_plan()
        self.bundle = self.run / 'reviewed'

    def write_plan(self):
        self.plan_path.write_text(P.encoded(self.plan), encoding='utf-8')

    def render(self, operation='deploy'):
        return cli.render(self.run, self.plan_path, operation, self.bundle)

    def rollback_plan(self):
        self.plan = {'schema': 1, 'source_release': '/srv/yia-blog/releases/' + NEW,
                     'source_binary_sha256': 'a' * 64, 'source_index_sha256': 'b' * 64,
                     'target_release': '/srv/yia-blog/releases/' + OLD,
                     'target_binary_sha256': 'c' * 64, 'target_index_sha256': 'd' * 64,
                     'protected_hashes': self.plan['protected_hashes'], 'baseline_at': time.time(),
                     'baseline_max_age_seconds': 3600}
        self.write_plan()

    def session(self):
        session = self.run / 'synthetic-session'
        session.mkdir()
        for name in ('commands', 'jobs', 'job-results'):
            (session / name).mkdir()
        (session / 'server-session-state.json').write_text(json.dumps({
            'status': 'ready', 'authenticated': True, 'read_only': False, 'password_recorded': False,
            'at': time.time() - 3600, 'host': 'fixture', 'username': 'root'}))
        original = b'{"existing":{"file":"existing.py","sha256":"' + b'a' * 64 + b'","read_only":true}}\n'
        (session / 'approved-actions.json').write_bytes(original)
        return session, original

    def fake_queue(self, session, action):
        original = self.real_queue
        original(session, action)
        job = {'action': action['name'], 'exit_code': 0}
        (session / 'job-results' / action['job_id']).write_text(json.dumps(job))
        body = {'status': action['expected_status'], 'job_id': action['job_id'],
                'plan_sha256': self.manifest['plan_sha256'], 'at': time.time(), 'read_only': action['read_only']}
        record = {'action': action['name'], 'script_sha256': action['sha256'], 'exit_code': 0,
                  'received_at': time.time(), 'read_only': action['read_only'], 'result': body}
        (session / (action['name'] + '-fixture.json')).write_text(json.dumps(record))
        state_path = session / 'server-session-state.json'
        state = json.loads(state_path.read_text())
        state.update(status='ready', read_only=action['read_only'], at=time.time())
        state_path.write_text(json.dumps(state))

    def test_default_render_compiles_and_never_uses_session(self):
        self.manifest = self.render()
        self.assertEqual([a['kind'] for a in self.manifest['actions']], ['baseline', 'backup', 'part', 'assemble', 'switch'])
        self.assertFalse(self.manifest['executed'])
        for action in self.manifest['actions']:
            raw = (self.bundle / action['file']).read_bytes()
            compile(raw, action['file'], 'exec')
            self.assertIn(action['job_id'].encode(), raw)
            self.assertIn(self.manifest['plan_sha256'].encode(), raw)
            self.assertEqual(P.sha(raw), action['sha256'])
            self.assertRegex(action['name'], r'^[a-z0-9-]{1,60}$')
        cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)
        self.assertFalse((self.run / 'synthetic-session').exists())

    def synthetic_parts(self, count):
        original = Path.open
        owner = self
        class Source:
            def __init__(self):
                self.remaining = count
            def __enter__(self):
                return self
            def __exit__(self, *args):
                pass
            def read(self, size):
                owner.assertEqual(size, cli.CHUNK_BYTES)
                self.remaining -= 1
                return b'synthetic small chunk' if self.remaining >= 0 else b''
        def opened(path, *args, **kwargs):
            return Source() if path == self.archive and args == ('rb',) else original(path, *args, **kwargs)
        return mock.patch.object(Path, 'open', opened)

    def test_maximum_part_manifest_renders_and_verifies_with_separate_budgets(self):
        self.plan['tarball_bytes'] = cli.MAX_PARTS * cli.CHUNK_BYTES
        self.write_plan()
        raw = self.plan_path.read_bytes()
        with mock.patch.object(cli, 'input_plan', return_value=(self.plan, raw)), \
                mock.patch.object(P, 'validate'), self.synthetic_parts(cli.MAX_PARTS):
            manifest = self.render()
            self.assertEqual(len(manifest['actions']), cli.MAX_ACTIONS)
            self.assertGreater((self.bundle / 'manifest.json').stat().st_size, cli.MAX_SCRIPT_BYTES)
            self.assertLessEqual((self.bundle / 'manifest.json').stat().st_size, cli.MAX_MANIFEST_BYTES)
            self.assertLessEqual((self.bundle / 'SHA256SUMS').stat().st_size, cli.MAX_SUMS_BYTES)
            self.assertEqual(len((self.bundle / 'SHA256SUMS').read_text().splitlines()), cli.MAX_ACTIONS + 2)
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)
        self.assertTrue(all(len(action['name']) <= 60 for action in manifest['actions']))
        self.assertTrue(all((self.bundle / action['file']).stat().st_size <= cli.MAX_SCRIPT_BYTES
                            for action in manifest['actions']))
        block = b'x' * cli.CHUNK_BYTES
        script = cli.action_script(self.plan, 'deploy', 'part', P.sha(raw), 'fixture-job',
                                   {'kind': 'part', 'index': cli.MAX_PARTS - 1, 'sha256': P.sha(block),
                                    'data': cli.base64.b64encode(block).decode('ascii')})
        self.assertLessEqual(len(script), cli.MAX_SCRIPT_BYTES)
        self.assertLessEqual(cli.MAX_SCRIPT_BYTES, 262144)
        compile(script, 'maximum-part.py', 'exec')

    def test_render_rejects_excess_parts_and_records_failure_without_overwriting(self):
        raw = self.plan_path.read_bytes()
        def action(*args):
            sequence = args[4]
            return {'file': 'synthetic-%05d.py' % sequence}, b'# bounded synthetic action\n'
        with mock.patch.object(cli, 'input_plan', return_value=(self.plan, raw)), \
                mock.patch.object(cli, 'rendered_action', action), self.synthetic_parts(cli.MAX_PARTS + 1):
            with self.assertRaisesRegex(ValueError, 'ARCHIVE_PART_COUNT_LIMIT'):
                self.render()
        self.assertEqual(json.loads((self.bundle / 'render-failed.json').read_text())['status'], 'DEPLOYMENT_RENDER_FAILED')
        self.assertFalse((self.bundle / 'manifest.json').exists())

    def test_bundle_file_types_and_action_count_have_finite_budgets(self):
        manifest = self.render()
        path = self.bundle / 'manifest.json'
        original = path.read_bytes()
        path.write_bytes(b' ' * (cli.MAX_MANIFEST_BYTES + 1))
        with self.assertRaisesRegex(ValueError, 'LOCAL_INPUT_SIZE_OR_HARDLINK'):
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)
        path.write_bytes(original)
        sums = self.bundle / 'SHA256SUMS'
        original_sums = sums.read_bytes()
        sums.write_bytes(b' ' * (cli.MAX_SUMS_BYTES + 1))
        with self.assertRaisesRegex(ValueError, 'LOCAL_INPUT_SIZE_OR_HARDLINK'):
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)
        sums.write_bytes(original_sums)
        sums.write_text(''.join('a' * 64 + '  item-%05d\n' % index for index in range(cli.MAX_ACTIONS + 3)))
        with self.assertRaisesRegex(ValueError, 'BUNDLE_SUMS_COUNT'):
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)
        sums.write_bytes(original_sums)
        for name, limit in (('source-plan.json', cli.MAX_PLAN_BYTES),
                            (manifest['actions'][0]['file'], cli.MAX_SCRIPT_BYTES)):
            bounded = self.bundle / name
            original_file = bounded.read_bytes()
            bounded.write_bytes(b' ' * (limit + 1))
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'LOCAL_INPUT_SIZE_OR_HARDLINK'):
                cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)
            bounded.write_bytes(original_file)
        manifest['actions'] = [manifest['actions'][0]] * (cli.MAX_ACTIONS + 1)
        path.write_text(P.encoded(manifest))
        with self.assertRaisesRegex(ValueError, 'BUNDLE_ACTIONS'):
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)

    def test_render_output_and_failure_evidence_are_not_overwritten(self):
        self.render()
        original = (self.bundle / 'manifest.json').read_bytes()
        with self.assertRaisesRegex(ValueError, 'OUTPUT_EXISTS'):
            self.render()
        self.assertEqual((self.bundle / 'manifest.json').read_bytes(), original)

    def test_strict_plan_rejects_shell_injection_hash_and_traversal(self):
        for key, value in [('release_name', NEW + ';touch /tmp/unsafe'),
                           ('stage_dir', '/root/../etc'), ('old_release', '/srv/yia-blog/releases/../data'),
                           ('binary_sha256', 'not-a-hash')]:
            original = self.plan[key]
            self.plan[key] = value
            self.write_plan()
            with self.subTest(key=key), self.assertRaises(ValueError):
                cli.input_plan(self.run, self.plan_path, 'deploy')
            self.plan[key] = original
        self.plan['unexpected_secret'] = 'fixture private value'
        self.write_plan()
        with self.assertRaisesRegex(ValueError, 'PLAN_FIELDS'):
            cli.input_plan(self.run, self.plan_path, 'deploy')

    def test_plan_archive_sha_and_baseline_age_are_enforced(self):
        self.plan['tarball_sha256'] = '0' * 64
        self.write_plan()
        with self.assertRaisesRegex(ValueError, 'PLAN_ARCHIVE_SHA'):
            self.render()
        self.plan['tarball_sha256'] = P.sha(self.archive.read_bytes())
        self.plan['baseline_at'] = time.time() - 4000
        self.write_plan()
        with self.assertRaisesRegex(ValueError, 'PLAN_BASELINE_EXPIRED'):
            self.render()

    def test_tar_traversal_link_duplicate_and_unlisted_file_rejected(self):
        for index, kind in enumerate(('traversal', 'link', 'duplicate', 'unlisted')):
            path = self.run / ('unsafe-%d.tar.gz' % index)
            name = NEW + '/extra.txt'
            if kind == 'traversal':
                name = NEW + '/../escape.txt'
            if kind == 'duplicate':
                name = NEW + '/blog-server'
            member = tarfile.TarInfo(name)
            body = b'extra'
            member.size = len(body)
            if kind == 'link':
                member.type = tarfile.SYMTYPE
                member.linkname = '/etc/yia-blog/config.prod.yaml'
                body = None
            archive_fixture(path, (member, body))
            with self.subTest(kind=kind), self.assertRaises(ValueError):
                R.archive_manifest(path, NEW)

    def test_new_deploy_archive_requires_three_formal_proofs(self):
        for index, name in enumerate(('FRONTEND-GATE.json', 'BACKEND-BUILD.json', 'SOURCE.json')):
            directory = self.run / ('missing-proof-%d' % index)
            directory.mkdir()
            path = directory / (NEW + '.tar.gz')
            archive_fixture(path, omitted=(name,))
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, 'RELEASE_PROOF_REQUIRED'):
                R.archive_manifest(path, NEW)
            self.plan.update(tarball_path=str(path), tarball_sha256=P.sha(path.read_bytes()), tarball_bytes=path.stat().st_size)
            self.write_plan()
            with self.subTest(cli=name), self.assertRaisesRegex(ValueError, 'RELEASE_PROOF_REQUIRED'):
                cli.input_plan(self.run, self.plan_path, 'deploy')

    def test_recomputed_sums_cannot_replace_binary_html_or_asset_proofs(self):
        for index, (name, code) in enumerate((('blog-server', 'RELEASE_BACKEND_BINARY_MISMATCH'),
                                           ('public/index.html', 'RELEASE_FRONTEND_IDENTITY_MISMATCH'),
                                           ('public/favicon.svg', 'RELEASE_FRONTEND_IDENTITY_MISMATCH'),
                                           ('public/assets/app.js', 'RELEASE_FRONTEND_ASSET_MISMATCH'))):
            path = self.run / ('changed-artifact-%d.tar.gz' % index)
            archive_fixture(path, changes={name: b'changed artifact fixture'})
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, code):
                R.archive_manifest(path, NEW)

    def test_source_proof_bindings_and_backend_target_are_required(self):
        for index, (name, key, value, code) in enumerate((
                ('SOURCE.json', 'frontend_cdn_acceptance_sha256', '0' * 64, 'RELEASE_SOURCE_FRONTEND_MISMATCH'),
                ('SOURCE.json', 'backend_build_proof_sha256', '0' * 64, 'RELEASE_SOURCE_BACKEND_MISMATCH'),
                ('FRONTEND-GATE.json', 'passed', False, 'RELEASE_FRONTEND_PROOF_INVALID'))):
            document = json.loads(self.files[name])
            document[key] = value
            path = self.run / ('changed-proof-%d.tar.gz' % index)
            archive_fixture(path, changes={name: P.encoded(document).encode()})
            with self.subTest(name=name, key=key), self.assertRaisesRegex(ValueError, code):
                R.archive_manifest(path, NEW)
        backend = json.loads(self.files['BACKEND-BUILD.json'])
        backend['configuration']['CGO_ENABLED'] = '1'
        backend_raw = P.encoded(backend).encode()
        source = json.loads(self.files['SOURCE.json'])
        source['backend_build_proof_sha256'] = P.sha(backend_raw)
        path = self.run / 'dynamic-backend.tar.gz'
        archive_fixture(path, changes={'BACKEND-BUILD.json': backend_raw, 'SOURCE.json': P.encoded(source).encode()})
        with self.assertRaisesRegex(ValueError, 'RELEASE_BACKEND_TARGET_MISMATCH'):
            R.archive_manifest(path, NEW)

    def test_metadata_size_total_and_duplicate_keys_are_rejected(self):
        cases = [({'SOURCE.json': b' ' * (R.META_LIMITS['SOURCE.json'] + 1)}, 'RELEASE_METADATA_SIZE'),
                 ({name: b' ' * R.META_LIMITS[name] for name in ('FRONTEND-GATE.json', 'BACKEND-BUILD.json')},
                  'RELEASE_METADATA_TOTAL_SIZE'),
                 ({'FRONTEND-GATE.json': b'{"schema":1,"schema":1}'}, 'RELEASE_METADATA_DUPLICATE_KEY')]
        for index, (changes, code) in enumerate(cases):
            path = self.run / ('bounded-proof-%d.tar.gz' % index)
            archive_fixture(path, changes=changes)
            with self.subTest(code=code), self.assertRaisesRegex(ValueError, code):
                R.archive_manifest(path, NEW)

    def test_static_proof_cannot_override_actual_elf_or_program_header_bounds(self):
        for index, code in enumerate(('RELEASE_BACKEND_EXPECTED_STATIC', 'RELEASE_BACKEND_ELF_HEADERS')):
            raw = bytearray(self.files['blog-server'])
            struct.pack_into('<I' if index == 0 else '<Q', raw, 64 if index == 0 else 32, 2 if index == 0 else 65536)
            backend = json.loads(self.files['BACKEND-BUILD.json'])
            backend['binaries']['blog-server']['sha256'] = P.sha(raw)
            backend_raw = P.encoded(backend).encode()
            source = json.loads(self.files['SOURCE.json'])
            source['backend_build_proof_sha256'] = P.sha(backend_raw)
            path = self.run / ('invalid-elf-%d.tar.gz' % index)
            archive_fixture(path, changes={'blog-server': bytes(raw), 'BACKEND-BUILD.json': backend_raw,
                                          'SOURCE.json': P.encoded(source).encode()})
            with self.subTest(code=code), self.assertRaisesRegex(ValueError, code):
                R.archive_manifest(path, NEW)

    def test_script_tamper_rejected_even_after_regenerating_all_sums(self):
        manifest = self.render()
        action = manifest['actions'][0]
        path = self.bundle / action['file']
        path.write_bytes(path.read_bytes() + b'\n# unauthorized modification\n')
        action['sha256'] = P.sha(path.read_bytes())
        (self.bundle / 'manifest.json').write_text(P.encoded(manifest))
        names = [a['file'] for a in manifest['actions']] + ['source-plan.json', 'manifest.json']
        (self.bundle / 'SHA256SUMS').write_text(''.join(P.sha((self.bundle / n).read_bytes()) + '  ' + n + '\n' for n in names))
        with self.assertRaisesRegex(ValueError, 'BUNDLE_SCRIPT_NOT_FROM_PLAN'):
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)

    def test_source_plan_change_invalidates_rendered_bundle(self):
        self.render()
        self.plan['baseline_at'] += 1
        self.write_plan()
        with self.assertRaisesRegex(ValueError, 'BUNDLE_SOURCE_MISMATCH'):
            cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle)

    def test_explicit_execute_needs_reviewed_bundle_and_online_session(self):
        with self.assertRaisesRegex(ValueError, 'EXPLICIT_EXECUTION'):
            cli.main(['deploy', '--run-dir', str(self.run), '--plan', str(self.plan_path), '--execute'])
        self.render()
        with contextlib.redirect_stdout(io.StringIO()):
            code = cli.main(['deploy', '--run-dir', str(self.run), '--plan', str(self.plan_path), '--execute',
                             '--bundle-dir', str(self.bundle), '--session-dir', str(self.run / 'missing-session')])
        self.assertEqual(code, 1)
        self.assertFalse(json.loads((self.bundle / 'execution.json').read_text())['passed'])

    def test_mock_queue_correlates_exact_jobs_and_preserves_existing_manifest(self):
        self.manifest = self.render()
        session, original = self.session()
        self.real_queue = T.queue_job
        with mock.patch.object(T, 'queue_job', self.fake_queue):
            results = T.execute(self.bundle, self.manifest, session, 1)
        self.assertEqual(len(results), len(self.manifest['actions']))
        self.assertEqual((session / 'approved-actions.json').read_bytes(), original)
        self.assertEqual(len(list((session / 'jobs').glob('*.json'))), len(results))
        self.assertEqual(results[0]['status'], 'BASELINE_VERIFIED')

    def test_stale_result_cannot_replace_fresh_job(self):
        self.manifest = self.render()
        session, _ = self.session()
        self.real_queue = T.queue_job
        action = self.manifest['actions'][0]
        self.fake_queue(session, action)
        record_path = session / (action['name'] + '-fixture.json')
        record = json.loads(record_path.read_text())
        record['received_at'] -= 100
        record_path.write_text(json.dumps(record))
        with self.assertRaisesRegex(ValueError, 'STALE_ACTION_RESULT'):
            T.collect(session, action, self.manifest['plan_sha256'], time.time(), 1)

    def test_ambiguous_or_wrong_job_result_is_rejected(self):
        self.manifest = self.render()
        session, _ = self.session()
        self.real_queue = T.queue_job
        action = self.manifest['actions'][0]
        at = time.time()
        self.fake_queue(session, action)
        original = session / (action['name'] + '-fixture.json')
        (session / (action['name'] + '-duplicate.json')).write_bytes(original.read_bytes())
        with self.assertRaisesRegex(ValueError, 'AMBIGUOUS_ACTION_RESULT'):
            T.collect(session, action, self.manifest['plan_sha256'], at, 1)

    def test_complete_explicit_execute_accepts_baseline_then_write_steps(self):
        self.manifest = self.render()
        session, original = self.session()
        self.real_queue = T.queue_job
        with mock.patch.object(T, 'queue_job', self.fake_queue), contextlib.redirect_stdout(io.StringIO()):
            code = cli.main(['deploy', '--run-dir', str(self.run), '--plan', str(self.plan_path), '--execute',
                             '--bundle-dir', str(self.bundle), '--session-dir', str(session)])
        self.assertEqual(code, 0)
        execution = json.loads((self.bundle / 'execution.json').read_text())
        self.assertTrue(execution['passed'])
        self.assertEqual([r['status'] for r in execution['results']],
                         ['BASELINE_VERIFIED', 'BACKUP_OK', 'PART_OK', 'TARBALL_VERIFIED', 'RELEASE_ACTIVATED'])
        self.assertEqual((session / 'approved-actions.json').read_bytes(), original)

    def test_wrong_action_readonly_or_job_identity_cannot_match_detail(self):
        self.manifest = self.render()
        session, _ = self.session()
        self.real_queue = T.queue_job
        action = self.manifest['actions'][0]
        queued = time.time()
        self.fake_queue(session, action)
        path = session / (action['name'] + '-fixture.json')
        record = json.loads(path.read_text())
        record['read_only'] = False
        path.write_text(json.dumps(record))
        with self.assertRaisesRegex(ValueError, 'ACTION_DETAIL_IDENTITY'):
            T.collect(session, action, self.manifest['plan_sha256'], queued, 1)
        record['read_only'] = True
        record['result']['read_only'] = False
        path.write_text(json.dumps(record))
        with self.assertRaisesRegex(ValueError, 'ACTION_OUTPUT_READONLY_MISMATCH'):
            T.collect(session, action, self.manifest['plan_sha256'], queued, 1)
        record['result']['read_only'] = True
        record['result']['job_id'] = 'wrong-job'
        path.write_text(json.dumps(record))
        with self.assertRaisesRegex(TimeoutError, 'ACTION_RESULT_TIMEOUT'):
            T.collect(session, action, self.manifest['plan_sha256'], queued, 0.01)

    def test_independent_rollback_is_rendered_with_source_target_hashes(self):
        self.rollback_plan()
        patcher = mock.patch.object(R, 'archive_manifest', side_effect=AssertionError('rollback does not inspect historic tarballs'))
        patcher.start()
        self.addCleanup(patcher.stop)
        manifest = self.render('rollback')
        self.assertEqual([a['kind'] for a in manifest['actions']], ['baseline', 'rollback'])
        self.assertTrue(all(len(a['name']) <= 60 for a in manifest['actions']))
        script = (self.bundle / manifest['actions'][1]['file']).read_text(encoding='utf-8')
        self.assertIn(self.plan['source_release'], script)
        self.assertIn(self.plan['target_release'], script)
        cli.verify_bundle(self.run, self.plan_path, 'rollback', self.bundle)

    def runtime_fixture(self):
        root = self.run / 'remote/srv/yia-blog'
        root.mkdir(parents=True)
        old = root / 'releases' / OLD
        new = root / 'releases' / NEW
        for target, name in ((old, 'old'), (new, 'new')):
            (target / 'public').mkdir(parents=True)
            (target / 'blog-server').write_text(name + ' fixture binary')
            (target / 'public/index.html').write_text(name + ' fixture HTML')
        self.plan.update(old_binary_sha256=R.digest(old / 'blog-server'), old_index_sha256=R.digest(old / 'public/index.html'),
                         binary_sha256=R.digest(new / 'blog-server'), index_sha256=R.digest(new / 'public/index.html'))
        held = {'value': False}
        @contextlib.contextmanager
        def lock():
            held['value'] = True
            try:
                yield
            finally:
                held['value'] = False
        def mapping(path):
            return self.run / 'remote' / str(path).lstrip('/')
        return root, old, new, held, lock, mapping

    def test_switch_failure_rolls_back_inside_same_lock(self):
        root, old, new, held, lock, mapping = self.runtime_fixture()
        uploaded = mapping('/root/' + NEW + '.tar.gz')
        uploaded.parent.mkdir(parents=True)
        uploaded.write_bytes(self.archive.read_bytes())
        self.plan['tarball_sha256'] = R.digest(uploaded)
        links = []
        def linked(target):
            self.assertTrue(held['value'])
            links.append(target)
        def health(target, *unused):
            self.assertTrue(held['value'])
            if target == new:
                raise ValueError('HEALTH_FAILED')
        with mock.patch.object(R, 'ROOT', root), mock.patch.object(R, 'locked', lock), \
                mock.patch.object(R, 'server_path', mapping), mock.patch.object(R, 'baseline'), \
                mock.patch.object(R, 'checked_backup'), mock.patch.object(R, 'unpack', return_value=new), \
                mock.patch.object(R, 'atomic_link', linked), mock.patch.object(R, 'service'), mock.patch.object(R, 'health', health):
            with self.assertRaisesRegex(ValueError, 'DEPLOY_ROLLED_BACK'):
                R.switch(self.plan, 'a' * 64)
        self.assertEqual(links, [new, old])
        self.assertTrue((old / 'blog-server').exists())
        self.assertTrue((new / 'blog-server').exists())

    def test_failed_independent_rollback_restores_bound_source_without_deleting_data(self):
        root, old, new, held, lock, mapping = self.runtime_fixture()
        rollback = {'source_release': '/srv/yia-blog/releases/' + NEW, 'target_release': '/srv/yia-blog/releases/' + OLD,
                    'source_binary_sha256': R.digest(new / 'blog-server'), 'source_index_sha256': R.digest(new / 'public/index.html'),
                    'target_binary_sha256': R.digest(old / 'blog-server'), 'target_index_sha256': R.digest(old / 'public/index.html')}
        links = []
        def linked(target):
            self.assertTrue(held['value'])
            links.append(target)
        def health(target, *unused):
            self.assertTrue(held['value'])
            if target == old:
                raise ValueError('HEALTH_FAILED')
        with mock.patch.object(R, 'ROOT', root), mock.patch.object(R, 'locked', lock), \
                mock.patch.object(R, 'server_path', mapping), mock.patch.object(R, 'baseline'), \
                mock.patch.object(R, 'atomic_link', linked), mock.patch.object(R, 'service'), mock.patch.object(R, 'health', health):
            with self.assertRaisesRegex(ValueError, 'ROLLBACK_FAILED_SOURCE_RESTORED'):
                R.rollback(rollback)
        self.assertEqual(links, [old, new])
        self.assertTrue((old / 'public/index.html').exists() and (new / 'public/index.html').exists())

    def test_remote_failure_output_does_not_copy_secret_diagnostic(self):
        output = io.StringIO()
        with mock.patch.object(R, 'locked', contextlib.nullcontext), \
                mock.patch.object(R, 'baseline', side_effect=ValueError('fixture-sensitive-value')), \
                contextlib.redirect_stdout(output):
            self.assertEqual(R.run_action(self.plan, 'deploy', 'baseline', 'a' * 64, 'fixture-job'), 1)
        self.assertNotIn('fixture-sensitive-value', output.getvalue())
        self.assertEqual(json.loads(output.getvalue())['status'], 'ACTION_FAILED')

    def test_remote_success_and_failure_match_helper_readonly_contract(self):
        for action in ('baseline', 'backup', 'part', 'assemble', 'switch', 'rollback'):
            for failed in (False, True):
                output = io.StringIO()
                target = {'baseline': 'baseline', 'backup': 'backup', 'part': 'upload',
                          'assemble': 'upload', 'switch': 'switch', 'rollback': 'rollback'}[action]
                with self.subTest(action=action, failed=failed), \
                        mock.patch.object(R, 'locked', contextlib.nullcontext), \
                        mock.patch.object(R, target, side_effect=ValueError('FIXTURE_FAILED') if failed else None,
                                          return_value={'status': 'FIXTURE_OK'}), contextlib.redirect_stdout(output):
                    code = R.run_action(self.plan, 'deploy', action, 'a' * 64, 'fixture-job')
                    body = json.loads(output.getvalue())
                    self.assertIs(body.get('read_only'), action == 'baseline')
                    self.assertEqual(code, int(failed))
                    self.assertEqual((body['job_id'], body['plan_sha256']), ('fixture-job', 'a' * 64))

    def test_generated_script_runtime_emits_helper_compatible_baseline(self):
        manifest = self.render()
        action = manifest['actions'][0]
        namespace = {'__name__': 'synthetic_script'}
        exec(compile((self.bundle / action['file']).read_bytes(), action['file'], 'exec'), namespace)
        namespace.update(locked=contextlib.nullcontext, baseline=lambda *args: None)
        with contextlib.redirect_stdout(io.StringIO()) as output:
            self.assertEqual(namespace['run_action'](self.plan, 'deploy', 'baseline', manifest['plan_sha256'], action['job_id']), 0)
        body = json.loads(output.getvalue())
        self.assertIs(body['read_only'], True)
        self.assertEqual((body['job_id'], body['plan_sha256']), (action['job_id'], manifest['plan_sha256']))

    def test_atomic_queue_never_publishes_partial_or_overwrites_existing_job(self):
        session, _ = self.session()
        action = self.render()['actions'][0]
        link = T.os.link
        def publish(temporary, destination):
            self.assertFalse(list((session / 'jobs').glob('*.json')))
            self.assertEqual(json.loads(temporary.read_text()), {'action': action['name']})
            link(temporary, destination)
        with mock.patch.object(T.os, 'link', publish):
            T.queue_job(session, action)
        path = session / 'jobs' / action['job_id']
        original = path.read_bytes()
        with self.assertRaises(FileExistsError):
            T.queue_job(session, action)
        self.assertEqual(path.read_bytes(), original)
        self.assertFalse(list((session / 'jobs').glob('*.tmp')))

    def test_real_baseline_rejects_age_current_binary_index_and_protected_drift(self):
        root, old, new, _, _, mapping = self.runtime_fixture()
        for path in self.plan['protected_hashes']:
            target = mapping(path)
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(b'protected fixture')
            self.plan['protected_hashes'][path] = R.digest(target)
        with mock.patch.object(R, 'ROOT', root), mock.patch.object(R, 'server_path', mapping), \
                mock.patch.object(Path, 'is_symlink', return_value=True), mock.patch.object(Path, 'resolve', return_value=old) as resolve:
            R.baseline(self.plan, 'deploy')
            resolve.return_value = new
            with self.assertRaisesRegex(ValueError, 'BASELINE_DRIFT'):
                R.baseline(self.plan, 'deploy')
            resolve.return_value = old
            self.plan['baseline_at'] -= 4000
            with self.assertRaisesRegex(ValueError, 'BASELINE_EXPIRED'):
                R.baseline(self.plan, 'deploy')
            self.plan['baseline_at'] = time.time()
            for target, code in ((old / 'blog-server', 'BASELINE_BINARY_DRIFT'),
                                 (old / 'public/index.html', 'BASELINE_INDEX_DRIFT'),
                                 (mapping('/etc/yia-blog/config.prod.yaml'), 'PROTECTED_FILE_DRIFT')):
                original = target.read_bytes()
                target.write_bytes(b'drift fixture')
                with self.subTest(code=code), self.assertRaisesRegex(ValueError, code):
                    R.baseline(self.plan, 'deploy')
                target.write_bytes(original)

    def test_optional_protected_files_may_be_absent_but_present_files_must_be_declared(self):
        root, old, _, _, _, mapping = self.runtime_fixture()
        for path in self.plan['protected_hashes']:
            target = mapping(path)
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(b'protected fixture')
            self.plan['protected_hashes'][path] = R.digest(target)
        with mock.patch.object(R, 'ROOT', root), mock.patch.object(R, 'server_path', mapping), \
                mock.patch.object(Path, 'is_symlink', return_value=True), mock.patch.object(Path, 'resolve', return_value=old):
            R.baseline(self.plan, 'deploy')
            for path in R.OPTIONAL_PROTECTED:
                target = mapping(path)
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(b'optional fixture')
                with self.subTest(path=path), self.assertRaisesRegex(ValueError, 'PROTECTED_OPTIONAL_FILE_UNDECLARED'):
                    R.baseline(self.plan, 'deploy')
                self.plan['protected_hashes'][path] = R.digest(target)
                R.baseline(self.plan, 'deploy')
                target.write_bytes(b'changed optional fixture')
                with self.subTest(drift=path), self.assertRaisesRegex(ValueError, 'PROTECTED_FILE_DRIFT'):
                    R.baseline(self.plan, 'deploy')
                target.write_bytes(b'optional fixture')

    def test_optional_protected_links_and_special_files_are_rejected_without_reading(self):
        root, old, _, _, _, mapping = self.runtime_fixture()
        original = Path.lstat
        for path in self.plan['protected_hashes']:
            target = mapping(path)
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(b'protected fixture')
            self.plan['protected_hashes'][path] = R.digest(target)
        for path in R.OPTIONAL_PROTECTED:
            target = mapping(path)
            self.plan['protected_hashes'][path] = 'e' * 64
            for mode, code in ((stat.S_IFLNK, 'REMOTE_LINK_REJECTED'), (stat.S_IFIFO, 'REMOTE_INPUT_TYPE')):
                def lstat(candidate):
                    return type('SyntheticStat', (), {'st_mode': mode})() if candidate == target else original(candidate)
                with self.subTest(path=path, mode=mode), mock.patch.object(R, 'ROOT', root), \
                        mock.patch.object(R, 'server_path', mapping), mock.patch.object(Path, 'is_symlink', return_value=True), \
                        mock.patch.object(Path, 'resolve', return_value=old), mock.patch.object(Path, 'lstat', lstat), \
                        self.assertRaisesRegex(ValueError, code):
                    R.baseline(self.plan, 'deploy')
            del self.plan['protected_hashes'][path]

    def test_backup_releases_lock_then_relocks_and_binds_fresh_receipt(self):
        _, _, _, held, lock, mapping = self.runtime_fixture()
        backups = self.run / 'backups'
        backups.mkdir()
        events = []
        def baseline(*args):
            self.assertTrue(held['value'])
            events.append('locked-baseline')
        def service(*args, **kwargs):
            self.assertFalse(held['value'])
            self.assertEqual(args, ('start', 'yia-blog-backup.service'))
            events.append('unlocked-backup')
            fresh = backups / 'fixture-backup'
            fresh.mkdir()
            (fresh / 'success.json').write_text('{"status":"BACKUP_OK"}')
        with mock.patch.object(R, 'BACKUPS', backups), mock.patch.object(R, 'locked', lock), \
                mock.patch.object(R, 'baseline', baseline), mock.patch.object(R, 'service', service), \
                mock.patch.object(R, 'server_path', mapping):
            self.assertEqual(R.backup(self.plan, 'e' * 64)['status'], 'BACKUP_OK')
            self.assertEqual(events, ['locked-baseline', 'unlocked-backup', 'locked-baseline'])
            R.checked_backup(self.plan, 'e' * 64)
            with self.assertRaisesRegex(ValueError, 'BACKUP_RECEIPT_INVALID'):
                R.checked_backup(self.plan, 'f' * 64)
            receipt = mapping(self.plan['stage_dir']) / 'backup-receipt.json'
            value = json.loads(receipt.read_text())
            value['at'] -= 4000
            receipt.write_text(json.dumps(value))
            with self.assertRaisesRegex(ValueError, 'BACKUP_RECEIPT_INVALID'):
                R.checked_backup(self.plan, 'e' * 64)
            value['at'] = time.time()
            receipt.write_text(json.dumps(value))
            (backups / 'fixture-backup/success.json').write_text('{"status":"BACKUP_FAILED"}')
            with self.assertRaisesRegex(ValueError, 'BACKUP_RECEIPT_DRIFT'):
                R.checked_backup(self.plan, 'e' * 64)

    def test_actual_unpack_checks_bytes_and_refuses_existing_target(self):
        root = self.run / 'unpack-root'
        (root / 'releases').mkdir(parents=True)
        with mock.patch.object(R, 'ROOT', root):
            target = R.unpack(self.archive, NEW)
            for name, body in self.files.items():
                self.assertEqual((target / name).read_bytes(), body)
            with self.assertRaisesRegex(ValueError, 'TARGET_ALREADY_EXISTS'):
                R.unpack(self.archive, NEW)

    def test_switch_rechecks_before_atomic_link_and_preserves_current_on_drift(self):
        root, old, new, _, lock, mapping = self.runtime_fixture()
        uploaded = mapping('/root/' + NEW + '.tar.gz')
        uploaded.parent.mkdir(parents=True)
        uploaded.write_bytes(self.archive.read_bytes())
        for code in ('PROTECTED_FILE_DRIFT', 'BACKUP_RECEIPT_DRIFT', 'TARBALL_SHA_MISMATCH'):
            baseline = [None, ValueError(code)] if code == 'PROTECTED_FILE_DRIFT' else [None, None]
            receipt = [None, ValueError(code)] if code == 'BACKUP_RECEIPT_DRIFT' else [None, None]
            def retained(*args):
                if code == 'TARBALL_SHA_MISMATCH':
                    uploaded.write_bytes(b'changed archive fixture')
            with self.subTest(code=code), mock.patch.object(R, 'ROOT', root), mock.patch.object(R, 'locked', lock), \
                    mock.patch.object(R, 'server_path', mapping), mock.patch.object(R, 'baseline', side_effect=baseline), \
                    mock.patch.object(R, 'checked_backup', side_effect=receipt), mock.patch.object(R, 'unpack', return_value=new), \
                    mock.patch.object(R, 'retain_assets', retained), mock.patch.object(R, 'atomic_link') as linked, \
                    mock.patch.object(R, 'service') as service, self.assertRaisesRegex(ValueError, code):
                R.switch(self.plan, 'a' * 64)
            linked.assert_not_called()
            service.assert_not_called()
            self.assertTrue((old / 'blog-server').exists())


if __name__ == '__main__':
    unittest.main()
