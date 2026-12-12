import importlib.util
import json
import os
from pathlib import Path
import queue
import subprocess
import tempfile
import threading
import unittest
from unittest.mock import MagicMock, Mock, patch

spec = importlib.util.spec_from_file_location('bridge', Path(__file__).with_name('bridge.py'))
bridge = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bridge)


class FakeHTTP:
    def __init__(self, handler=None): self.calls = []; self.deadlines = []; self.handler = handler
    def post(self, method, data=None, deadline=None):
        bridge.deadline_timeout(20, deadline)
        self.calls.append((method, data)); self.deadlines.append(deadline)
        return self.handler(method, data) if self.handler else None


class FakeRPC:
    def __init__(self, handler=None):
        self.calls = []
        self.handler = handler
        self.events = queue.Queue()
        self.approval_blocked = False
        self.closed = False
        self.deadlines = []

    def call(self, method, params, timeout=45, deadline=None):
        bridge.deadline_timeout(timeout, deadline)
        self.calls.append((method, params))
        self.deadlines.append(deadline)
        if self.handler:
            value = self.handler(method, params)
            bridge.deadline_timeout(timeout, deadline)
            return value
        return {}

    def close(self): self.closed = True


class FakeClock:
    def __init__(self): self.now = 100
    def read(self): return self.now
    def advance(self, seconds): self.now += seconds


