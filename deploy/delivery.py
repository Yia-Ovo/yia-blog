"""受控交付。默认只分析变更，每个外部动作均需显式选择。"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

import delivery_evidence as evidence
import delivery_recovery as recovery

P = evidence.P

ROOT = Path(__file__).resolve().parents[1]
RUNS = ROOT / '.review-commit-prep' / 'delivery'
SHA = r'[0-9a-f]{40}'


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def git(*args):
    return subprocess.check_output(['git', '--no-optional-locks', *args], cwd=ROOT,
                                   stderr=subprocess.PIPE, timeout=30).decode('utf8', 'replace').strip('\n')


def classify(path):
    if path.startswith(('blog-server/migrations/', 'blog-server/config/', 'quote-service/',
                        'deploy/ubuntu/', 'blog-server/tools/', 'tools/project-link/')):
        return 'manual_review'
    if path.startswith(('blog-web/', 'blog-server/')):
        return 'application'
    if path.startswith(('.github/', '.githooks/', 'tools/engineering/', 'tools/ci/', 'tools/repo-guard/')):
        return 'engineering'
    if path.startswith('deploy/') and path.count('/') == 1 and path.endswith(('.py', '.mjs', '.ps1', '.md')):
        return 'engineering'
    if '/' not in path and (path.endswith('.md') or path in ('.gitignore', '.gitattributes', 'LICENSE')):
        return 'engineering'
    return 'manual_review'


def inspect_changes(base):
    head = git('rev-parse', 'HEAD')
    require(re.fullmatch(SHA, base), 'FULL_BASE_SHA_REQUIRED')
    git('merge-base', '--is-ancestor', base, head)
    # 禁止折叠重命名，确保移出应用目录也属于应用改动。
    committed = git('diff', '--no-renames', '--name-only', '-z', base, head)
    # 分开读取索引和工作区，避免暂存后又手动改回原文时差异相互抵消。
    staged = git('diff', '--cached', '--no-renames', '--name-only', '-z', head)
    pending = staged + git('diff', '--no-renames', '--name-only', '-z')
    extra = git('ls-files', '--others', '--exclude-standard', '-z')
    groups = {}
    for path in set((committed + pending + extra).split('\0')) - {''}:
        category = classify(path)
        groups[category] = groups.get(category, 0) + 1
    decision = ('manual_review' if 'manual_review' in groups else
                'candidate' if 'application' in groups else 'no_deployment')
    return {'base': base, 'head': head, 'dirty': bool(pending or extra), 'changes': groups, 'decision': decision}


def digest(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def save(path, data):
    with path.open('x', encoding='utf8') as target:
        json.dump(data, target, indent=2, sort_keys=True)


def clean(state):
    require(not state['dirty'] and state['decision'] == 'candidate', 'NOT_CLEAN_APPLICATION_CHANGE')
    require(git('branch', '--show-current') == 'main', 'MAIN_REQUIRED')
    require(inspect_changes(state['base']) == state, 'SOURCE_CHANGED')


def command(folder, name, args):
    with (folder / (name + '.log')).open('xb') as log:
        subprocess.run([str(x) for x in args], cwd=ROOT, check=True, stdout=log,
                       env={**os.environ, 'POWERSHELL_TELEMETRY_OPTOUT': '1'},
                       stderr=subprocess.STDOUT, timeout=3600)


def verify_ci(folder, state, opts, receipt='ci.json'):
    import delivery_watch as watch
    require(opts.repo.lower() == watch.ci.REPOSITORY.lower(), 'UNTRUSTED_REPOSITORY')
    api = watch.GitHub(opts.repo, getattr(opts, 'public', False))
    require(watch.main_sha(api) == state['head'], 'MAIN_RUN_MISMATCH')
    run = watch.latest(api, state['head'])
    require(run and (opts.ci_run is None or (opts.ci_run, opts.attempt) == (run['id'], run['run_attempt'])),
            'MAIN_RUN_MISMATCH')
    jobs = []
    require(watch.checks(api, run, jobs) == 'success', 'CI_UNCONFIRMED')
    current = watch.latest(api, state['head'])
    require(current and all(current[k] == run[k] for k in ('id', 'run_attempt', 'status', 'conclusion'))
            and watch.main_sha(api) == state['head'], 'CI_UNCONFIRMED')
    opts.ci_run, opts.attempt = run['id'], run['run_attempt']
    proof = dict(repo=opts.repo, head=state['head'], run=opts.ci_run, attempt=opts.attempt,
                 workflow=run['path'], event=run['event'], branch=run['head_branch'], jobs=jobs)
    if receipt != 'ci.json':
        require(P.document(folder / 'ci.json') == proof, 'CI_JOBS_CHANGED')
    save(folder / receipt, proof)


def fixed_origin(log):
    matches = set(re.findall(rb'https://[a-f0-9]{8}\.yia-static-pilot\.pages\.dev(?=[/\s]|$)', log))
    require(len(matches) == 1, 'UNIQUE_CDN_ORIGIN_REQUIRED')
    return matches.pop().decode()


def prepare(folder, state, opts):
    require(opts.publish_cdn, 'EXPLICIT_CDN_UPLOAD_REQUIRED')
    require(opts.module_cache.is_absolute() and opts.module_cache.is_dir(), 'MODULE_CACHE_REQUIRED')
    clean(state)
    verify_ci(folder, state, opts)
    ci_sha = digest(folder / 'ci.json')
    candidate = folder / 'candidate'
    manifest = candidate / 'cdn-manifest.json'
    receipt = folder / 'cdn-acceptance.json'
    clean(state)
    command(folder, 'candidate', ['node', 'deploy/build_frontend_candidate.mjs', '--output-dir', candidate,
                                  '--public-cdn-origin', 'https://yia-static-pilot.pages.dev'])
    clean(state)
    snapshot, files, pinned = evidence.freeze_upload(candidate)
    # 构建期间可能发生合并或重跑。上传前重新核验首次绑定的运行和全部检查。
    verify_ci(folder, state, opts, 'ci-before-upload.json')
    clean(state)
    require(digest(folder / 'ci.json') == ci_sha, 'CI_RECEIPT_CHANGED')
    evidence.verify_snapshot(candidate / 'cdn-upload', files)
    require(digest(candidate / 'build-proof.json') == pinned['frontend_build_proof_sha256']
            and digest(manifest) == pinned['frontend_cdn_manifest_sha256'], 'CANDIDATE_CHANGED')
    evidence.verify_snapshot(snapshot, files)
    command(folder, 'upload', ['npx.cmd', '-y', 'wrangler@4.173.1', 'pages', 'deploy', snapshot,
                               '--project-name=yia-static-pilot', '--branch=release-' + state['head'][:12],
                               '--commit-dirty=true'])
    evidence.verify_snapshot(snapshot, files)
    origin = fixed_origin((folder / 'upload.log').read_bytes())
    command(folder, 'cdn', [sys.executable, '-B', 'deploy/verify_cdn_acceptance.py', '--manifest', manifest,
                            '--upload-dir', snapshot, '--origin', origin, '--output', receipt])
    pinned['frontend_cdn_acceptance_sha256'] = digest(receipt)
    require(evidence.bindings(folder) == pinned, 'CANDIDATE_CHANGED')
    clean(state)
    releases = folder / 'releases'
    command(folder, 'package', ['pwsh', '-NoProfile', '-NonInteractive', '-File', 'deploy/build-release.ps1',
                                '-FrontendBuildDir', candidate / 'frontend', '-FrontendBuildProof',
                                candidate / 'build-proof.json', '-CdnManifest', manifest, '-CdnAcceptance', receipt,
                                '-PublicCdnOrigin', origin, '-BackendModuleCache', opts.module_cache,
                                '-OutputRoot', releases])
    clean(state)
    archives = list(releases.glob('*.tar.gz'))
    require(len(archives) == 1, 'ONE_ARCHIVE_REQUIRED')
    archive = archives[0]
    sha = digest(archive)
    require(Path(str(archive) + '.sha256').read_text(encoding='utf-8-sig').strip() == sha + '  ' + archive.name,
            'ARCHIVE_CHANGED')
    record = dict(status='AWAITING_REVIEW', archive=archive.name, sha256=sha, origin=origin,
                  source=state, repo=opts.repo, ci_run=opts.ci_run, attempt=opts.attempt,
                  candidate=pinned, ci_sha256=ci_sha)
    evidence.verify_archive(folder, record)
    notes = git('log', '--format=%h %s', state['base'] + '..' + state['head'])
    with (folder / 'release-notes.txt').open('x', encoding='utf8') as out:
        out.write(notes + '\n')
    return record


def reviewed(folder, opts):
    record = P.document(folder / 'prepare.json')
    require(record['status'] == 'AWAITING_REVIEW' and re.fullmatch(
        r'yia-blog-[0-9]{8}-[0-9]{6}-linux-amd64\.tar\.gz', record['archive']), 'BAD_RECEIPT')
    clean(record['source'])
    archive = folder / 'releases' / record['archive']
    require(archive.resolve() == archive and archive.is_file() and archive.stat().st_nlink == 1, 'ARCHIVE_PATH')
    require(digest(archive) == record['sha256'], 'ARCHIVE_CHANGED')
    evidence.verify_archive(folder, record)
    plan = P.document(opts.plan)
    require(Path(plan['tarball_path']) == archive and plan['tarball_sha256'] == record['sha256'],
            'PLAN_ARCHIVE_MISMATCH')
    return record


def deployment(root, folder, opts):
    bundle = folder / 'reviewed'
    args = [sys.executable, '-B', 'deploy/deployment_cli.py', 'deploy', '--run-dir', root]
    if opts.action == 'render':
        record = reviewed(root, opts)
        command(folder, 'bundle', args + ['--plan', opts.plan, '--transport', opts.transport, '--output-dir', bundle])
        return {'status': 'REVIEW_BUNDLE', 'sha256': record['sha256'],
                'manifest_sha256': digest(bundle / 'manifest.json')}

    owned = folder / 'session'
    managed = (folder / 'login-started.json').is_file() and owned.is_dir()
    try:
        require((opts.plan is None) == (opts.session is None), 'PLAN_AND_SESSION_REQUIRED_TOGETHER')
        if managed:
            require(opts.session is None or (opts.session == owned and opts.plan == root / 'plan.json'),
                    'MANAGED_SESSION_REQUIRED')
            opts.plan, opts.session = root / 'plan.json', owned
            opts.transport = P.document(bundle / 'manifest.json')['transport']
            require(opts.transport in ('sftp', 'resume'), 'INVALID_SESSION_MODE')
        else:
            require(folder == root and opts.session is not None, 'SESSION_REQUIRED')
        record = reviewed(root, opts)
        require(opts.browser and opts.browser.is_absolute() and opts.browser.is_file()
                and opts.playwright and opts.playwright.is_absolute() and opts.playwright.exists(),
                'LIVE_RUNTIME_REQUIRED')
        approval = dict(sha256=opts.approve_sha, manifest_sha256=opts.approve_manifest)
        render = P.document(folder / 'render.json')
        require(opts.approve_sha == record['sha256'] and opts.approve_manifest == digest(bundle / 'manifest.json')
                and all(render[key] == value for key, value in approval.items()), 'APPROVAL_MISMATCH')
        require(digest(bundle / 'source-plan.json') == digest(opts.plan), 'PLAN_CHANGED')
        evidence.cli.verify_bundle(root, opts.plan, 'deploy', bundle, opts.transport)
        evidence.cli.TRANSPORT.session_ready(opts.session, write=True)
        require(not (opts.session / 'STOP-SERVER-SESSION').exists() and not (bundle / 'execution.json').exists()
                and not (folder / 'authorization.json').exists(), 'INACTIVE_SESSION')
        save(folder / 'execute-started.json', {'started': time.time()})
        save(folder / 'authorization.json', approval)
        command(folder, 'execute', args + ['--plan', opts.plan, '--transport', opts.transport,
                                           '--execute', '--bundle-dir', bundle, '--session-dir', opts.session])
        result = P.document(bundle / 'execution.json', 4 << 20)
        require(result['passed'] is True and result['results'][-1]['status'] == 'RELEASE_ACTIVATED',
                'ACTIVATION_UNCONFIRMED')
        save(folder / 'activated.json', {'status': 'RELEASE_ACTIVATED', 'sha256': record['sha256']})
    except Exception as error:
        if not (folder / 'execute-started.json').exists():
            recovery.reject(folder, error)
        raise
    finally:
        if managed:
            recovery.stop(owned)
    entry = root / 'releases' / (record['archive'][:-7] + '-entry')
    command(folder, 'live', ['node', 'deploy/check_release_live.mjs', '--entry-dir', entry, '--output-dir',
                             folder / 'live', '--pairs', '3', '--max-fcp-ms', '5000', '--max-lcp-ms', '8000',
                             '--playwright-module', opts.playwright, '--browser-executable', opts.browser])
    live = P.document(folder / 'live/report.json', 32 << 20)
    require(all(live.get(k) is True for k in ('passed', 'measurements_valid', 'cacheReuseVerified',
                                              'budget_assessed', 'budget_passed')), 'LIVE_UNCONFIRMED')
    return {'status': 'LIVE_VERIFIED', 'sha256': record['sha256']}


def run(opts):
    if opts.action == 'inspect':
        return inspect_changes(opts.base or git('rev-parse', 'HEAD'))
    require(re.fullmatch(r'[a-z0-9][a-z0-9-]{0,47}', opts.run), 'INVALID_RUN')
    folder = RUNS / opts.run
    for path in (RUNS.parent, RUNS, folder):
        if path.exists():
            require(path.resolve() == path and path.is_dir(), 'UNSAFE_RUN_PATH')
    if opts.action == 'prepare':
        folder.mkdir(parents=True, exist_ok=False)
    else:
        require(folder.is_dir(), 'MISSING_RUN')
    step = opts.action
    root = folder
    name = getattr(opts, 'attempt_id', 'initial')
    if step == 'login':
        require(bool(getattr(opts, 'recover_from', None)) == (name != 'initial'), 'RECOVERY_PAIR_REQUIRED')
    folder = recovery.attempt(root, name, create=step == 'login' and name != 'initial')
    if step == 'execute':
        with recovery.exclusive(folder):
            try:
                report = deployment(root, folder, opts)
            except Exception as error:
                if (folder / 'execute-started.json').exists():
                    save(folder / 'execute-failed.json', {'error': type(error).__name__,
                         'activated_receipt': (folder / 'activated.json').exists(), 'automatic_retry': False})
                raise
            save(folder / 'execute.json', report)
            return report
    save(folder / (step + '-started.json'), {'started': time.time()})
    try:
        if step == 'prepare':
            state = inspect_changes(opts.base)
            if getattr(opts, 'expected_head', None):
                require(opts.expected_head == state['head'], 'MAIN_CHANGED')
            report = prepare(folder, state, opts)
        elif step == 'login':
            from delivery_session import login
            report = login(folder, opts)
        else:
            report = deployment(root, folder, opts)
    except Exception as error:
        save(folder / (step + '-failed.json'), {'error': type(error).__name__,
             'activated_receipt': (folder / 'activated.json').exists(), 'automatic_retry': False})
        raise
    save(folder / (step + '.json'), report)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='action', required=True)
    commands.add_parser('inspect').add_argument('--base')
    build = commands.add_parser('prepare')
    build.add_argument('--base', required=True)
    build.add_argument('--repo', required=True)
    build.add_argument('--ci-run', type=int)
    build.add_argument('--public', action='store_true', help='仅对公开仓库使用匿名 API')
    build.add_argument('--attempt', type=int, default=1)
    build.add_argument('--module-cache', type=Path, required=True)
    build.add_argument('--publish-cdn', action='store_true', required=True)
    render = commands.add_parser('render')
    execute = commands.add_parser('execute')
    login = commands.add_parser('login')
    login.add_argument('--recover-from')
    for sub in (login, execute):
        sub.add_argument('--attempt-id', default='initial')
    login.add_argument('--helper', type=Path)
    login.add_argument('--helper-sha')
    for sub in (build, render, execute, login):
        sub.add_argument('--run', required=True)
    for sub in (render, execute):
        sub.add_argument('--plan', type=Path, required=sub is render)
        sub.add_argument('--transport', choices=['queue', 'sftp'], default='queue')
    execute.add_argument('--approve-sha')
    execute.add_argument('--approve-manifest')
    execute.add_argument('--playwright', type=Path)
    execute.add_argument('--browser', type=Path)
    execute.add_argument('--session', type=Path)
    print(json.dumps(run(parser.parse_args()), indent=2))


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        code = str(error) if isinstance(error, ValueError) and re.fullmatch('[A-Z_]+', str(error)) else type(error).__name__
        print(json.dumps({'status': 'UNCONFIRMED', 'reason': code}), file=sys.stderr)
        raise SystemExit(1)
