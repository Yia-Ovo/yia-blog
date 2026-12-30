"""HTTPS and stdio transports; orchestration and persistence live in other services."""
import json
import queue
import subprocess
import threading
import urllib.error
import urllib.parse
import urllib.request
from bridge_protocol import BridgeError, RPCError, RPCDisconnected, DeviceAuthError, deadline_timeout

class HTTPTransport:
    def _deadline(self, default, deadline=None):
        return deadline_timeout(default, deadline)

    def _decode(self, response, deadline=None, limit=None, read_timeout=20):
        raise NotImplementedError("A bounded response decoder must be provided")

    @staticmethod
    def read_attachment_body(response, limit, deadline):
        raise NotImplementedError("An attachment decoder must be provided")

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
            with self.opener.open(request, timeout=self._deadline(20, deadline)) as response:
                value = json.loads(self._decode(response, deadline))
            self._deadline(20, deadline)
        except (urllib.error.URLError, ValueError, TimeoutError, OSError):
            self._deadline(20, deadline)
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
            with self.opener.open(request, timeout=self._deadline(45, deadline)) as response:
                media = response.headers.get('Content-Type', '').split(';', 1)[0].strip().lower()
                if media == 'application/json':
                    raw = self.read_attachment_body(response, 64 << 10, deadline)
                    value = json.loads(raw)
                    self._deadline(45, deadline)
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
            self._deadline(45, deadline)
            if error.code in (401, 403):
                raise DeviceAuthError('Device permission was revoked; pair again') from None
            raise BridgeError('Attachment connection failed') from None
        except (urllib.error.URLError, ValueError, TimeoutError, OSError):
            self._deadline(45, deadline)
            raise BridgeError('Attachment connection failed') from None


class RPCTransport:
    """One stdio connection; responses, server requests and notifications are routed separately."""
    def _deadline(self, default, deadline=None):
        return deadline_timeout(default, deadline)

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
        self._deadline(timeout, deadline)
        if self.disconnected.is_set() or self.process.poll() is not None:
            raise RPCDisconnected(method)
        self.sequence += 1
        identity = self.sequence
        target = queue.Queue()
        self.pending[identity] = target
        try:
            self.write({'id': identity, 'method': method, 'params': params})
            value = target.get(timeout=self._deadline(timeout, deadline))
            self._deadline(timeout, deadline)
            if value.get('connection_closed'):
                raise RPCDisconnected(method)
            if 'error' in value:
                error = value['error']
                raise RPCError(method, error.get('code'), error.get('message', ''), error.get('data'))
            return value['result']
        except (queue.Empty, BrokenPipeError, OSError, ValueError):
            self._deadline(timeout, deadline)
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
