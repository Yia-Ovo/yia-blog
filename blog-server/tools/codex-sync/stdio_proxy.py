"""桌面 stdio 共用代理；仅以带 HMAC 的本机 named pipe 提供受限桥接。"""
import argparse
import base64
import copy
import ctypes
from ctypes import wintypes
import json
from multiprocessing import connection
import os
from pathlib import Path
import queue
import secrets
import subprocess
import sys
import threading
from collections import deque, namedtuple


# 固定帧预算只约束 Bridge；桌面和真实后台的 stdio 可包含完整长消息。
MAX_FRAME_BYTES = 8 << 20
MAX_QUEUE_BYTES = 16 << 20
MAX_QUEUE_ITEMS = 64
MAX_BRIDGE_CLIENTS = 8
MAX_PENDING_DESKTOP = 256
MAX_PENDING_BRIDGE = 32
MAX_PENDING_TOTAL = MAX_PENDING_DESKTOP + MAX_BRIDGE_CLIENTS * MAX_PENDING_BRIDGE
MAX_QUEUED_ACTIONS = MAX_PENDING_TOTAL + MAX_QUEUE_ITEMS + MAX_BRIDGE_CLIENTS + 1
AUTH_TIMEOUT_SECONDS = 5
REGISTRY_VERSION = 1
DESKTOP = 'desktop'
BRIDGE_METHODS = frozenset(('thread/list', 'thread/read', 'thread/turns/list',
                          'thread/resume', 'turn/start', 'thread/unsubscribe', 'turn/interrupt'))
SUBSCRIBE_METHODS = frozenset(('thread/start', 'thread/resume', 'thread/fork', 'turn/start'))
Action = namedtuple('Action', 'target packet')


class ProxyError(Exception):
    """ProxyError 只包含固定诊断，不携带路径、凭据或 RPC 内容。"""


def protect(data, decrypt=False):
    """protect 与桥接 DPAPI 格式相同，安装的独立代理无需加载桥接源码。"""
    if os.name != 'nt':
        raise ProxyError('Windows DPAPI is required')
    class Blob(ctypes.Structure):
        _fields_ = [('length', wintypes.DWORD), ('data', ctypes.POINTER(ctypes.c_byte))]
    buffer = ctypes.create_string_buffer(data)
    source = Blob(len(data), ctypes.cast(buffer, ctypes.POINTER(ctypes.c_byte)))
    target = Blob()
    crypt = ctypes.WinDLL('crypt32', use_last_error=True)
    fn = crypt.CryptUnprotectData if decrypt else crypt.CryptProtectData
    fn.argtypes = [ctypes.POINTER(Blob), ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p,
                   ctypes.c_void_p, wintypes.DWORD, ctypes.POINTER(Blob)]
    fn.restype = wintypes.BOOL
    if not fn(ctypes.byref(source), None, None, None, None, 1, ctypes.byref(target)):
        raise ProxyError('Cannot access the local broker credential')
    kernel = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel.LocalFree.argtypes = [ctypes.c_void_p]
    kernel.LocalFree.restype = ctypes.c_void_p
    try:
        return ctypes.string_at(target.data, target.length)
    finally:
        kernel.LocalFree(target.data)


def atomic_json(path, data):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_suffix('.tmp')
    with temporary.open('w', encoding='utf-8') as stream:
        os.chmod(temporary, 0o600)
        json.dump(data, stream, ensure_ascii=False)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


class Registry:
    """Registry 只拥有本 PID 的两个精确文件，清理不扫描其他 broker。"""
    def __init__(self, directory, app_pid):
        self.pid = os.getpid()
        self.app_pid = app_pid
        self.path = Path(directory).resolve() / ('broker-' + str(self.pid) + '.json')
        self.pipe = r'\\.\pipe\yia-codex-stdio-' + str(self.pid) + '-' + secrets.token_hex(16)
        self.authkey = secrets.token_bytes(32)

    def publish(self):
        atomic_json(self.path, {'version': REGISTRY_VERSION, 'pid': self.pid, 'app_pid': self.app_pid,
                               'pipe': self.pipe, 'protected_auth': base64.b64encode(protect(self.authkey)).decode('ascii')})

    def cleanup(self):
        for path in (self.path, self.path.with_suffix('.tmp')):
            try:
                path.unlink(missing_ok=True)
            except OSError:
                pass


def encode_frame(packet, *, trusted=False):
    try:
        value = json.dumps(packet, ensure_ascii=False, separators=(',', ':'), allow_nan=False).encode('utf-8')
    except (ValueError, TypeError, UnicodeError, RecursionError):
        raise ProxyError('Invalid RPC frame') from None
    if not trusted and len(value) > MAX_FRAME_BYTES:
        raise ProxyError('RPC frame is too large')
    return value


def decode_frame(value, *, trusted=False):
    if not value or (not trusted and len(value) > MAX_FRAME_BYTES):
        raise ProxyError('Invalid RPC frame size')
    try:
        packet = json.loads(value.decode('utf-8'), parse_constant=reject_json_constant)
    except (ValueError, UnicodeError, RecursionError):
        raise ProxyError('Invalid RPC frame') from None
    if not isinstance(packet, dict):
        raise ProxyError('Invalid RPC packet')
    return packet


