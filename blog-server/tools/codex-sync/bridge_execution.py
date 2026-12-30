"""bridge execution collaborators; preserve the existing protocol and ordering."""
from typing import Callable
import time
from bridge_protocol import BridgePolicy, BridgeError, HistoryChanged, RPCError, RPCDisconnected, DeviceAuthError, DeadlineExpired
from bridge_ports import DataPorts, IOPorts, ModulePorts, ReceiptReporterHooks, TaskExecutorHooks, TurnSettlementHooks


class ReceiptReporter:
    def __init__(self, *, data: DataPorts, io: IOPorts, modules: ModulePorts, hooks: ReceiptReporterHooks, policy: Callable[[], BridgePolicy]):
        self.data = data
        self.io = io
        self.modules = modules
        self.hooks = hooks
        self._policy = policy

    @property
    def policy(self) -> BridgePolicy:
        return self._policy()

    def report(self, claim, phase, turn_id='', message='', deadline=None, interrupt_on_revoke=True):
        deadline = deadline if deadline is not None else self.modules.clock().monotonic() + 20
        try:
            return self.io.http().post('report', {'id': claim['job']['id'], 'lease': claim['lease'], 'phase': phase, 'turn_id': turn_id, 'message': message}, deadline=deadline)
        except DeviceAuthError:
            known_turn = turn_id or self.data.state()['jobs'].get(claim['job']['id'], {}).get('turn')
            if known_turn and interrupt_on_revoke:
                ending = deadline + self.policy.RUN_ENDING_SECONDS
                self.hooks.interrupt_current(claim, known_turn, deadline=ending)
            raise


class TurnSettlement:
    def __init__(self, *, data: DataPorts, io: IOPorts, modules: ModulePorts, hooks: TurnSettlementHooks):
        self.data = data
        self.io = io
        self.modules = modules
        self.hooks = hooks

    def interrupt_current(self, claim, turn_id, deadline=None):
        record = self.data.state()['jobs'].get(claim['job']['id'], {})
        if record.get('thread') != claim['job']['thread_id'] or record.get('turn') != turn_id:
            return False
        try:
            if getattr(self.io.rpc(), 'shared', False):
                # 重连的新客户端尚未订阅；加入同一后台后才能停止自己记录的原 turn。
                resumed = self.io.rpc().call('thread/resume', {'threadId': record['thread'], 'excludeTurns': True}, deadline=deadline)['thread']
                if resumed.get('id') != record['thread']:
                    return False
                self.hooks.allowed_thread(resumed, self.data.roots())
            self.io.rpc().call('turn/interrupt', {'threadId': record['thread'], 'turnId': turn_id}, deadline=deadline)
            return True
        except (BridgeError, OSError, ValueError, KeyError):
            return False

    def finish_turn(self, claim, turn, deadline=None):
        deadline = deadline if deadline is not None else self.modules.clock().monotonic() + 20
        self.hooks.sync((claim['job']['thread_id'],), deadline=deadline)
        phase = 'completed' if turn['status'] == 'completed' else 'failed'
        message = '已同步电脑原会话。' if phase == 'completed' else '本地任务失败或中断，请查看原会话。'
        if getattr(self.io.rpc(), 'approval_blocked', False):
            message = '本轮有操作需要本机确认，远程未授权；请查看原会话。'
        self.hooks.report(claim, phase, turn['id'], message, deadline=deadline)
        record = self.data.state()['jobs'].get(claim['job']['id'])
        if record:
            record['phase'] = phase
            self.hooks.save()

    def missing_deadline(self, claim, turn_id):
        # 旧记录和丢失的进度没有可信启动时限；不读取、恢复或停止原任务。
        self.hooks.report(claim, 'uncertain', turn_id, '原任务时限记录缺失，请在电脑核对原会话；不会重复执行。', interrupt_on_revoke=False)


