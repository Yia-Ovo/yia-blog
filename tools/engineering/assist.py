"""单人开发辅助命令。只输出结构化摘要，不复制日志正文或工作区内容。"""
import argparse
import datetime
import hashlib
import json
from pathlib import Path
import re
import stat
import subprocess
import uuid

ROOT = Path(__file__).resolve().parents[2]
# 本地软预算，可覆盖；不把文本长度冒充模型计费量。
BUDGETS = {'small': 4000, 'module': 12000, 'cross': 24000}
PACKAGES = [f'WP{i:02d}' for i in range(1, 8)]
RESULTS = ['pending', 'blocked', 'failed', 'passed']
STEPS = ['inspect', 'implement', 'test', 'review', 'wait']
SIGNALS = {
    'test_failure': rb'\bFAIL(?:ED|URES?)?\b|AssertionError|not ok \d+',
    'timeout': rb'timed? ?out|deadline exceeded',
    'dependency': rb'ModuleNotFoundError|cannot find module|no matching distribution',
    'permission': rb'access is denied|permission denied|HTTP (?:401|403)',
    'network': rb'ECONNRESET|connection refused|unable to resolve|HTTP 5\d\d',
    'capacity': rb'no space left|out of memory|disk full',
    'error': rb'\berror\b|panic:|Traceback \(most recent call last\)',
    'skip': rb'\bskip(?:ped)?\b',
}
PATTERNS = {key: re.compile(pattern, re.I) for key, pattern in SIGNALS.items()}


def budget(scope, used, limit=None):
    limit = BUDGETS[scope] if limit is None else limit
    if used < 0 or limit <= 0:
        raise ValueError('INVALID_BUDGET')
    state = 'handoff' if used >= limit else 'summarize' if used * 5 >= limit * 4 else 'continue'
    return {'scope': scope, 'agents': 1, 'limit': limit, 'reported_used': used,
            'remaining': max(0, limit - used), 'advice': state}


def summarize(path, sample=8):
    if not 0 <= sample <= 30:
        raise ValueError('INVALID_SAMPLE')
    digest = hashlib.sha256()
    counts, first = {}, []
    parts = lines = size = 0
    with path.open('rb') as source:
        while chunk := source.readline(65536):
            digest.update(chunk)
            size += len(chunk)
            parts += 1
            for key, pattern in PATTERNS.items():
                if pattern.search(chunk):
                    counts[key] = counts.get(key, 0) + 1
                    if len(first) < sample:
                        first.append({'line': lines + 1, 'signal': key})
            lines += int(chunk.endswith(b'\n'))
    return {'bytes': size, 'sha256': digest.hexdigest(), 'segments': parts, 'signals': counts,
            'first': first, 'verdict': 'inspect_original_exit_status'}


def git(root, *args):
    return subprocess.check_output(['git', '--no-optional-locks', *args], cwd=root,
                                   stderr=subprocess.DEVNULL, timeout=15)


def private_folder(root):
    # 文件仅包含受限枚举和指纹。即使仓库里有私人文件名，也不把它写入接力记录。
    folder = root / '.private' / 'engineering'
    for item in (folder.parent, folder):
        item.mkdir(mode=0o700, exist_ok=True)
        meta = item.lstat()
        if not stat.S_ISDIR(meta.st_mode) or getattr(meta, 'st_file_attributes', 0) & 0x400:
            raise ValueError('UNSAFE_HANDOFF_DIRECTORY')
    return folder


def workspace(root):
    head = git(root, 'rev-parse', 'HEAD').decode().strip()
    branch = git(root, 'branch', '--show-current').strip()
    status = git(root, 'status', '--porcelain=v1', '-z', '--untracked-files=all')
    return {'head': head, 'dirty': bool(status), 'branch_sha256': hashlib.sha256(branch).hexdigest(),
            'status_sha256': hashlib.sha256(status).hexdigest()}


def handoff(root, wp, result, next_step, plan, evidence=None):
    folder = private_folder(root)
    name = uuid.uuid4().hex + '.json'
    path = folder / name
    relative = path.relative_to(root).as_posix()
    if git(root, 'check-ignore', '--', relative).strip() != relative.encode():
        raise ValueError('HANDOFF_NOT_IGNORED')
    state = workspace(root)
    data = {'created_at': datetime.datetime.now(datetime.timezone.utc).isoformat(), **state,
            'work_package': wp, 'reported_result': result, 'next': next_step, 'budget': plan}
    if evidence:
        data['evidence_sha256'] = summarize(evidence, 0)['sha256']
    with path.open('x', encoding='utf-8') as target:
        json.dump(data, target, indent=2)
    return {'saved': relative, 'head': state['head']}


def resume(root, name, evidence=None):
    if not re.fullmatch(r'[a-f0-9]{32}\.json', name):
        raise ValueError('INVALID_HANDOFF')
    path = private_folder(root) / name
    meta = path.lstat()
    if (not stat.S_ISREG(meta.st_mode) or meta.st_nlink != 1 or meta.st_size > 4096
            or getattr(meta, 'st_file_attributes', 0) & 0x400):
        raise ValueError('UNSAFE_HANDOFF')
    data = json.loads(path.read_bytes())
    if (data.get('work_package') not in PACKAGES or data.get('reported_result') not in RESULTS
            or data.get('next') not in STEPS):
        raise ValueError('HANDOFF_FORMAT')
    result = {key: data[key] for key in ('work_package', 'reported_result', 'next')}
    result['status_matches'] = all(data.get(k) == v for k, v in workspace(root).items())
    result['evidence_matches'] = (summarize(evidence, 0)['sha256'] == data.get('evidence_sha256')
                                  if evidence else None)
    return result


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='action', required=True)
    log = commands.add_parser('log')
    log.add_argument('path', type=Path)
    log.add_argument('--sample', type=int, default=8)
    for command in ('plan', 'handoff'):
        sub = commands.add_parser(command)
        sub.add_argument('scope', choices=BUDGETS)
        sub.add_argument('--used', type=int, default=0)
        sub.add_argument('--limit', type=int)
    sub.add_argument('--wp', choices=PACKAGES, required=True)
    sub.add_argument('--result', choices=RESULTS, required=True)
    sub.add_argument('--next', choices=STEPS, required=True)
    sub.add_argument('--evidence', type=Path)
    read = commands.add_parser('resume')
    read.add_argument('name')
    read.add_argument('--evidence', type=Path)
    args = parser.parse_args(argv)
    if args.action == 'log':
        value = summarize(args.path, args.sample)
    elif args.action == 'resume':
        value = resume(ROOT, args.name, args.evidence)
    else:
        value = budget(args.scope, args.used, args.limit)
        if args.action == 'handoff':
            value = handoff(ROOT, args.wp, args.result, args.next, value, args.evidence)
    print(json.dumps(value, ensure_ascii=True))


if __name__ == '__main__':
    try:
        main()
    except (OSError, ValueError, AttributeError, subprocess.SubprocessError) as error:
        print(json.dumps({'error': type(error).__name__}))
        raise SystemExit(1)
