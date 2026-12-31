import contextlib
import hashlib
import io
import json
from pathlib import Path
import re
import subprocess
import tempfile
import unittest
from unittest import mock

import assist
import watch_ci as ci


def snapshot(**changes):
    run = dict(databaseId=80, headSha='a' * 40, attempt=1, workflowName='Release safeguards',
               status='completed', conclusion='success', jobs=[
                   dict(name=name, status='completed', conclusion='success') for name in ci.CHECKS])
    return dict(run, **changes)


class MonitorTests(unittest.TestCase):
    def state(self, run):
        return ci.classify(run, 80, 'a' * 40, 1)['state']

    def test_nine_names_match_repo_workflow(self):
        workflow = (assist.ROOT / '.github/workflows/release-guards.yml').read_text(encoding='utf8')
        names = re.findall(r'^    name: (.+)$', workflow, re.M)
        matrix = re.findall(r'^          - os: (.+)$', workflow, re.M)
        actual = [name.replace('$' + '{{ matrix.os }}', os_name) for name in names
                  for os_name in (matrix if 'matrix.os' in name else [''])]
        self.assertEqual(len(actual), 9)
        self.assertCountEqual(actual, ci.CHECKS)

    def test_identity_and_all_nine_required(self):
        run = snapshot()
        self.assertEqual(self.state(run), 'success')
        for item in (dict(databaseId=81), dict(headSha='b' * 40), dict(attempt=2), dict(workflowName='wrong')):
            self.assertEqual(self.state(snapshot(**item)), 'identity_mismatch')
        jobs = run['jobs']
        self.assertEqual(self.state(snapshot(jobs=jobs[:-1])), 'incomplete')
        self.assertEqual(self.state(snapshot(jobs=jobs + [jobs[0]])), 'unexpected_checks')
        for result in ['failure', 'cancelled', 'skipped', 'timed_out', None]:
            jobs[0]['conclusion'] = result
            self.assertEqual(self.state(run), 'check_failed')

    def test_only_print_state_changes_and_never_rerun(self):
        pending = snapshot(status='queued', conclusion=None, jobs=[])
        fetch = mock.Mock(side_effect=[(pending, None), (pending, None), (snapshot(), None)])
        with contextlib.redirect_stdout(io.StringIO()) as out, mock.patch.object(ci.time, 'sleep'):
            self.assertEqual(ci.monitor(fetch, 80, 'a' * 40, 1, 90, 10), 0)
        self.assertEqual(len(out.getvalue().splitlines()), 2)
        self.assertEqual(fetch.call_count, 3)

    def test_gh_error_classes_and_no_diagnostic_echo(self):
        for message, state in [(b'403', 'auth_required'), (b'403 rate limit', 'rate_limited'),
                               (b'404', 'not_found'), (b'connection', 'network'), (b'private', 'gh_failed')]:
            with mock.patch.object(subprocess, 'run', return_value=mock.Mock(returncode=1, stderr=message)) as run:
                self.assertEqual(ci.fetch(ci.REPOSITORY, 80, 5), (None, state))
                self.assertEqual(run.call_args.args[0][:4], ['gh', 'api', '--hostname', 'github.com'])

    def test_online_pr_binds_head_merge_and_check_source(self):
        repo = {'full_name': ci.REPOSITORY}
        head, merge = 'b' * 40, 'a' * 40
        run = dict(id=80, run_attempt=1, name='Release safeguards', repository=repo, path=ci.WORKFLOW,
                   head_sha=merge, event='pull_request', status='completed', conclusion='success',
                   pull_requests=[dict(number=7, head=dict(sha=head))])
        pr = dict(number=7, base=dict(repo=repo, ref='main'), head=dict(sha=head), merge_commit_sha=merge)
        jobs = [dict(id=i, name=n, run_id=80, run_attempt=1, head_sha=merge, workflow_name=run['name'],
                     status='completed', conclusion='success',
                     check_run_url=f'https://api.github.com/repos/{ci.REPOSITORY}/check-runs/{i}')
                for i, n in enumerate(ci.CHECKS, 1)]
        app = {'id': ci.ACTIONS_APP}

        def response(args, **kwargs):
            path = args[-1].split(ci.REPOSITORY + '/')[1]
            if path.startswith('check-runs/'):
                data = dict(jobs[int(path.split('/')[-1]) - 1], app=app)
            else:
                data = {'actions/runs/80': run, 'pulls/7': pr,
                        'actions/runs/80/attempts/1/jobs?per_page=100': dict(jobs=jobs, total_count=len(jobs))}[path]
            return mock.Mock(returncode=0, stdout=json.dumps(data).encode())

        with mock.patch.object(subprocess, 'run', side_effect=response) as call:
            self.assertEqual(ci.fetch('other/project', 80, 5)[1], 'untrusted_repository')
            call.assert_not_called()
            result, error = ci.fetch(ci.REPOSITORY, 80, 5, 7)
            self.assertIsNone(error)
            self.assertEqual(result['pull_request'], dict(number=7, head_sha=head, checked_sha=merge, checked_ref='merge'))
            self.assertEqual(self.state(result), 'success')
            for obj, changes in [(app, dict(id=1)), (jobs[0], dict(run_attempt=2)),
                                 (pr['head'], dict(sha='c' * 40)), (run, dict(pull_requests=[]))]:
                with mock.patch.dict(obj, changes):
                    self.assertEqual(ci.fetch(ci.REPOSITORY, 80, 5, 7)[1], 'invalid_response')
            jobs.pop()
            self.assertEqual(self.state(ci.fetch(ci.REPOSITORY, 80, 5, 7)[0]), 'incomplete')

    def test_pending_snapshot_and_timeout_never_green(self):
        with contextlib.redirect_stdout(io.StringIO()), mock.patch.object(ci.time, 'monotonic', side_effect=[1, 3]):
            self.assertEqual(ci.monitor(None, 80, 'a' * 40, 1, 1, 10), 2)
        with contextlib.redirect_stdout(io.StringIO()):
            fetch = lambda _: (snapshot(status='waiting'), None)
            self.assertEqual(ci.monitor(fetch, 80, 'a' * 40, 1, 30, 0), 2)


