"""构建证明、资源清单与 CDN 回执验证；仅使用已跟踪的本地输入。"""
from pathlib import Path, PurePosixPath
import re

from .release_common import (
    ASSET_TYPES, HASH, JAVASCRIPT_TYPES, MAX_FILE, MAX_TOTAL, MIME,
    integer, local_path, need, safe_path, sha, source_path,
)

__all__ = ['test_evidence', 'build_evidence', 'headers', 'cache_directives', 'cache_valid', 'manifest_files', 'accepted_resources']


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



def build_evidence(inputs, value, build, manifest_sha, origin, html_sha, favicon_sha, *, trusted_tools):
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
        need(set(trusted_tools) <= set(source_files), 'BUILD_GATE_SUPPORT_PROOF_MISSING')
        for name, expected in trusted_tools.items():
            relative = source_path(name)
            need(source_files[name] == expected and sha(inputs.read(root.joinpath(*relative.parts))) == expected,
                 'BUILD_GATE_SUPPORT_CHANGED')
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
