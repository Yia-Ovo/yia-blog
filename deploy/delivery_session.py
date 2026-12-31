"""复用已审阅的本机登录助手，登录后仅采集基线并准备计划。独立 execute 明确授权才允许入队执行。"""
import argparse
import json
from pathlib import Path
import re
import secrets
import sys
import time
import types
import webbrowser

import delivery as cd
import deployment_cli as cli
import delivery_probe as probe

P = cli.PLAN
SFTP = cli.MODULES['deployment_sftp.py']
require = cd.require
PROBE_NAME = 'readonly-yia-delivery'
MAX_AGE = 1800


def prepared(folder):
    record = P.document(folder / 'prepare.json')
    require(record['status'] == 'AWAITING_REVIEW' and re.fullmatch(
        P.RELEASE + r'\.tar\.gz', record['archive']), 'BAD_RECEIPT')
    cd.clean(record['source'])
    archive = P.local(folder / 'releases' / record['archive'])
    require(0 < archive.stat().st_size <= 128 << 20 and cd.digest(archive) == record['sha256'], 'ARCHIVE_CHANGED')
    cd.evidence.verify_archive(folder, record)
    return archive, record


def build_plan(folder, body, challenge, started):
    require(set(body) == {'status', 'read_only', 'challenge', 'at', 'old_release', 'old_binary_sha256',
                          'old_index_sha256', 'protected_hashes', 'pid', 'services_active', 'nginx', 'free'}
            and body['status'] == 'BASELINE_CAPTURED' and body['read_only'] is True
            and body['challenge'] == challenge, 'BASELINE_IDENTITY')
    now = time.time()
    require(type(body['at']) in (int, float) and started - 5 <= body['at'] <= now + 5
            and now - body['at'] <= 120, 'STALE_BASELINE')
    require(body['services_active'] is True and type(body['pid']) is int and body['pid'] > 1,
            'UNHEALTHY_BASELINE')
    require(set(body['nginx']) == {'real_ip', 'upgrade', 'buffering_off'}
            and all(type(flag) is bool for flag in body['nginx'].values()), 'NGINX_FEATURES_REQUIRED')
    keys = set(body['protected_hashes'])
    require(set(probe.REQUIRED) <= keys <= set(probe.REQUIRED + probe.OPTIONAL + probe.NGINX)
            and keys.intersection(probe.NGINX), 'PROTECTED_FILES_REQUIRED')
    archive, record = prepared(folder)
    release = archive.name[:-7]
    hashes, _, total = cli.REMOTE.archive_manifest(archive, release)
    size = archive.stat().st_size
    free = body['free']
    require(set(free) == {'/root', '/srv/yia-blog', '/var/backups/yia-blog'}
            and all(type(n) is int and n > 0 for n in free.values())
            and free['/root'] >= size + (256 << 20) and free['/srv/yia-blog'] >= total + (256 << 20),
            'BASELINE_SPACE')
    plan = dict(schema=1, release_name=release, tarball_path=str(archive), tarball_sha256=record['sha256'],
                tarball_bytes=size, binary_sha256=hashes['blog-server'], index_sha256=hashes['public/index.html'],
                stage_dir='/root/staging-' + release.removesuffix('-linux-amd64'),
                baseline_at=body['at'], baseline_max_age_seconds=MAX_AGE)
    for key in ('old_release', 'old_binary_sha256', 'old_index_sha256', 'protected_hashes'):
        plan[key] = body[key]
    P.validate(plan, 'deploy', folder, cli.REMOTE.archive_manifest)
    return plan


def helper_source(path, expected):
    if path is None and expected is None:
        profile = P.document(cd.ROOT / '.private' / 'delivery-helper.json', 4096)
        path, expected = Path(profile['path']), profile['sha256']
    require(path is not None and expected is not None, 'HELPER_AND_SHA_REQUIRED')
    require(path.is_absolute() and path.name == 'server-login.py', 'LOCAL_HELPER_REQUIRED')
    raw = P.read(path)
    require(P.sha(raw) == expected, 'HELPER_DIGEST_MISMATCH')
    helper = types.ModuleType('_yia_local_login')
    helper.__file__ = str(path)
    # 只执行经固定指纹审核的源码，不启动旧助手的数据库任务和队列。
    original = list(sys.path)
    try:
        exec(compile(raw, str(path), 'exec', dont_inherit=True), helper.__dict__)
    finally:
        sys.path[:] = original
    return helper


def load_helper(path, expected):
    helper = helper_source(path, expected)
    require(helper.HOST in helper.paramiko.HostKeys(str(helper.KNOWN_HOSTS)), 'UNKNOWN_HOST_KEY')
    return helper


