"""逐文件匿名核验固定CDN域；只读取公网资源与本机候选，不上传或部署。"""
import argparse
import importlib.util
import math
import sys
import uuid
import concurrent.futures
import datetime as dt
import gzip
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import ssl
import time
import urllib.error
import urllib.parse
import urllib.request

# 从本工具同目录加载已核验门禁源码，避免其他 checkout 或旧 pyc 串入。
_gate_path = Path(__file__).with_name('release_gate.py')
_gate_spec = importlib.util.spec_from_file_location('_yia_cdn_gate', _gate_path)
GATE = importlib.util.module_from_spec(_gate_spec)
exec(compile(_gate_path.read_bytes(), str(_gate_path), 'exec'), GATE.__dict__)

# MIME、缓存与每行回执同时由独立 Gate 再核验。
JS_MIME = {
    'text/javascript', 'application/javascript', 'application/ecmascript',
    'text/ecmascript', 'application/x-javascript',
}
MIME = {
    '.js': JS_MIME, '.mjs': JS_MIME, '.css': {'text/css'},
    '.jpg': {'image/jpeg'}, '.jpeg': {'image/jpeg'}, '.png': {'image/png'},
    '.webp': {'image/webp'}, '.avif': {'image/avif'}, '.gif': {'image/gif'},
    '.svg': {'image/svg+xml'}, '.ico': {'image/x-icon', 'image/vnd.microsoft.icon'},
    '.woff': {'font/woff', 'application/font-woff'}, '.woff2': {'font/woff2'},
    '.ttf': {'font/ttf', 'application/x-font-ttf'}, '.otf': {'font/otf', 'application/x-font-opentype'},
    '.wasm': {'application/wasm'},
}
HEADERS = (
    'Content-Type', 'Content-Encoding', 'Access-Control-Allow-Origin',
    'Timing-Allow-Origin', 'Cache-Control', 'X-Robots-Tag', 'Vary',
    'Age', 'CF-Cache-Status', 'CF-Ray',
)
HASHED = re.compile(r'-[A-Za-z0-9_-]{8}\.[A-Za-z0-9]+$')
PINNED = re.compile(r'^https://[a-f0-9]{8}\.yia-static-pilot\.pages\.dev$')


def sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def need(cond, msg):
    if not cond:
        raise ValueError(msg)


def cache_directives(value: str):
    out = {}
    for part in value.lower().split(','):
        key, sep, item = part.strip().partition('=')
        if key:
            out.setdefault(key.strip(), []).append(item.strip() if sep else None)
    return out


def cache_valid(value: str, kind: str) -> bool:
    d = cache_directives(value)
    if kind == 'missing':
        return (
            d.get('no-store') == [None]
            and 'immutable' not in d
            and all(v == '0' for v in d.get('max-age', []) + d.get('s-maxage', []))
        )
    if kind == 'hashed':
        return (
            d.get('public') == [None]
            and d.get('max-age') == ['604800']
            and d.get('immutable') == [None]
            and 'no-store' not in d
            and 'no-cache' not in d
            and not d.get('s-maxage')
        )
    return (
        d.get('public') == [None]
        and d.get('max-age') == ['0']
        and d.get('must-revalidate') == [None]
        and 'immutable' not in d
        and 'no-store' not in d
        and not d.get('s-maxage')
    )


class SameOriginRedirect(urllib.request.HTTPRedirectHandler):
    def __init__(self, origin: str):
        self.origin = origin

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        parsed = urllib.parse.urlsplit(newurl)
        if f"{parsed.scheme}://{parsed.hostname or ''}" != self.origin or parsed.port not in (None, 443):
            raise urllib.error.HTTPError(req.full_url, code, 'Cross-origin redirect refused', headers, None)
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def decode_body(wire: bytes, encoding: str, limit: int) -> bytes:
    enc = encoding.lower().strip()
    need(enc in ('', 'identity', 'gzip'), f'Unsupported Content-Encoding: {enc}')
    if enc == 'gzip':
        with gzip.GzipFile(fileobj=io.BytesIO(wire)) as stream:
            body = stream.read(limit + 1)
    else:
        body = wire
    need(len(body) <= limit, 'Decoded body exceeds size limit')
    return body


