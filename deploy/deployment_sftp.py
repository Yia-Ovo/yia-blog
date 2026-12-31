"""登录助手适配器。复用已认证的 SSHClient，无连接、密码或凭据存储逻辑。"""
import hashlib
import json
from pathlib import Path
import re
import stat
import time

BLOCK = 256 << 10
MARKER = b'# YIA_SFTP_V1 '
ADAPTER_SHA = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
FAILURE_CODES = frozenset({
    'BASELINE_EXPIRED', 'BASELINE_DRIFT', 'BASELINE_BINARY_DRIFT', 'BASELINE_INDEX_DRIFT',
    'PROTECTED_FILE_DRIFT', 'PROTECTED_OPTIONAL_FILE_UNDECLARED', 'BACKUP_RECEIPT_DRIFT',
    'BACKUP_RECEIPT_INVALID', 'BACKUP_RECEIPT_SIZE', 'BACKUP_RECEIPT_PATH', 'REMOTE_INPUT_MISSING',
    'UPLOAD_DESTINATION_EXISTS', 'PARTIAL_SIZE', 'UPLOAD_SPACE', 'STREAM_TIMEOUT', 'STREAM_INTERRUPTED',
    'TARBALL_SHA_MISMATCH', 'STREAM_CONNECTION_LOST', 'STREAM_RESULT_UNCONFIRMED',
    'STREAM_PREFIX_MISMATCH', 'STREAM_TARGET_DRIFT', 'STREAM_SOURCE_CHANGED', 'STREAM_DEADLINE',
})


def require(condition, code):
    if not condition:
        raise ValueError(code)


def request(script, name, approved_sha):
    require(hashlib.sha256(script).hexdigest() == approved_sha and len(script) <= 260000, 'STREAM_SCRIPT_CHANGED')
    header = script.split(b'\n', 1)[0]
    require(header.startswith(MARKER), 'STREAM_HEADER')
    info = json.loads(header[len(MARKER):])
    require(re.fullmatch(r'yia-deploy-stream-[0-9]{5}-[a-f0-9]{32}', name)
            and re.fullmatch(r'[0-9]+-' + name + r'\.json', info['job_id'])
            and re.fullmatch(r'[a-f0-9]{64}', info['plan_sha256'])
            and re.fullmatch(r'[a-f0-9]{64}', info['sha256'])
            and re.fullmatch(r'/root/staging-yia-blog-[0-9]{8}-[0-9]{6}', info['stage'])
            and type(info['size']) is int and 0 < info['size'] <= 128 << 20
            and type(info['resume']) is bool and info['adapter'] == ADAPTER_SHA, 'STREAM_IDENTITY')
    return info


def source_file(info):
    path = Path(info['source'])
    require(path.is_absolute() and '..' not in path.parts and not str(path).startswith(('\\\\', '//'))
            and re.fullmatch(r'yia-blog-[0-9]{8}-[0-9]{6}-linux-amd64\.tar\.gz', path.name), 'STREAM_SOURCE_PATH')
    for item in (path, *path.parents):
        meta = item.lstat()
        require(not stat.S_ISLNK(meta.st_mode) and not getattr(meta, 'st_file_attributes', 0) & 0x400,
                'STREAM_SOURCE_LINK')
        if path == item:
            require(stat.S_ISREG(meta.st_mode) and meta.st_nlink == 1 and meta.st_size == info['size'],
                    'STREAM_SOURCE_TYPE')
    return path


