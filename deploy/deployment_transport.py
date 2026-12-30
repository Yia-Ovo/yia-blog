"""现有会话文件队列传输；只提交已审阅脚本，结果按唯一 job 与来源绑定。"""
import json
import os
from pathlib import Path
import time
import uuid

from .deployment_plan import document, encoded, local, need, read, sha


def session_ready(session, write=False):
    session = local(session, directory=True)
    state = document(session / 'server-session-state.json')
    need(state.get('status') == 'ready' and state.get('authenticated') is True
         and state.get('password_recorded') is False, 'SESSION_NOT_READY')
    # read_only 只描述最后一次操作；写授权来自显式 execute 和已校验脚本清单。
    for name in ('commands', 'jobs', 'job-results'):
        local(session / name, directory=True)
    return session


def queue_job(session, action):
    path = session / 'jobs' / action['job_id']
    temporary = path.with_name('queued-' + uuid.uuid4().hex + '.tmp')
    try:
        with temporary.open('x', encoding='utf-8') as stream:
            stream.write(encoded({'action': action['name']}))
            stream.flush()
            os.fsync(stream.fileno())
        # 创建最终名称时拒绝覆盖；助手只轮询 .json，永远看不到半写内容。
        os.link(temporary, path)
    finally:
        if temporary.exists():
            temporary.unlink()


def collect(session, action, plan_sha, queued_at, timeout):
    deadline = time.monotonic() + timeout
    result_path = session / 'job-results' / action['job_id']
    while time.monotonic() < deadline:
        if result_path.exists():
            try:
                job = document(result_path)
            except json.JSONDecodeError:
                time.sleep(0.05)
                continue
            need(job.get('action') == action['name'] and type(job.get('exit_code')) is int, 'JOB_RESULT_IDENTITY')
            matching = []
            for path in session.glob(action['name'] + '-*.json'):
                record = document(path)
                body = record.get('result')
                if record.get('script_sha256') != action['sha256'] or not isinstance(body, dict):
                    continue
                if body.get('job_id') != action['job_id'] or body.get('plan_sha256') != plan_sha:
                    continue
                need(record.get('action') == action['name'] and record.get('read_only') is action['read_only'],
                     'ACTION_DETAIL_IDENTITY')
                need(body.get('read_only') is action['read_only'], 'ACTION_OUTPUT_READONLY_MISMATCH')
                at = record.get('received_at')
                need(type(at) in (int, float) and at >= queued_at, 'STALE_ACTION_RESULT')
                need(record.get('exit_code') == job['exit_code'], 'ACTION_RESULT_EXIT_MISMATCH')
                need(set(body) <= {'status', 'code', 'plan_sha256', 'job_id', 'at', 'read_only'}, 'UNEXPECTED_ACTION_OUTPUT')
                matching.append(body)
            if matching:
                need(len(matching) == 1, 'AMBIGUOUS_ACTION_RESULT')
                body = matching[0]
                safe = {'job_id': action['job_id'], 'action': action['name'], 'exit_code': job['exit_code'],
                        'status': body.get('status'), 'code': body.get('code'), 'script_sha256': action['sha256'],
                        'plan_sha256': plan_sha}
                need(job['exit_code'] == 0 and body.get('status') == action['expected_status'], 'ACTION_EXECUTION_FAILED')
                return safe
        time.sleep(0.2)
    raise TimeoutError('ACTION_RESULT_TIMEOUT')


def atomic_manifest(path, raw):
    temporary = path.with_name('approved-actions-' + uuid.uuid4().hex + '.tmp')
    with temporary.open('xb') as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


def execute(bundle, manifest, session, timeout):
    """不自动重试；队列、命令和失败回执保留，既有授权清单恢复原字节。"""
    need(manifest['actions'] and manifest['actions'][0]['kind'] == 'baseline', 'FRESH_BASELINE_ACTION_REQUIRED')
    session = session_ready(session, write=any(not action['read_only'] for action in manifest['actions']))
    approved_path = session / 'approved-actions.json'
    original = read(approved_path, 65536)
    approved = document(approved_path)
    for name, item in approved.items():
        need(isinstance(name, str) and isinstance(item, dict)
             and set(item) == {'file', 'sha256', 'read_only'}, 'SESSION_MANIFEST_FORMAT')
    results = []
    active_raw = None
    try:
        for action in manifest['actions']:
            session_ready(session, write=not action['read_only'])
            data = read(bundle / action['file'], 260000)
            need(sha(data) == action['sha256'], 'RENDERED_SCRIPT_CHANGED')
            destination = session / 'commands' / action['file']
            with destination.open('xb') as stream:
                stream.write(data)
            need(read(approved_path, 65536) == original, 'SESSION_MANIFEST_CHANGED')
            merged = dict(approved)
            need(action['name'] not in merged, 'SESSION_ACTION_COLLISION')
            merged[action['name']] = {'file': action['file'], 'sha256': action['sha256'],
                                       'read_only': action['read_only']}
            active_raw = encoded(merged).encode('utf-8')
            need(len(active_raw) <= 65536, 'SESSION_MANIFEST_SIZE')
            atomic_manifest(approved_path, active_raw)
            queued_at = time.time()
            queue_job(session, action)
            result = collect(session, action, manifest['plan_sha256'], queued_at, timeout)
            results.append(result)
            need(read(approved_path, 65536) == active_raw, 'SESSION_MANIFEST_CHANGED')
            atomic_manifest(approved_path, original)
            active_raw = None
        return results
    finally:
        if active_raw is not None and read(approved_path, 65536) == active_raw:
            atomic_manifest(approved_path, original)
