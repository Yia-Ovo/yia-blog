"""后端候选的公开输入、Go 测试事件和 Linux 二进制校验。"""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import struct

GO_DIRS = {'api', 'app', 'archtest', 'assets', 'cmd', 'common', 'config',
           'domain', 'infra', 'ioc', 'middleware'}
EXCLUDED = {'tools', 'logs', 'uploads', 'node_modules', 'public'}
BASE_SKIPS = {
    ('blog-server/app/service', 'TestAICloudChatRealSolSmoke'): 'real Sol check is explicitly opt-in',
    ('blog-server/infra/repo', 'TestReadCacheRedisIntegration'):
        'set READ_CACHE_TEST_REDIS_ADDR or READ_CACHE_TEST_REDIS_CONFIG to run isolated Redis integration',
}
WINDOWS_LINK_TESTS = {
    ('blog-server/infra/repo', 'TestBridgeAttachmentStorageRejectsLinks/' + name)
    for name in ('root', 'owner', 'file')
} | {('blog-server/infra/repo', 'TestStudyMemoryFileRejectsLinkedStorageAndMetadata/' + name)
     for name in ('root', 'current', 'blobs')}
BINARY_PACKAGES = {'blog-server': '.', 'bootstrap-admin': './cmd/bootstrap-admin', 'devcheck': './cmd/devcheck'}
PRODUCERS = ('build_backend_candidate.py', 'backend_evidence.py')


def need(condition, message):
    if not condition:
        raise ValueError(message)


def local(path, directory=False, exists=True):
    path = Path(path).absolute()
    need(not str(path).startswith(('\\\\', '//')) and '..' not in path.parts, 'BACKEND_UNSAFE_LOCAL_PATH')
    for item in (path, *path.parents):
        try:
            info = item.lstat()
        except FileNotFoundError:
            need(not exists or item != path, 'BACKEND_INPUT_MISSING')
            continue
        need(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
             'BACKEND_LINK_OR_REPARSE_REJECTED')
        if item == path and exists:
            need(stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode), 'BACKEND_INPUT_TYPE')
        elif item != path:
            need(stat.S_ISDIR(info.st_mode), 'BACKEND_PARENT_TYPE')
    return path


def read(path, limit=128 << 20):
    path = local(path)
    before = path.stat()
    need(before.st_size <= limit and before.st_nlink == 1, 'BACKEND_INPUT_SIZE_OR_HARDLINK')
    raw = path.read_bytes()
    after = path.stat()
    signature = lambda item: (item.st_dev, item.st_ino, item.st_size, item.st_mtime_ns, item.st_ctime_ns)
    need(signature(before) == signature(after) and len(raw) == before.st_size, 'BACKEND_INPUT_CHANGED_DURING_READ')
    return raw


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def document(path):
    def pairs(items):
        result = {}
        for key, value in items:
            need(key not in result, 'BACKEND_DUPLICATE_JSON_KEY')
            result[key] = value
        return result
    return json.loads(read(path, 64 << 20), object_pairs_hook=pairs)


