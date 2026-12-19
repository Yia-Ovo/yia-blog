"""核验同一构建的 CDN 回执并固定发布入口；仅本机读写，不联网或发布。"""
import argparse
import hashlib
from html.parser import HTMLParser
import json
import os
from pathlib import Path, PurePosixPath
import posixpath
import re
import stat
import sys
from urllib.parse import urlsplit

HASH = re.compile(r"[a-f0-9]{64}\Z")
PINNED = re.compile(r"https://[a-f0-9]{8}\.yia-static-pilot\.pages\.dev\Z")
IDENTIFIER = re.compile(r'[A-Za-z_$][A-Za-z0-9_$]*')
ASSET_TYPES = {'.js', '.mjs', '.css', '.jpg', '.jpeg', '.png', '.webp', '.avif', '.gif',
               '.svg', '.ico', '.woff', '.woff2', '.ttf', '.otf', '.wasm'}
JAVASCRIPT_TYPES = {'.js', '.mjs'}
MIME = {'.js': {'text/javascript', 'application/javascript', 'application/ecmascript',
                 'text/ecmascript', 'application/x-javascript'}, '.css': {'text/css'},
        '.jpg': {'image/jpeg'}, '.jpeg': {'image/jpeg'}, '.png': {'image/png'},
        '.webp': {'image/webp'}, '.avif': {'image/avif'}, '.gif': {'image/gif'},
        '.svg': {'image/svg+xml'}, '.ico': {'image/x-icon', 'image/vnd.microsoft.icon'},
        '.woff': {'font/woff', 'application/font-woff'}, '.woff2': {'font/woff2'},
        '.ttf': {'font/ttf', 'application/x-font-ttf'}, '.otf': {'font/otf', 'application/x-font-opentype'},
        '.wasm': {'application/wasm'}}
MIME['.mjs'] = MIME['.js']
RESERVED = {'.git', '.private', '.env', '.vite', 'node_modules', 'functions', '_worker.js', '_routes.json'}
MAX_TOTAL, MAX_FILE, MAX_REPORT = 256 << 20, 25 << 20, 32 << 20


class GateError(ValueError):
    pass


def need(condition, reason):
    if not condition:
        raise GateError(reason)


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def encoded(value):
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + '\n').encode('utf-8')


def safe_path(value):
    need(isinstance(value, str) and re.fullmatch(r'[A-Za-z0-9_./-]+', value) is not None,
         'UNSAFE_PUBLIC_PATH')
    path = PurePosixPath(value)
    need(not path.is_absolute() and path.as_posix() == value
         and all(part not in ('.', '..') and not part.startswith('.')
                 and part.lower() not in RESERVED for part in path.parts), 'UNSAFE_PUBLIC_PATH')
    return value


def local_path(value, directory=False, exists=True):
    need(not str(value).startswith(('\\\\', '//')), 'NETWORK_FILESYSTEM_INPUT_REJECTED')
    path = Path(value).absolute()
    need('..' not in path.parts, 'LOCAL_PATH_TRAVERSAL')
    for item in (path, *path.parents):
        try:
            info = item.lstat()
        except FileNotFoundError:
            need(not exists or item != path, 'LOCAL_INPUT_MISSING')
            continue
        need(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
             'LOCAL_LINK_OR_REPARSE_REJECTED')
        if item == path and exists:
            need(stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode),
                 'EXPECTED_LOCAL_DIRECTORY' if directory else 'EXPECTED_REGULAR_FILE')
        elif item != path:
            need(stat.S_ISDIR(info.st_mode), 'LOCAL_PARENT_NOT_DIRECTORY')
    return path


