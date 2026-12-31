"""仅由登录助手发送到目标机的只读检查。标准输出禁止原始配置和服务诊断。"""
import hashlib
import json
from pathlib import Path
import re
import shutil
import stat
import subprocess
import time

REQUIRED = ('/etc/yia-blog/config.prod.yaml', '/etc/systemd/system/yia-blog.service')
OPTIONAL = ('/etc/yia-blog/ai-provider.env', '/etc/yia-blog/model-keys.env',
            '/etc/systemd/system/yia-blog.service.d/30-model-keys.conf',
            '/etc/yia-blog/quote-service.env', '/etc/systemd/system/yia-blog.service.d/92-quote-provider.conf',
            '/etc/systemd/system/yia-blog-quote.service')
NGINX = ('/etc/yia-blog/nginx-domain.conf', '/etc/yia-blog/nginx-https.conf',
         '/etc/yia-blog/nginx-loopback.conf')


def check(condition):
    if not condition:
        raise ValueError('BASELINE_UNCONFIRMED')


def fingerprint(path):
    for parent in path.parents:
        check(stat.S_ISDIR(parent.lstat().st_mode))
    before = path.lstat()
    check(stat.S_ISREG(before.st_mode) and before.st_nlink == 1 and before.st_size <= 128 << 20)
    value = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            value.update(block)
    after = path.lstat()
    check((before.st_ino, before.st_size, before.st_mtime_ns, before.st_ctime_ns) ==
          (after.st_ino, after.st_size, after.st_mtime_ns, after.st_ctime_ns))
    return value.hexdigest()


def systemctl(*args):
    return subprocess.run(['systemctl', *args], check=True, timeout=10, capture_output=True,
                          text=True).stdout.strip()


def partial_state(stage, release, sha, size, plan_sha):
    """恢复登录仅取证。真正续传前在共用锁内再次核查备份及前缀。"""
    check(re.fullmatch(r'/root/staging-yia-blog-[0-9]{8}-[0-9]{6}', stage))
    check(release == stage.removeprefix('/root/staging-') + '-linux-amd64')
    check(re.fullmatch('[a-f0-9]{64}', sha))
    for path in (Path('/root') / (release + '.tar.gz'), Path('/srv/yia-blog/releases') / release):
        try:
            path.lstat()
        except FileNotFoundError:
            continue
        raise ValueError('TARGET_ALREADY_EXISTS')
    receipt = Path(stage) / 'backup-receipt.json'
    check(receipt.lstat().st_size <= 16384)
    before = fingerprint(receipt)
    data = json.loads(receipt.read_bytes())
    check(fingerprint(receipt) == before and data['plan_sha256'] == plan_sha and data['status'] == 'BACKUP_OK')
    check(-5 <= time.time() - data['at'] <= 1800)
    check(re.fullmatch('[a-zA-Z0-9_.-]+', data['backup']) and data['backup'] not in ('.', '..'))
    check(fingerprint(Path('/var/backups/yia-blog/daily') / data['backup'] / 'success.json') == data['success_sha256'])
    part = Path(stage) / (sha + '.partial')
    offset = part.lstat().st_size
    check(0 <= offset <= size)
    return dict(offset=offset, prefix=fingerprint(part), plan_sha256=plan_sha)


def collect(challenge):
    at = time.time()
    current = Path('/srv/yia-blog/current')
    release = current.resolve(strict=True)
    check(current.is_symlink() and re.fullmatch(
        r'/srv/yia-blog/releases/yia-blog-[0-9]{8}-[0-9]{6}-linux-amd64', str(release)))
    binary = fingerprint(release / 'blog-server')
    index = fingerprint(release / 'public/index.html')
    for name in ('yia-blog', 'mysql', 'redis-server', 'nginx'):
        check(systemctl('is-active', name + '.service') == 'active')
    pid = int(systemctl('show', 'yia-blog.service', '-p', 'MainPID', '--value'))
    check(pid > 1 and Path('/proc', str(pid), 'exe').resolve(strict=True) == release / 'blog-server')
    protected = {path: fingerprint(Path(path)) for path in REQUIRED}
    configs = []
    for name in OPTIONAL + NGINX:
        path = Path(name)
        try:
            path.lstat()
        except FileNotFoundError:
            continue
        protected[name] = fingerprint(path)
        if name in NGINX:
            check(path.stat().st_size <= 1 << 20)
            configs.append(re.sub(r'#[^\n]*', '', path.read_text(encoding='utf8')))
            check(fingerprint(path) == protected[name])
    check(bool(configs))
    config = '\n'.join(configs)
    features = {name: bool(re.search(pattern, config, re.I)) for name, pattern in (
        ('real_ip', r'\bproxy_set_header\s+X-Real-IP\s+'),
        ('upgrade', r'\bproxy_set_header\s+Upgrade\s+'),
        ('buffering_off', r'\bproxy_buffering\s+off\s*;'))}
    space = {p: shutil.disk_usage(p).free for p in ('/root', '/srv/yia-blog', '/var/backups/yia-blog')}
    check(current.resolve(strict=True) == release)
    return dict(status='BASELINE_CAPTURED', read_only=True, challenge=challenge, at=at,
                old_release=str(release), old_binary_sha256=binary, old_index_sha256=index,
                protected_hashes=protected, pid=pid, services_active=True, nginx=features, free=space)