def reject_json_constant(_):
    raise ValueError('Invalid JSON number')


def close_pipe(pipe):
    try:
        pipe.close()
    except OSError:
        pass


def request_key(identity):
    if isinstance(identity, bool) or not isinstance(identity, (str, int)):
        raise ProxyError('Invalid RPC request ID')
    return type(identity), identity


def thread_id(packet):
    params = packet.get('params')
    if not isinstance(params, dict):
        return None
    value = params.get('threadId', params.get('thread_id'))
    if isinstance(value, str) and value:
        return value
    thread = params.get('thread')
    if isinstance(thread, dict) and isinstance(thread.get('id'), str) and thread['id']:
        return thread['id']
    return None


class Pending:
    def __init__(self, client, identity, method, thread=None, restore=False):
        self.client = client
        self.identity = identity
        self.method = method
        self.thread = thread
        self.restore = restore


class QueuedAction:
    """QueuedAction 只保留原动作；仅目标队首缓存编码帧，重试不重新路由。"""
    def __init__(self, action):
        self.action = action
        self.frame = None


class CleanupBatch:
    """CleanupBatch 惰性遍历断开客户端的原订阅集合，不一次创建全部退订 RPC。"""
    def __init__(self, client, threads):
        self.client = client
        self.threads = iter(threads)
        self.thread = None
        self.action = None

    def peek(self):
        if self.thread is None:
            self.thread = next(self.threads, None)
        return self.thread

    def advance(self):
        self.thread = None
        self.action = None


