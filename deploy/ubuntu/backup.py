#!/usr/bin/env python3
"""Daily coherent backup. Never restores the live database or Redis."""
import argparse
import fcntl
import hashlib
import itertools
import json
import os
from pathlib import Path
import re
import resource
import shutil
import signal
import stat
import subprocess
import sys
import tarfile
import time
import uuid

SERVICE = 'yia-blog.service'
CONTAINER = 'yia-blog-mysql'
CLIENT = '--defaults-extra-file=/run/secrets/mysql-client.cnf'
ROOT = Path('/var/backups/yia-blog/daily')
UPLOADS = Path('/var/lib/yia-blog/uploads')
AI_PRIVATE = Path('/var/lib/yia-blog/ai')
MARKER = Path('/run/yia-blog-backup-resume.json')
BOOT_ID = Path('/proc/sys/kernel/random/boot_id')
LOCKS = [Path('/run/yia-blog-deploy.lock'), Path('/run/yia-blog-acme/renew.lock')]
SQL_LIMIT = 512 * 1024 * 1024
UPLOAD_LIMIT = 1024 * 1024 * 1024
CONFIG_LIMIT = 128 * 1024 * 1024
FILE_LIMIT = 50000
NAME = re.compile(r'^\d{8}T\d{6}Z_[a-f0-9]{8}$')
OWNER = 'yia-blog-daily-v1'
PAYLOADS = ('database.sql', 'uploads.tar', 'protected-config.tar')
PHASE = 'preflight'

class Failure(RuntimeError):
    """Only fixed diagnostics; never include subprocess output."""

def require(value, message):
    if not value:
        raise Failure(message)

def run(args, *, data=None, output=None, timeout=60, output_limit=None):
    # Only the child writing a snapshot receives the file-size ceiling.
    options = {}
    if output_limit is not None:
        options['preexec_fn'] = lambda: resource.setrlimit(resource.RLIMIT_FSIZE, (output_limit, output_limit))
    result = subprocess.run(args, input=data, stdout=output if output is not None else subprocess.PIPE,
                            stderr=subprocess.PIPE, timeout=timeout, check=False, **options)
    require(result.returncode == 0, 'command failed: ' + Path(args[0]).name)
    return result.stdout

def active():
    return run(['systemctl', 'show', '--property=ActiveState', '--value', SERVICE]).strip() == b'active'

def sql(statement):
    return run(['docker', 'exec', '-i', CONTAINER, 'mysql', CLIENT, '--batch', '--raw',
                '--skip-column-names'], data=statement.encode()).decode().strip()

def digest(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()

def secure_directory(path, create=False):
    for ancestor in [path, *path.parents]:
        if ancestor.exists() or ancestor.is_symlink():
            info = ancestor.lstat()
            require(stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o022,
                    'unsafe directory ancestry')
    if create and not path.exists():
        path.mkdir(mode=0o700, parents=True)
    if path.exists():
        require(stat.S_IMODE(path.stat().st_mode) == 0o700, 'protected directory must be mode 0700')

def safe_file(path):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o077,
            'unsafe protected file')
    return info

class Locks:
    def __init__(self, paths=None):
        self.paths = LOCKS if paths is None else paths

    def __enter__(self):
        self.descriptors = []
        try:
            for path in self.paths:
                if not path.parent.exists():
                    secure_directory(path.parent, create=True)
                parent = path.parent.lstat()
                require(stat.S_ISDIR(parent.st_mode) and parent.st_uid == 0 and not parent.st_mode & 0o022,
                        'unsafe lock parent')
                descriptor = os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
                self.descriptors.append(descriptor)
                info = os.fstat(descriptor)
                require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o022,
                        'unsafe lock file')
                try:
                    fcntl.flock(descriptor, fcntl.LOCK_EX | fcntl.LOCK_NB)
                except BlockingIOError:
                    raise Failure('deployment, backup or renewal lock is busy') from None
            return self
        except BaseException:
            self.__exit__(None, None, None)
            raise

    def __exit__(self, *_args):
        for descriptor in reversed(self.descriptors):
            os.close(descriptor)
        self.descriptors = []

