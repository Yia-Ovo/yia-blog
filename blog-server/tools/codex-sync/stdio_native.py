"""Windows resource ownership and registry persistence, injected by the facade."""
import base64
import ctypes
from ctypes import wintypes
import json
from multiprocessing import connection
import os
from pathlib import Path
import secrets
import threading
import time
from typing import Callable
from stdio_protocol import ProxyError

_ATOMIC_REPLACE_ATTEMPTS = 8
_ATOMIC_REPLACE_RETRY_SECONDS = 0.025
_WINDOWS_REPLACE_SHARING_ERRORS = frozenset((5, 32))

def protect(data, decrypt=False, *, platform=None):
    """protect 与桥接 DPAPI 格式相同，安装的独立代理无需加载桥接源码。"""
    if (os.name if platform is None else platform) != 'nt':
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

def _replace_atomically(temporary, path):
    """仅重试 Windows 文件共享冲突；次数耗尽或非共享错误时原样抛出。"""
    for attempt in range(_ATOMIC_REPLACE_ATTEMPTS):
        try:
            os.replace(temporary, path)
            return
        except OSError as error:
            transient = getattr(error, 'winerror', None) in _WINDOWS_REPLACE_SHARING_ERRORS
            if not transient or attempt + 1 >= _ATOMIC_REPLACE_ATTEMPTS:
                raise
            time.sleep(_ATOMIC_REPLACE_RETRY_SECONDS)

def atomic_json(path, data):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = path.with_suffix('.tmp')
    try:
        with temporary.open('w', encoding='utf-8') as stream:
            os.chmod(temporary, 0o600)
            json.dump(data, stream, ensure_ascii=False)
            stream.flush()
            os.fsync(stream.fileno())
        _replace_atomically(temporary, path)
    except BaseException:
        try:
            temporary.unlink(missing_ok=True)
        except OSError:
            # 清理失败不能覆盖导致发布失败的原始异常。
            pass
        raise

class RegistryResource:
    """Registry 只拥有本 PID 的两个精确文件，清理不扫描其他 broker。"""
    def __init__(self, directory, app_pid, write: Callable, protect_value: Callable, version: Callable[[], int]):
        self._write = write
        self._protect = protect_value
        self._version = version
        self.pid = os.getpid()
        self.app_pid = app_pid
        self.path = Path(directory).resolve() / ('broker-' + str(self.pid) + '.json')
        self.pipe = r'\\.\pipe\yia-codex-stdio-' + str(self.pid) + '-' + secrets.token_hex(16)
        self.authkey = secrets.token_bytes(32)

    def publish(self):
        self._write(self.path, {'version': self._version(), 'pid': self.pid, 'app_pid': self.app_pid,
                               'pipe': self.pipe, 'protected_auth': base64.b64encode(self._protect(self.authkey)).decode('ascii')})

    def cleanup(self):
        for path in (self.path, self.path.with_suffix('.tmp')):
            try:
                path.unlink(missing_ok=True)
            except OSError:
                pass

def close_pipe(pipe):
    try:
        pipe.close()
    except OSError:
        pass

def create_local_listener(address, *, platform=None):
    """create_local_listener 保留 AF_PIPE 协议，并在 Windows 内核拒绝远端连接。"""
    if (os.name if platform is None else platform) != 'nt':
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
    def __init__(self, process, kernel_factory=windows_kernel):
        class IO(ctypes.Structure):
            _fields_ = [(name, ctypes.c_ulonglong) for name in ('read', 'write', 'other', 'read_bytes', 'write_bytes', 'other_bytes')]
        class Basic(ctypes.Structure):
            _fields_ = [('process_time', ctypes.c_longlong), ('job_time', ctypes.c_longlong), ('flags', wintypes.DWORD),
                        ('min_working_set', ctypes.c_size_t), ('max_working_set', ctypes.c_size_t), ('active_limit', wintypes.DWORD),
                        ('affinity', ctypes.c_size_t), ('priority', wintypes.DWORD), ('scheduling', wintypes.DWORD)]
        class Extended(ctypes.Structure):
            _fields_ = [('basic', Basic), ('io', IO), ('process_memory', ctypes.c_size_t), ('job_memory', ctypes.c_size_t),
                        ('peak_process_memory', ctypes.c_size_t), ('peak_job_memory', ctypes.c_size_t)]
        self.kernel = kernel_factory()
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
    def __init__(self, pid, stop, kernel_factory=windows_kernel):
        self.stop = stop
        self.kernel = kernel_factory()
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