class Router:
    """Router 的状态只由 broker 主循环修改，不接触进程、文件或网络。"""
    def __init__(self):
        self.clients = {DESKTOP: set()}
        self.live_ids = {DESKTOP: set()}
        self.pending = {}
        self.server_requests = {}
        self.initialize_waiters = []
        self.initialization_pending = False
        self.initialization_result = None
        self.initialization_response = None
        self.ready_clients = set()
        self.initialized_forwarded = False
        self.cleanup_pending = set()
        self.deferred = []
        self.deferred_bytes = 0
        self.sequence = 0
        self.alive = True

    def connect(self, client):
        if not self.alive or client in ('desktop', 'backend', 'stop', 'close') or client in self.clients:
            return [Action('close', client)]
        if len(self.clients) - 1 >= MAX_BRIDGE_CLIENTS:
            return [Action('close', client)]
        self.clients[client] = set()
        self.live_ids[client] = set()
        return []

    def _identity(self, kind='request'):
        self.sequence += 1
        return 'yia-proxy:' + kind + ':' + str(self.sequence)

    @staticmethod
    def _error(client, identity, code, message):
        return Action(client, {'id': identity, 'error': {'code': code, 'message': message}})

    def _claim(self, client, identity):
        key = request_key(identity)
        limit = MAX_PENDING_DESKTOP if client == DESKTOP else MAX_PENDING_BRIDGE
        if key in self.live_ids[client] or len(self.live_ids[client]) >= limit or len(self.pending) + len(self.initialize_waiters) + len(self.deferred) >= MAX_PENDING_TOTAL:
            return False
        self.live_ids[client].add(key)
        return True

    def _release(self, client, identity):
        if client in self.live_ids:
            self.live_ids[client].discard(request_key(identity))

    def _forward(self, client, packet, restore=False):
        identity = self._identity()
        self.pending[identity] = Pending(client, packet['id'], packet['method'], thread_id(packet), restore)
        forwarded = dict(packet)
        forwarded['id'] = identity
        return Action('backend', forwarded)

    def _has_interest(self, thread):
        return any(thread in threads for threads in self.clients.values()) or any(
            pending.client in self.clients and pending.method in ('thread/resume', 'turn/start') and pending.thread == thread
            for pending in self.pending.values()) or any(client in self.clients and target == thread for client, target, _, _ in self.deferred)

    def _unsubscribing(self, thread):
        return any(pending.method == 'thread/unsubscribe' and pending.thread == thread for pending in self.pending.values())

    def _defer(self, client, packet, thread):
        frame = encode_frame(packet, trusted=client == DESKTOP)
        # 退订屏障也只容纳一个超预算桌面帧，其余条数与字节限流继续生效。
        oversized_desktop = client == DESKTOP and not self.deferred
        if len(self.deferred) >= MAX_QUEUE_ITEMS or (self.deferred_bytes + len(frame) > MAX_QUEUE_BYTES and not oversized_desktop):
            self._release(client, packet['id'])
            return [self._error(client, packet['id'], -32600, 'Thread transition queue is busy')]
        self.deferred.append((client, thread, frame, packet['id']))
        self.deferred_bytes += len(frame)
        return []

    def _flush_deferred(self, thread):
        if self._unsubscribing(thread):
            return []
        actions, retained = [], []
        for client, target, frame, identity in self.deferred:
            if target != thread:
                retained.append((client, target, frame, identity))
                continue
            self.deferred_bytes -= len(frame)
            if client in self.clients:
                try:
                    packet = decode_frame(frame, trusted=client == DESKTOP)
                except ProxyError:
                    if client == DESKTOP:
                        raise
                    self._release(client, identity)
                    actions.append(Action('close', client))
                    continue
                actions.append(self._forward(client, packet))
        self.deferred = retained
        return actions

    def abandon(self, identity):
        """abandon 仅取消尚未放入后台写队列的请求，不撤销已接受的执行。"""
        pending = self.pending.pop(identity, None)
        if pending is None:
            return []
        self._release(pending.client, pending.identity)
        if pending.restore and pending.client in self.clients:
            self.clients[pending.client].add(pending.thread)
        return self._flush_deferred(pending.thread) if pending.method == 'thread/unsubscribe' else []

    def _cleanup(self, thread):
        if not thread or self._has_interest(thread) or self._unsubscribing(thread) or thread in self.cleanup_pending or not self.alive:
            return []
        if len(self.pending) + len(self.initialize_waiters) + len(self.deferred) >= MAX_PENDING_TOTAL:
            return [Action('cleanup', thread)]
        identity = self._identity('cleanup')
        self.pending[identity] = Pending(None, None, 'thread/unsubscribe', thread)
        self.cleanup_pending.add(thread)
        return [Action('backend', {'id': identity, 'method': 'thread/unsubscribe', 'params': {'threadId': thread}})]

    def receive(self, client, packet):
        if not self.alive or client not in self.clients:
            return []
        method = packet.get('method')
        if method is None:
            # 只有收到请求的桌面才能答复；桥接发送任意审批答复即断开自身。
            if client != DESKTOP:
                return [Action('close', client)]
            alias = packet.get('id')
            original = self.server_requests.pop(request_key(alias), None)
            if original is None:
                return []
            forwarded = dict(packet)
            forwarded['id'] = original
            return [Action('backend', forwarded)]
        if not isinstance(method, str) or not method:
            raise ProxyError('Invalid RPC method')
        if 'id' not in packet:
            if method == 'initialized':
                if client == DESKTOP and self.initialization_result is not None and not self.initialized_forwarded:
                    self.initialized_forwarded = True
                    return [Action('backend', packet)]
                return []
            return [Action('backend', packet)] if client == DESKTOP else [Action('close', client)]
        identity = packet['id']
        if not self._claim(client, identity):
            return [self._error(client, identity, -32600, 'Request ID is pending or the client is busy')]
        if method == 'initialize':
            if self.initialization_result is not None:
                self._release(client, identity)
                self.ready_clients.add(client)
                response = copy.deepcopy(self.initialization_response)
                response['id'] = identity
                return [Action(client, response)]
            if client == DESKTOP and not self.initialization_pending:
                self.initialization_pending = True
                return [self._forward(client, packet)]
            self.initialize_waiters.append((client, identity))
            return []
        if client != DESKTOP:
            if method not in BRIDGE_METHODS:
                self._release(client, identity)
                return [self._error(client, identity, -32601, 'Method is unavailable on the shared desktop connection')]
            if client not in self.ready_clients:
                self._release(client, identity)
                return [self._error(client, identity, -32600, 'Desktop initialization is not ready')]
            if method in ('turn/start', 'turn/interrupt') and thread_id(packet) not in self.clients[client]:
                self._release(client, identity)
                return [self._error(client, identity, -32600, 'This client has not subscribed to the thread')]
        thread = thread_id(packet)
        if method in SUBSCRIBE_METHODS and thread and self._unsubscribing(thread):
            # JSON-RPC 可乱序完成；等旧退订回执后再恢复，避免卸载刚恢复的桌面。
            return self._defer(client, packet, thread)
        if method == 'thread/unsubscribe':
            if thread not in self.clients[client]:
                self._release(client, identity)
                return [Action(client, {'id': identity, 'result': {'status': 'notSubscribed'}})]
            self.clients[client].remove(thread)
            if self._has_interest(thread):
                self._release(client, identity)
                return [Action(client, {'id': identity, 'result': {'status': 'unsubscribed'}})]
            return [self._forward(client, packet, restore=True)]
        return [self._forward(client, packet)]

    def backend(self, packet):
        if not self.alive:
            return []
        if 'method' in packet:
            if 'id' in packet:
                original = packet['id']
                request_key(original)
                alias = self._identity('server')
                self.server_requests[request_key(alias)] = original
                if len(self.server_requests) > MAX_PENDING_DESKTOP:
                    return [Action('stop', None)]
                forwarded = dict(packet)
                forwarded['id'] = alias
                return [Action(DESKTOP, forwarded)]
            targets = [DESKTOP]
            thread = thread_id(packet)
            if thread:
                targets.extend(client for client, threads in self.clients.items() if client != DESKTOP and thread in threads)
            return [Action(client, packet) for client in targets]
        identity = packet.get('id')
        pending = self.pending.pop(identity, None) if isinstance(identity, str) else None
        if pending is None:
            return []
        success = 'result' in packet and 'error' not in packet
        actions = []
        if pending.method == 'initialize':
            self.initialization_pending = False
            if success:
                self.initialization_result = copy.deepcopy(packet['result'])
                self.initialization_response = copy.deepcopy(packet)
                self.initialization_response.pop('id', None)
            waiting = [(pending.client, pending.identity)] + self.initialize_waiters
            self.initialize_waiters = []
            for client, original in waiting:
                if client not in self.clients:
                    continue
                self._release(client, original)
                if success:
                    self.ready_clients.add(client)
                    response = copy.deepcopy(self.initialization_response)
                    response['id'] = original
                    actions.append(Action(client, response))
                else:
                    response = dict(packet) if client == DESKTOP else {'error': {'code': -32603, 'message': 'Desktop initialization failed'}}
                    response['id'] = original
                    actions.append(Action(client, response))
            return actions
        thread = pending.thread
        if success and pending.method in SUBSCRIBE_METHODS:
            result = packet['result']
            if isinstance(result, dict) and isinstance(result.get('thread'), dict):
                candidate = result['thread'].get('id')
                if isinstance(candidate, str) and candidate:
                    thread = candidate
            if thread and pending.client in self.clients:
                self.clients[pending.client].add(thread)
        if pending.method == 'thread/unsubscribe':
            if pending.client is None:
                self.cleanup_pending.discard(thread)
            elif not success and pending.restore and pending.client in self.clients:
                self.clients[pending.client].add(thread)
        if pending.client in self.clients:
            self._release(pending.client, pending.identity)
            response = dict(packet)
            response['id'] = pending.identity
            actions.append(Action(pending.client, response))
        elif success and pending.method in SUBSCRIBE_METHODS:
            actions.extend(self._cleanup(thread))
        if not success and pending.method in SUBSCRIBE_METHODS:
            actions.extend(self._cleanup(thread))
        if not success and pending.method == 'thread/unsubscribe' and pending.restore and pending.client not in self.clients:
            actions.extend(self._cleanup(thread))
        if pending.method == 'thread/unsubscribe':
            actions.extend(self._flush_deferred(thread))
        return actions

    def disconnect(self, client, defer_cleanup=False):
        if client == DESKTOP:
            self.alive = False
            self.clients.clear()
            self.live_ids.clear()
            self.pending.clear()
            self.server_requests.clear()
            self.initialize_waiters.clear()
            self.cleanup_pending.clear()
            self.ready_clients.clear()
            self.deferred.clear()
            self.deferred_bytes = 0
            return [Action('stop', None)]
        threads = self.clients.pop(client, None)
        self.live_ids.pop(client, None)
        self.ready_clients.discard(client)
        self.initialize_waiters = [(owner, identity) for owner, identity in self.initialize_waiters if owner != client]
        retained = []
        for owner, target, frame, identity in self.deferred:
            if owner == client:
                self.deferred_bytes -= len(frame)
            else:
                retained.append((owner, target, frame, identity))
        self.deferred = retained
        if defer_cleanup:
            return CleanupBatch(client, threads or ())
        actions = []
        for thread in threads or ():
            actions.extend(self._cleanup(thread))
        return actions


