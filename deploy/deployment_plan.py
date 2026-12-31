"""部署与独立回滚计划的固定字段、路径和公开归档输入校验。"""
import hashlib
import json
from pathlib import Path
import re
import stat
import time

RELEASE = r'yia-blog-[0-9]{8}-[0-9]{6}-linux-amd64'
HASH = r'[a-f0-9]{64}'
BASE_FIELDS = {'schema', 'protected_hashes', 'baseline_at', 'baseline_max_age_seconds'}
DEPLOY_FIELDS = BASE_FIELDS | {'release_name', 'tarball_path', 'tarball_sha256', 'tarball_bytes', 'binary_sha256',
                               'index_sha256', 'old_release', 'old_binary_sha256', 'old_index_sha256', 'stage_dir'}
ROLLBACK_FIELDS = BASE_FIELDS | {'source_release', 'source_binary_sha256', 'source_index_sha256',
                                 'target_release', 'target_binary_sha256', 'target_index_sha256'}


def need(condition, code):
    if not condition:
        raise ValueError(code)


def local(value, directory=False, missing=False):
    path = Path(value).absolute()
    need(not str(path).startswith(('\\\\', '//')) and '..' not in path.parts, 'UNSAFE_LOCAL_PATH')
    for item in (path, *path.parents):
        try:
            info = item.lstat()
        except FileNotFoundError:
            need(missing or item != path, 'LOCAL_INPUT_MISSING')
            continue
        need(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
             'LOCAL_LINK_REJECTED')
        if item == path:
            need(stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode), 'LOCAL_INPUT_TYPE')
        else:
            need(stat.S_ISDIR(info.st_mode), 'LOCAL_PARENT_TYPE')
    return path


def read(path, limit=1 << 20):
    path = local(path)
    before = path.stat()
    need(before.st_size <= limit and before.st_nlink == 1, 'LOCAL_INPUT_SIZE_OR_HARDLINK')
    raw = path.read_bytes()
    after = path.stat()
    signature = lambda value: (value.st_dev, value.st_ino, value.st_size, value.st_mtime_ns, value.st_ctime_ns)
    need(signature(before) == signature(after) and len(raw) == before.st_size, 'LOCAL_INPUT_CHANGED')
    return raw


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def encoded(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + '\n'


def document(path, limit=1 << 20):
    def pairs(items):
        result = {}
        for key, value in items:
            need(key not in result, 'DUPLICATE_JSON_KEY')
            result[key] = value
        return result
    value = json.loads(read(path, limit), object_pairs_hook=pairs)
    need(isinstance(value, dict), 'EXPECTED_JSON_OBJECT')
    return value


def validate(plan, operation, run, archive_check):
    fields = DEPLOY_FIELDS if operation == 'deploy' else ROLLBACK_FIELDS
    need(isinstance(plan, dict) and set(plan) == fields and type(plan.get('schema')) is int
         and plan['schema'] == 1, 'PLAN_FIELDS')
    need(type(plan['baseline_at']) in (int, float) and type(plan['baseline_max_age_seconds']) is int
         and 1 <= plan['baseline_max_age_seconds'] <= 3600
         and -5 <= time.time() - plan['baseline_at'] <= plan['baseline_max_age_seconds'], 'PLAN_BASELINE_EXPIRED')
    for key in fields:
        if key.endswith('_sha256'):
            need(isinstance(plan[key], str) and re.fullmatch(HASH, plan[key]), 'PLAN_HASH')
    for key in ('old_release',) if operation == 'deploy' else ('source_release', 'target_release'):
        need(isinstance(plan[key], str) and re.fullmatch('/srv/yia-blog/releases/' + RELEASE, plan[key]), 'PLAN_RELEASE_PATH')
    protected = plan['protected_hashes']
    required = {'/etc/yia-blog/config.prod.yaml', '/etc/systemd/system/yia-blog.service'}
    need(isinstance(protected, dict) and required <= set(protected) and len(protected) <= 64, 'PLAN_PROTECTED_FIELDS')
    for path, value in protected.items():
        need(isinstance(path, str) and (re.fullmatch(r'/etc/yia-blog/[A-Za-z0-9_.-]+', path)
             or re.fullmatch(r'/etc/systemd/system/yia-blog(?:-quote)?\.service', path)
             or re.fullmatch(r'/etc/systemd/system/yia-blog(?:-quote)?\.service\.d/[A-Za-z0-9_.-]+', path))
             and isinstance(value, str) and re.fullmatch(HASH, value), 'PLAN_PROTECTED_PATH_OR_HASH')
    if operation == 'rollback':
        need(plan['source_release'] != plan['target_release'], 'PLAN_ROLLBACK_EQUALS_SOURCE')
        return plan
    need(isinstance(plan['release_name'], str) and re.fullmatch(RELEASE, plan['release_name']), 'PLAN_RELEASE_NAME')
    need(not plan['old_release'].endswith('/' + plan['release_name']), 'PLAN_RELEASE_EQUALS_BASELINE')
    need(isinstance(plan['stage_dir'], str) and re.fullmatch(r'/root/staging-yia-blog-[0-9]{8}-[0-9]{6}', plan['stage_dir']), 'PLAN_STAGE_PATH')
    need(isinstance(plan['tarball_path'], str) and Path(plan['tarball_path']).is_absolute(), 'PLAN_ARCHIVE_ABSOLUTE_PATH')
    archive = local(plan['tarball_path'])
    need(archive.is_relative_to(run) and archive.name == plan['release_name'] + '.tar.gz', 'PLAN_ARCHIVE_OUTSIDE_RUN')
    need(type(plan['tarball_bytes']) is int and 1 <= plan['tarball_bytes'] <= 128 << 20
         and archive.stat().st_size == plan['tarball_bytes'], 'PLAN_ARCHIVE_SIZE')
    before = archive.stat()
    need(before.st_nlink == 1, 'LOCAL_INPUT_SIZE_OR_HARDLINK')
    value = hashlib.sha256()
    with archive.open('rb') as source:
        remaining = plan['tarball_bytes']
        while remaining:
            block = source.read(min(1 << 20, remaining))
            need(block, 'LOCAL_INPUT_CHANGED')
            remaining -= len(block)
            value.update(block)
        need(not source.read(1), 'LOCAL_INPUT_CHANGED')
    after = archive.stat()
    need((before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns, before.st_ctime_ns) ==
         (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns, after.st_ctime_ns), 'LOCAL_INPUT_CHANGED')
    need(value.hexdigest() == plan['tarball_sha256'], 'PLAN_ARCHIVE_SHA')
    hashes, _, _ = archive_check(archive, plan['release_name'])
    need(hashes['blog-server'] == plan['binary_sha256'] and hashes['public/index.html'] == plan['index_sha256'],
         'PLAN_ARCHIVE_IDENTITY')
    return plan
