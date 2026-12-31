#!/usr/bin/env python3
"""默认离线生成。仅 --execute 允许提交现有会话，传输方式必须与审阅时相同。"""
import argparse
import base64
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import stat
import sys
import time
import types
import uuid

HERE = Path(__file__).resolve().parent
TOOL_NAMES = ('deployment_cli.py', 'deployment_remote.py', 'deployment_plan.py', 'deployment_transport.py',
              'deployment_stream.py', 'deployment_sftp.py')
STATUSES = {'baseline': 'BASELINE_VERIFIED', 'backup': 'BACKUP_OK', 'part': 'PART_OK',
            'assemble': 'TARBALL_VERIFIED', 'stream': 'TARBALL_VERIFIED',
            'switch': 'RELEASE_ACTIVATED', 'rollback': 'ROLLBACK_ACTIVATED'}
CHUNK_BYTES, MAX_PARTS = 128 << 10, 1024
MAX_ACTIONS = MAX_PARTS + 4
MAX_SCRIPT_BYTES, MAX_PLAN_BYTES, MAX_MANIFEST_BYTES = 260000, 1 << 20, 1 << 20
# 每条 sums 最多 64 位 SHA + 两个空格 + 63 字符脚本文件名 + 换行。
MAX_SUMS_BYTES = (MAX_ACTIONS + 2) * 130


def load_support():
    sources, hashes = {}, {}
    for name in TOOL_NAMES:
        path = HERE / name
        for item in (path, *path.parents):
            info = item.lstat()
            if stat.S_ISLNK(info.st_mode) or getattr(info, 'st_file_attributes', 0) & 0x400:
                raise ValueError('DEPLOYMENT_TOOL_LINK_REJECTED')
        before = path.stat()
        if not stat.S_ISREG(before.st_mode) or before.st_nlink != 1 or before.st_size > 1 << 20:
            raise ValueError('DEPLOYMENT_TOOL_SIZE_OR_TYPE')
        data = path.read_bytes()
        after = path.stat()
        if (before.st_ino, before.st_size, before.st_mtime_ns, before.st_ctime_ns) != (
                after.st_ino, after.st_size, after.st_mtime_ns, after.st_ctime_ns):
            raise ValueError('DEPLOYMENT_TOOL_CHANGED_DURING_LOAD')
        sources[name] = data
        hashes['deploy/' + name] = hashlib.sha256(data).hexdigest()
    namespace = '_yia_deployment_' + hashlib.sha256((str(HERE) + repr(hashes)).encode()).hexdigest()
    package = types.ModuleType(namespace)
    package.__path__ = [str(HERE)]
    sys.modules[namespace] = package
    modules = {}
    for name in TOOL_NAMES[1:]:
        qualified = namespace + '.' + name[:-3]
        module = types.ModuleType(qualified)
        module.__package__ = namespace
        module.__file__ = str(HERE / name)
        module.__spec__ = importlib.util.spec_from_loader(qualified, loader=None)
        sys.modules[qualified] = module
        exec(compile(sources[name], module.__file__, 'exec', dont_inherit=True), module.__dict__)
        modules[name] = module
    return sources, hashes, modules


SOURCES, TOOL_HASHES, MODULES = load_support()
PLAN = MODULES['deployment_plan.py']
REMOTE = MODULES['deployment_remote.py']
TRANSPORT = MODULES['deployment_transport.py']


def tools_unchanged():
    for name, raw in SOURCES.items():
        PLAN.need(PLAN.read(HERE / name) == raw, 'DEPLOYMENT_TOOL_CHANGED')


def input_plan(run, path, operation):
    run = PLAN.local(run, directory=True)
    path = PLAN.local(path)
    PLAN.need(Path(path).is_absolute(), 'PLAN_ABSOLUTE_PATH_REQUIRED')
    raw = PLAN.read(path, MAX_PLAN_BYTES)
    value = PLAN.document(path, MAX_PLAN_BYTES)
    PLAN.validate(value, operation, run, REMOTE.archive_manifest)
    PLAN.need(PLAN.read(path, MAX_PLAN_BYTES) == raw, 'SOURCE_PLAN_CHANGED')
    tools_unchanged()
    return value, raw


