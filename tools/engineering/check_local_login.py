"""独立的本机 SSH 登录集成检查。只用内存密钥、合成数据和本机成对套接字。"""
import hashlib
import json
import os
from pathlib import Path
import secrets
import socket
import sys
import tempfile
import threading
import types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / 'deploy'))
import delivery_session as session


def local_only(event, args):
    if event in ('socket.connect', 'socket.bind'):
        address = args[1]
        if not isinstance(address, tuple) or address[0] not in ('127.0.0.1', '::1'):
            raise PermissionError('LOCAL_ONLY')
    if event in ('subprocess.Popen', 'os.system', 'socket.getaddrinfo'):
        raise PermissionError('UNEXPECTED_EXTERNAL_OPERATION')


def login(helper, folder, server_key, trusted_key, secret, file_server, remote):
    ssh = helper.paramiko
    helper.HOST = 'integration.invalid'
    helper.KNOWN_HOSTS = folder / 'known_hosts'
    keys = ssh.HostKeys()
    keys.add(helper.HOST, trusted_key.get_name(), trusted_key)
    keys.save(str(helper.KNOWN_HOSTS))
    helper.ORIGIN = 'http://127.0.0.1'
    session.configure(helper, folder, 'local-integration')
    left, right = socket.socketpair()
    server = ssh.Transport(left)
    server.add_server_key(server_key)
    server.set_subsystem_handler('sftp', ssh.SFTPServer, file_server)
    server.start_server(event=threading.Event(), server=remote)

    class LocalClient(ssh.SSHClient):
        def connect(self, hostname, *args, **kwargs):
            session.require(hostname == 'integration.invalid', 'UNEXPECTED_HOST')
            try:
                return super().connect(hostname, *args, sock=right, **kwargs)
            except ssh.BadHostKeyException:
                # 拒绝认证时先让本机服务端收到 EOF，避免 Windows 关闭未读套接字触发连接重置。
                right.shutdown(socket.SHUT_WR)
                server.join(timeout=5)
                session.require(not server.is_alive(), 'FIXTURE_SHUTDOWN_TIMEOUT')
                raise

    # 保留助手的 HTTP 处理、主机校验、认证与只读预检。仅替换传输所用的套接字。
    helper.paramiko = types.SimpleNamespace(**{**vars(ssh), 'SSHClient': LocalClient})
    try:
        body = json.dumps({'password': secret}).encode()
        request = (f'POST /{helper.NONCE}/connect HTTP/1.0\r\nHost: 127.0.0.1\r\n'
                   f'Origin: {helper.ORIGIN}\r\nX-Local-Request: {helper.CSRF}\r\n'
                   f'Content-Type: application/json\r\nContent-Length: {len(body)}\r\n\r\n')
        source, receiver = socket.socketpair()
        with source, receiver:
            source.settimeout(10)
            source.sendall(request.encode() + body)
            helper.Handler(receiver, ('127.0.0.1', 0), None)
            receiver.shutdown(socket.SHUT_WR)
            with source.makefile('rb') as stream:
                reply = stream.read(65536)
        result = json.loads(reply.split(b'\r\n\r\n', 1)[1])
        if server_key != trusted_key:
            session.require(not result['authenticated'] and not remote.auth_received, 'HOST_PIN_NOT_ENFORCED')
            session.require(result['status'] == 'server_host_key_mismatch', 'UNEXPECTED_AUTH_FAILURE')
            return
        session.require(result['authenticated'] and result['status'] == 'ready', 'LOGIN_FAILED')
        state = session.P.document(folder / 'server-session-state.json')
        session.require(state['password_recorded'] is False and state['sftp_adapter_sha256'] == session.SFTP.ADAPTER_SHA,
                        'SESSION_STATE')
        session.require(remote.probe_sent and remote.auth_received, 'PROBE_MISSING')
        remote.verify_transfer(helper.CLIENT)
    finally:
        if helper.CLIENT is not None:
            helper.CLIENT.close()
        server.close()
        right.close()
        left.close()
        for file in folder.rglob('*'):
            if file.is_file():
                session.require(secret.encode() not in file.read_bytes(), 'SECRET_IN_OUTPUT')


