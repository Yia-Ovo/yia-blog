import importlib.util
from pathlib import Path
import tempfile
import time
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('bridge_test_helpers', Path(__file__).with_name('test-bridge.py'))
helpers = importlib.util.module_from_spec(spec)
spec.loader.exec_module(helpers)
bridge = helpers.bridge


class SchedulerTests(unittest.TestCase):
    def fixture(self, path):
        obj = helpers.BridgeTests().fixture(path)
        obj.concurrent_jobs = True; obj.active_jobs = {}; obj.deferred_threads = {}
        obj.rpc = helpers.FakeRPC(); obj.secrets = set()
        return obj

    def claim(self, name):
        return {'lease': 'lease-' + name, 'job': {'id': 'request-' + name, 'thread_id': 'thread-' + name, 'status': 'claimed', 'content': 'fixture'}}

    def test_register_returns_without_waiting_and_keeps_capacity(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            with patch.object(obj, 'observe_turn') as blocking:
                obj.watch_turn(self.claim('a'), 'turn-a', time.time() + 100)
                obj.watch_turn(self.claim('b'), 'turn-b', time.time() + 100)
                with self.assertRaises(bridge.BridgeError): obj.watch_turn(self.claim('c'), 'turn-c', time.time() + 100)
            blocking.assert_not_called()
            self.assertEqual(len(obj.active_jobs), 2)

    def test_running_a_does_not_prevent_starting_b_and_no_start_is_repeated(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            starts = []
            def rpc(method, params):
                if method == 'thread/resume': return {'thread': {'id': params['threadId'], 'cwd': path}}
                if method == 'turn/start':
                    starts.append(params); return {'turn': {'id': 'turn-' + params['threadId']}}
                return {}
            obj.rpc = helpers.FakeRPC(rpc)
            def post(method, data):
                if method == 'claim': return self.claim('b' if data['active_jobs'] else 'a')
                return None
            obj.http = helpers.FakeHTTP(post)
            def history(rpc, identity, **kwargs):
                return {'id': identity, 'cwd': path, 'turns': [] if not starts else [{'id': 'turn-' + identity, 'status': 'inProgress', 'items': []}]}
            with patch.object(bridge, 'hydrate', side_effect=history), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'check_history'), patch.object(obj, 'offline_context', return_value=('fixture', [])), patch.object(bridge.attachments, 'prepare_inputs', return_value=[]), patch.object(obj, 'sync'):
                obj.claim_scheduled(); obj.claim_scheduled(); obj.claim_scheduled()
            self.assertEqual([s['threadId'] for s in starts], ['thread-a', 'thread-b'])
            self.assertEqual(len(obj.active_jobs), 2)
            self.assertEqual(len([c for c in obj.http.calls if c[0] == 'claim']), 2)
            self.assertFalse(any(method == 'thread/unsubscribe' for method, _ in obj.rpc.calls))

    def test_completion_receipt_failure_retains_same_turn_for_retry(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path); obj.watch_turn(self.claim('a'), 'turn-a', time.time() + 100)
            failures = [True, False]
            def post(method, data):
                if method == 'report' and data['phase'] == 'completed' and failures.pop(0): raise bridge.BridgeError('lost receipt')
            obj.http = helpers.FakeHTTP(post)
            obj.state['jobs']['request-a'] = {'phase': 'started', 'thread': 'thread-a', 'turn': 'turn-a'}
            history = {'id': 'thread-a', 'turns': [{'id': 'turn-a', 'status': 'completed', 'items': []}]}
            with patch.object(bridge, 'hydrate', return_value=history), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'check_history'), patch.object(obj, 'sync'):
                obj.observe_active_jobs(); self.assertIn('request-a', obj.active_jobs)
                obj.active_jobs['request-a']['next_poll'] = 0; obj.observe_active_jobs()
            self.assertEqual(obj.active_jobs, {})
            reports = [data for method, data in obj.http.calls if method == 'report']
            self.assertEqual(reports[0], reports[1]); self.assertEqual(reports[0]['turn_id'], 'turn-a')
            self.assertFalse(any(method == 'turn/start' for method, _ in obj.rpc.calls))

    def test_observation_failure_does_not_starve_other_chat(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            for name in ('a', 'b'): obj.watch_turn(self.claim(name), 'turn-' + name, time.time() + 100)
            def history(rpc, identity, **kwargs):
                if identity == 'thread-a': raise bridge.DeadlineExpired('slice budget')
                return {'id': identity, 'turns': [{'id': 'turn-b', 'status': 'completed', 'items': []}]}
            with patch.object(bridge, 'hydrate', side_effect=history), patch.object(bridge, 'allowed_thread'), patch.object(obj, 'check_history'), patch.object(obj, 'sync'), patch.object(obj, 'stop_expired') as stop:
                obj.observe_active_jobs()
            stop.assert_not_called(); self.assertEqual(list(obj.active_jobs), ['request-a'])

    def test_heartbeat_revocation_stops_only_registered_turns(self):
        with tempfile.TemporaryDirectory() as path:
            obj = self.fixture(path)
            for name in ('a', 'b'): obj.watch_turn(self.claim(name), 'turn-' + name, time.time() + 100)
            def post(method, data): raise bridge.DeviceAuthError('revoked')
            obj.http = helpers.FakeHTTP(post)
            with patch.object(obj, 'interrupt_current') as stop:
                with self.assertRaises(bridge.DeviceAuthError): obj.once()
            self.assertEqual([call.args[1] for call in stop.call_args_list], ['turn-a', 'turn-b'])


if __name__ == '__main__': unittest.main()