class FrameQueue:
    """FrameQueue 限制条数与字节；可信 stdio 仅在空队列接纳一个超预算帧。"""
    def __init__(self, max_items=MAX_QUEUE_ITEMS, max_bytes=MAX_QUEUE_BYTES, allow_oversized=False):
        self.max_items = max_items
        self.max_bytes = max_bytes
        self.allow_oversized = allow_oversized
        self.items = deque()
        self.bytes = 0
        self.closed = False
        self.condition = threading.Condition()

    def put(self, value, size, block=False, stop=None):
        if size > self.max_bytes and not self.allow_oversized:
            return False
        with self.condition:
            while not self.closed and (len(self.items) >= self.max_items or
                                      (self.bytes + size > self.max_bytes and (self.items or not self.allow_oversized))):
                if not block or (stop is not None and stop.is_set()):
                    return False
                self.condition.wait(0.1)
            if self.closed or (stop is not None and stop.is_set()):
                return False
            self.items.append((value, size))
            self.bytes += size
            self.condition.notify_all()
            return True

    def get(self, block=True):
        with self.condition:
            while not self.items and not self.closed:
                if not block:
                    return None
                self.condition.wait()
            if not self.items:
                return None
            value, size = self.items.popleft()
            self.bytes -= size
            self.condition.notify_all()
            return value

    def close(self):
        with self.condition:
            self.closed = True
            self.items.clear()
            self.bytes = 0
            self.condition.notify_all()


def create_local_listener(address):
    """create_local_listener 保留 AF_PIPE 协议，并在 Windows 内核拒绝远端连接。"""
    if os.name != 'nt':
        raise ProxyError('Windows named pipes are required')
    import _winapi
    class LocalPipeListener(connection.PipeListener):
        def _new_handle(self, first=False):
            flags = _winapi.PIPE_ACCESS_DUPLEX | _winapi.FILE_FLAG_OVERLAPPED
            if first:
                flags |= _winapi.FILE_FLAG_FIRST_PIPE_INSTANCE
            return _winapi.CreateNamedPipe(self._address, flags,
                                          _winapi.PIPE_TYPE_MESSAGE | _winapi.PIPE_READMODE_MESSAGE | _winapi.PIPE_WAIT | 0x8,
                                          _winapi.PIPE_UNLIMITED_INSTANCES, 65536, 65536, _winapi.NMPWAIT_WAIT_FOREVER, _winapi.NULL)
    listener = connection.Listener.__new__(connection.Listener)
    listener._listener = LocalPipeListener(address)
    # 每次认证由受限 worker 完成，避免一个未认证客户端阻塞整个 accept。
    listener._authkey = None
    return listener


