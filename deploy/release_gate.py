"""核验同一构建的 CDN 回执并固定发布入口；仅本机读写，不联网或发布。"""
import argparse
import hashlib
from html.parser import HTMLParser
import importlib
import importlib.util
import json
import os
from pathlib import Path, PurePosixPath
import posixpath
import re
import stat
import sys
import types
from urllib.parse import urlsplit

GATE_TOOL_FILES = ('release_gate.py', 'release_common.py', 'release_evidence.py', 'release_assets.py')


def _load_support():
    """仅从门禁同目录加载工具；路径和内容共同隔离不同 checkout 的模块缓存。"""
    directory = Path(__file__).absolute().parent
    if str(directory).startswith(('\\\\', '//')):
        raise ValueError('network gate source rejected')
    hashes, sources = {}, {}
    for name in GATE_TOOL_FILES:
        file = directory / name
        for item in (file, *file.parents):
            info = item.lstat()
            if stat.S_ISLNK(info.st_mode) or getattr(info, 'st_file_attributes', 0) & 0x400:
                raise ValueError('linked gate source rejected')
            if item != file and not stat.S_ISDIR(info.st_mode):
                raise ValueError('gate source parent is not a directory')
        if not stat.S_ISREG(file.lstat().st_mode):
            raise ValueError('gate source is not a regular file')
        before = file.stat()
        if before.st_size > 25 << 20 or before.st_nlink != 1:
            raise ValueError('gate source size or hardlink rejected')
        data = file.read_bytes()
        after = file.stat()
        signature = lambda value: (value.st_dev, value.st_ino, value.st_size, value.st_mtime_ns, value.st_ctime_ns)
        if signature(before) != signature(after) or len(data) != before.st_size:
            raise ValueError('gate source changed during import')
        hashes['deploy/' + name] = hashlib.sha256(data).hexdigest()
        sources[name] = data
    identity = str(directory) + '\0' + json.dumps(hashes, sort_keys=True)
    namespace = '_yia_release_' + hashlib.sha256(identity.encode('utf-8')).hexdigest()
    if namespace not in sys.modules or not getattr(sys.modules[namespace], '__gate_ready__', False):
        package = types.ModuleType(namespace)
        package.__package__ = namespace
        package.__path__ = [str(directory)]
        package.__spec__ = importlib.util.spec_from_loader(namespace, loader=None, is_package=True)
        package.__spec__.submodule_search_locations = package.__path__
        sys.modules[namespace] = package
        modules = []
        for name in GATE_TOOL_FILES[1:]:
            qualified = namespace + '.' + name.removesuffix('.py')
            module = types.ModuleType(qualified)
            module.__package__ = namespace
            module.__file__ = str(directory / name)
            module.__spec__ = importlib.util.spec_from_loader(qualified, loader=None, origin=module.__file__)
            sys.modules[qualified] = module
            modules.append(module)
        try:
            # 执行已读取、已校验的同一份字节；不再读取源码或加载 timestamp 匹配的 pyc。
            # 相对 imports 只访问按依赖顺序初始化的预注册模块。
            for name, module in zip(GATE_TOOL_FILES[1:], modules):
                exec(compile(sources[name], module.__file__, 'exec', dont_inherit=True), module.__dict__)
        except Exception:
            for module in modules:
                sys.modules.pop(module.__name__, None)
            sys.modules.pop(namespace, None)
            raise
        package.__gate_ready__ = True
    modules = [sys.modules[namespace + '.' + name.removesuffix('.py')] for name in GATE_TOOL_FILES[1:]]
    return hashes, modules


try:
    _LOADED_TOOL_HASHES, _SUPPORT_MODULES = _load_support()
except Exception:
    if __name__ == '__main__':
        print(json.dumps({'status': 'RELEASE_GATE_FAILED', 'passed': False,
                          'reason': 'RELEASE_GATE_SUPPORT_UNAVAILABLE',
                          'network_requests': 0, 'site_deployed': False}, ensure_ascii=False))
        raise SystemExit(1)
    raise

for _module in _SUPPORT_MODULES:
    for _name in _module.__all__:
        globals()[_name] = getattr(_module, _name)
_evidence_module = _SUPPORT_MODULES[1]


def _verified_tools(inputs):
    hashes = {}
    for name, expected in _LOADED_TOOL_HASHES.items():
        actual = sha(inputs.read(Path(__file__).with_name(PurePosixPath(name).name)))
        need(actual == expected, 'GATE_SOURCE_CHANGED')
        hashes[name] = actual
    return hashes


def build_evidence(inputs, value, build, manifest_sha, origin, html_sha, favicon_sha):
    """保留旧调用入口，并把已加载工具的真实源码绑定到当前候选证明。"""
    return _evidence_module.build_evidence(inputs, value, build, manifest_sha, origin, html_sha,
                                         favicon_sha, trusted_tools=_LOADED_TOOL_HASHES)


