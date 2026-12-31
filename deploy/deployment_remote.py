"""部署操作脚本的独立运行函数；只在明确执行生成脚本时操作目标服务器。"""
import base64
import contextlib
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import stat
import struct
import subprocess
import tarfile
import time
import urllib.request
import uuid

ROOT = Path('/srv/yia-blog')
LOCK = Path('/run/yia-blog-deploy.lock')
BACKUPS = Path('/var/backups/yia-blog/daily')
MAX_FILE, MAX_TOTAL = 128 << 20, 512 << 20
META_LIMITS = {'FRONTEND-GATE.json': 4 << 20, 'BACKEND-BUILD.json': 8 << 20, 'SOURCE.json': 1 << 20}
MAX_METADATA_TOTAL = 12 << 20
BINARIES = {'blog-server', 'bootstrap-admin', 'devcheck'}
OPTIONAL_PROTECTED = ('/etc/yia-blog/ai-provider.env', '/etc/yia-blog/model-keys.env',
                      '/etc/systemd/system/yia-blog.service.d/30-model-keys.conf',
                      '/etc/yia-blog/quote-service.env', '/etc/systemd/system/yia-blog.service.d/92-quote-provider.conf',
                      '/etc/systemd/system/yia-blog-quote.service', '/etc/yia-blog/nginx-domain.conf',
                      '/etc/yia-blog/nginx-https.conf', '/etc/yia-blog/nginx-loopback.conf')


def require(condition, code):
    if not condition:
        raise ValueError(code)


def server_path(value):
    return Path(value)


def regular(path, directory=False, missing=False):
    path = Path(path).absolute()
    for item in (path, *path.parents):
        try:
            info = item.lstat()
        except FileNotFoundError:
            require(missing or item != path, 'REMOTE_INPUT_MISSING')
            continue
        require(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
                'REMOTE_LINK_REJECTED')
        if item == path:
            require(stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode), 'REMOTE_INPUT_TYPE')
        else:
            require(stat.S_ISDIR(info.st_mode), 'REMOTE_PARENT_TYPE')
    return path


def digest(path):
    path = regular(path)
    before = path.stat()
    require(before.st_size <= MAX_FILE and before.st_nlink == 1, 'REMOTE_FILE_BOUNDARY')
    value = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            value.update(block)
    after = path.stat()
    require((before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns) ==
            (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns), 'REMOTE_FILE_CHANGED')
    return value.hexdigest()


