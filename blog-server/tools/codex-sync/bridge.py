"""Owner-only Codex bridge facade; transport and use cases have independent ports."""
import argparse
import base64
import ctypes
from ctypes import wintypes
import datetime as dt
import hashlib
import http.client
import importlib.util
import json
import math
import os
from pathlib import Path
import queue
import re
import stat
import subprocess
import sys
import threading
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import zlib

# Support trusted adjacent modules when this source is loaded through importlib.
_source_directory = str(Path(__file__).resolve().parent)
if _source_directory not in sys.path:
    sys.path.insert(0, _source_directory)

from bridge_protocol import (
    BridgeError, HistoryChanged, RPCError, RPCDisconnected, DeviceAuthError, DeadlineExpired, BridgePolicy,
    RUN_TIMEOUT_SECONDS,
    HTTP_JSON_MAX_BYTES,
    HTTP_RESPONSE_CHUNK_BYTES,
    HTTP_ENCODED_OVERHEAD_BYTES,
    OBSERVE_INTERVAL_SECONDS,
    RUN_ENDING_SECONDS,
    OFFLINE_SYNC_SECONDS,
    HISTORY_PAGE_SIZE,
    HEARTBEAT_BACKGROUND_SECONDS,
    BRIDGE_LOG_MAX_BYTES,
    ATTACHMENT_RETRY_ATTEMPTS,
    ATTACHMENT_RETRY_DELAY_SECONDS,
    DEFERRED_THREAD_SECONDS,
    OFFLINE_MAX_JOBS,
    OFFLINE_ARCHIVE_MAX_JOBS,
    OFFLINE_ARCHIVE_MAX_BYTES,
    OFFLINE_CONTEXT_MAX_RUNES,
    OFFLINE_THREAD_ID,
    OFFLINE_JOB_ID,
    OFFLINE_ARCHIVE_PARTS,
    OFFLINE_ARCHIVE_MARKER,
    HISTORY_CHANGED_MESSAGE,
)
from bridge_ports import LegacySymbols
from bridge_wiring import BridgeWiring
from bridge_http_codec import ResponseDecoder
from bridge_transport import HTTPTransport, RPCTransport
from bridge_logging import HeartbeatService, bridge_log as _write_log
from bridge_credentials import protect as _protect
from bridge_cli import main as _run_cli

spec = importlib.util.spec_from_file_location('codex_exporter', Path(__file__).with_name('export-codex-chats.py'))
exporter = importlib.util.module_from_spec(spec)
spec.loader.exec_module(exporter)
desktop_spec = importlib.util.spec_from_file_location('codex_desktop_transport', Path(__file__).with_name('desktop_transport.py'))
desktop_transport = importlib.util.module_from_spec(desktop_spec)
desktop_spec.loader.exec_module(desktop_transport)
attachment_spec = importlib.util.spec_from_file_location('codex_bridge_attachments', Path(__file__).with_name('bridge_attachments.py'))
attachments = importlib.util.module_from_spec(attachment_spec)
attachment_spec.loader.exec_module(attachments)


def _policy() -> BridgePolicy:
    return BridgePolicy(
        RUN_TIMEOUT_SECONDS=RUN_TIMEOUT_SECONDS,
        HTTP_JSON_MAX_BYTES=HTTP_JSON_MAX_BYTES,
        HTTP_RESPONSE_CHUNK_BYTES=HTTP_RESPONSE_CHUNK_BYTES,
        HTTP_ENCODED_OVERHEAD_BYTES=HTTP_ENCODED_OVERHEAD_BYTES,
        OBSERVE_INTERVAL_SECONDS=OBSERVE_INTERVAL_SECONDS,
        RUN_ENDING_SECONDS=RUN_ENDING_SECONDS,
        OFFLINE_SYNC_SECONDS=OFFLINE_SYNC_SECONDS,
        HISTORY_PAGE_SIZE=HISTORY_PAGE_SIZE,
        HEARTBEAT_BACKGROUND_SECONDS=HEARTBEAT_BACKGROUND_SECONDS,
        BRIDGE_LOG_MAX_BYTES=BRIDGE_LOG_MAX_BYTES,
        ATTACHMENT_RETRY_ATTEMPTS=ATTACHMENT_RETRY_ATTEMPTS,
        ATTACHMENT_RETRY_DELAY_SECONDS=ATTACHMENT_RETRY_DELAY_SECONDS,
        DEFERRED_THREAD_SECONDS=DEFERRED_THREAD_SECONDS,
        OFFLINE_MAX_JOBS=OFFLINE_MAX_JOBS,
        OFFLINE_ARCHIVE_MAX_JOBS=OFFLINE_ARCHIVE_MAX_JOBS,
        OFFLINE_ARCHIVE_MAX_BYTES=OFFLINE_ARCHIVE_MAX_BYTES,
        OFFLINE_CONTEXT_MAX_RUNES=OFFLINE_CONTEXT_MAX_RUNES,
        OFFLINE_THREAD_ID=OFFLINE_THREAD_ID,
        OFFLINE_JOB_ID=OFFLINE_JOB_ID,
        OFFLINE_ARCHIVE_PARTS=OFFLINE_ARCHIVE_PARTS,
        OFFLINE_ARCHIVE_MARKER=OFFLINE_ARCHIVE_MARKER,
        HISTORY_CHANGED_MESSAGE=HISTORY_CHANGED_MESSAGE,
    )