class Inputs:
    def __init__(self):
        self.raw = {}

    def read(self, value, limit=MAX_FILE):
        path = local_path(value)
        before = path.stat()
        need(before.st_size <= limit and before.st_nlink == 1, 'INPUT_SIZE_OR_HARDLINK_REJECTED')
        body = path.read_bytes()
        after = path.stat()
        signature = lambda info: (info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns, info.st_ctime_ns)
        need(signature(before) == signature(after) and len(body) <= limit, 'INPUT_CHANGED_DURING_READ')
        if str(path) in self.raw:
            need(self.raw[str(path)] == body, 'INPUT_CHANGED_DURING_CHECK')
        self.raw[str(path)] = body
        return body

    def document(self, value):
        raw = self.read(value, MAX_REPORT)
        def object_pairs(pairs):
            output = {}
            for key, item in pairs:
                need(key not in output, 'DUPLICATE_JSON_KEY')
                output[key] = item
            return output
        result = json.loads(raw, object_pairs_hook=object_pairs)
        need(isinstance(result, dict), 'EXPECTED_JSON_OBJECT')
        return result, sha(raw)

    def unchanged(self):
        for path, raw in list(self.raw.items()):
            need(self.read(path, MAX_REPORT) == raw, 'INPUT_CHANGED_DURING_CHECK')


def integer(value, lower=0, upper=MAX_TOTAL):
    return type(value) is int and lower <= value <= upper


def source_path(value):
    need(isinstance(value, str) and '\\' not in value and ':' not in value,
         'UNSAFE_SOURCE_PATH')
    path = PurePosixPath(value)
    need(not path.is_absolute() and path.as_posix() == value
         and all(part.lower() not in ('.', '..', '.git', '.private', 'node_modules')
                 and not part.lower().startswith('.env') for part in path.parts), 'UNSAFE_SOURCE_PATH')
    return path


def test_evidence(inputs, path, expected):
    need(isinstance(expected, dict) and expected.get('exit_code') == 0
         and type(expected.get('exit_code')) is int and integer(expected.get('files'), 1, 20_000)
         and integer(expected.get('passed'), 1) and HASH.fullmatch(expected.get('sha256', '')),
         'INVALID_FRONTEND_TEST_PROOF')
    tests, digest = inputs.document(path)
    rows = tests.get('testResults')
    need(digest == expected['sha256'] and tests.get('success') is True
         and tests.get('numFailedTests') == 0 and tests.get('numFailedTestSuites') == 0
         and tests.get('numPassedTests') == tests.get('numTotalTests') == expected['passed']
         and isinstance(rows, list) and len(rows) == expected['files']
         and all(isinstance(row, dict) and row.get('status') == 'passed' for row in rows),
         'FRONTEND_TEST_RESULT_CHANGED_OR_FAILED')