def configure(helper, session, challenge, resume=None):
    helper.ROOT = session
    helper.LOGIN_WINDOW_SECONDS = 600
    helper.MESSAGES['ready'] = '只读核对已完成，请回到本机终端审阅。登录不会自动上线。'
    original_page = helper.page

    def page():
        html = original_page()
        start = html.index('<main>')
        end = html.index('<form ', start)
        html = html[:start] + ('<main><h1>Yia 发布核对</h1><p>当前仅获取只读基线并准备部署计划。'
                               '后续另行批准才会备份、上传和切换。登录页有效 10 分钟。</p>') + html[end:]
        html = html.replace('云数据库只读导出', '发布核对')
        require('数据库' not in html and '只读导出' not in html, 'UNEXPECTED_LOGIN_TEMPLATE')
        return html

    helper.page = page
    original_record = helper.record

    def record(status, **fields):
        if status == 'ready':
            fields['sftp_adapter_sha256'] = SFTP.ADAPTER_SHA
        original_record(status, **fields)

    helper.record = record
    call = '\nbody = collect(' + repr(challenge) + ')\n'
    if resume:
        call += "body['partial'] = partial_state(*" + repr(resume) + ")\n"
    script = P.read(Path(probe.__file__)) + (call + 'print(json.dumps(body), flush=True)\n').encode()
    helper.SCRIPT = session / 'commands' / (PROBE_NAME + '.py')
    helper.SCRIPT_SHA = P.sha(script)
    with helper.SCRIPT.open('xb') as out:
        out.write(script)
    cd.save(session / 'approved-actions.json', {
        PROBE_NAME: dict(file=helper.SCRIPT.name, sha256=helper.SCRIPT_SHA, read_only=True)})
    helper.preflight = lambda client: helper.action(client, PROBE_NAME)
    helper.page()


def sign_in(helper):
    # 服务仅在本机认证阶段存在。关闭监听后继续复用已认证客户端。
    with helper.ThreadingHTTPServer(('127.0.0.1', 0), helper.Handler) as server:
        server.timeout = 0.5
        helper.ORIGIN = 'http://127.0.0.1:' + str(server.server_port)
        helper.record('awaiting_login')
        require(webbrowser.open(helper.ORIGIN + '/' + helper.NONCE), 'LOGIN_PAGE_UNAVAILABLE')
        deadline = time.monotonic() + helper.LOGIN_WINDOW_SECONDS
        while time.monotonic() < deadline:
            require(not (helper.ROOT / 'STOP-SERVER-SESSION').exists(), 'SESSION_STOPPED')
            if helper.BUSY:
                time.sleep(0.1)
                continue
            if helper.STATUS == 'ready':
                require(helper.client_alive(helper.CLIENT), 'SESSION_LOST')
                return
            require(helper.CLIENT is None and helper.ATTEMPTS < 5, 'LOGIN_OR_PROBE_FAILED')
            server.handle_request()
        raise TimeoutError('LOGIN_EXPIRED')


def capture(helper, folder, challenge, started, previous=None, mode='sftp'):
    records = list(helper.ROOT.glob(PROBE_NAME + '-*.json'))
    require(len(records) == 1, 'BASELINE_COUNT')
    data = P.document(records[0], 32768)
    require(data['action'] == PROBE_NAME and data['script_sha256'] == helper.SCRIPT_SHA
            and data['exit_code'] == 0 and data['read_only'] is True
            and started <= data['received_at'] <= time.time(), 'BASELINE_RECEIPT')
    body = data['result']
    if mode == 'resume':
        cd.recovery.verify_prefix(folder, previous, body.pop('partial'))
    plan = build_plan(folder, body, challenge, started)
    if previous is None:
        cd.save(folder / 'plan.json', plan)
    else:
        require(dict(plan, baseline_at=previous['baseline_at']) == previous, 'RECOVERY_BASELINE_DRIFT')
        plan, _ = cli.input_plan(folder, folder / 'plan.json', 'deploy')
        require(plan == previous, 'RECOVERY_PLAN_CHANGED')
    return plan, data['result']['nginx']


