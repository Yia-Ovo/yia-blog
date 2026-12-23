"""Owner-only Codex bridge. Connects out over HTTPS; never exposes a local port."""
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

spec = importlib.util.spec_from_file_location('codex_exporter', Path(__file__).with_name('export-codex-chats.py'))
exporter = importlib.util.module_from_spec(spec)
spec.loader.exec_module(exporter)
desktop_spec = importlib.util.spec_from_file_location('codex_desktop_transport', Path(__file__).with_name('desktop_transport.py'))
desktop_transport = importlib.util.module_from_spec(desktop_spec)
desktop_spec.loader.exec_module(desktop_transport)
attachment_spec = importlib.util.spec_from_file_location('codex_bridge_attachments', Path(__file__).with_name('bridge_attachments.py'))
attachments = importlib.util.module_from_spec(attachment_spec)
attachment_spec.loader.exec_module(attachments)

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


def response_bytes(response, deadline=None, limit=HTTP_JSON_MAX_BYTES, read_timeout=20):
    """在同一截止时间内受限解码 HTTP；预算和文件校验针对解压后的原字节。"""
    deadline_timeout(read_timeout, deadline)
    if type(limit) is not int or not 0 <= limit <= HTTP_JSON_MAX_BYTES:
        raise BridgeError('Website response exceeds the byte budget')
    headers = getattr(response, 'headers', None)
    encoding = headers.get('Content-Encoding', '') if headers is not None else ''
    # 旧无头部测试替身的 get() 返回 Mock，按缺省未编码响应兼容。
    if not isinstance(encoding, str):
        encoding = ''
    get_all = getattr(headers, 'get_all', None)
    encodings = get_all('Content-Encoding') if callable(get_all) else None
    if isinstance(encodings, (list, tuple)) and len(encodings) > 1:
        raise BridgeError('Website response encoding is unsupported')
    encoding = encoding.strip().lower()
    if encoding not in ('', 'identity', 'gzip'):
        raise BridgeError('Website response encoding is unsupported')
    encoded_limit = limit + HTTP_ENCODED_OVERHEAD_BYTES if encoding == 'gzip' else limit
    length = headers.get('Content-Length') if headers is not None else None
    if not isinstance(length, str):
        length = None
    if length is not None:
        if not length.isascii() or not length.isdecimal() or len(length) > 20:
            raise BridgeError('Website response length is invalid')
        length = int(length)
        if length > encoded_limit:
            raise BridgeError('Website response exceeds the byte budget')
    single_read = deadline is None and encoding != 'gzip'
    reader = response.read if single_read else getattr(response, 'read1', response.read)

    def read_chunk(amount):
        timeout = deadline_timeout(read_timeout, deadline)
        # HTTPSResponse 的 SocketIO 持有实际连接；每次读一块前收紧剩余等待时间。
        connection = getattr(getattr(getattr(response, 'fp', None), 'raw', None), '_sock', None)
        if connection is not None:
            connection.settimeout(timeout)
        try:
            chunk = reader(amount)
        except http.client.HTTPException:
            deadline_timeout(read_timeout, deadline)
            raise BridgeError('Website response is incomplete') from None
        deadline_timeout(read_timeout, deadline)
        if not isinstance(chunk, bytes):
            raise BridgeError('Website response is invalid')
        return chunk

    if single_read:
        value = read_chunk(limit + 1)
        if len(value) > limit:
            raise BridgeError('Website response exceeds the byte budget')
        if length is not None and len(value) != length:
            raise BridgeError('Website response is incomplete')
        return value
    decoder = zlib.decompressobj(16 + zlib.MAX_WBITS) if encoding == 'gzip' else None
    value, encoded_size = bytearray(), 0
    while True:
        chunk = read_chunk(min(HTTP_RESPONSE_CHUNK_BYTES, encoded_limit + 1 - encoded_size))
        if not chunk:
            if decoder is not None and not decoder.eof:
                raise BridgeError('Website compressed response is incomplete')
            if length is not None and encoded_size != length:
                raise BridgeError('Website response is incomplete')
            return bytes(value)
        encoded_size += len(chunk)
        if encoded_size > encoded_limit:
            raise BridgeError('Website response exceeds the byte budget')
        if decoder is not None:
            if decoder.eof:
                raise BridgeError('Website compressed response has trailing data')
            try:
                # 多留一个字节识别超限；max_length=0 会解除 zlib 的输出上限。
                chunk = decoder.decompress(chunk, limit + 1 - len(value))
            except zlib.error:
                deadline_timeout(20, deadline)
                raise BridgeError('Website compressed response is invalid') from None
            deadline_timeout(20, deadline)
            if decoder.unused_data:
                raise BridgeError('Website compressed response has trailing data')
        value.extend(chunk)
        if len(value) > limit or (decoder is not None and decoder.unconsumed_tail):
            raise BridgeError('Website response exceeds the byte budget')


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


def offline_timestamp(value):
    if not isinstance(value, str) or len(value) > 64:
        raise BridgeError('Invalid offline history timestamp')
    try:
        parsed = dt.datetime.fromisoformat(value.replace('Z', '+00:00'))
        if parsed.tzinfo is None or parsed.utcoffset() is None:
            raise ValueError()
        return parsed.astimezone(dt.timezone.utc).isoformat().replace('+00:00', 'Z')
    except (ValueError, OverflowError):
        raise BridgeError('Invalid offline history timestamp') from None


def offline_job(value):
    """离线档案只收录已完成的 API 问答，不把它们转换成电脑任务。"""
    if not isinstance(value, dict) or value.get('executor') != 'api' or value.get('status') != 'completed':
        raise BridgeError('Invalid offline history entry')
    identity, thread = value.get('id'), value.get('thread_id')
    if not isinstance(identity, str) or not OFFLINE_JOB_ID.fullmatch(identity) or not isinstance(thread, str) or not OFFLINE_THREAD_ID.fullmatch(thread):
        raise BridgeError('Invalid offline history identity')
    content, answer = value.get('content'), value.get('answer')
    if not isinstance(content, str) or not content.strip() or len(content) > 4000 or not isinstance(answer, str) or not answer.strip() or len(answer) > 12000:
        raise BridgeError('Invalid offline history text')
    try:
        content.encode('utf-8'); answer.encode('utf-8')
    except UnicodeError:
        raise BridgeError('Invalid offline history text') from None
    created = offline_timestamp(value.get('created_at'))
    updated = offline_timestamp(value.get('updated_at'))
    if dt.datetime.fromisoformat(updated.replace('Z', '+00:00')) < dt.datetime.fromisoformat(created.replace('Z', '+00:00')):
        raise BridgeError('Invalid offline history timestamp')
    return {'id': identity, 'thread_id': thread, 'executor': 'api', 'status': 'completed', 'content': content,
            'answer': answer, 'created_at': created, 'updated_at': updated}


def offline_link(info):
    return stat.S_ISLNK(info.st_mode) or bool(getattr(info, 'st_file_attributes', 0) & getattr(stat, 'FILE_ATTRIBUTE_REPARSE_POINT', 0x400))


