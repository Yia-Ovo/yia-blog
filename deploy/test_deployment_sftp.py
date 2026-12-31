"""合成归档、会话与 SFTP 通道，不使用真实系统服务。"""
import contextlib
import io
import json
from pathlib import Path
import time
import unittest
from unittest import mock

import deployment_cli as cli
import test_deployment_cli as fixtures

S, T, P = cli.MODULES['deployment_sftp.py'], cli.TRANSPORT, cli.PLAN


class StreamContracts(unittest.TestCase):
    setUp = fixtures.DeploymentContractTest.setUp
    write_plan = fixtures.DeploymentContractTest.write_plan
    session = fixtures.DeploymentContractTest.session

    def render(self, mode='sftp'):
        self.manifest = cli.render(self.run, self.plan_path, 'deploy', self.bundle, mode)
        self.action = self.manifest['actions'][2]
        self.script = (self.bundle / self.action['file']).read_bytes()
        self.info = S.request(self.script, self.action['name'], self.action['sha256'])
        self.partial = self.run / 'stage' / (self.info['sha256'] + '.partial')
        self.partial.parent.mkdir(exist_ok=True)
        self.destination = self.run / 'uploaded.tar.gz'

    def test_render_fixed_actions_no_archive_payload_and_explicit_transport(self):
        self.render()
        self.assertEqual([a['kind'] for a in self.manifest['actions']], ['baseline', 'backup', 'stream', 'switch'])
        self.assertNotIn(cli.base64.b64encode(self.archive.read_bytes()[:32]), self.script)
        self.assertEqual(cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle, 'sftp'), self.manifest)
        for mode in ('queue', 'resume'):
            with self.assertRaisesRegex(ValueError, 'BUNDLE_SOURCE_MISMATCH'):
                cli.verify_bundle(self.run, self.plan_path, 'deploy', self.bundle, mode)
        with self.assertRaisesRegex(ValueError, 'STREAM_SCRIPT_CHANGED'):
            S.request(self.script + b'# changed', self.action['name'], self.action['sha256'])

    def test_session_without_matching_adapter_stops_before_queue(self):
        self.render()
        session, initial = self.session()
        with self.assertRaisesRegex(ValueError, 'SESSION_SFTP_UNAVAILABLE'):
            T.execute(self.bundle, self.manifest, session, 1)
        self.assertEqual((session / 'approved-actions.json').read_bytes(), initial)
        self.assertFalse(list((session / 'jobs').iterdir()))

    def test_queued_metrics_checked_before_switch(self):
        self.render()
        session, initial = self.session()
        state = session / 'server-session-state.json'
        state.write_text(json.dumps(dict(P.document(state), sftp_adapter_sha256=S.ADAPTER_SHA)))
        self.real_queue = T.queue_job
        def queue(folder, action):
            fixtures.DeploymentContractTest.fake_queue(self, folder, action)
            if action['kind'] == 'stream':
                path = folder / (action['name'] + '-fixture.json')
                details = P.document(path)
                details['result'].update(offset=0, sent_bytes=self.info['size'] - 1, elapsed_ms=25)
                path.write_text(json.dumps(details))
        with mock.patch.object(T, 'queue_job', queue), self.assertRaisesRegex(ValueError, 'STREAM_BYTE_COUNT'):
            T.execute(self.bundle, self.manifest, session, 2)
        self.assertEqual((session / 'approved-actions.json').read_bytes(), initial)
        self.assertEqual(len(list((session / 'jobs').iterdir())), 3)

    def fake_client(self):
        client = mock.MagicMock()
        sftp = client.open_sftp.return_value.__enter__.return_value
        sftp.lstat.side_effect = lambda _: self.partial.lstat()
        def opened(remote, mode, bufsize):
            self.assertEqual(remote, self.info['stage'] + '/' + self.partial.name)
            handle = self.partial.open(mode, buffering=bufsize)
            handle.set_pipelined = mock.Mock()
            return handle
        sftp.open.side_effect = opened
        return client

    def ready(self):
        return dict(job_id=self.info['job_id'], plan_sha256=self.info['plan_sha256'], status='STREAM_READY',
                    offset=self.partial.stat().st_size, prefix=P.sha(self.partial.read_bytes()))

    def test_resume_only_remaining_bytes_and_confirm_after_close(self):
        self.render('resume')
        raw = self.archive.read_bytes()
        self.partial.write_bytes(raw[:78])
        client = self.fake_client()
        stdin, stdout = mock.MagicMock(), mock.MagicMock()
        client.exec_command.return_value = stdin, stdout, None
        stdout.readline.return_value = json.dumps(self.ready())
        stdout.read.return_value = json.dumps(dict(status='TARBALL_VERIFIED', job_id=self.info['job_id'],
                                                  plan_sha256=self.info['plan_sha256'], read_only=False)).encode()
        stdout.channel.recv_exit_status.return_value = 0
        output, code = S.run_reviewed(client, self.action['name'], self.script, self.action['sha256'])
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(output)['sent_bytes'], len(raw) - 78)
        self.assertEqual(self.partial.read_bytes(), raw)
        self.assertEqual(stdin.write.call_args_list, [mock.call(self.script), mock.call(b'FINISH\n')])
        self.assertNotIn(self.info['source'], client.exec_command.call_args.args[0])

    def test_unauthenticated_session_never_opens_stream(self):
        self.render()
        client = self.fake_client()
        client.get_transport.return_value.is_authenticated.return_value = False
        with self.assertRaisesRegex(ValueError, 'STREAM_AUTH_REQUIRED'):
            S.run_reviewed(client, self.action['name'], self.script, self.action['sha256'])
        client.exec_command.assert_not_called()
        client.open_sftp.assert_not_called()

    def test_failed_before_ready_is_bound_redacted_and_never_opens_sftp(self):
        self.render()
        client = self.fake_client()
        stdin, stdout = mock.MagicMock(), mock.MagicMock()
        client.exec_command.return_value = stdin, stdout, None
        stdout.channel.recv_exit_status.return_value = 1
        for reason in ('BASELINE_EXPIRED', 'BACKUP_RECEIPT_DRIFT', 'private diagnostics'):
            failure = dict(job_id=self.action['job_id'], plan_sha256=self.info['plan_sha256'],
                           status='ACTION_FAILED', read_only=False, code=reason)
            stdout.readline.return_value = json.dumps(failure)
            raw, code = S.run_reviewed(client, self.action['name'], self.script, self.action['sha256'])
            self.assertEqual(code, 1)
            self.assertEqual(json.loads(raw)['code'], reason if reason in S.FAILURE_CODES else 'STREAM_RESULT_UNCONFIRMED')
            self.assertNotIn(b'private', raw)
        for change in (dict(job_id='other'), dict(plan_sha256='c' * 64), dict(read_only=True)):
            stdout.readline.return_value = json.dumps(dict(failure, **change))
            with self.assertRaisesRegex(ValueError, 'STREAM_RESULT_IDENTITY'):
                S.run_reviewed(client, self.action['name'], self.script, self.action['sha256'])
        client.open_sftp.assert_not_called()

    def test_nonzero_without_detail_is_unconfirmed_without_wait(self):
        self.render()
        session, _ = self.session()
        (session / 'job-results' / self.action['job_id']).write_text(json.dumps(
            dict(action=self.action['name'], exit_code=1)))
        with mock.patch.object(T.time, 'sleep', side_effect=AssertionError('unexpected wait')), self.assertRaisesRegex(
                T.ActionFailure, 'ACTION_RESULT_UNCONFIRMED'):
            T.collect(session, self.action, self.info['plan_sha256'], time.time(), 420)

    def test_corrupt_prefix_or_mismatched_job_never_opens_sftp(self):
        self.render('resume')
        self.partial.write_bytes(b'bad-prefix')
        client = self.fake_client()
        for change in ({}, {'job_id': 'wrong'}, {'offset': -1}, {'offset': self.info['size'] + 1}):
            with self.assertRaises(ValueError):
                S.transfer(client, self.info, dict(self.ready(), **change), time.monotonic() + 10)
        client.open_sftp.assert_not_called()

    def test_source_drift_and_connection_failure_never_send_finish(self):
        self.render()
        self.partial.touch()
        self.archive.write_bytes(b'x' * self.info['size'])
        for broken in (False, True):
            client = self.fake_client()
            stdin, stdout = mock.MagicMock(), mock.MagicMock()
            client.exec_command.return_value = stdin, stdout, None
            if broken:
                self.partial.write_bytes(b'')
                client.open_sftp.side_effect = ConnectionError()
            stdout.readline.return_value = json.dumps(self.ready())
            with self.assertRaises((ValueError, ConnectionError)):
                S.run_reviewed(client, self.action['name'], self.script, self.action['sha256'])
            stdin.write.assert_called_once_with(self.script)
            stdin.channel.close.assert_called_once()

    def run_remote(self, finish, body, drift=False):
        env = {'__name__': 'fixture'}
        exec(compile(self.script, 'fixture', 'exec'), env)
        def server_path(path):
            return self.partial.parent if path == self.info['stage'] else self.destination
        events = []
        @contextlib.contextmanager
        def lock():
            events.append('lock')
            try:
                yield
            finally:
                events.append('unlock')
        env.update(locked=lock, server_path=server_path, baseline=lambda *_: events.append('baseline'),
                   checked_backup=lambda *_: events.append('receipt'))
        def ready(*args):
            self.assertEqual(events, ['lock', 'baseline', 'receipt'])
            self.partial.write_bytes(body)
            if drift:
                self.destination.write_bytes(b'keep')
            return ([1], [], [])
        output = io.StringIO()
        env['sys'] = mock.Mock(stdin=mock.Mock(buffer=io.BytesIO(finish)))
        with mock.patch('select.select', ready), contextlib.redirect_stdout(output):
            code = env['run_action'](self.plan, 'deploy', 'stream', self.info['plan_sha256'],
                                     self.info['job_id'], {'resume': self.info['resume']})
        self.assertEqual(events[-1], 'unlock')
        records = [json.loads(line) for line in output.getvalue().splitlines()]
        self.assertEqual(records[0]['status'], 'STREAM_READY')
        return code, records[-1]

    def test_disconnect_preserves_partial_then_resume_verifies_under_lock(self):
        self.render()
        raw = self.archive.read_bytes()
        code, record = self.run_remote(b'', raw[:120])
        self.assertEqual((code, record['code']), (1, 'STREAM_INTERRUPTED'))
        self.assertFalse(self.destination.exists())
        self.assertEqual(self.partial.read_bytes(), raw[:120])
        self.bundle = self.run / 'resume'
        self.render('resume')
        code, record = self.run_remote(b'FINISH\n', raw)
        self.assertEqual((code, record['status']), (0, 'TARBALL_VERIFIED'))
        self.assertEqual(self.destination.read_bytes(), raw)
        self.assertFalse(self.partial.exists())

    def test_remote_corruption_never_publishes(self):
        self.render()
        code, record = self.run_remote(b'FINISH\n', b'x' * self.info['size'])
        self.assertEqual((code, record['code']), (1, 'TARBALL_SHA_MISMATCH'))
        self.assertFalse(self.destination.exists())

    def test_racing_archive_is_never_overwritten(self):
        self.render()
        code, _ = self.run_remote(b'FINISH\n', self.archive.read_bytes(), drift=True)
        self.assertEqual(code, 1)
        self.assertEqual(self.destination.read_bytes(), b'keep')

    def test_resume_backup_requires_bound_receipt_no_second_backup(self):
        self.render('resume')
        action = self.manifest['actions'][1]
        script = (self.bundle / action['file']).read_bytes()
        env = {'__name__': 'fixture'}
        exec(compile(script, 'fixture', 'exec'), env)
        env.update(locked=contextlib.nullcontext, baseline=mock.Mock(), backup=mock.Mock(),
                   checked_backup=mock.Mock(side_effect=ValueError('BACKUP_RECEIPT_DRIFT')))
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(env['run_action'](self.plan, 'deploy', 'backup', self.info['plan_sha256'],
                                              action['job_id'], {'resume': True}), 1)
        env['backup'].assert_not_called()
