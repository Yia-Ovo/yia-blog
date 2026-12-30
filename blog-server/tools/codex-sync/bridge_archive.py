"""bridge archive collaborators; preserve the existing protocol and ordering."""
from typing import Callable
import datetime as dt
import json
import os
from pathlib import Path
import stat
import tempfile
from bridge_protocol import BridgePolicy, BridgeError, HistoryChanged, RPCError, RPCDisconnected, DeviceAuthError, DeadlineExpired
from bridge_ports import DataPorts, IOPorts, ModulePorts, OfflineArchiveStoreHooks


class OfflineArchiveStore:
    def __init__(self, *, modules: ModulePorts, hooks: OfflineArchiveStoreHooks, policy: Callable[[], BridgePolicy]):
        self.modules = modules
        self.hooks = hooks
        self._policy = policy

    @property
    def policy(self) -> BridgePolicy:
        return self._policy()

    def offline_timestamp(self, value):
        if not isinstance(value, str) or len(value) > 64:
            raise BridgeError('Invalid offline history timestamp')
        try:
            parsed = dt.datetime.fromisoformat(value.replace('Z', '+00:00'))
            if parsed.tzinfo is None or parsed.utcoffset() is None:
                raise ValueError()
            return parsed.astimezone(dt.timezone.utc).isoformat().replace('+00:00', 'Z')
        except (ValueError, OverflowError):
            raise BridgeError('Invalid offline history timestamp') from None

    def offline_job(self, value):
        """离线档案只收录已完成的 API 问答，不把它们转换成电脑任务。"""
        if not isinstance(value, dict) or value.get('executor') != 'api' or value.get('status') != 'completed':
            raise BridgeError('Invalid offline history entry')
        identity, thread = value.get('id'), value.get('thread_id')
        if not isinstance(identity, str) or not self.policy.OFFLINE_JOB_ID.fullmatch(identity) or not isinstance(thread, str) or not self.policy.OFFLINE_THREAD_ID.fullmatch(thread):
            raise BridgeError('Invalid offline history identity')
        content, answer = value.get('content'), value.get('answer')
        if not isinstance(content, str) or not content.strip() or len(content) > 4000 or not isinstance(answer, str) or not answer.strip() or len(answer) > 12000:
            raise BridgeError('Invalid offline history text')
        try:
            content.encode('utf-8'); answer.encode('utf-8')
        except UnicodeError:
            raise BridgeError('Invalid offline history text') from None
        created = self.hooks.offline_timestamp(value.get('created_at'))
        updated = self.hooks.offline_timestamp(value.get('updated_at'))
        if dt.datetime.fromisoformat(updated.replace('Z', '+00:00')) < dt.datetime.fromisoformat(created.replace('Z', '+00:00')):
            raise BridgeError('Invalid offline history timestamp')
        return {'id': identity, 'thread_id': thread, 'executor': 'api', 'status': 'completed', 'content': content,
                'answer': answer, 'created_at': created, 'updated_at': updated}

    def offline_link(self, info):
        return stat.S_ISLNK(info.st_mode) or bool(getattr(info, 'st_file_attributes', 0) & getattr(stat, 'FILE_ATTRIBUTE_REPARSE_POINT', 0x400))

    def offline_directory(self, root, create=False):
        """固定目录逐级核对，拒绝 .private 下的符号链接及 Windows junction。"""
        root = Path(root)
        info = root.lstat()
        if self.hooks.offline_link(info) or not stat.S_ISDIR(info.st_mode):
            raise BridgeError('Invalid offline archive root')
        root = root.resolve(strict=True)
        directory = root
        for name in self.policy.OFFLINE_ARCHIVE_PARTS:
            directory = directory / name
            try:
                info = directory.lstat()
            except FileNotFoundError:
                if not create:
                    return None
                directory.mkdir(mode=0o700)
                info = directory.lstat()
            if self.hooks.offline_link(info) or not stat.S_ISDIR(info.st_mode) or not directory.resolve(strict=True).is_relative_to(root):
                raise BridgeError('Invalid offline archive directory')
        return directory

    def render_offline_archive(self, value):
        # 校验元信息与可读正文共用一个原子文件，避免双文件部分写入丢失旧问答。
        metadata = json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(',', ':')).replace('<', '\\u003c').replace('>', '\\u003e')
        text = [self.policy.OFFLINE_ARCHIVE_MARKER + metadata + '\n-->\n\n# 手机离线问答记录\n\n',
                '以下问答已由服务器 API 完成，仅供回看和接续参考，不是待执行任务。电脑原聊天未被重写。\n\n',
                '原聊天编号：' + value['thread_id'] + '\n\n']
        for job in value['jobs']:
            text.extend(('## ' + job['created_at'] + ' · ' + job['id'] + '\n\n',
                         '### 你\n\n' + job['content'] + '\n\n', '### API 答复\n\n' + job['answer'] + '\n\n'))
        data = ''.join(text).encode('utf-8')
        if len(data) > self.policy.OFFLINE_ARCHIVE_MAX_BYTES:
            raise BridgeError('Offline archive exceeds the storage budget')
        return data

    def read_offline_bytes(self, path):
        try:
            info = path.lstat()
        except FileNotFoundError:
            return None
        if self.hooks.offline_link(info) or not stat.S_ISREG(info.st_mode) or info.st_size > self.policy.OFFLINE_ARCHIVE_MAX_BYTES:
            raise BridgeError('Invalid offline archive file')
        descriptor = os.open(path, os.O_RDONLY | getattr(os, 'O_NOFOLLOW', 0))
        with os.fdopen(descriptor, 'rb') as file:
            opened = os.fstat(file.fileno())
            if not stat.S_ISREG(opened.st_mode) or (opened.st_dev, opened.st_ino) != (info.st_dev, info.st_ino):
                raise BridgeError('Offline archive changed during reading')
            raw = file.read(self.policy.OFFLINE_ARCHIVE_MAX_BYTES + 1)
        if len(raw) > self.policy.OFFLINE_ARCHIVE_MAX_BYTES:
            raise BridgeError('Offline archive exceeds the storage budget')
        return raw

    def read_offline_archive(self, path, identity, workspace):
        raw = self.hooks.read_offline_bytes(path)
        if raw is None:
            return {'version': 1, 'thread_id': identity, 'workspace': workspace, 'jobs': []}, None
        try:
            text = raw.decode('utf-8')
            if not text.startswith(self.policy.OFFLINE_ARCHIVE_MARKER):
                raise ValueError()
            metadata, separator, _ = text[len(self.policy.OFFLINE_ARCHIVE_MARKER):].partition('\n-->\n\n')
            if not separator:
                raise ValueError()
            value = json.loads(metadata)
            if not isinstance(value, dict) or set(value) != {'version', 'thread_id', 'workspace', 'jobs'} or type(value.get('version')) is not int or value['version'] != 1 or value.get('thread_id') != identity or value.get('workspace') != workspace:
                raise ValueError()
            jobs = value['jobs']
            if not isinstance(jobs, list) or len(jobs) > self.policy.OFFLINE_ARCHIVE_MAX_JOBS:
                raise ValueError()
            seen = set()
            for job in jobs:
                normalized = self.hooks.offline_job(job)
                if normalized != job or job['thread_id'] != identity or job['id'] in seen:
                    raise ValueError()
                seen.add(job['id'])
            # 不明格式或手工改过的档案属于用户资产，不能用同步内容覆盖。
            if raw != self.hooks.render_offline_archive(value):
                raise ValueError()
        except (ValueError, UnicodeError, KeyError, TypeError, RecursionError):
            raise BridgeError('Offline archive cannot be verified; existing text was preserved') from None
        return value, raw

    def merge_offline_archive(self, root, identity, workspace, incoming):
        if not self.policy.OFFLINE_THREAD_ID.fullmatch(identity) or workspace not in self.modules.exporter().ALLOWED_NAMES:
            raise BridgeError('Invalid offline archive owner')
        directory = self.hooks.offline_directory(root, create=True)
        path = directory / (identity + '.md')
        value, before = self.hooks.read_offline_archive(path, identity, workspace)
        jobs = {job['id']: job for job in value['jobs']}
        for source in incoming:
            job = self.hooks.offline_job(source)
            if job['thread_id'] != identity or (job['id'] in jobs and jobs[job['id']] != job):
                raise BridgeError('Completed offline history changed; existing text was preserved')
            jobs[job['id']] = job
        if len(jobs) > self.policy.OFFLINE_ARCHIVE_MAX_JOBS:
            raise BridgeError('Offline archive exceeds the entry budget')
        value['jobs'] = sorted(jobs.values(), key=lambda job: (dt.datetime.fromisoformat(job['created_at'].replace('Z', '+00:00')), job['id']))
        data = self.hooks.render_offline_archive(value)
        if data == before:
            return path
        descriptor, temporary = tempfile.mkstemp(prefix='.offline-', suffix='.tmp', dir=directory)
        try:
            with os.fdopen(descriptor, 'wb') as file:
                os.chmod(temporary, 0o600)
                file.write(data); file.flush(); os.fsync(file.fileno())
            if self.hooks.offline_directory(root) != directory or self.hooks.read_offline_bytes(path) != before:
                raise BridgeError('Offline archive changed during saving; existing text was preserved')
            os.replace(temporary, path)
        finally:
            try:
                os.unlink(temporary)
            except FileNotFoundError:
                pass
        return path
