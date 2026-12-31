"""隔离的 Windows 原生验证；只启动本文件的假桌面、假后台及其子进程。"""
import argparse
import base64
from contextlib import contextmanager
import ctypes
from ctypes import wintypes
import importlib.util
import io
import json
from multiprocessing import AuthenticationError, connection
import os
from pathlib import Path
import queue
import secrets
import subprocess
import sys
import tempfile
import threading
import time
import types
import unittest
from unittest.mock import Mock, call, patch


SCRIPT = Path(__file__).resolve()
HERE = SCRIPT.parent
HIDDEN = getattr(subprocess, 'CREATE_NO_WINDOW', 0)


def load_module(name, filename):
    spec = importlib.util.spec_from_file_location(name, HERE / filename)
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


proxy = load_module('native_test_stdio_proxy', 'stdio_proxy.py')
transport = load_module('native_test_desktop_transport', 'desktop_transport.py')


def checked_folder(value):
    folder = Path(value).resolve()
    if not folder.is_relative_to(HERE) or not folder.name.startswith('.desktop-native-test-') or not folder.is_dir():
        raise ValueError('Native fixtures require their own workspace temporary directory')
    return folder


def helper_command(mode, folder, *extra):
    return [sys.executable, '-B', str(SCRIPT), '--native-helper', mode, '--test-dir', str(folder), *extra]


def emit(packet):
    sys.stdout.buffer.write(proxy.encode_frame(packet) + b'\n')
    sys.stdout.buffer.flush()


def stop_fixture_child(child):
    """仅清理异常中断的 initialize 已启动 child，正常退出仍由 Job 负责。"""
    try:
        if child.poll() is not None:
            return
        child.terminate()
        try:
            child.wait(timeout=3)
        except subprocess.TimeoutExpired:
            child.kill()
            child.wait(timeout=3)
    except (OSError, subprocess.TimeoutExpired):
        pass


def fake_backend(folder):
    state_path = folder / 'backend-state.json'
    state = {'pid': os.getpid(), 'child_pid': 0, 'initialize_calls': 0, 'initialized_calls': 0,
             'approval_answers': 0, 'unsubscribe_counts': {}}
    approvals = {}
    proxy.atomic_json(state_path, state)
    for line in sys.stdin.buffer:
        packet = proxy.decode_frame(line.rstrip(b'\r\n'))
        method = packet.get('method')
        identity = packet.get('id')
        params = packet.get('params', {})
        if method is None:
            original = approvals.pop(identity, None)
            if original is not None:
                state['approval_answers'] += 1
                emit({'id': original, 'result': {'approvalObserved': True}})
        elif method == 'initialize':
            state['initialize_calls'] += 1
            child = None
            if not state['child_pid']:
                # 初始化在 Job 绑定后才到达；子进程自动继承这个真实 Job。
                child = subprocess.Popen(helper_command('child', folder), stdin=subprocess.DEVNULL,
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, creationflags=HIDDEN)
                state['child_pid'] = child.pid
            try:
                # child_pid 必须在 initialize 成功响应前可靠落盘。
                proxy.atomic_json(state_path, state)
                emit({'id': identity, 'result': {'userAgent': 'isolated-native-backend', 'nativePid': os.getpid()}})
            except BaseException:
                if child is not None:
                    stop_fixture_child(child)
                raise
            continue
        elif method == 'initialized':
            state['initialized_calls'] += 1
        elif method == 'thread/resume':
            emit({'id': identity, 'result': {'thread': {'id': params['threadId'], 'cwd': str(folder)}}})
        elif method in ('thread/read', 'thread/list', 'thread/turns/list', 'test/ping'):
            emit({'id': identity, 'result': {'echo': params, 'nativePid': os.getpid()}})
        elif method == 'turn/start':
            emit({'id': identity, 'result': {'turn': {'id': 'isolated-test-turn', 'status': 'inProgress'}, 'echo': params}})
            emit({'method': 'item/agentMessage/delta', 'params': {'threadId': params['threadId'], 'delta': 'synthetic-native-reply'}})
        elif method == 'thread/unsubscribe':
            target = params['threadId']
            state['unsubscribe_counts'][target] = state['unsubscribe_counts'].get(target, 0) + 1
            emit({'id': identity, 'result': {'status': 'unsubscribed'}})
        elif method == 'test/request-approval':
            approval = 700 + len(approvals) + state['approval_answers']
            approvals[approval] = identity
            emit({'id': approval, 'method': params['serverMethod'], 'params': {'threadId': params['threadId'], 'command': 'synthetic-never-executed'}})
        else:
            emit({'id': identity, 'error': {'code': -32601, 'message': 'Unknown synthetic fixture method'}})
        proxy.atomic_json(state_path, state)
    # 故意不手工停止 child；测试必须证明 Job 会关闭整个后台树。
    return 0