def fetch_one(origin: str, path: str, item, timeout: float, missing=False, control=None):
    started = time.monotonic()
    row = {'path': path, 'origin': origin, 'passed': False}
    try:
        ctx = ssl.create_default_context()
        need(ctx.check_hostname and ctx.verify_mode == ssl.CERT_REQUIRED, 'TLS verification required')
        opener = urllib.request.build_opener(SameOriginRedirect(origin), urllib.request.HTTPSHandler(context=ctx))
        req = urllib.request.Request(
            origin + '/' + urllib.parse.quote(path, safe='/.-_'),
            headers={
                'User-Agent': 'Yia-Anonymous-CDN-Acceptance/2.0',
                'Origin': 'https://sryia.cn',
                'Accept-Encoding': 'gzip',
                'Cache-Control': 'no-cache',
            },
            method='GET',
        )
        try:
            resp = opener.open(req, timeout=timeout)
        except urllib.error.HTTPError as err:
            if not err.fp:
                raise
            resp = err
        with resp:
            hdrs = {k: resp.headers.get(k, '') for k in HEADERS if resp.headers.get(k) is not None}
            final_url = resp.geturl()
            raw_limit = (64 << 10) if missing else item['bytes']
            wire_limit = raw_limit + (64 << 10)
            wire = resp.read(wire_limit + 1)
            need(len(wire) <= wire_limit, 'Wire body exceeds size limit')
            body = decode_body(wire, hdrs.get('Content-Encoding', ''), raw_limit)
            status = getattr(resp, 'status', None) or resp.code
            content_type = hdrs.get('Content-Type', '').split(';', 1)[0].strip().lower()
            cors_valid = hdrs.get('Access-Control-Allow-Origin', '').strip() == '*'
            tao_valid = hdrs.get('Timing-Allow-Origin', '').strip() == '*'
            cc = hdrs.get('Cache-Control', '')
            if missing:
                real_404 = status == 404
                body_match = len(body) == control['bytes'] and sha(body) == control['sha256']
                cp_valid = cache_valid(cc, 'missing')
                mime_ok = content_type == 'text/html'
                passed = real_404 and body_match and cp_valid and cors_valid and tao_valid and mime_ok and final_url == origin + '/' + path
                row.update({
                    'final_url': final_url, 'http_status': status,
                    'decoded_bytes': len(body), 'decoded_sha256': sha(body),
                    'missing_js_returns_real_404': real_404,
                    'body_matches_local_404_control': body_match,
                    'cache_policy_valid': cp_valid,
                    'cors_valid': cors_valid, 'timing_allow_origin_valid': tao_valid,
                    'headers': hdrs, 'passed': passed,
                })
            else:
                suffix = PurePosixPath(path).suffix.lower()
                mime_valid = content_type in MIME[suffix]
                bytes_match = len(body) == item['bytes'] and sha(body) == item['sha256']
                is_hashed = item['kind'] == 'asset' and HASHED.search(path) is not None
                cp_valid = cache_valid(cc, 'hashed' if is_hashed else 'conservative')
                passed = (
                    status == 200 and bytes_match and mime_valid and cors_valid
                    and tao_valid and cp_valid and final_url == origin + '/' + path
                )
                row.update({
                    'final_url': final_url, 'http_status': status,
                    'decoded_bytes': len(body), 'decoded_sha256': sha(body),
                    'source_bytes_match': bytes_match, 'mime_type_valid': mime_valid,
                    'cors_valid': cors_valid, 'timing_allow_origin_valid': tao_valid,
                    'cache_policy_valid': cp_valid,
                    'headers': hdrs, 'passed': passed,
                })
    except Exception as exc:
        row.update({'error': type(exc).__name__, 'error_detail': str(exc)[:400]})
    row['elapsed_seconds'] = round(time.monotonic() - started, 6)
    return row


def snapshot_inputs(manifest_path, upload_dir):
    inputs = GATE.Inputs()
    upload = GATE.local_path(upload_dir, directory=True)
    manifest, manifest_sha = inputs.document(manifest_path)
    files = GATE.manifest_files(manifest)
    for name, item in files.items():
        body = inputs.read(upload.joinpath(*PurePosixPath(name).parts))
        need(len(body) == item['bytes'] and sha(body) == item['sha256'], 'LOCAL_UPLOAD_FILE_MISMATCH')
    inputs.unchanged()
    return manifest, manifest_sha, inputs