def windows_kernel():
    kernel = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel.CloseHandle.argtypes = [wintypes.HANDLE]
    kernel.CloseHandle.restype = wintypes.BOOL
    return kernel


class WindowsJob:
    """WindowsJob 把本代理的后台放入 Job，代理意外退出也不留下 writer。"""
    def __init__(self, process):
        class IO(ctypes.Structure):
            _fields_ = [(name, ctypes.c_ulonglong) for name in ('read', 'write', 'other', 'read_bytes', 'write_bytes', 'other_bytes')]
        class Basic(ctypes.Structure):
            _fields_ = [('process_time', ctypes.c_longlong), ('job_time', ctypes.c_longlong), ('flags', wintypes.DWORD),
                        ('min_working_set', ctypes.c_size_t), ('max_working_set', ctypes.c_size_t), ('active_limit', wintypes.DWORD),
                        ('affinity', ctypes.c_size_t), ('priority', wintypes.DWORD), ('scheduling', wintypes.DWORD)]
        class Extended(ctypes.Structure):
            _fields_ = [('basic', Basic), ('io', IO), ('process_memory', ctypes.c_size_t), ('job_memory', ctypes.c_size_t),
                        ('peak_process_memory', ctypes.c_size_t), ('peak_job_memory', ctypes.c_size_t)]
        self.kernel = windows_kernel()
        self.kernel.CreateJobObjectW.argtypes = [ctypes.c_void_p, wintypes.LPCWSTR]
        self.kernel.CreateJobObjectW.restype = wintypes.HANDLE
        self.kernel.SetInformationJobObject.argtypes = [wintypes.HANDLE, ctypes.c_int, ctypes.c_void_p, wintypes.DWORD]
        self.kernel.SetInformationJobObject.restype = wintypes.BOOL
        self.kernel.AssignProcessToJobObject.argtypes = [wintypes.HANDLE, wintypes.HANDLE]
        self.kernel.AssignProcessToJobObject.restype = wintypes.BOOL
        self.handle = self.kernel.CreateJobObjectW(None, None)
        if not self.handle:
            raise ProxyError('Cannot create the backend process guard')
        limits = Extended()
        limits.basic.flags = 0x2000  # JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
        if not self.kernel.SetInformationJobObject(self.handle, 9, ctypes.byref(limits), ctypes.sizeof(limits)) or not self.kernel.AssignProcessToJobObject(self.handle, int(process._handle)):
            self.close()
            raise ProxyError('Cannot protect the backend process lifetime')

    def close(self):
        if self.handle:
            self.kernel.CloseHandle(self.handle)
            self.handle = None


class WindowsAppWatch:
    """WindowsAppWatch 持有父应用句柄，避免 PID 被复用后误判仍在线。"""
    def __init__(self, pid, stop):
        self.stop = stop
        self.kernel = windows_kernel()
        self.kernel.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
        self.kernel.OpenProcess.restype = wintypes.HANDLE
        self.kernel.WaitForSingleObject.argtypes = [wintypes.HANDLE, wintypes.DWORD]
        self.kernel.WaitForSingleObject.restype = wintypes.DWORD
        self.handle = self.kernel.OpenProcess(0x100000, False, pid)
        if not self.handle or self.kernel.WaitForSingleObject(self.handle, 0) != 0x102:
            self.close()
            raise ProxyError('Desktop process is unavailable')
        self.thread = None

    def start(self):
        self.thread = threading.Thread(target=self._wait, daemon=True)
        self.thread.start()

    def _wait(self):
        while not self.stop.is_set():
            if self.kernel.WaitForSingleObject(self.handle, 200) != 0x102:
                self.stop.set()
                return

    def close(self):
        if getattr(self, 'thread', None) is not None:
            self.thread.join(timeout=0.5)
        if self.handle:
            self.kernel.CloseHandle(self.handle)
            self.handle = None


