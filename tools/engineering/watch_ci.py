"""只读监控指定 GitHub Actions run，支持 gh 快照离线回放。"""
import argparse
import json
from pathlib import Path
import re
import subprocess
import time

CHECKS = (
    'Release contract (ubuntu-latest)', 'Release contract (windows-latest)',
    'Frontend build', 'Backend test and build', 'Repository structure guard and codex-sync tests',
    'Project-link CLI test and build', 'Windows native IPC and launcher contracts',
    'Quote service isolated tests', 'Nginx isolated rate-limit integration',
)
REPOSITORY = 'Yia-Ovo/yia-blog'
WORKFLOW = '.github/workflows/release-guards.yml'
ACTIONS_APP = 15368


def verified_jobs(api, run):
    """从本次 attempt 和 GitHub Checks 两个接口交叉核对，回执不包含原始响应。"""
    run_id, attempt, head = run['id'], run['run_attempt'], run['head_sha']
    if (run['repository']['full_name'].lower() != REPOSITORY.lower() or run['path'] != WORKFLOW
            or run['name'] != 'Release safeguards' or type(run_id) is not int or run_id < 1
            or type(attempt) is not int or attempt < 1 or not re.fullmatch('[0-9a-f]{40}', head)):
        raise ValueError('RUN_IDENTITY')
    page = api(f'actions/runs/{run_id}/attempts/{attempt}/jobs?per_page=100')
    jobs = page['jobs']
    if not isinstance(jobs, list) or len(jobs) != page['total_count'] or len(jobs) > 100:
        raise ValueError('JOB_COUNT')
    result, seen = [], set()
    for job in jobs:
        key = job.get('id')
        if (type(key) is not int or key <= 0 or key in seen or job.get('run_id') != run_id
                or type(job.get('run_attempt')) is not int or job['run_attempt'] != attempt
                or job.get('head_sha') != head or job.get('workflow_name') != run['name']
                or job.get('check_run_url', '').lower() !=
                f'https://api.github.com/repos/{REPOSITORY}/check-runs/{key}'.lower()):
            raise ValueError('JOB_IDENTITY')
        seen.add(key)
        check = api(f'check-runs/{key}')
        if (check['app']['id'] != ACTIONS_APP or check['id'] != key or check['head_sha'] != head
                or any(check[field] != job[field] for field in ('name', 'status', 'conclusion'))):
            raise ValueError('CHECK_SOURCE_MISMATCH')
        result.append(dict(id=key, name=job['name'], run_id=run_id, run_attempt=attempt, head_sha=head,
                           app_id=ACTIONS_APP, status=job['status'], conclusion=job['conclusion']))
    return sorted(result, key=lambda row: row['name'])


def classify(run, run_id, sha, attempt):
    if (run.get('databaseId'), run.get('headSha'), run.get('attempt'), run.get('workflowName')) != (
            run_id, sha, attempt, 'Release safeguards'):
        return {'state': 'identity_mismatch'}
    jobs = run.get('jobs')
    if not isinstance(jobs, list) or any(not isinstance(job, dict) for job in jobs):
        return {'state': 'invalid_response'}
    names = [job.get('name') for job in jobs]
    if any(name not in CHECKS for name in names) or len(names) != len(set(names)):
        return {'state': 'unexpected_checks'}
    missing = sorted(set(CHECKS) - set(names))
    passed, pending, failures = [], [], {}
    for job in jobs:
        name = job['name']
        result = job.get('conclusion')
        if job.get('status') != 'completed':
            pending.append(name)
        elif result == 'success':
            passed.append(name)
        else:
            failures[name] = result if result in ('failure', 'cancelled', 'timed_out', 'skipped',
                                                   'action_required', 'neutral', 'startup_failure', 'stale') else 'other'
    status = run.get('status')
    outcome = run.get('conclusion')
    if failures:
        state = 'check_failed'
    elif status in ('queued', 'requested', 'waiting', 'pending', 'in_progress'):
        state = status
    elif status != 'completed':
        state = 'invalid_response'
    elif outcome != 'success':
        state = outcome if outcome in ('cancelled', 'timed_out', 'action_required') else 'run_failed'
    elif missing or pending:
        state = 'incomplete'
    else:
        state = 'success'
    return {'state': state, 'passed': len(passed), 'missing': missing, 'pending': sorted(pending), 'failed': failures}


def pull_identity(api, run, expected):
    if run['event'] != 'pull_request':
        if expected is not None or run['event'] != 'push':
            raise ValueError('UNEXPECTED_EVENT')
        return None
    refs = run['pull_requests']
    if len(refs) != 1:
        raise ValueError('PR_BINDING_REQUIRED')
    number = refs[0]['number']
    if type(number) is not int or number < 1 or expected is not None and expected != number:
        raise ValueError('PR_NUMBER')
    pr = api(f'pulls/{number}')
    head = pr['head']['sha']
    if (pr['number'] != number or pr['base']['repo']['full_name'].lower() != REPOSITORY.lower()
            or pr['base']['ref'] != 'main' or not re.fullmatch('[0-9a-f]{40}', head)
            or refs[0]['head']['sha'] != head or run['head_sha'] not in (head, pr['merge_commit_sha'])):
        raise ValueError('PR_HEAD_CHANGED')
    return dict(number=number, head_sha=head, checked_sha=run['head_sha'],
                checked_ref='head' if run['head_sha'] == head else 'merge')


