"""离线联调。真实渲染及队列进程，GitHub、身份验证、SSH 和浏览器使用合成实现。"""
from concurrent.futures import ThreadPoolExecutor
import contextlib
import io
import json
from pathlib import Path
from types import SimpleNamespace
import subprocess
import tempfile
import threading
import time
import unittest
from unittest.mock import Mock, patch

import delivery as cd
import delivery_session as session
import delivery_watch as watch
import test_deployment_cli as fixtures

BASE, HEAD = 'a' * 40, 'b' * 40


class Actions:
    repo = watch.ci.REPOSITORY

    def __init__(self):
        self.run = dict(id=71, name='Release safeguards', event='push', head_branch='main', head_sha=HEAD,
                        path=watch.WORKFLOW, repository={'full_name': self.repo}, run_attempt=1,
                        status='completed', conclusion='success')
        self.jobs = [dict(id=i, run_id=71, head_sha=HEAD, name=name, status='completed', conclusion='success',
                          run_attempt=1, workflow_name=self.run['name'],
                          check_run_url=f'https://api.github.com/repos/{self.repo}/check-runs/{i}')
                     for i, name in enumerate(watch.ci.CHECKS, 100)]
        self.app = watch.ci.ACTIONS_APP
        self.files = [dict(filename='blog-server/main.go', status='modified')]
        self.calls = []

    def __call__(self, path):
        self.calls.append(path)
        if path == 'git/ref/heads/main':
            return {'ref': 'refs/heads/main', 'object': dict(type='commit', sha=HEAD)}
        if path.startswith('actions/workflows/release-guards.yml/runs?'):
            return dict(total_count=1, workflow_runs=[self.run])
        if path == 'actions/runs/71/attempts/1/jobs?per_page=100':
            return dict(total_count=len(self.jobs), jobs=self.jobs)
        if path.startswith('check-runs/'):
            return dict(next(j for j in self.jobs if j['id'] == int(path.split('/')[-1])), app={'id': self.app})
        if path.startswith('compare/'):
            return dict(status='ahead', merge_base_commit={'sha': BASE}, files=self.files)
        raise AssertionError(path)


class WatchTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.out = Path(temp.name)
        self.api = Actions()

    def test_staged_change_reversed_in_worktree_is_still_dirty(self):
        def git(*args):
            if args[0] == 'rev-parse':
                return HEAD
            if args[0] == 'diff' and ('--cached' in args or HEAD not in args):
                return 'blog-server/config/file.go\0'
            return ''
        with patch.object(cd, 'git', git):
            result = cd.inspect_changes(BASE)
        self.assertTrue(result['dirty'])
        self.assertEqual(result['changes'], {'manual_review': 1})

    def test_event_dedup_and_rename(self):
        self.api.files = [dict(filename='README.md', status='renamed', previous_filename='blog-web/src/a.ts')]
        event = watch.poll(self.api, BASE, self.out)
        self.assertEqual(event['decision'], 'candidate')
        self.assertEqual(event, watch.poll(self.api, BASE, self.out))
        self.assertEqual(len(list(self.out.iterdir())), 1)
        self.assertEqual(sum('jobs?' in path for path in self.api.calls), 1)

    def test_pending_and_failed_do_not_build(self):
        self.api.run['status'] = 'queued'
        self.assertEqual(watch.poll(self.api, BASE, self.out)['decision'], 'pending')
        self.api.run['status'] = 'completed'
        self.api.jobs.pop()
        self.assertEqual(watch.poll(self.api, BASE, self.out)['decision'], 'ci_blocked')
        self.assertFalse(any(path.startswith('compare/') for path in self.api.calls))

    def test_identity_and_stale_jobs(self):
        self.api.run['event'] = 'pull_request'
        with self.assertRaisesRegex(ValueError, 'RUN_IDENTITY'):
            watch.poll(self.api, BASE, self.out)
        self.api.run['event'] = 'push'
        self.api.jobs[0]['head_sha'] = BASE
        with self.assertRaisesRegex(ValueError, 'JOB_IDENTITY'):
            watch.poll(self.api, BASE, self.out)

    def test_drift_during_poll_is_not_recorded(self):
        with patch.object(watch, 'main_sha', side_effect=[HEAD, BASE]), self.assertRaisesRegex(ValueError, 'MAIN_CHANGED'):
            watch.poll(self.api, BASE, self.out)
        self.assertFalse(list(self.out.iterdir()))

    def test_manual_and_engineering_only(self):
        for path, expected in [('deploy/delivery.py', 'no_deployment'), ('quote-service/x', 'manual_review')]:
            self.api.files[0]['filename'] = path
            self.assertEqual(watch.impact(self.api, BASE, HEAD), expected)
        self.api.files *= 300
        self.assertEqual(watch.impact(self.api, BASE, HEAD), 'manual_review')

    def test_pinned_one_shot_only(self):
        event = watch.poll(self.api, BASE, self.out)
        opts = SimpleNamespace(prepare_head=BASE, publish_cdn=True, module_cache=self.out, repo=self.api.repo,
                               run='fixture', base=BASE, public=True)
        with patch.object(cd, 'run') as run:
            self.assertIsNone(watch.trigger(dict(head=BASE, decision='up_to_date'), opts))
            with self.assertRaisesRegex(ValueError, 'UNAPPROVED_MAIN'):
                watch.trigger(event, opts)
            opts.prepare_head = HEAD
            opts.publish_cdn = False
            with self.assertRaisesRegex(ValueError, 'NOT_AUTHORIZED'):
                watch.trigger(event, opts)
            run.assert_not_called()
            opts.publish_cdn = True
            watch.trigger(event, opts)
            self.assertEqual(run.call_args.args[0].expected_head, HEAD)
            self.assertEqual(run.call_args.args[0].action, 'prepare')

    def test_public_discovery_requires_current_ci(self):
        opts = SimpleNamespace(ci_run=None, repo=self.api.repo, public=True)
        with patch.object(watch, 'GitHub', return_value=self.api):
            cd.verify_ci(self.out, dict(head=HEAD), opts)
            self.assertEqual((opts.ci_run, opts.attempt), (71, 1))
            self.api.jobs[0]['conclusion'] = 'skipped'
            with self.assertRaisesRegex(ValueError, 'CI_UNCONFIRMED'):
                cd.verify_ci(self.out, dict(head=HEAD), opts)


class SessionTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        self.folder = root / 'fixture'
        for item in (patch.object(cd, 'RUNS', root), patch.object(cd, 'clean'), patch.object(cd.evidence, 'verify_archive')):
            item.start()
            self.addCleanup(item.stop)
        self.archive = self.folder / 'releases' / (fixtures.NEW + '.tar.gz')
        self.archive.parent.mkdir(parents=True)
        self.files = fixtures.archive_fixture(self.archive)
        self.sha = cd.digest(self.archive)
        cd.save(self.folder / 'prepare.json', dict(status='AWAITING_REVIEW', archive=self.archive.name,
                                                  sha256=self.sha, source={'head': HEAD}))
        self.body = dict(status='BASELINE_CAPTURED', challenge='fixture', at=time.time(), read_only=True,
                         old_release='/srv/yia-blog/releases/' + fixtures.OLD, old_binary_sha256='c' * 64,
                         old_index_sha256='d' * 64, pid=22, services_active=True,
                         protected_hashes={p: 'a' * 64 for p in (*session.probe.REQUIRED, session.probe.NGINX[0])},
                         nginx=dict(real_ip=True, upgrade=False, buffering_off=True),
                         free={p: 1 << 30 for p in ('/root', '/srv/yia-blog', '/var/backups/yia-blog')})

    def test_never_executes_unpinned_source(self):
        path = self.folder / 'server-login.py'
        path.write_text('raise RuntimeError("unexpected")')
        with self.assertRaisesRegex(ValueError, 'HELPER_DIGEST_MISMATCH'):
            session.load_helper(path, 'a' * 64)

    def test_probe_fingerprint_and_host_key_check(self):
        self.assertEqual(session.probe.fingerprint(self.archive), self.sha)
        helper = SimpleNamespace(HOST='fixture', KNOWN_HOSTS='fixture',
                                 paramiko=SimpleNamespace(HostKeys=lambda _: {}))
        with patch.object(session, 'helper_source', return_value=helper), self.assertRaisesRegex(ValueError, 'UNKNOWN_HOST_KEY'):
            session.load_helper(None, None)

    def test_archive_derived_plan(self):
        plan = session.build_plan(self.folder, self.body, 'fixture', self.body['at'])
        self.assertEqual(plan['binary_sha256'], session.P.sha(self.files['blog-server']))
        self.assertEqual(plan['index_sha256'], session.P.sha(self.files['public/index.html']))
        self.assertEqual(plan['tarball_sha256'], self.sha)
        self.assertEqual(plan['stage_dir'], '/root/staging-yia-blog-20300102-000000')

    def test_probe_and_locked_baseline_protect_the_same_optional_files(self):
        expected = set(session.probe.OPTIONAL + session.probe.NGINX)
        self.assertTrue({'/etc/yia-blog/quote-service.env',
                         '/etc/systemd/system/yia-blog.service.d/92-quote-provider.conf'} <= expected)
        self.assertEqual(set(session.cli.REMOTE.OPTIONAL_PROTECTED), expected)
        self.body['protected_hashes'].update(dict.fromkeys(expected, 'f' * 64))
        plan = session.build_plan(self.folder, self.body, 'fixture', self.body['at'])
        self.assertEqual(set(plan['protected_hashes']), set(session.probe.REQUIRED) | expected)

    def test_bad_probe_never_creates_plan(self):
        for change in (dict(at=time.time()-300), dict(challenge='bad'), dict(read_only=False),
                       dict(services_active=False), dict(pid=0), dict(protected_hashes={}),
                       dict(free={}), dict(old_release='/tmp/other'), dict(nginx={}), dict(extra='forbidden')):
            with self.subTest(change=change), self.assertRaises(ValueError):
                session.build_plan(self.folder, dict(self.body, **change), 'fixture', time.time())
        self.assertFalse((self.folder / 'plan.json').exists())

    def test_no_approval_no_action(self):
        root = self.folder / 'session'
        for child in ('jobs', 'job-results'):
            (root / child).mkdir(parents=True)
        cd.save(root / 'jobs/a.json', {'action': 'baseline'})
        cd.save(self.folder / 'authorization.json', {'sha256': 'wrong'})
        helper = Mock(ROOT=root)
        with self.assertRaisesRegex(ValueError, 'APPROVAL_MISMATCH'):
            session.serve_jobs(helper, self.folder, {'baseline_at': time.time()},
                               {'actions': [{'job_id': 'a.json', 'name': 'baseline'}]}, {'sha256': self.sha})
        helper.action.assert_not_called()

    def test_login_render_queue_activation_and_close(self):
        self.simulate()

    def test_interrupt_login_review_resume_and_single_switch(self):
        self.simulate(failure='interrupt')
        report = session.P.document(self.folder / 'reviewed/execution.json')
        self.assertEqual(report['code'], 'STREAM_CONNECTION_LOST')
        self.assertEqual(len(report['results']), 2)
        with patch.object(session.P.time, 'time', return_value=time.time() + 2000), self.assertRaisesRegex(
                ValueError, 'PLAN_BASELINE_EXPIRED'):
            cd.recovery.previous(self.folder, 'initial')
        self.simulate(attempt='retry', resume=True)
        with self.assertRaisesRegex(ValueError, 'ATTEMPT_NOT_RECOVERABLE'):
            cd.recovery.previous(self.folder, 'initial')
        self.assertEqual(session.P.document(self.folder / 'reviewed/execution.json'), report)

    def test_wrong_approval_then_new_login_without_reusing_approval(self):
        self.simulate(failure='approval')
        self.simulate(attempt='fresh')

    def test_missing_browser_closes_without_queuing(self):
        self.simulate(failure='browser')
        self.assertFalse(list((self.folder / 'session/jobs').iterdir()))

    def simulate(self, attempt='initial', failure=None, resume=False):
        folder = self.folder if attempt == 'initial' else self.folder / 'attempts' / attempt
        helper = SimpleNamespace(MESSAGES={}, CLIENT=Mock(), client_alive=lambda _: True,
                                 page=lambda: '<main>云数据库只读导出<form method="post">')
        order = []
        rendered = threading.Event()
        def record(status, **fields):
            session.cli.TRANSPORT.atomic_manifest(helper.ROOT / 'server-session-state.json',
                json.dumps(dict(status=status, password_recorded=False, **fields)).encode())
        helper.record = record

        def step(name):
            manifest = session.P.document(folder / 'reviewed/manifest.json')
            item = next(a for a in manifest['actions'] if a['name'] == name)
            order.append(item['kind'])
            return dict(job_id=item['job_id'], plan_sha256=manifest['plan_sha256'],
                        read_only=item['read_only'], status=item['expected_status'])

        def action(client, name):
            if name == session.PROBE_NAME:
                self.assertNotIn('数据库', helper.page())
                raw = helper.SCRIPT.read_bytes()
                compile(raw, 'probe', 'exec')
                self.assertNotIn(b'cloud-db-probe', raw)
                body = dict(self.body, challenge='fixture', at=time.time())
                if resume:
                    self.assertIn(b"body['partial'] = partial_state", raw)
                    body['partial'] = dict(offset=78, prefix=session.P.sha(self.archive.read_bytes()[:78]),
                                           plan_sha256=cd.digest(self.folder / 'plan.json'))
                sha = helper.SCRIPT_SHA
            else:
                body = step(name)
                sha = session.P.document(helper.ROOT / 'approved-actions.json')[name]['sha256']
            cd.save(helper.ROOT / (name + '-detail.json'), dict(action=name, script_sha256=sha,
                    read_only=body['read_only'], exit_code=0, received_at=time.time(), result=body))
            helper.record('ready', authenticated=True)
            return 0
        helper.action = action

        def stream(client, name, script, sha):
            info = session.SFTP.request(script, name, sha)
            body = step(name)
            self.assertEqual(info['resume'], resume)
            if failure == 'interrupt':
                raise ConnectionError('private diagnostics')
            offset = 78 if resume else 0
            return json.dumps(dict(body, offset=offset, sent_bytes=info['size'] - offset, elapsed_ms=10)).encode(), 0

        real_command = cd.command
        def command(target, name, args):
            if name != 'live':
                return real_command(target, name, args)
            (folder / 'live').mkdir()
            cd.save(folder / 'live/report.json', dict(passed=True, measurements_valid=True,
                                                     cacheReuseVerified=True, budget_assessed=True, budget_passed=True))
        def worker(*args):
            rendered.set()
            return serve(*args)
        serve = session.serve_jobs
        opts = SimpleNamespace(run='fixture', action='login', helper=None, helper_sha=None,
                               attempt_id=attempt, recover_from='initial' if attempt != 'initial' else None)
        with patch.object(session, 'load_helper', return_value=helper), \
                patch.object(session, 'sign_in', lambda h: h.preflight(h.CLIENT)), \
                patch.object(session.secrets, 'token_hex', return_value='fixture'), \
                patch.object(session, 'serve_jobs', worker), patch.object(cd, 'command', command), \
                patch.object(session.SFTP, 'run_reviewed', stream), contextlib.redirect_stdout(io.StringIO()), \
                ThreadPoolExecutor(max_workers=1) as pool:
            future = pool.submit(cd.run, opts)
            try:
                if not rendered.wait(15):
                    future.result(timeout=1)
                    self.fail('Missing review')
                self.assertFalse(order)
                receipt = session.P.document(folder / 'render.json')
                approve = SimpleNamespace(action='execute', run='fixture', plan=None, session=None, browser=Path(__file__),
                                          playwright=folder, approve_sha=self.sha, approve_manifest=receipt['manifest_sha256'])
                approve.attempt_id = attempt
                if attempt != 'initial':
                    self.assertNotEqual(approve.approve_manifest, session.P.document(self.folder / 'render.json')['manifest_sha256'])
                if failure in ('approval', 'browser'):
                    if failure == 'approval':
                        approve.approve_manifest = '0' * 64
                    else:
                        approve.browser = None
                    with self.assertRaisesRegex(ValueError, 'APPROVAL_MISMATCH|LIVE_RUNTIME_REQUIRED'):
                        cd.run(approve)
                    with self.assertRaisesRegex(ValueError, 'SESSION_STOPPED'):
                        future.result(timeout=5)
                    self.assertFalse((folder / 'execute-started.json').exists())
                    self.assertTrue(list(folder.glob('preflight-rejected-*.json')))
                elif failure:
                    with self.assertRaises(subprocess.CalledProcessError):
                        cd.run(approve)
                    with self.assertRaisesRegex(ValueError, 'ACTION_FAILED'):
                        future.result(timeout=5)
                else:
                    self.assertEqual(cd.run(approve)['status'], 'LIVE_VERIFIED')
                    self.assertEqual(future.result(timeout=5)['status'], 'SESSION_ACTIONS_FINISHED')
            finally:
                (folder / 'session/STOP-SERVER-SESSION').touch(exist_ok=True)
        expected = ['baseline', 'backup', 'stream', 'switch']
        self.assertEqual(order, expected[:3] if failure == 'interrupt' else [] if failure else expected)
        self.assertEqual(session.P.document(folder / 'session/server-session-state.json')['status'], 'closed')
        helper.CLIENT.close.assert_called_once()
