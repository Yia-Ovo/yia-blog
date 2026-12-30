"""Nonblocking output transitions and deferred unsubscribe cleanup."""
from collections import deque
import threading
from typing import Any, Callable, Protocol
from stdio_protocol import DESKTOP, ProxyError, QueuedAction, CleanupBatch

class OutputPort(Protocol):
    stop: threading.Event
    outputs: dict
    router: Any
    exit_code: int

    def _disconnect(self, client: str) -> Any: ...
    def _queue_action(self, action: Any) -> None: ...
    def _queue_cleanup(self, batch: Any) -> None: ...
    def _flush_outputs(self, target: str | None = None) -> None: ...
    def _prepend(self, work: deque, actions: Any) -> None: ...
    def _fail_bridge(self, work: deque, owner: str, action: Any) -> None: ...


class OutputDispatcher:
    """Owns pending/cleanup transitions; the port only exposes loop operations."""
    def __init__(self, port: OutputPort, codec: Callable, max_actions: Callable[[], int], max_clients: Callable[[], int]):
        self.port = port
        self.codec = codec
        self.max_actions = max_actions
        self.max_clients = max_clients
        self.pending_outputs = {DESKTOP: deque(), 'backend': deque()}
        self.pending_output_counts = {DESKTOP: 0, 'backend': 0}
        self.cleanup_clients = set()

    def queue_action(self, action):
        target = 'backend' if action.target == 'cleanup' else action.target
        if self.pending_output_counts[target] >= self.max_actions():
            raise ProxyError('Output transition queue is busy')
        self.pending_outputs[target].append(QueuedAction(action))
        self.pending_output_counts[target] += 1

    def queue_cleanup(self, batch):
        if batch.peek() is None:
            return
        if batch.client in self.cleanup_clients or len(self.cleanup_clients) >= self.max_clients():
            raise ProxyError('Cleanup transition queue is busy')
        self.cleanup_clients.add(batch.client)
        self.pending_outputs['backend'].append(batch)

    def flush_outputs(self, target=None):
        """_flush_outputs 只尝试非阻塞入队；共享写入暂满时继续排空相反方向。"""
        for destination in (target,) if target is not None else (DESKTOP, 'backend'):
            waiting = self.pending_outputs[destination]
            while waiting and not self.port.stop.is_set():
                output = self.port.outputs.get(destination)
                if output is None or output.closed:
                    self.port.exit_code = 1
                    self.port.stop.set()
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
                        actions = self.port.router._cleanup(thread)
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
                        actions = self.port.router._cleanup(queued.action.packet)
                        if actions and actions[0].target == 'cleanup':
                            break
                        if not actions:
                            waiting.popleft()
                            self.pending_output_counts[destination] -= 1
                            continue
                        queued.action = actions[0]
                if queued.frame is None:
                    try:
                        queued.frame = self.codec(queued.action.packet, trusted=True)
                    except ProxyError:
                        self.port.exit_code = 1
                        self.port.stop.set()
                        return
                if not output.put(queued.frame, len(queued.frame), stop=self.port.stop):
                    if output.closed and not self.port.stop.is_set():
                        self.port.exit_code = 1
                        self.port.stop.set()
                    break
                if cleanup:
                    item.advance()
                else:
                    waiting.popleft()
                    self.pending_output_counts[destination] -= 1

    @staticmethod
    def prepend(work, actions):
        work.appendleft(iter((actions,)) if isinstance(actions, CleanupBatch) else iter(actions))

    def fail_bridge(self, work, owner, action):
        retry = self.port.router.abandon(action.packet.get('id')) if action.target == 'backend' else []
        cleanup = self.port._disconnect(owner)
        self.port._prepend(work, cleanup)
        self.port._prepend(work, retry)

    def dispatch(self, actions):
        work = deque()
        self.port._prepend(work, actions)
        while work:
            if self.port.stop.is_set():
                return
            try:
                action = next(work[0])
            except StopIteration:
                work.popleft()
                continue
            if isinstance(action, CleanupBatch):
                self.port._queue_cleanup(action)
                self.port._flush_outputs('backend')
                continue
            if action.target == 'stop':
                self.port.stop.set()
                return
            if action.target == 'close':
                self.port._prepend(work, self.port._disconnect(action.packet))
                continue
            if action.target == 'cleanup':
                self.port._queue_action(action)
                self.port._flush_outputs('backend')
                continue
            output = self.port.outputs.get(action.target)
            if output is None:
                continue
            pending = self.port.router.pending.get(action.packet.get('id')) if action.target == 'backend' and 'method' in action.packet else None
            if pending is not None and pending.client is not None and pending.client not in self.port.router.clients:
                # 同次释放多个暂存请求时，前一项可能已使客户端断开；未发项必须丢弃。
                self.port._prepend(work, self.port.router.abandon(action.packet.get('id')))
                continue
            owner = pending.client if pending is not None else action.target
            trusted = owner in (DESKTOP, 'backend', None)
            if trusted:
                self.port._queue_action(action)
                self.port._flush_outputs(action.target)
                continue
            if action.target == 'backend':
                self.port._flush_outputs('backend')
                if self.pending_outputs['backend']:
                    self.port._fail_bridge(work, owner, action)
                    continue
            try:
                frame = self.codec(action.packet)
            except ProxyError:
                if owner in self.port.router.clients and owner != DESKTOP:
                    self.port._fail_bridge(work, owner, action)
                    continue
                self.port.exit_code = 1
                self.port.stop.set()
                return
            if not output.put(frame, len(frame), stop=self.port.stop):
                if self.port.stop.is_set():
                    return
                if action.target in (DESKTOP, 'backend'):
                    if pending is not None and owner in self.port.router.clients and owner != DESKTOP:
                        self.port._fail_bridge(work, owner, action)
                        continue
                    self.port.exit_code = 1
                    self.port.stop.set()
                    return
                self.port._prepend(work, self.port._disconnect(action.target))
