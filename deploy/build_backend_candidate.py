#!/usr/bin/env python3
"""冻结公开后端源码并生成真实检查、测试和三个静态 Linux 二进制的证明。"""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import time
import types

HERE = Path(__file__).resolve().parent


def _load_support(directory=HERE):
    """执行同目录已校验的辅助源码，不加载旧 pyc 或其他 checkout 的同名模块。"""
    hashes, sources = {}, {}
    for name in ('build_backend_candidate.py', 'backend_evidence.py'):
        path = directory / name
        if str(path).startswith(('\\\\', '//')):
            raise ValueError('BACKEND_NETWORK_TOOL_SOURCE')
        for item in (path, *path.parents):
            info = item.lstat()
            if stat.S_ISLNK(info.st_mode) or getattr(info, 'st_file_attributes', 0) & 0x400:
                raise ValueError('BACKEND_LINKED_TOOL_SOURCE')
            if item != path and not stat.S_ISDIR(info.st_mode):
                raise ValueError('BACKEND_TOOL_PARENT_TYPE')
        before = path.stat()
        if not stat.S_ISREG(before.st_mode) or before.st_size > 25 << 20 or before.st_nlink != 1:
            raise ValueError('BACKEND_TOOL_SOURCE_TYPE_OR_SIZE')
        raw = path.read_bytes()
        after = path.stat()
        signature = lambda info: (info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns, info.st_ctime_ns)
        if signature(before) != signature(after) or len(raw) != before.st_size:
            raise ValueError('BACKEND_TOOL_CHANGED_DURING_LOAD')
        hashes['deploy/' + name] = hashlib.sha256(raw).hexdigest()
        sources[name] = raw
    module = types.ModuleType('_yia_backend_support_' + hashlib.sha256(str(directory).encode()).hexdigest())
    module.__file__ = str(directory / 'backend_evidence.py')
    exec(compile(sources['backend_evidence.py'], module.__file__, 'exec', dont_inherit=True), module.__dict__)
    return hashes, module


_LOADED_TOOL_HASHES, _SUPPORT = _load_support()
for _name in ('BINARY_PACKAGES', 'document', 'encoded', 'linux_binary', 'local', 'need',
              'producer_files', 'read', 'sha', 'source_files', 'test_events'):
    globals()[_name] = getattr(_SUPPORT, _name)


def unchanged(repo, snapshot, sources, producers):
    need(source_files(repo) == sources, 'BACKEND_SOURCE_CHANGED')
    need(source_files(snapshot) == sources, 'BACKEND_FROZEN_SOURCE_CHANGED')
    need(producer_files(HERE) == producers, 'BACKEND_PRODUCER_CHANGED')
    need(producers == _LOADED_TOOL_HASHES, 'BACKEND_LOADED_PRODUCER_CHANGED')


def environment(cache, temp, modules):
    env = {key: value for key, value in os.environ.items()
           if not key.startswith(('YIA_', 'QUOTE_', 'READ_CACHE_TEST_'))
           and key not in ('ETCD_ADDR', 'GOOS', 'GOARCH')}
    env.update(GOCACHE=str(cache / 'build'), GOMODCACHE=str(modules), GOTMPDIR=str(temp),
               TEMP=str(temp), TMP=str(temp), TMPDIR=str(temp), GOENV='off', GOWORK='off',
               GOPROXY='off', GOSUMDB='off', GOTOOLCHAIN='local', CGO_ENABLED='0',
               GOFLAGS='-buildvcs=false -mod=readonly -p=2', GOMAXPROCS='2')
    return env


