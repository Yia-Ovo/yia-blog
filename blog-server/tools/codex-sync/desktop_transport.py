"""同一 Windows 用户通过认证命名管道接入桌面的既有 stdio 后台。"""
import base64
import ctypes
from ctypes import wintypes
import json
from multiprocessing import AuthenticationError
from multiprocessing.connection import Client, answer_challenge, deliver_challenge
import os
from pathlib import Path
import queue
import re
import subprocess
import threading
import time

MAX_FRAME_BYTES = 8 << 20
PIPE_NAME = re.compile(r'\\\\\.\\pipe\\yia-codex-stdio-[a-zA-Z0-9_-]{1,120}\Z')
REGISTRY_NAME = re.compile(r'broker-([1-9][0-9]*)\.json\Z')
PROCESS_CLOCK_SKEW_SECONDS = 60
ERROR_FILE_NOT_FOUND = 2
NMPWAIT_NOWAIT = 1


def process_alive(identity):
    if not isinstance(identity, int) or isinstance(identity, bool) or identity <= 0:
        return False
    if os.name != 'nt':
        try:
            os.kill(identity, 0)
            return True
        except OSError:
            return False
    kernel = ctypes.windll.kernel32
    kernel.OpenProcess.argtypes = (wintypes.DWORD, wintypes.BOOL, wintypes.DWORD)
    kernel.OpenProcess.restype = wintypes.HANDLE
    kernel.WaitForSingleObject.argtypes = (wintypes.HANDLE, wintypes.DWORD)
    kernel.CloseHandle.argtypes = (wintypes.HANDLE,)
    handle = kernel.OpenProcess(0x00100000, False, identity)
    if not handle:
        return False
    try:
        return kernel.WaitForSingleObject(handle, 0) == 258
    finally:
        kernel.CloseHandle(handle)


def process_created_at(identity):
    """返回指定 Windows 进程的创建 Unix 时间戳；不可读或非 Windows 返回 None。"""
    if os.name != 'nt' or not isinstance(identity, int) or isinstance(identity, bool) or identity <= 0:
        return None
    kernel = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel.OpenProcess.argtypes = (wintypes.DWORD, wintypes.BOOL, wintypes.DWORD)
    kernel.OpenProcess.restype = wintypes.HANDLE
    kernel.GetProcessTimes.argtypes = (
        wintypes.HANDLE,
        ctypes.POINTER(wintypes.FILETIME),
        ctypes.POINTER(wintypes.FILETIME),
        ctypes.POINTER(wintypes.FILETIME),
        ctypes.POINTER(wintypes.FILETIME),
    )
    kernel.GetProcessTimes.restype = wintypes.BOOL
    kernel.CloseHandle.argtypes = (wintypes.HANDLE,)
    kernel.CloseHandle.restype = wintypes.BOOL
    handle = kernel.OpenProcess(0x1000, False, identity)
    if not handle:
        return None
    try:
        created, exited, kernel_t, user_t = (
            wintypes.FILETIME(),
            wintypes.FILETIME(),
            wintypes.FILETIME(),
            wintypes.FILETIME(),
        )
        if not kernel.GetProcessTimes(
            handle,
            ctypes.byref(created),
            ctypes.byref(exited),
            ctypes.byref(kernel_t),
            ctypes.byref(user_t),
        ):
            return None
        ticks = (created.dwHighDateTime << 32) | created.dwLowDateTime
        return (ticks - 116444736000000000) / 1e7
    finally:
        kernel.CloseHandle(handle)


def pipe_exists(pipe):
    """无连接探测命名管道是否存在，识别 Windows PID 复用命中的过期注册文件。"""
    if os.name != 'nt':
        return True
    if not isinstance(pipe, str) or not PIPE_NAME.fullmatch(pipe):
        return False
    kernel = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel.WaitNamedPipeW.argtypes = (wintypes.LPCWSTR, wintypes.DWORD)
    kernel.WaitNamedPipeW.restype = wintypes.BOOL
    if kernel.WaitNamedPipeW(pipe, NMPWAIT_NOWAIT):
        return True
    # ERROR_FILE_NOT_FOUND(2) 说明内核已无此命名管道；BUSY/TIMEOUT 等均视为管道存在。
    return ctypes.get_last_error() != ERROR_FILE_NOT_FOUND


def active_endpoint(directory, alive=process_alive, pipe_ready=None, created_at=None):
    """不清理其他进程的注册文件；发现活着但损坏的注册时不退回独立写入者。"""
    directory = Path(directory)
    if not directory.is_absolute():
        raise OSError('Desktop connection directory must be absolute')
    if not directory.exists():
        return None
    if pipe_ready is None:
        pipe_ready = pipe_exists if alive is process_alive else (lambda _pipe: True)
    if created_at is None:
        created_at = process_created_at if alive is process_alive else (lambda _pid: None)
    endpoints = []
    for path in directory.glob('broker-*.json'):
        matched = REGISTRY_NAME.fullmatch(path.name)
        if not matched:
            continue
        broker_pid = int(matched[1])
        if not alive(broker_pid):
            continue
        try:
            stat_info = path.stat()
        except OSError:
            continue
        # 若该 PID 的当前进程在注册文件写入之后才创建，说明发生了 OS PID 复用，文件已过期。
        broker_created = created_at(broker_pid)
        if broker_created is not None and broker_created > stat_info.st_mtime + PROCESS_CLOCK_SKEW_SECONDS:
            continue
        try:
            if stat_info.st_size > 32 << 10:
                raise ValueError()
            value = json.loads(path.read_text(encoding='utf-8'))
            if not isinstance(value, dict) or type(value.get('version')) is not int or value['version'] != 1 or type(value.get('pid')) is not int or value['pid'] != broker_pid:
                raise ValueError()
            if type(value.get('app_pid')) is not int or value['app_pid'] <= 0:
                raise ValueError()
            if not alive(value['app_pid']):
                continue
            app_created = created_at(value['app_pid'])
            if app_created is not None and app_created > stat_info.st_mtime + PROCESS_CLOCK_SKEW_SECONDS:
                continue
            if not isinstance(value.get('pipe'), str) or not PIPE_NAME.fullmatch(value['pipe']):
                raise ValueError()
            encoded = value.get('protected_auth')
            if not isinstance(encoded, str) or not 1 <= len(encoded) <= 16384:
                raise ValueError()
            base64.b64decode(encoded, validate=True)
        except (ValueError, TypeError, OSError):
            raise OSError('Desktop connection metadata is unavailable') from None
        if not pipe_ready(value['pipe']):
            continue
        endpoints.append(value)
    if len(endpoints) > 1:
        raise OSError('More than one desktop connection is active')
    return endpoints[0] if endpoints else None


