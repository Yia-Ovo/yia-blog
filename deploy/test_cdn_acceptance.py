"""用合成候选和模拟HTTP响应验证匿名CDN检查，不访问公网。"""
import gzip
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest import mock
import urllib.parse
import urllib.error

SPEC = importlib.util.spec_from_file_location('cdn_acceptance_contract', Path(__file__).with_name('verify_cdn_acceptance.py'))
CDN = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CDN)
ORIGIN = 'https://1234abcd.yia-static-pilot.pages.dev'


class Response:
    def __init__(self, url, body, status=200, headers=None):
        self.url, self.stream, self.status, self.code = url, io.BytesIO(body), status, status
        self.headers = headers or {'Content-Type': 'application/javascript', 'Access-Control-Allow-Origin': '*',
                                   'Timing-Allow-Origin': '*', 'Cache-Control': 'public, max-age=604800, immutable'}

    def read(self, count):
        return self.stream.read(count)

    def geturl(self):
        return self.url

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.stream.close()


class AcceptanceContract(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.upload = self.root / 'cdn-upload'
        self.upload.mkdir()
        self.bodies = {'assets/app-AbCd1234.js': b'export const answer=42;',
                       'assets/worker-ZzYy5678.mjs': b'export const worker=true;',
                       '_headers': b'/*\n Access-Control-Allow-Origin: *\n', '404.html': b'<h1>Missing</h1>'}
        files = {}
        for name, body in self.bodies.items():
            path = self.upload / name
            path.parent.mkdir(exist_ok=True)
            path.write_bytes(body)
            files[name] = {'kind': 'asset' if name.startswith('assets/') else 'control',
                           'bytes': len(body), 'sha256': hashlib.sha256(body).hexdigest()}
        self.manifest_data = {'schema': 1, 'files': files, 'fileCount': len(files), 'assetFiles': 2,
                              'appearanceFiles': 0, 'expandedBytes': sum(len(x) for x in self.bodies.values())}
        self.manifest = self.root / 'manifest.json'
        self.manifest.write_text(json.dumps(self.manifest_data), encoding='utf-8')
        self.output = self.root / 'acceptance.json'
        self.requests = []

    def open(self, request, timeout):
        self.requests.append(request)
        name = urllib.parse.urlsplit(request.full_url).path[1:]
        if name in self.bodies:
            return Response(request.full_url, self.bodies[name])
        return Response(request.full_url, self.bodies['404.html'], 404,
                        {'Content-Type': 'text/html', 'Access-Control-Allow-Origin': '*',
                         'Timing-Allow-Origin': '*', 'Cache-Control': 'no-store'})

    def arguments(self):
        return ['--manifest', str(self.manifest), '--upload-dir', str(self.upload), '--origin', ORIGIN,
                '--output', str(self.output), '--workers', '1', '--timeout', '2']

    def run_main(self, opener=None):
        with mock.patch.object(CDN.urllib.request, 'build_opener', return_value=mock.Mock(open=opener or self.open)):
            with mock.patch('sys.stdout', new=io.StringIO()):
                CDN.main(self.arguments())

    def test_full_receipt_is_accepted_by_independent_gate_for_js_and_mjs_404(self):
        self.run_main()
        receipt = json.loads(self.output.read_text(encoding='utf-8'))
        files = self.manifest_data['files']
        digest = hashlib.sha256(self.manifest.read_bytes()).hexdigest()
        CDN.GATE.accepted_resources(receipt, digest, files, ORIGIN)
        CDN.GATE.accepted_resources({**receipt, 'missing_js': receipt['missing_mjs']}, digest, files, ORIGIN)
        self.assertEqual(len(self.requests), 4)
        for request in self.requests:
            self.assertEqual(request.get_method(), 'GET')
            self.assertFalse({'authorization', 'admin-authorization', 'cookie'} & {x.lower() for x in request.headers})

    def test_wrong_mime_and_spa_404_are_failed_and_recorded(self):
        def bad_open(request, timeout):
            response = self.open(request, timeout)
            response.headers['Content-Type'] = 'text/html'
            response.status = response.code = 200
            return response
        with self.assertRaises(SystemExit):
            self.run_main(bad_open)
        receipt = json.loads(self.output.read_text(encoding='utf-8'))
        self.assertFalse(receipt['passed'])
        self.assertFalse(receipt['missing_js']['passed'])
        saved = self.output.read_bytes()
        with self.assertRaises(ValueError):
            self.run_main()
        self.assertEqual(self.output.read_bytes(), saved)

    def test_local_file_change_during_network_checks_fails_without_rewriting_inputs(self):
        changed = False
        def changing_open(request, timeout):
            nonlocal changed
            if not changed:
                changed = True
                (self.upload / 'assets/app-AbCd1234.js').write_bytes(b'changed')
            return self.open(request, timeout)
        with self.assertRaises(SystemExit):
            self.run_main(changing_open)
        self.assertFalse(json.loads(self.output.read_text())['inputs_unchanged'])
        self.assertEqual((self.upload / 'assets/app-AbCd1234.js').read_bytes(), b'changed')

    def test_private_manifest_path_and_local_hash_mismatch_fail_before_network(self):
        for name, mutation in [('private', lambda d: d['files'].update({'.private/data.js': d['files']['assets/app-AbCd1234.js']})),
                               ('hash', lambda d: d['files']['assets/app-AbCd1234.js'].update(sha256='0' * 64))]:
            with self.subTest(name=name):
                data = json.loads(json.dumps(self.manifest_data))
                mutation(data)
                self.manifest.write_text(json.dumps(data), encoding='utf-8')
                with mock.patch.object(CDN.urllib.request, 'build_opener') as opener:
                    with self.assertRaises(ValueError):
                        CDN.main(self.arguments())
                    opener.assert_not_called()
                self.assertFalse(self.output.exists())

    def test_existing_output_is_not_overwritten(self):
        self.output.write_bytes(b'prior failure')
        with self.assertRaises(ValueError):
            self.run_main()
        self.assertEqual(self.output.read_bytes(), b'prior failure')

    def test_gzip_expansion_is_bounded(self):
        with self.assertRaises(ValueError):
            CDN.decode_body(gzip.compress(b'x' * (1 << 20)), 'gzip', 32)
        self.assertEqual(CDN.decode_body(gzip.compress(b'abc'), 'gzip', 3), b'abc')

    def test_cross_origin_redirect_is_rejected(self):
        handler = CDN.SameOriginRedirect(ORIGIN)
        request = CDN.urllib.request.Request(ORIGIN + '/assets/app-AbCd1234.js')
        with self.assertRaises(urllib.error.HTTPError) as caught:
            handler.redirect_request(request, None, 302, '', {}, 'https://other.example.invalid/secret')
        caught.exception.close()

    def test_invalid_network_budget_and_unpinned_origin_do_not_start_requests(self):
        for value in ('nan', 'inf', '0', '61'):
            args = self.arguments()
            args[-1] = value
            with self.assertRaises(ValueError):
                CDN.main(args)
        args = self.arguments()
        args[5] = 'https://yia-static-pilot.pages.dev'
        with self.assertRaises(ValueError):
            CDN.main(args)


if __name__ == '__main__':
    unittest.main()