class BridgeTests(unittest.TestCase):
    def test_snapshot_checks_root_and_redacts_credentials(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder) / 'yia-blog'; root.mkdir()
            path = str(root.resolve())
            import os
            roots = {os.path.normcase(path): 'yia-blog'}
            thread = {'id': 'test-thread', 'cwd': path, 'updatedAt': 1, 'turns': [{'items': [{'id': 'u1', 'type': 'userMessage', 'content': [{'type': 'text', 'text': 'question private-test-value-1234'}]}]}]}
            self.assertNotIn('private-test-value', json.dumps(bridge.snapshot(thread, roots, {'private-test-value-1234'})))
            thread['cwd'] = folder
            with self.assertRaises(bridge.BridgeError): bridge.snapshot(thread, roots, set())

    def fixture(self, path):
        obj = object.__new__(bridge.Bridge)
        obj.roots = {}; obj.state = {'sync': {}, 'jobs': {}}
        obj.state_path = Path(path) / 'progress.json'
        obj.http = FakeHTTP(); obj.rpc = object()
        obj.settings = {'codex': 'unused-test-codex', 'projects': [path]}
        return obj

    def claim(self, status='claimed'):
        return {'lease': 'lease', 'job': {'id': 'request-id', 'thread_id': 'thread-id', 'status': status, 'content': 'test-only prompt'}}

    def turn(self, status='inProgress', identity='turn-existing'):
        return {'id': identity, 'status': status, 'items': [{'type': 'userMessage', 'id': 'server-message-id', 'clientId': 'request-id'}]}

    def rpc_fixture(self):
        rpc = object.__new__(bridge.RPC)
        rpc.process = Mock(); rpc.process.poll.return_value = None
        rpc.pending = {}; rpc.sequence = 0
        rpc.disconnected = threading.Event()
        return rpc

    def test_ambiguous_start_never_generates_again(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            claim = {'lease': 'lease', 'job': {'id': 'request-id', 'thread_id': 'thread-id', 'status': 'running'}}
            with patch.object(bridge, 'hydrate', return_value={'turns': []}), patch.object(bridge, 'allowed_thread'):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')

    def test_recovery_reports_existing_turn_without_new_model_call(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            obj.state['jobs']['request-id'] = {'phase': 'intent', 'thread': 'thread-id', 'deadline': bridge.time.time() + 100}
            claim = {'lease': 'lease', 'job': {'id': 'request-id', 'thread_id': 'thread-id', 'status': 'running'}}
            thread = {'turns': [{'id': 'turn-existing', 'status': 'completed', 'items': [{'type': 'userMessage', 'id': 'server-message-id', 'clientId': 'request-id'}]}]}
            with patch.object(bridge, 'hydrate', return_value=thread), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'sync') as sync:
                obj.execute(claim)
            sync.assert_called_once()
            self.assertIsNotNone(sync.call_args.kwargs['deadline'])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'completed')
            self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'turn-existing')

    def test_server_message_id_does_not_replace_client_request_id(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            obj.state['jobs']['request-id'] = {'phase': 'intent', 'thread': 'thread-id', 'deadline': bridge.time.time() + 100}
            claim = {'lease': 'lease', 'job': {'id': 'request-id', 'thread_id': 'thread-id', 'status': 'running'}}
            thread = {'turns': [{'id': 'other-turn', 'status': 'completed', 'items': [{'type': 'userMessage', 'id': 'request-id', 'clientId': 'other-request'}]}]}
            with patch.object(bridge, 'hydrate', return_value=thread), patch.object(bridge, 'allowed_thread'):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')

    def test_active_desktop_conversation_returns_to_queue(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            claim = {'lease': 'lease', 'job': {'id': 'request-id', 'thread_id': 'thread-id', 'status': 'claimed'}}
            with patch.object(bridge, 'hydrate', return_value={'turns': [], 'status': {'type': 'active'}}), patch.object(bridge, 'allowed_thread'):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')

    def test_device_api_only_accepts_https_origins(self):
        for url in ('http://sryia.cn', 'https://user:password@sryia.cn', 'https://sryia.cn/path', 'https://sryia.cn?token=x'):
            with self.assertRaises(bridge.BridgeError): bridge.HTTP(url)

    def test_rpc_error_preserves_classification_without_exposing_detail(self):
        rpc = self.rpc_fixture()
        raw = 'invalid params with private-test-value-1234'
        rpc.write = lambda packet: rpc.pending[packet['id']].put({'error': {'code': -32602, 'message': raw, 'data': {'reason': 'parameter'}}})
        with self.assertRaises(bridge.RPCError) as caught:
            rpc.call('thread/resume', {})
        error = caught.exception
        self.assertEqual((error.method, error.code, error.detail), ('thread/resume', -32602, raw))
        self.assertEqual(error.data, {'reason': 'parameter'})
        self.assertNotIn('private-test-value', str(error))
        self.assertNotIn('private-test-value', repr(error))
        self.assertFalse(error.writer_conflict('thread-id'))

    def test_rpc_timeout_and_eof_are_transport_failures(self):
        rpc = self.rpc_fixture()
        rpc.write = lambda packet: None
        with self.assertRaises(bridge.RPCDisconnected): rpc.call('turn/start', {}, timeout=0)
        self.assertEqual(rpc.pending, {})
        target = queue.Queue(); rpc.pending[1] = target
        rpc.process.stdout = iter(())
        rpc.read()
        self.assertTrue(rpc.disconnected.is_set())
        self.assertEqual(target.get_nowait(), {'connection_closed': True})
        with self.assertRaises(bridge.RPCDisconnected): rpc.call('thread/read', {})
        rpc = self.rpc_fixture(); rpc.write = Mock(side_effect=BrokenPipeError())
        with self.assertRaises(bridge.RPCDisconnected): rpc.call('thread/resume', {})

    def test_only_same_thread_writer_conflict_returns_to_queue(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def reject(method, params):
                raise bridge.RPCError(method, -32603, 'thread thread-id already has a writer')
            obj.rpc = FakeRPC(reject)
            with patch.object(bridge, 'hydrate', return_value={'turns': [], 'status': {'type': 'idle'}}), patch.object(bridge, 'allowed_thread'):
                obj.execute(self.claim())
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertEqual([method for method, _ in obj.rpc.calls], ['thread/resume'])
            self.assertEqual(obj.state['jobs'], {})
            other = bridge.RPCError('thread/resume', -32603, 'thread other-thread already has a writer')
            self.assertFalse(other.writer_conflict('thread-id'))

    def test_resume_parameter_rejection_reports_failure_without_start(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def reject(method, params):
                raise bridge.RPCError(method, -32602, 'private-test-value-1234 invalid parameter')
            obj.rpc = FakeRPC(reject)
            with patch.object(bridge, 'hydrate', return_value={'turns': []}), patch.object(bridge, 'allowed_thread'):
                obj.execute(self.claim())
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'failed')
            self.assertNotIn('占用', obj.http.calls[-1][1]['message'])
            self.assertNotIn('private-test-value', json.dumps(obj.http.calls))
            self.assertEqual([method for method, _ in obj.rpc.calls], ['thread/resume'])

    def test_current_desktop_active_writer_error_returns_to_queue(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            thread_id = '01a1c57e-c945-76e2-ab8a-a32fa5d5b275'
            claim = self.claim(); claim['job']['thread_id'] = thread_id
            message = 'thread 01a1c57e-c945-76e2-ab8a-a32fa5d5b275 already has an active writer'
            def reject(method, params): raise bridge.RPCError(method, -32600, message)
            obj.rpc = FakeRPC(reject)
            with patch.object(bridge, 'hydrate', return_value={'turns': [], 'status': {'type': 'idle'}}), patch.object(bridge, 'allowed_thread'):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertEqual(obj.rpc.calls, [('thread/resume', {'threadId': thread_id, 'excludeTurns': True})])
            self.assertEqual(obj.state['jobs'], {})
            self.assertFalse(bridge.RPCError('thread/resume', -32600, message).writer_conflict('other-thread'))
            self.assertFalse(bridge.RPCError('turn/start', -32600, message).writer_conflict(thread_id))

    def test_resume_disconnect_preserves_claim_for_reconnect(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def disconnected(method, params): raise bridge.RPCDisconnected(method)
            obj.rpc = FakeRPC(disconnected)
            with patch.object(bridge, 'hydrate', return_value={'turns': []}), patch.object(bridge, 'allowed_thread'):
                with self.assertRaises(bridge.RPCDisconnected): obj.execute(self.claim())
            self.assertEqual(obj.http.calls, [])
            self.assertEqual(obj.state['jobs'], {})

    def test_recovery_read_rejection_preserves_known_turn_and_never_starts(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 200}
            with patch.object(bridge, 'hydrate', side_effect=bridge.RPCError('thread/read', -32602, 'private-test-value-1234')), patch.object(bridge.time, 'time', return_value=100):
                obj.execute(self.claim('running'))
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
            self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'turn-existing')
            self.assertEqual(obj.rpc.calls, [])
            self.assertNotIn('private-test-value', json.dumps(obj.http.calls))

    def test_idle_history_starts_once_with_persisted_intent_and_deadline(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            accepted = self.turn('completed', 'new-turn')
            seen_intents = []
            def accept(method, params):
                if method == 'thread/resume': return {'thread': {'cwd': path, 'status': {'type': 'idle'}}}
                if method == 'turn/start':
                    seen_intents.append(json.loads(obj.state_path.read_text(encoding='utf-8'))['jobs']['request-id'])
                    return {'turn': accepted}
                return {}
            obj.rpc = FakeRPC(accept)
            history = {'turns': [{'id': 'old-turn', 'status': 'completed', 'items': []}], 'status': {'type': 'idle'}}
            with patch.object(bridge, 'hydrate', side_effect=[history, {'turns': [accepted]}]), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'sync'), patch.object(bridge.time, 'time', return_value=100):
                obj.execute(self.claim())
            self.assertEqual([method for method, _ in obj.rpc.calls].count('turn/start'), 1)
            self.assertEqual(seen_intents, [{'phase': 'intent', 'thread': 'thread-id', 'deadline': 100 + bridge.RUN_TIMEOUT_SECONDS}])
            self.assertEqual(obj.state['jobs']['request-id']['deadline'], seen_intents[0]['deadline'])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'completed')

    def test_explicit_start_rejection_is_failed_and_never_replayed(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def reject(method, params):
                if method == 'thread/resume': return {'thread': {'cwd': path}}
                raise bridge.RPCError(method, -32602, 'private-test-value-1234 invalid input')
            obj.rpc = FakeRPC(reject)
            with patch.object(bridge, 'hydrate', return_value={'turns': []}), patch.object(bridge, 'allowed_thread'):
                obj.execute(self.claim())
                obj.execute(self.claim('running'))
            self.assertEqual([method for method, _ in obj.rpc.calls].count('turn/start'), 1)
            phases = [data['phase'] for method, data in obj.http.calls if method == 'report']
            self.assertEqual(phases, ['running', 'failed', 'uncertain'])
            self.assertNotIn('private-test-value', json.dumps(obj.http.calls))

    def test_disconnect_reconnect_observes_same_turn_without_resetting_deadline(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def lost_start(method, params):
                if method == 'thread/resume': return {'thread': {'cwd': path}}
                raise bridge.RPCDisconnected(method)
            first_rpc = obj.rpc = FakeRPC(lost_start)
            with patch.object(bridge, 'hydrate', return_value={'turns': []}), patch.object(bridge, 'allowed_thread'), patch.object(bridge.time, 'time', return_value=100):
                with self.assertRaises(bridge.RPCDisconnected): obj.execute(self.claim())
            deadline = obj.state['jobs']['request-id']['deadline']
            running = self.turn(); completed = self.turn('completed')
            new_rpc = FakeRPC()
            with patch.object(bridge, 'RPC', return_value=new_rpc) as constructor:
                obj.reconnect()
            self.assertTrue(first_rpc.closed)
            constructor.assert_called_once_with('unused-test-codex', path)
            with patch.object(bridge, 'hydrate', side_effect=[{'turns': [running]}, {'turns': [completed]}]), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'sync'), patch.object(bridge.time, 'time', return_value=1000):
                obj.execute(self.claim('running'))
            self.assertEqual([method for method, _ in first_rpc.calls].count('turn/start'), 1)
            self.assertEqual(new_rpc.calls, [])
            self.assertEqual(obj.state['jobs']['request-id']['deadline'], deadline)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'completed')

    def test_existing_in_progress_turn_keeps_observing_without_resume(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 200}
            running = self.turn(); completed = self.turn('completed')
            obj.rpc.events.put({'method': 'turn/completed', 'params': {'threadId': 'thread-id', 'turn': self.turn('completed', 'unrelated-turn')}})
            obj.rpc.events.put({'method': 'turn/completed', 'params': {'threadId': 'thread-id', 'turn': completed}})
            with patch.object(bridge, 'hydrate', side_effect=[{'turns': [running]}, {'turns': [running]}]), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'sync') as sync, patch.object(bridge.time, 'time', return_value=100):
                obj.execute(self.claim('running'))
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(sync.call_count, 2)
            self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'turn-existing')
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'completed')

    def test_existing_client_id_is_recovered_even_without_local_record(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            with patch.object(bridge, 'hydrate', return_value={'turns': [self.turn('completed')]}), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'sync'):
                obj.execute(self.claim())
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'completed')

    def test_expired_recovery_interrupts_only_this_request_and_does_not_extend(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 90}
            with patch.object(bridge, 'hydrate', return_value={'turns': [self.turn()]}), patch.object(bridge, 'allowed_thread'), patch.object(bridge.time, 'time', return_value=100):
                obj.execute(self.claim('running'))
            self.assertEqual(obj.state['jobs']['request-id']['deadline'], 90)
            self.assertEqual(obj.rpc.calls, [('turn/interrupt', {'threadId': 'thread-id', 'turnId': 'turn-existing'})])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
            self.assertFalse(obj.interrupt_current(self.claim(), 'unrelated-turn'))
            self.assertEqual(len(obj.rpc.calls), 1)

    def test_missing_deadline_recovery_does_not_read_restart_or_infer_updated_time(self):
        records = (None, {'phase': 'intent', 'thread': 'thread-id'},
                   {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing'},
                   {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': float('inf')},
                   {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': True})
        for record in records:
            with self.subTest(record=record), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path); obj.rpc = FakeRPC()
                if record is not None: obj.state['jobs']['request-id'] = dict(record)
                claim = self.claim('running'); claim['job']['turn_id'] = 'turn-existing'
                claim['job']['updated_at'] = '2099-01-01T00:00:00Z'
                with patch.object(bridge, 'hydrate') as hydrate, patch.object(bridge.time, 'monotonic', return_value=100):
                    obj.execute(claim)
                hydrate.assert_not_called()
                self.assertEqual(obj.rpc.calls, [])
                self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
                self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'turn-existing')
                self.assertEqual(obj.http.deadlines, [120])
                self.assertEqual(obj.state['jobs'].get('request-id'), record)

    def test_legacy_unknown_deadline_report_revocation_does_not_interrupt(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing'}
            obj.http.post = Mock(side_effect=bridge.DeviceAuthError('test revoke'))
            with patch.object(bridge, 'hydrate') as hydrate:
                with self.assertRaises(bridge.DeviceAuthError): obj.execute(self.claim('running'))
            hydrate.assert_not_called()
            self.assertEqual(obj.rpc.calls, [])

    def test_existing_active_client_id_without_deadline_never_restarts_or_watches(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            with patch.object(bridge, 'hydrate', return_value={'turns': [self.turn()]}), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'watch_turn') as watch:
                obj.execute(self.claim())
            watch.assert_not_called()
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(obj.state['jobs'], {})
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
            self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'turn-existing')

    def test_revoked_device_interrupts_only_its_accepted_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 200}
            def revoked(method, data=None, deadline=None):
                if method == 'heartbeat': raise bridge.DeviceAuthError('test revoke')
                obj.http.calls.append((method, data))
            obj.http.post = revoked
            with patch.object(bridge, 'hydrate', return_value={'turns': [self.turn()]}), patch.object(bridge, 'allowed_thread'), patch.object(bridge.time, 'time', return_value=100):
                with self.assertRaises(bridge.DeviceAuthError): obj.execute(self.claim('running'))
            self.assertEqual(obj.rpc.calls, [('turn/interrupt', {'threadId': 'thread-id', 'turnId': 'turn-existing'})])

    def test_rpc_deadline_caps_wait_and_expiry_is_not_disconnect(self):
        for late_reply in (True, False):
            with self.subTest(late_reply=late_reply):
                clock = FakeClock(); rpc = self.rpc_fixture(); target = Mock()
                rpc.write = Mock()
                def wait(timeout):
                    self.assertEqual(timeout, 1)
                    clock.advance(1)
                    if late_reply: return {'result': {'data': []}}
                    raise queue.Empty()
                target.get.side_effect = wait
                with patch.object(bridge.time, 'monotonic', side_effect=clock.read), patch.object(bridge.queue, 'Queue', return_value=target):
                    with self.assertRaises(bridge.DeadlineExpired) as caught:
                        rpc.call('thread/turns/list', {}, deadline=101)
                self.assertNotIsInstance(caught.exception, bridge.RPCDisconnected)
                self.assertEqual(rpc.pending, {})

    def test_https_deadline_caps_connection_and_each_response_chunk(self):
        clock = FakeClock(); http = bridge.HTTP('https://test.invalid')
        response = MagicMock(); response.__enter__.return_value = response
        chunks = iter((b'{"code":200,', b'"data":{}}', b''))
        def read(size):
            chunk = next(chunks)
            if chunk: clock.advance(0.4)
            return chunk
        response.read1.side_effect = read
        http.opener = Mock(); http.opener.open.return_value = response
        with patch.object(bridge.time, 'monotonic', side_effect=clock.read):
            self.assertEqual(http.post('heartbeat', deadline=101), {})
        self.assertEqual(http.opener.open.call_args.kwargs['timeout'], 1)
        timeouts = [call.args[0] for call in response.fp.raw._sock.settimeout.call_args_list]
        self.assertEqual(len(timeouts), 3)
        for actual, expected in zip(timeouts, (1, 0.6, 0.2)): self.assertAlmostEqual(actual, expected)

    def test_late_https_permission_reply_is_deadline_expiry_not_revocation(self):
        clock = FakeClock(); http = bridge.HTTP('https://test.invalid')
        response = MagicMock(); response.__enter__.return_value = response
        def late_reply(size):
            clock.advance(2)
            return b'{"code":403,"data":null}'
        response.read1.side_effect = late_reply
        http.opener = Mock(); http.opener.open.return_value = response
        with patch.object(bridge.time, 'monotonic', side_effect=clock.read):
            with self.assertRaises(bridge.DeadlineExpired) as caught: http.post('heartbeat', deadline=101)
        self.assertNotIsInstance(caught.exception, bridge.DeviceAuthError)
        self.assertEqual(http.opener.open.call_args.kwargs['timeout'], 1)

    def test_slow_paginated_poll_uses_one_budget_then_only_stops_this_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); clock = FakeClock()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 101}
            def reply(method, params):
                if method == 'thread/read': return {'thread': {'cwd': path}}
                if method == 'thread/turns/list':
                    clock.advance(0.6)
                    return {'data': [self.turn()], 'nextCursor': 'next' if not params['cursor'] else None}
                return {}
            obj.rpc = FakeRPC(reply)
            with patch.object(bridge.time, 'time', side_effect=clock.read), patch.object(bridge.time, 'monotonic', side_effect=clock.read), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'sync') as sync:
                obj.watch_turn(self.claim('running'), 'turn-existing', 101)
            self.assertEqual([method for method, _ in obj.rpc.calls], ['thread/read', 'thread/turns/list', 'thread/turns/list', 'turn/interrupt'])
            self.assertEqual(obj.rpc.deadlines, [101, 101, 101, 101 + bridge.RUN_ENDING_SECONDS])
            self.assertEqual(obj.rpc.calls[-1][1], {'threadId': 'thread-id', 'turnId': 'turn-existing'})
            sync.assert_not_called()
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
            self.assertEqual(obj.http.deadlines[-1], 101 + bridge.RUN_ENDING_SECONDS)
            self.assertEqual(obj.state['jobs']['request-id']['deadline'], 101)

    def test_snapshot_sync_uses_observation_budget_and_stops_at_expiry(self):
        with tempfile.TemporaryDirectory() as path:
            import os
            obj = self.fixture(path); clock = FakeClock()
            obj.roots = {os.path.normcase(str(Path(path).resolve())): 'test-project'}; obj.secrets = set()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 101}
            thread = {'id': 'thread-id', 'cwd': path, 'updatedAt': 1}
            def reply(method, params):
                if method == 'thread/read': return {'thread': dict(thread)}
                if method == 'thread/turns/list': return {'data': [self.turn()], 'nextCursor': None}
                if method == 'thread/list': return {'data': [dict(thread)], 'nextCursor': None}
                return {}
            obj.rpc = FakeRPC(reply)
            original_post = obj.http.post
            def slow_sync(method, data=None, deadline=None):
                original_post(method, data, deadline=deadline)
                if method == 'sync':
                    clock.advance(2)
                    bridge.deadline_timeout(20, deadline)
            obj.http.post = slow_sync
            with patch.object(bridge.time, 'time', side_effect=clock.read), patch.object(bridge.time, 'monotonic', side_effect=clock.read), patch.object(bridge, 'snapshot', return_value={'id': 'thread-id', 'messages': []}):
                obj.watch_turn(self.claim('running'), 'turn-existing', 101)
            self.assertTrue(all(deadline == 101 for deadline in obj.rpc.deadlines[:-1]))
            self.assertEqual(obj.rpc.calls[-1], ('turn/interrupt', {'threadId': 'thread-id', 'turnId': 'turn-existing'}))
            self.assertEqual(obj.http.deadlines, [101, 101, 101, 101, 101 + bridge.RUN_ENDING_SECONDS])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')

    def test_terminal_recovery_slow_sync_preserves_original_budget(self):
        for status in ('completed', 'failed', 'interrupted'):
            with self.subTest(status=status), tempfile.TemporaryDirectory() as path:
                import os
                obj = self.fixture(path); clock = FakeClock()
                obj.roots = {os.path.normcase(str(Path(path).resolve())): 'test-project'}; obj.secrets = set()
                obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 101}
                thread = {'id': 'thread-id', 'cwd': path, 'updatedAt': 1}
                def reply(method, params):
                    if method == 'thread/read': return {'thread': dict(thread)}
                    if method == 'thread/turns/list': return {'data': [self.turn(status)], 'nextCursor': None}
                    if method == 'thread/list': return {'data': [dict(thread)], 'nextCursor': None}
                    return {}
                obj.rpc = FakeRPC(reply); original_post = obj.http.post
                def slow_sync(method, data=None, deadline=None):
                    original_post(method, data, deadline=deadline)
                    if method == 'sync':
                        clock.advance(2)
                        bridge.deadline_timeout(20, deadline)
                obj.http.post = slow_sync
                with patch.object(bridge.time, 'time', side_effect=clock.read), patch.object(bridge.time, 'monotonic', side_effect=clock.read), patch.object(bridge, 'snapshot', return_value={'id': 'thread-id', 'messages': []}):
                    obj.execute(self.claim('running'))
                self.assertTrue(all(deadline == 101 for deadline in obj.rpc.deadlines))
                self.assertEqual(obj.http.deadlines, [101, 101, 101 + bridge.RUN_ENDING_SECONDS])
                self.assertFalse(any(method in ('turn/start', 'thread/resume', 'turn/interrupt') for method, _ in obj.rpc.calls))
                self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
                self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'turn-existing')
                self.assertEqual(obj.state['jobs']['request-id']['deadline'], 101)

    def test_recovery_running_report_revocation_stops_only_recovered_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 200}
            original_post = obj.http.post
            def revoke(method, data=None, deadline=None):
                original_post(method, data, deadline=deadline)
                if method == 'report': raise bridge.DeviceAuthError('test revoked report')
            obj.http.post = revoke
            with patch.object(bridge.time, 'time', return_value=100), patch.object(bridge, 'hydrate', return_value={'turns': [self.turn()]}), patch.object(bridge, 'allowed_thread'):
                with self.assertRaises(bridge.DeviceAuthError): obj.execute(self.claim('running'))
            self.assertEqual(obj.rpc.calls, [('turn/interrupt', {'threadId': 'thread-id', 'turnId': 'turn-existing'})])

    def test_new_start_second_running_report_revocation_stops_accepted_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def accept(method, params):
                if method == 'thread/resume': return {'thread': {'cwd': path}}
                if method == 'turn/start': return {'turn': self.turn()}
                return {}
            obj.rpc = FakeRPC(accept); original_post = obj.http.post
            def revoke(method, data=None, deadline=None):
                original_post(method, data, deadline=deadline)
                if method == 'report' and data['turn_id']: raise bridge.DeviceAuthError('test revoked report')
            obj.http.post = revoke
            with patch.object(bridge, 'hydrate', return_value={'turns': []}), patch.object(bridge, 'allowed_thread'):
                with self.assertRaises(bridge.DeviceAuthError): obj.execute(self.claim())
            self.assertEqual([method for method, _ in obj.rpc.calls], ['thread/resume', 'turn/start', 'turn/interrupt'])
            self.assertEqual(obj.rpc.calls[-1][1], {'threadId': 'thread-id', 'turnId': 'turn-existing'})

    def test_revoked_report_does_not_interrupt_an_unrelated_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = FakeRPC()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 200}
            obj.http.post = Mock(side_effect=bridge.DeviceAuthError('test revoked report'))
            with self.assertRaises(bridge.DeviceAuthError): obj.report(self.claim('running'), 'running', 'unrelated-turn')
            self.assertEqual(obj.rpc.calls, [])

    def test_expired_recovery_ending_budget_does_not_reset_or_misreport_revoke(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); clock = FakeClock()
            obj.state['jobs']['request-id'] = {'phase': 'started', 'thread': 'thread-id', 'turn': 'turn-existing', 'deadline': 90}
            def stop(method, params):
                if method == 'turn/interrupt': clock.advance(45)
                return {}
            obj.rpc = FakeRPC(stop); http = bridge.HTTP('https://test.invalid')
            response = MagicMock(); response.__enter__.return_value = response
            def late_reply(size):
                clock.advance(10)
                return b'{"code":403,"data":null}'
            response.read1.side_effect = late_reply
            http.opener = Mock(); http.opener.open.return_value = response; obj.http = http
            with patch.object(bridge.time, 'time', side_effect=clock.read), patch.object(bridge.time, 'monotonic', side_effect=clock.read):
                with self.assertRaises(bridge.DeadlineExpired) as caught: obj.execute(self.claim('running'))
            self.assertNotIsInstance(caught.exception, bridge.DeviceAuthError)
            self.assertNotIsInstance(caught.exception, bridge.RPCDisconnected)
            self.assertEqual(obj.rpc.calls, [('turn/interrupt', {'threadId': 'thread-id', 'turnId': 'turn-existing'})])
            self.assertEqual(obj.rpc.deadlines, [90 + bridge.RUN_ENDING_SECONDS])
            self.assertEqual(http.opener.open.call_args.kwargs['timeout'], 10)
            self.assertEqual(obj.state['jobs']['request-id']['deadline'], 90)


