#!/usr/bin/env python3
"""生成跨平台发布归档；不把 Windows 的 0666/0777 权限带到服务器。"""

import argparse
import hashlib
import json
from pathlib import Path
import re
import stat
import tarfile


def need(condition, message):
    if not condition:
        raise ValueError(message)


def regular(path):
    for item in (path, *path.parents):
        info = item.lstat()
        need(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
             '发布输入不允许链接或 reparse 点')
    need(path.is_file() and path.stat().st_size <= 128 << 20, '发布输入须为有界普通文件')
    return path


def digest(path):
    path = regular(path)
    before = path.stat()
    value = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            value.update(block)
    after = path.stat()
    need((before.st_dev, before.st_ino, before.st_size, before.st_mtime_ns) ==
         (after.st_dev, after.st_ino, after.st_size, after.st_mtime_ns), '发布输入读取期间发生变化')
    return value.hexdigest()


def verified_backend(release, actual, source):
    """新发布包独立绑定后端证明；历史仅前端回执的归档保持可复核。"""
    proof_hash = source.get('backend_build_proof_sha256')
    if proof_hash is None and 'BACKEND-BUILD.json' not in actual:
        return
    need(isinstance(proof_hash, str) and re.fullmatch(r'[a-f0-9]{64}', proof_hash)
         and actual.get('BACKEND-BUILD.json') == proof_hash, '后端构建证明与发布来源不一致')
    proof = json.loads(regular(release / 'BACKEND-BUILD.json').read_bytes())
    need(type(proof.get('schema')) is int and proof['schema'] == 1
         and proof.get('status') == 'BACKEND_CANDIDATE_BUILT' and proof.get('passed') is True,
         '发布包缺少有效后端构建证明')
    configuration = proof.get('configuration')
    need(isinstance(configuration, dict) and configuration.get('target') == 'linux/amd64'
         and configuration.get('CGO_ENABLED') == '0', '后端构建目标不一致')
    binaries = proof.get('binaries')
    need(isinstance(binaries, dict) and set(binaries) == {'blog-server', 'bootstrap-admin', 'devcheck'},
         '后端构建证明缺少完整二进制集合')
    for name, item in binaries.items():
        need(isinstance(item, dict) and item.get('target') == 'linux/amd64'
             and item.get('static') is True and type(item.get('bytes')) is int
             and 0 < item['bytes'] <= 128 << 20 and actual.get(name) == item.get('sha256')
             and regular(release / name).stat().st_size == item['bytes'], '归档前后端二进制发生变化')


def verified_files(release):
    sums = regular(release / 'SHA256SUMS').read_text(encoding='utf-8')
    expected = {}
    for line in sums.splitlines():
        match = re.fullmatch(r'([a-f0-9]{64})  ([A-Za-z0-9_./-]+)', line)
        need(match is not None, '发布哈希清单格式错误')
        name = match[2]
        need(name not in expected and '..' not in Path(name).parts and not Path(name).is_absolute()
             and name != 'SHA256SUMS', '发布哈希清单路径错误或重复')
        expected[name] = match[1]
    actual = {}
    for item in release.rglob('*'):
        info = item.lstat()
        need(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
             '发布包不允许链接或 reparse 点')
        if item.is_file():
            actual[item.relative_to(release).as_posix()] = digest(item)
        else:
            need(item.is_dir(), '发布包不允许特殊文件')
    need(expected and {key: value for key, value in actual.items() if key != 'SHA256SUMS'} == expected,
         '发布内容与 SHA256SUMS 不一致')
    receipt = json.loads(regular(release / 'FRONTEND-GATE.json').read_bytes())
    source = json.loads(regular(release / 'SOURCE.json').read_bytes())
    verified_backend(release, actual, source)
    need(receipt.get('status') == 'RELEASE_GATE_ENTRY_VERIFIED' and receipt.get('passed') is True,
         '发布包缺少有效前端检查回执')
    need(actual.get('public/index.html') == receipt.get('output_html_sha256')
         and actual.get('public/favicon.svg') == receipt.get('favicon_sha256'), '归档前入口或图标发生变化')
    assets = receipt.get('asset_files')
    need(isinstance(assets, dict) and assets, '前端回执缺少资源指纹')
    for name, item in assets.items():
        need(isinstance(name, str) and name.startswith('assets/') and '..' not in Path(name).parts
             and isinstance(item, dict) and actual.get('public/' + name) == item.get('sha256'),
             '归档前资源发生变化')
    need(source.get('frontend_gate_receipt_sha256') == actual['FRONTEND-GATE.json']
         and source.get('frontend_cdn_manifest_sha256') == receipt.get('manifest_sha256')
         and source.get('frontend_cdn_acceptance_sha256') == receipt.get('cdn_acceptance_sha256')
         and source.get('frontend_build_proof_sha256') == receipt.get('build_proof_sha256'),
         '发布来源与前端检查回执不一致')
    return actual


def verified_archive(archive, release, expected):
    seen = {}
    with tarfile.open(archive, mode='r:gz') as package:
        for member in package:
            need(member.isdir() or member.isfile(), '归档出现链接或特殊文件')
            need(member.name == release.name or member.name.startswith(release.name + '/'), '归档路径越界')
            if member.isfile():
                name = member.name[len(release.name) + 1:]
                need(name in expected and name not in seen and member.size <= 128 << 20,
                     '归档文件集合不一致')
                value = hashlib.sha256()
                with package.extractfile(member) as stream:
                    for block in iter(lambda: stream.read(1 << 20), b''):
                        value.update(block)
                seen[name] = value.hexdigest()
    need(seen == expected, '归档内容与已验证发布包不一致')


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("release_dir", type=Path)
    args = parser.parse_args()
    release = args.release_dir.absolute()
    if not release.is_dir() or not re.fullmatch(r"yia-blog-\d{8}-\d{6}-linux-amd64", release.name):
        parser.error("需要一个有效的 Linux 发布目录")
    archive = release.with_name(release.name + ".tar.gz")
    expected = verified_files(release)
    executables = {release.name + "/" + name for name in ("blog-server", "bootstrap-admin", "devcheck")}

    def permissions(info):
        if not (info.isfile() or info.isdir()):
            raise ValueError("发布包不允许软链接、硬链接或设备文件：" + info.name)
        info.uid = info.gid = 0
        info.uname = info.gname = "root"
        info.mode = 0o755 if info.isdir() or info.name in executables else 0o644
        info.mtime = int(info.mtime)
        info.pax_headers = {}
        return info

    with tarfile.open(archive, mode="x:gz", format=tarfile.PAX_FORMAT) as package:
        package.add(release, arcname=release.name, recursive=True, filter=permissions)
    verified_archive(archive, release, expected)
    need(verified_files(release) == expected, '归档期间发布目录发生变化')
    print(archive)


if __name__ == "__main__":
    main()