def fetch(repo, run_id, timeout, pr=None):
    if repo.lower() != REPOSITORY.lower():
        return None, 'untrusted_repository'
    deadline = time.monotonic() + timeout

    def api(path):
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            raise subprocess.TimeoutExpired('gh', timeout)
        proc = subprocess.run(['gh', 'api', '--hostname', 'github.com', f'repos/{REPOSITORY}/{path}'],
                              capture_output=True, timeout=remaining)
        if proc.returncode:
            raise subprocess.CalledProcessError(proc.returncode, 'gh', stderr=proc.stderr)
        return json.loads(proc.stdout)

    try:
        run = api(f'actions/runs/{run_id}')
        if run['id'] != run_id or run['repository']['full_name'].lower() != REPOSITORY.lower() or run['path'] != WORKFLOW:
            raise ValueError('RUN_IDENTITY')
        rows = verified_jobs(api, run) if run['status'] == 'completed' else []
        identity = None
        if rows:
            current = api(f'actions/runs/{run_id}')
            if any(current[k] != run[k] for k in ('id', 'run_attempt', 'head_sha', 'status', 'conclusion')):
                return None, 'run_changed'
            if current['event'] != run['event'] or current['path'] != WORKFLOW:
                return None, 'run_changed'
            identity = pull_identity(api, current, pr)
        return dict(databaseId=run['id'], headSha=run['head_sha'], workflowName=run['name'],
                    attempt=run['run_attempt'], status=run['status'], conclusion=run['conclusion'],
                    jobs=rows, pull_request=identity, event=run['event'], workflow=run['path'], repo=REPOSITORY), None
    except FileNotFoundError:
        return None, 'gh_missing'
    except subprocess.TimeoutExpired:
        return None, 'request_timeout'
    except (ValueError, KeyError, TypeError, AttributeError):
        return None, 'invalid_response'
    except subprocess.CalledProcessError as error:
        detail = error.stderr.lower()
        for key, matches in (
            ('rate_limited', (b'rate limit', b'429')),
            ('auth_required', (b'401', b'403', b'gh auth', b'authentication')),
            ('not_found', (b'404', b'not found')),
            ('network', (b'timeout', b'connection', b'resolve host', b'network')),
        ):
            if any(part in detail for part in matches):
                return None, key
        return None, 'gh_failed'


def monitor(fetch_run, run_id, sha, attempt, duration, interval):
    deadline = time.monotonic() + duration
    previous = None
    while True:
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            print('{"state":"monitor_timeout"}', flush=True)
            return 2
        run, error = fetch_run(min(remaining, 30))
        if error or not isinstance(run, dict):
            print(json.dumps({'state': error or 'invalid_response'}), flush=True)
            return 2
        report = classify(run, run_id, sha, attempt)
        if run.get('repo') == REPOSITORY and run.get('status') == 'completed':
            report.update(repo=REPOSITORY, event=run['event'], workflow=run['workflow'],
                          pull_request=run.get('pull_request'), jobs=run['jobs'])
        if previous != report:
            print(json.dumps(report), flush=True)
            previous = report
        state = report['state']
        if state == 'success':
            return 0
        if state not in ('queued', 'requested', 'waiting', 'pending', 'in_progress'):
            return 1
        if not interval:
            return 2
        time.sleep(max(0, min(interval, deadline - time.monotonic())))


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument('--snapshot', type=Path)
    source.add_argument('--repo')
    parser.add_argument('--run', type=int, required=True)
    parser.add_argument('--sha', required=True)
    parser.add_argument('--pr', type=int)
    parser.add_argument('--attempt', type=int, default=1)
    parser.add_argument('--timeout', type=int, default=1800)
    parser.add_argument('--interval', type=int, default=30)
    args = parser.parse_args(argv)
    if (not re.fullmatch('[a-f0-9]{40}', args.sha) or min(args.run, args.attempt) < 1
            or args.pr is not None and (args.pr < 1 or args.snapshot is not None)
            or not 1 <= args.timeout <= 7200 or not 10 <= args.interval <= 300
            or args.repo and not re.fullmatch(r'[a-zA-Z0-9][a-zA-Z0-9.-]*/[a-zA-Z0-9_.-]+', args.repo)):
        parser.error('invalid identity or polling limits')
    if args.snapshot:
        with args.snapshot.open('rb') as source_file:
            raw = source_file.read((4 << 20) + 1)
        if len(raw) > 4 << 20:
            raise ValueError('SNAPSHOT_SIZE')
        print('{"source":"offline_replay","remote_verified":false}', flush=True)
        return monitor(lambda _: (json.loads(raw), None), args.run, args.sha, args.attempt, args.timeout, 0)
    return monitor(lambda timeout: fetch(args.repo, args.run, timeout, args.pr), args.run, args.sha, args.attempt,
                   args.timeout, args.interval)


if __name__ == '__main__':
    try:
        raise SystemExit(main())
    except (OSError, ValueError, TypeError):
        print('{"state":"invalid_input_or_response"}')
        raise SystemExit(2)