def action_script(plan, operation, kind, plan_sha, job_id, payload):
    footer = '\nimport sys\nif __name__ == "__main__":\n    sys.exit(run_action('
    arguments = [plan, operation, kind, plan_sha, job_id, payload]
    footer += ', '.join('json.loads(' + repr(json.dumps(value, ensure_ascii=True)) + ')' for value in arguments) + '))\n'
    script = SOURCES['deployment_remote.py']
    if kind == 'stream':
        info = {'job_id': job_id, 'plan_sha256': plan_sha, 'sha256': plan['tarball_sha256'],
                'stage': plan['stage_dir'], 'source': plan['tarball_path'], 'size': plan['tarball_bytes'],
                'resume': payload['resume'], 'adapter': TOOL_HASHES['deploy/deployment_sftp.py']}
        header = b'# YIA_SFTP_V1 ' + json.dumps(info, ensure_ascii=True).encode() + b'\n'
        script = header + script + b'\n' + SOURCES['deployment_stream.py']
    script += footer.encode('utf-8')
    PLAN.need(len(script) <= MAX_SCRIPT_BYTES, 'ACTION_SCRIPT_SIZE')
    return script


def rendered_action(plan, operation, kind, plan_sha, sequence, payload=None):
    PLAN.need(0 <= sequence < MAX_ACTIONS, 'ACTION_COUNT_LIMIT')
    name = 'yia-' + operation + '-' + kind + '-%05d-' % sequence + uuid.uuid4().hex
    PLAN.need(re.fullmatch(r'[a-z0-9-]{1,60}', name), 'ACTION_NAME_SIZE_OR_FORMAT')
    job_id = str(time.time_ns()) + '-' + name + '.json'
    script = action_script(plan, operation, kind, plan_sha, job_id, payload)
    compile(script, name + '.py', 'exec', dont_inherit=True)
    return {'name': name, 'file': name + '.py', 'sha256': PLAN.sha(script), 'job_id': job_id,
            'kind': kind, 'read_only': kind == 'baseline', 'expected_status': STATUSES[kind]}, script


def bundle_bytes(bundle, name):
    limit = MAX_MANIFEST_BYTES if name == 'manifest.json' else MAX_PLAN_BYTES if name == 'source-plan.json' else MAX_SCRIPT_BYTES
    return PLAN.read(bundle / name, limit)


def steps(plan, operation, mode):
    PLAN.need(mode in ('queue', 'sftp', 'resume') and (operation == 'deploy' or mode == 'queue'),
              'INVALID_TRANSFER_MODE')
    yield 'baseline', None
    if operation == 'rollback':
        yield 'rollback', None
        return
    yield 'backup', {'resume': True} if mode == 'resume' else None
    if mode == 'queue':
        parts = 0
        with PLAN.local(plan['tarball_path']).open('rb') as source:
            for block in iter(lambda: source.read(CHUNK_BYTES), b''):
                PLAN.need(parts < MAX_PARTS, 'ARCHIVE_PART_COUNT_LIMIT')
                yield 'part', {'kind': 'part', 'index': parts, 'sha256': PLAN.sha(block),
                               'data': base64.b64encode(block).decode('ascii')}
                parts += 1
        yield 'assemble', {'kind': 'assemble', 'parts': parts}
    else:
        yield 'stream', {'resume': mode == 'resume'}
    yield 'switch', None


