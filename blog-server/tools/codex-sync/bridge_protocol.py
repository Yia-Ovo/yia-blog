"""Bridge protocol values and failures; no file, HTTP, or process operations."""
from dataclasses import dataclass
from typing import Any
import re
import time

RUN_TIMEOUT_SECONDS = 1100

HTTP_JSON_MAX_BYTES = 9 << 20

HTTP_RESPONSE_CHUNK_BYTES = 64 << 10

HTTP_ENCODED_OVERHEAD_BYTES = 64 << 10

OBSERVE_INTERVAL_SECONDS = 10

RUN_ENDING_SECONDS = 65

OFFLINE_SYNC_SECONDS = 20

HISTORY_PAGE_SIZE = 10

HEARTBEAT_BACKGROUND_SECONDS = 15

BRIDGE_LOG_MAX_BYTES = 1 << 20

ATTACHMENT_RETRY_ATTEMPTS = 2

ATTACHMENT_RETRY_DELAY_SECONDS = 2

DEFERRED_THREAD_SECONDS = 10

OFFLINE_MAX_JOBS = 200

OFFLINE_ARCHIVE_MAX_JOBS = 20000

OFFLINE_ARCHIVE_MAX_BYTES = 8 << 20

OFFLINE_CONTEXT_MAX_RUNES = 6000

OFFLINE_THREAD_ID = re.compile(r'[a-z0-9-]{16,64}')

OFFLINE_JOB_ID = re.compile(r'[a-zA-Z0-9_-]{16,64}')

OFFLINE_ARCHIVE_PARTS = ('.private', '99-归档', '会话记录', 'ai-offline')

OFFLINE_ARCHIVE_MARKER = '<!-- Yia-Codex-Offline-History:1\n'

HISTORY_CHANGED_MESSAGE = '电脑原聊天历史发生变化，请在电脑核对；这条消息不会重复执行。'


class BridgeError(Exception):
    pass

class HistoryChanged(BridgeError):
    def __init__(self):
        super().__init__(HISTORY_CHANGED_MESSAGE)

class RPCError(BridgeError):
    """保留本机分类所需错误；异常文本不包含模型或服务端原始内容。"""
    def __init__(self, method, code=None, detail='', data=None):
        self.method = method
        self.code = code
        self.detail = detail if isinstance(detail, str) else ''
        self.data = data
        super().__init__('Codex rejected ' + method)

    def writer_conflict(self, thread_id):
        stem = ('thread ' + thread_id + ' already has ').lower()
        expected = tuple(prefix + stem + writer for prefix in ('', 'failed to resume thread: ')
                         for writer in ('a writer', 'an active writer'))
        return self.method == 'thread/resume' and self.detail.strip().rstrip('.').lower() in expected

class RPCDisconnected(RPCError):
    def __init__(self, method):
        super().__init__(method)
        self.args = ('Codex connection interrupted during ' + method,)

class DeviceAuthError(BridgeError):
    pass

class DeadlineExpired(BridgeError):
    pass

def deadline_timeout(default, deadline=None):
    if deadline is None:
        return default
    remaining = deadline - time.monotonic()
    if remaining <= 0:
        raise DeadlineExpired('Local observation deadline reached')
    return min(default, remaining)


@dataclass(frozen=True)
class BridgePolicy:
    RUN_TIMEOUT_SECONDS: Any = RUN_TIMEOUT_SECONDS
    HTTP_JSON_MAX_BYTES: Any = HTTP_JSON_MAX_BYTES
    HTTP_RESPONSE_CHUNK_BYTES: Any = HTTP_RESPONSE_CHUNK_BYTES
    HTTP_ENCODED_OVERHEAD_BYTES: Any = HTTP_ENCODED_OVERHEAD_BYTES
    OBSERVE_INTERVAL_SECONDS: Any = OBSERVE_INTERVAL_SECONDS
    RUN_ENDING_SECONDS: Any = RUN_ENDING_SECONDS
    OFFLINE_SYNC_SECONDS: Any = OFFLINE_SYNC_SECONDS
    HISTORY_PAGE_SIZE: Any = HISTORY_PAGE_SIZE
    HEARTBEAT_BACKGROUND_SECONDS: Any = HEARTBEAT_BACKGROUND_SECONDS
    BRIDGE_LOG_MAX_BYTES: Any = BRIDGE_LOG_MAX_BYTES
    ATTACHMENT_RETRY_ATTEMPTS: Any = ATTACHMENT_RETRY_ATTEMPTS
    ATTACHMENT_RETRY_DELAY_SECONDS: Any = ATTACHMENT_RETRY_DELAY_SECONDS
    DEFERRED_THREAD_SECONDS: Any = DEFERRED_THREAD_SECONDS
    OFFLINE_MAX_JOBS: Any = OFFLINE_MAX_JOBS
    OFFLINE_ARCHIVE_MAX_JOBS: Any = OFFLINE_ARCHIVE_MAX_JOBS
    OFFLINE_ARCHIVE_MAX_BYTES: Any = OFFLINE_ARCHIVE_MAX_BYTES
    OFFLINE_CONTEXT_MAX_RUNES: Any = OFFLINE_CONTEXT_MAX_RUNES
    OFFLINE_THREAD_ID: Any = OFFLINE_THREAD_ID
    OFFLINE_JOB_ID: Any = OFFLINE_JOB_ID
    OFFLINE_ARCHIVE_PARTS: Any = OFFLINE_ARCHIVE_PARTS
    OFFLINE_ARCHIVE_MARKER: Any = OFFLINE_ARCHIVE_MARKER
    HISTORY_CHANGED_MESSAGE: Any = HISTORY_CHANGED_MESSAGE