def context(args):
    origin = args.cdn_origin.rstrip('/')
    need(PINNED.fullmatch(origin), 'VERIFIED_PINNED_CDN_ORIGIN_REQUIRED')
    build = local_path(args.build_dir, directory=True)
    inputs = Inputs()
    tool_hashes = _verified_tools(inputs)
    tool_sha = tool_hashes['deploy/release_gate.py']
    manifest, manifest_sha = inputs.document(args.manifest)
    accepted, accepted_sha = inputs.document(args.cdn_acceptance)
    files = manifest_files(manifest)
    accepted_resources(accepted, manifest_sha, files, origin)
    assets = asset_inventory(inputs, build)
    expected = {name: item for name, item in files.items() if item['kind'] == 'asset'}
    need(set(assets) == set(expected), 'BUILD_ASSET_SET_DIFFERS_FROM_CDN')
    for name, raw in assets.items():
        need(sha(raw) == expected[name]['sha256'] and len(raw) == expected[name]['bytes'], 'BUILD_ASSET_DIFFERS_FROM_CDN')
    source = inputs.read(build / 'index.html', 1 << 20)
    favicon = inputs.read(build / 'favicon.svg', 1 << 20)
    build_proof = build_evidence(inputs, args.build_proof, build, manifest_sha, origin, sha(source), sha(favicon))
    graph = dependency_graph(assets)
    entry = Entry(source.decode('utf-8'), origin, assets)
    output = entry.result()
    Entry(output.decode('utf-8'), origin, assets, require_pinned=True).result()
    proof = {'schema': 1, 'status': 'RELEASE_GATE_ENTRY_VERIFIED', 'passed': True, 'cdn_origin': origin,
             'manifest_sha256': manifest_sha, 'cdn_acceptance_sha256': accepted_sha, 'gate_sha256': tool_sha,
             'gate_source_sha256': tool_hashes,
             'source_html_sha256': sha(source), 'output_html_sha256': sha(output), 'favicon_sha256': sha(favicon),
             'asset_refs': entry.refs, 'asset_files': {name: {'sha256': sha(raw), 'bytes': len(raw)}
                                                     for name, raw in sorted(assets.items())},
             'dependency_graph': graph, 'static_dependencies_only': True,
             'browser_lazy_loading_verified': False, 'only_asset_refs_and_favicon_normalization': True,
             **build_proof, 'network_requests': 0, 'site_deployed': False}
    inputs.unchanged()
    return inputs, build, assets, output, favicon, proof



def verify_entry(inputs, value, output, proof):
    entry = local_path(value, directory=True)
    actual = inputs.read(entry / 'index.html', 1 << 20)
    receipt, _ = inputs.document(entry / 'entry-receipt.json')
    need(actual == output, 'PINNED_ENTRY_CHANGED_OR_WRONG_BUILD')
    need(receipt == proof, 'ENTRY_RECEIPT_CHANGED_OR_WRONG_BUILD')
    return entry



def run(args):
    inputs, build, assets, output, favicon, proof = context(args)
    if args.action == 'prepare':
        target = local_path(args.output_dir, directory=True, exists=False)
        need(not target.exists() and not os.path.lexists(target), 'PRESERVE_EXISTING_OUTPUT')
        need(target != build and build not in target.parents and target not in build.parents, 'OUTPUT_OVERLAPS_BUILD')
        need(target.parent.is_dir(), 'OUTPUT_PARENT_MISSING')
        inputs.unchanged()
        target.mkdir(mode=0o755)
        for name, raw in (('index.html', output), ('entry-receipt.json', encoded(proof))):
            with (target / name).open('xb') as stream:
                stream.write(raw)
                stream.flush()
                os.fsync(stream.fileno())
        need((target / 'index.html').read_bytes() == output
             and (target / 'entry-receipt.json').read_bytes() == encoded(proof), 'OUTPUT_WRITE_MISMATCH')
    elif args.action != 'check-inputs':
        verify_entry(inputs, args.entry_dir, output, proof)
        if args.action == 'check-package':
            public = local_path(args.public_dir, directory=True)
            need(inputs.read(public / 'index.html', 1 << 20) == output, 'PACKAGE_ENTRY_NOT_VERIFIED')
            need(inputs.read(public / 'favicon.svg', 1 << 20) == favicon, 'PACKAGE_FAVICON_CHANGED')
            for name, body in assets.items():
                need(inputs.read(public.joinpath(*PurePosixPath(name).parts)) == body, 'PACKAGE_ASSET_CHANGED')
    inputs.unchanged()
    return {'status': 'RELEASE_GATE_' + args.action.upper().replace('-', '_') + '_PASSED', 'passed': True,
            'cdn_origin': proof['cdn_origin'], 'manifest_sha256': proof['manifest_sha256'],
            'output_html_sha256': proof['output_html_sha256'], 'asset_files': len(assets),
            'dependency_edges': len(proof['dependency_graph']), 'inputs_unchanged': True,
            'network_requests': 0, 'site_deployed': False}



def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest='action', required=True)
    for name in ('check-inputs', 'prepare', 'verify', 'check-package'):
        command = sub.add_parser(name)
        for option in ('build-dir', 'build-proof', 'manifest', 'cdn-acceptance', 'cdn-origin'):
            command.add_argument('--' + option, required=True)
        if name == 'prepare':
            command.add_argument('--output-dir', required=True)
        elif name != 'check-inputs':
            command.add_argument('--entry-dir', required=True)
        if name == 'check-package':
            command.add_argument('--public-dir', required=True)
    args = parser.parse_args()
    try:
        print(json.dumps(run(args), ensure_ascii=False))
    except (GateError, OSError, ValueError, UnicodeError, KeyError, TypeError) as error:
        reason = str(error) if isinstance(error, GateError) else type(error).__name__
        print(json.dumps({'status': 'RELEASE_GATE_FAILED', 'passed': False, 'reason': reason,
                          'network_requests': 0, 'site_deployed': False}, ensure_ascii=False))
        raise SystemExit(1)



if __name__ == '__main__':
    main()