class _AuthenticationIO:
    """标准库 HMAC 握手的每次接收也共享同一个有界截止时间。"""
    def __init__(self, connection):
        self.connection = connection
        self.deadline = time.monotonic() + 3

    def send_bytes(self, value):
        self.connection.send_bytes(value)

    def recv_bytes(self, maxlength):
        remaining = self.deadline - time.monotonic()
        if remaining <= 0 or not self.connection.poll(remaining):
            raise OSError('Desktop authentication timed out')
        return self.connection.recv_bytes(maxlength)


def authenticated_client(pipe, auth):
    connection = Client(pipe, family='AF_PIPE', authkey=None)
    try:
        bounded = _AuthenticationIO(connection)
        answer_challenge(bounded, auth)
        deliver_challenge(bounded, auth)
        return connection
    except (AuthenticationError, OSError, EOFError, ValueError):
        connection.close()
        raise OSError('Desktop connection could not be authenticated') from None


class _PipeInput:
    def __init__(self, process):
        self.process = process

    def write(self, text):
        if self.process.poll() is not None:
            raise BrokenPipeError('Desktop connection ended')
        raw = text.encode('utf-8')
        if len(raw) > MAX_FRAME_BYTES:
            raise OSError('Desktop request exceeds the frame limit')
        # 写线程防止命名管道拥塞阻塞调用线程；RPC 自己维护响应的剩余预算。
        try:
            self.process.outgoing.put(raw.rstrip(b'\n'), timeout=1)
        except queue.Full:
            self.process.close()
            raise OSError('Desktop connection is congested') from None
        return len(text)

    def flush(self):
        pass

    def close(self):
        self.process.close()


class _PipeOutput:
    def __init__(self, process):
        self.process = process

    def __iter__(self):
        try:
            while self.process.poll() is None:
                raw = self.process.connection.recv_bytes(MAX_FRAME_BYTES)
                value = json.loads(raw)
                if not isinstance(value, dict):
                    break
                # 审批始终由桌面处理。协议异常也不能替其他聊天拒绝或批准操作。
                if 'id' in value and 'method' in value:
                    break
                yield raw.decode('utf-8') + '\n'
        except (EOFError, OSError, ValueError, UnicodeError):
            pass
        finally:
            self.process.close()


class SharedProcess:
    """提供 RPC 所需的管道接口；关闭对象只断开本客户端，不终止桌面后台。"""
    shared = True

    def __init__(self, endpoint, decrypt, connection=None):
        self.endpoint = endpoint
        self.pid = endpoint['pid']
        self.app_pid = endpoint['app_pid']
        self.closed = threading.Event()
        self.outgoing = queue.Queue(maxsize=32)
        if connection is None:
            if os.name != 'nt':
                raise OSError('Desktop shared connections require Windows')
            auth = decrypt(base64.b64decode(endpoint['protected_auth'], validate=True), decrypt=True)
            if len(auth) != 32:
                raise OSError('Desktop connection credential is invalid')
            wait_pipe = ctypes.windll.kernel32.WaitNamedPipeW
            wait_pipe.argtypes = (wintypes.LPCWSTR, wintypes.DWORD)
            wait_pipe.restype = wintypes.BOOL
            if not wait_pipe(endpoint['pipe'], 2000):
                raise OSError('Desktop connection is not ready')
            try:
                connection = authenticated_client(endpoint['pipe'], auth)
            except (AuthenticationError, OSError, EOFError, ValueError):
                raise OSError('Desktop connection could not be authenticated') from None
        self.connection = connection
        self.stdin = _PipeInput(self)
        self.stdout = _PipeOutput(self)
        threading.Thread(target=self._send, daemon=True).start()

    def _send(self):
        try:
            while not self.closed.is_set():
                value = self.outgoing.get()
                if value is None:
                    return
                self.connection.send_bytes(value)
        except (OSError, EOFError, ValueError):
            self.close()

    def close(self):
        if not self.closed.is_set():
            self.closed.set()
            try:
                self.connection.close()
            except OSError:
                pass
            try:
                self.outgoing.put_nowait(None)
            except queue.Full:
                pass

    def poll(self):
        return 0 if self.closed.is_set() else None

    def wait(self, timeout=None):
        if not self.closed.wait(timeout):
            raise subprocess.TimeoutExpired('Desktop shared connection', timeout)
        return 0

    def terminate(self):
        self.close()
