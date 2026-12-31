"""前台监听 main，默认只读。显式授权指定 SHA 可启动一次候选准备，不切换服务。"""
import argparse
import hashlib
import importlib.util
import json
import re
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

import delivery as cd

spec = importlib.util.spec_from_file_location('yia_watch_ci', cd.ROOT / 'tools/engineering/watch_ci.py')
ci = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ci)
require = cd.require
WORKFLOW = ci.WORKFLOW
LIMIT = 8 << 20


class GitHub:
    def __init__(self, repo, public):
        require(repo.lower() == ci.REPOSITORY.lower(), 'UNTRUSTED_REPOSITORY')
        self.repo, self.public = repo, public

    def __call__(self, path):
        endpoint = f'repos/{self.repo}/{path}'
        if self.public:
            request = urllib.request.Request('https://api.github.com/' + endpoint,
                                             headers={'Accept': 'application/vnd.github+json'})
            with urllib.request.urlopen(request, timeout=20) as response:
                require(response.geturl() == request.full_url, 'UNEXPECTED_REDIRECT')
                raw = response.read(LIMIT + 1)
        else:
            raw = subprocess.check_output(['gh', 'api', '--hostname', 'github.com', endpoint],
                                          timeout=30, stderr=subprocess.PIPE)
        require(len(raw) <= LIMIT, 'RESPONSE_LIMIT')
        return json.loads(raw)


def main_sha(api):
    ref = api('git/ref/heads/main')
    sha = ref['object']['sha']
    require(ref['ref'] == 'refs/heads/main' and ref['object']['type'] == 'commit'
            and re.fullmatch(cd.SHA, sha), 'INVALID_MAIN')
    return sha


def latest(api, head):
    require(re.fullmatch(cd.SHA, head), 'INVALID_HEAD')
    response = api('actions/workflows/release-guards.yml/runs?branch=main&event=push&head_sha=' + head)
    runs = response['workflow_runs']
    if not runs:
        return None
    require(len(runs) == response['total_count'] == 1, 'AMBIGUOUS_RUN')
    run = runs[0]
    require(run['head_sha'] == head and run['event'] == 'push' and run['head_branch'] == 'main'
            and run['path'] == WORKFLOW and run['name'] == 'Release safeguards'
            and run['repository']['full_name'].lower() == api.repo.lower()
            and type(run['id']) is int and run['id'] > 0
            and type(run['run_attempt']) is int and run['run_attempt'] > 0, 'RUN_IDENTITY')
    return run


def checks(api, run, evidence=None):
    run_id, attempt = run['id'], run['run_attempt']
    if run['status'] != 'completed':
        return 'pending'
    jobs = ci.verified_jobs(api, run)
    if evidence is not None:
        evidence.extend(jobs)
    snapshot = dict(databaseId=run_id, headSha=run['head_sha'], workflowName=run['name'],
                    attempt=attempt, status=run['status'], conclusion=run['conclusion'], jobs=jobs)
    return ci.classify(snapshot, run_id, run['head_sha'], attempt)['state']


def impact(api, base, head):
    diff = api(f'compare/{base}...{head}?per_page=1')
    files = diff.get('files', [])
    if (diff['status'] != 'ahead' or diff['merge_base_commit']['sha'] != base or not files
            or len(files) >= 300):
        return 'manual_review'
    names = {f['filename'] for f in files} | {f['previous_filename'] for f in files if f['status'] == 'renamed'}
    groups = {cd.classify(path) for path in names}
    if 'manual_review' in groups:
        return 'manual_review'
    return 'candidate' if 'application' in groups else 'no_deployment'


def poll(api, base, out):
    require(re.fullmatch(cd.SHA, base), 'FULL_BASE_SHA_REQUIRED')
    head = main_sha(api)
    event = dict(repo=api.repo, base=base, head=head)
    if head == base:
        return dict(event, decision='up_to_date')
    run = latest(api, head)
    if not run or run['status'] != 'completed':
        return dict(event, decision='pending')
    event.update(ci_run=run['id'], attempt=run['run_attempt'])
    key = hashlib.sha256(json.dumps(event, sort_keys=True).encode()).hexdigest()
    target = out / (key + '.json')
    for path in (out.parent.parent, out.parent, out):
        if path.exists():
            require(path.is_dir() and path.resolve() == path, 'UNSAFE_EVENT_PATH')
    if target.exists():
        require(target.resolve() == target and target.stat().st_size <= 4096, 'UNSAFE_EVENT')
        prior = json.loads(target.read_bytes())
        require(all(prior[k] == v for k, v in event.items()), 'EVENT_MISMATCH')
        return prior
    verdict = checks(api, run)
    decision = impact(api, base, head) if verdict == 'success' else 'ci_blocked'
    require(main_sha(api) == head, 'MAIN_CHANGED')
    report = dict(event, checks=verdict, decision=decision)
    out.mkdir(parents=True, exist_ok=True)
    cd.save(target, report)
    return report


def trigger(event, opts):
    # 一次性授权只针对已指明的提交。监听器不检出新代码，也不自动切换分支。
    if event['head'] == opts.base and event['decision'] == 'up_to_date':
        return None
    require(event['head'] == opts.prepare_head, 'UNAPPROVED_MAIN')
    if event['decision'] == 'pending':
        return None
    require(event['decision'] == 'candidate' and event.get('checks') == 'success'
            and opts.publish_cdn and opts.module_cache, 'NOT_AUTHORIZED_CANDIDATE')
    job = argparse.Namespace(action='prepare', run=opts.run, base=opts.base, repo=opts.repo, public=opts.public,
                             expected_head=opts.prepare_head, ci_run=event['ci_run'], attempt=event['attempt'],
                             module_cache=opts.module_cache, publish_cdn=True)
    return cd.run(job)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--repo', required=True)
    parser.add_argument('--base', required=True)
    parser.add_argument('--public', action='store_true', help='仅公开仓库，匿名读取 GitHub API')
    parser.add_argument('--watch', action='store_true')
    parser.add_argument('--interval', type=int, default=300)
    parser.add_argument('--prepare-head', help='只允许指定完整 SHA 的一次候选构建和静态上传')
    parser.add_argument('--publish-cdn', action='store_true')
    parser.add_argument('--module-cache', type=Path)
    parser.add_argument('--run')
    args = parser.parse_args()
    prep = [args.prepare_head, args.publish_cdn, args.module_cache, args.run]
    require(not any(prep) or (all(prep) and re.fullmatch(cd.SHA, args.prepare_head)), 'PARTIAL_APPROVAL')
    api = GitHub(args.repo, args.public)
    require((180 if args.public else 30) <= args.interval <= 3600, 'INTERVAL_RANGE')
    previous = None
    while True:
        event = poll(api, args.base, cd.RUNS / 'events')
        if event != previous:
            print(json.dumps(event), flush=True)
            previous = event
        if args.prepare_head:
            receipt = trigger(event, args)
            if receipt:
                print(json.dumps(receipt), flush=True)
                return 0
        if not args.watch:
            if event['decision'] == 'ci_blocked':
                return 1
            return 2 if event['decision'] == 'pending' or args.prepare_head else 0
        time.sleep(args.interval)


if __name__ == '__main__':
    try:
        raise SystemExit(main())
    except Exception as error:
        print(json.dumps({'decision': 'unconfirmed', 'error': type(error).__name__}), file=sys.stderr)
        raise SystemExit(2)