def build_evidence(inputs, value, build, manifest_sha, origin, html_sha, favicon_sha):
    path = local_path(value)
    proof, proof_sha = inputs.document(path)
    configuration = proof.get('configuration')
    need(isinstance(configuration, dict) and set(configuration) == {'base', 'VITE_API_BASE_URL', 'VITE_PUBLIC_CDN_ORIGIN'}
         and configuration['base'] == './' and configuration['VITE_API_BASE_URL'] == '/api/blog/v1'
         and configuration['VITE_PUBLIC_CDN_ORIGIN'] in ('https://yia-static-pilot.pages.dev', origin),
         'BUILD_CONFIGURATION_NOT_CDN_RELATIVE')
    need(proof.get('passed') is True and proof.get('typecheck_exit_code') == 0
         and type(proof.get('typecheck_exit_code')) is int and proof.get('production_build_exit_code') == 0
         and type(proof.get('production_build_exit_code')) is int
         and proof.get('build_html_sha256') == html_sha and proof.get('cdn_manifest_sha256') == manifest_sha,
         'BUILD_PROOF_NOT_BOUND_TO_CANDIDATE')
    if proof.get('schema') == 2 and proof.get('status') == 'FRONTEND_CANDIDATE_BUILT':
        need(proof.get('favicon_sha256') == favicon_sha, 'BUILD_FAVICON_PROOF_MISMATCH')
        root_value = proof.get('source_root')
        need(isinstance(root_value, str) and Path(root_value).is_absolute(), 'INVALID_SOURCE_ROOT')
        root = local_path(root_value, directory=True)
        source_files = proof.get('source_files')
        need(isinstance(source_files, dict) and 0 < len(source_files) <= 20_000, 'INVALID_SOURCE_FILE_PROOF')
        for name, expected in source_files.items():
            relative = source_path(name)
            need(isinstance(expected, str) and HASH.fullmatch(expected), 'INVALID_SOURCE_FILE_HASH')
            need(sha(inputs.read(root.joinpath(*relative.parts))) == expected, 'BUILD_SOURCE_CHANGED')
        producer_value = proof.get('producer_path')
        need(isinstance(producer_value, str) and Path(producer_value).is_absolute(), 'INVALID_BUILD_PRODUCER_PATH')
        producer = local_path(producer_value)
        trusted_producer_sha = sha(inputs.read(Path(__file__).with_name('build_frontend_candidate.mjs')))
        need(producer == root / 'deploy/build_frontend_candidate.mjs'
             and proof.get('producer_sha256') == trusted_producer_sha
             and sha(inputs.read(producer)) == proof.get('producer_sha256'), 'BUILD_PRODUCER_CHANGED')
        tests_value = proof.get('test_result_path')
        need(isinstance(tests_value, str) and Path(tests_value).is_absolute(), 'INVALID_TEST_RESULT_PATH')
        test_evidence(inputs, tests_value, proof.get('frontend_tests'))
        source_kind = 'CURRENT_SOURCE_FINGERPRINTS_VERIFIED'
    else:
        need(proof.get('schema') == 1 and proof.get('status') == 'LOCAL_CDN_RECOVERY_BUILD_VERIFIED',
             'UNSUPPORTED_BUILD_PROOF')
        frozen, frozen_sha = inputs.document(path.parent / 'frozen-source.json')
        extra, extra_sha = inputs.document(path.parent / 'supplemental-published-inputs.json')
        need(frozen_sha == proof.get('frozen_source_sha256') and extra_sha == proof.get('supplemental_source_sha256')
             and frozen.get('status') == 'PUBLISHED_FRONTEND_SOURCE_FROZEN'
             and frozen.get('configuration') == configuration
             and isinstance(frozen.get('files'), dict) and isinstance(extra.get('files'), dict)
             and not set(frozen['files']) & set(extra['files']), 'FROZEN_SOURCE_PROOF_CHANGED')
        root = local_path(path.parent / 'source', directory=True)
        source_files = {**frozen['files'], **extra['files']}
        need(len(source_files) == proof.get('source_files') and 0 < len(source_files) <= 20_000,
             'FROZEN_SOURCE_FILE_SET_CHANGED')
        for name, item in source_files.items():
            relative = source_path(name)
            need(isinstance(item, dict) and isinstance(item.get('sha256'), str)
                 and HASH.fullmatch(item['sha256']), 'INVALID_FROZEN_SOURCE_HASH')
            need(sha(inputs.read(root.joinpath(*relative.parts))) == item['sha256'], 'FROZEN_BUILD_SOURCE_CHANGED')
            if 'published_sha256' in item and not name.endswith('/FRONTEND_GUIDE.md'):
                need(item['sha256'] == item['published_sha256'], 'FROZEN_SOURCE_DIFFERS_FROM_PUBLISHED')
        test_evidence(inputs, path.parent / 'frontend-tests.json', proof.get('frontend_tests'))
        source_kind = 'FROZEN_PUBLISHED_SOURCE_VERIFIED_NOT_CURRENT_WORKTREE'
    return {'build_proof_sha256': proof_sha, 'source_method': source_kind,
            'source_files_verified': len(source_files), 'test_result_sha256': proof['frontend_tests']['sha256']}


def headers(value):
    need(isinstance(value, dict) and all(isinstance(k, str) and isinstance(v, str)
                                       for k, v in value.items()), 'INVALID_RESPONSE_HEADERS')
    output = {}
    for key, item in value.items():
        key = key.lower()
        need(key not in output, 'DUPLICATE_RESPONSE_HEADER')
        output[key] = item
    return output