@contextlib.contextmanager
def locked():
    import fcntl
    regular(LOCK.parent, directory=True)
    descriptor = os.open(LOCK, os.O_CREAT | os.O_RDWR | getattr(os, 'O_NOFOLLOW', 0), 0o600)
    try:
        info = os.fstat(descriptor)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1, 'DEPLOY_LOCK_UNSAFE')
        fcntl.flock(descriptor, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield
    finally:
        os.close(descriptor)


def baseline(plan, operation):
    require(-5 <= time.time() - plan['baseline_at'] <= plan['baseline_max_age_seconds'], 'BASELINE_EXPIRED')
    source = plan['old_release'] if operation == 'deploy' else plan['source_release']
    binary = plan['old_binary_sha256'] if operation == 'deploy' else plan['source_binary_sha256']
    index = plan['old_index_sha256'] if operation == 'deploy' else plan['source_index_sha256']
    current = ROOT / 'current'
    regular(ROOT, directory=True)
    require(current.is_symlink() and current.resolve(strict=True) == server_path(source), 'BASELINE_DRIFT')
    require(digest(server_path(source) / 'blog-server') == binary, 'BASELINE_BINARY_DRIFT')
    require(digest(server_path(source) / 'public/index.html') == index, 'BASELINE_INDEX_DRIFT')
    for path in OPTIONAL_PROTECTED:
        candidate = server_path(path)
        try:
            candidate.lstat()
        except FileNotFoundError:
            continue
        regular(candidate)
        require(path in plan['protected_hashes'], 'PROTECTED_OPTIONAL_FILE_UNDECLARED')
    for path, expected in plan['protected_hashes'].items():
        require(digest(server_path(path)) == expected, 'PROTECTED_FILE_DRIFT')


def archive_manifest(path, release, *, expected_source=None):
    """完整核对成员集合与 SHA256SUMS，不让 tar 链接或额外文件进入目标目录。"""
    names, hashes, members, sizes, metadata, headers, total = set(), {}, [], {}, {}, {}, 0
    metadata_total = 0
    sums = None
    with tarfile.open(regular(path), 'r:gz') as archive:
        for member in archive:
            name = member.name.rstrip('/') if member.isdir() else member.name
            parts = PurePosixPath(name).parts
            require(re.fullmatch(r'[A-Za-z0-9_./-]+', name) and parts and parts[0] == release
                    and all(part not in ('.', '..') for part in parts)
                    and PurePosixPath(name).as_posix() == name, 'UNSAFE_TAR_PATH')
            require(all(not part.startswith('.') and part not in ('config', 'uploads', 'logs')
                        and not part.endswith('.env') for part in parts[1:]), 'PRIVATE_TAR_INPUT_REJECTED')
            require(member.isdir() or member.isfile(), 'UNSAFE_TAR_TYPE')
            require(name not in names, 'DUPLICATE_TAR_MEMBER')
            names.add(name)
            members.append(member)
            if member.isfile():
                require(len(parts) > 1 and 0 <= member.size <= MAX_FILE, 'UNSAFE_TAR_SIZE')
                total += member.size
                require(total <= MAX_TOTAL, 'TAR_TOTAL_SIZE')
                relative = '/'.join(parts[1:])
                sizes[relative] = member.size
                if relative in META_LIMITS:
                    require(member.size <= META_LIMITS[relative], 'RELEASE_METADATA_SIZE')
                    metadata_total += member.size
                    require(metadata_total <= MAX_METADATA_TOTAL, 'RELEASE_METADATA_TOTAL_SIZE')
                if relative == 'SHA256SUMS':
                    require(member.size <= 1 << 20, 'SUMS_SIZE')
                with archive.extractfile(member) as stream:
                    value = hashlib.sha256()
                    data = []
                    for block in iter(lambda: stream.read(1 << 20), b''):
                        value.update(block)
                        if relative == 'SHA256SUMS' or relative in META_LIMITS:
                            data.append(block)
                        elif relative in BINARIES and sum(map(len, data)) < 65536:
                            data.append(block[:65536 - sum(map(len, data))])
                    hashes[relative] = value.hexdigest()
                    if relative == 'SHA256SUMS':
                        sums = b''.join(data).decode('utf-8')
                    elif relative in META_LIMITS:
                        metadata[relative] = b''.join(data)
                    elif relative in BINARIES:
                        headers[relative] = b''.join(data)
    require(sums is not None, 'RELEASE_SUMS_MISSING')
    expected = {}
    for line in sums.splitlines():
        match = re.fullmatch(r'([a-f0-9]{64})  ([A-Za-z0-9_./-]+)', line)
        require(match is not None, 'RELEASE_SUMS_FORMAT')
        name = match[2]
        require(PurePosixPath(name).as_posix() == name and not name.startswith('/')
                and all(part not in ('.', '..') for part in name.split('/'))
                and name != 'SHA256SUMS' and name not in expected, 'RELEASE_SUMS_PATH')
        expected[name] = match[1]
    require(expected and expected == {name: value for name, value in hashes.items() if name != 'SHA256SUMS'},
            'RELEASE_SUMS_MISMATCH')
    require({'blog-server', 'public/index.html'}.issubset(expected), 'RELEASE_CORE_FILES_MISSING')
    verified_metadata(metadata, hashes, sizes, headers, expected_source=expected_source)
    return hashes, members, total


def verified_metadata(metadata, hashes, sizes, headers, *, expected_source=None):
    """新部署必须绑定正式前后端证明；普通 sums 重算不能替代构建回执。"""
    require(set(metadata) == set(META_LIMITS) and BINARIES | {'public/favicon.svg'} <= set(hashes),
            'RELEASE_PROOF_REQUIRED')
    def pairs(items):
        result = {}
        for key, value in items:
            require(key not in result, 'RELEASE_METADATA_DUPLICATE_KEY')
            result[key] = value
        return result
    documents = {name: json.loads(raw, object_pairs_hook=pairs) for name, raw in metadata.items()}
    require(all(isinstance(value, dict) for value in documents.values()), 'RELEASE_METADATA_OBJECT')
    receipt, source, backend = (documents[name] for name in ('FRONTEND-GATE.json', 'SOURCE.json', 'BACKEND-BUILD.json'))
    if expected_source is not None:
        require(all(source.get(key) == value for key, value in expected_source.items()), 'RELEASE_SOURCE_IDENTITY')
    require(type(receipt.get('schema')) is int and receipt['schema'] == 1
            and receipt.get('status') == 'RELEASE_GATE_ENTRY_VERIFIED' and receipt.get('passed') is True,
            'RELEASE_FRONTEND_PROOF_INVALID')
    require(hashes['public/index.html'] == receipt.get('output_html_sha256')
            and hashes['public/favicon.svg'] == receipt.get('favicon_sha256'), 'RELEASE_FRONTEND_IDENTITY_MISMATCH')
    assets = receipt.get('asset_files')
    require(isinstance(assets, dict) and assets
            and {'public/' + name for name in assets} == {name for name in hashes if name.startswith('public/assets/')},
            'RELEASE_FRONTEND_ASSET_SET')
    for name, item in assets.items():
        require(isinstance(name, str) and name.startswith('assets/') and isinstance(item, dict)
                and hashes.get('public/' + name) == item.get('sha256') and type(item.get('bytes')) is int
                and sizes.get('public/' + name) == item['bytes'], 'RELEASE_FRONTEND_ASSET_MISMATCH')
    require(source.get('frontend_gate_receipt_sha256') == hashes['FRONTEND-GATE.json'], 'RELEASE_SOURCE_FRONTEND_MISMATCH')
    for source_key, receipt_key in (('frontend_cdn_manifest_sha256', 'manifest_sha256'),
                                    ('frontend_cdn_acceptance_sha256', 'cdn_acceptance_sha256'),
                                    ('frontend_build_proof_sha256', 'build_proof_sha256')):
        value = receipt.get(receipt_key)
        require(isinstance(value, str) and re.fullmatch(r'[a-f0-9]{64}', value)
                and source.get(source_key) == value, 'RELEASE_SOURCE_FRONTEND_MISMATCH')
    require(source.get('backend_build_proof_sha256') == hashes['BACKEND-BUILD.json'], 'RELEASE_SOURCE_BACKEND_MISMATCH')
    require(type(backend.get('schema')) is int and backend['schema'] == 1
            and backend.get('status') == 'BACKEND_CANDIDATE_BUILT' and backend.get('passed') is True,
            'RELEASE_BACKEND_PROOF_INVALID')
    configuration = backend.get('configuration')
    require(isinstance(configuration, dict) and configuration.get('target') == 'linux/amd64'
            and configuration.get('CGO_ENABLED') == '0', 'RELEASE_BACKEND_TARGET_MISMATCH')
    binaries = backend.get('binaries')
    require(isinstance(binaries, dict) and set(binaries) == BINARIES, 'RELEASE_BACKEND_BINARY_SET')
    for name, item in binaries.items():
        require(isinstance(item, dict) and item.get('target') == 'linux/amd64' and item.get('static') is True
                and type(item.get('bytes')) is int and 0 < item['bytes'] <= MAX_FILE
                and hashes.get(name) == item.get('sha256') and sizes.get(name) == item['bytes'],
                'RELEASE_BACKEND_BINARY_MISMATCH')
        raw = headers[name]
        require(len(raw) >= 64 and raw[:7] == b'\x7fELF\x02\x01\x01', 'RELEASE_BACKEND_EXPECTED_ELF')
        kind, machine = struct.unpack_from('<HH', raw, 16)
        offset = struct.unpack_from('<Q', raw, 32)[0]
        size, count = struct.unpack_from('<HH', raw, 54)
        require(kind in (2, 3) and machine == 62 and size == 56 and 0 < count <= 100
                and offset + size * count <= len(raw), 'RELEASE_BACKEND_ELF_HEADERS')
        kinds = [struct.unpack_from('<I', raw, offset + size * index)[0] for index in range(count)]
        require(1 in kinds and 2 not in kinds and 3 not in kinds, 'RELEASE_BACKEND_EXPECTED_STATIC')


def unpack(path, release):
    hashes, members, total = archive_manifest(path, release)
    releases = regular(ROOT / 'releases', directory=True)
    target = releases / release
    require(not target.exists() and not target.is_symlink(), 'TARGET_ALREADY_EXISTS')
    require(shutil.disk_usage(releases).free >= total + (256 << 20), 'INSUFFICIENT_RELEASE_SPACE')
    target.mkdir(mode=0o755)
    with tarfile.open(path, 'r:gz') as archive:
        for member in members:
            relative = PurePosixPath(member.name.rstrip('/')).parts[1:]
            destination = target.joinpath(*relative)
            regular(destination, directory=member.isdir(), missing=True)
            if member.isdir():
                destination.mkdir(parents=True, exist_ok=True)
            else:
                destination.parent.mkdir(parents=True, exist_ok=True)
                with archive.extractfile(member) as source, destination.open('xb') as output:
                    shutil.copyfileobj(source, output, 1 << 20)
                destination.chmod(0o755 if '/'.join(relative) in ('blog-server', 'bootstrap-admin', 'devcheck') else 0o644)
                require(digest(destination) == hashes['/'.join(relative)], 'EXTRACTED_SHA_MISMATCH')
    return target


def service(*args, timeout=60):
    result = subprocess.run(['systemctl', *args], capture_output=True, text=True, timeout=timeout)
    require(result.returncode == 0, 'SYSTEMCTL_FAILED')
    return result.stdout.strip()


def health(target, binary, index):
    require(digest(target / 'blog-server') == binary and digest(target / 'public/index.html') == index,
            'HEALTH_FILE_IDENTITY_FAILED')
    require(service('is-active', 'yia-blog.service') == 'active', 'SERVICE_NOT_ACTIVE')
    raw_pid = service('show', 'yia-blog.service', '-p', 'MainPID', '--value', timeout=15)
    require(raw_pid.isdigit() and int(raw_pid) > 1, 'INVALID_MAIN_PID')
    process = server_path('/proc/' + raw_pid + '/exe')
    require(process.resolve(strict=True) == target / 'blog-server', 'RUNNING_BINARY_IDENTITY_FAILED')
    value = hashlib.sha256()
    with process.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            value.update(block)
    require(value.hexdigest() == binary, 'RUNNING_BINARY_IDENTITY_FAILED')
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    deadline = time.monotonic() + 20
    while True:
        try:
            with opener.open('http://127.0.0.1:8081/ping', timeout=3) as response:
                require(response.status == 200, 'PING_FAILED')
            break
        except Exception:
            require(time.monotonic() < deadline, 'PING_FAILED')
            time.sleep(0.5)
    for path in ('traffic/summary', 'article/listArticle', 'category/listCategory?pageNum=1&pageSize=20'):
        with opener.open('http://127.0.0.1:8081/api/blog/v1/' + path, timeout=5) as response:
            value = json.loads(response.read(65536))
            require(response.status == 200 and isinstance(value, dict) and value.get('code') == 200, 'BUSINESS_SMOKE_FAILED')


def atomic_link(target):
    current = ROOT / 'current'
    require(current.is_symlink(), 'CURRENT_NOT_SYMLINK')
    regular(ROOT, directory=True)
    temporary = current.with_name('current.new-' + uuid.uuid4().hex)
    try:
        os.symlink(str(target), temporary)
        os.replace(temporary, current)
    finally:
        if temporary.is_symlink():
            temporary.unlink()


def restore(target, binary, index):
    require(digest(target / 'blog-server') == binary and digest(target / 'public/index.html') == index, 'ROLLBACK_TARGET_DRIFT')
    atomic_link(target)
    service('restart', 'yia-blog.service')
    health(target, binary, index)


def backup(plan, plan_sha):
    with locked():
        baseline(plan, 'deploy')
        before = set(path.name for path in regular(BACKUPS, directory=True).iterdir())
    # 备份服务自己持相同锁；不能持锁等待它，否则会自锁。
    service('start', 'yia-blog-backup.service', timeout=300)
    with locked():
        baseline(plan, 'deploy')
        fresh = [path for path in BACKUPS.iterdir() if path.name not in before and path.is_dir()]
        require(len(fresh) == 1, 'NEW_BACKUP_REQUIRED')
        success = regular(fresh[0] / 'success.json')
        require(success.stat().st_size <= 16384, 'BACKUP_RECORD_SIZE')
        require(json.loads(success.read_text()).get('status') == 'BACKUP_OK', 'BACKUP_NOT_OK')
        stage = regular(server_path(plan['stage_dir']), directory=True, missing=True)
        stage.mkdir(parents=True, exist_ok=True)
        receipt = {'plan_sha256': plan_sha, 'at': time.time(), 'backup': fresh[0].name,
                   'success_sha256': digest(success), 'status': 'BACKUP_OK'}
        with (stage / 'backup-receipt.json').open('x') as stream:
            json.dump(receipt, stream)
    return {'status': 'BACKUP_OK'}


def checked_backup(plan, plan_sha):
    path = regular(server_path(plan['stage_dir']) / 'backup-receipt.json')
    require(path.stat().st_size <= 16384, 'BACKUP_RECEIPT_SIZE')
    value = json.loads(path.read_text())
    require(value.get('status') == 'BACKUP_OK' and value.get('plan_sha256') == plan_sha
            and -5 <= time.time() - value.get('at', 0) <= plan['baseline_max_age_seconds'], 'BACKUP_RECEIPT_INVALID')
    name = value.get('backup')
    require(isinstance(name, str) and re.fullmatch(r'[A-Za-z0-9_.-]+', name), 'BACKUP_RECEIPT_PATH')
    require(digest(BACKUPS / name / 'success.json') == value['success_sha256'], 'BACKUP_RECEIPT_DRIFT')


def retain_assets(old, target):
    assets = old / 'public/assets'
    if not assets.exists():
        return
    regular(assets, directory=True)
    inventory = []
    for folder, dirs, files in os.walk(assets, followlinks=False):
        for name in dirs:
            regular(Path(folder) / name, directory=True)
        for name in files:
            source = regular(Path(folder) / name)
            inventory.append(source)
    total = sum(source.stat().st_size for source in inventory)
    require(total <= MAX_TOTAL and shutil.disk_usage(target).free >= total + (256 << 20), 'RETAINED_ASSET_SPACE')
    for source in inventory:
            destination = target / 'public/assets' / source.relative_to(assets)
            regular(destination, missing=True)
            if not destination.exists():
                destination.parent.mkdir(parents=True, exist_ok=True)
                with source.open('rb') as input_stream, destination.open('xb') as output:
                    shutil.copyfileobj(input_stream, output, 1 << 20)
                require(digest(destination) == digest(source), 'RETAINED_ASSET_CHANGED')


def switch(plan, plan_sha):
    with locked():
        baseline(plan, 'deploy')
        checked_backup(plan, plan_sha)
        archive = server_path('/root/' + plan['release_name'] + '.tar.gz')
        require(digest(archive) == plan['tarball_sha256'], 'TARBALL_SHA_MISMATCH')
        target = unpack(archive, plan['release_name'])
        require(digest(target / 'blog-server') == plan['binary_sha256']
                and digest(target / 'public/index.html') == plan['index_sha256'], 'NEW_RELEASE_IDENTITY_FAILED')
        old = server_path(plan['old_release'])
        retain_assets(old, target)
        require(digest(target / 'public/index.html') == plan['index_sha256'], 'INDEX_CHANGED_AFTER_MERGE')
        require(digest(archive) == plan['tarball_sha256'], 'TARBALL_SHA_MISMATCH')
        baseline(plan, 'deploy')
        checked_backup(plan, plan_sha)
        try:
            atomic_link(target)
            service('restart', 'yia-blog.service')
            health(target, plan['binary_sha256'], plan['index_sha256'])
        except Exception:
            try:
                restore(old, plan['old_binary_sha256'], plan['old_index_sha256'])
            except Exception:
                raise ValueError('DEPLOY_ROLLBACK_FAILED') from None
            raise ValueError('DEPLOY_ROLLED_BACK') from None
    return {'status': 'RELEASE_ACTIVATED'}


def rollback(plan):
    with locked():
        baseline(plan, 'rollback')
        target = server_path(plan['target_release'])
        require(digest(target / 'blog-server') == plan['target_binary_sha256']
                and digest(target / 'public/index.html') == plan['target_index_sha256'], 'ROLLBACK_TARGET_DRIFT')
        try:
            restore(target, plan['target_binary_sha256'], plan['target_index_sha256'])
        except Exception:
            try:
                restore(server_path(plan['source_release']), plan['source_binary_sha256'], plan['source_index_sha256'])
            except Exception:
                raise ValueError('ROLLBACK_SOURCE_RESTORE_FAILED') from None
            raise ValueError('ROLLBACK_FAILED_SOURCE_RESTORED') from None
    return {'status': 'ROLLBACK_ACTIVATED'}


def upload(plan, plan_sha, payload):
    with locked():
        baseline(plan, 'deploy')
        checked_backup(plan, plan_sha)
        stage = regular(server_path(plan['stage_dir']), directory=True)
        if payload['kind'] == 'part':
            if payload['index'] == 0:
                require(shutil.disk_usage(stage).free >= plan['tarball_bytes'] * 2 + (256 << 20), 'UPLOAD_SPACE')
            data = base64.b64decode(payload['data'], validate=True)
            require(len(data) <= 128 << 10 and hashlib.sha256(data).hexdigest() == payload['sha256'], 'UPLOAD_PART_INVALID')
            path = stage / ('part-%05d.bin' % payload['index'])
            with path.open('xb') as stream:
                stream.write(data)
            return {'status': 'PART_OK'}
        archive = server_path('/root/' + plan['release_name'] + '.tar.gz')
        require(shutil.disk_usage(stage).free >= plan['tarball_bytes'] + (256 << 20), 'ASSEMBLY_SPACE')
        regular(archive, missing=True)
        require(not archive.exists(), 'UPLOAD_DESTINATION_EXISTS')
        temporary = archive.with_name(archive.name + '.upload-' + plan_sha)
        regular(temporary, missing=True)
        with temporary.open('xb') as output:
            for index in range(payload['parts']):
                path = regular(stage / ('part-%05d.bin' % index))
                require(path.stat().st_size <= 128 << 10, 'UPLOAD_PART_SIZE')
                with path.open('rb') as source:
                    shutil.copyfileobj(source, output, 1 << 20)
            output.flush()
            os.fsync(output.fileno())
        require(digest(temporary) == plan['tarball_sha256'], 'ASSEMBLED_SHA_MISMATCH')
        os.replace(temporary, archive)
        return {'status': 'TARBALL_VERIFIED'}


def run_action(plan, operation, action, plan_sha, job_id, payload=None):
    try:
        if action == 'baseline':
            with locked():
                baseline(plan, operation)
            result = {'status': 'BASELINE_VERIFIED'}
        elif action == 'backup':
            if payload == {'resume': True}:
                with locked():
                    baseline(plan, 'deploy')
                    checked_backup(plan, plan_sha)
                result = {'status': 'BACKUP_OK'}
            else:
                result = backup(plan, plan_sha)
        elif action == 'stream':
            result = stream_archive(plan, plan_sha, job_id, payload['resume'])
        elif action in ('part', 'assemble'):
            result = upload(plan, plan_sha, payload)
        elif action == 'switch':
            result = switch(plan, plan_sha)
        elif action == 'rollback':
            result = rollback(plan)
        else:
            raise ValueError('UNKNOWN_ACTION')
        result.update(plan_sha256=plan_sha, job_id=job_id, at=time.time(), read_only=action == 'baseline')
        print(json.dumps(result), flush=True)
        return 0
    except Exception as error:
        code = str(error) if isinstance(error, ValueError) and re.fullmatch(r'[A-Z_]+', str(error)) else type(error).__name__
        print(json.dumps({'status': 'ACTION_FAILED', 'code': code, 'plan_sha256': plan_sha,
                          'job_id': job_id, 'at': time.time(), 'read_only': action == 'baseline'}), flush=True)
        return 1
