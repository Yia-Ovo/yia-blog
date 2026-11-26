import base64
import importlib.util
import json
import os
from pathlib import Path
import queue
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch


def load_module(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    value = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(value)
    return value


transport = load_module('desktop_transport_test', 'desktop_transport.py')
bridge = load_module('desktop_transport_bridge_test', 'bridge.py')
proxy = load_module('desktop_transport_proxy_test', 'stdio_proxy.py')


class FakePipe:
    def __init__(self, incoming=(), reply=None):
        self.incoming = queue.Queue()
        for packet in incoming:
            self.incoming.put(packet)
        self.reply = reply
        self.sent = []
        self.closed = threading.Event()
        self.written = threading.Event()

    def send_bytes(self, value):
        if self.closed.is_set():
            raise OSError('closed test pipe')
        self.sent.append(value)
        if self.reply:
            self.incoming.put(self.reply(json.loads(value)))
        self.written.set()

    def recv_bytes(self, maxlength):
        if self.reply:
            value = self.incoming.get(timeout=2)
        else:
            try:
                value = self.incoming.get_nowait()
            except queue.Empty:
                raise EOFError() from None
        if value is None:
            raise EOFError()
        if len(value) > maxlength:
            raise OSError('oversized test frame')
        return value

    def close(self):
        self.closed.set()
        self.incoming.put(None)


class DesktopTransportTests(unittest.TestCase):
    def endpoint(self, pid=10, app_pid=20):
        return {'version': 1, 'pid': pid, 'app_pid': app_pid,
                'pipe': r'\\.\pipe\yia-codex-stdio-test',
                'protected_auth': base64.b64encode(b'test-ciphertext').decode()}

    def registry(self, path, value, name=None):
        target = Path(path) / (name or 'broker-' + str(value['pid']) + '.json')
        target.write_text(json.dumps(value), encoding='utf-8')
        return target

    def process(self, pipe):
        return transport.SharedProcess(self.endpoint(), Mock(), connection=pipe)

    def test_stale_registries_are_ignored_without_deletion(self):
        with tempfile.TemporaryDirectory() as folder:
            target = self.registry(folder, self.endpoint())
            target.write_text('not JSON', encoding='utf-8')
            self.assertIsNone(transport.active_endpoint(folder, alive=lambda pid: False))
            self.assertEqual(target.read_text(), 'not JSON')
            self.assertIsNone(transport.active_endpoint(str(Path(folder) / 'missing')))

    def test_only_live_broker_and_desktop_are_selected(self):
        with tempfile.TemporaryDirectory() as folder:
            expected = self.endpoint()
            self.registry(folder, expected)
            self.registry(folder, self.endpoint(11, 21))
            self.assertEqual(transport.active_endpoint(folder, alive=lambda pid: pid in (10, 20, 11)), expected)

    def test_invalid_live_registry_fails_closed(self):
        invalid = [None, [], {'version': True}, self.endpoint() | {'pid': True},
                   self.endpoint() | {'app_pid': False}, self.endpoint() | {'version': 2},
                   self.endpoint() | {'pipe': r'\\remote\pipe\yia-codex-stdio-test'},
                   self.endpoint() | {'protected_auth': 'invalid base64!'}]
        for value in invalid:
            with self.subTest(value=value), tempfile.TemporaryDirectory() as folder:
                (Path(folder) / 'broker-10.json').write_text(json.dumps(value), encoding='utf-8')
                with self.assertRaises(OSError):
                    transport.active_endpoint(folder, alive=lambda pid: True)

    def test_large_live_registry_and_multiple_desktops_fail_closed(self):
        with tempfile.TemporaryDirectory() as folder:
            target = self.registry(folder, self.endpoint())
            target.write_text('x' * ((32 << 10) + 1))
            with self.assertRaises(OSError): transport.active_endpoint(folder, alive=lambda pid: True)
            self.registry(folder, self.endpoint())
            self.registry(folder, self.endpoint(11, 21))
            with self.assertRaises(OSError): transport.active_endpoint(folder, alive=lambda pid: True)

    def test_registry_requires_absolute_directory(self):
        with self.assertRaises(OSError): transport.active_endpoint('relative-registry')

    def test_mutual_authentication_uses_same_connection(self):
        pipe = Mock()
        with patch.object(transport, 'Client', return_value=pipe) as client, \
                patch.object(transport, 'answer_challenge') as answer, \
                patch.object(transport, 'deliver_challenge') as deliver:
            self.assertIs(transport.authenticated_client(self.endpoint()['pipe'], b'x' * 32), pipe)
        client.assert_called_once_with(self.endpoint()['pipe'], family='AF_PIPE', authkey=None)
        self.assertIs(answer.call_args.args[0], deliver.call_args.args[0])
        self.assertIs(answer.call_args.args[0].connection, pipe)

    def test_authentication_failure_closes_only_client_and_hides_detail(self):
        pipe = Mock()
        with patch.object(transport, 'Client', return_value=pipe), \
                patch.object(transport, 'answer_challenge', side_effect=transport.AuthenticationError('test secret')):
            with self.assertRaises(OSError) as caught:
                transport.authenticated_client(self.endpoint()['pipe'], b'x' * 32)
        pipe.close.assert_called_once()
        self.assertNotIn('test secret', str(caught.exception))

    def test_authentication_reads_share_one_deadline(self):
        pipe = Mock(); pipe.poll.return_value = True; pipe.recv_bytes.return_value = b'test'
        with patch.object(transport.time, 'monotonic', side_effect=[100, 101, 102, 104]):
            bounded = transport._AuthenticationIO(pipe)
            self.assertEqual(bounded.recv_bytes(256), b'test')
            self.assertEqual(bounded.recv_bytes(256), b'test')
            with self.assertRaises(OSError): bounded.recv_bytes(256)
        self.assertEqual([call.args[0] for call in pipe.poll.call_args_list], [2, 1])

    def test_response_frames_and_eof_do_not_expose_server_requests(self):
        expected = {'id': 1, 'result': {'thread': {'id': 'test-thread'}}}
        pipe = FakePipe([json.dumps(expected).encode()]); process = self.process(pipe)
        self.assertEqual([json.loads(line) for line in process.stdout], [expected])
        self.assertTrue(pipe.closed.is_set()); self.assertEqual(process.poll(), 0)
        process.wait(timeout=0)
        pipe = FakePipe([b'{"id":1,"method":"item/commandExecution/requestApproval"}'])
        process = self.process(pipe)
        self.assertEqual(list(process.stdout), [])
        self.assertTrue(pipe.closed.is_set()); self.assertEqual(pipe.sent, [])

    def test_invalid_and_oversized_output_frames_close_client(self):
        for frame in (b'[]', b'not JSON', b'\xff', b'{"result":"too large"}'):
            with self.subTest(frame=frame), patch.object(transport, 'MAX_FRAME_BYTES', 15):
                pipe = FakePipe([frame]); process = self.process(pipe)
                self.assertEqual(list(process.stdout), [])
                self.assertTrue(pipe.closed.is_set())

    def test_input_preserves_utf8_and_enforces_byte_limit(self):
        pipe = FakePipe(); process = self.process(pipe)
        try:
            text = '{"text":"手机"}\n'
            self.assertEqual(process.stdin.write(text), len(text))
            self.assertTrue(pipe.written.wait(2))
            self.assertEqual(pipe.sent, [text.rstrip('\n').encode('utf-8')])
            with patch.object(transport, 'MAX_FRAME_BYTES', 3):
                with self.assertRaises(OSError): process.stdin.write('手机')
        finally:
            process.terminate()
        self.assertTrue(pipe.closed.is_set())
        with self.assertRaises(BrokenPipeError): process.stdin.write('{}\n')

    def test_sender_and_congested_queue_close_only_client(self):
        pipe = FakePipe()
        with patch.object(transport.threading, 'Thread'):
            process = self.process(pipe)
        try:
            process.outgoing = Mock()
            process.outgoing.put.side_effect = queue.Full()
            with self.assertRaises(OSError): process.stdin.write('{}\n')
            self.assertTrue(pipe.closed.is_set())
            process.outgoing.put.assert_called_once_with(b'{}', timeout=1)
        finally:
            process.close()
        pipe = FakePipe(); pipe.send_bytes = Mock(side_effect=OSError('test pipe failure'))
        process = self.process(pipe); process.stdin.write('{}\n')
        self.assertTrue(process.closed.wait(2)); self.assertTrue(pipe.closed.is_set())

    def test_rpc_initialization_and_close_use_only_shared_pipe(self):
        def reply(packet):
            return json.dumps({'id': packet['id'], 'result': {'userAgent': 'fake-desktop'}}).encode() if 'id' in packet else b'{"method":"test-notification"}'
        pipe = FakePipe(reply=reply); process = self.process(pipe)
        with patch.object(bridge.subprocess, 'Popen') as popen:
            rpc = bridge.RPC('unused-codex', '.', process=process)
            self.assertEqual(rpc.call('thread/read', {'threadId': 'test-thread'}), {'userAgent': 'fake-desktop'})
            rpc.close()
        popen.assert_not_called()
        self.assertTrue(pipe.closed.is_set())

    def test_enabled_mode_never_falls_back_to_an_independent_backend(self):
        settings = {'codex': 'unused', 'projects': ['.'], 'desktop_proxy': True, 'desktop_proxy_dir': 'unused'}
        for endpoint in (None, OSError('bad active metadata')):
            with self.subTest(endpoint=endpoint), patch.object(bridge.desktop_transport, 'active_endpoint', side_effect=[endpoint]), \
                    patch.object(bridge, 'RPC') as rpc:
                with self.assertRaises((bridge.BridgeError, OSError)): bridge.local_rpc(settings)
                rpc.assert_not_called()
        endpoint = self.endpoint()
        with patch.object(bridge.desktop_transport, 'active_endpoint', return_value=endpoint), \
                patch.object(bridge.desktop_transport, 'SharedProcess') as shared, patch.object(bridge, 'RPC') as rpc:
            bridge.local_rpc(settings)
            shared.assert_called_once_with(endpoint, bridge.protect)
            rpc.assert_called_once_with('unused', '.', process=shared.return_value)
        with patch.object(bridge, 'RPC') as rpc:
            bridge.local_rpc(settings | {'desktop_proxy': False})
            rpc.assert_called_once_with('unused', '.')

    def test_reconnected_client_resubscribes_before_interrupting_only_its_turn(self):
        with tempfile.TemporaryDirectory() as folder:
            router = proxy.Router(); router.connect('bridge-new')
            router.initialization_result = {}; router.ready_clients.add('bridge-new')
            attempts = []
            def call(method, params, deadline=None):
                bridge.deadline_timeout(45, deadline)
                attempts.append((method, params, deadline))
                actions = router.receive('bridge-new', {'id': len(attempts), 'method': method, 'params': params})
                self.assertEqual(len(actions), 1)
                action = actions[0]
                self.assertEqual(action.target, 'backend')
                result = {'thread': {'id': 'test-thread', 'cwd': folder}} if method == 'thread/resume' else {}
                response = router.backend({'id': action.packet['id'], 'result': result})[0].packet
                return response['result']
            obj = object.__new__(bridge.Bridge)
            obj.roots = {os.path.normcase(str(Path(folder).resolve())): 'test-project'}
            obj.rpc = SimpleNamespace(shared=True, call=call)
            obj.state = {'jobs': {'test-job': {'thread': 'test-thread', 'turn': 'test-turn'}}}
            claim = {'job': {'id': 'test-job', 'thread_id': 'test-thread'}}
            deadline = bridge.time.monotonic() + 10
            self.assertTrue(obj.interrupt_current(claim, 'test-turn', deadline=deadline))
            self.assertEqual(attempts, [('thread/resume', {'threadId': 'test-thread', 'excludeTurns': True}, deadline),
                                        ('turn/interrupt', {'threadId': 'test-thread', 'turnId': 'test-turn'}, deadline)])
            self.assertFalse(obj.interrupt_current(claim, 'desktop-other-turn', deadline=deadline))
            self.assertEqual(len(attempts), 2)

    def test_resubscription_cannot_interrupt_a_changed_id_or_outside_project(self):
        with tempfile.TemporaryDirectory() as folder:
            obj = object.__new__(bridge.Bridge); obj.roots = {}
            obj.state = {'jobs': {'test-job': {'thread': 'test-thread', 'turn': 'test-turn'}}}
            claim = {'job': {'id': 'test-job', 'thread_id': 'test-thread'}}
            for result in ({'thread': {'id': 'different-thread', 'cwd': folder}},
                           {'thread': {'id': 'test-thread', 'cwd': folder}}):
                with self.subTest(result=result):
                    obj.rpc = SimpleNamespace(shared=True, call=Mock(return_value=result))
                    self.assertFalse(obj.interrupt_current(claim, 'test-turn'))
                    obj.rpc.call.assert_called_once_with('thread/resume', {'threadId': 'test-thread', 'excludeTurns': True}, deadline=None)

    def test_initial_missing_or_interrupted_desktop_retries_without_task_restart(self):
        for error in (bridge.BridgeError('desktop absent'), bridge.RPCDisconnected('initialize')):
            with self.subTest(error=error), tempfile.TemporaryDirectory() as folder:
                config = Path(folder) / 'device.json'
                config.write_text(json.dumps({'protected_token': base64.b64encode(b'fake-ciphertext').decode()}))
                kernel = Mock(); kernel.CreateMutexW.return_value = 1; kernel.GetLastError.return_value = 0
                running = Mock()
                with patch.object(bridge.sys, 'argv', ['bridge.py', '--config', str(config)]), \
                        patch.object(bridge, 'protect', return_value=b'fake-device-token'), \
                        patch.object(bridge.ctypes, 'windll', SimpleNamespace(kernel32=kernel), create=True), \
                        patch.object(bridge, 'Bridge', side_effect=[error, running]) as factory, \
                        patch.object(bridge.time, 'sleep', side_effect=[None, KeyboardInterrupt]) as sleep:
                    with self.assertRaises(KeyboardInterrupt): bridge.main()
                self.assertEqual(factory.call_count, 2)
                running.once.assert_called_once()
                running.rpc.close.assert_called_once()
                self.assertEqual([call.args[0] for call in sleep.call_args_list], [5, 5])


if __name__ == '__main__':
    unittest.main()