class Broker:
    """Broker 为每个输出维护独立有界队列，Router 不等待 pipe 客户端读取。"""
    def __init__(self, executable, cli_args, app_pid, registry_dir, stdin=None, stdout=None):
        self.executable = executable
        self.cli_args = list(cli_args)
        self.stdin = stdin if stdin is not None else sys.stdin.buffer
        self.stdout = stdout if stdout is not None else sys.stdout.buffer
        self.registry = Registry(registry_dir, app_pid)
        self.router = Router()
        self.stop = threading.Event()
        self.wake = threading.Event()
        self.incoming = {DESKTOP: FrameQueue(allow_oversized=True), 'backend': FrameQueue(allow_oversized=True), 'bridge': FrameQueue()}
        self.controls = queue.Queue(maxsize=MAX_BRIDGE_CLIENTS * 4)
        self.outputs = {DESKTOP: FrameQueue(allow_oversized=True), 'backend': FrameQueue(allow_oversized=True)}
        self.pending_outputs = {DESKTOP: deque(), 'backend': deque()}
        self.pending_output_counts = {DESKTOP: 0, 'backend': 0}
        self.cleanup_clients = set()
        self.connections = {}
        self.connection_lock = threading.Lock()
        self.slots = threading.BoundedSemaphore(MAX_BRIDGE_CLIENTS)
        self.process = self.listener = self.guard = self.watch = None
        self.connection_sequence = 0
        self.exit_code = 0

    def _thread(self, target, *args):
        thread = threading.Thread(target=target, args=args, daemon=True)
        thread.start()

    def _control(self, kind, client, value=None):
        while not self.stop.is_set():
            try:
                self.controls.put((kind, client, value), timeout=0.1)
                self.wake.set()
                return
            except queue.Full:
                continue

    def _post(self, client, frame):
        source = client if client in (DESKTOP, 'backend') else 'bridge'
        if not self.incoming[source].put((client, frame), len(frame), block=source != 'bridge', stop=self.stop):
            return False
        self.wake.set()
        return True

    def _read_stdio(self, client, stream):
        try:
            while not self.stop.is_set():
                line = stream.readline()
                if not line:
                    break
                frame = line.rstrip(b'\r\n')
                if not line.endswith(b'\n') or not self._post(client, frame):
                    break
        except Exception:
            pass
        finally:
            if client == DESKTOP:
                self.stop.set()
                self.wake.set()
            elif not self.stop.is_set():
                self.exit_code = 1
                self.stop.set()
                self.wake.set()

    def _write_stdio(self, client, stream):
        try:
            while not self.stop.is_set():
                frame = self.outputs[client].get()
                if frame is None:
                    return
                stream.write(frame + b'\n')
                stream.flush()
        except Exception:
            self.stop.set()
            self.wake.set()

    def _accept(self):
        while not self.stop.is_set():
            try:
                pipe = self.listener.accept()
            except Exception:
                if not self.stop.is_set():
                    self.stop.set()
                return
            if not self.slots.acquire(blocking=False):
                close_pipe(pipe)
                continue
            self.connection_sequence += 1
            client = 'bridge-' + str(self.connection_sequence)
            with self.connection_lock:
                self.connections[client] = pipe
            self._thread(self._serve, client, pipe)

    def _serve(self, client, pipe):
        authenticated = threading.Event()
        def expire():
            if not authenticated.is_set():
                close_pipe(pipe)
        timer = threading.Timer(AUTH_TIMEOUT_SECONDS, expire)
        timer.daemon = True
        timer.start()
        try:
            connection.deliver_challenge(pipe, self.registry.authkey)
            connection.answer_challenge(pipe, self.registry.authkey)
            authenticated.set()
            timer.cancel()
            self._control('connect', client, pipe)
            while not self.stop.is_set():
                frame = pipe.recv_bytes(MAX_FRAME_BYTES)
                if not frame or len(frame) > MAX_FRAME_BYTES or not self._post(client, frame):
                    break
        except Exception:
            pass
        finally:
            timer.cancel()
            close_pipe(pipe)
            self._control('disconnect', client)
            with self.connection_lock:
                self.connections.pop(client, None)
            self.slots.release()

    def _write_pipe(self, client, pipe, output):
        try:
            while not self.stop.is_set():
                frame = output.get()
                if frame is None:
                    return
                pipe.send_bytes(frame)
        except Exception:
            self._control('disconnect', client)

    def _disconnect(self, client):
        output = self.outputs.pop(client, None)
        if output is not None:
            output.close()
        with self.connection_lock:
            pipe = self.connections.get(client)
        if pipe is not None:
            close_pipe(pipe)
        return self.router.disconnect(client, defer_cleanup=True)

    def _queue_action(self, action):
        target = 'backend' if action.target == 'cleanup' else action.target
        if self.pending_output_counts[target] >= MAX_QUEUED_ACTIONS:
            raise ProxyError('Output transition queue is busy')
        self.pending_outputs[target].append(QueuedAction(action))
        self.pending_output_counts[target] += 1

    def _queue_cleanup(self, batch):
        if batch.peek() is None:
            return
        if batch.client in self.cleanup_clients or len(self.cleanup_clients) >= MAX_BRIDGE_CLIENTS:
            raise ProxyError('Cleanup transition queue is busy')
        self.cleanup_clients.add(batch.client)
        self.pending_outputs['backend'].append(batch)

    def _flush_outputs(self, target=None):
        """_flush_outputs 只尝试非阻塞入队；共享写入暂满时继续排空相反方向。"""
        for destination in (target,) if target is not None else (DESKTOP, 'backend'):
            waiting = self.pending_outputs[destination]
            while waiting and not self.stop.is_set():
                output = self.outputs.get(destination)
                if output is None or output.closed:
                    self.exit_code = 1
                    self.stop.set()
                    return
                item = waiting[0]
                cleanup = isinstance(item, CleanupBatch)
                if cleanup:
                    thread = item.peek()
                    if thread is None:
                        waiting.popleft()
                        self.cleanup_clients.discard(item.client)
                        continue
                    if item.action is None:
                        actions = self.router._cleanup(thread)
                        if actions and actions[0].target == 'cleanup':
                            break
                        if not actions:
                            item.advance()
                            continue
                        item.action = QueuedAction(actions[0])
                    queued = item.action
                else:
                    queued = item
                    if queued.action.target == 'cleanup':
                        actions = self.router._cleanup(queued.action.packet)
                        if actions and actions[0].target == 'cleanup':
                            break
                        if not actions:
                            waiting.popleft()
                            self.pending_output_counts[destination] -= 1
                            continue
                        queued.action = actions[0]
                if queued.frame is None:
                    try:
                        queued.frame = encode_frame(queued.action.packet, trusted=True)
                    except ProxyError:
                        self.exit_code = 1
                        self.stop.set()
                        return
                if not output.put(queued.frame, len(queued.frame), stop=self.stop):
                    if output.closed and not self.stop.is_set():
                        self.exit_code = 1
                        self.stop.set()
                    break
                if cleanup:
                    item.advance()
                else:
                    waiting.popleft()
                    self.pending_output_counts[destination] -= 1

    @staticmethod
    def _prepend(work, actions):
        work.appendleft(iter((actions,)) if isinstance(actions, CleanupBatch) else iter(actions))

    def _fail_bridge(self, work, owner, action):
        retry = self.router.abandon(action.packet.get('id')) if action.target == 'backend' else []
        cleanup = self._disconnect(owner)
        self._prepend(work, cleanup)
        self._prepend(work, retry)

    def _dispatch(self, actions):
        work = deque()
        self._prepend(work, actions)
        while work:
            if self.stop.is_set():
                return
            try:
                action = next(work[0])
            except StopIteration:
                work.popleft()
                continue
            if isinstance(action, CleanupBatch):
                self._queue_cleanup(action)
                self._flush_outputs('backend')
                continue
            if action.target == 'stop':
                self.stop.set()
                return
            if action.target == 'close':
                self._prepend(work, self._disconnect(action.packet))
                continue
            if action.target == 'cleanup':
                self._queue_action(action)
                self._flush_outputs('backend')
                continue
            output = self.outputs.get(action.target)
            if output is None:
                continue
            pending = self.router.pending.get(action.packet.get('id')) if action.target == 'backend' and 'method' in action.packet else None
            if pending is not None and pending.client is not None and pending.client not in self.router.clients:
                # 同次释放多个暂存请求时，前一项可能已使客户端断开；未发项必须丢弃。
                self._prepend(work, self.router.abandon(action.packet.get('id')))
                continue
            owner = pending.client if pending is not None else action.target
            trusted = owner in (DESKTOP, 'backend', None)
            if trusted:
                self._queue_action(action)
                self._flush_outputs(action.target)
                continue
            if action.target == 'backend':
                self._flush_outputs('backend')
                if self.pending_outputs['backend']:
                    self._fail_bridge(work, owner, action)
                    continue
            try:
                frame = encode_frame(action.packet)
            except ProxyError:
                if owner in self.router.clients and owner != DESKTOP:
                    self._fail_bridge(work, owner, action)
                    continue
                self.exit_code = 1
                self.stop.set()
                return
            if not output.put(frame, len(frame), stop=self.stop):
                if self.stop.is_set():
                    return
                if action.target in (DESKTOP, 'backend'):
                    if pending is not None and owner in self.router.clients and owner != DESKTOP:
                        self._fail_bridge(work, owner, action)
                        continue
                    self.exit_code = 1
                    self.stop.set()
                    return
                self._prepend(work, self._disconnect(action.target))

    def start(self):
        if os.name != 'nt':
            raise ProxyError('The desktop broker requires Windows')
        self.watch = WindowsAppWatch(self.registry.app_pid, self.stop)
        # env/cwd 默认继承桌面本次启动的数据，包括新的原生 MCP 管道地址。
        self.process = subprocess.Popen([self.executable, *self.cli_args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        stderr=None, creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
        self.guard = WindowsJob(self.process)
        self.listener = create_local_listener(self.registry.pipe)
        self.registry.publish()
        self.watch.start()
        self._thread(self._read_stdio, DESKTOP, self.stdin)
        self._thread(self._read_stdio, 'backend', self.process.stdout)
        self._thread(self._write_stdio, DESKTOP, self.stdout)
        self._thread(self._write_stdio, 'backend', self.process.stdin)
        self._thread(self._accept)

    def _handle_frame(self, client, frame):
        try:
            packet = decode_frame(frame, trusted=client in (DESKTOP, 'backend'))
            self._dispatch(self.router.backend(packet) if client == 'backend' else self.router.receive(client, packet))
        except ProxyError:
            if client in (DESKTOP, 'backend'):
                self.exit_code = 1
                self.stop.set()
            else:
                self._dispatch(self._disconnect(client))

    def run(self):
        try:
            self.start()
            while not self.stop.is_set():
                self.wake.clear()
                for _ in range(MAX_BRIDGE_CLIENTS * 4):
                    try:
                        kind, client, pipe = self.controls.get_nowait()
                    except queue.Empty:
                        break
                    if kind == 'connect':
                        output = FrameQueue()
                        self.outputs[client] = output
                        self._dispatch(self.router.connect(client))
                        if client in self.outputs:
                            self._thread(self._write_pipe, client, pipe, output)
                    else:
                        self._dispatch(self._disconnect(client))
                self._flush_outputs()
                # 桥接的输入也有独立预算；其流量不能挤掉桌面及后台输入。
                progress = False
                for source in (DESKTOP, 'backend', 'bridge'):
                    if source == DESKTOP and (self.pending_outputs[DESKTOP] or self.pending_outputs['backend']):
                        continue
                    if source == 'backend' and self.pending_outputs[DESKTOP]:
                        continue
                    if source == 'bridge' and self.pending_outputs['backend']:
                        continue
                    event = self.incoming[source].get(block=False)
                    if event is None:
                        continue
                    progress = True
                    client, frame = event
                    self._handle_frame(client, frame)
                if not progress:
                    self.wake.wait(0.1)
            return self.exit_code
        finally:
            self.shutdown()

    def shutdown(self):
        self.stop.set()
        self.wake.set()
        try:
            if self.listener is not None:
                close_pipe(self.listener)
            with self.connection_lock:
                pipes = list(self.connections.values())
            for pipe in pipes:
                close_pipe(pipe)
            for output in list(self.outputs.values()) + list(self.incoming.values()):
                output.close()
            for waiting in self.pending_outputs.values():
                waiting.clear()
            self.pending_output_counts = {DESKTOP: 0, 'backend': 0}
            self.cleanup_clients.clear()
            if self.guard is not None:
                self.guard.close()
            if self.process is not None:
                if self.process.poll() is None:
                    try:
                        self.process.terminate()
                    except OSError:
                        # Job 关闭可能已令进程退出；仍必须等句柄确认退出。
                        pass
                try:
                    self.process.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    self.process.kill()
                    self.process.wait(timeout=3)
                for stream in (self.process.stdin, self.process.stdout):
                    close_pipe(stream)
        finally:
            try:
                if self.watch is not None:
                    self.watch.close()
            finally:
                self.registry.cleanup()
                self.router.disconnect(DESKTOP)


def _global_option_width(cli_args, index):
    """与桌面启动器保持相同的全局选项范围，选项值不参与子命令识别。"""
    value = cli_args[index]
    if value in ('-c', '--config', '--enable', '--disable'):
        return 2 if index + 1 < len(cli_args) else -1
    if value.startswith(('--config=', '--enable=', '--disable=')) or (value.startswith('-c') and len(value) > 2):
        return 1
    return 0


def uses_stdio_app_server(cli_args):
    # 桌面可在 app-server 前后传配置；原参数仅用于识别，启动时完整保留。
    index = 0
    while index < len(cli_args):
        if cli_args[index] == 'app-server':
            index += 1
            break
        width = _global_option_width(cli_args, index)
        if width <= 0:
            return False
        index += width
    else:
        return False
    while index < len(cli_args):
        width = _global_option_width(cli_args, index)
        if width < 0:
            return False
        if width:
            index += width
            continue
        value = cli_args[index]
        if value in ('--help', '-h', '--', '--version', '-V'):
            return False
        if value == '--listen':
            if index + 1 == len(cli_args) or cli_args[index + 1] != 'stdio://':
                return False
            index += 2
            continue
        if value.startswith('--listen='):
            if value != '--listen=stdio://':
                return False
        elif not value.startswith('-'):
            return False
        index += 1
    return True


def main(argv=None):
    values = list(sys.argv[1:] if argv is None else argv)
    try:
        split = values.index('--')
    except ValueError:
        sys.stderr.write('Codex stdio proxy requires a CLI argument separator\n')
        return 2
    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument('--real-codex', required=True)
    parser.add_argument('--desktop-app-pid', required=True, type=int)
    parser.add_argument('--registry-dir', required=True)
    args = parser.parse_args(values[:split])
    cli_args = values[split + 1:]
    try:
        executable = Path(args.real_codex)
        if not executable.is_absolute() or not executable.is_file() or args.desktop_app_pid <= 0:
            raise ProxyError('Invalid launcher parameters')
        if not uses_stdio_app_server(cli_args):
            return subprocess.call([str(executable), *cli_args])
        return Broker(str(executable), cli_args, args.desktop_app_pid, args.registry_dir).run()
    except KeyboardInterrupt:
        return 130
    except Exception:
        sys.stderr.write('Codex stdio proxy could not continue\n')
        return 1


def finish_process(code):
    """finish_process 只用于独立进程的最终出口，Broker.run 必须已完成清理。

    父应用退出时 stdin 可能仍被其他句柄持有；daemon reader 仍在等数据，
    CPython 析构 buffered stdin 会等待它的锁。Job、pipe、registry 由
    Broker.shutdown 显式处理后，直接退出自身，避免再次做阻塞的 I/O 析构。
    """
    try:
        sys.stderr.flush()
    except (OSError, ValueError):
        pass
    os._exit(code)


if __name__ == '__main__':
    result = main()
    values = sys.argv[1:]
    if '--' in values and uses_stdio_app_server(values[values.index('--') + 1:]):
        finish_process(result)
    raise SystemExit(result)
