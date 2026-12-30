"""bridge observation collaborators; preserve the existing protocol and ordering."""
from typing import Callable
import queue
import time
from bridge_protocol import BridgePolicy, BridgeError, HistoryChanged, RPCError, RPCDisconnected, DeviceAuthError, DeadlineExpired
from bridge_ports import DataPorts, IOPorts, ModulePorts, TurnObserverHooks


class TurnObserver:
    def __init__(self, *, data: DataPorts, io: IOPorts, modules: ModulePorts, hooks: TurnObserverHooks, policy: Callable[[], BridgePolicy]):
        self.data = data
        self.io = io
        self.modules = modules
        self.hooks = hooks
        self._policy = policy

    @property
    def policy(self) -> BridgePolicy:
        return self._policy()

    def watch_turn(self, claim, turn_id, deadline, monotonic_deadline=None):
        # 持久化使用绝对时间，本轮等待用单调时钟，读回后仍使用同一截止时间。
        expires = monotonic_deadline if monotonic_deadline is not None else self.modules.clock().monotonic() + deadline - self.modules.clock().time()
        if self.data.runtime.get('concurrent_jobs', False):
            active = self.data.runtime.get('active_jobs', {})
            identity = claim['job']['id']
            if identity in active and (active[identity]['turn'] != turn_id or active[identity]['claim']['lease'] != claim['lease']):
                raise BridgeError('Active task identity changed')
            if identity not in active and len(active) >= 2:
                raise BridgeError('Local task capacity reached')
            active[identity] = {'claim': claim, 'turn': turn_id, 'expires': expires, 'next_poll': 0}
            self.data.runtime.set('active_jobs', active)
            self.hooks.report(claim, 'running', turn_id, deadline=min(expires, self.modules.clock().monotonic() + 8))
            return
        try:
            self.hooks.observe_turn(claim, turn_id, expires)
            return
        except HistoryChanged:
            self.hooks.changed_history(claim, turn_id, deadline=expires + self.policy.RUN_ENDING_SECONDS)
            return
        except DeadlineExpired:
            pass
        self.hooks.stop_expired(claim, turn_id, expires)

    def stop_expired(self, claim, turn_id, expires=None):
        # 观察提前于服务器租约 100 秒结束；结束步骤最多共享 65 秒，保留其余开销。
        ending = (expires if expires is not None else self.modules.clock().monotonic()) + self.policy.RUN_ENDING_SECONDS
        stopped = self.hooks.interrupt_current(claim, turn_id, deadline=ending)
        message = '任务超时已请求停止，请在本机检查。' if stopped else '任务已超时，请在本机检查；不会重复执行。'
        self.hooks.report(claim, 'uncertain', turn_id, message, deadline=ending)

    def observe_turn(self, claim, turn_id, expires):
        job = claim['job']
        self.hooks.report(claim, 'running', turn_id, deadline=expires)
        next_heartbeat = 0
        next_snapshot = 0
        next_poll = 0
        while self.modules.clock().monotonic() < expires:
            if self.modules.clock().monotonic() >= next_heartbeat:
                try:
                    self.io.http().post('heartbeat', {'supports_attachments': True}, deadline=expires)
                except DeviceAuthError:
                    self.hooks.interrupt_current(claim, turn_id, deadline=expires + self.policy.RUN_ENDING_SECONDS)
                    raise
                except DeadlineExpired:
                    raise
                except BridgeError:
                    pass  # 临时网络故障不重新启动已经接收的本地任务。
                next_heartbeat = self.modules.clock().monotonic() + 10
            if self.modules.clock().monotonic() >= next_poll:
                # 重连后没有旧连接的通知订阅，只读查询同一 turn，也补偿丢失的完成通知。
                thread = self.hooks.hydrate(self.io.rpc(), job['thread_id'], deadline=expires)
                self.hooks.allowed_thread(thread, self.data.roots())
                self.hooks.check_history(job['thread_id'], thread)
                turn = next((item for item in thread['turns'] if item.get('id') == turn_id), None)
                if turn and turn['status'] in ('completed', 'failed', 'interrupted'):
                    self.hooks.finish_turn(claim, turn, deadline=expires)
                    return
                try:
                    self.hooks.sync((job['thread_id'],), deadline=expires)
                except DeviceAuthError:
                    self.hooks.interrupt_current(claim, turn_id, deadline=expires + self.policy.RUN_ENDING_SECONDS)
                    raise
                except (DeadlineExpired, RPCDisconnected):
                    raise
                except HistoryChanged:
                    raise
                except BridgeError:
                    pass
                next_poll = self.modules.clock().monotonic() + self.policy.OBSERVE_INTERVAL_SECONDS
            try:
                event = self.io.rpc().events.get(timeout=self.hooks.deadline_timeout(1, expires))
            except queue.Empty:
                continue
            params = event.get('params', {})
            if params.get('threadId') != job['thread_id']:
                continue
            if event['method'] == 'item/completed' and self.modules.clock().monotonic() >= next_snapshot:
                try:
                    self.hooks.sync((job['thread_id'],), deadline=expires)
                except DeviceAuthError:
                    self.hooks.interrupt_current(claim, turn_id, deadline=expires + self.policy.RUN_ENDING_SECONDS)
                    raise
                except (DeadlineExpired, RPCDisconnected):
                    raise
                except HistoryChanged:
                    raise
                except BridgeError:
                    pass
                next_snapshot = self.modules.clock().monotonic() + 3
            if event['method'] == 'turn/completed' and params['turn']['id'] == turn_id:
                self.hooks.finish_turn(claim, params['turn'], deadline=expires)
                return
        raise DeadlineExpired('Local observation deadline reached')

    def observe_active_jobs(self):
        """按thread/turn分发通知，每个任务只观察一步，不等待整个回答结束。"""
        active = self.data.runtime.get('active_jobs', {})
        for _ in range(256):
            try:
                event = self.io.rpc().events.get_nowait()
            except queue.Empty:
                break
            params = event.get('params', {})
            for item in active.values():
                if params.get('threadId') == item['claim']['job']['thread_id'] and event.get('method') in ('item/completed', 'turn/completed'):
                    item['next_poll'] = 0
        for identity, item in list(active.items()):
            claim, turn_id, expires = item['claim'], item['turn'], item['expires']
            if self.modules.clock().monotonic() < item['next_poll']:
                continue
            deadline = min(expires, self.modules.clock().monotonic() + 8)
            try:
                if self.modules.clock().monotonic() >= expires:
                    self.hooks.stop_expired(claim, turn_id, expires)
                    active.pop(identity, None)
                    continue
                thread = self.hooks.hydrate(self.io.rpc(), claim['job']['thread_id'], deadline=deadline)
                self.hooks.allowed_thread(thread, self.data.roots())
                self.hooks.check_history(claim['job']['thread_id'], thread)
                turn = next((turn for turn in thread['turns'] if turn.get('id') == turn_id), None)
                if not turn:
                    self.hooks.report(claim, 'uncertain', turn_id, '无法核对原任务，请在电脑检查；不会重复执行。', deadline=deadline)
                    active.pop(identity, None)
                elif turn['status'] in ('completed', 'failed', 'interrupted'):
                    self.hooks.finish_turn(claim, turn, deadline=deadline)
                    active.pop(identity, None)
                    self.io.rpc().call('thread/unsubscribe', {'threadId': claim['job']['thread_id']}, deadline=deadline)
                else:
                    self.hooks.sync((claim['job']['thread_id'],), deadline=deadline)
            except DeviceAuthError:
                # 撤权影响整台设备，分别只停止本机已记录的原turn。
                for known in active.values():
                    self.hooks.interrupt_current(known['claim'], known['turn'], deadline=self.modules.clock().monotonic() + 8)
                raise
            except RPCDisconnected:
                raise
            except HistoryChanged:
                self.hooks.changed_history(claim, turn_id, deadline=self.modules.clock().monotonic() + 8)
                active.pop(identity, None)
            except (BridgeError, OSError, ValueError, KeyError):
                # 单次观察失败保留原任务，下轮核对；不能把8秒片段预算当作任务总超时。
                pass
            item['next_poll'] = self.modules.clock().monotonic() + self.policy.OBSERVE_INTERVAL_SECONDS