def inventory(path, limit, allow_links=False):
    require(path.is_dir() and not path.is_symlink(), 'snapshot root must be a real directory')
    count, total = 0, 0
    for current in itertools.chain((path,), path.rglob('*')):
        info = current.lstat()
        count += 1
        require(count <= FILE_LIMIT, 'snapshot file count limit exceeded')
        require(stat.S_ISREG(info.st_mode) or stat.S_ISDIR(info.st_mode)
                or (allow_links and stat.S_ISLNK(info.st_mode)), 'unsupported snapshot file type')
        if stat.S_ISREG(info.st_mode):
            total += info.st_size
        require(total <= limit, 'snapshot size limit exceeded')
    return total

def config_paths():
    require(Path('/etc/yia-blog/config.prod.yaml').is_file(), 'production configuration missing')
    paths = [Path('/etc/yia-blog')]
    # 与配置一起保存私有记忆和资料，沿用服务暂停后的同一备份时点。
    if AI_PRIVATE.exists() or AI_PRIVATE.is_symlink():
        require(AI_PRIVATE.is_dir() and not AI_PRIVATE.is_symlink(), 'AI backup root must be a real directory')
        paths.append(AI_PRIVATE)
    for raw in ('/etc/nginx/nginx.conf', '/etc/nginx/mime.types',
                '/etc/nginx/conf.d/default.conf', '/etc/nginx/conf.d/yia-blog.conf', '/etc/sing-box/nginx.conf'):
        path = Path(raw)
        if path.exists() or path.is_symlink():
            paths.append(path)
    paths.extend(sorted(Path('/usr/local/libexec').glob('yia-blog*.py')))
    paths.extend(sorted(Path('/etc/systemd/system').glob('yia-blog*.service')))
    paths.extend(sorted(Path('/etc/systemd/system').glob('yia-blog*.timer')))
    total = 0
    for path in paths:
        info = path.lstat()
        if stat.S_ISDIR(info.st_mode):
            total += inventory(path, CONFIG_LIMIT, allow_links=True)
        else:
            require(stat.S_ISREG(info.st_mode) or stat.S_ISLNK(info.st_mode), 'unsupported config file type')
            total += info.st_size
    require(total <= CONFIG_LIMIT, 'configuration size limit exceeded')
    return paths, total

def schema():
    rows = [row.split('\t') for row in sql(
        "SELECT TABLE_NAME,TABLE_TYPE,COALESCE(ENGINE,'') FROM information_schema.TABLES "
        "WHERE TABLE_SCHEMA='yia_blog' ORDER BY TABLE_NAME;").splitlines()]
    require(rows and all(len(row) == 3 and row[1:] == ['BASE TABLE', 'InnoDB'] for row in rows),
            'only InnoDB base tables are supported')
    for table, column in (('TRIGGERS', 'TRIGGER_SCHEMA'), ('ROUTINES', 'ROUTINE_SCHEMA'), ('EVENTS', 'EVENT_SCHEMA')):
        require(sql(f"SELECT COUNT(*) FROM information_schema.{table} WHERE {column}='yia_blog';") == '0',
                'triggers, routines and events need a separate backup plan')
    require(all(re.fullmatch(r'[A-Za-z0-9_]+', row[0]) for row in rows), 'unsupported table identifier')
    return [row[0] for row in rows]

def preflight():
    require(os.geteuid() == 0, 'root required')
    require(not MARKER.exists() and not MARKER.is_symlink(), 'pending service recovery; run --recover first')
    require(active(), 'blog service must already be active')
    secure_directory(ROOT)
    require(sql('SELECT 1;') == '1', 'MySQL is not ready')
    tables = schema()
    upload_bytes = inventory(UPLOADS, UPLOAD_LIMIT)
    paths, config_bytes = config_paths()
    needed = 2 * (upload_bytes + config_bytes + SQL_LIMIT) + 256 * 1024 * 1024
    probe = ROOT
    while not probe.exists():
        probe = probe.parent
    require(shutil.disk_usage(probe).free >= needed, 'insufficient disk space for bounded snapshot')
    return {'table_count': len(tables), 'tables': tables, 'upload_bytes': upload_bytes,
            'config_paths': [str(path) for path in paths], 'required_free_bytes': needed}

def mark_resume():
    with MARKER.open('x', encoding='utf-8') as stream:
        json.dump({'owner': OWNER, 'service': SERVICE, 'boot_id': BOOT_ID.read_text(encoding='utf-8').strip()}, stream)
        stream.flush()
        os.fsync(stream.fileno())