def cache_directives(value):
    output = {}
    for part in value.lower().split(','):
        key, separator, item = part.strip().partition('=')
        if key:
            output.setdefault(key.strip(), []).append(item.strip() if separator else None)
    return output


def cache_valid(value, kind):
    values = cache_directives(value)
    if kind == 'missing':
        return (values.get('no-store') == [None] and 'immutable' not in values
                and all(item == '0' for item in values.get('max-age', []) + values.get('s-maxage', [])))
    if kind == 'hashed':
        return (values.get('public') == [None] and values.get('max-age') == ['604800']
                and values.get('immutable') == [None] and 'no-store' not in values
                and 'no-cache' not in values and not values.get('s-maxage'))
    return (values.get('public') == [None] and values.get('max-age') == ['0']
            and values.get('must-revalidate') == [None] and 'immutable' not in values
            and 'no-store' not in values and not values.get('s-maxage'))


def manifest_files(manifest):
    need(manifest.get('schema') == 1 and type(manifest.get('schema')) is int
         and isinstance(manifest.get('files'), dict), 'INVALID_MANIFEST_SCHEMA')
    files = manifest['files']
    need(0 < len(files) <= 20_000 and manifest.get('fileCount') == len(files), 'MANIFEST_FILE_COUNT_MISMATCH')
    counts = {'asset': 0, 'appearance': 0, 'control': 0}
    total = 0
    for path, item in files.items():
        safe_path(path)
        need(isinstance(item, dict) and item.get('kind') in counts
             and integer(item.get('bytes')) and isinstance(item.get('sha256'), str)
             and HASH.fullmatch(item['sha256']), 'INVALID_MANIFEST_FILE')
        kind = item['kind']
        if kind == 'asset':
            need(path.startswith('assets/') and PurePosixPath(path).suffix.lower() in ASSET_TYPES
                 and item['bytes'] <= MAX_FILE, 'INVALID_ASSET_PATH_OR_SIZE')
            need(PurePosixPath(path).suffix.lower() not in JAVASCRIPT_TYPES | {'.css'}
                 or re.search(r'-[A-Za-z0-9_-]{8}\.(js|mjs|css)$', path) is not None,
                 'VERSIONED_JS_CSS_REQUIRED')
        elif kind == 'appearance':
            need(re.fullmatch(r'appearance/[a-f0-9]{20}\.jpg', path) is not None
                 and path[11:31] == item['sha256'][:20] and item['bytes'] <= 4 << 20,
                 'INVALID_APPEARANCE_HASH_PATH')
        else:
            need(path in ('_headers', '404.html'), 'UNKNOWN_CONTROL_FILE')
        counts[kind] += 1
        total += item['bytes']
    need(counts['asset'] > 0 and counts['control'] == 2 and total <= MAX_TOTAL
         and manifest.get('assetFiles') == counts['asset']
         and manifest.get('appearanceFiles') == counts['appearance']
         and manifest.get('expandedBytes') == total, 'MANIFEST_TOTALS_MISMATCH')
    return files