class AssistantTests(unittest.TestCase):
    def test_budget_edges(self):
        for used, advice in [(79, 'continue'), (80, 'summarize'), (100, 'handoff'), (200, 'handoff')]:
            self.assertEqual(assist.budget('small', used, 100)['advice'], advice)
        with self.assertRaises(ValueError):
            assist.budget('cross', -1)

    def test_log_summary_no_body_bounded_and_preserves_bytes(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / 'log'
            raw = b'private text\n' + b'x' * 100000 + b' FAIL\n' + b'error: private detail\n' * 50
            path.write_bytes(raw)
            result = assist.summarize(path, 2)
            self.assertEqual(result['sha256'], hashlib.sha256(raw).hexdigest())
            self.assertEqual(result['first'][0]['line'], 2)
            self.assertEqual(len(result['first']), 2)
            self.assertNotIn('private', json.dumps(result))
            self.assertEqual(path.read_bytes(), raw)

    def test_private_handoff_new_each_time_and_ignore_required(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            args = (root, 'WP03', 'passed', 'review', assist.budget('small', 5))
            def git(root, *command):
                if command[0] == 'check-ignore':
                    return command[-1].encode()
                return b'a' * 40 if command[0] == 'rev-parse' else b'?? private-name'
            with mock.patch.object(assist, 'git', git):
                first, second = assist.handoff(*args), assist.handoff(*args)
                self.assertNotEqual(first['saved'], second['saved'])
                text = (root / first['saved']).read_text()
                self.assertNotIn('private-name', text)
                self.assertTrue(json.loads(text)['dirty'])
            with mock.patch.object(assist, 'git', return_value=b''), self.assertRaises(ValueError):
                assist.handoff(*args)

    def test_resume_rechecks_evidence_and_rejects_path_escape(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            log = root / 'result.log'
            log.write_bytes(b'passed')
            def git(root, *args):
                return args[-1].encode() if args[0] == 'check-ignore' else b'fixture'
            with mock.patch.object(assist, 'git', git):
                output = assist.handoff(root, 'WP04', 'passed', 'review', {}, log)
                name = Path(output['saved']).name
                self.assertTrue(assist.resume(root, name, log)['evidence_matches'])
                log.write_bytes(b'changed')
                self.assertFalse(assist.resume(root, name, log)['evidence_matches'])
                with self.assertRaises(ValueError):
                    assist.resume(root, '../' + name)