def _symbols() -> LegacySymbols:
    return LegacySymbols(
        policy=_policy,
        exporter=lambda: exporter,
        attachments=lambda: attachments,
        clock=lambda: time,
        Bridge=lambda *args, **kwargs: Bridge(*args, **kwargs),
        HTTP=lambda *args, **kwargs: HTTP(*args, **kwargs),
        HeartbeatKeeper=lambda *args, **kwargs: HeartbeatKeeper(*args, **kwargs),
        RPC=lambda *args, **kwargs: RPC(*args, **kwargs),
        _is_rpc_dead=lambda *args, **kwargs: _is_rpc_dead(*args, **kwargs),
        allowed_thread=lambda *args, **kwargs: allowed_thread(*args, **kwargs),
        atomic_json=lambda *args, **kwargs: atomic_json(*args, **kwargs),
        bridge_log=lambda *args, **kwargs: bridge_log(*args, **kwargs),
        deadline_timeout=lambda *args, **kwargs: deadline_timeout(*args, **kwargs),
        default_config=lambda *args, **kwargs: default_config(*args, **kwargs),
        hydrate=lambda *args, **kwargs: hydrate(*args, **kwargs),
        merge_offline_archive=lambda *args, **kwargs: merge_offline_archive(*args, **kwargs),
        offline_directory=lambda *args, **kwargs: offline_directory(*args, **kwargs),
        offline_job=lambda *args, **kwargs: offline_job(*args, **kwargs),
        offline_link=lambda *args, **kwargs: offline_link(*args, **kwargs),
        offline_timestamp=lambda *args, **kwargs: offline_timestamp(*args, **kwargs),
        protect=lambda *args, **kwargs: protect(*args, **kwargs),
        read_offline_archive=lambda *args, **kwargs: read_offline_archive(*args, **kwargs),
        read_offline_bytes=lambda *args, **kwargs: read_offline_bytes(*args, **kwargs),
        render_offline_archive=lambda *args, **kwargs: render_offline_archive(*args, **kwargs),
        snapshot=lambda *args, **kwargs: snapshot(*args, **kwargs),
    )


def deadline_timeout(default, deadline=None):
    if deadline is None:
        return default
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        raise DeadlineExpired('Local observation deadline reached')
    return min(default, remaining)


def atomic_json(path, data):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    temp = path.with_suffix('.tmp')
    with temp.open('w', encoding='utf-8') as file:
        os.chmod(temp, 0o600)
        json.dump(data, file, ensure_ascii=False)
        file.flush()
        os.fsync(file.fileno())
    os.replace(temp, path)


def hydrate(rpc, identity, deadline=None):
    thread = rpc.call('thread/read', {'threadId': identity, 'includeTurns': False}, deadline=deadline)['thread']
    turns = []
    cursor = None
    # Current Codex supports paginated full items; legacy exporter used includeTurns.
    while True:
        page = rpc.call('thread/turns/list', {'threadId': identity, 'cursor': cursor, 'limit': HISTORY_PAGE_SIZE, 'sortDirection': 'asc', 'itemsView': 'full'}, deadline=deadline)
        turns.extend(page['data'])
        cursor = page.get('nextCursor')
        if not cursor:
            break
        if len(turns) > 20000:
            raise BridgeError('Conversation exceeds the export budget')
    thread['turns'] = turns
    return thread


def allowed_thread(thread, roots):
    path = os.path.normcase(str(Path(thread['cwd']).resolve(strict=True)))
    if path not in roots or thread.get('parentThreadId'):
        raise BridgeError('Conversation is outside registered project roots')
    return path