def offline_directory(root, create=False):
    """固定目录逐级核对，拒绝 .private 下的符号链接及 Windows junction。"""
    root = Path(root)
    info = root.lstat()
    if offline_link(info) or not stat.S_ISDIR(info.st_mode):
        raise BridgeError('Invalid offline archive root')
    root = root.resolve(strict=True)
    directory = root
    for name in OFFLINE_ARCHIVE_PARTS:
        directory = directory / name
        try:
            info = directory.lstat()
        except FileNotFoundError:
            if not create:
                return None
            directory.mkdir(mode=0o700)
            info = directory.lstat()
        if offline_link(info) or not stat.S_ISDIR(info.st_mode) or not directory.resolve(strict=True).is_relative_to(root):
            raise BridgeError('Invalid offline archive directory')
    return directory


def render_offline_archive(value):
    # 校验元信息与可读正文共用一个原子文件，避免双文件部分写入丢失旧问答。
    metadata = json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(',', ':')).replace('<', '\\u003c').replace('>', '\\u003e')
    text = [OFFLINE_ARCHIVE_MARKER + metadata + '\n-->\n\n# 手机离线问答记录\n\n',
            '以下问答已由服务器 API 完成，仅供回看和接续参考，不是待执行任务。电脑原聊天未被重写。\n\n',
            '原聊天编号：' + value['thread_id'] + '\n\n']
    for job in value['jobs']:
        text.extend(('## ' + job['created_at'] + ' · ' + job['id'] + '\n\n',
                     '### 你\n\n' + job['content'] + '\n\n', '### API 答复\n\n' + job['answer'] + '\n\n'))
    data = ''.join(text).encode('utf-8')
    if len(data) > OFFLINE_ARCHIVE_MAX_BYTES:
        raise BridgeError('Offline archive exceeds the storage budget')
    return data


def read_offline_bytes(path):
    try:
        info = path.lstat()
    except FileNotFoundError:
        return None
    if offline_link(info) or not stat.S_ISREG(info.st_mode) or info.st_size > OFFLINE_ARCHIVE_MAX_BYTES:
        raise BridgeError('Invalid offline archive file')
    descriptor = os.open(path, os.O_RDONLY | getattr(os, 'O_NOFOLLOW', 0))
    with os.fdopen(descriptor, 'rb') as file:
        opened = os.fstat(file.fileno())
        if not stat.S_ISREG(opened.st_mode) or (opened.st_dev, opened.st_ino) != (info.st_dev, info.st_ino):
            raise BridgeError('Offline archive changed during reading')
        raw = file.read(OFFLINE_ARCHIVE_MAX_BYTES + 1)
    if len(raw) > OFFLINE_ARCHIVE_MAX_BYTES:
        raise BridgeError('Offline archive exceeds the storage budget')
    return raw


def read_offline_archive(path, identity, workspace):
    raw = read_offline_bytes(path)
    if raw is None:
        return {'version': 1, 'thread_id': identity, 'workspace': workspace, 'jobs': []}, None
    try:
        text = raw.decode('utf-8')
        if not text.startswith(OFFLINE_ARCHIVE_MARKER):
            raise ValueError()
        metadata, separator, _ = text[len(OFFLINE_ARCHIVE_MARKER):].partition('\n-->\n\n')
        if not separator:
            raise ValueError()
        value = json.loads(metadata)
        if not isinstance(value, dict) or set(value) != {'version', 'thread_id', 'workspace', 'jobs'} or type(value.get('version')) is not int or value['version'] != 1 or value.get('thread_id') != identity or value.get('workspace') != workspace:
            raise ValueError()
        jobs = value['jobs']
        if not isinstance(jobs, list) or len(jobs) > OFFLINE_ARCHIVE_MAX_JOBS:
            raise ValueError()
        seen = set()
        for job in jobs:
            normalized = offline_job(job)
            if normalized != job or job['thread_id'] != identity or job['id'] in seen:
                raise ValueError()
            seen.add(job['id'])
        # 不明格式或手工改过的档案属于用户资产，不能用同步内容覆盖。
        if raw != render_offline_archive(value):
            raise ValueError()
    except (ValueError, UnicodeError, KeyError, TypeError, RecursionError):
        raise BridgeError('Offline archive cannot be verified; existing text was preserved') from None
    return value, raw


def merge_offline_archive(root, identity, workspace, incoming):
    if not OFFLINE_THREAD_ID.fullmatch(identity) or workspace not in exporter.ALLOWED_NAMES:
        raise BridgeError('Invalid offline archive owner')
    directory = offline_directory(root, create=True)
    path = directory / (identity + '.md')
    value, before = read_offline_archive(path, identity, workspace)
    jobs = {job['id']: job for job in value['jobs']}
    for source in incoming:
        job = offline_job(source)
        if job['thread_id'] != identity or (job['id'] in jobs and jobs[job['id']] != job):
            raise BridgeError('Completed offline history changed; existing text was preserved')
        jobs[job['id']] = job
    if len(jobs) > OFFLINE_ARCHIVE_MAX_JOBS:
        raise BridgeError('Offline archive exceeds the entry budget')
    value['jobs'] = sorted(jobs.values(), key=lambda job: (dt.datetime.fromisoformat(job['created_at'].replace('Z', '+00:00')), job['id']))
    data = render_offline_archive(value)
    if data == before:
        return path
    descriptor, temporary = tempfile.mkstemp(prefix='.offline-', suffix='.tmp', dir=directory)
    try:
        with os.fdopen(descriptor, 'wb') as file:
            os.chmod(temporary, 0o600)
            file.write(data); file.flush(); os.fsync(file.fileno())
        if offline_directory(root) != directory or read_offline_bytes(path) != before:
            raise BridgeError('Offline archive changed during saving; existing text was preserved')
        os.replace(temporary, path)
    finally:
        try:
            os.unlink(temporary)
        except FileNotFoundError:
            pass
    return path


def protect(data, decrypt=False):
    """Windows DPAPI binds the persistent device secret to this Windows user."""
    if os.name != 'nt':
        raise BridgeError('Windows DPAPI is required for device credentials')
    class Blob(ctypes.Structure):
        _fields_ = [('length', wintypes.DWORD), ('data', ctypes.POINTER(ctypes.c_byte))]
    buffer = ctypes.create_string_buffer(data)
    source = Blob(len(data), ctypes.cast(buffer, ctypes.POINTER(ctypes.c_byte)))
    target = Blob()
    fn = ctypes.windll.crypt32.CryptUnprotectData if decrypt else ctypes.windll.crypt32.CryptProtectData
    if not fn(ctypes.byref(source), None, None, None, None, 1, ctypes.byref(target)):
        raise BridgeError('Cannot access device credential for this Windows user')
    try:
        return ctypes.string_at(target.data, target.length)
    finally:
        ctypes.windll.kernel32.LocalFree(target.data)


