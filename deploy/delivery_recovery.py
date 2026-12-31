"""按尝试隔离人工审批及中断证据，不从超时推断远端操作结果。"""
from contextlib import contextmanager
import hashlib
import re
import time
import uuid

import deployment_cli as cli

P = cli.PLAN
require = P.need


def attempt(root, name, create=False):
    if name == 'initial' and not create:
        return root
    require(name != 'initial' and re.fullmatch('[a-z0-9][a-z0-9-]{0,31}', name), 'INVALID_ATTEMPT')
    path = root / 'attempts' / name
    if create:
        P.local(path, directory=True, missing=True)
        path.mkdir(parents=True, exist_ok=False)
    return P.local(path, directory=True)


def closed(session):
    state = P.document(session / 'server-session-state.json')
    return state.get('status') == 'closed' and state.get('authenticated') is False


def stop(session):
    P.local(session, directory=True)
    marker = session / 'STOP-SERVER-SESSION'
    if not marker.exists():
        try:
            marker.open('xb').close()
        except FileExistsError:
            pass
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        try:
            if closed(session):
                return
        except (ValueError, OSError):
            pass  # 助手可能正在写入最后一份回执。
        time.sleep(0.1)
    raise ValueError('SESSION_CLOSE_UNCONFIRMED')


@contextmanager
def exclusive(folder):
    # 并发失败者不得关闭正在使用的会话。进程崩溃遗留的锁需人工核查。
    lock = folder / 'execute.lock'
    with lock.open('x') as stream:
        stream.write(str(time.time()))
    try:
        if (folder / 'execute-started.json').exists():
            raise FileExistsError('EXECUTION_ALREADY_STARTED')
        yield
    finally:
        lock.unlink()


def reject(folder, error):
    name = 'preflight-rejected-' + uuid.uuid4().hex + '.json'
    with (folder / name).open('x', encoding='utf8') as out:
        out.write(P.encoded(dict(queued=False, error=type(error).__name__, at=time.time())))


def verify_prefix(root, plan, partial):
    offset = partial['offset']
    require(type(offset) is int and 0 <= offset <= plan['tarball_bytes']
            and partial['plan_sha256'] == P.sha(P.read(root / 'plan.json')), 'RECOVERY_OFFSET')
    digest = hashlib.sha256()
    with P.local(plan['tarball_path']).open('rb') as archive:
        while offset:
            block = archive.read(min(1 << 20, offset))
            require(block, 'RECOVERY_PREFIX')
            digest.update(block)
            offset -= len(block)
    require(digest.hexdigest() == partial['prefix'], 'RECOVERY_PREFIX')


def previous(root, name):
    """只允许未入队的审批拒绝，或已核对前两步且没有发起切换的传输中断。"""
    old = attempt(root, name)
    session = old / 'session'
    require(closed(session) and not any((old / f).exists() for f in (
        'execute.lock', 'activated.json', 'execute.json', 'successor.json')), 'ATTEMPT_NOT_RECOVERABLE')
    bundle = old / 'reviewed'
    mode = P.document(bundle / 'manifest.json')['transport']
    require(mode in ('sftp', 'resume'), 'INVALID_RECOVERY_MODE')
    manifest = cli.verify_bundle(root, root / 'plan.json', 'deploy', bundle, mode)
    review = P.document(old / 'render.json')
    plan = P.document(root / 'plan.json')
    require(review['manifest_sha256'] == P.sha(P.read(bundle / 'manifest.json'))
            and review['sha256'] == plan['tarball_sha256'], 'PREVIOUS_REVIEW_CHANGED')
    jobs = {p.name for p in P.local(session / 'jobs', directory=True).iterdir()}
    if not (old / 'execute-started.json').exists():
        require(not jobs and not (old / 'authorization.json').exists()
                and not (bundle / 'execution.json').exists()
                and any(old.glob('preflight-rejected-*.json')), 'UNKNOWN_PREFLIGHT')
        return mode, plan
    report = P.document(bundle / 'execution.json')
    actions = manifest['actions']
    require(P.document(old / 'authorization.json') == {k: review[k] for k in ('sha256', 'manifest_sha256')}
            and P.document(old / 'execute-failed.json')['activated_receipt'] is False
            and report['passed'] is False and report['status'] == 'DEPLOYMENT_EXECUTION_UNCONFIRMED'
            and report['code'] in ('STREAM_CONNECTION_LOST', 'STREAM_INTERRUPTED', 'STREAM_DEADLINE')
            and jobs == {a['job_id'] for a in actions[:3]} and len(report['results']) == 2,
            'UNCONFIRMED_INTERRUPTION')
    for row, action in zip(report['results'], actions):
        require(row['job_id'] == action['job_id'] and row['plan_sha256'] == manifest['plan_sha256']
                and row['status'] == action['expected_status'] and row['exit_code'] == 0,
                'PREVIOUS_RESULT_MISMATCH')
    for action in actions[:3]:
        job = P.document(session / 'job-results' / action['job_id'])
        require(P.document(session / 'jobs' / action['job_id']) == {'action': action['name']}
                and job['action'] == action['name'] and type(job['exit_code']) is int
                and (job['exit_code'] > 0 if action['kind'] == 'stream' else job['exit_code'] == 0),
                'RECOVERY_RESULT_MISMATCH')
    stream = actions[2]
    receipts = list(session.glob(stream['name'] + '-*.json'))
    require(len(receipts) == 1, 'RECOVERY_DETAIL_COUNT')
    detail = P.document(receipts[0])
    body = detail['result']
    require(detail['script_sha256'] == stream['sha256'] and detail['exit_code'] == job['exit_code']
            and detail['action'] == stream['name'] and body['job_id'] == stream['job_id']
            and body['plan_sha256'] == manifest['plan_sha256'] and body['status'] == 'ACTION_FAILED'
            and body['code'] == report['code'], 'RECOVERY_DETAIL_MISMATCH')
    return 'resume', plan