def run_helper(argv):
    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument('--native-helper', choices=('desktop', 'backend', 'child', 'broker'), required=True)
    parser.add_argument('--test-dir', required=True)
    parser.add_argument('--app-pid', type=int, default=0)
    args = parser.parse_args(argv)
    folder = checked_folder(args.test_dir)
    if args.native_helper == 'desktop':
        sys.stdin.buffer.read()
        return 0
    if args.native_helper == 'child':
        proxy.atomic_json(folder / 'child-state.json', {'pid': os.getpid()})
        threading.Event().wait()
        return 0
    if args.native_helper == 'backend':
        return fake_backend(folder)
    try:
        return proxy.Broker(sys.executable, helper_command('backend', folder)[1:], args.app_pid,
                            folder / 'registry').run()
    except Exception as error:
        # 仅固定诊断及系统错误编号；不会输出原 RPC、临时认证密钥或消息。
        reason = str(error) if isinstance(error, proxy.ProxyError) else 'Native fixture operation failed'
        sys.stderr.write('Isolated broker failure: ' + type(error).__name__ + '; code=' +
                         str(getattr(error, 'winerror', None) or getattr(error, 'errno', None) or ctypes.get_last_error()) +
                         '; ' + reason + '\n')
        return 1


def wait_until(predicate, description, timeout=8):
    deadline = time.monotonic() + timeout
    while True:
        value = predicate()
        if value:
            return value
        if time.monotonic() >= deadline:
            raise AssertionError('Timed out waiting for ' + description)
        threading.Event().wait(0.025)


class OwnedNativeProcess:
    """固定句柄只指向从本测试 marker 获得的进程，清理不依赖可复用的 PID。"""
    def __init__(self, identity):
        self.kernel = ctypes.WinDLL('kernel32', use_last_error=True)
        self.kernel.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
        self.kernel.OpenProcess.restype = wintypes.HANDLE
        self.kernel.WaitForSingleObject.argtypes = [wintypes.HANDLE, wintypes.DWORD]
        self.kernel.WaitForSingleObject.restype = wintypes.DWORD
        self.kernel.TerminateProcess.argtypes = [wintypes.HANDLE, wintypes.UINT]
        self.kernel.TerminateProcess.restype = wintypes.BOOL
        self.kernel.CloseHandle.argtypes = [wintypes.HANDLE]
        self.kernel.CloseHandle.restype = wintypes.BOOL
        self.handle = self.kernel.OpenProcess(0x100001, False, identity)
        if not self.handle:
            raise ctypes.WinError(ctypes.get_last_error())

    def wait(self, timeout=0):
        result = self.kernel.WaitForSingleObject(self.handle, int(timeout * 1000))
        if result == 0:
            return True
        if result == 258:
            return False
        raise ctypes.WinError(ctypes.get_last_error())

    def close(self):
        if self.handle:
            if not self.wait():
                self.kernel.TerminateProcess(self.handle, 7)
                self.wait(2)
            self.kernel.CloseHandle(self.handle)
            self.handle = None