def snapshot(thread, roots, secrets, summary=None):
    path = allowed_thread(thread, roots)
    messages = exporter.text_messages(thread, secrets)
    if not messages:
        return None
    value = {'id': thread['id'], 'title': exporter.thread_title(thread, secrets, summary), 'workspace': roots[path], 'updated_at': exporter.utc_time(thread['updatedAt']), 'messages': messages}
    if len(json.dumps(value, ensure_ascii=False).encode()) > exporter.MAX_FILE or len(messages) > 20000:
        raise BridgeError('Conversation exceeds the export budget')
    return value


def local_rpc(settings):
    if settings.get('desktop_proxy'):
        registry = settings.get('desktop_proxy_dir')
        if not isinstance(registry, str) or not registry:
            raise BridgeError('Desktop connection configuration is unavailable')
        endpoint = desktop_transport.active_endpoint(registry)
        if endpoint is None:
            # 桌面退出或尚未完成启动时等待重连，不能再启动第二个写入者。
            raise BridgeError('Desktop shared connection is unavailable')
        process = desktop_transport.SharedProcess(endpoint, protect)
        return RPC(settings['codex'], settings['projects'][0], process=process)
    return RPC(settings['codex'], settings['projects'][0])


def _is_rpc_dead(rpc):
    """判断本地 RPC 或其底层进程/共享管道是否已经断开或退出。"""
    if rpc is None:
        return True
    disconnected = getattr(rpc, 'disconnected', None)
    if disconnected is not None and callable(getattr(disconnected, 'is_set', None)) and disconnected.is_set() is True:
        return True
    process = getattr(rpc, 'process', None)
    if process is not None and callable(getattr(process, 'poll', None)):
        code = process.poll()
        if isinstance(code, int) and not isinstance(code, bool):
            return True
    return False


def default_config():
    return Path(os.environ.get('LOCALAPPDATA', str(Path.home()))) / 'Yia' / 'CodexBridge' / 'device.json'


def protect(data, decrypt=False):
    return _protect(data, decrypt=decrypt)


def response_bytes(response, deadline=None, limit=HTTP_JSON_MAX_BYTES, read_timeout=20):
    return ResponseDecoder(_policy, deadline_timeout).response_bytes(response, deadline, limit, read_timeout)


def bridge_log(log_path, event, **fields):
    return _write_log(log_path, event, max_bytes=BRIDGE_LOG_MAX_BYTES, **fields)


def offline_timestamp(value):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().offline_timestamp(value)


def offline_job(value):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().offline_job(value)


def offline_link(info):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().offline_link(info)


def offline_directory(root, create=False):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().offline_directory(root, create)


def render_offline_archive(value):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().render_offline_archive(value)


def read_offline_bytes(path):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().read_offline_bytes(path)


def read_offline_archive(path, identity, workspace):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().read_offline_archive(path, identity, workspace)


def merge_offline_archive(root, identity, workspace, incoming):
    return BridgeWiring(None, _symbols()).OfflineArchiveStore().merge_offline_archive(root, identity, workspace, incoming)


class HTTP(HTTPTransport):
    def _deadline(self, default, deadline=None):
        return deadline_timeout(default, deadline)

    def _decode(self, response, deadline=None, limit=HTTP_JSON_MAX_BYTES, read_timeout=20):
        return response_bytes(response, deadline, limit, read_timeout)

    @staticmethod
    def read_attachment_body(response, limit, deadline):
        if type(limit) is not int or not 0 <= limit <= attachments.MAX_FILE_BYTES:
            raise BridgeError('Attachment response exceeds the byte budget')
        return response_bytes(response, deadline, limit, read_timeout=45)


class RPC(RPCTransport):
    def _deadline(self, default, deadline=None):
        return deadline_timeout(default, deadline)


class HeartbeatKeeper(HeartbeatService):
    def __init__(self, server, token, interval=HEARTBEAT_BACKGROUND_SECONDS, log_path=None):
        super().__init__(server, token, interval, log_path,
                         http_factory=lambda *args, **kwargs: HTTP(*args, **kwargs),
                         log=lambda *args, **kwargs: bridge_log(*args, **kwargs))


