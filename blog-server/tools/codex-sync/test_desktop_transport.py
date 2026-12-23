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

    def test_pid_reused_stale_registry_is_ignored_without_blocking_active_desktop(self):
        with tempfile.TemporaryDirectory() as folder:
            live = self.endpoint(100, 200) | {'pipe': r'\\.\pipe\yia-codex-stdio-live'}
            live_path = self.registry(folder, live)
            base_mtime = live_path.stat().st_mtime

            # 1. broker_pid 被新进程复用（创建时间晚于注册文件写入 + 时钟偏移）：即使文件内容损坏也应忽略。
            reused_broker = Path(folder) / 'broker-101.json'
            reused_broker.write_text('corrupted-stale-json', encoding='utf-8')
            os.utime(reused_broker, (base_mtime - 3600, base_mtime - 3600))
            created = {100: base_mtime - 10, 200: base_mtime - 20, 101: base_mtime}
            self.assertEqual(
                transport.active_endpoint(
                    folder,
                    alive=lambda pid: pid in (100, 200, 101),
                    pipe_ready=lambda pipe: True,
                    created_at=lambda pid: created.get(pid),
                ),
                live,
            )
            reused_broker.unlink()

            # 2. app_pid 被新进程复用：跳过过期端点，不影响真实桌面端点。
            stale_app = self.endpoint(102, 202) | {'pipe': r'\\.\pipe\yia-codex-stdio-stale-app'}
            stale_app_path = self.registry(folder, stale_app)
            os.utime(stale_app_path, (base_mtime - 3600, base_mtime - 3600))
            created_app = {100: base_mtime - 10, 200: base_mtime - 20, 102: base_mtime - 4000, 202: base_mtime}
            self.assertEqual(
                transport.active_endpoint(
                    folder,
                    alive=lambda pid: pid in (100, 200, 102, 202),
                    pipe_ready=lambda pipe: True,
                    created_at=lambda pid: created_app.get(pid),
                ),
                live,
            )
            stale_app_path.unlink()

            # 3. 进程创建时间不可读时，退化依赖命名管道存在探测过滤过期注册文件。
            stale_pipe = self.endpoint(103, 203) | {'pipe': r'\\.\pipe\yia-codex-stdio-gone'}
            self.registry(folder, stale_pipe)
            self.assertEqual(
                transport.active_endpoint(
                    folder,
                    alive=lambda pid: pid in (100, 200, 103, 203),
                    pipe_ready=lambda pipe: pipe == live['pipe'],
                    created_at=lambda _pid: None,
                ),
                live,
            )

    def test_pipe_exists_probes_with_nowait_and_distinguishes_missing_from_busy(self):
        fake_kernel = Mock()
        fake_kernel.WaitNamedPipeW.side_effect = [1, 0, 0]
        with patch.object(transport.os, 'name', 'nt'), \
                patch.object(transport.ctypes, 'WinDLL', return_value=fake_kernel, create=True), \
                patch.object(transport.ctypes, 'get_last_error', side_effect=[121, transport.ERROR_FILE_NOT_FOUND], create=True):
            self.assertFalse(transport.pipe_exists(r'\\remote\pipe\yia-codex-stdio-bad'))
            self.assertEqual(fake_kernel.WaitNamedPipeW.call_count, 0)
            self.assertTrue(transport.pipe_exists(r'\\.\pipe\yia-codex-stdio-ready'))
            self.assertTrue(transport.pipe_exists(r'\\.\pipe\yia-codex-stdio-busy'))
            self.assertFalse(transport.pipe_exists(r'\\.\pipe\yia-codex-stdio-missing'))
        self.assertEqual(
            [call.args for call in fake_kernel.WaitNamedPipeW.call_args_list],
            [
                (r'\\.\pipe\yia-codex-stdio-ready', transport.NMPWAIT_NOWAIT),
                (r'\\.\pipe\yia-codex-stdio-busy', transport.NMPWAIT_NOWAIT),
                (r'\\.\pipe\yia-codex-stdio-missing', transport.NMPWAIT_NOWAIT),
            ],
        )

    def test_heartbeat_keeper_only_posts_when_ready(self):
        keeper = bridge.HeartbeatKeeper('https://example.invalid', 'fake-token', interval=1)
        keeper.http = Mock()
        step = {'n': 0}

        def wait_tick(_timeout):
            step['n'] += 1
            if step['n'] == 1:
                return False  # 初始未就绪：跳过心跳
            if step['n'] == 2:
                keeper.set_ready(True)
                return False  # 就绪后：发送一次心跳
            if step['n'] == 3:
                keeper.set_ready(False)
                return False  # 取消就绪后：再次跳过心跳
            return True

        keeper.stop_event = SimpleNamespace(wait=wait_tick, set=lambda: None)
        keeper._run()
        self.assertEqual(keeper.http.post.call_count, 1)
        self.assertEqual(keeper.http.post.call_args.args[:2], ('heartbeat', {'supports_attachments': True}))

    def test_ensure_desktop_endpoint_handles_dead_rpc_and_endpoint_changes(self):
        def make_bridge(desktop_proxy=True, proxy_dir='C:\\fake-registry', pid=10, dead=False, exit_code=None):
            obj = object.__new__(bridge.Bridge)
            obj.log_path = None
            obj.settings = {'desktop_proxy': desktop_proxy, 'desktop_proxy_dir': proxy_dir}
            ev = threading.Event()
            if dead:
                ev.set()
            obj.rpc = SimpleNamespace(disconnected=ev, process=SimpleNamespace(pid=pid, poll=lambda: exit_code))
            obj.reconnect = Mock()
            return obj

        # 1. 桌面关闭导致本地 RPC 已断开且无活跃端点 -> 抛出 BridgeError。
        obj = make_bridge(dead=True)
        with patch.object(bridge.desktop_transport, 'active_endpoint', return_value=None):
            with self.assertRaises(bridge.BridgeError):
                obj.ensure_desktop_endpoint()
        obj.reconnect.assert_not_called()

        # 2. desktop_proxy 配置缺失且 RPC 已断开 -> 抛出 BridgeError。
        obj_bad_cfg = make_bridge(proxy_dir='', dead=True)
        with self.assertRaises(bridge.BridgeError):
            obj_bad_cfg.ensure_desktop_endpoint()

        # 3. RPC 已断开但端点恢复（即使 PID 相同）-> 触发 reconnect。
        obj_same_pid = make_bridge(pid=10, dead=True)
        with patch.object(bridge.desktop_transport, 'active_endpoint', return_value=self.endpoint(10, 20)):
            obj_same_pid.ensure_desktop_endpoint()
        obj_same_pid.reconnect.assert_called_once()

        # 4. RPC 存活但桌面重启换了新代理 PID -> 触发 reconnect。
        obj_new_pid = make_bridge(pid=10, dead=False)
        with patch.object(bridge.desktop_transport, 'active_endpoint', return_value=self.endpoint(11, 21)):
            obj_new_pid.ensure_desktop_endpoint()
        obj_new_pid.reconnect.assert_called_once()

        # 5. 非共享模式下子进程已退出 -> 触发 reconnect。
        obj_direct = make_bridge(desktop_proxy=False, exit_code=0)
        obj_direct.ensure_desktop_endpoint()
        obj_direct.reconnect.assert_called_once()

    def test_main_toggles_heartbeat_readiness_across_desktop_disconnect_and_recovery(self):
        with tempfile.TemporaryDirectory() as folder:
            config = Path(folder) / 'device.json'
            config.write_text(json.dumps({
                'server': 'https://example.invalid',
                'protected_token': base64.b64encode(b'fake-ciphertext').decode(),
            }))
            kernel = Mock()
            kernel.CreateMutexW.return_value = 1
            kernel.GetLastError.return_value = 0

            ready_history = []

            class FakeKeeper:
                def __init__(self, server, token, log_path=None):
                    self.auth_revoked = threading.Event()
                    self.stopped = False

                def start(self):
                    pass

                def set_ready(self, ready):
                    ready_history.append(ready)

                def stop(self):
                    self.stopped = True

            disconnected = threading.Event()
            running = SimpleNamespace(
                rpc=SimpleNamespace(shared=True, disconnected=disconnected, process=SimpleNamespace(poll=lambda: None), close=Mock()),
                ensure_desktop_endpoint=Mock(side_effect=[
                    bridge.BridgeError('Desktop shared connection is unavailable'),
                    None,
                    None,
                    None,
                ]),
                once=Mock(),
            )

            def once_step():
                call_no = running.once.call_count
                if call_no == 3:
                    raise OSError('transient network error while rpc is alive')
                if call_no == 4:
                    disconnected.set()
                    raise BrokenPipeError('local rpc pipe closed')

            running.once.side_effect = once_step

            with patch.object(bridge.sys, 'argv', ['bridge.py', '--config', str(config)]), \
                    patch.object(bridge, 'protect', return_value=b'fake-device-token'), \
                    patch.object(bridge.ctypes, 'windll', SimpleNamespace(kernel32=kernel), create=True), \
                    patch.object(bridge, 'HeartbeatKeeper', FakeKeeper), \
                    patch.object(bridge, 'Bridge', side_effect=[OSError('desktop not ready'), running]), \
                    patch.object(bridge.time, 'sleep', side_effect=[None, None, None, None, None, KeyboardInterrupt]):
                with self.assertRaises(KeyboardInterrupt):
                    bridge.main()

            # 轮次 1(启动失败)->False; 2(连上)->True; 3(ensure 失败)->False;
            # 4(恢复)->True; 5(ensure 成功->True, once 瞬态网络报错且 RPC 存活->不置 False);
            # 6(ensure 成功->True, once 管道断开且 RPC 已死->False)。
            self.assertEqual(ready_history, [False, True, False, True, True, True, False])
            running.rpc.close.assert_called_once()


if __name__ == '__main__':
    unittest.main()