def dispatch(helper, action, script):
    session = helper.ROOT
    name = action['name']
    approved = P.document(session / 'approved-actions.json', 65536)
    require(approved.get(name) == dict(file=action['file'], sha256=action['sha256'], read_only=action['read_only'])
            and P.sha(script) == action['sha256'], 'UNAPPROVED_ACTION')
    if action['kind'] != 'stream':
        return helper.action(helper.CLIENT, name)
    require(not action['read_only'], 'STREAM_WRITE_REQUIRED')
    info = SFTP.request(script, name, action['sha256'])
    try:
        raw, code = SFTP.run_reviewed(helper.CLIENT, name, script, action['sha256'])
        body = json.loads(raw)
    except Exception as error:
        ssh_error = getattr(getattr(helper, 'paramiko', None), 'SSHException', EOFError)
        if not (isinstance(error, (ConnectionError, EOFError, TimeoutError, ssh_error))
                or isinstance(error, ValueError) and str(error) == 'STREAM_DEADLINE'
                or isinstance(error, OSError) and not helper.client_alive(helper.CLIENT)):
            raise
        # 这里只记录本地通道中断，远端是否有可续传的文件由下一次只读探测决定。
        reason = 'STREAM_DEADLINE' if isinstance(error, ValueError) else 'STREAM_CONNECTION_LOST'
        code, body = 1, dict(job_id=info['job_id'], plan_sha256=info['plan_sha256'], read_only=False,
                             status='ACTION_FAILED', code=reason)
    require(body['job_id'] == action['job_id'] and body['read_only'] is False, 'STREAM_JOB_MISMATCH')
    cd.save(session / (name + '-' + str(time.time_ns()) + '.json'),
            dict(action=name, exit_code=code, read_only=False, script_sha256=action['sha256'],
                 received_at=time.time(), result=body))
    return code


def serve_jobs(helper, folder, plan, manifest, approval):
    session = helper.ROOT
    for action in manifest['actions']:
        path = session / 'jobs' / action['job_id']
        while True:
            require(time.time() < plan['baseline_at'] + MAX_AGE and helper.client_alive(helper.CLIENT)
                    and not (session / 'STOP-SERVER-SESSION').exists(), 'SESSION_STOPPED')
            if path.exists():
                break
            time.sleep(0.2)
        code = 1
        try:
            require(P.document(folder / 'authorization.json') == approval, 'APPROVAL_MISMATCH')
            require(P.document(path) == {'action': action['name']}, 'JOB_ACTION_MISMATCH')
            data = P.read(session / 'commands' / action['file'], 260000)
            code = dispatch(helper, action, data)
        finally:
            cd.save(session / 'job-results' / action['job_id'], dict(action=action['name'], exit_code=code))
        require(code == 0, 'ACTION_FAILED')


def login(folder, opts):
    root = cd.RUNS / opts.run
    prepared(root)
    previous, mode, resume = None, 'sftp', None
    if folder != root:
        mode, previous = cd.recovery.previous(root, opts.recover_from)
        if mode == 'resume':
            resume = (previous['stage_dir'], previous['release_name'], previous['tarball_sha256'],
                      previous['tarball_bytes'], cd.digest(root / 'plan.json'))
    require(not (folder / 'plan.json').exists() and not (folder / 'reviewed').exists(), 'EXISTING_PLAN')
    helper = load_helper(opts.helper, opts.helper_sha)
    session = folder / 'session'
    session.mkdir()
    for sub in ('commands', 'jobs', 'job-results'):
        (session / sub).mkdir()
    challenge = secrets.token_hex(32)
    try:
        configure(helper, session, challenge, resume)
        started = time.time()
        sign_in(helper)
        plan, features = capture(helper, root, challenge, started, previous, mode)
        render = argparse.Namespace(action='render', run=opts.run, plan=root / 'plan.json', transport=mode,
                                    attempt_id=getattr(opts, 'attempt_id', 'initial'))
        report = cd.run(render)
        manifest = cli.verify_bundle(root, render.plan, 'deploy', folder / 'reviewed', mode)
        approval = dict(sha256=report['sha256'], manifest_sha256=report['manifest_sha256'])
        require(cd.digest(folder / 'reviewed/manifest.json') == approval['manifest_sha256'], 'MANIFEST_CHANGED')
        if previous:
            old = cd.recovery.attempt(root, opts.recover_from)
            cd.save(old / 'successor.json', dict(attempt=opts.attempt_id, manifest_sha256=approval['manifest_sha256']))
        print(json.dumps(dict(report, attempt=render.attempt_id, transport=mode, nginx=features, previous=plan['old_release'], target=plan['release_name'],
                              expires_at=plan['baseline_at'] + MAX_AGE)), flush=True)
        serve_jobs(helper, folder, plan, manifest, approval)
        return {'status': 'SESSION_ACTIONS_FINISHED'}
    finally:
        try:
            (session / 'STOP-SERVER-SESSION').touch(exist_ok=True)
        finally:
            if helper.CLIENT is not None:
                helper.CLIENT.close()
        helper.record('closed', authenticated=False)
        require(cd.recovery.closed(session), 'SESSION_CLOSE_FAILED')