class Bridge:
    """Compatibility facade owns shared coordination state, not transport or use-case rules."""
    log_path = None

    def __init__(self, settings, state_path, rpc=None, http=None, log_path=None):
        self.settings = settings
        self.state_path = Path(state_path)
        self.log_path = log_path
        self.roots = exporter.roots_for(settings['projects'])
        self.secrets = exporter.local_secrets(Path(os.environ.get('CODEX_HOME', str(Path.home() / '.codex'))))
        self.secrets.add(settings['token'])
        self.http = http or HTTP(settings['server'], settings['token'])
        self.rpc = rpc or local_rpc(settings)
        self.state = json.loads(self.state_path.read_text(encoding='utf-8')) if self.state_path.exists() else {'sync': {}, 'jobs': {}}
        self.last_sync = 0
        self.archive_catalog_supported = False
        self.offline_history_supported = False
        self.offline_history_ready = True
        self.concurrent_jobs = False
        self.chunked_attachments = False
        self.active_jobs = {}
        self.deferred_threads = {}

    def ensure_desktop_endpoint(self):
        """主动感知 Codex 桌面重启或本地 RPC 断开，确保连接就绪后再上报心跳与领取任务。"""
        rpc_dead = _is_rpc_dead(self.rpc)
        process = getattr(self.rpc, 'process', None)
        if not self.settings.get('desktop_proxy'):
            if rpc_dead:
                self.reconnect()
            return
        registry = self.settings.get('desktop_proxy_dir')
        if not isinstance(registry, str) or not registry:
            if rpc_dead:
                raise BridgeError('Desktop connection configuration is unavailable')
            return
        endpoint = desktop_transport.active_endpoint(registry)
        if endpoint is None:
            if rpc_dead:
                raise BridgeError('Desktop shared connection is unavailable')
            return
        current_pid = getattr(process, 'pid', None)
        if rpc_dead or (current_pid is not None and endpoint.get('pid') != current_pid):
            bridge_log(self.log_path, 'desktop_endpoint_changed', old_pid=current_pid, new_pid=endpoint.get('pid'))
            self.reconnect()

    def reconnect(self):
        # 只重建桥接自己的连接；任务意图和截止时间保留，不能重放 turn/start。
        self.rpc.close()
        self.rpc = local_rpc(self.settings)

    def recovery_deadline(self, record):
        deadline = record.get('deadline')
        if not isinstance(deadline, (int, float)) or isinstance(deadline, bool):
            return None
        try:
            return deadline if math.isfinite(deadline) else None
        except OverflowError:
            return None

    def changed_history(self, claim, turn_id='', deadline=None):
        self.report(claim, 'uncertain', turn_id, HISTORY_CHANGED_MESSAGE, deadline=deadline, interrupt_on_revoke=False)

    def _services(self) -> BridgeWiring:
        return BridgeWiring(self, _symbols())

    def save(self):
        return self._services().journal().save()

    def check_history(self, identity, thread, establish=False):
        return self._services().HistoryCheckpoints().check_history(identity, thread, establish)

    def pull_offline_history(self):
        return self._services().OfflineHistory().pull_offline_history()

    def offline_context(self, identity, thread, content, visible_turn_ids=()):
        return self._services().OfflineHistory().offline_context(identity, thread, content, visible_turn_ids)

    def sync(self, selected=(), deadline=None):
        return self._services().CatalogSync().sync(selected, deadline)

    def report(self, claim, phase, turn_id='', message='', deadline=None, interrupt_on_revoke=True):
        return self._services().ReceiptReporter().report(claim, phase, turn_id, message, deadline, interrupt_on_revoke)

    def missing_deadline(self, claim, turn_id):
        return self._services().TurnSettlement().missing_deadline(claim, turn_id)

    def interrupt_current(self, claim, turn_id, deadline=None):
        return self._services().TurnSettlement().interrupt_current(claim, turn_id, deadline)

    def finish_turn(self, claim, turn, deadline=None):
        return self._services().TurnSettlement().finish_turn(claim, turn, deadline)

    def watch_turn(self, claim, turn_id, deadline, monotonic_deadline=None):
        return self._services().TurnObserver().watch_turn(claim, turn_id, deadline, monotonic_deadline)

    def stop_expired(self, claim, turn_id, expires=None):
        return self._services().TurnObserver().stop_expired(claim, turn_id, expires)

    def observe_turn(self, claim, turn_id, expires):
        return self._services().TurnObserver().observe_turn(claim, turn_id, expires)

    def execute(self, claim):
        return self._services().TaskExecutor().execute(claim)

    def observe_active_jobs(self):
        return self._services().TurnObserver().observe_active_jobs()

    def claim_scheduled(self):
        return self._services().TaskScheduler().claim_scheduled()

    def once(self):
        return self._services().TaskScheduler().once()


def main():
    return _run_cli(_symbols())


if __name__ == '__main__':
    try:
        main()
    except (BridgeError, OSError, ValueError, KeyError) as error:
        print('Bridge stopped: ' + type(error).__name__, file=sys.stderr)
        sys.exit(1)