def transfer(client, info, ready, deadline):
    offset = ready.get('offset')
    require(ready.get('status') == 'STREAM_READY' and ready.get('job_id') == info['job_id']
            and ready.get('plan_sha256') == info['plan_sha256'] and type(offset) is int
            and 0 <= offset <= info['size'] and (info['resume'] or not offset), 'STREAM_HANDSHAKE')
    remote = info['stage'] + '/' + info['sha256'] + '.partial'
    with source_file(info).open('rb') as source:
        digest = hashlib.sha256()
        remaining = offset
        while remaining:
            block = source.read(min(BLOCK, remaining))
            require(block, 'STREAM_SOURCE_SHORT')
            digest.update(block)
            remaining -= len(block)
        require(digest.hexdigest() == ready['prefix'], 'STREAM_PREFIX_MISMATCH')
        with client.open_sftp() as sftp:
            sftp.get_channel().settimeout(30)
            meta = sftp.lstat(remote)
            require(stat.S_ISREG(meta.st_mode) and meta.st_size == offset, 'STREAM_TARGET_DRIFT')
            with sftp.open(remote, 'r+b', bufsize=0) as target:
                target.seek(offset)
                target.set_pipelined(True)
                while source.tell() < info['size']:
                    require(time.monotonic() < deadline, 'STREAM_DEADLINE')
                    block = source.read(min(BLOCK, info['size'] - source.tell()))
                    require(block, 'STREAM_SOURCE_SHORT')
                    digest.update(block)
                    target.write(block)
            require(not source.read(1) and digest.hexdigest() == info['sha256'], 'STREAM_SOURCE_CHANGED')
            require(sftp.lstat(remote).st_size == info['size'], 'STREAM_SHORT_WRITE')
    return offset


def failure(info, body, code):
    require(code > 0 and body.get('status') == 'ACTION_FAILED' and body.get('read_only') is False
            and body.get('job_id') == info['job_id'] and body.get('plan_sha256') == info['plan_sha256'],
            'STREAM_RESULT_IDENTITY')
    reason = body.get('code')
    return json.dumps(dict(status='ACTION_FAILED', job_id=info['job_id'], read_only=False,
                           plan_sha256=info['plan_sha256'],
                           code=reason if reason in FAILURE_CODES else 'STREAM_RESULT_UNCONFIRMED')).encode(), code


def run_reviewed(client, name, script, approved_sha, timeout=420):
    """仅在助手完成原有清单/脚本审批后调用。返回原助手需要的 (output, exit_code)。"""
    info = request(script, name, approved_sha)
    require(client.get_transport().is_authenticated(), 'STREAM_AUTH_REQUIRED')
    require(1 <= timeout <= 540, 'STREAM_TIMEOUT_RANGE')
    # 仅长度进入固定命令。精确读取脚本，保留 stdin 给持锁确认，不插入计划或路径。
    command = "python3 -u -c 'import sys; exec(sys.stdin.buffer.read(%d))'" % len(script)
    stdin, stdout, _ = client.exec_command(command, timeout=timeout)
    start = time.monotonic()
    try:
        stdin.write(script)
        stdin.flush()
        ready = json.loads(stdout.readline(4096))
        require(isinstance(ready, dict), 'STREAM_HANDSHAKE')
        if ready.get('status') == 'ACTION_FAILED':
            return failure(info, ready, stdout.channel.recv_exit_status())
        require(ready.get('status') == 'STREAM_READY', 'STREAM_HANDSHAKE')
        offset = transfer(client, info, ready, start + timeout)
        require(time.monotonic() < start + timeout, 'STREAM_DEADLINE')
        stdin.write(b'FINISH\n')
        stdin.flush()
        stdin.channel.shutdown_write()
        output = stdout.read(4097)
        require(len(output) <= 4096, 'STREAM_OUTPUT_LIMIT')
        code = stdout.channel.recv_exit_status()
        body = json.loads(output)
        require(body.get('job_id') == info['job_id'] and body.get('plan_sha256') == info['plan_sha256']
                and body.get('read_only') is False, 'STREAM_RESULT_IDENTITY')
        if code:
            return failure(info, body, code)
        require(body.get('status') == 'TARBALL_VERIFIED', 'STREAM_UNVERIFIED')
        safe = dict(status='TARBALL_VERIFIED', read_only=False, job_id=info['job_id'],
                    plan_sha256=info['plan_sha256'], offset=offset, sent_bytes=info['size'] - offset,
                    elapsed_ms=int((time.monotonic() - start) * 1000))
        return json.dumps(safe).encode(), code
    finally:
        stdin.channel.close()
