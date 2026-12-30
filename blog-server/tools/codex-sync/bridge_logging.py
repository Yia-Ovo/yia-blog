"""Redacted status logging and independent keep-alive lifecycle."""
from pathlib import Path
import threading
import time
from typing import Callable
from bridge_protocol import BridgeError, DeviceAuthError

def bridge_log(log_path, event, *, max_bytes, **fields):
    """写脱敏滚动状态日志（绝不记录 Token、提示词正文或原始模型响应）。"""
    if not log_path:
        return
    try:
        path = Path(log_path)
        path.parent.mkdir(parents=True, exist_ok=True)
        if path.exists() and path.stat().st_size > max_bytes:
            backup = path.with_name(path.name + '.1')
            try:
                if backup.exists():
                    backup.unlink()
                path.replace(backup)
            except OSError:
                pass
        ts = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
        meta = ' '.join(f'{k}={v}' for k, v in fields.items() if v is not None and v != '')
        line = f'[{ts}] {event}' + (f' {meta}' if meta else '') + '\n'
        with path.open('a', encoding='utf-8', errors='replace') as handle:
            handle.write(line)
    except OSError:
        pass


class HeartbeatService:
    """独立后台心跳线程：仅在本地 RPC 就绪期间持续保活，避免下载大附件或等待 RPC 时被误判离线，也不在桌面未连接时误报在线。"""
    def __init__(self, server, token, interval, log_path, *, http_factory: Callable, log: Callable):
        self.http = http_factory(server, token)
        self.log = log
        self.interval = interval
        self.log_path = log_path
        self.stop_event = threading.Event()
        self.ready_event = threading.Event()
        self.auth_revoked = threading.Event()
        self.thread = threading.Thread(target=self._run, name='yia-codex-heartbeat', daemon=True)

    def start(self):
        self.thread.start()

    def set_ready(self, ready):
        if ready:
            self.ready_event.set()
        else:
            self.ready_event.clear()

    def stop(self):
        self.ready_event.clear()
        self.stop_event.set()

    def _run(self):
        while not self.stop_event.wait(self.interval):
            if not self.ready_event.is_set():
                continue
            try:
                self.http.post('heartbeat', {'supports_attachments': True}, deadline=time.monotonic() + 12)
            except DeviceAuthError:
                self.auth_revoked.set()
                self.log(self.log_path, 'heartbeat_auth_revoked')
                return
            except (BridgeError, OSError, ValueError) as exc:
                self.log(self.log_path, 'heartbeat_warn', err=type(exc).__name__)