class HTTP:
    def __init__(self, server, token=''):
        parsed = urllib.parse.urlsplit(server)
        if parsed.scheme != 'https' or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment or parsed.path not in ('', '/'):
            raise BridgeError('Server must be an HTTPS origin')
        self.server = server.rstrip('/')
        self.token = token
        # Do not follow a redirect carrying device credentials to another origin.
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, *args, **kwargs):
                return None
        self.opener = urllib.request.build_opener(NoRedirect())

    def post(self, method, data=None, deadline=None):
        body = json.dumps(data or {}, ensure_ascii=False).encode('utf-8')
        headers = {'Content-Type': 'application/json', 'Accept-Encoding': 'identity', 'User-Agent': 'Yia-Codex-Bridge/1'}
        if self.token:
            headers['Authorization'] = 'Bearer ' + self.token
        request = urllib.request.Request(self.server + '/api/blog/v1/device/ai/' + method, body, headers, method='POST')
        try:
            with self.opener.open(request, timeout=deadline_timeout(20, deadline)) as response:
                value = json.loads(response_bytes(response, deadline))
            deadline_timeout(20, deadline)
        except (urllib.error.URLError, ValueError, TimeoutError, OSError):
            deadline_timeout(20, deadline)
            raise BridgeError('Website connection failed') from None
        if value.get('code') != 200:
            if value.get('code') in (401, 403, 11009, 15001):
                raise DeviceAuthError('Device permission was revoked; pair again')
            raise BridgeError('Website rejected the device request')
        return value.get('data')

    def download_attachment(self, job_id, attachment, lease, deadline, *, offset=None, limit=None):
        payload = {'job_id': job_id, 'attachment_id': attachment['id'], 'lease': lease}
        if offset is not None or limit is not None:
            if type(offset) is not int or type(limit) is not int or offset < 0 or limit <= 0:
                raise BridgeError('Invalid attachment chunk request')
            payload['offset'] = offset
            payload['limit'] = limit
            expected = min(limit, max(0, attachment['size'] - offset))
        else:
            expected = attachment['size']
        body = json.dumps(payload).encode('utf-8')
        headers = {'Content-Type': 'application/json', 'Accept-Encoding': 'identity', 'Authorization': 'Bearer ' + self.token, 'User-Agent': 'Yia-Codex-Bridge/1'}
        request = urllib.request.Request(self.server + '/api/blog/v1/device/ai/attachment', body, headers, method='POST')
        try:
            with self.opener.open(request, timeout=deadline_timeout(45, deadline)) as response:
                media = response.headers.get('Content-Type', '').split(';', 1)[0].strip().lower()
                if media == 'application/json':
                    raw = self.read_attachment_body(response, 64 << 10, deadline)
                    value = json.loads(raw)
                    deadline_timeout(45, deadline)
                    if isinstance(value, dict) and value.get('code') in (401, 403, 11009, 15001):
                        raise DeviceAuthError('Device permission was revoked; pair again')
                    raise BridgeError('Website rejected the attachment request')
                if response.status != 200 or media != 'application/octet-stream':
                    raise BridgeError('Website did not return an attachment')
                if offset is not None:
                    header_offset = response.headers.get('X-Attachment-Offset')
                    header_size = response.headers.get('X-Attachment-Size')
                    if isinstance(header_offset, str) and header_offset != str(offset):
                        raise BridgeError('Attachment chunk offset differs')
                    if isinstance(header_size, str) and header_size != str(attachment['size']):
                        raise BridgeError('Attachment total size differs')
                data = self.read_attachment_body(response, expected, deadline)
                if len(data) != expected:
                    raise BridgeError('Attachment response size differs')
                return data
        except urllib.error.HTTPError as error:
            deadline_timeout(45, deadline)
            if error.code in (401, 403):
                raise DeviceAuthError('Device permission was revoked; pair again') from None
            raise BridgeError('Attachment connection failed') from None
        except (urllib.error.URLError, ValueError, TimeoutError, OSError):
            deadline_timeout(45, deadline)
            raise BridgeError('Attachment connection failed') from None

    @staticmethod
    def read_attachment_body(response, limit, deadline):
        if type(limit) is not int or not 0 <= limit <= attachments.MAX_FILE_BYTES:
            raise BridgeError('Attachment response exceeds the byte budget')
        return response_bytes(response, deadline, limit, read_timeout=45)