class TaskExecutor:
    def __init__(self, *, data: DataPorts, io: IOPorts, modules: ModulePorts, hooks: TaskExecutorHooks, policy: Callable[[], BridgePolicy]):
        self.data = data
        self.io = io
        self.modules = modules
        self.hooks = hooks
        self._policy = policy

    @property
    def policy(self) -> BridgePolicy:
        return self._policy()

    def execute(self, claim):
        job = claim['job']
        if job.get('executor', 'desktop') != 'desktop':
            # 服务端已经固定执行端；即使错误领取了 API 请求，也不能启动第二次回答。
            raise BridgeError('A server API request cannot be executed on this computer')
        identity = job['id']
        record = self.data.state()['jobs'].get(identity)
        known_turn = (record or {}).get('turn') or job.get('turn_id')
        deadline = self.hooks.recovery_deadline(record or {})
        recovering = job['status'] == 'running' or (record or {}).get('phase') in ('intent', 'started')
        if not recovering and self.data.runtime.get('offline_history_supported', False) and not self.data.runtime.get('offline_history_ready', False):
            self.hooks.report(claim, 'queued', message='手机离线问答记录暂未能核对，稍后接续；这条新消息未执行。')
            return
        if recovering and deadline is None:
            self.hooks.missing_deadline(claim, known_turn or '')
            return
        expires = self.modules.clock().monotonic() + deadline - self.modules.clock().time() if deadline is not None else None
        try:
            thread = self.hooks.hydrate(self.io.rpc(), job['thread_id'], deadline=expires)
        except DeadlineExpired:
            self.hooks.stop_expired(claim, (record or {}).get('turn') or job.get('turn_id', ''), expires)
            return
        except RPCDisconnected:
            raise
        except RPCError:
            phase = 'uncertain' if record or job['status'] == 'running' else 'failed'
            self.hooks.report(claim, phase, known_turn or '', '无法读取本地会话，请在电脑检查；不会重复执行。', deadline=expires + self.policy.RUN_ENDING_SECONDS if expires is not None else None)
            return
        self.hooks.allowed_thread(thread, self.data.roots())
        try:
            self.hooks.check_history(job['thread_id'], thread, establish=True)
        except HistoryChanged:
            if recovering or record or known_turn:
                self.hooks.changed_history(claim, known_turn or '', deadline=expires + self.policy.RUN_ENDING_SECONDS if expires is not None else None)
            else:
                self.hooks.report(claim, 'queued', message=self.policy.HISTORY_CHANGED_MESSAGE)
            return
        # Codex 将 clientUserMessageId 存在消息的 clientId，id 是独立的服务端编号。
        found = next((turn for turn in thread['turns'] if (known_turn and turn.get('id') == known_turn) or any(item.get('clientId') == identity and item.get('type') == 'userMessage' for item in turn.get('items', []))), None)
        if found or record or job['status'] == 'running':
            if found:
                if found['status'] in ('completed', 'failed', 'interrupted'):
                    completion_deadline = expires if expires is not None else self.modules.clock().monotonic() + 20
                    if record:
                        record.update({'thread': job['thread_id'], 'turn': found['id']})
                        self.hooks.save()
                    try:
                        self.hooks.finish_turn(claim, found, deadline=completion_deadline)
                    except HistoryChanged:
                        self.hooks.changed_history(claim, found['id'], deadline=completion_deadline + self.policy.RUN_ENDING_SECONDS)
                    except DeadlineExpired:
                        self.hooks.report(claim, 'uncertain', found['id'], '本地任务已结束，但结果同步超时，请在电脑核对原会话。', deadline=completion_deadline + self.policy.RUN_ENDING_SECONDS)
                    return
                if found['status'] == 'inProgress':
                    if deadline is None:
                        self.hooks.missing_deadline(claim, found['id'])
                        return
                    record.update({'thread': job['thread_id'], 'turn': found['id']})
                    self.hooks.save()
                    try:
                        self.hooks.watch_turn(claim, found['id'], deadline, monotonic_deadline=expires)
                    except RPCDisconnected:
                        raise
                    except RPCError:
                        self.hooks.report(claim, 'uncertain', found['id'], '无法读取本地任务状态，请在电脑核对；不会重复执行。', deadline=expires + self.policy.RUN_ENDING_SECONDS)
                    return
            self.hooks.report(claim, 'uncertain', known_turn or '', '连接曾中断，请在电脑核对原会话；不会重复执行。', deadline=expires + self.policy.RUN_ENDING_SECONDS if expires is not None else None)
            return
        if thread.get('status', {}).get('type') == 'active':
            self.hooks.report(claim, 'queued', message='电脑正在处理这段会话，稍后接续。')
            return
        # 只有同一 thread 的真实写入锁冲突才排队；协议拒绝不能伪装成电脑忙碌。
        try:
            resumed = self.io.rpc().call('thread/resume', {'threadId': job['thread_id'], 'excludeTurns': True})['thread']
        except RPCDisconnected:
            raise
        except RPCError as error:
            if error.writer_conflict(job['thread_id']):
                self.hooks.report(claim, 'queued', message='原会话暂时被电脑占用，稍后接续。')
            else:
                self.hooks.report(claim, 'failed', message='电脑接续请求被 Codex 拒绝，请在电脑检查；消息未执行。')
            return
        self.hooks.allowed_thread(resumed, self.data.roots())
        if resumed.get('status', {}).get('type') == 'active':
            self.hooks.report(claim, 'queued', message='电脑正在处理这段会话，稍后接续。')
            return
        if job.get('attachments') and (thread.get('id') != job['thread_id'] or resumed.get('id') != job['thread_id']):
            self.hooks.report(claim, 'failed', message='附件目标原会话无法核对，请在电脑检查；这条消息未执行。')
            return
        try:
            if self.data.runtime.get('offline_history_supported', False):
                # 领取任务时可能刚补回 API 答案，启动前再读取一次，避免缺少已答上下文。
                self.hooks.pull_offline_history()
                self.data.runtime.set('offline_history_ready', True)
            prompt, offline_ids = self.hooks.offline_context(job['thread_id'], resumed, job['content'],
                                                     {turn.get('id') for turn in thread['turns']})
        except (DeviceAuthError, RPCDisconnected):
            raise
        except (BridgeError, OSError, ValueError):
            self.hooks.report(claim, 'queued', message='手机离线问答记录暂未能核对，稍后接续；这条新消息未执行。')
            return
        inputs = None
        last_att_err = None
        chunk_downloader = (
            (lambda info, offset, limit, deadline: self.io.http().download_attachment(identity, info, claim['lease'], deadline, offset=offset, limit=limit))
            if self.data.runtime.get('chunked_attachments', False) else None
        )
        for attempt in range(self.policy.ATTACHMENT_RETRY_ATTEMPTS):
            try:
                inputs = self.modules.attachments().prepare_inputs(resumed['cwd'], identity, job.get('attachments'), prompt,
                                                    lambda info, deadline: self.io.http().download_attachment(identity, info, claim['lease'], deadline),
                                                    thread_id=job['thread_id'],
                                                    download_chunk=chunk_downloader)
                last_att_err = None
                break
            except DeviceAuthError:
                raise
            except (self.modules.attachments().AttachmentError, BridgeError, OSError, ValueError) as exc:
                last_att_err = exc
                self.hooks.bridge_log(self.data.log_path(), 'attachments_retry', job_id=identity, attempt=attempt + 1, err=type(exc).__name__)
                if attempt + 1 < self.policy.ATTACHMENT_RETRY_ATTEMPTS:
                    self.modules.clock().sleep(self.policy.ATTACHMENT_RETRY_DELAY_SECONDS)
        if last_att_err is not None:
            self.hooks.report(claim, 'queued', message='附件暂未能完整同步到电脑，稍后重试；这条消息未执行。')
            return
        self.hooks.bridge_log(self.data.log_path(), 'attachments_ready', job_id=identity, thread_id=job['thread_id'], count=len(job.get('attachments') or ()))
        self.hooks.report(claim, 'running')
        # Persist intent BEFORE turn/start. An ambiguous start is never blindly repeated.
        self.data.state()['jobs'][identity] = {'phase': 'intent', 'thread': job['thread_id'], 'deadline': self.modules.clock().time() + self.policy.RUN_TIMEOUT_SECONDS}
        if offline_ids:
            self.data.state()['jobs'][identity]['offline_ids'] = offline_ids
        self.hooks.save()
        self.io.rpc().approval_blocked = False
        try:
            result = self.io.rpc().call('turn/start', {'threadId': job['thread_id'], 'clientUserMessageId': identity, 'input': inputs, 'approvalPolicy': 'on-request', 'sandboxPolicy': {'type': 'workspaceWrite', 'writableRoots': [resumed['cwd']], 'networkAccess': False, 'excludeTmpdirEnvVar': True, 'excludeSlashTmp': True}})
        except RPCDisconnected:
            raise
        except RPCError:
            self.data.state()['jobs'][identity]['phase'] = 'failed'
            self.hooks.save()
            self.hooks.report(claim, 'failed', message='Codex 未接受这条消息，请在电脑检查。')
            return
        turn = result['turn']
        self.data.state()['jobs'][identity].update({'phase': 'started', 'turn': turn['id']})
        self.hooks.save()
        self.hooks.bridge_log(self.data.log_path(), 'turn_started', job_id=identity, thread_id=job['thread_id'], turn_id=turn['id'])
        try:
            self.hooks.watch_turn(claim, turn['id'], self.data.state()['jobs'][identity]['deadline'])
        except RPCDisconnected:
            raise
        except RPCError:
            ending = self.modules.clock().monotonic() + self.data.state()['jobs'][identity]['deadline'] - self.modules.clock().time() + self.policy.RUN_ENDING_SECONDS
            self.hooks.report(claim, 'uncertain', turn['id'], '无法读取本地任务状态，请在电脑核对；不会重复执行。', deadline=ending)