def run(command, output, label, cwd, env, records):
    stdout, stderr = output / (label + '.log'), output / (label + '-stderr.log')
    started = time.monotonic()
    with stdout.open('xb') as out, stderr.open('xb') as err:
        result = subprocess.run(command, cwd=cwd, env=env, stdout=out, stderr=err, timeout=900,
                                creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
    records[label] = {'command': command, 'exit_code': result.returncode,
                      'stdout': stdout.name, 'stdout_sha256': sha(read(stdout)),
                      'stderr': stderr.name, 'stderr_sha256': sha(read(stderr)),
                      'elapsed_seconds': round(time.monotonic() - started, 3)}
    (output / 'commands.json').write_text(encoded(records), encoding='utf-8')
    need(result.returncode == 0, 'BACKEND_COMMAND_FAILED: ' + label)


def build(args):
    repo = local(args.repo_root, directory=True)
    output = local(args.output_dir, directory=True, exists=False)
    backend = repo / 'blog-server'
    need(not output.is_relative_to(backend) and not backend.is_relative_to(output), 'BACKEND_OUTPUT_OVERLAPS_SOURCE')
    need(not output.exists(), 'BACKEND_OUTPUT_EXISTS')
    output.mkdir(parents=True, exist_ok=False)
    records = {}
    try:
        sources, producers = source_files(repo), producer_files(HERE)
        need(producers == _LOADED_TOOL_HASHES, 'BACKEND_LOADED_PRODUCER_CHANGED')
        snapshot = output / 'source'
        snapshot.mkdir()
        for name, digest in sources.items():
            raw = read(repo / name)
            need(sha(raw) == digest, 'BACKEND_SOURCE_CHANGED_DURING_FREEZE')
            target = snapshot / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(raw)
        unchanged(repo, snapshot, sources, producers)
        cache = local(args.cache_root or output / 'cache', directory=True, exists=False)
        temp = local(args.temp_root or output / 'temp', directory=True, exists=False)
        modules = local(args.module_cache or cache / 'modules', directory=True, exists=False)
        for folder in (cache / 'build', temp, modules):
            need(not folder.is_relative_to(backend), 'BACKEND_CACHE_OVERLAPS_SOURCE')
            folder.mkdir(parents=True, exist_ok=True)
        executable = args.go_executable or shutil.which('go')
        need(executable, 'BACKEND_GO_TOOL_MISSING')
        executable = str(local(executable))
        tool_hash = sha(read(executable))
        env = environment(cache, temp, modules)
        cwd = snapshot / 'blog-server'
        run([executable, 'version'], output, 'go-version', cwd, env, records)
        version = read(output / 'go-version.log').decode('utf-8').strip()
        need(version.startswith('go version go'), 'BACKEND_GO_VERSION_INVALID')
        run([executable, 'vet', './...'], output, 'go-vet', cwd, env, records)
        unchanged(repo, snapshot, sources, producers)
        run([executable, 'test', '-count=1', '-json', './...'], output, 'go-tests', cwd, env, records)
        extra = document(args.allowed_skips) if args.allowed_skips else []
        need(isinstance(extra, list), 'BACKEND_ALLOWED_SKIP_FORMAT')
        tests = test_events(output / 'go-tests.log', sys.platform, extra)
        unchanged(repo, snapshot, sources, producers)
        binaries = {}
        (output / 'bin').mkdir()
        for name, package in BINARY_PACKAGES.items():
            target = output / 'bin' / name
            run([executable, 'build', '-trimpath', '-ldflags', '-s -w', '-o', str(target), package],
                output, name + '-build', cwd, dict(env, GOOS='linux', GOARCH='amd64'), records)
            binaries[name] = linux_binary(target)
            unchanged(repo, snapshot, sources, producers)
        need(sha(read(executable)) == tool_hash, 'BACKEND_GO_TOOL_CHANGED')
        proof = {'schema': 1, 'status': 'BACKEND_CANDIDATE_BUILT', 'passed': True,
                 'source_root': str(repo), 'source_files': sources, 'producer_files': producers,
                 'source_method': 'PUBLIC_ALLOWLIST_FROZEN_AND_HASHED_BEFORE_AFTER_EACH_CHECK',
                 'configuration': {'target': 'linux/amd64', 'CGO_ENABLED': '0', 'race_checked': False,
                                   'host_platform': sys.platform, 'test_network_credentials_removed': True},
                 'go_tool': {'path': executable, 'sha256': tool_hash, 'version': version},
                 'commands': records, 'go_tests': tests, 'extra_allowed_skips': extra, 'binaries': binaries,
                 'site_deployed': False}
        with (output / 'backend-build-proof.json').open('x', encoding='utf-8') as stream:
            stream.write(encoded(proof))
        verify(output, repo)
        print(encoded({'status': proof['status'], 'passed': True, 'tests': tests['passed'],
                       'allowed_skips': len(tests['allowed_skips']), 'output_dir': str(output)}), end='')
        return 0
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        failure = {'status': 'BACKEND_CANDIDATE_UNCONFIRMED', 'passed': False, 'reason': str(exc),
                   'commands': records, 'site_deployed': False}
        with (output / 'candidate-failed.json').open('x', encoding='utf-8') as stream:
            stream.write(encoded(failure))
        print(encoded(failure), file=sys.stderr, end='')
        return 1


def verify(candidate, repo, package=None):
    candidate = local(candidate, directory=True)
    need(not (candidate / 'candidate-failed.json').exists(), 'BACKEND_CANDIDATE_HAS_FAILED_EVIDENCE')
    repo = local(repo, directory=True)
    proof_path = candidate / 'backend-build-proof.json'
    raw = read(proof_path, 64 << 20)
    proof = document(proof_path)
    need(isinstance(proof, dict) and proof.get('schema') == 1 and proof.get('passed') is True
         and proof.get('status') == 'BACKEND_CANDIDATE_BUILT', 'BACKEND_PROOF_UNCONFIRMED')
    need(proof.get('source_root') == str(repo), 'BACKEND_SOURCE_ROOT_MISMATCH')
    unchanged(repo, candidate / 'source', proof['source_files'], proof['producer_files'])
    tool = proof['go_tool']
    need(sha(read(tool['path'])) == tool['sha256'], 'BACKEND_GO_TOOL_CHANGED')
    records = proof['commands']
    expected = {'go-version': [tool['path'], 'version'], 'go-vet': [tool['path'], 'vet', './...'],
                'go-tests': [tool['path'], 'test', '-count=1', '-json', './...']}
    for name, path in BINARY_PACKAGES.items():
        expected[name + '-build'] = [tool['path'], 'build', '-trimpath', '-ldflags', '-s -w',
                                    '-o', str(candidate / 'bin' / name), path]
    need(set(records) == set(expected), 'BACKEND_COMMAND_EVIDENCE_MISSING')
    for label, command in expected.items():
        record = records[label]
        need(record.get('command') == command and type(record.get('exit_code')) is int
             and record['exit_code'] == 0, 'BACKEND_COMMAND_EVIDENCE_FAILED')
        for kind in ('stdout', 'stderr'):
            need(record.get(kind) == label + ('.log' if kind == 'stdout' else '-stderr.log'), 'BACKEND_LOG_PATH')
            need(sha(read(candidate / record[kind])) == record[kind + '_sha256'], 'BACKEND_LOG_CHANGED')
    need(read(candidate / 'go-version.log').decode('utf-8').strip() == tool['version'], 'BACKEND_GO_VERSION_CHANGED')
    configuration = proof['configuration']
    need(configuration.get('target') == 'linux/amd64' and configuration.get('CGO_ENABLED') == '0'
         and configuration.get('race_checked') is False, 'BACKEND_TARGET_MISMATCH')
    tests = test_events(candidate / 'go-tests.log', configuration['host_platform'], proof['extra_allowed_skips'])
    need(tests == proof['go_tests'], 'BACKEND_TEST_EVIDENCE_CHANGED')
    need(set(proof['binaries']) == set(BINARY_PACKAGES), 'BACKEND_BINARY_SET')
    for name in BINARY_PACKAGES:
        need(linux_binary(candidate / 'bin' / name) == proof['binaries'][name], 'BACKEND_BINARY_CHANGED')
    if package:
        package = local(package, directory=True)
        need(read(package / 'BACKEND-BUILD.json') == raw, 'BACKEND_PACKAGED_PROOF_CHANGED')
        source = document(package / 'SOURCE.json')
        need(source.get('backend_build_proof_sha256') == sha(raw), 'BACKEND_PACKAGE_SOURCE_MISMATCH')
        for name in BINARY_PACKAGES:
            need(linux_binary(package / name) == proof['binaries'][name], 'BACKEND_PACKAGED_BINARY_CHANGED')
        migration_names = ('20260913_initial_schema.sql', '20261214_add_admin_roles.sql',
                           '20261214_merge_admin_roles.sql', 'README.md')
        frozen = candidate / 'source/blog-server/migrations'
        migrations = ['migrations/' + name for name in migration_names if (frozen / name).is_file()]
        need('migrations/20260913_initial_schema.sql' in migrations and 'migrations/README.md' in migrations
             and source.get('migration_files') == migrations, 'BACKEND_PACKAGED_MIGRATION_SET')
        for relative in [*migrations, 'initial_schema.sql']:
            name = Path(relative).name if relative != 'initial_schema.sql' else '20260913_initial_schema.sql'
            text = read(frozen / name).decode('utf-8').replace('\r\n', '\n')
            if name == 'README.md':
                text = text.replace('../../blog-server/migrations/20260913_initial_schema.sql', '../../initial_schema.sql')
            need(read(package / relative) == text.encode('utf-8'), 'BACKEND_PACKAGED_MIGRATION_CHANGED')
    return proof


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('operation', choices=('build', 'verify'))
    parser.add_argument('--repo-root', type=Path, default=HERE.parent)
    parser.add_argument('--output-dir', type=Path)
    parser.add_argument('--candidate-dir', type=Path)
    parser.add_argument('--package-dir', type=Path)
    parser.add_argument('--cache-root', type=Path)
    parser.add_argument('--temp-root', type=Path)
    parser.add_argument('--module-cache', type=Path)
    parser.add_argument('--go-executable', type=Path)
    parser.add_argument('--allowed-skips', type=Path)
    args = parser.parse_args(argv)
    if args.operation == 'build':
        need(args.output_dir is not None, 'BACKEND_OUTPUT_DIR_REQUIRED')
        return build(args)
    need(args.candidate_dir is not None, 'BACKEND_CANDIDATE_DIR_REQUIRED')
    verify(args.candidate_dir, args.repo_root, args.package_dir)
    print(encoded({'status': 'BACKEND_CANDIDATE_VERIFIED', 'passed': True}), end='')
    return 0


if __name__ == '__main__':
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError, TypeError) as error:
        print(encoded({'status': 'BACKEND_CANDIDATE_UNCONFIRMED', 'passed': False, 'reason': str(error)}),
              file=sys.stderr, end='')
        sys.exit(1)