class JSONPeer:
    """收发仅测试 JSON；后台 reader 让各个调用都具有明确的测试期限。"""
    def __init__(self, process, binary=False):
        self.process = process
        self.binary = binary
        self.pending = {}
        self.notifications = queue.Queue()
        self.requests = queue.Queue()
        self.closed = threading.Event()
        self.lock = threading.Lock()
        self.write_lock = threading.Lock()
        self.reader = threading.Thread(target=self._read, daemon=True)
        self.reader.start()

    def _read(self):
        try:
            for line in self.process.stdout:
                packet = json.loads(line)
                if 'method' in packet:
                    (self.requests if 'id' in packet else self.notifications).put(packet)
                elif 'id' in packet:
                    with self.lock:
                        target = self.pending.get(proxy.request_key(packet['id']))
                    if target is not None:
                        target.put(packet)
        except (OSError, EOFError, ValueError):
            pass
        finally:
            self.closed.set()
            with self.lock:
                for target in self.pending.values():
                    target.put(None)

    def send(self, packet):
        raw = proxy.encode_frame(packet) + b'\n'
        with self.write_lock:
            self.process.stdin.write(raw if self.binary else raw.decode('utf-8'))
            self.process.stdin.flush()

    def begin(self, identity, method, params):
        future = queue.Queue()
        with self.lock:
            key = proxy.request_key(identity)
            if key in self.pending:
                raise AssertionError('Duplicate test request ID')
            self.pending[key] = future
        self.send({'id': identity, 'method': method, 'params': params})
        return identity, future

    def finish(self, request, timeout=5):
        identity, future = request
        try:
            packet = future.get(timeout=timeout)
            if packet is None:
                raise AssertionError('Isolated test connection ended before its response')
            if 'error' in packet:
                raise AssertionError('Synthetic backend rejected a test request')
            if packet['id'] != identity or type(packet['id']) is not type(identity):
                raise AssertionError('Request ID was not restored exactly')
            return packet['result']
        finally:
            with self.lock:
                self.pending.pop(proxy.request_key(identity), None)

    def call(self, identity, method, params=None):
        return self.finish(self.begin(identity, method, params or {}))


class NativeFixture:
    def __init__(self):
        self.temporary = tempfile.TemporaryDirectory(prefix='.desktop-native-test-', dir=HERE)
        self.folder = checked_folder(self.temporary.name)
        self.registry_dir = self.folder / 'registry'
        self.parent = self.worker = self.desktop = self.endpoint = None
        self.clients = []
        self.handles = {}

    def start(self):
        self.parent = subprocess.Popen(helper_command('desktop', self.folder), stdin=subprocess.PIPE,
                                       stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, creationflags=HIDDEN)
        self.worker = subprocess.Popen(helper_command('broker', self.folder, '--app-pid', str(self.parent.pid)),
                                       stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, creationflags=HIDDEN)
        self.desktop = JSONPeer(self.worker, binary=True)
        def endpoint():
            if self.worker.poll() is not None:
                diagnostic = self.worker.stderr.read(8192).decode('utf-8', errors='replace').strip()
                raise AssertionError(diagnostic or 'Isolated broker exited before publishing its test endpoint')
            return transport.active_endpoint(self.registry_dir)
        self.endpoint = wait_until(endpoint, 'isolated broker registration')
        state = wait_until(self.state, 'fake backend PID marker')
        self.handles['backend'] = OwnedNativeProcess(state['pid'])
        self.sentinel = self.registry_dir / 'foreign-test-sentinel.json'
        self.sentinel.write_text('isolated fixture sentinel', encoding='utf-8')
        return self

    def state(self, predicate=None):
        path = self.folder / 'backend-state.json'
        try:
            state = json.loads(path.read_text(encoding='utf-8'))
        except (FileNotFoundError, PermissionError):
            # Windows 原子替换期间可能暂时拒绝读取；仍受调用方原有等待期限约束。
            return None
        return state if predicate is None or predicate(state) else None

    def initialize(self):
        result = self.desktop.call(1, 'initialize', {'clientInfo': {'name': 'isolated-test-desktop'}, 'capabilities': {'experimentalApi': True}})
        self.desktop.send({'method': 'initialized', 'params': {}})
        state = wait_until(lambda: self.state(lambda value: value['child_pid']), 'fake child PID marker')
        self.handles['child'] = OwnedNativeProcess(state['child_pid'])
        return result

    def shared(self):
        process = transport.SharedProcess(self.endpoint, decrypt=proxy.protect)
        peer = JSONPeer(process)
        self.clients.append(peer)
        return peer

    def assert_tree_stopped(self, testcase):
        testcase.assertTrue(self.handles['backend'].wait(3), 'Fake backend was left running')
        testcase.assertTrue(self.handles['child'].wait(3), 'Fake Job descendant was left running')

    def stop_desktop_input(self):
        self.worker.stdin.close()
        return self.worker.wait(timeout=6)

    def close(self):
        for client in self.clients:
            client.process.close()
        if self.worker is not None:
            proxy.close_pipe(self.worker.stdin)
            try:
                self.worker.wait(timeout=6)
            except subprocess.TimeoutExpired:
                self.worker.terminate()
                self.worker.wait(timeout=3)
        for handle in self.handles.values():
            handle.close()
        if self.parent is not None:
            proxy.close_pipe(self.parent.stdin)
            try:
                self.parent.wait(timeout=3)
            except subprocess.TimeoutExpired:
                self.parent.terminate()
                self.parent.wait(timeout=3)
        for process in (self.worker, self.parent):
            if process is not None:
                for stream in (process.stdin, process.stdout, process.stderr):
                    if stream is not None:
                        proxy.close_pipe(stream)
        # 已在创建时验证绝对路径，且所有测试进程已停止后才递归清理自己的目录。
        checked_folder(self.folder)
        self.temporary.cleanup()