def accepted_resources(accepted, manifest_sha, files, origin):
    need(accepted.get('passed') is True and accepted.get('inputs_unchanged') is True
         and accepted.get('cdn_origin') == origin and accepted.get('manifest_sha256') == manifest_sha,
         'CDN_ACCEPTANCE_NOT_BOUND_TO_MANIFEST')
    public = {name: item for name, item in files.items() if item['kind'] != 'control'}
    rows = accepted.get('public')
    need(isinstance(rows, list) and accepted.get('public_files') == len(public) == len(rows),
         'CDN_ACCEPTANCE_FILE_SET_MISMATCH')
    seen = set()
    for row in rows:
        need(isinstance(row, dict) and isinstance(row.get('path'), str)
             and row['path'] in public and row['path'] not in seen, 'CDN_ACCEPTANCE_FILE_SET_MISMATCH')
        name, item = row['path'], public[row['path']]
        seen.add(name)
        need(all(row.get(key) is True for key in ('passed', 'source_bytes_match', 'mime_type_valid',
             'cors_valid', 'timing_allow_origin_valid', 'cache_policy_valid'))
             and row.get('http_status') == 200 and row.get('origin') == origin
             and row.get('final_url') == origin + '/' + name
             and row.get('decoded_sha256') == item['sha256'] and row.get('decoded_bytes') == item['bytes'],
             'CDN_RESOURCE_CONTENT_OR_STATUS_MISMATCH')
        values = headers(row.get('headers'))
        need(values.get('content-type', '').split(';', 1)[0].strip().lower()
             in MIME[PurePosixPath(name).suffix.lower()]
             and values.get('access-control-allow-origin') == '*'
             and values.get('timing-allow-origin') == '*', 'CDN_RESPONSE_HEADERS_INVALID')
        hashed = item['kind'] == 'asset' and re.search(r'-[A-Za-z0-9_-]{8}\.[A-Za-z0-9]+$', name)
        need(cache_valid(values.get('cache-control', ''), 'hashed' if hashed else 'conservative'),
             'CDN_RESOURCE_CACHE_INVALID')
    need(seen == set(public), 'CDN_ACCEPTANCE_FILE_SET_MISMATCH')
    missing = accepted.get('missing_js')
    need(isinstance(missing, dict) and isinstance(missing.get('path'), str), 'MISSING_404_ACCEPTANCE')
    safe_path(missing['path'])
    control = files['404.html']
    need(missing['path'].startswith('assets/') and PurePosixPath(missing['path']).suffix in JAVASCRIPT_TYPES and missing['path'] not in files
         and all(missing.get(key) is True for key in ('passed', 'missing_js_returns_real_404',
             'body_matches_local_404_control', 'cache_policy_valid', 'cors_valid', 'timing_allow_origin_valid'))
         and missing.get('http_status') == 404 and missing.get('origin') == origin
         and missing.get('final_url') == origin + '/' + missing['path']
         and missing.get('decoded_sha256') == control['sha256']
         and missing.get('decoded_bytes') == control['bytes'], 'CDN_404_CONTENT_OR_STATUS_MISMATCH')
    values = headers(missing.get('headers'))
    need(values.get('content-type', '').split(';', 1)[0].strip().lower() == 'text/html'
         and values.get('access-control-allow-origin') == '*'
         and values.get('timing-allow-origin') == '*'
         and cache_valid(values.get('cache-control', ''), 'missing'), 'CDN_404_CACHE_OR_HEADERS_INVALID')


def asset_inventory(inputs, build):
    root = local_path(build / 'assets', directory=True)
    output = {}
    for directory, children, filenames in os.walk(root, followlinks=False):
        for name in children:
            local_path(Path(directory) / name, directory=True)
        for name in filenames:
            source = Path(directory) / name
            relative = safe_path(source.relative_to(build).as_posix())
            need(PurePosixPath(relative).suffix.lower() in ASSET_TYPES, 'UNKNOWN_BUILD_ASSET')
            output[relative] = inputs.read(source)
    return output


def javascript_tokens(text):
    """仅识别静态资源语句；跳过字符串、注释和正则，避免把报错示例当 import。"""
    output, offset = [], 0
    while offset < len(text):
        char = text[offset]
        if char.isspace():
            offset += 1
            continue
        if text.startswith('//', offset):
            end = text.find('\n', offset + 2)
            offset = len(text) if end < 0 else end + 1
            continue
        if text.startswith('/*', offset):
            end = text.find('*/', offset + 2)
            need(end >= 0, 'UNCLOSED_JAVASCRIPT_COMMENT')
            offset = end + 2
            continue
        if char in ('"', "'", '`'):
            quote = char
            offset += 1
            value = []
            while offset < len(text) and text[offset] != quote:
                if text[offset] == '\\':
                    value.append(text[offset:offset + 2])
                    offset += 2
                else:
                    value.append(text[offset])
                    offset += 1
            need(offset < len(text), 'UNCLOSED_JAVASCRIPT_STRING')
            output.append(('template' if quote == '`' else 'string', ''.join(value)))
            offset += 1
            continue
        previous = output[-1][1] if output else ''
        if char == '/' and (not output or previous in ('(', '[', '{', '=', ':', ',', ';', '!', '?',
                                                        '&&', '||', 'return', 'case', '=>')):
            offset += 1
            character_class = False
            while offset < len(text):
                if text[offset] == '\\':
                    offset += 2
                    continue
                if text[offset] == '[':
                    character_class = True
                elif text[offset] == ']':
                    character_class = False
                elif text[offset] == '/' and not character_class:
                    offset += 1
                    while offset < len(text) and text[offset].isalpha():
                        offset += 1
                    break
                offset += 1
            output.append(('regex', 'REGEX'))
            continue
        match = IDENTIFIER.match(text, offset)
        if match:
            output.append(('identifier', match.group()))
            offset += len(match.group())
        else:
            double = text[offset:offset + 2]
            item = double if double in ('&&', '||', '=>') else char
            output.append(('punctuation', item))
            offset += len(item)
    return output


