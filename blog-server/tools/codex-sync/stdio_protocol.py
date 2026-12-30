"""RPC frame contracts and bounded queues, without process or filesystem ownership."""
import json
import threading
from collections import deque, namedtuple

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

def reject_json_constant(_):
    raise ValueError('Invalid JSON number')

def encode_frame(packet, *, trusted=False, max_bytes=MAX_FRAME_BYTES):
    try:
        value = json.dumps(packet, ensure_ascii=False, separators=(',', ':'), allow_nan=False).encode('utf-8')
    except (ValueError, TypeError, UnicodeError, RecursionError):
        raise ProxyError('Invalid RPC frame') from None
    if not trusted and len(value) > max_bytes:
        raise ProxyError('RPC frame is too large')
    return value

def decode_frame(value, *, trusted=False, max_bytes=MAX_FRAME_BYTES):
    if not value or (not trusted and len(value) > max_bytes):
        raise ProxyError('Invalid RPC frame size')
    try:
        packet = json.loads(value.decode('utf-8'), parse_constant=reject_json_constant)
    except (ValueError, UnicodeError, RecursionError):
        raise ProxyError('Invalid RPC frame') from None
    if not isinstance(packet, dict):
        raise ProxyError('Invalid RPC packet')
    return packet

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
