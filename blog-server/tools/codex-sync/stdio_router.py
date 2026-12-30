"""Pure routing state: the broker loop owns calls; no transport or resource access."""
import copy
from dataclasses import dataclass
from typing import Callable
from stdio_protocol import (Action, Pending, CleanupBatch, ProxyError, DESKTOP, BRIDGE_METHODS, SUBSCRIBE_METHODS, request_key, thread_id)

@dataclass(frozen=True)
class RouterLimits:
    max_clients: int
    pending_desktop: int
    pending_bridge: int
    pending_total: int
    frame_bytes: int
    queue_bytes: int
    queue_items: int

class RouterEngine:
    """Router 的状态只由 broker 主循环修改，不接触进程、文件或网络。"""
    def __init__(self, limits: Callable[[], RouterLimits], encoder: Callable, decoder: Callable):
        self._limits = limits
        self._encode = encoder
        self._decode = decoder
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
        if len(self.clients) - 1 >= self._limits().max_clients:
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
        limit = self._limits().pending_desktop if client == DESKTOP else self._limits().pending_bridge
        if key in self.live_ids[client] or len(self.live_ids[client]) >= limit or len(self.pending) + len(self.initialize_waiters) + len(self.deferred) >= self._limits().pending_total:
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
        frame = self._encode(packet, trusted=client == DESKTOP)
        # 退订屏障也只容纳一个超预算桌面帧，其余条数与字节限流继续生效。
        oversized_desktop = client == DESKTOP and not self.deferred
        if len(self.deferred) >= self._limits().queue_items or (self.deferred_bytes + len(frame) > self._limits().queue_bytes and not oversized_desktop):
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
                    packet = self._decode(frame, trusted=client == DESKTOP)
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
        if len(self.pending) + len(self.initialize_waiters) + len(self.deferred) >= self._limits().pending_total:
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
                if len(self.server_requests) > self._limits().pending_desktop:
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