def render(run, path, operation, output, mode='queue'):
    plan, raw = input_plan(run, path, operation)
    output = PLAN.local(output, directory=True, missing=True)
    PLAN.need(not output.exists() and output != run and output.is_relative_to(run), 'OUTPUT_EXISTS_OR_OUTSIDE_RUN')
    output.mkdir(parents=True, exist_ok=False)
    plan_sha = PLAN.sha(raw)
    actions = []
    def add(kind, payload=None):
        PLAN.need(len(actions) < MAX_ACTIONS, 'ACTION_COUNT_LIMIT')
        action, script = rendered_action(plan, operation, kind, plan_sha, len(actions), payload)
        with (output / action['file']).open('xb') as stream:
            stream.write(script)
        actions.append(action)
    try:
        for kind, payload in steps(plan, operation, mode):
            add(kind, payload)
        PLAN.need(PLAN.read(path, MAX_PLAN_BYTES) == raw, 'SOURCE_PLAN_CHANGED')
        PLAN.validate(plan, operation, run, REMOTE.archive_manifest)
        tools_unchanged()
        with (output / 'source-plan.json').open('xb') as stream:
            stream.write(raw)
        manifest = {'schema': 1, 'status': 'DEPLOYMENT_RENDERED', 'operation': operation, 'transport': mode,
                    'plan_sha256': plan_sha, 'tools': TOOL_HASHES, 'actions': actions,
                    'executed': False, 'production_state_verified': False}
        manifest_raw = PLAN.encoded(manifest).encode('utf-8')
        PLAN.need(len(manifest_raw) <= MAX_MANIFEST_BYTES, 'BUNDLE_MANIFEST_SIZE')
        with (output / 'manifest.json').open('xb') as stream:
            stream.write(manifest_raw)
        sums = [(PLAN.sha(bundle_bytes(output, name)), name)
                for name in sorted([action['file'] for action in actions] + ['source-plan.json', 'manifest.json'])]
        sums_raw = ''.join(digest + '  ' + name + '\n' for digest, name in sums)
        PLAN.need(len(sums_raw.encode('utf-8')) <= MAX_SUMS_BYTES, 'BUNDLE_SUMS_SIZE')
        with (output / 'SHA256SUMS').open('x', encoding='utf-8') as stream:
            stream.write(sums_raw)
        return manifest
    except Exception as error:
        with (output / 'render-failed.json').open('x', encoding='utf-8') as stream:
            stream.write(PLAN.encoded({'status': 'DEPLOYMENT_RENDER_FAILED', 'error_type': type(error).__name__,
                                      'executed': False}))
        raise