def recover():
    require(os.geteuid() == 0, 'root required')
    if not MARKER.exists() and not MARKER.is_symlink():
        return False
    require(safe_file(MARKER).st_size < 4096, 'invalid recovery marker')
    saved = json.loads(MARKER.read_text(encoding='utf-8'))
    require(saved == {'owner': OWNER, 'service': SERVICE, 'boot_id': BOOT_ID.read_text(encoding='utf-8').strip()},
            'recovery marker does not belong to this boot')
    run(['systemctl', 'start', SERVICE], timeout=30)
    require(active(), 'blog failed to resume')
    run(['curl', '--fail', '--silent', '--max-time', '15', '--retry', '3', '--retry-connrefused',
         '--retry-delay', '1', 'http://127.0.0.1:8081/ping'], timeout=25)
    MARKER.unlink()
    return True

def recover_orphan():
    # The deployment lock proves no backup still owns the resume marker.
    with Locks(paths=[LOCKS[0]]):
        return recover()


def snapshot(folder, settings):
    global PHASE
    pause_started = time.monotonic()
    mark_resume()  # Before stop: an interrupted stop must also be recovered.
    try:
        PHASE = 'stop_blog'
        run(['systemctl', 'stop', SERVICE], timeout=30)
        require(run(['systemctl', 'show', '--property=ActiveState', '--value', SERVICE]).strip() == b'inactive',
                'blog did not stop')
        PHASE = 'snapshot_database'
        with (folder / 'database.sql').open('xb') as output:
            run(['docker', 'exec', CONTAINER, 'mysqldump', CLIENT, '--single-transaction', '--no-tablespaces',
                 '--set-gtid-purged=OFF', '--column-statistics=0', '--skip-comments', '--skip-add-locks',
                 '--skip-lock-tables', '--skip-triggers', '--skip-dump-date', '--order-by-primary',
                 '--complete-insert', '--hex-blob', 'yia_blog'], output=output, timeout=90, output_limit=SQL_LIMIT)
        require(0 < (folder / 'database.sql').stat().st_size <= SQL_LIMIT, 'SQL snapshot size limit exceeded')
        settings['table_rows'] = {table: int(sql('SELECT COUNT(*) FROM yia_blog.`' + table + '`;'))
                                  for table in settings['tables']}
        PHASE = 'snapshot_uploads'
        inventory(UPLOADS, UPLOAD_LIMIT)
        run(['tar', '--acls', '--xattrs', '-cpf', str(folder / 'uploads.tar'),
             '-C', str(UPLOADS.parent), UPLOADS.name], timeout=90)
        settings['upload_hashes'] = {path.relative_to(UPLOADS).as_posix(): digest(path)
                                     for path in sorted(UPLOADS.rglob('*')) if path.is_file()}
        PHASE = 'snapshot_configuration'
        run(['tar', '--acls', '--xattrs', '-cpf', str(folder / 'protected-config.tar'), '-C', '/',
             *[path.lstrip('/') for path in settings['config_paths']]], timeout=45)
    finally:
        signal.alarm(0)
        recover()  # Marker is retained if health/restart fails; ExecStopPost retries.
        settings['snapshot_pause_seconds'] = round(time.monotonic() - pause_started, 3)

def validate_archive(path, manifest):
    expected = {name: manifest['sha256'][name] for name in PAYLOADS}
    expected['manifest.json'] = None
    seen = set()
    with tarfile.open(str(path), 'r|gz') as archive:
        for member in archive:
            require(member.isfile() and member.name in expected and member.name not in seen,
                    'unexpected archive member')
            require(member.size <= SQL_LIMIT + UPLOAD_LIMIT + CONFIG_LIMIT, 'archive member too large')
            seen.add(member.name)
            with archive.extractfile(member) as stream:
                if member.name == 'manifest.json':
                    require(member.size <= 16 * 1024 * 1024 and json.load(stream) == manifest, 'manifest mismatch')
                else:
                    require(hashlib.file_digest(stream, 'sha256').hexdigest() == expected[member.name],
                            'archive checksum mismatch')
    require(seen == set(expected), 'missing archive member')

