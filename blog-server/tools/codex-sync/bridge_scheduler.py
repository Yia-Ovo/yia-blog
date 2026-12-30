"""bridge scheduler collaborators; preserve the existing protocol and ordering."""
from typing import Callable
import time
from bridge_protocol import BridgePolicy, BridgeError, HistoryChanged, RPCError, RPCDisconnected, DeviceAuthError, DeadlineExpired
from bridge_ports import DataPorts, IOPorts, ModulePorts, TaskSchedulerHooks


class TaskScheduler:
    def __init__(self, *, data: DataPorts, io: IOPorts, modules: ModulePorts, hooks: TaskSchedulerHooks, policy: Callable[[], BridgePolicy]):
        self.data = data
        self.io = io
        self.modules = modules
        self.hooks = hooks
        self._policy = policy

    @property
    def policy(self) -> BridgePolicy:
        return self._policy()

    def claim_scheduled(self):
        if not self.data.runtime.has('active_jobs'):
            self.data.runtime.set('active_jobs', {})
        self.hooks.observe_active_jobs()
        active = self.data.runtime.get('active_jobs', {})
        deferred = self.data.runtime.get('deferred_threads', {})
        now = self.modules.clock().monotonic()
        self.data.runtime.set('deferred_threads', {thread: until for thread, until in deferred.items() if until > now})
        if len(active) >= 2:
            return
        claim = self.io.http().post('claim', {'supports_attachments': True, 'concurrent_jobs': True,
            'active_jobs': [{'id': identity, 'lease': item['claim']['lease']} for identity, item in active.items()],
            'skip_thread_ids': list(self.data.runtime.get('deferred_threads'))[:20]})
        if not claim:
            return
        identity, thread = claim['job']['id'], claim['job']['thread_id']
        try:
            self.hooks.execute(claim)
        finally:
            if identity not in active:
                # 手工活跃聊天或附件未就绪只延后该聊天，允许下轮领取其他聊天。
                if self.data.state()['jobs'].get(identity, {}).get('phase') not in ('completed', 'failed'):
                    self.data.runtime.get('deferred_threads')[thread] = self.modules.clock().monotonic() + self.policy.DEFERRED_THREAD_SECONDS
                try:
                    self.io.rpc().call('thread/unsubscribe', {'threadId': thread})
                except RPCError:
                    pass

    def once(self):
        try:
            heartbeat = self.io.http().post('heartbeat', {'supports_attachments': True})
        except DeviceAuthError:
            ending = self.modules.clock().monotonic() + 8
            for item in self.data.runtime.get('active_jobs', {}).values():
                self.hooks.interrupt_current(item['claim'], item['turn'], deadline=ending)
            raise
        self.data.runtime.set('concurrent_jobs', isinstance(heartbeat, dict) and heartbeat.get('concurrent_jobs') is True)
        self.data.runtime.set('chunked_attachments', isinstance(heartbeat, dict) and heartbeat.get('chunked_attachments') is True)
        if not self.data.runtime.get('concurrent_jobs') and self.data.runtime.get('active_jobs', {}):
            # 服务端能力回退时继续观察已有原任务，暂不领取新任务。
            self.hooks.observe_active_jobs()
            return
        archive_catalog_supported = isinstance(heartbeat, dict) and heartbeat.get('archive_catalog') is True
        catalog_backfill = archive_catalog_supported and not self.data.runtime.get('archive_catalog_supported', False)
        if catalog_backfill:
            # 首次连上支持目录的服务或能力恢复时补齐归档状态，保留消息水位、历史锚点与任务。
            self.data.state()['catalog_archived'] = {}
            self.hooks.save()
        self.data.runtime.set('archive_catalog_supported', archive_catalog_supported)
        self.data.runtime.set('offline_history_supported', isinstance(heartbeat, dict) and heartbeat.get('offline_history') is True)
        self.data.runtime.set('offline_history_ready', not self.data.runtime.get('offline_history_supported'))
        if self.data.runtime.get('offline_history_supported'):
            try:
                self.hooks.pull_offline_history()
                self.data.runtime.set('offline_history_ready', True)
            except (DeviceAuthError, RPCDisconnected):
                raise
            except (BridgeError, OSError, ValueError, KeyError):
                # 下载失败不能开始缺上下文的新任务；已接受任务仍沿用原恢复流程。
                pass
        if self.data.runtime.get('concurrent_jobs'):
            self.hooks.claim_scheduled()
            if catalog_backfill or self.modules.clock().monotonic() - self.data.runtime.get('last_sync') >= 15:
                try:
                    self.hooks.sync(deadline=self.modules.clock().monotonic() + 8)
                    self.data.runtime.set('last_sync', self.modules.clock().monotonic())
                except (DeviceAuthError, RPCDisconnected):
                    raise
                except (BridgeError, OSError, ValueError):
                    pass
            return
        if catalog_backfill or self.modules.clock().monotonic() - self.data.runtime.get('last_sync') >= 15:
            self.hooks.sync()
            self.data.runtime.set('last_sync', self.modules.clock().monotonic())
        claim = self.io.http().post('claim', {'supports_attachments': True})
        if claim:
            if claim['job'].get('executor', 'desktop') != 'desktop':
                raise BridgeError('A server API request cannot be executed on this computer')
            try:
                self.hooks.execute(claim)
            finally:
                try:
                    self.io.rpc().call('thread/unsubscribe', {'threadId': claim['job']['thread_id']})
                except RPCError:
                    pass