def javascript_dependencies(text):
    tokens = javascript_tokens(text)
    references = []
    for index, (kind, item) in enumerate(tokens):
        if kind != 'identifier':
            continue
        rest = tokens[index + 1:index + 400]
        if item == 'import' and rest:
            if rest[0][1] == '(':
                # React Router 等库携带 import(variable) 通用分支；静态门禁不能证明其运行值。
                if len(rest) >= 3 and rest[1][0] in ('string', 'template') and '${' not in rest[1][1] and rest[2][1] == ')':
                    references.append(rest[1][1])
            elif rest[0][0] == 'string':
                references.append(rest[0][1])
            elif rest[0][1] != '.':
                for position, token in enumerate(rest[:-1]):
                    if token[1] == ';':
                        break
                    if token == ('identifier', 'from') and rest[position + 1][0] == 'string':
                        references.append(rest[position + 1][1])
                        break
        elif item == 'export':
            for position, token in enumerate(rest[:-1]):
                if token[1] == ';':
                    break
                if token == ('identifier', 'from') and rest[position + 1][0] == 'string':
                    references.append(rest[position + 1][1])
                    break
        elif item == 'new' and len(rest) > 9:
            if [value for _, value in rest[:2]] == ['URL', '('] and rest[2][0] == 'string' \
                    and [value for _, value in rest[3:9]] == [',', 'import', '.', 'meta', '.', 'url']:
                references.append(rest[2][1])
        elif item == '__vite__mapDeps':
            for position in range(len(rest) - 3):
                if [value for _, value in rest[position:position + 3]] == ['f', '=', '[']:
                    for token in rest[position + 3:]:
                        if token[1] == ']':
                            break
                        need(token[0] == 'string' or token[1] == ',', 'INVALID_VITE_PRELOAD_ARRAY')
                        if token[0] == 'string':
                            references.append(token[1])
                    break
    return list(dict.fromkeys(references))


def dependency_graph(assets):
    edges = set()
    for owner, body in assets.items():
        suffix = PurePosixPath(owner).suffix
        if suffix not in JAVASCRIPT_TYPES | {'.css'}:
            continue
        text = body.decode('utf-8')
        references = []
        if suffix in JAVASCRIPT_TYPES:
            references = javascript_dependencies(text)
        else:
            references.extend(match.group(2).strip() for match in re.finditer(r'url\(\s*(["\x27]?)([^)"\x27]+)\1\s*\)', text))
            references.extend(match.group(2).strip() for match in re.finditer(r'@import\s+(["\x27])([^"\x27]+)\1', text, re.IGNORECASE))
        for reference in references:
            if suffix == '.css' and (reference.startswith('data:') or reference.startswith('#')):
                continue
            parsed = urlsplit(reference)
            need(not parsed.scheme and not parsed.netloc and not parsed.query and not parsed.fragment
                 and not reference.startswith('/') and '\\' not in reference, 'ASSET_DEPENDENCY_MUST_BE_RELATIVE')
            target = posixpath.normpath(posixpath.join(posixpath.dirname(owner), parsed.path))
            safe_path(target)
            need(target in assets, 'ASSET_DEPENDENCY_MISSING')
            edges.add((owner, target))
    return [{'from': owner, 'to': target} for owner, target in sorted(edges)]