@contextmanager
def native_fixture():
    fixture = NativeFixture()
    try:
        yield fixture.start()
    finally:
        fixture.close()


class NativeFixtureStateTests(unittest.TestCase):
    def setUp(self):
        self.fixture = NativeFixture()
        self.addCleanup(self.fixture.close)

    def test_transient_state_read_denial_recovers_within_existing_wait(self):
        with patch.object(Path, 'read_text', side_effect=[PermissionError(13, 'Sharing violation'),
                                                        '{"child_pid": 17}']) as read:
            state = wait_until(lambda: self.fixture.state(lambda value: value['child_pid']), 'fake child PID marker')
        self.assertEqual(state, {'child_pid': 17})
        self.assertEqual(read.call_count, 2)

    def test_persistent_state_read_denial_still_hits_existing_deadline(self):
        with patch.object(Path, 'read_text', side_effect=PermissionError(13, 'Sharing violation')):
            with patch.object(time, 'monotonic', side_effect=[0, 8]):
                with self.assertRaisesRegex(AssertionError, 'Timed out waiting for fake child PID marker'):
                    wait_until(lambda: self.fixture.state(lambda value: value['child_pid']), 'fake child PID marker')

    def test_pending_state_predicate_uses_one_snapshot(self):
        with patch.object(Path, 'read_text', side_effect=['{"child_pid": 0}', '{"child_pid": 17}']) as read:
            self.assertIsNone(self.fixture.state(lambda value: value['child_pid']))
            self.assertEqual(read.call_count, 1)
            self.assertEqual(self.fixture.state(lambda value: value['child_pid']), {'child_pid': 17})

    def test_missing_state_is_pending(self):
        self.assertIsNone(self.fixture.state())

    def test_invalid_state_json_is_not_treated_as_pending(self):
        with patch.object(Path, 'read_text', return_value='{'):
            with self.assertRaises(json.JSONDecodeError):
                self.fixture.state()


class _SharingViolation(PermissionError):
    winerror = 32


class _NonSharingDenied(PermissionError):
    winerror = 3