class OfflineHistoryTests(unittest.TestCase):
    thread_id = '01a1f24f-1e80-7fe3-8e7e-c37e53786afc'
    offline_id = '3f030485-c664-4714-9bf5-c8deea5109f1'
    second_id = '01a20013-ba64-77a2-9796-3b3bf562ccf4'
    request_id = '01a20b9a-97f7-76d3-a9db-6f70fd7d1bfa'

    def entry(self, **changes):
        job = {'id': self.offline_id, 'thread_id': self.thread_id, 'executor': 'api', 'status': 'completed',
               'content': '手机离线问题', 'answer': '这是已经完成的 API 答复',
               'created_at': '2026-11-24T03:00:00Z', 'updated_at': '2026-11-24T03:00:05Z'}
        job.update(changes)
        return job

    def claim(self, status='claimed', **changes):
        job = {'id': self.request_id, 'thread_id': self.thread_id, 'executor': 'desktop',
               'status': status, 'content': '这是当前唯一的新问题'}
        job.update(changes)
        return {'lease': 'test-lease', 'job': job}

    def fixture(self, path, entries=()):
        obj = BridgeTests.fixture(self, path)
        obj.roots = {os.path.normcase(str(Path(path).resolve())): 'yia-blog'}
        obj.last_sync = bridge.time.monotonic(); obj.secrets = set()
        obj.offline_history_supported = False; obj.offline_history_ready = True
        thread = {'id': self.thread_id, 'cwd': path, 'status': {'type': 'idle'}, 'turns': []}
        obj.rpc = FakeRPC(lambda method, params: {'thread': dict(thread)} if method in ('thread/read', 'thread/resume') else {})
        obj.http = FakeHTTP(lambda method, data: {'offline_history': True} if method == 'heartbeat' else
                            {'jobs': list(entries)} if method == 'offline-history' else None)
        return obj

    def archive_path(self, root):
        return Path(root).joinpath(*bridge.OFFLINE_ARCHIVE_PARTS, self.thread_id + '.md')

    def directory_link(self, source, destination):
        if os.name == 'nt':
            result = subprocess.run(['cmd.exe', '/d', '/c', 'mklink', '/J', str(source), str(destination)], capture_output=True,
                                    timeout=10, creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
            if result.returncode:
                self.skipTest('Windows junction creation is unavailable for the isolated fixture')
        else:
            source.symlink_to(destination, target_is_directory=True)

    def test_capability_pulls_readonly_metadata_and_archives_without_a_model_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()])
            with patch.object(obj, 'sync') as sync:
                obj.once()
            self.assertEqual([method for method, _ in obj.http.calls], ['heartbeat', 'offline-history', 'claim'])
            self.assertEqual(obj.rpc.calls, [('thread/read', {'threadId': self.thread_id, 'includeTurns': False})])
            archive = self.archive_path(path)
            self.assertIn('这是已经完成的 API 答复', archive.read_text(encoding='utf-8'))
            data, _ = bridge.read_offline_archive(archive, self.thread_id, 'yia-blog')
            self.assertEqual([job['id'] for job in data['jobs']], [self.offline_id])
            self.assertEqual(obj.state['jobs'], {})
            self.assertFalse(obj.state_path.exists())
            self.assertTrue(obj.offline_history_ready)
            sync.assert_not_called()

    def test_non_uuid_thread_identity_matches_server_contract_and_preserves_reference(self):
        self.thread_id = 'thread-00000000001'
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()])
            obj.pull_offline_history()
            prompt, ids = obj.offline_context(self.thread_id, {'id': self.thread_id, 'cwd': path}, '当前问题')
            self.assertTrue(self.archive_path(path).is_file())
            self.assertIn('这是已经完成的 API 答复', prompt)
            self.assertEqual(ids, [self.offline_id])
            self.assertTrue(prompt.endswith('当前唯一的新请求：\n当前问题'))
            self.assertFalse(any(method in ('thread/resume', 'turn/start') for method, _ in obj.rpc.calls))

    def test_new_question_downloads_answers_completed_between_first_pull_and_claim(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            history_reads = []
            def http(method, data):
                if method == 'heartbeat': return {'offline_history': True}
                if method == 'offline-history':
                    history_reads.append(True)
                    return {'jobs': [] if len(history_reads) == 1 else [self.entry()]}
                if method == 'claim': return self.claim()
                return None
            obj.http = FakeHTTP(http)
            thread = {'id': self.thread_id, 'cwd': path, 'status': {'type': 'idle'}, 'turns': []}
            obj.rpc = FakeRPC(lambda method, params: {'thread': thread} if method in ('thread/read', 'thread/resume') else
                              {'turn': {'id': 'new-desktop-turn'}} if method == 'turn/start' else {})
            with patch.object(obj, 'sync'), patch.object(bridge, 'hydrate', return_value=thread), patch.object(obj, 'watch_turn'):
                obj.once()
            self.assertEqual(len(history_reads), 2)
            starts = [params for method, params in obj.rpc.calls if method == 'turn/start']
            self.assertEqual(len(starts), 1)
            prompt = starts[0]['input'][0]['text']
            self.assertIn('这是已经完成的 API 答复', prompt)
            self.assertTrue(prompt.endswith('当前唯一的新请求：\n这是当前唯一的新问题'))
            self.assertEqual(obj.state['jobs'][self.request_id]['offline_ids'], [self.offline_id])

    def test_second_history_download_failure_keeps_new_question_unstarted(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            history_reads = []
            def http(method, data):
                if method == 'heartbeat': return {'offline_history': True}
                if method == 'offline-history':
                    history_reads.append(True)
                    if len(history_reads) == 2: raise bridge.BridgeError('fixture second download failure')
                    return {'jobs': []}
                if method == 'claim': return self.claim()
                return None
            obj.http = FakeHTTP(http)
            thread = {'id': self.thread_id, 'cwd': path, 'status': {'type': 'idle'}, 'turns': []}
            obj.rpc = FakeRPC(lambda method, params: {'thread': thread} if method == 'thread/resume' else {})
            with patch.object(obj, 'sync'), patch.object(bridge, 'hydrate', return_value=thread):
                obj.once()
            self.assertEqual(len(history_reads), 2)
            self.assertEqual(obj.state['jobs'], {})
            self.assertFalse(any(method == 'turn/start' for method, _ in obj.rpc.calls))
            reports = [data for method, data in obj.http.calls if method == 'report']
            self.assertEqual([report['phase'] for report in reports], ['queued'])

    def test_old_heartbeat_has_no_new_endpoint_or_execution_side_effect(self):
        for heartbeat in (None, {}, {'offline_history': False}, {'offline_history': 'true'}, {'offline_history': 1}):
            with self.subTest(heartbeat=heartbeat), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                obj.http = FakeHTTP(lambda method, data: heartbeat if method == 'heartbeat' else None)
                with patch.object(obj, 'sync'):
                    obj.once()
                self.assertEqual([method for method, _ in obj.http.calls], ['heartbeat', 'claim'])
                self.assertEqual(obj.rpc.calls, [])
                self.assertFalse(self.archive_path(path).exists())

    def test_api_or_unknown_executor_is_rejected_before_any_rpc_or_report(self):
        for executor in ('api', 'unexpected', None):
            with self.subTest(executor=executor), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                with self.assertRaises(bridge.BridgeError): obj.execute(self.claim(executor=executor))
                self.assertEqual(obj.rpc.calls, [])
                self.assertEqual(obj.http.calls, [])
                self.assertEqual(obj.state['jobs'], {})
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            obj.http = FakeHTTP(lambda method, data: self.claim(executor='api') if method == 'claim' else None)
            with patch.object(obj, 'sync'):
                with self.assertRaises(bridge.BridgeError): obj.once()
            self.assertEqual(obj.rpc.calls, [])

    def test_repeated_or_shorter_history_preserves_every_archived_message_without_rewriting(self):
        with tempfile.TemporaryDirectory() as path:
            first, second = self.entry(), self.entry(id=self.second_id, content='第二条手机问题', created_at='2026-11-24T03:00:01Z')
            obj = self.fixture(path, [first, second]); obj.pull_offline_history()
            archive = self.archive_path(path); before = archive.read_bytes()
            obj.http = FakeHTTP(lambda method, data: {'jobs': [second]})
            with patch.object(bridge.os, 'replace', wraps=bridge.os.replace) as replace:
                obj.pull_offline_history()
            replace.assert_not_called()
            self.assertEqual(archive.read_bytes(), before)
            obj.http = FakeHTTP(lambda method, data: {'jobs': [self.entry(answer='同编号的答复被改写')]})
            with self.assertRaises(bridge.BridgeError): obj.pull_offline_history()
            self.assertEqual(archive.read_bytes(), before)

    def test_bad_response_entry_and_escaping_identity_are_rejected_without_local_writes(self):
        changes = ({'thread_id': '../../escape'}, {'id': '../invalid'}, {'executor': 'desktop'}, {'status': 'running'},
                   {'created_at': '2026-11-24T03:00:00'}, {'updated_at': '2026-11-24T02:59:59Z'},
                   {'content': 'x' * 4001}, {'answer': 'x' * 12001}, {'answer': '\ud800'}, {'content': ''})
        for change in changes:
            with self.subTest(change=list(change)), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path, [self.entry(**change)])
                with self.assertRaises(bridge.BridgeError): obj.pull_offline_history()
                self.assertEqual(obj.rpc.calls, [])
                self.assertFalse(Path(path).joinpath(*bridge.OFFLINE_ARCHIVE_PARTS).exists())
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()] * (bridge.OFFLINE_MAX_JOBS + 1))
            with self.assertRaises(bridge.BridgeError): obj.pull_offline_history()
            self.assertEqual(obj.rpc.calls, [])

    def test_foreign_root_child_thread_and_metadata_mismatch_do_not_create_archives(self):
        with tempfile.TemporaryDirectory() as path, tempfile.TemporaryDirectory() as outside:
            cases = ({'id': self.thread_id, 'cwd': outside},
                     {'id': self.thread_id, 'cwd': path, 'parentThreadId': self.second_id},
                     {'id': self.second_id, 'cwd': path})
            for thread in cases:
                with self.subTest(thread=thread):
                    obj = self.fixture(path, [self.entry()]); obj.rpc = FakeRPC(lambda method, params: {'thread': thread})
                    with self.assertRaises(bridge.BridgeError): obj.pull_offline_history()
                    self.assertFalse(self.archive_path(path).exists())
                    self.assertFalse(self.archive_path(outside).exists())

    def test_junction_or_symlink_inside_private_directory_cannot_escape_registered_root(self):
        with tempfile.TemporaryDirectory() as path, tempfile.TemporaryDirectory() as outside:
            link = Path(path) / '.private'; sentinel = Path(outside) / 'keep.txt'; sentinel.write_bytes(b'fixture user asset')
            self.directory_link(link, Path(outside))
            try:
                obj = self.fixture(path, [self.entry()])
                with self.assertRaises(bridge.BridgeError): obj.pull_offline_history()
                self.assertEqual(sentinel.read_bytes(), b'fixture user asset')
                self.assertFalse((Path(outside) / '99-归档').exists())
            finally:
                os.rmdir(link) if os.name == 'nt' else link.unlink()

    def test_preexisting_or_edited_archive_is_preserved(self):
        with tempfile.TemporaryDirectory() as path:
            archive = self.archive_path(path); archive.parent.mkdir(parents=True)
            for before in (b'user notes that must remain', bridge.render_offline_archive({'version': 1, 'thread_id': self.thread_id,
                         'workspace': 'yia-blog', 'jobs': [bridge.offline_job(self.entry())]}) + b'\nuser-added note'):
                with self.subTest(before=before[:20]):
                    archive.write_bytes(before)
                    with self.assertRaises(bridge.BridgeError): bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [self.entry()])
                    self.assertEqual(archive.read_bytes(), before)

    def test_file_and_entry_capacity_failures_preserve_existing_archive(self):
        with tempfile.TemporaryDirectory() as path:
            archive = bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [self.entry()])
            before = archive.read_bytes()
            with patch.object(bridge, 'OFFLINE_ARCHIVE_MAX_BYTES', len(before) + 20):
                with self.assertRaises(bridge.BridgeError):
                    bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [self.entry(id=self.second_id, answer='a' * 12000)])
            self.assertEqual(archive.read_bytes(), before)
            with patch.object(bridge, 'OFFLINE_ARCHIVE_MAX_JOBS', 1):
                with self.assertRaises(bridge.BridgeError): bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [self.entry(id=self.second_id)])
            self.assertEqual(archive.read_bytes(), before)

    def test_atomic_replace_failure_and_concurrent_user_edit_do_not_overwrite_old_text(self):
        with tempfile.TemporaryDirectory() as path:
            archive = bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [self.entry()]); before = archive.read_bytes()
            second = self.entry(id=self.second_id)
            with patch.object(bridge.os, 'replace', side_effect=OSError('fixture disk failure')):
                with self.assertRaises(OSError): bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [second])
            self.assertEqual(archive.read_bytes(), before)
            self.assertEqual(list(archive.parent.glob('.offline-*.tmp')), [])
            with patch.object(bridge.os, 'fsync', side_effect=lambda descriptor: archive.write_bytes(b'concurrent user edit')):
                with self.assertRaises(bridge.BridgeError): bridge.merge_offline_archive(path, self.thread_id, 'yia-blog', [second])
            self.assertEqual(archive.read_bytes(), b'concurrent user edit')
            self.assertEqual(list(archive.parent.glob('.offline-*.tmp')), [])

    def test_new_question_attaches_only_completed_reference_and_persists_ids_before_start(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()]); obj.pull_offline_history()
            obj.rpc.calls.clear(); intents = []
            def accept(method, params):
                if method == 'thread/resume': return {'thread': {'id': self.thread_id, 'cwd': path}}
                if method == 'turn/start':
                    intents.append(json.loads(obj.state_path.read_text(encoding='utf-8'))['jobs'][self.request_id])
                    return {'turn': {'id': 'accepted-new-turn'}}
                return {}
            obj.rpc = FakeRPC(accept)
            with patch.object(bridge, 'hydrate', return_value={'cwd': path, 'turns': []}), patch.object(obj, 'watch_turn'):
                obj.execute(self.claim())
            calls = [params for method, params in obj.rpc.calls if method == 'turn/start']
            self.assertEqual(len(calls), 1)
            prompt = calls[0]['input'][0]['text']
            self.assertIn('这是已经完成的 API 答复', prompt)
            self.assertIn(str(self.archive_path(path)), prompt)
            self.assertTrue(prompt.endswith('当前唯一的新请求：\n这是当前唯一的新问题'))
            self.assertEqual(calls[0]['clientUserMessageId'], self.request_id)
            self.assertEqual(intents[0]['offline_ids'], [self.offline_id])
            self.assertEqual(intents[0]['phase'], 'intent')
            self.assertEqual(obj.state['jobs'][self.request_id]['phase'], 'started')
            next_prompt, ids = obj.offline_context(self.thread_id, {'id': self.thread_id, 'cwd': path}, '下一个新问题', {'accepted-new-turn'})
            self.assertEqual((next_prompt, ids), ('下一个新问题', []))

    def test_reference_is_provided_again_when_its_previous_turn_is_not_in_visible_history(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()]); obj.pull_offline_history()
            obj.state['jobs'][self.request_id] = {'thread': self.thread_id, 'turn': 'older-branch-turn',
                                                'phase': 'completed', 'offline_ids': [self.offline_id]}
            prompt, ids = obj.offline_context(self.thread_id, {'id': self.thread_id, 'cwd': path}, '真正的新问题', {'different-visible-turn'})
            self.assertIn('这是已经完成的 API 答复', prompt)
            self.assertEqual(ids, [self.offline_id])
            self.assertTrue(prompt.endswith('当前唯一的新请求：\n真正的新问题'))
            self.assertFalse(any(method == 'turn/start' for method, _ in obj.rpc.calls))

    def test_long_offline_records_have_a_bounded_excerpt_and_full_record_path(self):
        with tempfile.TemporaryDirectory() as path:
            job = self.entry(content='问' * 4000, answer='答' * 12000)
            obj = self.fixture(path, [job]); obj.pull_offline_history()
            prompt, ids = obj.offline_context(self.thread_id, {'id': self.thread_id, 'cwd': path}, '当前问题')
            self.assertLessEqual(len(prompt) - len('当前问题'), bridge.OFFLINE_CONTEXT_MAX_RUNES)
            self.assertIn(str(self.archive_path(path)), prompt)
            self.assertEqual(ids, [self.offline_id])
            archive, _ = bridge.read_offline_archive(self.archive_path(path), self.thread_id, 'yia-blog')
            self.assertEqual(archive['jobs'][0]['answer'], '答' * 12000)

    def test_escaped_offline_records_fit_without_blocking_the_next_question(self):
        for character in ('"', '\\', '\x01'):
            with self.subTest(character=repr(character)), tempfile.TemporaryDirectory() as path:
                job = self.entry(content=character * 4000, answer=character * 12000)
                obj = self.fixture(path, [job]); obj.pull_offline_history()
                before = self.archive_path(path).read_bytes()
                prompt, ids = obj.offline_context(self.thread_id, {'id': self.thread_id, 'cwd': path}, '当前问题')
                self.assertLessEqual(len(prompt) - len('当前问题'), bridge.OFFLINE_CONTEXT_MAX_RUNES)
                self.assertIn(str(self.archive_path(path)), prompt)
                self.assertTrue(prompt.endswith('当前唯一的新请求：\n当前问题'))
                self.assertEqual(ids, [self.offline_id])
                excerpt = json.loads(prompt[prompt.index('{'):prompt.rindex('}') + 1])
                self.assertTrue(excerpt['question'] and job['content'].startswith(excerpt['question']))
                self.assertTrue(excerpt['api_answer_excerpt'] and job['answer'].startswith(excerpt['api_answer_excerpt']))
                self.assertEqual(self.archive_path(path).read_bytes(), before)
                self.assertEqual(obj.state['jobs'], {})
                self.assertFalse(any(method in ('thread/resume', 'turn/start') for method, _ in obj.rpc.calls))

    def test_tight_reference_budget_keeps_the_archive_path_and_uncovered_ids(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()]); obj.pull_offline_history()
            thread = {'id': self.thread_id, 'cwd': path}
            prompt, _ = obj.offline_context(self.thread_id, thread, '当前问题')
            block = prompt[prompt.index('{'):prompt.rindex('}') + 1]
            reference_budget = len(prompt) - len(block) - len('当前问题')
            before = self.archive_path(path).read_bytes()
            with patch.object(bridge, 'OFFLINE_CONTEXT_MAX_RUNES', reference_budget):
                shortened, ids = obj.offline_context(self.thread_id, thread, '当前问题')
            self.assertLessEqual(len(shortened) - len('当前问题'), reference_budget)
            self.assertIn(str(self.archive_path(path)), shortened)
            self.assertTrue(shortened.endswith('当前唯一的新请求：\n当前问题'))
            self.assertEqual(ids, [])
            self.assertEqual(self.archive_path(path).read_bytes(), before)
            self.assertEqual(obj.state['jobs'], {})

    def test_ambiguous_start_retains_offline_ids_and_recovery_never_starts_again(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path, [self.entry()]); obj.pull_offline_history()
            def lost_start(method, params):
                if method == 'thread/resume': return {'thread': {'id': self.thread_id, 'cwd': path}}
                raise bridge.RPCDisconnected(method)
            obj.rpc = FakeRPC(lost_start)
            with patch.object(bridge, 'hydrate', return_value={'cwd': path, 'turns': []}):
                with self.assertRaises(bridge.RPCDisconnected): obj.execute(self.claim())
            record = obj.state['jobs'][self.request_id]
            self.assertEqual(record['phase'], 'intent'); self.assertEqual(record['offline_ids'], [self.offline_id])
            deadline = record['deadline']; obj.rpc = FakeRPC()
            accepted = {'id': 'accepted-new-turn', 'status': 'completed', 'items': [{'type': 'userMessage', 'clientId': self.request_id}]}
            with patch.object(bridge, 'hydrate', return_value={'cwd': path, 'turns': [accepted]}), patch.object(obj, 'sync'):
                obj.execute(self.claim('running'))
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(record['deadline'], deadline)
            self.assertEqual(record['offline_ids'], [self.offline_id])
            self.assertEqual(record['phase'], 'completed')

    def test_history_download_failure_queues_new_question_without_starting(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def http(method, data):
                if method == 'heartbeat': return {'offline_history': True}
                if method == 'offline-history': raise bridge.BridgeError('fixture lost history response')
                if method == 'claim': return self.claim()
                return None
            obj.http = FakeHTTP(http)
            with patch.object(obj, 'sync'), patch.object(bridge, 'hydrate') as hydrate:
                obj.once()
            hydrate.assert_not_called()
            self.assertFalse(obj.offline_history_ready)
            self.assertFalse(any(method in ('thread/resume', 'turn/start') for method, _ in obj.rpc.calls))
            reports = [data for method, data in obj.http.calls if method == 'report']
            self.assertEqual([report['phase'] for report in reports], ['queued'])
            self.assertEqual(obj.state['jobs'], {})

    def test_failed_download_does_not_block_recovery_of_an_accepted_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.offline_history_supported = True; obj.offline_history_ready = False
            obj.state['jobs'][self.request_id] = {'phase': 'started', 'thread': self.thread_id, 'turn': 'accepted-new-turn',
                                                'deadline': bridge.time.time() + 100, 'offline_ids': [self.offline_id]}
            accepted = {'id': 'accepted-new-turn', 'status': 'completed', 'items': []}
            with patch.object(bridge, 'hydrate', return_value={'cwd': path, 'turns': [accepted]}), patch.object(obj, 'sync'):
                obj.execute(self.claim('running', turn_id='accepted-new-turn'))
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'completed')

    def test_revoked_history_permission_stops_before_claim_and_does_not_start(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            def http(method, data):
                if method == 'heartbeat': return {'offline_history': True}
                raise bridge.DeviceAuthError('fixture device revoked')
            obj.http = FakeHTTP(http)
            with patch.object(obj, 'sync'):
                with self.assertRaises(bridge.DeviceAuthError): obj.once()
            self.assertEqual([method for method, _ in obj.http.calls], ['heartbeat', 'offline-history'])
            self.assertEqual(obj.rpc.calls, [])

    def history(self, path, turns, updated=100):
        return {'id': self.thread_id, 'cwd': path, 'updatedAt': updated, 'turns': turns}

    def completed_turn(self, identity='reliable-completed-turn'):
        return {'id': identity, 'status': 'completed', 'items': [{'type': 'userMessage', 'id': identity + '-message',
                                                                'content': [{'type': 'text', 'text': 'fixture completed text'}]}]}

    def sync_rpc(self, thread):
        return FakeRPC(lambda method, params: {'data': [] if params['archived'] else [thread], 'nextCursor': None} if method == 'thread/list' else
                       {'thread': thread} if method == 'thread/read' else
                       {'data': thread['turns'], 'nextCursor': None} if method == 'thread/turns/list' else {})

    def test_successful_sync_advances_checkpoint_only_to_a_reliable_completed_turn(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            newest = self.completed_turn('newest-reliable-turn')
            failed = {'id': 'later-failed-turn', 'status': 'failed', 'items': []}
            thread = self.history(path, [self.completed_turn(), newest, failed])
            obj.rpc = self.sync_rpc(thread)
            obj.sync()
            self.assertEqual(obj.state['history_checkpoints'], {self.thread_id: newest['id']})
            saved = json.loads(obj.state_path.read_text(encoding='utf-8'))
            self.assertEqual(saved['history_checkpoints'], obj.state['history_checkpoints'])
            self.assertEqual([method for method, _ in obj.http.calls].count('sync'), 1)
            self.assertEqual(obj.state['sync'][self.thread_id], 100)

    def test_failed_website_sync_does_not_commit_a_new_checkpoint_or_watermark(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.rpc = self.sync_rpc(self.history(path, [self.completed_turn()]))
            def fail(method, data):
                if method == 'sync': raise bridge.BridgeError('fixture website sync failed')
                return None
            obj.http = FakeHTTP(fail)
            with self.assertRaises(bridge.BridgeError): obj.sync((self.thread_id,))
            self.assertNotIn('history_checkpoints', obj.state)
            self.assertEqual(obj.state['sync'], {})
            self.assertFalse(obj.state_path.exists())

    def test_newer_timestamp_without_previous_anchor_never_overwrites_website_snapshot(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            obj.state['history_checkpoints'] = {self.thread_id: 'missing-reliable-turn'}
            obj.state['sync'][self.thread_id] = 100
            obj.rpc = self.sync_rpc(self.history(path, [self.completed_turn('different-old-turn')], updated=200))
            before = json.dumps(obj.state, sort_keys=True)
            obj.sync()
            self.assertFalse(any(method == 'sync' for method, _ in obj.http.calls))
            self.assertEqual(json.dumps(obj.state, sort_keys=True), before)
            with self.assertRaises(bridge.HistoryChanged): obj.sync((self.thread_id,))
            self.assertFalse(any(method == 'sync' for method, _ in obj.http.calls))
            self.assertEqual(json.dumps(obj.state, sort_keys=True), before)

    def test_new_desktop_request_with_missing_history_anchor_is_queued_without_start(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.state['history_checkpoints'] = {self.thread_id: 'missing-reliable-turn'}
            thread = self.history(path, [self.completed_turn('different-old-turn')], updated=200)
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(self.claim())
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(obj.state['jobs'], {})
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertEqual(obj.http.calls[-1][1]['message'], bridge.HISTORY_CHANGED_MESSAGE)

    def test_recovery_and_observation_of_changed_history_report_uncertain_without_replay_or_interrupt(self):
        for observe in (False, True):
            with self.subTest(observe=observe), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path); obj.state['history_checkpoints'] = {self.thread_id: 'missing-reliable-turn'}
                deadline = bridge.time.time() + 100
                obj.state['jobs'][self.request_id] = {'phase': 'started', 'thread': self.thread_id, 'turn': 'accepted-new-turn', 'deadline': deadline}
                thread = self.history(path, [self.completed_turn('different-old-turn')], updated=200)
                with patch.object(bridge, 'hydrate', return_value=thread), patch.object(obj, 'sync') as sync:
                    if observe:
                        obj.watch_turn(self.claim('running'), 'accepted-new-turn', deadline)
                    else:
                        obj.execute(self.claim('running', turn_id='accepted-new-turn'))
                sync.assert_not_called()
                self.assertEqual(obj.rpc.calls, [])
                self.assertEqual(obj.http.calls[-1][1]['phase'], 'uncertain')
                self.assertEqual(obj.http.calls[-1][1]['turn_id'], 'accepted-new-turn')
                self.assertEqual(obj.state['jobs'][self.request_id]['deadline'], deadline)

    def test_old_state_establishes_a_baseline_from_complete_current_history_without_recovering_or_starting(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            thread = self.history(path, [self.completed_turn()]); thread['status'] = {'type': 'active'}
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(self.claim())
            self.assertEqual(obj.state['history_checkpoints'], {self.thread_id: 'reliable-completed-turn'})
            self.assertEqual(obj.state['jobs'], {})
            self.assertEqual(obj.rpc.calls, [])
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertNotIn('restored', json.dumps(obj.state))

    def test_old_sync_watermark_still_loads_history_once_to_establish_initial_checkpoint(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.state['sync'][self.thread_id] = 100
            obj.rpc = self.sync_rpc(self.history(path, [self.completed_turn()]))
            obj.sync()
            self.assertEqual(obj.state['history_checkpoints'], {self.thread_id: 'reliable-completed-turn'})
            self.assertEqual([method for method, _ in obj.rpc.calls].count('thread/read'), 1)
            self.assertEqual([method for method, _ in obj.http.calls].count('sync'), 1)


class SyncIsolationTests(unittest.TestCase):
    def fixture(self, path):
        obj = BridgeTests.fixture(self, path)
        obj.roots = {os.path.normcase(str(Path(path).resolve())): 'yia-blog'}
        obj.secrets = set(); obj.last_sync = 0
        return obj

    def thread(self, path, identity, text='fixture complete text', turn_count=1):
        return {'id': identity, 'cwd': path, 'updatedAt': 200, 'status': {'type': 'idle'},
                'turns': [{'id': identity + '-turn-' + str(index), 'status': 'completed', 'error': None,
                           'startedAt': 10 + index, 'completedAt': 20 + index,
                           'items': [{'id': identity + '-user-' + str(index), 'type': 'userMessage',
                                      'clientId': 'fixture-message-' + str(index), 'content': [{'type': 'text', 'text': text}]},
                                     {'id': identity + '-answer-' + str(index), 'type': 'agentMessage',
                                      'phase': 'final_answer', 'text': 'fixture answer ' + str(index)},
                                     {'id': identity + '-tool-' + str(index), 'type': 'commandExecution',
                                      'aggregatedOutput': 'fixture tool result ' + str(index)}]}
                          for index in range(turn_count)]}

    def rpc(self, threads, bad=None, failure=None):
        by_id = {thread['id']: thread for thread in threads}
        def reply(method, params):
            if method == 'thread/list':
                return {'data': [] if params.get('archived') else list(by_id.values()), 'nextCursor': None}
            if method == 'thread/unsubscribe':
                return {'status': 'notSubscribed'}
            if method == 'thread/read':
                return { 'thread': {key: value for key, value in by_id[params['threadId']].items() if key != 'turns'} }
            if method == 'thread/turns/list':
                if params['threadId'] == bad and failure is not None:
                    raise failure
                self.assertEqual((params['limit'], params['sortDirection'], params['itemsView']), (10, 'asc', 'full'))
                turns = by_id[params['threadId']]['turns']
                offset = int(params.get('cursor') or 0)
                end = offset + params['limit']
                return {'data': turns[offset:end], 'nextCursor': str(end) if end < len(turns) else None}
            raise AssertionError('Unexpected fixture RPC method: ' + method)
        return FakeRPC(reply)

    def seed_old_state(self, obj, bad):
        obj.state['sync'][bad['id']] = 100
        obj.state['history_checkpoints'] = {bad['id']: bad['turns'][0]['id']}
        obj.state['jobs']['fixture-accepted'] = {'phase': 'started', 'thread': 'unrelated-thread',
                                               'turn': 'fixture-existing-turn', 'deadline': 1234567890}

    def assert_background_claims(self, obj, bad, good):
        accepted = dict(obj.state['jobs']['fixture-accepted'])
        claim = {'lease': 'fixture-lease', 'job': {'id': 'fixture-request', 'thread_id': good['id'],
                 'status': 'claimed', 'executor': 'desktop', 'content': 'fixture current request'}}
        obj.http = FakeHTTP(lambda method, data: claim if method == 'claim' else None)
        with patch.object(obj, 'execute') as execute:
            obj.once()
        execute.assert_called_once_with(claim)
        self.assertEqual(obj.state['sync'][bad['id']], 100)
        self.assertEqual(obj.state['history_checkpoints'][bad['id']], bad['turns'][0]['id'])
        self.assertEqual(obj.state['sync'][good['id']], good['updatedAt'])
        self.assertEqual(obj.state['jobs'], {'fixture-accepted': accepted})
        self.assertEqual([data['id'] for method, data in obj.http.calls if method == 'sync'], [good['id']])
        self.assertEqual(obj.http.calls[-1][0], 'claim')
        self.assertGreater(obj.last_sync, 0)
        self.assertFalse(any(method in ('thread/resume', 'turn/start', 'turn/interrupt') for method, _ in obj.rpc.calls))
        saved = json.loads(obj.state_path.read_text(encoding='utf-8'))
        self.assertEqual(saved['sync'][bad['id']], 100)
        self.assertEqual(saved['jobs'], {'fixture-accepted': accepted})

    def test_smaller_full_pages_merge_every_turn_item_and_field_without_truncation(self):
        with tempfile.TemporaryDirectory() as path:
            thread = self.thread(path, 'fixture-long-thread', turn_count=23)
            rpc = self.rpc([thread])
            actual = bridge.hydrate(rpc, thread['id'])
            self.assertEqual(actual, thread)
            self.assertEqual([params['cursor'] for method, params in rpc.calls if method == 'thread/turns/list'], [None, '10', '20'])
            self.assertEqual(sum(len(turn['items']) for turn in actual['turns']), 69)
            self.assertEqual(rpc.calls[0], ('thread/read', {'threadId': thread['id'], 'includeTurns': False}))

    def test_background_rpc_rejection_preserves_old_snapshot_and_reaches_claim(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            bad, good = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread')
            self.seed_old_state(obj, bad)
            obj.rpc = self.rpc([bad, good], bad['id'], bridge.RPCError('thread/turns/list', -32603))
            self.assert_background_claims(obj, bad, good)

    def test_background_snapshot_budget_failure_preserves_old_snapshot_and_reaches_claim(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            bad, good = self.thread(path, 'fixture-bad-thread', text='x' * 5000), self.thread(path, 'fixture-good-thread')
            self.seed_old_state(obj, bad)
            obj.rpc = self.rpc([bad, good])
            with patch.object(bridge.exporter, 'MAX_FILE', 1024):
                self.assert_background_claims(obj, bad, good)

    def test_background_readonly_data_or_removed_path_failure_keeps_old_state_and_claims(self):
        for fault in ('missing_page', 'missing_timestamp', 'invalid_timestamp', 'removed_path'):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                bad, good = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread')
                self.seed_old_state(obj, bad)
                obj.rpc = self.rpc([bad, good])
                original = obj.rpc.handler
                def reply(method, params):
                    value = original(method, params)
                    if params.get('threadId') == bad['id']:
                        if fault == 'missing_page' and method == 'thread/turns/list':
                            return {}
                        if method == 'thread/read':
                            if fault == 'missing_timestamp': value['thread'].pop('updatedAt')
                            elif fault == 'invalid_timestamp': value['thread']['updatedAt'] = 'fixture invalid timestamp'
                            elif fault == 'removed_path': value['thread']['cwd'] = str(Path(path) / 'fixture-removed-root')
                    return value
                obj.rpc.handler = reply
                self.assert_background_claims(obj, bad, good)

    def test_background_disconnect_rebuilds_only_its_rpc_and_reaches_claim(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            bad, good = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread')
            self.seed_old_state(obj, bad)
            old = self.rpc([bad, good], bad['id'], bridge.RPCDisconnected('thread/turns/list'))
            replacement = self.rpc([bad, good])
            obj.rpc = old
            with patch.object(bridge, 'local_rpc', return_value=replacement) as connect:
                self.assert_background_claims(obj, bad, good)
            connect.assert_called_once_with(obj.settings)
            self.assertTrue(old.closed)
            self.assertIs(obj.rpc, replacement)
            self.assertEqual([params['threadId'] for method, params in replacement.calls if method == 'thread/read'], [good['id']])
            self.assertFalse(any(method in ('thread/resume', 'turn/start', 'turn/interrupt') for method, _ in old.calls))

    def test_selected_sync_failure_never_reports_terminal_completion_or_reconnects(self):
        for failure in ('rpc', 'disconnect', 'snapshot', 'missing_field'):
            with self.subTest(failure=failure), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                thread = self.thread(path, 'fixture-selected-thread', text='x' * 5000 if failure == 'snapshot' else 'fixture text')
                error = bridge.RPCDisconnected('thread/turns/list') if failure == 'disconnect' else bridge.RPCError('thread/turns/list', -32603)
                obj.rpc = self.rpc([thread], thread['id'], error if failure in ('rpc', 'disconnect') else None)
                if failure == 'missing_field':
                    original = obj.rpc.handler
                    def reply(method, params):
                        value = original(method, params)
                        if method == 'thread/read': value['thread'].pop('updatedAt')
                        return value
                    obj.rpc.handler = reply
                claim = {'lease': 'fixture-lease', 'job': {'id': 'fixture-request', 'thread_id': thread['id']}}
                obj.state['jobs'][claim['job']['id']] = {'phase': 'started', 'thread': thread['id'],
                                                       'turn': thread['turns'][0]['id'], 'deadline': 1234567890}
                before = json.dumps(obj.state, sort_keys=True)
                expected = bridge.BridgeError if failure == 'snapshot' else KeyError if failure == 'missing_field' else type(error)
                with patch.object(bridge, 'local_rpc') as connect, patch.object(bridge.exporter, 'MAX_FILE', 1024):
                    with self.assertRaises(expected):
                        obj.finish_turn(claim, thread['turns'][0], deadline=bridge.time.monotonic() + 20)
                connect.assert_not_called()
                self.assertEqual(obj.http.calls, [])
                self.assertEqual(json.dumps(obj.state, sort_keys=True), before)
                self.assertFalse(obj.state_path.exists())

    def test_device_revocation_during_sync_stops_before_next_thread_or_claim(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            bad, good, later = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread'), self.thread(path, 'fixture-later-thread')
            self.seed_old_state(obj, bad)
            before = json.dumps(obj.state, sort_keys=True)
            obj.rpc = self.rpc([bad, good, later], bad['id'], bridge.RPCError('thread/turns/list', -32603))
            heartbeats = []
            def revoked(method, data):
                if method == 'heartbeat':
                    heartbeats.append(True)
                    if len(heartbeats) == 2:
                        raise bridge.DeviceAuthError('fixture revoked')
                return None
            obj.http = FakeHTTP(revoked)
            with self.assertRaises(bridge.DeviceAuthError): obj.once()
            self.assertEqual([method for method, _ in obj.http.calls], ['heartbeat', 'heartbeat'])
            self.assertFalse(any(method == 'thread/read' and params['threadId'] == later['id'] for method, params in obj.rpc.calls))
            self.assertEqual(json.dumps(obj.state, sort_keys=True), before)

    def test_reconnect_failure_propagates_without_claim_or_state_change(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            bad, good = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread')
            self.seed_old_state(obj, bad)
            before = json.dumps(obj.state, sort_keys=True)
            old = self.rpc([bad, good], bad['id'], bridge.RPCDisconnected('thread/turns/list'))
            obj.rpc = old
            with patch.object(bridge, 'local_rpc', side_effect=bridge.BridgeError('fixture reconnect failed')) as connect:
                with self.assertRaises(bridge.BridgeError): obj.once()
            connect.assert_called_once_with(obj.settings)
            self.assertTrue(old.closed)
            self.assertEqual(obj.last_sync, 0)
            self.assertEqual([method for method, _ in obj.http.calls], ['heartbeat'])
            self.assertEqual(json.dumps(obj.state, sort_keys=True), before)

    def test_background_read_or_reconnect_deadline_expiry_remains_failure(self):
        for stage in ('read', 'reconnect'):
            with self.subTest(stage=stage), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                bad, good = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread')
                self.seed_old_state(obj, bad)
                before = json.dumps(obj.state, sort_keys=True)
                clock = FakeClock()
                def reply(method, params):
                    if method == 'thread/list': return {'data': [bad, good], 'nextCursor': None}
                    if method == 'thread/read': return {'thread': bad}
                    if stage == 'read':
                        clock.advance(11)
                        return {'data': [], 'nextCursor': None}
                    raise bridge.RPCDisconnected(method)
                obj.rpc = FakeRPC(reply)
                replacement = self.rpc([bad, good])
                def reconnect(_):
                    clock.advance(11)
                    return replacement
                with patch.object(bridge.time, 'monotonic', side_effect=clock.read), patch.object(bridge, 'local_rpc', side_effect=reconnect) as connect:
                    with self.assertRaises(bridge.DeadlineExpired): obj.sync(deadline=110)
                self.assertEqual(connect.call_count, 1 if stage == 'reconnect' else 0)
                self.assertEqual(obj.http.calls, [])
                self.assertEqual(replacement.calls, [])
                self.assertEqual(json.dumps(obj.state, sort_keys=True), before)

    def test_last_archived_empty_or_failed_snapshot_cannot_hide_deadline_expiry(self):
        for result in ('empty', 'budget_failure'):
            with self.subTest(result=result), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                thread = self.thread(path, 'fixture-archived-thread')
                thread['turns'][0]['items'] = []
                self.seed_old_state(obj, thread)
                before = json.dumps(obj.state, sort_keys=True)
                obj.rpc = self.rpc([thread])
                original_reply = obj.rpc.handler
                def reply(method, params):
                    if method == 'thread/list':
                        return {'data': [thread] if params.get('archived') else [], 'nextCursor': None}
                    return original_reply(method, params)
                obj.rpc.handler = reply
                clock = FakeClock()
                original_snapshot = bridge.snapshot
                def slow_snapshot(*args):
                    clock.advance(11)
                    if result == 'budget_failure':
                        raise bridge.BridgeError('fixture late snapshot budget failure')
                    return original_snapshot(*args)
                with patch.object(bridge.time, 'monotonic', side_effect=clock.read), patch.object(bridge, 'snapshot', side_effect=slow_snapshot):
                    with self.assertRaises(bridge.DeadlineExpired): obj.sync(deadline=110)
                self.assertEqual(obj.http.calls, [])
                self.assertEqual(json.dumps(obj.state, sort_keys=True), before)
                self.assertFalse(obj.state_path.exists())


    def test_background_upload_failure_with_confirmed_catalog_reaches_claim(self):
        for stage in ('heartbeat', 'sync'):
            for cached in (False, True):
                with self.subTest(stage=stage, cached=cached), tempfile.TemporaryDirectory() as path:
                    obj = self.fixture(path)
                    bad, good = self.thread(path, 'fixture-bad-thread'), self.thread(path, 'fixture-good-thread')
                    self.seed_old_state(obj, bad)
                    obj.state['sync_titles'] = {bad['id']: 'previous accepted title'}
                    if cached:
                        obj.archive_catalog_supported = True
                        obj.state['catalog_archived'] = {bad['id']: False, good['id']: False}
                    jobs_before = json.dumps(obj.state['jobs'], sort_keys=True)
                    obj.rpc = self.rpc([bad, good])
                    claim = {'lease': 'fixture-lease', 'job': {'id': 'fixture-request', 'thread_id': good['id'],
                             'status': 'claimed', 'executor': 'desktop', 'content': 'fixture current request'}}
                    heartbeats = []
                    def reply(method, data):
                        if method == 'heartbeat':
                            heartbeats.append(True)
                            if stage == 'heartbeat' and len(heartbeats) == 2:
                                raise bridge.BridgeError('fixture body heartbeat failed')
                            return {'archive_catalog': True, 'offline_history': False}
                        if method == 'sync' and data['id'] == bad['id']:
                            raise bridge.BridgeError('fixture unrelated body upload failed')
                        return claim if method == 'claim' else None
                    obj.http = FakeHTTP(reply)
                    with patch.object(obj, 'execute') as execute, patch.object(bridge, 'local_rpc') as connect:
                        obj.once()
                    execute.assert_called_once_with(claim)
                    connect.assert_not_called()
                    self.assertEqual(obj.state['sync'][bad['id']], 100)
                    self.assertEqual(obj.state['sync_titles'][bad['id']], 'previous accepted title')
                    self.assertEqual(obj.state['history_checkpoints'][bad['id']], bad['turns'][0]['id'])
                    self.assertEqual(obj.state['sync'][good['id']], good['updatedAt'])
                    self.assertIs(obj.state['catalog_archived'][bad['id']], False)
                    self.assertEqual(json.dumps(obj.state['jobs'], sort_keys=True), jobs_before)
                    self.assertEqual(obj.http.calls[-1][0], 'claim')
                    self.assertGreater(obj.last_sync, 0)
                    self.assertFalse(any(method in ('thread/resume', 'turn/start', 'turn/interrupt') for method, _ in obj.rpc.calls))
                    saved = json.loads(obj.state_path.read_text(encoding='utf-8'))
                    self.assertEqual(saved['sync'][bad['id']], 100)
                    self.assertEqual(saved['sync_titles'][bad['id']], 'previous accepted title')
                    self.assertEqual(json.dumps(saved['jobs'], sort_keys=True), jobs_before)

    def test_upload_failure_without_trusted_catalog_or_with_auth_disconnect_deadline_stops_claim(self):
        for fault in ('unsupported-catalog', 'missing-catalog', 'invalid-catalog', 'changed-archive', 'catalog-failure', 'device-auth', 'rpc-disconnect', 'deadline'):
            with self.subTest(fault=fault), tempfile.TemporaryDirectory() as path:
                obj = self.fixture(path)
                bad = self.thread(path, 'fixture-bad-thread')
                self.seed_old_state(obj, bad)
                obj.rpc = self.rpc([bad])
                failure = bridge.DeviceAuthError('fixture revoked') if fault == 'device-auth' else \
                    bridge.RPCDisconnected('fixture sync') if fault == 'rpc-disconnect' else \
                    bridge.DeadlineExpired('fixture expired') if fault == 'deadline' else \
                    bridge.BridgeError('fixture upload failure')
                def reply(method, data):
                    if method == 'heartbeat':
                        return {'archive_catalog': fault != 'unsupported-catalog', 'offline_history': False}
                    if method == 'catalog' and fault == 'catalog-failure':
                        raise failure
                    if method == 'sync':
                        if fault == 'missing-catalog':
                            obj.state['catalog_archived'].pop(bad['id'], None)
                        elif fault == 'invalid-catalog':
                            obj.state['catalog_archived'] = None
                        elif fault == 'changed-archive':
                            obj.state['catalog_archived'][bad['id']] = True
                        raise failure
                    return None
                obj.http = FakeHTTP(reply)
                with patch.object(obj, 'execute') as execute, patch.object(bridge, 'local_rpc') as connect:
                    with self.assertRaises(type(failure)):
                        obj.once()
                execute.assert_not_called()
                connect.assert_not_called()
                self.assertFalse(any(method == 'claim' for method, _ in obj.http.calls))
                self.assertEqual(obj.state['sync'][bad['id']], 100)
                self.assertEqual(obj.state['history_checkpoints'][bad['id']], bad['turns'][0]['id'])
                self.assertEqual(obj.last_sync, 0)
                self.assertFalse(any(method in ('thread/resume', 'turn/start', 'turn/interrupt') for method, _ in obj.rpc.calls))

    def test_selected_body_upload_failure_preserves_started_job_without_completed_report(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            thread = self.thread(path, 'fixture-selected-thread')
            self.seed_old_state(obj, thread)
            obj.archive_catalog_supported = True
            obj.state['catalog_archived'] = {thread['id']: False}
            obj.rpc = self.rpc([thread])
            claim = {'lease': 'fixture-lease', 'job': {'id': 'fixture-request', 'thread_id': thread['id']}}
            obj.state['jobs'][claim['job']['id']] = {'phase': 'started', 'thread': thread['id'],
                                                    'turn': thread['turns'][0]['id'], 'deadline': 1234567890}
            jobs_before = json.dumps(obj.state['jobs'], sort_keys=True)
            def reply(method, data):
                if method == 'sync':
                    raise bridge.BridgeError('fixture selected body upload failed')
                return None
            obj.http = FakeHTTP(reply)
            with self.assertRaises(bridge.BridgeError):
                obj.finish_turn(claim, thread['turns'][0], deadline=bridge.time.monotonic() + 20)
            self.assertFalse(any(method in ('claim', 'report') for method, _ in obj.http.calls))
            self.assertEqual(json.dumps(obj.state['jobs'], sort_keys=True), jobs_before)
            self.assertEqual(obj.state['sync'][thread['id']], 100)
            self.assertFalse(any(method in ('thread/resume', 'turn/start', 'turn/interrupt') for method, _ in obj.rpc.calls))


class ExportTimestampTests(unittest.TestCase):
    def user(self, identity, **fields):
        return {'id': identity, 'type': 'userMessage', 'content': [{'type': 'text', 'text': identity}], **fields}

    def answer(self, identity, **fields):
        return {'id': identity, 'type': 'agentMessage', 'text': identity, **fields}

    def exported(self, items, **turn_fields):
        thread = {'updatedAt': 1800, 'turns': [{'items': items, **turn_fields}]}
        return bridge.exporter.text_messages(thread)

    def test_new_snapshot_watermark_does_not_move_old_desktop_messages_past_api_answers(self):
        desktop = [
            {'startedAt': 3600, 'completedAt': 3630,
             'items': [self.user('old-user'), self.answer('old-answer', phase='final_answer')]},
            {'startedAt': 4800, 'completedAt': 4830,
             'items': [self.user('new-user'), self.answer('new-answer', phase='final_answer')]},
        ]
        api = [
            {'id': 'api-user', 'create_at': '1970-01-01T01:10:00Z'},
            {'id': 'api-answer', 'create_at': '1970-01-01T01:10:30Z'},
        ]
        expected = ['old-user', 'old-answer', 'api-user', 'api-answer', 'new-user', 'new-answer']
        for updated in (5400, 86400):
            with self.subTest(updated=updated):
                exported = bridge.exporter.text_messages({'updatedAt': updated, 'turns': desktop})
                merged = sorted(exported + api, key=lambda message: bridge.exporter.dt.datetime.fromisoformat(message['create_at'].replace('Z', '+00:00')))
                self.assertEqual([message['id'] for message in merged], expected)
                self.assertEqual([message['create_at'] for message in exported], [
                    '1970-01-01T01:00:00Z', '1970-01-01T01:00:30Z',
                    '1970-01-01T01:20:00Z', '1970-01-01T01:20:30Z',
                ])

    def test_recorded_item_milliseconds_take_precedence_and_epoch_zero_is_valid(self):
        messages = self.exported([
            self.user('epoch-user', startedAtMs=0, completedAtMs=1000),
            self.answer('final', phase='final_answer', startedAtMs=1000, completedAtMs=1234),
            self.answer('partial', phase='partial_answer', startedAtMs=5678, completedAtMs=6000),
        ], startedAt=100, completedAt=200)
        self.assertEqual([message['create_at'] for message in messages], [
            '1970-01-01T00:00:00Z', '1970-01-01T00:00:01.234000Z', '1970-01-01T00:00:05.678000Z',
        ])

    def test_unknown_partial_and_commentary_do_not_inherit_turn_completion_time(self):
        messages = self.exported([
            self.answer('commentary', phase='commentary'),
            self.answer('partial', phase='partial_answer'),
            self.answer('unknown'),
            self.answer('null-phase', phase=None),
            self.answer('final', phase='final_answer'),
        ], startedAt=10, completedAt=20)
        self.assertEqual([message['create_at'] for message in messages], [
            '1970-01-01T00:00:10Z', '1970-01-01T00:00:10Z', '1970-01-01T00:00:10Z',
            '1970-01-01T00:00:10Z', '1970-01-01T00:00:20Z',
        ])

    def test_invalid_item_times_fall_back_to_recorded_turn_without_dropping_messages(self):
        for value in (None, False, True, '1234', float('nan'), float('inf'), -(10 ** 100), 10 ** 100):
            with self.subTest(value=repr(value)):
                messages = self.exported([self.user('retained', startedAtMs=value, completedAtMs=value)], startedAt=30, completedAt=40)
                self.assertEqual(messages[0]['id'], 'retained')
                self.assertEqual(messages[0]['create_at'], '1970-01-01T00:00:30Z')

    def test_other_recorded_endpoint_is_used_when_preferred_endpoint_is_unavailable(self):
        messages = self.exported([
            self.user('user', startedAtMs=None, completedAtMs=9000),
            self.answer('answer', phase='final_answer', completedAtMs=None, startedAtMs=11000),
            self.answer('zero-final', phase='final_answer'),
        ], startedAt=100, completedAt=0)
        self.assertEqual([message['create_at'] for message in messages], [
            '1970-01-01T00:00:09Z', '1970-01-01T00:00:11Z', '1970-01-01T00:00:00Z',
        ])

    def test_legacy_snapshot_without_recorded_times_keeps_compatibility_fallback(self):
        messages = self.exported([self.user('legacy-user'), self.answer('legacy-answer')], startedAt=None, completedAt=None)
        self.assertEqual([message['create_at'] for message in messages], [
            '1970-01-01T00:30:00Z', '1970-01-01T00:30:00Z',
        ])


class ArchiveCatalogCapabilityTests(unittest.TestCase):
    def fixture(self, path, clock, supported):
        obj = BridgeTests.fixture(self, path)
        obj.roots = {os.path.normcase(str(Path(path).resolve())): 'yia-blog'}
        obj.secrets = set()
        obj.last_sync = clock.now
        obj.state = {
            'sync': {'active-first': 100, 'active-second': 200, 'archived-thread': 1},
            'history_checkpoints': {'active-first': 'turn-first', 'active-second': 'turn-second', 'archived-thread': 'turn-old'},
            'jobs': {'accepted-request': {'phase': 'started', 'thread': 'active-first', 'turn': 'accepted-turn', 'deadline': 999}},
            'catalog_archived': {'active-first': False, 'active-second': False, 'archived-thread': True, 'stale-entry': False},
        }
        obj.save()
        def page(method, params):
            self.assertEqual(method, 'thread/list', 'Catalog backfill must not hydrate or execute a conversation')
            if params['archived']:
                identity, updated, cursor = 'archived-thread', 1, None
            elif params['cursor']:
                identity, updated, cursor = 'active-second', 200, None
            else:
                identity, updated, cursor = 'active-first', 100, 'second-page'
            return {'data': [{'id': identity, 'cwd': path, 'updatedAt': updated}], 'nextCursor': cursor}
        obj.rpc = FakeRPC(page)
        obj.http = FakeHTTP(lambda method, _: {'archive_catalog': supported[0]} if method == 'heartbeat' else None)
        return obj

    def assert_only_current_catalog(self, obj, original):
        for key in ('sync', 'history_checkpoints', 'jobs'):
            self.assertEqual(obj.state[key], original[key])
        saved = json.loads(obj.state_path.read_text(encoding='utf-8'))
        self.assertEqual(saved, obj.state)
        self.assertEqual(obj.state['catalog_archived'], {'active-first': False, 'active-second': False, 'archived-thread': True})
        self.assertFalse(any(method == 'sync' for method, _ in obj.http.calls))

    def test_first_supported_heartbeat_backfills_full_catalog_once_after_restart(self):
        with tempfile.TemporaryDirectory() as path:
            clock = FakeClock()
            obj = self.fixture(path, clock, [True])
            original = json.loads(json.dumps(obj.state))
            self.assertFalse(hasattr(obj, 'archive_catalog_supported'))
            with patch.object(bridge.time, 'monotonic', clock.read):
                obj.once()
                self.assertEqual([data['entries'][0] for method, data in obj.http.calls if method == 'catalog'], [
                    {'id': 'active-first', 'archived': False}, {'id': 'active-second', 'archived': False},
                    {'id': 'archived-thread', 'archived': True},
                ])
                self.assertEqual([params['cursor'] for method, params in obj.rpc.calls], [None, 'second-page', None])
                clock.advance(5)
                obj.once()
                clock.advance(15)
                obj.once()
            self.assertEqual(sum(method == 'catalog' for method, _ in obj.http.calls), 3)
            self.assertEqual(sum(method == 'claim' for method, _ in obj.http.calls), 3)
            self.assert_only_current_catalog(obj, original)

    def test_capability_restoration_republishes_unchanged_directory_without_resetting_history(self):
        with tempfile.TemporaryDirectory() as path:
            clock = FakeClock()
            supported = [False]
            obj = self.fixture(path, clock, supported)
            original = json.loads(json.dumps(obj.state))
            with patch.object(bridge.time, 'monotonic', clock.read):
                obj.once()
                self.assertEqual(obj.state, original)
                self.assertEqual(obj.rpc.calls, [])
                supported[0] = True
                clock.advance(5)
                obj.once()
                self.assertEqual(sum(method == 'catalog' for method, _ in obj.http.calls), 3)
                clock.advance(5)
                obj.once()
                clock.advance(15)
                obj.once()
                self.assertEqual(sum(method == 'catalog' for method, _ in obj.http.calls), 3)
                supported[0] = False
                clock.advance(5)
                obj.once()
                supported[0] = True
                clock.advance(5)
                obj.once()
            self.assertEqual(sum(method == 'catalog' for method, _ in obj.http.calls), 6)
            self.assert_only_current_catalog(obj, original)


class TitleOnlySyncTests(unittest.TestCase):
    def fixture(self, path, archived=False):
        obj = SyncIsolationTests.fixture(self, path)
        identity = 'fixture-title-only-thread'
        thread = SyncIsolationTests.thread(self, path, identity)
        thread['name'] = 'Old rollout name'
        summary = {'id': identity, 'cwd': path, 'updatedAt': thread['updatedAt'], 'name': 'Current desktop title'}
        obj.state['sync'] = {identity: thread['updatedAt']}
        obj.state['history_checkpoints'] = {identity: thread['turns'][0]['id']}
        obj.state['catalog_archived'] = {identity: archived}
        obj.state['sync_titles'] = {identity: 'Old rollout name'}
        def reply(method, params):
            if method == 'thread/list': return {'data': [summary] if params['archived'] == archived else [], 'nextCursor': None}
            if method == 'thread/read': return {'thread': {key: value for key, value in thread.items() if key != 'turns'}}
            if method == 'thread/turns/list': return {'data': thread['turns'], 'nextCursor': None}
            raise AssertionError('Title sync must only read history: ' + method)
        obj.rpc = FakeRPC(reply)
        return obj, thread, summary

    def test_same_watermark_rename_syncs_current_name_once_and_preserves_messages(self):
        with tempfile.TemporaryDirectory() as path:
            obj, thread, summary = self.fixture(path)
            obj.sync(); obj.sync()
            values = [data for method, data in obj.http.calls if method == 'sync']
            self.assertEqual(len(values), 1)
            self.assertEqual(values[0]['title'], summary['name'])
            self.assertEqual(values[0]['updated_at'], bridge.exporter.utc_time(thread['updatedAt']))
            self.assertEqual(values[0]['messages'], bridge.exporter.text_messages(thread))
            self.assertEqual(obj.state['sync'], {thread['id']: thread['updatedAt']})
            self.assertEqual(obj.state['sync_titles'], {thread['id']: summary['name']})
            self.assertEqual(obj.state['jobs'], {})
            self.assertEqual(sum(method == 'thread/read' for method, _ in obj.rpc.calls), 1)
            self.assertEqual(json.loads(obj.state_path.read_text(encoding='utf-8'))['sync_titles'], obj.state['sync_titles'])

    def test_legacy_cache_backfills_a_named_title_without_new_messages_once(self):
        with tempfile.TemporaryDirectory() as path:
            obj, thread, summary = self.fixture(path)
            del obj.state['sync_titles']
            obj.sync(); obj.sync()
            self.assertEqual(sum(method == 'sync' for method, _ in obj.http.calls), 1)
            self.assertEqual(obj.state['sync_titles'], {thread['id']: summary['name']})
            self.assertEqual(obj.state['history_checkpoints'], {thread['id']: thread['turns'][0]['id']})

    def test_failed_upload_keeps_title_cache_and_retries_same_watermark(self):
        with tempfile.TemporaryDirectory() as path:
            obj, thread, summary = self.fixture(path); obj.save()
            before = obj.state_path.read_bytes()
            def fail(method, data):
                if method == 'sync': raise bridge.BridgeError('fixture title upload failed')
            obj.http = FakeHTTP(fail)
            with self.assertRaises(bridge.BridgeError): obj.sync((thread['id'],))
            self.assertEqual(obj.state_path.read_bytes(), before)
            self.assertEqual(obj.state['sync_titles'][thread['id']], 'Old rollout name')
            obj.http = FakeHTTP(); obj.sync()
            self.assertEqual(sum(method == 'sync' for method, _ in obj.http.calls), 1)
            self.assertEqual(obj.state['sync_titles'][thread['id']], summary['name'])

    def test_archived_rename_stays_archived_and_does_not_execute(self):
        with tempfile.TemporaryDirectory() as path:
            obj, thread, summary = self.fixture(path, archived=True)
            obj.sync()
            value = next(data for method, data in obj.http.calls if method == 'sync')
            self.assertTrue(value['archived'])
            self.assertEqual(value['title'], summary['name'])
            self.assertEqual(obj.state['catalog_archived'], {thread['id']: True})
            self.assertFalse(any(method in ('thread/resume', 'turn/start') for method, _ in obj.rpc.calls))

    def test_title_checkpoint_contains_only_redacted_title(self):
        with tempfile.TemporaryDirectory() as path:
            obj, thread, summary = self.fixture(path)
            secret = 'fixture-title-secret-1234567890'
            obj.secrets = {secret}; summary['name'] = 'Current ' + secret
            obj.sync(); obj.sync()
            self.assertNotIn(secret, obj.state_path.read_text(encoding='utf-8'))
            value = next(data for method, data in obj.http.calls if method == 'sync')
            self.assertNotIn(secret, value['title'])
            self.assertEqual(obj.state['sync_titles'][thread['id']], value['title'])
            self.assertEqual(sum(method == 'sync' for method, _ in obj.http.calls), 1)


class ExportClientRequestTests(unittest.TestCase):
    def export(self, items):
        return bridge.exporter.text_messages({'updatedAt': 1800, 'turns': [{'items': items}]})

    def user(self, identity, client_id=None):
        return {'id': identity, 'type': 'userMessage', 'clientId': client_id,
                'content': [{'type': 'text', 'text': 'phone attachment question'}]}

    def test_user_client_id_links_original_request_without_replacing_native_message_id(self):
        request = 'c521d065-709c-4488-8642-311e6d896477'
        value = self.export([self.user('native-user-message', request)])[0]
        self.assertEqual(value['id'], 'native-user-message')
        self.assertEqual(value['client_request_id'], request)
        self.assertEqual(value['content'], 'phone attachment question')

    def test_assistant_never_exports_a_client_request_id(self):
        value = self.export([{'id': 'native-answer', 'type': 'agentMessage', 'text': 'answer',
                              'clientId': 'c521d065-709c-4488-8642-311e6d896477'}])[0]
        self.assertNotIn('client_request_id', value)

    def test_invalid_or_absent_client_id_keeps_legacy_snapshot_shape(self):
        for identity in (None, False, 1234567890123456, '', 'short', 'a' * 65, '../phone-request-0001', 'phone request 0001'):
            with self.subTest(identity=identity):
                value = self.export([self.user('native-user', identity)])[0]
                self.assertNotIn('client_request_id', value)
                self.assertEqual(set(value), {'id', 'role', 'content', 'create_at'})

    def test_duplicate_client_ids_preserve_both_native_messages_for_server_ambiguity_check(self):
        request = 'c521d065-709c-4488-8642-311e6d896477'
        values = self.export([self.user('first-native-user', request), self.user('second-native-user', request)])
        self.assertEqual([value['id'] for value in values], ['first-native-user', 'second-native-user'])
        self.assertEqual([value['client_request_id'] for value in values], [request, request])


if __name__ == '__main__': unittest.main()