def check(folder, mismatch):
    helper = session.helper_source(None, None)
    ssh = helper.paramiko
    (folder / 'commands').mkdir()
    secret = secrets.token_hex(32)
    host_key = ssh.RSAKey.generate(2048)
    trusted = ssh.RSAKey.generate(2048) if mismatch else host_key
    raw = bytes(range(256)) * 4096
    partial = folder / 'fixture.partial'
    prefix = raw[:65539]
    partial.write_bytes(prefix)
    archive = folder / 'yia-blog-20300102-000000-linux-amd64.tar.gz'
    archive.write_bytes(raw)
    stage = '/root/staging-yia-blog-20300102-000000'
    sha = hashlib.sha256(raw).hexdigest()
    target = stage + '/' + sha + '.partial'

    class FileServer(ssh.SFTPServerInterface):
        def lstat(self, path):
            if path != target:
                return ssh.SFTP_PERMISSION_DENIED
            return ssh.SFTPAttributes.from_stat(partial.stat())

        def open(self, path, flags, attr):
            if path != target or flags & (os.O_TRUNC | os.O_CREAT):
                return ssh.SFTP_PERMISSION_DENIED
            handle = ssh.SFTPHandle(flags)
            handle.writefile = partial.open('r+b')
            return handle

    class Fixture(ssh.ServerInterface):
        auth_received = False
        probe_sent = False

        def check_auth_password(self, username, password):
            self.auth_received = True
            return ssh.AUTH_SUCCESSFUL if secrets.compare_digest(password, secret) else ssh.AUTH_FAILED

        def check_channel_request(self, kind, chanid):
            return ssh.OPEN_SUCCEEDED if kind == 'session' else ssh.OPEN_FAILED_ADMINISTRATIVELY_PROHIBITED

        def check_channel_exec_request(self, channel, command):
            if command != b'python3 -' or self.probe_sent:
                return False

            def reply():
                channel.settimeout(10)
                with channel.makefile('rb') as stream:
                    data = stream.read(65536)
                # 仅核对脚本指纹，不在本机执行 Linux 脚本。
                self.probe_sent = session.P.sha(data) == helper.SCRIPT_SHA
                channel.sendall(b'{"read_only":true,"status":"FIXTURE_ONLY"}\n')
                channel.send_exit_status(0 if self.probe_sent else 1)
                channel.shutdown_write()
                channel.close()
            threading.Thread(target=reply, daemon=True).start()
            return True

        def verify_transfer(self, client):
            import time
            info = dict(stage=stage, sha256=sha, size=len(raw), resume=True, source=str(archive),
                        job_id='fixture', plan_sha256='a' * 64)
            ready = dict(job_id='fixture', plan_sha256='a' * 64, status='STREAM_READY',
                         offset=len(prefix), prefix=hashlib.sha256(prefix).hexdigest())
            offset = session.SFTP.transfer(client, info, ready, time.monotonic() + 30)
            session.require(offset == len(prefix) and partial.read_bytes() == raw, 'SFTP_MISMATCH')

    login(helper, folder, host_key, trusted, secret, FileServer, Fixture())


if __name__ == '__main__':
    sys.addaudithook(local_only)
    scratch = ROOT / '.tmp'
    scratch.mkdir(exist_ok=True)
    for wrong_key in (True, False):
        with tempfile.TemporaryDirectory(dir=scratch) as temp:
            check(Path(temp), wrong_key)
    print(json.dumps(dict(host_mismatch_rejected_before_auth=True, local_login=True, probe_bytes_verified=True,
                          resumed_from=65539, transferred=1048576 - 65539, file_verified=True,
                          production_access=False)))