class AtomicJsonTests(unittest.TestCase):
    def test_transient_windows_sharing_conflict_retries_then_publishes(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'state.json'
            target.write_text('{"child_pid": 0}', encoding='utf-8')
            original_replace = os.replace
            calls = []

            def replace(source, destination):
                calls.append((source, destination))
                if len(calls) == 1:
                    raise _SharingViolation(13, 'simulated sharing violation')
                return original_replace(source, destination)

            with patch.object(os, 'replace', side_effect=replace) as replace_mock, patch.object(time, 'sleep') as sleep:
                proxy.atomic_json(target, {'child_pid': 17})
            self.assertEqual(json.loads(target.read_text(encoding='utf-8')), {'child_pid': 17})
            self.assertFalse(target.with_suffix('.tmp').exists())
            self.assertEqual(replace_mock.call_count, 2)
            sleep.assert_called_once_with(0.025)

    def test_persistent_windows_sharing_conflict_preserves_error_and_cleans_temp(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'state.json'
            target.write_text('{"child_pid": 0}', encoding='utf-8')
            error = _SharingViolation(13, 'persistent sharing violation')

            def deny(_source, _destination):
                raise error

            with patch.object(os, 'replace', side_effect=deny) as replace_mock, patch.object(time, 'sleep') as sleep:
                with self.assertRaises(PermissionError) as raised:
                    proxy.atomic_json(target, {'child_pid': 17})
            self.assertIs(raised.exception, error)
            self.assertEqual(replace_mock.call_count, 8)
            self.assertEqual(sleep.call_args_list, [call(0.025)] * 7)
            self.assertEqual(json.loads(target.read_text(encoding='utf-8')), {'child_pid': 0})
            self.assertFalse(target.with_suffix('.tmp').exists())

    def test_non_sharing_permission_error_is_not_retried(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'state.json'
            target.write_text('{"child_pid": 0}', encoding='utf-8')
            error = _NonSharingDenied(13, 'permission denied')

            def deny(_source, _destination):
                raise error

            with patch.object(os, 'replace', side_effect=deny) as replace_mock, patch.object(time, 'sleep') as sleep:
                with self.assertRaises(PermissionError) as raised:
                    proxy.atomic_json(target, {'child_pid': 17})
            self.assertIs(raised.exception, error)
            self.assertEqual(replace_mock.call_count, 1)
            sleep.assert_not_called()
            self.assertFalse(target.with_suffix('.tmp').exists())

    def test_held_target_file_fails_clearly_and_cleans_temp(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / 'state.json'
            target.write_text('{"child_pid": 0}', encoding='utf-8')
            if os.name == 'nt':
                with target.open('r', encoding='utf-8'):
                    with patch.object(time, 'sleep'):
                        with self.assertRaises(PermissionError) as raised:
                            proxy.atomic_json(target, {'child_pid': 17})
                self.assertIn(getattr(raised.exception, 'winerror', None), (5, 32))
            else:
                error = _SharingViolation(13, 'simulated occupied target')

                def deny(_source, _destination):
                    raise error

                with patch.object(os, 'replace', side_effect=deny), patch.object(time, 'sleep'):
                    with self.assertRaises(PermissionError) as raised:
                        proxy.atomic_json(target, {'child_pid': 17})
                self.assertIs(raised.exception, error)
            self.assertEqual(json.loads(target.read_text(encoding='utf-8')), {'child_pid': 0})
            self.assertFalse(target.with_suffix('.tmp').exists())


class FakeBackendStateTests(unittest.TestCase):
    @staticmethod
    def initialize_stdin():
        packet = proxy.encode_frame({'id': 7, 'method': 'initialize', 'params': {}})
        return types.SimpleNamespace(buffer=io.BytesIO(packet + b'\n'))

    def test_initialize_response_waits_for_child_pid_publication(self):
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            state_path = folder / 'backend-state.json'
            child = Mock()
            child.pid = 4242
            observed = []

            def capture(packet):
                if packet.get('id') == 7:
                    observed.append(json.loads(state_path.read_text(encoding='utf-8'))['child_pid'])

            with patch.object(sys, 'stdin', self.initialize_stdin()), patch.object(subprocess, 'Popen', return_value=child) as spawn, patch.dict(globals(), {'emit': capture}):
                self.assertEqual(fake_backend(folder), 0)
            self.assertEqual(observed, [4242])
            self.assertEqual(spawn.call_count, 1)
            child.terminate.assert_not_called()
            self.assertFalse(state_path.with_suffix('.tmp').exists())

    def test_failed_initialize_publication_terminates_new_child_and_preserves_error(self):
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            child = Mock()
            child.pid = 4242
            child.poll.return_value = None
            child.wait.return_value = 0
            error = _SharingViolation(13, 'persistent sharing violation')
            real_write = proxy.atomic_json
            writes = []

            def write_state(path, state):
                writes.append(Path(path))
                if len(writes) == 2:
                    raise error
                return real_write(path, state)

            emitted = []
            with patch.object(sys, 'stdin', self.initialize_stdin()), patch.object(subprocess, 'Popen', return_value=child), patch.object(proxy, 'atomic_json', side_effect=write_state), patch.dict(globals(), {'emit': emitted.append}):
                with self.assertRaises(PermissionError) as raised:
                    fake_backend(folder)
            self.assertIs(raised.exception, error)
            self.assertEqual(emitted, [])
            self.assertEqual(len(writes), 2)
            child.terminate.assert_called_once()
            child.wait.assert_called_once_with(timeout=3)
            self.assertFalse((folder / 'backend-state.json').with_suffix('.tmp').exists())


@unittest.skipUnless(os.name == 'nt', 'Windows native IPC and process Job integration')
class WindowsNativeIntegrationTests(unittest.TestCase):
    def test_shared_client_dpapi_initialize_id_fields_approval_and_disconnect(self):
        with native_fixture() as fixture:
            initialized = fixture.initialize()
            cipher = base64.b64decode(fixture.endpoint['protected_auth'], validate=True)
            key = proxy.protect(cipher, decrypt=True)
            self.assertEqual(len(key), 32)
            self.assertNotEqual(cipher, key)
            one, two = fixture.shared(), fixture.shared()
            self.assertEqual(one.call(1, 'initialize'), initialized)
            self.assertEqual(two.call(1, 'initialize'), initialized)
            one.send({'method': 'initialized', 'params': {}})
            two.send({'method': 'initialized', 'params': {}})
            fixture.desktop.call(2, 'thread/resume', {'threadId': 'synthetic-thread-one'})
            one.call(2, 'thread/resume', {'threadId': 'synthetic-thread-one'})
            two.call(2, 'thread/resume', {'threadId': 'synthetic-thread-two'})
            first = one.begin(5, 'thread/read', {'threadId': 'synthetic-thread-one', 'includeTurns': True})
            second = two.begin(5, 'thread/read', {'threadId': 'synthetic-thread-two', 'includeTurns': False})
            self.assertTrue(one.finish(first)['echo']['includeTurns'])
            self.assertFalse(two.finish(second)['echo']['includeTurns'])
            payload = {'threadId': 'synthetic-thread-one', 'clientUserMessageId': 'synthetic-message-id',
                       'input': [{'type': 'text', 'text': 'synthetic-native-input'}], 'approvalPolicy': 'on-request',
                       'sandboxPolicy': {'type': 'workspaceWrite', 'writableRoots': [str(fixture.folder)], 'networkAccess': False,
                                         'excludeTmpdirEnvVar': True, 'excludeSlashTmp': True}}
            self.assertEqual(one.call(7, 'turn/start', payload)['echo'], payload)
            self.assertEqual(one.notifications.get(timeout=3)['params']['threadId'], 'synthetic-thread-one')
            self.assertEqual(fixture.desktop.notifications.get(timeout=3)['params']['threadId'], 'synthetic-thread-one')
            self.assertTrue(two.notifications.empty())
            for index, method in enumerate(('item/commandExecution/requestApproval', 'item/tool/requestUserInput'), start=8):
                pending = fixture.desktop.begin(index, 'test/request-approval', {'threadId': 'synthetic-thread-one', 'serverMethod': method})
                approval = fixture.desktop.requests.get(timeout=3)
                self.assertEqual(approval['method'], method)
                self.assertTrue(one.requests.empty())
                self.assertTrue(two.requests.empty())
                self.assertIsNone(one.process.poll())
                self.assertIsNone(two.process.poll())
                fixture.desktop.send({'id': approval['id'], 'result': {'decision': 'decline'} if index == 8 else {'answers': {}}})
                self.assertTrue(fixture.desktop.finish(pending)['approvalObserved'])
            self.assertEqual(one.call(10, 'thread/read', {'threadId': 'synthetic-thread-one'})['nativePid'], initialized['nativePid'])
            one.process.close()
            self.assertTrue(one.closed.wait(3))
            self.assertEqual(fixture.desktop.call(10, 'test/ping')['nativePid'], initialized['nativePid'])
            state = wait_until(lambda: fixture.state(lambda value: value['approval_answers'] == 2), 'desktop approval replies')
            self.assertEqual(state['initialize_calls'], 1)
            self.assertEqual(state['initialized_calls'], 1)
            self.assertNotIn('synthetic-thread-one', state['unsubscribe_counts'])
            self.assertFalse(fixture.handles['backend'].wait())

    def test_wrong_client_hmac_is_rejected_and_correct_client_can_still_connect(self):
        with native_fixture() as fixture:
            initialized = fixture.initialize()
            wrong = dict(fixture.endpoint)
            wrong['protected_auth'] = base64.b64encode(proxy.protect(secrets.token_bytes(32))).decode('ascii')
            with self.assertRaisesRegex(OSError, 'authenticated'):
                transport.SharedProcess(wrong, decrypt=proxy.protect)
            client = fixture.shared()
            self.assertEqual(client.call(1, 'initialize'), initialized)
            self.assertEqual(fixture.desktop.call(2, 'test/ping')['nativePid'], initialized['nativePid'])

    def test_client_checks_server_hmac_proof_in_the_reverse_direction(self):
        temporary = tempfile.TemporaryDirectory(prefix='.desktop-native-test-', dir=HERE)
        folder = checked_folder(temporary.name)
        listener = None
        pipes = []
        server_completed = threading.Event()
        first_handshake = threading.Event()
        try:
            registry = proxy.Registry(folder / 'fake-server-registry', os.getpid())
            registry.publish()
            listener = proxy.create_local_listener(registry.pipe)
            endpoint = transport.active_endpoint(registry.path.parent)
            def fake_server():
                try:
                    pipe = listener.accept()
                    pipes.append(pipe)
                    connection.deliver_challenge(pipe, registry.authkey)
                    first_handshake.set()
                    # 第一方向正确，第二方向故意证明另一把随机测试密钥。
                    connection.answer_challenge(pipe, secrets.token_bytes(32))
                except (AuthenticationError, OSError, EOFError):
                    pass
                finally:
                    for pipe in pipes:
                        proxy.close_pipe(pipe)
                    server_completed.set()
            threading.Thread(target=fake_server, daemon=True).start()
            with self.assertRaisesRegex(OSError, 'authenticated'):
                transport.SharedProcess(endpoint, decrypt=proxy.protect)
            self.assertTrue(first_handshake.is_set())
            self.assertTrue(server_completed.wait(3))
        finally:
            for pipe in pipes:
                proxy.close_pipe(pipe)
            if listener is not None:
                proxy.close_pipe(listener)
            checked_folder(folder)
            temporary.cleanup()

    def test_desktop_eof_closes_native_shared_client_and_backend_job_tree(self):
        with native_fixture() as fixture:
            initialized = fixture.initialize()
            client = fixture.shared()
            self.assertEqual(client.call(1, 'initialize'), initialized)
            self.assertEqual(fixture.stop_desktop_input(), 0)
            self.assertTrue(client.closed.wait(3))
            fixture.assert_tree_stopped(self)
            self.assertIsNone(fixture.parent.poll())
            self.assertFalse((fixture.registry_dir / ('broker-' + str(fixture.worker.pid) + '.json')).exists())
            self.assertTrue(fixture.sentinel.exists())

    def test_fake_parent_exit_stops_broker_without_desktop_stdin_eof(self):
        with native_fixture() as fixture:
            initialized = fixture.initialize()
            client = fixture.shared()
            self.assertEqual(client.call(1, 'initialize'), initialized)
            self.assertFalse(fixture.worker.stdin.closed)
            fixture.parent.stdin.close()
            self.assertEqual(fixture.parent.wait(timeout=3), 0)
            exit_code = fixture.worker.wait(timeout=6)
            diagnostic = fixture.worker.stderr.read(8192).decode('utf-8', errors='replace')
            self.assertEqual(exit_code, 0, diagnostic)
            self.assertTrue(client.closed.wait(3))
            fixture.assert_tree_stopped(self)
            self.assertIsNone(transport.active_endpoint(fixture.registry_dir))
            self.assertTrue(fixture.sentinel.exists())

    def test_abrupt_broker_exit_kills_owned_job_descendants_and_stale_registry_is_ignored(self):
        with native_fixture() as fixture:
            initialized = fixture.initialize()
            client = fixture.shared()
            self.assertEqual(client.call(1, 'initialize'), initialized)
            fixture.worker.terminate()
            fixture.worker.wait(timeout=3)
            self.assertTrue(client.closed.wait(3))
            fixture.assert_tree_stopped(self)
            self.assertIsNone(fixture.parent.poll())
            self.assertTrue((fixture.registry_dir / ('broker-' + str(fixture.worker.pid) + '.json')).exists())
            self.assertIsNone(transport.active_endpoint(fixture.registry_dir))
            self.assertTrue(fixture.sentinel.exists())


if __name__ == '__main__':
    if '--native-helper' in sys.argv:
        result = run_helper(sys.argv[1:])
        if sys.argv[sys.argv.index('--native-helper') + 1] == 'broker':
            proxy.finish_process(result)
        raise SystemExit(result)
    unittest.main()