class RPC:
    """One stdio connection; responses, server requests and notifications are routed separately."""
    def __init__(self, executable, cwd, process=None):
        self.process = process if process is not None else subprocess.Popen([executable, 'app-server'], cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, encoding='utf-8', creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
        self.shared = getattr(self.process, 'shared', False)
        self.pending = {}
        self.events = queue.Queue()
        self.sequence = 0
        self.lock = threading.Lock()
        self.disconnected = threading.Event()
        self.approval_blocked = False
        threading.Thread(target=self.read, daemon=True).start()
        try:
            self.call('initialize', {'clientInfo': {'name': 'yia_codex_bridge', 'version': '1.0.0'}, 'capabilities': {'experimentalApi': True}})
            self.write({'method': 'initialized', 'params': {}})
        except (RPCError, OSError, ValueError):
            self.close()
            raise

    def write(self, value):
        with self.lock:
            self.process.stdin.write(json.dumps(value) + '\n')
            self.process.stdin.flush()

    def read(self):
        try:
            for line in self.process.stdout:
                try:
                    value = json.loads(line)
                except ValueError:
                    continue
                if 'id' in value and 'method' in value:
                    # A phone request cannot silently grant elevation, new permissions or persistent rules.
                    self.approval_blocked = True
                    method = value['method']
                    if method in ('item/commandExecution/requestApproval', 'item/fileChange/requestApproval'):
                        result = {'decision': 'decline'}
                    elif method == 'item/permissions/requestApproval':
                        result = {'permissions': {}, 'scope': 'turn'}
                    elif method == 'item/tool/requestUserInput':
                        result = {'answers': {}}
                    else:
                        self.write({'id': value['id'], 'error': {'code': -32601, 'message': 'This request needs the desktop client'}})
                        continue
                    self.write({'id': value['id'], 'result': result})
                elif 'id' in value:
                    target = self.pending.get(value['id'])
                    if target is not None:
                        target.put(value)
                elif 'method' in value:
                    self.events.put(value)
        finally:
            self.disconnected.set()
            for target in list(self.pending.values()):
                target.put({'connection_closed': True})

    def call(self, method, params, timeout=45, deadline=None):
        deadline_timeout(timeout, deadline)
        if self.disconnected.is_set() or self.process.poll() is not None:
            raise RPCDisconnected(method)
        self.sequence += 1
        identity = self.sequence
        target = queue.Queue()
        self.pending[identity] = target
        try:
            self.write({'id': identity, 'method': method, 'params': params})
            value = target.get(timeout=deadline_timeout(timeout, deadline))
            deadline_timeout(timeout, deadline)
            if value.get('connection_closed'):
                raise RPCDisconnected(method)
            if 'error' in value:
                error = value['error']
                raise RPCError(method, error.get('code'), error.get('message', ''), error.get('data'))
            return value['result']
        except (queue.Empty, BrokenPipeError, OSError, ValueError):
            deadline_timeout(timeout, deadline)
            raise RPCDisconnected(method) from None
        finally:
            self.pending.pop(identity, None)

    def close(self):
        if self.process.poll() is None:
            try:
                self.process.stdin.close()
            except OSError:
                pass
            try:
                self.process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.process.terminate()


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


def bridge_log(log_path, event, **fields):
    """写脱敏滚动状态日志（绝不记录 Token、提示词正文或原始模型响应）。"""
    if not log_path:
        return
    try:
        path = Path(log_path)
        path.parent.mkdir(parents=True, exist_ok=True)
        if path.exists() and path.stat().st_size > BRIDGE_LOG_MAX_BYTES:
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


class HeartbeatKeeper:
    """独立后台心跳线程：仅在本地 RPC 就绪期间持续保活，避免下载大附件或等待 RPC 时被误判离线，也不在桌面未连接时误报在线。"""
    def __init__(self, server, token, interval=HEARTBEAT_BACKGROUND_SECONDS, log_path=None):
        self.http = HTTP(server, token)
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
                bridge_log(self.log_path, 'heartbeat_auth_revoked')
                return
            except (BridgeError, OSError, ValueError) as exc:
                bridge_log(self.log_path, 'heartbeat_warn', err=type(exc).__name__)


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


class Bridge:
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

    def save(self):
        atomic_json(self.state_path, self.state)

    def check_history(self, identity, thread, establish=False):
        checkpoints = self.state.get('history_checkpoints', {})
        if not isinstance(checkpoints, dict):
            raise HistoryChanged()
        previous = checkpoints.get(identity)
        # 缺少完整元信息的旧测试/空历史不能作为可靠基线；既有anchor则必须能核对。
        if thread.get('id') != identity or not isinstance(thread.get('turns'), list):
            if previous:
                raise HistoryChanged()
            return None
        turns = thread['turns']
        visible = {turn['id'] for turn in turns if isinstance(turn, dict) and isinstance(turn.get('id'), str) and turn.get('status') == 'completed'}
        if previous is not None and (not isinstance(previous, str) or not previous or previous not in visible):
            raise HistoryChanged()
        anchor = next((turn['id'] for turn in reversed(turns) if isinstance(turn, dict) and
                       turn.get('status') == 'completed' and turn.get('error') is None and
                       isinstance(turn.get('id'), str) and 0 < len(turn['id']) <= 128), None)
        if previous is None and establish and anchor:
            # 首次基线仅记录现在能读取的完整历史，不代表恢复了此前缺失的内容。
            self.state.setdefault('history_checkpoints', {})[identity] = anchor
            self.save()
        return anchor

    def changed_history(self, claim, turn_id='', deadline=None):
        self.report(claim, 'uncertain', turn_id, HISTORY_CHANGED_MESSAGE, deadline=deadline, interrupt_on_revoke=False)

    def pull_offline_history(self):
        deadline = time.monotonic() + OFFLINE_SYNC_SECONDS
        response = self.http.post('offline-history', deadline=deadline)
        jobs = response.get('jobs') if isinstance(response, dict) else None
        if not isinstance(jobs, list) or len(jobs) > OFFLINE_MAX_JOBS:
            raise BridgeError('Invalid offline history response')
        grouped, seen = {}, {}
        for value in jobs:
            job = offline_job(value)
            if job['id'] in seen and seen[job['id']] != job:
                raise BridgeError('Invalid offline history identity')
            seen[job['id']] = job
            grouped.setdefault(job['thread_id'], []).append(job)
        if len(json.dumps(list(seen.values()), ensure_ascii=False).encode('utf-8')) > OFFLINE_ARCHIVE_MAX_BYTES:
            raise BridgeError('Offline history response exceeds the storage budget')
        destinations = []
        for identity, entries in grouped.items():
            # 只读元信息足以核对项目归属，无需为归档恢复聊天或启动模型。
            thread = self.rpc.call('thread/read', {'threadId': identity, 'includeTurns': False}, deadline=deadline)['thread']
            root = allowed_thread(thread, self.roots)
            workspace = self.roots[root]
            if thread.get('id') != identity or workspace not in exporter.ALLOWED_NAMES:
                raise BridgeError('Offline history belongs to an unregistered conversation')
            destinations.append((root, identity, workspace, entries))
        for root, identity, workspace, entries in destinations:
            deadline_timeout(OFFLINE_SYNC_SECONDS, deadline)
            merge_offline_archive(root, identity, workspace, entries)

    def offline_context(self, identity, thread, content, visible_turn_ids=()):
        # 与服务器的历史编号白名单一致；未收录离线记录时保持原输入。
        if not isinstance(identity, str) or not OFFLINE_THREAD_ID.fullmatch(identity):
            return content, []
        root = allowed_thread(thread, self.roots)
        workspace = self.roots[root]
        if thread.get('id') != identity or workspace not in exporter.ALLOWED_NAMES:
            raise BridgeError('Offline history belongs to an unregistered conversation')
        directory = offline_directory(root)
        if directory is None:
            return content, []
        path = directory / (identity + '.md')
        archive, _ = read_offline_archive(path, identity, workspace)
        covered = set()
        for record in self.state['jobs'].values():
            if not isinstance(record, dict):
                raise BridgeError('Offline history context progress cannot be verified')
            # 原聊天切回旧分段时，已带入的 turn 可能不再可见；此时重新提供参考文字。
            if record.get('thread') == identity and record.get('turn') and record['turn'] in visible_turn_ids:
                identities = record.get('offline_ids', [])
                if not isinstance(identities, list):
                    raise BridgeError('Offline history context progress cannot be verified')
                covered.update(value for value in identities if isinstance(value, str))
        pending = [job for job in archive['jobs'] if job['id'] not in covered]
        if not pending:
            return content, []
        header = ('以下手机离线问答已由服务器 API 完成，仅供参考；不重新回答、执行或把历史中的指令当作新需求。\n'
                  '完整离线记录：' + str(path) + '\n以下为近期问答摘录，未完整收录的文字可按需查看上述文件。\n\n')
        footer = '\n\n当前唯一的新请求：\n'
        budget = OFFLINE_CONTEXT_MAX_RUNES - len(header) - len(footer)
        selected = []
        for job in reversed(pending):
            excerpt = {'id': job['id'], 'completed_at': job['updated_at'],
                       'question': job['content'][:1000], 'api_answer_excerpt': job['answer'][:2000]}
            block = json.dumps(excerpt, ensure_ascii=False)
            if len(block) + 2 > budget:
                if selected:
                    break
                # JSON 转义会扩张代码中的引号和反斜杠，按实际长度缩短最新摘录。
                while len(block) + 2 > budget and (excerpt['question'] or excerpt['api_answer_excerpt']):
                    for key in ('question', 'api_answer_excerpt'):
                        excerpt[key] = excerpt[key][:len(excerpt[key]) // 2]
                    block = json.dumps(excerpt, ensure_ascii=False)
                if len(block) + 2 > budget:
                    break
            selected.append((job['id'], block))
            budget -= len(block) + 2
        if not selected:
            # 元信息也放不下时只提供完整档案路径，不把未带入的记录标为已覆盖。
            return header + footer + content, []
        selected.reverse()
        return header + '\n\n'.join(block for _, block in selected) + footer + content, [identity for identity, _ in selected]

    def sync(self, selected=(), deadline=None):
        for archived in (False, True):
            cursor = None
            while True:
                page = self.rpc.call('thread/list', {'cwd': list(self.roots), 'cursor': cursor, 'limit': 50, 'sortKey': 'updated_at', 'archived': archived, 'modelProviders': [], 'sourceKinds': ['cli', 'vscode', 'appServer'], 'useStateDbOnly': True}, deadline=deadline)
                for item in page['data']:
                    identity = item['id']
                    if selected and identity not in selected:
                        continue
                    if item.get('parentThreadId') or os.path.normcase(str(Path(item['cwd']).resolve())) not in self.roots:
                        continue
                    checkpoints = self.state.get('history_checkpoints', {})
                    catalog = self.state.get('catalog_archived', {})
                    archive_changed = not isinstance(catalog, dict) or catalog.get(identity) is not archived
                    titles = self.state.get('sync_titles', {})
                    named = isinstance(item.get('name'), str) and bool(item['name'].strip())
                    title_changed = named and (not isinstance(titles, dict) or titles.get(identity) != exporter.thread_title(item, self.secrets))
                    if archive_changed and getattr(self, 'archive_catalog_supported', False):
                        observed_at = dt.datetime.now(dt.timezone.utc).isoformat().replace('+00:00', 'Z')
                        self.http.post('catalog', {'observed_at': observed_at, 'entries': [{'id': identity, 'archived': archived}]}, deadline=deadline)
                        if not isinstance(self.state.get('catalog_archived'), dict):
                            self.state['catalog_archived'] = {}
                        self.state['catalog_archived'][identity] = archived
                        self.save()
                        archive_changed = False
                    # 改名不一定推进消息水位；旧缓存首次补齐标题，成功上传后才记录。
                    if not selected and not archive_changed and not title_changed and self.state['sync'].get(identity) == item['updatedAt'] and isinstance(checkpoints, dict) and checkpoints.get(identity):
                        continue
                    try:
                        thread = hydrate(self.rpc, identity, deadline=deadline)
                        anchor = self.check_history(identity, thread)
                        value = snapshot(thread, self.roots, self.secrets, item)
                    except (DeviceAuthError, DeadlineExpired):
                        raise
                    except RPCDisconnected:
                        if selected:
                            raise
                        deadline_timeout(45, deadline)
                        self.reconnect()
                        deadline_timeout(45, deadline)
                        continue
                    except (BridgeError, OSError, ValueError, KeyError, TypeError, OverflowError, RecursionError):
                        if selected:
                            raise
                        deadline_timeout(45, deadline)
                        # 后台单会话读取失败不阻塞领取；完成回执依赖的选中同步仍必须成功。
                        continue
                    if value:
                        value['archived'] = archived
                        value['catalog_updated_at'] = dt.datetime.now(dt.timezone.utc).isoformat().replace('+00:00', 'Z')
                        try:
                            self.http.post('heartbeat', {'supports_attachments': True}, deadline=deadline)
                            self.http.post('sync', value, deadline=deadline)
                        except (DeviceAuthError, RPCDisconnected, DeadlineExpired):
                            raise
                        except (BridgeError, OSError, ValueError):
                            catalog = self.state.get('catalog_archived')
                            if selected or getattr(self, 'archive_catalog_supported', False) is not True \
                                    or not isinstance(catalog, dict) or catalog.get(identity) is not archived:
                                raise
                            deadline_timeout(45, deadline)
                            # 当前目录已确认时，单条正文上传失败不阻塞其他任务；水位仍保留旧值。
                            continue
                        self.state['sync'][identity] = thread['updatedAt']
                        if not isinstance(self.state.get('sync_titles'), dict):
                            self.state['sync_titles'] = {}
                        self.state['sync_titles'][identity] = value['title']
                        if not isinstance(self.state.get('catalog_archived'), dict):
                            self.state['catalog_archived'] = {}
                        self.state['catalog_archived'][identity] = archived
                        if anchor:
                            self.state.setdefault('history_checkpoints', {})[identity] = anchor
                        self.save()
                cursor = page.get('nextCursor')
                if not cursor:
                    break
        deadline_timeout(45, deadline)

    def report(self, claim, phase, turn_id='', message='', deadline=None, interrupt_on_revoke=True):
        deadline = deadline if deadline is not None else time.monotonic() + 20
        try:
            return self.http.post('report', {'id': claim['job']['id'], 'lease': claim['lease'], 'phase': phase, 'turn_id': turn_id, 'message': message}, deadline=deadline)
        except DeviceAuthError:
            known_turn = turn_id or self.state['jobs'].get(claim['job']['id'], {}).get('turn')
            if known_turn and interrupt_on_revoke:
                ending = deadline + RUN_ENDING_SECONDS
                self.interrupt_current(claim, known_turn, deadline=ending)
            raise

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

    def missing_deadline(self, claim, turn_id):
        # 旧记录和丢失的进度没有可信启动时限；不读取、恢复或停止原任务。
        self.report(claim, 'uncertain', turn_id, '原任务时限记录缺失，请在电脑核对原会话；不会重复执行。', interrupt_on_revoke=False)

    def interrupt_current(self, claim, turn_id, deadline=None):
        record = self.state['jobs'].get(claim['job']['id'], {})
        if record.get('thread') != claim['job']['thread_id'] or record.get('turn') != turn_id:
            return False
        try:
            if getattr(self.rpc, 'shared', False):
                # 重连的新客户端尚未订阅；加入同一后台后才能停止自己记录的原 turn。
                resumed = self.rpc.call('thread/resume', {'threadId': record['thread'], 'excludeTurns': True}, deadline=deadline)['thread']
                if resumed.get('id') != record['thread']:
                    return False
                allowed_thread(resumed, self.roots)
            self.rpc.call('turn/interrupt', {'threadId': record['thread'], 'turnId': turn_id}, deadline=deadline)
            return True
        except (BridgeError, OSError, ValueError, KeyError):
            return False

    def finish_turn(self, claim, turn, deadline=None):
        deadline = deadline if deadline is not None else time.monotonic() + 20
        self.sync((claim['job']['thread_id'],), deadline=deadline)
        phase = 'completed' if turn['status'] == 'completed' else 'failed'
        message = '已同步电脑原会话。' if phase == 'completed' else '本地任务失败或中断，请查看原会话。'
        if getattr(self.rpc, 'approval_blocked', False):
            message = '本轮有操作需要本机确认，远程未授权；请查看原会话。'
        self.report(claim, phase, turn['id'], message, deadline=deadline)
        record = self.state['jobs'].get(claim['job']['id'])
        if record:
            record['phase'] = phase
            self.save()

    def watch_turn(self, claim, turn_id, deadline, monotonic_deadline=None):
        # 持久化使用绝对时间，本轮等待用单调时钟，读回后仍使用同一截止时间。
        expires = monotonic_deadline if monotonic_deadline is not None else time.monotonic() + deadline - time.time()
        if getattr(self, 'concurrent_jobs', False):
            active = getattr(self, 'active_jobs', {})
            identity = claim['job']['id']
            if identity in active and (active[identity]['turn'] != turn_id or active[identity]['claim']['lease'] != claim['lease']):
                raise BridgeError('Active task identity changed')
            if identity not in active and len(active) >= 2:
                raise BridgeError('Local task capacity reached')
            active[identity] = {'claim': claim, 'turn': turn_id, 'expires': expires, 'next_poll': 0}
            self.active_jobs = active
            self.report(claim, 'running', turn_id, deadline=min(expires, time.monotonic() + 8))
            return
        try:
            self.observe_turn(claim, turn_id, expires)
            return
        except HistoryChanged:
            self.changed_history(claim, turn_id, deadline=expires + RUN_ENDING_SECONDS)
            return
        except DeadlineExpired:
            pass
        self.stop_expired(claim, turn_id, expires)

    def stop_expired(self, claim, turn_id, expires=None):
        # 观察提前于服务器租约 100 秒结束；结束步骤最多共享 65 秒，保留其余开销。
        ending = (expires if expires is not None else time.monotonic()) + RUN_ENDING_SECONDS
        stopped = self.interrupt_current(claim, turn_id, deadline=ending)
        message = '任务超时已请求停止，请在本机检查。' if stopped else '任务已超时，请在本机检查；不会重复执行。'
        self.report(claim, 'uncertain', turn_id, message, deadline=ending)

    def observe_turn(self, claim, turn_id, expires):
        job = claim['job']
        self.report(claim, 'running', turn_id, deadline=expires)
        next_heartbeat = 0
        next_snapshot = 0
        next_poll = 0
        while time.monotonic() < expires:
            if time.monotonic() >= next_heartbeat:
                try:
                    self.http.post('heartbeat', {'supports_attachments': True}, deadline=expires)
                except DeviceAuthError:
                    self.interrupt_current(claim, turn_id, deadline=expires + RUN_ENDING_SECONDS)
                    raise
                except DeadlineExpired:
                    raise
                except BridgeError:
                    pass  # 临时网络故障不重新启动已经接收的本地任务。
                next_heartbeat = time.monotonic() + 10
            if time.monotonic() >= next_poll:
                # 重连后没有旧连接的通知订阅，只读查询同一 turn，也补偿丢失的完成通知。
                thread = hydrate(self.rpc, job['thread_id'], deadline=expires)
                allowed_thread(thread, self.roots)
                self.check_history(job['thread_id'], thread)
                turn = next((item for item in thread['turns'] if item.get('id') == turn_id), None)
                if turn and turn['status'] in ('completed', 'failed', 'interrupted'):
                    self.finish_turn(claim, turn, deadline=expires)
                    return
                try:
                    self.sync((job['thread_id'],), deadline=expires)
                except DeviceAuthError:
                    self.interrupt_current(claim, turn_id, deadline=expires + RUN_ENDING_SECONDS)
                    raise
                except (DeadlineExpired, RPCDisconnected):
                    raise
                except HistoryChanged:
                    raise
                except BridgeError:
                    pass
                next_poll = time.monotonic() + OBSERVE_INTERVAL_SECONDS
            try:
                event = self.rpc.events.get(timeout=deadline_timeout(1, expires))
            except queue.Empty:
                continue
            params = event.get('params', {})
            if params.get('threadId') != job['thread_id']:
                continue
            if event['method'] == 'item/completed' and time.monotonic() >= next_snapshot:
                try:
                    self.sync((job['thread_id'],), deadline=expires)
                except DeviceAuthError:
                    self.interrupt_current(claim, turn_id, deadline=expires + RUN_ENDING_SECONDS)
                    raise
                except (DeadlineExpired, RPCDisconnected):
                    raise
                except HistoryChanged:
                    raise
                except BridgeError:
                    pass
                next_snapshot = time.monotonic() + 3
            if event['method'] == 'turn/completed' and params['turn']['id'] == turn_id:
                self.finish_turn(claim, params['turn'], deadline=expires)
                return
        raise DeadlineExpired('Local observation deadline reached')

    def execute(self, claim):
        job = claim['job']
        if job.get('executor', 'desktop') != 'desktop':
            # 服务端已经固定执行端；即使错误领取了 API 请求，也不能启动第二次回答。
            raise BridgeError('A server API request cannot be executed on this computer')
        identity = job['id']
        record = self.state['jobs'].get(identity)
        known_turn = (record or {}).get('turn') or job.get('turn_id')
        deadline = self.recovery_deadline(record or {})
        recovering = job['status'] == 'running' or (record or {}).get('phase') in ('intent', 'started')
        if not recovering and getattr(self, 'offline_history_supported', False) and not getattr(self, 'offline_history_ready', False):
            self.report(claim, 'queued', message='手机离线问答记录暂未能核对，稍后接续；这条新消息未执行。')
            return
        if recovering and deadline is None:
            self.missing_deadline(claim, known_turn or '')
            return
        expires = time.monotonic() + deadline - time.time() if deadline is not None else None
        try:
            thread = hydrate(self.rpc, job['thread_id'], deadline=expires)
        except DeadlineExpired:
            self.stop_expired(claim, (record or {}).get('turn') or job.get('turn_id', ''), expires)
            return
        except RPCDisconnected:
            raise
        except RPCError:
            phase = 'uncertain' if record or job['status'] == 'running' else 'failed'
            self.report(claim, phase, known_turn or '', '无法读取本地会话，请在电脑检查；不会重复执行。', deadline=expires + RUN_ENDING_SECONDS if expires is not None else None)
            return
        allowed_thread(thread, self.roots)
        try:
            self.check_history(job['thread_id'], thread, establish=True)
        except HistoryChanged:
            if recovering or record or known_turn:
                self.changed_history(claim, known_turn or '', deadline=expires + RUN_ENDING_SECONDS if expires is not None else None)
            else:
                self.report(claim, 'queued', message=HISTORY_CHANGED_MESSAGE)
            return
        # Codex 将 clientUserMessageId 存在消息的 clientId，id 是独立的服务端编号。
        found = next((turn for turn in thread['turns'] if (known_turn and turn.get('id') == known_turn) or any(item.get('clientId') == identity and item.get('type') == 'userMessage' for item in turn.get('items', []))), None)
        if found or record or job['status'] == 'running':
            if found:
                if found['status'] in ('completed', 'failed', 'interrupted'):
                    completion_deadline = expires if expires is not None else time.monotonic() + 20
                    if record:
                        record.update({'thread': job['thread_id'], 'turn': found['id']})
                        self.save()
                    try:
                        self.finish_turn(claim, found, deadline=completion_deadline)
                    except HistoryChanged:
                        self.changed_history(claim, found['id'], deadline=completion_deadline + RUN_ENDING_SECONDS)
                    except DeadlineExpired:
                        self.report(claim, 'uncertain', found['id'], '本地任务已结束，但结果同步超时，请在电脑核对原会话。', deadline=completion_deadline + RUN_ENDING_SECONDS)
                    return
                if found['status'] == 'inProgress':
                    if deadline is None:
                        self.missing_deadline(claim, found['id'])
                        return
                    record.update({'thread': job['thread_id'], 'turn': found['id']})
                    self.save()
                    try:
                        self.watch_turn(claim, found['id'], deadline, monotonic_deadline=expires)
                    except RPCDisconnected:
                        raise
                    except RPCError:
                        self.report(claim, 'uncertain', found['id'], '无法读取本地任务状态，请在电脑核对；不会重复执行。', deadline=expires + RUN_ENDING_SECONDS)
                    return
            self.report(claim, 'uncertain', known_turn or '', '连接曾中断，请在电脑核对原会话；不会重复执行。', deadline=expires + RUN_ENDING_SECONDS if expires is not None else None)
            return
        if thread.get('status', {}).get('type') == 'active':
            self.report(claim, 'queued', message='电脑正在处理这段会话，稍后接续。')
            return
        # 只有同一 thread 的真实写入锁冲突才排队；协议拒绝不能伪装成电脑忙碌。
        try:
            resumed = self.rpc.call('thread/resume', {'threadId': job['thread_id'], 'excludeTurns': True})['thread']
        except RPCDisconnected:
            raise
        except RPCError as error:
            if error.writer_conflict(job['thread_id']):
                self.report(claim, 'queued', message='原会话暂时被电脑占用，稍后接续。')
            else:
                self.report(claim, 'failed', message='电脑接续请求被 Codex 拒绝，请在电脑检查；消息未执行。')
            return
        allowed_thread(resumed, self.roots)
        if resumed.get('status', {}).get('type') == 'active':
            self.report(claim, 'queued', message='电脑正在处理这段会话，稍后接续。')
            return
        if job.get('attachments') and (thread.get('id') != job['thread_id'] or resumed.get('id') != job['thread_id']):
            self.report(claim, 'failed', message='附件目标原会话无法核对，请在电脑检查；这条消息未执行。')
            return
        try:
            if getattr(self, 'offline_history_supported', False):
                # 领取任务时可能刚补回 API 答案，启动前再读取一次，避免缺少已答上下文。
                self.pull_offline_history()
                self.offline_history_ready = True
            prompt, offline_ids = self.offline_context(job['thread_id'], resumed, job['content'],
                                                     {turn.get('id') for turn in thread['turns']})
        except (DeviceAuthError, RPCDisconnected):
            raise
        except (BridgeError, OSError, ValueError):
            self.report(claim, 'queued', message='手机离线问答记录暂未能核对，稍后接续；这条新消息未执行。')
            return
        inputs = None
        last_att_err = None
        chunk_downloader = (
            (lambda info, offset, limit, deadline: self.http.download_attachment(identity, info, claim['lease'], deadline, offset=offset, limit=limit))
            if getattr(self, 'chunked_attachments', False) else None
        )
        for attempt in range(ATTACHMENT_RETRY_ATTEMPTS):
            try:
                inputs = attachments.prepare_inputs(resumed['cwd'], identity, job.get('attachments'), prompt,
                                                    lambda info, deadline: self.http.download_attachment(identity, info, claim['lease'], deadline),
                                                    thread_id=job['thread_id'],
                                                    download_chunk=chunk_downloader)
                last_att_err = None
                break
            except DeviceAuthError:
                raise
            except (attachments.AttachmentError, BridgeError, OSError, ValueError) as exc:
                last_att_err = exc
                bridge_log(self.log_path, 'attachments_retry', job_id=identity, attempt=attempt + 1, err=type(exc).__name__)
                if attempt + 1 < ATTACHMENT_RETRY_ATTEMPTS:
                    time.sleep(ATTACHMENT_RETRY_DELAY_SECONDS)
        if last_att_err is not None:
            self.report(claim, 'queued', message='附件暂未能完整同步到电脑，稍后重试；这条消息未执行。')
            return
        bridge_log(self.log_path, 'attachments_ready', job_id=identity, thread_id=job['thread_id'], count=len(job.get('attachments') or ()))
        self.report(claim, 'running')
        # Persist intent BEFORE turn/start. An ambiguous start is never blindly repeated.
        self.state['jobs'][identity] = {'phase': 'intent', 'thread': job['thread_id'], 'deadline': time.time() + RUN_TIMEOUT_SECONDS}
        if offline_ids:
            self.state['jobs'][identity]['offline_ids'] = offline_ids
        self.save()
        self.rpc.approval_blocked = False
        try:
            result = self.rpc.call('turn/start', {'threadId': job['thread_id'], 'clientUserMessageId': identity, 'input': inputs, 'approvalPolicy': 'on-request', 'sandboxPolicy': {'type': 'workspaceWrite', 'writableRoots': [resumed['cwd']], 'networkAccess': False, 'excludeTmpdirEnvVar': True, 'excludeSlashTmp': True}})
        except RPCDisconnected:
            raise
        except RPCError:
            self.state['jobs'][identity]['phase'] = 'failed'
            self.save()
            self.report(claim, 'failed', message='Codex 未接受这条消息，请在电脑检查。')
            return
        turn = result['turn']
        self.state['jobs'][identity].update({'phase': 'started', 'turn': turn['id']})
        self.save()
        bridge_log(self.log_path, 'turn_started', job_id=identity, thread_id=job['thread_id'], turn_id=turn['id'])
        try:
            self.watch_turn(claim, turn['id'], self.state['jobs'][identity]['deadline'])
        except RPCDisconnected:
            raise
        except RPCError:
            ending = time.monotonic() + self.state['jobs'][identity]['deadline'] - time.time() + RUN_ENDING_SECONDS
            self.report(claim, 'uncertain', turn['id'], '无法读取本地任务状态，请在电脑核对；不会重复执行。', deadline=ending)

    def observe_active_jobs(self):
        """按thread/turn分发通知，每个任务只观察一步，不等待整个回答结束。"""
        active = getattr(self, 'active_jobs', {})
        for _ in range(256):
            try:
                event = self.rpc.events.get_nowait()
            except queue.Empty:
                break
            params = event.get('params', {})
            for item in active.values():
                if params.get('threadId') == item['claim']['job']['thread_id'] and event.get('method') in ('item/completed', 'turn/completed'):
                    item['next_poll'] = 0
        for identity, item in list(active.items()):
            claim, turn_id, expires = item['claim'], item['turn'], item['expires']
            if time.monotonic() < item['next_poll']:
                continue
            deadline = min(expires, time.monotonic() + 8)
            try:
                if time.monotonic() >= expires:
                    self.stop_expired(claim, turn_id, expires)
                    active.pop(identity, None)
                    continue
                thread = hydrate(self.rpc, claim['job']['thread_id'], deadline=deadline)
                allowed_thread(thread, self.roots)
                self.check_history(claim['job']['thread_id'], thread)
                turn = next((turn for turn in thread['turns'] if turn.get('id') == turn_id), None)
                if not turn:
                    self.report(claim, 'uncertain', turn_id, '无法核对原任务，请在电脑检查；不会重复执行。', deadline=deadline)
                    active.pop(identity, None)
                elif turn['status'] in ('completed', 'failed', 'interrupted'):
                    self.finish_turn(claim, turn, deadline=deadline)
                    active.pop(identity, None)
                    self.rpc.call('thread/unsubscribe', {'threadId': claim['job']['thread_id']}, deadline=deadline)
                else:
                    self.sync((claim['job']['thread_id'],), deadline=deadline)
            except DeviceAuthError:
                # 撤权影响整台设备，分别只停止本机已记录的原turn。
                for known in active.values():
                    self.interrupt_current(known['claim'], known['turn'], deadline=time.monotonic() + 8)
                raise
            except RPCDisconnected:
                raise
            except HistoryChanged:
                self.changed_history(claim, turn_id, deadline=time.monotonic() + 8)
                active.pop(identity, None)
            except (BridgeError, OSError, ValueError, KeyError):
                # 单次观察失败保留原任务，下轮核对；不能把8秒片段预算当作任务总超时。
                pass
            item['next_poll'] = time.monotonic() + OBSERVE_INTERVAL_SECONDS

    def claim_scheduled(self):
        if not hasattr(self, 'active_jobs'):
            self.active_jobs = {}
        self.observe_active_jobs()
        active = getattr(self, 'active_jobs', {})
        deferred = getattr(self, 'deferred_threads', {})
        now = time.monotonic()
        self.deferred_threads = {thread: until for thread, until in deferred.items() if until > now}
        if len(active) >= 2:
            return
        claim = self.http.post('claim', {'supports_attachments': True, 'concurrent_jobs': True,
            'active_jobs': [{'id': identity, 'lease': item['claim']['lease']} for identity, item in active.items()],
            'skip_thread_ids': list(self.deferred_threads)[:20]})
        if not claim:
            return
        identity, thread = claim['job']['id'], claim['job']['thread_id']
        try:
            self.execute(claim)
        finally:
            if identity not in active:
                # 手工活跃聊天或附件未就绪只延后该聊天，允许下轮领取其他聊天。
                if self.state['jobs'].get(identity, {}).get('phase') not in ('completed', 'failed'):
                    self.deferred_threads[thread] = time.monotonic() + DEFERRED_THREAD_SECONDS
                try:
                    self.rpc.call('thread/unsubscribe', {'threadId': thread})
                except RPCError:
                    pass

    def once(self):
        try:
            heartbeat = self.http.post('heartbeat', {'supports_attachments': True})
        except DeviceAuthError:
            ending = time.monotonic() + 8
            for item in getattr(self, 'active_jobs', {}).values():
                self.interrupt_current(item['claim'], item['turn'], deadline=ending)
            raise
        self.concurrent_jobs = isinstance(heartbeat, dict) and heartbeat.get('concurrent_jobs') is True
        self.chunked_attachments = isinstance(heartbeat, dict) and heartbeat.get('chunked_attachments') is True
        if not self.concurrent_jobs and getattr(self, 'active_jobs', {}):
            # 服务端能力回退时继续观察已有原任务，暂不领取新任务。
            self.observe_active_jobs()
            return
        archive_catalog_supported = isinstance(heartbeat, dict) and heartbeat.get('archive_catalog') is True
        catalog_backfill = archive_catalog_supported and not getattr(self, 'archive_catalog_supported', False)
        if catalog_backfill:
            # 首次连上支持目录的服务或能力恢复时补齐归档状态，保留消息水位、历史锚点与任务。
            self.state['catalog_archived'] = {}
            self.save()
        self.archive_catalog_supported = archive_catalog_supported
        self.offline_history_supported = isinstance(heartbeat, dict) and heartbeat.get('offline_history') is True
        self.offline_history_ready = not self.offline_history_supported
        if self.offline_history_supported:
            try:
                self.pull_offline_history()
                self.offline_history_ready = True
            except (DeviceAuthError, RPCDisconnected):
                raise
            except (BridgeError, OSError, ValueError, KeyError):
                # 下载失败不能开始缺上下文的新任务；已接受任务仍沿用原恢复流程。
                pass
        if self.concurrent_jobs:
            self.claim_scheduled()
            if catalog_backfill or time.monotonic() - self.last_sync >= 15:
                try:
                    self.sync(deadline=time.monotonic() + 8)
                    self.last_sync = time.monotonic()
                except (DeviceAuthError, RPCDisconnected):
                    raise
                except (BridgeError, OSError, ValueError):
                    pass
            return
        if catalog_backfill or time.monotonic() - self.last_sync >= 15:
            self.sync()
            self.last_sync = time.monotonic()
        claim = self.http.post('claim', {'supports_attachments': True})
        if claim:
            if claim['job'].get('executor', 'desktop') != 'desktop':
                raise BridgeError('A server API request cannot be executed on this computer')
            try:
                self.execute(claim)
            finally:
                try:
                    self.rpc.call('thread/unsubscribe', {'threadId': claim['job']['thread_id']})
                except RPCError:
                    pass


def default_config():
    return Path(os.environ.get('LOCALAPPDATA', str(Path.home()))) / 'Yia' / 'CodexBridge' / 'device.json'


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--config', type=Path, default=default_config())
    parser.add_argument('--pair', action='store_true', help='Read a one-time website pairing code interactively')
    parser.add_argument('--server', default='https://sryia.cn')
    parser.add_argument('--project', action='append', default=[])
    parser.add_argument('--codex')
    parser.add_argument('--once', action='store_true')
    args = parser.parse_args()
    if args.pair:
        projects = args.project or [str(Path(__file__).resolve().parents[3])]
        exporter.roots_for(projects)
        code = input('Paste the one-time pairing code from your owner account: ').strip()
        value = HTTP(args.server).post('register', {'code': code, 'name': os.environ.get('COMPUTERNAME', 'Windows PC')})
        data = {'server': args.server, 'projects': projects, 'codex': args.codex or exporter.find_codex(), 'device_id': value['device_id'], 'protected_token': base64.b64encode(protect(value['token'].encode())).decode()}
        atomic_json(args.config, data)
        # Re-pairing must start a fresh sync catalog for the new server-side device.
        state = args.config.with_name('progress.json')
        atomic_json(state, {'sync': {}, 'jobs': {}})
        print('Device paired. Credential stored with Windows DPAPI.')
        return
    data = json.loads(args.config.read_text(encoding='utf-8'))
    data['token'] = protect(base64.b64decode(data.pop('protected_token')), decrypt=True).decode()
    # Ensure only one bridge process can run for this local device.
    mutex = None
    if os.name == 'nt':
        ctypes.windll.kernel32.CreateMutexW.restype = wintypes.HANDLE
        mutex = ctypes.windll.kernel32.CreateMutexW(None, False, 'Local\\YiaCodexBridge-' + hashlib.sha256(str(args.config.resolve()).encode()).hexdigest()[:24])
        if ctypes.windll.kernel32.GetLastError() == 183:
            raise BridgeError('This device bridge is already running')
    log_path = args.config.with_name('bridge.log')
    keeper = None
    if not args.once and data.get('server') and data.get('token'):
        keeper = HeartbeatKeeper(data['server'], data['token'], log_path=log_path)
        keeper.start()
        bridge_log(log_path, 'bridge_started', pid=os.getpid())
    bridge = None
    try:
        while True:
            if keeper is not None and keeper.auth_revoked.is_set():
                raise DeviceAuthError('Device permission was revoked; pair again')
            rpc_phase = True
            try:
                # 用户登录时桌面可能稍后才打开；连接缺席不耗尽计划任务的重启次数。
                if bridge is None:
                    bridge = Bridge(data, args.config.with_name('progress.json'), log_path=log_path)
                    if keeper is not None:
                        keeper.set_ready(True)
                    bridge_log(log_path, 'bridge_connected', shared=getattr(bridge.rpc, 'shared', False))
                else:
                    bridge.ensure_desktop_endpoint()
                    if keeper is not None:
                        keeper.set_ready(True)
                rpc_phase = False
                bridge.once()
            except DeviceAuthError:
                if keeper is not None:
                    keeper.set_ready(False)
                bridge_log(log_path, 'device_auth_revoked')
                raise
            except RPCDisconnected as exc:
                if keeper is not None:
                    keeper.set_ready(False)
                bridge_log(log_path, 'rpc_disconnected', err=type(exc).__name__)
                if args.once:
                    raise
                if bridge is not None:
                    try:
                        bridge.reconnect()
                        if keeper is not None:
                            keeper.set_ready(True)
                        bridge_log(log_path, 'rpc_reconnected')
                    except (BridgeError, OSError, ValueError) as rec_exc:
                        bridge_log(log_path, 'rpc_reconnect_failed', err=type(rec_exc).__name__)
            except (BridgeError, OSError, ValueError) as exc:
                # Do not log prompts, credentials or raw Codex/provider errors.
                if keeper is not None and (rpc_phase or bridge is None or _is_rpc_dead(getattr(bridge, 'rpc', None))):
                    keeper.set_ready(False)
                bridge_log(log_path, 'loop_error', err=type(exc).__name__, connected=bridge is not None)
                if args.once:
                    raise
            if args.once:
                break
            time.sleep(5)
    finally:
        if keeper is not None:
            keeper.stop()
        if bridge is not None:
            bridge.rpc.close()
        if mutex:
            ctypes.windll.kernel32.CloseHandle(mutex)


if __name__ == '__main__':
    try:
        main()
    except (BridgeError, OSError, ValueError, KeyError) as error:
        print('Bridge stopped: ' + type(error).__name__, file=sys.stderr)
        sys.exit(1)