def prune():
    candidates = []
    for folder in ROOT.iterdir():
        if not NAME.fullmatch(folder.name) or folder.is_symlink() or not folder.is_dir():
            continue
        info = folder.lstat()
        if info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o700:
            continue
        entries = list(folder.iterdir())
        if {entry.name for entry in entries} != {'snapshot.tar.gz', 'success.json'}:
            continue
        if any(entry.is_symlink() or not entry.is_file() for entry in entries):
            continue
        try:
            for entry in entries:
                safe_file(entry)
            require((folder / 'success.json').stat().st_size < 16384, 'invalid success record')
            record = json.loads((folder / 'success.json').read_text(encoding='utf-8'))
            require(isinstance(record, dict), 'unknown backup')
            require(record.get('owner') == OWNER and record.get('name') == folder.name
                    and record.get('status') == 'BACKUP_OK'
                    and record.get('archive_sha256') == digest(folder / 'snapshot.tar.gz'), 'unknown backup')
        except (Failure, ValueError, OSError):
            continue
        candidates.append(folder)
    for folder in sorted(candidates)[:-7]:
        # No recursive deletion: only validated owned files, then the empty directory.
        (folder / 'snapshot.tar.gz').unlink()
        (folder / 'success.json').unlink()
        folder.rmdir()

def interrupted(_signum, _frame):
    raise Failure('backup deadline or termination signal received')

def sync_path(path):
    descriptor = os.open(path, os.O_RDONLY)
    try:
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def backup():
    global PHASE
    started = time.monotonic()
    with Locks():
        settings = preflight()
        secure_directory(ROOT, create=True)
        name = time.strftime('%Y%m%dT%H%M%SZ', time.gmtime()) + '_' + uuid.uuid4().hex[:8]
        folder = ROOT / (name + '.partial')
        folder.mkdir(mode=0o700)
        signal.alarm(240)
        snapshot(folder, settings)
        signal.alarm(300)
        PHASE = 'compress_and_verify'
        manifest = {'owner': OWNER, 'name': name, 'table_count': settings['table_count'],
                    'table_rows': settings['table_rows'], 'upload_hashes': settings['upload_hashes'],
                    'config_paths': settings['config_paths'], 'release': str(Path('/srv/yia-blog/current').resolve()),
                    'consistency': 'Go stopped during SQL/uploads/config snapshot; exclude other writers',
                    'excluded': ['Redis cache and sessions', 'release executables'],
                    'sha256': {name: digest(folder / name) for name in PAYLOADS}}
        (folder / 'manifest.json').write_text(json.dumps(manifest, indent=2) + '\n', encoding='utf-8')
        archive = folder / 'snapshot.tar.gz'
        with tarfile.open(str(archive), 'w|gz') as target:
            for item in (*PAYLOADS, 'manifest.json'):
                target.add(folder / item, arcname=item, recursive=False)
        validate_archive(archive, manifest)
        record = {'owner': OWNER, 'name': name, 'archive_sha256': digest(archive),
                  'archive_bytes': archive.stat().st_size, 'status': 'BACKUP_OK',
                  'elapsed_seconds': round(time.monotonic() - started, 3),
                  'snapshot_pause_seconds': settings['snapshot_pause_seconds']}
        (folder / 'success.json').write_text(json.dumps(record) + '\n', encoding='utf-8')
        for item in (*PAYLOADS, 'manifest.json'):
            (folder / item).unlink()
        # Persist payload before publishing the success directory.
        sync_path(archive)
        sync_path(folder / 'success.json')
        sync_path(folder)
        folder.rename(ROOT / name)
        sync_path(ROOT)
        PHASE = 'retention'
        prune()
        signal.alarm(0)
        return record

def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    group = parser.add_mutually_exclusive_group()
    group.add_argument('--check', action='store_true', help='read-only preflight; no locks or files created')
    group.add_argument('--recover', action='store_true', help='resume only a service stopped by this task')
    args = parser.parse_args()
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGALRM, interrupted)
    try:
        if args.check:
            result = {'status': 'PREFLIGHT_OK', **preflight()}
        elif args.recover:
            result = {'status': 'RECOVERY_OK', 'resumed': recover_orphan()}
        else:
            result = backup()
        print(json.dumps(result))
        return 0
    except Exception as error:
        print(json.dumps({'status': 'BACKUP_FAILED', 'phase': PHASE,
                          'reason': str(error) if isinstance(error, Failure) else 'unexpected error; raw details suppressed'}))
        return 1
    finally:
        signal.alarm(0)

if __name__ == '__main__':
    sys.exit(main())