class Entry(HTMLParser):
    def __init__(self, source, origin, assets, require_pinned=False):
        super().__init__(convert_charrefs=False)
        self.source, self.origin, self.assets = source, origin, assets
        self.require_pinned = require_pinned
        self.offsets = [0]
        for match in re.finditer('\n', source):
            self.offsets.append(match.end())
        self.replacements, self.refs, self.icons = [], [], []

    def handle_starttag(self, tag, attrs):
        need(len(attrs) == len({key for key, _ in attrs}), 'DUPLICATE_HTML_ATTRIBUTE')
        values = dict(attrs)
        raw = self.get_starttag_text()
        field = ('src' if tag == 'script' and values.get('src') is not None else
                 'href' if tag == 'link' and values.get('rel') in ('stylesheet', 'modulepreload') else None)
        replacement = None
        if field:
            need(tag != 'script' or values.get('type') == 'module', 'UNEXPECTED_SCRIPT_ENTRY')
            value = values.get(field, '')
            if value.startswith(self.origin + '/assets/'):
                relative = value[len(self.origin) + 1:]
            else:
                need(not self.require_pinned, 'ENTRY_NOT_PINNED_TO_VERIFIED_CDN')
                need(value.startswith(('./assets/', '/assets/', 'assets/')), 'ENTRY_OUTSIDE_BUILD_ASSETS')
                relative = value[2:] if value.startswith('./') else value.lstrip('/')
            safe_path(relative)
            need(relative in self.assets and PurePosixPath(relative).suffix in JAVASCRIPT_TYPES | {'.css'}, 'ENTRY_ASSET_MISSING')
            replacement = self.origin + '/' + relative
            self.refs.append({'tag': tag, 'attribute': field, 'path': relative, 'url': replacement,
                              'bytes': len(self.assets[relative]), 'sha256': sha(self.assets[relative])})
        elif tag == 'link' and values.get('rel') == 'icon':
            field, value = 'href', values.get('href', '')
            parsed = urlsplit(value)
            need(not parsed.scheme and not parsed.netloc and not parsed.fragment
                 and parsed.path in ('./favicon.svg', '/favicon.svg'), 'UNEXPECTED_FAVICON')
            replacement = value[1:] if value.startswith('./') else value
            need(not self.require_pinned or value == replacement, 'FAVICON_NOT_ROOT_RELATIVE')
            self.icons.append({'original': value, 'root_relative': replacement})
        if replacement is not None:
            pattern = re.compile(r'\b' + field + r'\s*=\s*(["\x27])' + re.escape(value) + r'\1', re.IGNORECASE)
            matches = list(pattern.finditer(raw))
            need(len(matches) == 1, 'EXPECTED_ONE_QUOTED_RESOURCE_ATTRIBUTE')
            match = matches[0]
            value_start = match.start() + len(match.group()) - len(value) - 1
            line, column = self.getpos()
            absolute = self.offsets[line - 1] + column + value_start
            self.replacements.append((absolute, absolute + len(value), replacement))

    handle_startendtag = handle_starttag

    def result(self):
        self.feed(self.source)
        self.close()
        need(sum(item['tag'] == 'script' for item in self.refs) == 1
             and any(item['tag'] == 'link' and item['path'].endswith('.css') for item in self.refs)
             and len(self.icons) == 1, 'EXPECTED_JS_CSS_AND_FAVICON_ENTRY')
        output = self.source
        for start, end, value in sorted(self.replacements, reverse=True):
            output = output[:start] + value + output[end:]
        return output.encode('utf-8')


def context(args):
    origin = args.cdn_origin.rstrip('/')
    need(PINNED.fullmatch(origin), 'VERIFIED_PINNED_CDN_ORIGIN_REQUIRED')
    build = local_path(args.build_dir, directory=True)
    inputs = Inputs()
    tool_sha = sha(inputs.read(Path(__file__)))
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