def main(argv=None):
    parser = argparse.ArgumentParser()
    parser.add_argument('--manifest', required=True)
    parser.add_argument('--upload-dir', required=True)
    parser.add_argument('--origin', required=True)
    parser.add_argument('--output', required=True)
    parser.add_argument('--timeout', type=float, default=30.0)
    parser.add_argument('--workers', type=int, default=6)
    args = parser.parse_args(argv)
    need(math.isfinite(args.timeout) and 1 <= args.timeout <= 60 and 1 <= args.workers <= 8, 'INVALID_NETWORK_BUDGET')
    origin = args.origin.rstrip('/')
    need(PINNED.fullmatch(origin), 'Pinned 8-hex origin required')
    out_path = GATE.local_path(args.output, exists=False)
    need(out_path.parent.is_dir(), 'OUTPUT_PARENT_MISSING')
    need(not out_path.exists(), 'Output already exists; preserve prior evidence')

    manifest, manifest_sha, inputs = snapshot_inputs(args.manifest, args.upload_dir)
    need(str(out_path) not in inputs.raw and GATE.local_path(args.upload_dir, directory=True) not in out_path.parents, 'OUTPUT_OVERLAPS_INPUT')
    files = manifest['files']
    public = {k: v for k, v in files.items() if v['kind'] != 'control'}
    control = files['404.html']

    rows = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as pool:
        futs = [pool.submit(fetch_one, origin, name, item, args.timeout) for name, item in sorted(public.items())]
        for fut in concurrent.futures.as_completed(futs):
            rows.append(fut.result())
    rows.sort(key=lambda r: r['path'])

    missing_js = fetch_one(origin, 'assets/yia-missing-' + uuid.uuid4().hex + '.js', None, args.timeout, missing=True, control=control)
    missing_mjs = fetch_one(origin, 'assets/yia-missing-' + uuid.uuid4().hex + '.mjs', None, args.timeout, missing=True, control=control)

    try:
        inputs.unchanged()
        _, after_sha, _ = snapshot_inputs(args.manifest, args.upload_dir)
        inputs_unchanged = after_sha == manifest_sha
    except (GATE.GateError, OSError, ValueError):
        inputs_unchanged = False
    passed = (
        inputs_unchanged
        and all(r['passed'] for r in rows)
        and missing_js['passed']
        and missing_mjs['passed']
    )
    report = {
        'schema': 1,
        'status': 'CDN_PUBLIC_ACCEPTANCE_PASSED' if passed else 'CDN_PUBLIC_ACCEPTANCE_FAILED',
        'passed': passed,
        'inputs_unchanged': inputs_unchanged,
        'verified_at': dt.datetime.now(dt.timezone.utc).isoformat(),
        'cdn_origin': origin,
        'manifest_sha256': manifest_sha,
        'public_files': len(rows),
        'public': rows,
        'missing_js': missing_js,
        'missing_mjs': missing_mjs,
        'site_deployed': False,
    }
    if passed:
        GATE.accepted_resources(report, manifest_sha, files, origin)
        GATE.accepted_resources({**report, 'missing_js': missing_mjs}, manifest_sha, files, origin)
    raw = (json.dumps(report, ensure_ascii=False, indent=2) + '\n').encode('utf-8')
    with out_path.open('xb') as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())
    failed = [r['path'] for r in rows if not r['passed']]
    print(json.dumps({
        'status': report['status'], 'passed': passed, 'cdn_origin': origin,
        'public_files': len(rows), 'failed': failed,
        'missing_js_passed': missing_js['passed'], 'missing_mjs_passed': missing_mjs['passed'],
        'output': str(out_path),
    }, ensure_ascii=False))
    if not passed:
        raise SystemExit(1)


if __name__ == '__main__':
    try:
        main()
    except (GATE.GateError, OSError, ValueError) as error:
        reason = str(error) if isinstance(error, GATE.GateError) else type(error).__name__
        print(json.dumps({'status': 'CDN_PUBLIC_ACCEPTANCE_FAILED', 'passed': False,
                          'reason': reason, 'site_deployed': False}))
        raise SystemExit(1)
