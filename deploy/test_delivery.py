"""只使用本地夹具，不调用外部托管服务。"""
import json
from pathlib import Path
from types import SimpleNamespace
import tempfile
import unittest
from unittest.mock import patch

import delivery as d
import delivery_watch as watch
from test_delivery_automation import Actions
import test_delivery_safety as safety


class DeliveryTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        self.folder = root / 'run'
        self.state = dict(base='a' * 40, head='b' * 40, dirty=False, decision='candidate')
        self.opts = SimpleNamespace(action='prepare', run='run', base='a' * 40, repo=watch.ci.REPOSITORY,
                                    ci_run=71, attempt=1, publish_cdn=True, module_cache=root, transport='queue',
                                    plan=root / 'plan.json', session=root, browser=Path(__file__).resolve(),
                                    playwright=root)
        self.calls = []
        self.api = Actions()
        api = patch.object(watch, 'GitHub', return_value=self.api)
        api.start()
        self.addCleanup(api.stop)
        self.archive = self.folder / 'releases' / (safety.fixtures.NEW + '.tar.gz')
        for key, value in [('RUNS', root), ('command', self.fake), ('git', lambda *_: 'main'),
                           ('inspect_changes', lambda _: self.state)]:
            replace = patch.object(d, key, value)
            replace.start()
            self.addCleanup(replace.stop)

    def fake(self, folder, name, args):
        self.calls.append(name)
        if name == 'candidate':
            safety.candidate(self, folder)
        if name == 'cdn':
            d.save(folder / 'cdn-acceptance.json', {'passed': True})
        if name == 'upload':
            self.assertNotEqual(args[5], folder / 'candidate/cdn-upload')
            self.assertTrue((args[5] / '_headers').is_file())
            (folder / 'upload.log').write_bytes(b'https://abcdef12.yia-static-pilot.pages.dev\n')
        if name == 'package':
            self.archive.parent.mkdir()
            safety.package(self.archive, getattr(self, 'change_source', {}))
            Path(str(self.archive) + '.sha256').write_text(d.digest(self.archive) + '  ' + self.archive.name)
        if name == 'bundle':
            (folder / 'reviewed').mkdir()
            (folder / 'reviewed/source-plan.json').write_bytes(self.opts.plan.read_bytes())
            d.save(folder / 'reviewed/manifest.json', {'test': True})
        if name == 'execute':
            self.assertIn('--execute', args)
            d.save(folder / 'reviewed/execution.json', dict(passed=True, results=[dict(status='RELEASE_ACTIVATED')]))
        if name == 'live':
            (folder / 'live').mkdir()
            d.save(folder / 'live/report.json', dict(passed=True, cacheReuseVerified=True, budget_assessed=True,
                                                     budget_passed=True, measurements_valid=True))

    def ready(self):
        for obj, name in [(d.evidence.cli, 'verify_bundle'), (d.evidence.cli.TRANSPORT, 'session_ready')]:
            stub = patch.object(obj, name)
            stub.start()
            self.addCleanup(stub.stop)
        receipt = d.run(self.opts)
        self.assertEqual(receipt['status'], 'AWAITING_REVIEW')
        self.assertEqual(self.calls, ['candidate', 'upload', 'cdn', 'package'])
        for name in ('ci.json', 'ci-before-upload.json'):
            evidence = json.loads((self.folder / name).read_bytes())
            self.assertEqual(len(evidence['jobs']), 9)
            self.assertTrue(all(row['run_attempt'] == 1 and row['run_id'] == 71 and row['head_sha'] == 'b' * 40
                                and row['app_id'] == watch.ci.ACTIONS_APP for row in evidence['jobs']))
            self.assertEqual((evidence['head'], evidence['run'], evidence['attempt']), ('b' * 40, 71, 1))
        d.save(self.opts.plan, dict(tarball_path=str(self.archive), tarball_sha256=receipt['sha256']))
        self.opts.action = 'render'
        bundle = d.run(self.opts)
        self.assertNotIn('execute', self.calls)
        self.opts.action = 'execute'
        self.opts.approve_sha = receipt['sha256']
        self.opts.approve_manifest = bundle['manifest_sha256']

    def test_classification(self):
        for path in ('blog-server/migrations/x.sql', 'quote-service/main.py', 'unrecognized', 'deploy/ubuntu/x'):
            self.assertEqual(d.classify(path), 'manual_review')
        self.assertEqual(d.classify('deploy/delivery.py'), 'engineering')
        self.assertEqual(d.classify('blog-web/src/main.tsx'), 'application')

    def test_reject_alias_and_ambiguous_origin(self):
        for log in (b'https://main.yia-static-pilot.pages.dev',
                    b'https://abcdef12.yia-static-pilot.pages.dev.other',
                    b'https://abcdef12.yia-static-pilot.pages.dev https://abcdef34.yia-static-pilot.pages.dev'):
            with self.assertRaises(ValueError):
                d.fixed_origin(log)

    def test_dirty_or_engineering_only_stops_early(self):
        for change in (dict(dirty=True), dict(decision='no_deployment'), dict(decision='manual_review')):
            with self.assertRaises(ValueError):
                d.prepare(self.folder, dict(self.state, **change), self.opts)
        self.assertFalse(self.calls)

    def test_wrong_ci_attempt_stops_before_build(self):
        self.opts.attempt = 2
        with self.assertRaisesRegex(ValueError, 'MAIN_RUN_MISMATCH'):
            d.run(self.opts)
        self.assertFalse(self.calls)
        with self.assertRaises(FileExistsError):
            d.run(self.opts)
        self.assertTrue((self.folder / 'prepare-failed.json').exists())

    def test_explicit_run_must_belong_to_current_main_workflow(self):
        self.api.run['path'] = '.github/workflows/other.yml'
        with self.assertRaisesRegex(ValueError, 'RUN_IDENTITY'):
            d.run(self.opts)
        self.assertFalse(self.calls)

    def test_main_drift_after_candidate_stops_before_cdn(self):
        with patch.object(watch, 'main_sha', side_effect=['b' * 40, 'b' * 40, 'c' * 40]), \
                self.assertRaisesRegex(ValueError, 'MAIN_RUN_MISMATCH'):
            d.run(self.opts)
        self.assertEqual(self.calls, ['candidate'])

    def test_rerun_after_candidate_cannot_replace_approved_attempt(self):
        def build(folder, name, args):
            self.fake(folder, name, args)
            if name == 'candidate':
                self.api.run['run_attempt'] += 1
        with patch.object(d, 'command', build), self.assertRaisesRegex(ValueError, 'MAIN_RUN_MISMATCH'):
            d.run(self.opts)
        self.assertEqual(self.calls, ['candidate'])

    def test_archive_drift(self):
        self.ready()
        self.archive.write_bytes(b'changed')
        with self.assertRaisesRegex(ValueError, 'ARCHIVE_CHANGED'):
            d.run(self.opts)
        self.assertNotIn('execute', self.calls)

    def test_wrong_approval(self):
        self.ready()
        self.opts.approve_manifest = '0' * 64
        with self.assertRaisesRegex(ValueError, 'APPROVAL_MISMATCH'):
            d.run(self.opts)
        self.assertNotIn('execute', self.calls)

        self.assertFalse((self.folder / 'execute-started.json').exists())
        self.assertEqual(len(list(self.folder.glob('preflight-rejected-*.json'))), 1)
        self.assertFalse((self.opts.session / 'STOP-SERVER-SESSION').exists())

    def test_untrusted_repo_stops_before_github(self):
        self.opts.repo = 'other/project'
        with self.assertRaisesRegex(ValueError, 'UNTRUSTED_REPOSITORY'):
            d.run(self.opts)
        self.assertFalse(self.api.calls or self.calls)

    def test_wrong_app_or_attempt_stops_before_build(self):
        for obj, key, value in [(self.api.jobs[0], 'run_attempt', 2), (self.api.jobs[0], 'id', 101)]:
            with patch.dict(obj, {key: value}), self.assertRaisesRegex(ValueError, 'JOB_IDENTITY'):
                d.prepare(self.folder, self.state, self.opts)
        self.api.app = 123
        with self.assertRaisesRegex(ValueError, 'CHECK_SOURCE_MISMATCH'):
            d.prepare(self.folder, self.state, self.opts)
        self.assertFalse(self.calls)

    def test_changed_job_at_upload_stops(self):
        def replace(folder, name, args):
            self.fake(folder, name, args)
            self.api.jobs[0].update(id=300, check_run_url=f'https://api.github.com/repos/{self.api.repo}/check-runs/300')
        with patch.object(d, 'command', replace), self.assertRaisesRegex(ValueError, 'CI_JOBS_CHANGED'):
            d.run(self.opts)
        self.assertEqual(self.calls, ['candidate'])

    def test_upload_rejects_extra_missing_changed_and_linked_files(self):
        def corrupt(folder, name, args):
            self.fake(folder, name, args)
            upload = folder / 'candidate/cdn-upload'
            if bad == 'extra':
                (upload / 'extra.txt').write_bytes(b'non-public')
            elif bad == 'missing':
                (upload / '_headers').unlink()
            elif bad == 'link':
                (upload.parent / 'copy').hardlink_to(upload / '_headers')
            elif bad == 'proof':
                (upload.parent / 'cdn-manifest.json').write_bytes((upload.parent / 'cdn-manifest.json').read_bytes() + b' ')
            else:
                (upload / '_headers').write_bytes(b'bad')
        for bad in ('extra', 'missing', 'link', 'proof', 'changed'):
            self.opts.run = bad
            with self.subTest(bad=bad), patch.object(d, 'command', corrupt), self.assertRaises(ValueError):
                d.run(self.opts)
        self.assertEqual(self.calls, ['candidate'] * 5)

    def test_wrong_or_dirty_source_and_other_candidate_never_ready(self):
        for index, change in enumerate([dict(base_commit='c' * 40), dict(source_status=['modified']),
                                        dict(frontend_build_proof_sha256='9' * 64)]):
            self.change_source = change
            self.opts.run = 'wrong' + str(index)
            self.archive = self.folder.parent / self.opts.run / 'releases' / self.archive.name
            with self.subTest(change=change), self.assertRaisesRegex(ValueError, 'RELEASE_SOURCE_IDENTITY'):
                d.run(self.opts)
            self.assertFalse((self.archive.parent.parent / 'prepare.json').exists())

    def test_changed_candidate_blocks_review(self):
        self.ready()
        (self.folder / 'cdn-acceptance.json').write_bytes(b'{}')
        with self.assertRaisesRegex(ValueError, 'CANDIDATE_CHANGED'):
            d.run(self.opts)
        self.assertNotIn('execute', self.calls)

    def test_ci_receipts_must_still_show_nine_successes_before_execution(self):
        self.ready()
        ci = d.P.document(self.folder / 'ci.json')
        ci['jobs'].pop()
        for name in ('ci.json', 'ci-before-upload.json'):
            (self.folder / name).write_text(json.dumps(ci))
        with self.assertRaisesRegex(ValueError, 'ARCHIVE_CI_JOBS'):
            d.run(self.opts)
        self.assertNotIn('execute', self.calls)

    def test_activation_preserved_if_browser_fails(self):
        self.ready()
        def fail(folder, name, args):
            if name == 'live':
                raise RuntimeError()
            self.fake(folder, name, args)
        with patch.object(d, 'command', fail), self.assertRaises(RuntimeError):
            d.run(self.opts)
        self.assertTrue(json.loads((self.folder / 'execute-failed.json').read_bytes())['activated_receipt'])
        with self.assertRaises(FileExistsError):
            d.run(self.opts)

    def test_full_simulation(self):
        self.ready()
        self.assertEqual(d.run(self.opts)['status'], 'LIVE_VERIFIED')
        self.assertEqual(self.calls[-3:], ['bundle', 'execute', 'live'])