def encoded(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + '\n'


def allowed_source(relative):
    parts = relative.parts
    if any(part.startswith('.') or part in EXCLUDED for part in parts):
        return False
    if len(parts) == 1:
        return relative.suffix == '.go' or relative.name in ('go.mod', 'go.sum')
    if parts[0] == 'migrations':
        return len(parts) == 2 and (relative.suffix == '.sql' or relative.name == 'README.md')
    if parts[0] not in GO_DIRS:
        return False
    if relative.suffix == '.go':
        return True
    return relative.as_posix() in ('archtest/legacy_dependencies.json', 'archtest/legacy_ceiling.json',
                                   'assets/appearance/catalog.json') or (
        parts[:2] == ('assets', 'appearance') and len(parts) == 3
        and re.fullmatch(r'[a-f0-9]{20}\.jpg', relative.name) is not None)


def source_files(repo):
    root = local(Path(repo) / 'blog-server', directory=True)
    result = {}
    total = 0
    for folder, directories, files in os.walk(root, followlinks=False):
        relative_folder = Path(folder).relative_to(root)
        directories[:] = sorted(name for name in directories if not name.startswith('.')
                                and name not in EXCLUDED and (relative_folder.parts or name in GO_DIRS | {'migrations'}))
        for name in directories:
            local(Path(folder) / name, directory=True)
        for name in sorted(files):
            relative = relative_folder / name
            if allowed_source(relative):
                raw = read(Path(folder) / name, 25 << 20)
                total += len(raw)
                need(total <= 256 << 20, 'BACKEND_SOURCE_TOTAL_SIZE')
                result['blog-server/' + relative.as_posix()] = sha(raw)
    need('blog-server/go.mod' in result and 'blog-server/go.sum' in result
         and any(name.endswith('.go') for name in result), 'BACKEND_SOURCE_REQUIRED_INPUTS')
    return dict(sorted(result.items()))


def producer_files(directory):
    return {'deploy/' + name: sha(read(Path(directory) / name)) for name in PRODUCERS}


def test_events(path, platform, extra_skips=()):
    allowed = dict(BASE_SKIPS)
    for item in extra_skips:
        need(isinstance(item, dict) and set(item) == {'package', 'test', 'reason'}
             and all(isinstance(v, str) and v for v in item.values()), 'BACKEND_ALLOWED_SKIP_FORMAT')
        identity = (item['package'], item['test'])
        need(identity not in allowed, 'BACKEND_DUPLICATE_ALLOWED_SKIP')
        allowed[identity] = item['reason']
    output, terminal, package_terminal = {}, {}, {}
    running, packages = set(), set()
    failed, skipped, empty_packages = [], [], []
    events = read(path, 64 << 20).decode('utf-8').splitlines()
    need(events, 'BACKEND_ZERO_TESTS')
    for line in events:
        event = json.loads(line)
        need(isinstance(event, dict) and isinstance(event.get('Package'), str), 'BACKEND_GO_JSON_EVENT')
        action, package, test = event.get('Action'), event['Package'], event.get('Test')
        identity = (package, test)
        need(action in ('start', 'run', 'pause', 'cont', 'output', 'pass', 'fail', 'skip'), 'BACKEND_GO_JSON_ACTION')
        if action == 'start':
            packages.add(package)
        if action == 'run':
            need(isinstance(test, str) and test, 'BACKEND_GO_JSON_TEST_ID')
            running.add(identity)
        if action == 'output':
            need(isinstance(event.get('Output'), str), 'BACKEND_GO_JSON_OUTPUT')
            output.setdefault(identity, []).append(event['Output'])
        if action == 'fail':
            failed.append({'package': package, 'test': test})
        if action in ('pass', 'fail', 'skip'):
            if test:
                need(identity not in terminal, 'BACKEND_DUPLICATE_TEST_TERMINAL')
                terminal[identity] = action
            else:
                need(package not in package_terminal, 'BACKEND_DUPLICATE_PACKAGE_TERMINAL')
                package_terminal[package] = action
        if action == 'skip':
            diagnostic = ''.join(output.get(identity, []))
            if not test and re.fullmatch(r'\?\s+' + re.escape(package) + r'\s+\[no test files\]\s*', diagnostic):
                empty_packages.append(package)
                continue
            messages = [match[1].strip() for text in diagnostic.splitlines()
                        if (match := re.match(r'\s+[^\s]+\.go:\d+: (.*)', text))]
            reason = '\n'.join(messages)
            accepted = allowed.get(identity) == reason
            # 仅精确六项 Windows 用例允许系统缺少 symlink 权限；原诊断仍入证明。
            if platform == 'win32' and identity in WINDOWS_LINK_TESTS:
                prefix = 'symbolic link unavailable' if test.startswith('TestBridgeAttachmentStorageRejectsLinks/') else 'symlink unavailable'
                accepted = re.fullmatch(re.escape(prefix) + r': symlink .+: A required privilege is not held by the client\.', reason) is not None
            need(accepted, 'BACKEND_UNEXPECTED_SKIP: ' + str(identity) + ': ' + reason)
            skipped.append({'package': package, 'test': test, 'reason': reason, 'diagnostic': diagnostic})
    need(not failed, 'BACKEND_GO_TEST_FAILED: ' + str(failed))
    passed = sum(action == 'pass' for action in terminal.values())
    need(running == set(terminal) and packages <= set(package_terminal), 'BACKEND_TEST_EVENT_INCOMPLETE')
    need(passed > 0, 'BACKEND_ZERO_TESTS')
    need(all(package_terminal.get(package) == 'pass' for package, _ in terminal), 'BACKEND_TEST_PACKAGE_INCOMPLETE')
    return {'passed': passed, 'allowed_skips': skipped, 'no_test_packages': sorted(empty_packages),
            'packages_passed': sum(value == 'pass' for value in package_terminal.values()), 'events': len(events)}


def linux_binary(path):
    raw = read(path)
    need(len(raw) >= 64 and raw[:7] == b'\x7fELF\x02\x01\x01', 'BACKEND_EXPECTED_LINUX_AMD64_ELF')
    kind, machine = struct.unpack_from('<HH', raw, 16)
    offset = struct.unpack_from('<Q', raw, 32)[0]
    size, count = struct.unpack_from('<HH', raw, 54)
    need(kind in (2, 3) and machine == 62 and size == 56 and 0 < count <= 100
         and offset + size * count <= len(raw), 'BACKEND_INVALID_ELF_HEADERS')
    types = [struct.unpack_from('<I', raw, offset + size * i)[0] for i in range(count)]
    need(1 in types and 2 not in types and 3 not in types, 'BACKEND_EXPECTED_STATIC_BINARY')
    return {'sha256': sha(raw), 'bytes': len(raw), 'target': 'linux/amd64', 'static': True}