def verify_bundle(run, path, operation, bundle, mode='queue'):
    plan, raw = input_plan(run, path, operation)
    bundle = PLAN.local(bundle, directory=True)
    manifest = PLAN.document(bundle / 'manifest.json', MAX_MANIFEST_BYTES)
    PLAN.need(manifest.get('schema') == 1 and manifest.get('status') == 'DEPLOYMENT_RENDERED'
              and manifest.get('operation') == operation and manifest.get('tools') == TOOL_HASHES
              and manifest.get('transport') == mode and manifest.get('executed') is False
              and manifest.get('production_state_verified') is False
              and manifest.get('plan_sha256') == PLAN.sha(raw), 'BUNDLE_SOURCE_MISMATCH')
    PLAN.need(bundle_bytes(bundle, 'source-plan.json') == raw, 'BUNDLE_PLAN_CHANGED')
    actions = manifest.get('actions')
    PLAN.need(isinstance(actions, list) and 1 <= len(actions) <= MAX_ACTIONS
              and actions[0].get('kind') == 'baseline', 'BUNDLE_ACTIONS')
    expected = {}
    sum_lines = PLAN.read(bundle / 'SHA256SUMS', MAX_SUMS_BYTES).decode().splitlines()
    PLAN.need(1 <= len(sum_lines) <= MAX_ACTIONS + 2, 'BUNDLE_SUMS_COUNT')
    for line in sum_lines:
        match = re.fullmatch(r'([a-f0-9]{64})  ([A-Za-z0-9_.-]{1,63})', line)
        PLAN.need(match is not None and match[2] not in expected, 'BUNDLE_SUMS_FORMAT')
        expected[match[2]] = match[1]
    names = [action['file'] for action in actions] + ['source-plan.json', 'manifest.json']
    PLAN.need(len(names) == len(set(names)) and set(names) == set(expected), 'BUNDLE_FILE_SET')
    for action in actions:
        PLAN.need(re.fullmatch(r'yia-(deploy|rollback)-[a-z]+-[0-9]{5}-[a-f0-9]{32}', action.get('name', ''))
                  and len(action['name']) <= 60
                  and action.get('file') == action['name'] + '.py'
                  and re.fullmatch(r'[0-9]+-' + re.escape(action['name']) + r'\.json', action.get('job_id', '')),
                  'BUNDLE_ACTION_IDENTITY')
        PLAN.need(action['sha256'] == expected[action['file']], 'BUNDLE_SCRIPT_SHA')
    for name, digest in expected.items():
        PLAN.need(PLAN.sha(bundle_bytes(bundle, name)) == digest, 'BUNDLE_BYTES_CHANGED')
    count = 0
    for sequence, (kind, payload) in enumerate(steps(plan, operation, mode)):
        PLAN.need(sequence < len(actions), 'BUNDLE_ACTION_COUNT')
        action = actions[sequence]
        PLAN.need(action['kind'] == kind and action['name'].startswith('yia-' + operation + '-' + kind + '-%05d-' % sequence)
                  and action['expected_status'] == STATUSES[kind] and action['read_only'] is (kind == 'baseline'),
                  'BUNDLE_ACTION_POLICY')
        script = action_script(plan, operation, kind, PLAN.sha(raw), action['job_id'], payload)
        PLAN.need(PLAN.read(bundle / action['file'], MAX_SCRIPT_BYTES) == script, 'BUNDLE_SCRIPT_NOT_FROM_PLAN')
        count += 1
    PLAN.need(count == len(actions), 'BUNDLE_ACTION_COUNT')
    return manifest


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('operation', choices=('deploy', 'rollback'))
    parser.add_argument('--run-dir', type=Path, required=True)
    parser.add_argument('--plan', type=Path, required=True)
    parser.add_argument('--output-dir', type=Path)
    parser.add_argument('--validate-only', action='store_true')
    parser.add_argument('--bundle-dir', type=Path)
    parser.add_argument('--session-dir', type=Path)
    parser.add_argument('--transport', choices=('queue', 'sftp', 'resume'), default='queue')
    parser.add_argument('--execute', action='store_true')
    parser.add_argument('--timeout-seconds', type=int, default=420)
    args = parser.parse_args(argv)
    PLAN.need(args.operation == 'deploy' or args.transport == 'queue', 'INVALID_TRANSFER_MODE')
    run = PLAN.local(args.run_dir, directory=True)
    PLAN.need(1 <= args.timeout_seconds <= 3600, 'EXECUTION_TIMEOUT_RANGE')
    if args.execute:
        PLAN.need(args.bundle_dir and args.session_dir and not args.validate_only and not args.output_dir,
                  'EXPLICIT_EXECUTION_NEEDS_REVIEWED_BUNDLE_AND_SESSION')
        manifest = verify_bundle(run, args.plan, args.operation, args.bundle_dir, args.transport)
        report = PLAN.local(args.bundle_dir, directory=True) / 'execution.json'
        PLAN.need(not report.exists(), 'EXECUTION_EVIDENCE_EXISTS')
        results = []
        try:
            TRANSPORT.execute(args.bundle_dir, manifest, args.session_dir, args.timeout_seconds, completed=results)
            value = {'status': 'DEPLOYMENT_EXECUTED', 'passed': True, 'results': results}
        except Exception as error:
            value = {'status': 'DEPLOYMENT_EXECUTION_UNCONFIRMED', 'passed': False, 'results': results,
                     'error_type': type(error).__name__, 'automatic_retry': False,
                     'code': str(error) if isinstance(error, TRANSPORT.ActionFailure) else 'ACTION_UNCONFIRMED'}
        with report.open('x', encoding='utf-8') as stream:
            stream.write(PLAN.encoded(value))
        print(PLAN.encoded(value), end='')
        return 0 if value['passed'] else 1
    if args.validate_only:
        input_plan(run, args.plan, args.operation)
        result = {'status': 'DEPLOYMENT_PLAN_VALIDATED', 'executed': False}
    else:
        PLAN.need(args.bundle_dir is None and args.session_dir is None, 'RENDER_DOES_NOT_USE_SESSION')
        result = render(run, args.plan, args.operation, args.output_dir or run / (args.operation + '-bundle'),
                        args.transport)
    print(PLAN.encoded(result), end='')
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main())
    except Exception as error:
        print(json.dumps({'status': 'DEPLOYMENT_UNCONFIRMED', 'error_type': type(error).__name__,
                          'executed': False}), file=sys.stderr)
        sys.exit(1)
