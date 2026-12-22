"""发布门禁回归：真实构建/回执绑定、原站回退和缓存/路径边界。"""
import argparse
import copy
import importlib.util
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location('release_gate', Path(__file__).with_name('release_gate.py'))
GATE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(GATE)
ORIGIN = 'https://1234abcd.yia-static-pilot.pages.dev'


class ReleaseGateTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix='yia-release-gate-')
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.build = self.root / 'build'
        (self.build / 'assets').mkdir(parents=True)
        self.assets = {
            'assets/index-abcd1234.js': b'import {value} from "./lazy-efgh5678.js"; import("./lazy-efgh5678.js");',
            'assets/lazy-efgh5678.js': b'export const value = 1;',
            'assets/index-ijkl9012.css': b'body {background: url("./image-mnop3456.svg");}',
            'assets/image-mnop3456.svg': b'<svg xmlns="http://www.w3.org/2000/svg"/>',
        }
        self.html = ('<!doctype html>\n<html><head><link rel="icon" href="./favicon.svg?v=one">'
                     '<script type="module" crossorigin src="./assets/index-abcd1234.js"></script>'
                     '<link rel="stylesheet" href="./assets/index-ijkl9012.css"></head><body></body></html>')
        (self.build / 'index.html').write_text(self.html, encoding='utf-8')
        (self.build / 'favicon.svg').write_bytes(b'<svg/>')
        for name, body in self.assets.items():
            (self.build / name).write_bytes(body)
        self.manifest_path = self.root / 'manifest.json'
        self.acceptance_path = self.root / 'accepted.json'
        self.proof_path = self.root / 'build-proof.json'
        self.source_root = self.root / 'source'
        (self.source_root / 'blog-web/src').mkdir(parents=True)
        (self.source_root / 'blog-web/tests').mkdir(parents=True)
        (self.source_root / 'deploy').mkdir()
        (self.source_root / 'blog-web/src/main.ts').write_text('export const app = 1;', encoding='utf-8')
        (self.source_root / 'blog-web/tests/main.test.ts').write_text('test("app", () => {});', encoding='utf-8')
        self.producer_path = self.source_root / 'deploy/build_frontend_candidate.mjs'
        self.producer_path.write_bytes(Path(__file__).with_name('build_frontend_candidate.mjs').read_bytes())
        self.tests_path = self.root / 'frontend-tests.json'
        self.tests_path.write_bytes(GATE.encoded({'success': True, 'numFailedTests': 0, 'numFailedTestSuites': 0,
                                                 'numPassedTests': 1, 'numTotalTests': 1,
                                                 'testResults': [{'status': 'passed'}]}))
        self.refresh_evidence()

    def refresh_evidence(self):
        files = {name: {'bytes': len(body), 'sha256': GATE.sha(body), 'kind': 'asset'}
                 for name, body in self.assets.items()}
        for name, body in (('_headers', b'/*\n'), ('404.html', b'<html>404</html>')):
            files[name] = {'bytes': len(body), 'sha256': GATE.sha(body), 'kind': 'control'}
        self.manifest = {'schema': 1, 'fileCount': len(files), 'assetFiles': len(self.assets),
                         'appearanceFiles': 0, 'expandedBytes': sum(item['bytes'] for item in files.values()),
                         'files': files}
        self.manifest_path.write_bytes(GATE.encoded(self.manifest))
        rows = []
        for name, body in self.assets.items():
            suffix = Path(name).suffix
            if suffix == '.mjs':
                suffix = '.js'  # 模块 worker 与普通 JS 使用同一合法 MIME 集合。
            rows.append({'path': name, 'origin': ORIGIN, 'final_url': ORIGIN + '/' + name,
                         'passed': True, 'http_status': 200, 'decoded_bytes': len(body), 'decoded_sha256': GATE.sha(body),
                         'source_bytes_match': True, 'mime_type_valid': True, 'cors_valid': True,
                         'timing_allow_origin_valid': True, 'cache_policy_valid': True,
                         'headers': {'Content-Type': sorted(GATE.MIME[suffix])[0],
                                     'Access-Control-Allow-Origin': '*', 'Timing-Allow-Origin': '*',
                                     'Cache-Control': 'public, max-age=604800, immutable'}})
        missing_name = 'assets/missing-fixture.js'
        missing = {'path': missing_name, 'origin': ORIGIN, 'final_url': ORIGIN + '/' + missing_name,
                   'passed': True, 'http_status': 404, 'decoded_bytes': files['404.html']['bytes'],
                   'decoded_sha256': files['404.html']['sha256'], 'missing_js_returns_real_404': True,
                   'body_matches_local_404_control': True, 'cache_policy_valid': True,
                   'cors_valid': True, 'timing_allow_origin_valid': True,
                   'headers': {'Content-Type': 'text/html; charset=utf-8', 'Access-Control-Allow-Origin': '*',
                               'Timing-Allow-Origin': '*', 'Cache-Control': 'no-store'}}
        self.accepted = {'passed': True, 'inputs_unchanged': True, 'cdn_origin': ORIGIN,
                         'manifest_sha256': GATE.sha(self.manifest_path.read_bytes()),
                         'public_files': len(rows), 'public': rows, 'missing_js': missing}
        self.write_acceptance()
        self.refresh_proof()

    def refresh_proof(self):
        source_files = {path.relative_to(self.source_root).as_posix(): GATE.sha(path.read_bytes())
                        for path in self.source_root.rglob('*') if path.is_file()}
        self.proof = {'schema': 2, 'status': 'FRONTEND_CANDIDATE_BUILT', 'passed': True,
                      'configuration': {'base': './', 'VITE_API_BASE_URL': '/api/blog/v1',
                                        'VITE_PUBLIC_CDN_ORIGIN': 'https://yia-static-pilot.pages.dev'},
                      'source_root': str(self.source_root), 'source_files': source_files,
                      'producer_path': str(self.producer_path), 'producer_sha256': GATE.sha(self.producer_path.read_bytes()),
                      'test_result_path': str(self.tests_path),
                      'frontend_tests': {'sha256': GATE.sha(self.tests_path.read_bytes()), 'files': 1, 'passed': 1, 'exit_code': 0},
                      'typecheck_exit_code': 0, 'production_build_exit_code': 0,
                      'build_html_sha256': GATE.sha((self.build / 'index.html').read_bytes()),
                      'favicon_sha256': GATE.sha((self.build / 'favicon.svg').read_bytes()),
                      'cdn_manifest_sha256': GATE.sha(self.manifest_path.read_bytes())}
        self.proof_path.write_bytes(GATE.encoded(self.proof))

    def write_acceptance(self):
        self.acceptance_path.write_bytes(GATE.encoded(self.accepted))

    def args(self, action='check-inputs', **changes):
        values = {'action': action, 'build_dir': str(self.build), 'manifest': str(self.manifest_path),
                  'build_proof': str(self.proof_path),
                  'cdn_acceptance': str(self.acceptance_path), 'cdn_origin': ORIGIN,
                  'output_dir': str(self.root / 'pinned'), 'entry_dir': str(self.root / 'pinned'),
                  'public_dir': str(self.root / 'public')}
        values.update(changes)
        return argparse.Namespace(**values)

    def test_prepare_pins_current_build_and_preserves_all_other_html(self):
        before = {name: body for name, body in self.assets.items()}
        result = GATE.run(self.args('prepare'))
        self.assertTrue(result['passed'])
        html = (self.root / 'pinned/index.html').read_text(encoding='utf-8')
        self.assertIn(ORIGIN + '/assets/index-abcd1234.js', html)
        self.assertIn('href="/favicon.svg?v=one"', html)
        self.assertEqual(html.replace(ORIGIN + '/', './').replace('href="/favicon', 'href="./favicon'), self.html)
        self.assertEqual((self.build / 'index.html').read_text(encoding='utf-8'), self.html)
        self.assertEqual({name: (self.build / name).read_bytes() for name in before}, before)
        self.assertTrue(GATE.run(self.args('verify'))['passed'])

    def test_check_inputs_has_no_output_or_network(self):
        self.assertTrue(GATE.run(self.args())['passed'])
        self.assertFalse((self.root / 'pinned').exists())

    def test_package_rejects_original_same_site_entry(self):
        GATE.run(self.args('prepare'))
        shutil.copytree(self.build, self.root / 'public')
        with self.assertRaisesRegex(GATE.GateError, 'PACKAGE_ENTRY_NOT_VERIFIED'):
            GATE.run(self.args('check-package'))

    def test_package_accepts_pinned_entry_and_retained_old_assets(self):
        GATE.run(self.args('prepare'))
        shutil.copytree(self.build, self.root / 'public')
        shutil.copyfile(self.root / 'pinned/index.html', self.root / 'public/index.html')
        (self.root / 'public/assets/old-oldold12.js').write_bytes(b'old release retained')
        self.assertTrue(GATE.run(self.args('check-package'))['passed'])
        (self.root / 'public/assets/lazy-efgh5678.js').write_bytes(b'tampered')
        with self.assertRaisesRegex(GATE.GateError, 'PACKAGE_ASSET_CHANGED'):
            GATE.run(self.args('check-package'))

    def test_old_acceptance_cannot_validate_new_build(self):
        (self.build / 'assets/index-abcd1234.js').write_bytes(b'changed release')
        with self.assertRaisesRegex(GATE.GateError, 'BUILD_ASSET_DIFFERS_FROM_CDN'):
            GATE.run(self.args())

    def test_report_with_old_manifest_hash_rejected(self):
        self.accepted['manifest_sha256'] = '0' * 64
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_ACCEPTANCE_NOT_BOUND'):
            GATE.run(self.args())

    def test_passed_flag_cannot_hide_cached_404(self):
        self.accepted['missing_js']['headers']['Cache-Control'] = 'no-store, max-age=600'
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_404_CACHE_OR_HEADERS_INVALID'):
            GATE.run(self.args())

    def test_passed_flag_cannot_hide_html_served_as_script(self):
        self.accepted['public'][0]['headers']['Content-Type'] = 'text/html'
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_RESPONSE_HEADERS_INVALID'):
            GATE.run(self.args())

    def test_resource_must_have_exact_seven_day_cache(self):
        self.accepted['public'][0]['headers']['Cache-Control'] = 'public, max-age=0, immutable'
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_RESOURCE_CACHE_INVALID'):
            GATE.run(self.args())

    def test_failed_404_or_spa_fallback_rejected(self):
        self.accepted['missing_js']['http_status'] = 200
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_404_CONTENT_OR_STATUS_MISMATCH'):
            GATE.run(self.args())

    def test_duplicate_resource_rows_rejected(self):
        self.accepted['public'][-1] = copy.deepcopy(self.accepted['public'][0])
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_ACCEPTANCE_FILE_SET_MISMATCH'):
            GATE.run(self.args())

    def test_unversioned_script_cannot_receive_release_cache(self):
        original = self.assets.pop('assets/index-abcd1234.js')
        self.assets['assets/index.js'] = original
        (self.build / 'assets/index-abcd1234.js').rename(self.build / 'assets/index.js')
        self.refresh_evidence()
        with self.assertRaisesRegex(GATE.GateError, 'VERSIONED_JS_CSS_REQUIRED'):
            GATE.run(self.args())

    def test_stable_alias_and_other_project_rejected(self):
        for origin in ('https://yia-static-pilot.pages.dev', 'https://1234abcd.other-project.pages.dev',
                       ORIGIN + '?token=example', ORIGIN + '/assets'):
            with self.subTest(origin=origin), self.assertRaisesRegex(GATE.GateError, 'VERIFIED_PINNED_CDN'):
                GATE.run(self.args(cdn_origin=origin))

    def test_mixed_origin_html_rejected(self):
        (self.build / 'index.html').write_text(self.html.replace('./assets/index-abcd1234.js',
                                                                'https://5678abcd.yia-static-pilot.pages.dev/assets/index-abcd1234.js'))
        self.refresh_proof()
        with self.assertRaisesRegex(GATE.GateError, 'ENTRY_OUTSIDE_BUILD_ASSETS'):
            GATE.run(self.args())

    def test_private_or_traversal_manifest_path_rejected(self):
        for path in ('assets/../secret.js', '.private/secret.js', 'assets/.env', 'assets/back\\slash.js'):
            with self.subTest(path=path), self.assertRaises(GATE.GateError):
                GATE.safe_path(path)

    def test_absolute_and_missing_static_dependencies_rejected(self):
        for reference in ('/assets/lazy-efgh5678.js', 'https://example.com/lazy-efgh5678.js', './missing-efgh5678.js'):
            with self.subTest(reference=reference):
                self.assets['assets/index-abcd1234.js'] = ('import("' + reference + '");').encode()
                (self.build / 'assets/index-abcd1234.js').write_bytes(self.assets['assets/index-abcd1234.js'])
                self.refresh_evidence()
                with self.assertRaises(GATE.GateError):
                    GATE.run(self.args())

    def test_import_examples_in_strings_and_comments_are_not_dependencies(self):
        source = br'''const example = 'import {value} from "react-router/dom"'; /* import("./missing.js") */
                     const re = /import\("example"\)/; import("./lazy-efgh5678.js");
                     async function generic(module) { return import(module); }'''
        self.assets['assets/index-abcd1234.js'] = source
        (self.build / 'assets/index-abcd1234.js').write_bytes(source)
        self.refresh_evidence()
        self.assertTrue(GATE.run(self.args())['passed'])

    def test_vite_preload_and_css_dependencies_checked(self):
        self.assertEqual(GATE.javascript_dependencies('const __vite__mapDeps=(i,m=__vite__mapDeps,d=(m.f||(m.f=["./lazy-efgh5678.js"])))=>i.map(i=>d[i]);'), ['./lazy-efgh5678.js'])
        self.assets['assets/index-ijkl9012.css'] = b'body {background: url("../.private/secret.svg");}'
        (self.build / 'assets/index-ijkl9012.css').write_bytes(self.assets['assets/index-ijkl9012.css'])
        self.refresh_evidence()
        with self.assertRaises(GATE.GateError):
            GATE.run(self.args())

    def add_module_worker(self):
        worker = 'assets/pdf.worker-ABCDEFGH.mjs'
        leaf = 'assets/worker-helper-IJKLMNOP.mjs'
        self.assets[worker] = b'import "./worker-helper-IJKLMNOP.mjs"; export const worker = 1;'
        self.assets[leaf] = b'export const helper = 1;'
        self.assets['assets/index-abcd1234.js'] = (
            b'new Worker(new URL("./pdf.worker-ABCDEFGH.mjs", import.meta.url), {type:"module"});')
        for name, body in self.assets.items():
            (self.build / name).write_bytes(body)
        self.refresh_evidence()
        return worker, leaf

    def test_module_worker_and_transitive_module_dependencies_are_verified(self):
        worker, leaf = self.add_module_worker()
        result = GATE.run(self.args('prepare'))
        self.assertTrue(result['passed'])
        graph = json.loads((self.root / 'pinned/entry-receipt.json').read_bytes())['dependency_graph']
        self.assertIn({'from': 'assets/index-abcd1234.js', 'to': worker}, graph)
        self.assertIn({'from': worker, 'to': leaf}, graph)
        self.assertTrue(GATE.run(self.args('verify'))['passed'])

    def test_module_worker_html_mime_is_rejected(self):
        worker, _ = self.add_module_worker()
        row = next(row for row in self.accepted['public'] if row['path'] == worker)
        row['headers']['Content-Type'] = 'text/html'
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_RESPONSE_HEADERS_INVALID'):
            GATE.run(self.args())

    def test_module_worker_requires_versioned_hash_name(self):
        worker, _ = self.add_module_worker()
        body = self.assets.pop(worker)
        self.assets['assets/pdf.worker.mjs'] = body
        (self.build / worker).rename(self.build / 'assets/pdf.worker.mjs')
        self.refresh_evidence()
        with self.assertRaisesRegex(GATE.GateError, 'VERSIONED_JS_CSS_REQUIRED'):
            GATE.run(self.args())

    def test_module_worker_missing_external_and_private_dependencies_are_rejected(self):
        for reference, reason in (('./missing-ABCDEFGH.mjs', 'ASSET_DEPENDENCY_MISSING'),
                                  ('https://example.com/worker.mjs', 'ASSET_DEPENDENCY_MUST_BE_RELATIVE'),
                                  ('../.private/secret.mjs', 'UNSAFE_PUBLIC_PATH'),
                                  ('/assets/worker.mjs', 'ASSET_DEPENDENCY_MUST_BE_RELATIVE')):
            with self.subTest(reference=reference), self.assertRaisesRegex(GATE.GateError, reason):
                GATE.dependency_graph({'assets/worker-ABCDEFGH.mjs': ('import "' + reference + '";').encode()})

    def test_module_worker_missing_404_acceptance_is_verified(self):
        missing = self.accepted['missing_js']
        missing['path'] = 'assets/missing-fixture.mjs'
        missing['final_url'] = ORIGIN + '/' + missing['path']
        self.write_acceptance()
        self.assertTrue(GATE.run(self.args())['passed'])
        missing['http_status'] = 200
        self.write_acceptance()
        with self.assertRaisesRegex(GATE.GateError, 'CDN_404_CONTENT_OR_STATUS_MISMATCH'):
            GATE.run(self.args())

    def test_module_script_entry_is_pinned(self):
        original = self.assets.pop('assets/index-abcd1234.js')
        self.assets['assets/index-abcd1234.mjs'] = original
        (self.build / 'assets/index-abcd1234.js').rename(self.build / 'assets/index-abcd1234.mjs')
        self.html = self.html.replace('index-abcd1234.js', 'index-abcd1234.mjs')
        (self.build / 'index.html').write_text(self.html, encoding='utf-8')
        self.refresh_evidence()
        self.assertTrue(GATE.run(self.args('prepare'))['passed'])
        self.assertIn(ORIGIN + '/assets/index-abcd1234.mjs', (self.root / 'pinned/index.html').read_text(encoding='utf-8'))

    def test_disabled_cdn_configuration_rejected(self):
        self.proof['configuration']['VITE_PUBLIC_CDN_ORIGIN'] = ''
        self.proof_path.write_bytes(GATE.encoded(self.proof))
        with self.assertRaisesRegex(GATE.GateError, 'BUILD_CONFIGURATION_NOT_CDN_RELATIVE'):
            GATE.run(self.args())

    def test_source_producer_and_test_changes_rejected(self):
        for name, reason in (('blog-web/src/main.ts', 'BUILD_SOURCE_CHANGED'),
                             ('deploy/build_frontend_candidate.mjs', 'BUILD_SOURCE_CHANGED')):
            with self.subTest(name=name):
                path = self.source_root / name
                before = path.read_bytes()
                path.write_bytes(b'changed after build')
                with self.assertRaisesRegex(GATE.GateError, reason):
                    GATE.run(self.args())
                path.write_bytes(before)
        self.tests_path.write_bytes(GATE.encoded({'success': False}))
        with self.assertRaisesRegex(GATE.GateError, 'FRONTEND_TEST_RESULT_CHANGED_OR_FAILED'):
            GATE.run(self.args())

    def test_replaced_producer_cannot_pass_by_rehashing_its_own_proof(self):
        self.producer_path.write_bytes(b'// unrelated producer claiming that tests passed')
        digest = GATE.sha(self.producer_path.read_bytes())
        self.proof['source_files']['deploy/build_frontend_candidate.mjs'] = digest
        self.proof['producer_sha256'] = digest
        self.proof_path.write_bytes(GATE.encoded(self.proof))
        with self.assertRaisesRegex(GATE.GateError, 'BUILD_PRODUCER_CHANGED'):
            GATE.run(self.args())

    def test_build_proof_cannot_validate_other_html(self):
        (self.build / 'index.html').write_bytes(b'<html>another build</html>')
        with self.assertRaisesRegex(GATE.GateError, 'BUILD_PROOF_NOT_BOUND_TO_CANDIDATE'):
            GATE.run(self.args())

    def test_frozen_legacy_proof_reads_its_own_source_not_current_worktree(self):
        freeze = {'status': 'PUBLISHED_FRONTEND_SOURCE_FROZEN', 'configuration': self.proof['configuration'],
                  'files': {name: {'sha256': digest} for name, digest in self.proof['source_files'].items()}}
        extra = {'files': {}}
        freeze_path, extra_path = self.root / 'frozen-source.json', self.root / 'supplemental-published-inputs.json'
        freeze_path.write_bytes(GATE.encoded(freeze))
        extra_path.write_bytes(GATE.encoded(extra))
        legacy = {**self.proof, 'schema': 1, 'status': 'LOCAL_CDN_RECOVERY_BUILD_VERIFIED',
                  'source_files': len(freeze['files']), 'frozen_source_sha256': GATE.sha(freeze_path.read_bytes()),
                  'supplemental_source_sha256': GATE.sha(extra_path.read_bytes())}
        self.proof_path.write_bytes(GATE.encoded(legacy))
        self.assertTrue(GATE.run(self.args())['passed'])
        proof = GATE.context(self.args())[-1]
        self.assertEqual(proof['source_method'], 'FROZEN_PUBLISHED_SOURCE_VERIFIED_NOT_CURRENT_WORKTREE')
        (self.source_root / 'blog-web/src/main.ts').write_bytes(b'changed frozen input')
        with self.assertRaisesRegex(GATE.GateError, 'FROZEN_BUILD_SOURCE_CHANGED'):
            GATE.run(self.args())

    def test_frozen_source_document_tamper_rejected(self):
        freeze = {'status': 'PUBLISHED_FRONTEND_SOURCE_FROZEN', 'configuration': self.proof['configuration'],
                  'files': {name: {'sha256': digest} for name, digest in self.proof['source_files'].items()}}
        freeze_path, extra_path = self.root / 'frozen-source.json', self.root / 'supplemental-published-inputs.json'
        freeze_path.write_bytes(GATE.encoded(freeze))
        extra_path.write_bytes(GATE.encoded({'files': {}}))
        legacy = {**self.proof, 'schema': 1, 'status': 'LOCAL_CDN_RECOVERY_BUILD_VERIFIED',
                  'source_files': len(freeze['files']), 'frozen_source_sha256': '0' * 64,
                  'supplemental_source_sha256': GATE.sha(extra_path.read_bytes())}
        self.proof_path.write_bytes(GATE.encoded(legacy))
        with self.assertRaisesRegex(GATE.GateError, 'FROZEN_SOURCE_PROOF_CHANGED'):
            GATE.run(self.args())

    def test_css_import_and_js_template_absolute_urls_rejected(self):
        for name, body in (('assets/index-ijkl9012.css', b'@import "https://example.com/theme.css";'),
                           ('assets/index-abcd1234.js', b'import(`https://example.com/lazy-efgh5678.js`);')):
            with self.subTest(name=name):
                before = self.assets[name]
                self.assets[name] = body
                (self.build / name).write_bytes(body)
                self.refresh_evidence()
                with self.assertRaisesRegex(GATE.GateError, 'ASSET_DEPENDENCY_MUST_BE_RELATIVE'):
                    GATE.run(self.args())
                self.assets[name] = before
                (self.build / name).write_bytes(before)
        self.refresh_evidence()

    def test_tampered_entry_and_receipt_cannot_be_reused(self):
        GATE.run(self.args('prepare'))
        path = self.root / 'pinned/index.html'
        original = path.read_bytes()
        path.write_bytes(original.replace(ORIGIN.encode(), b'https://sryia.cn'))
        with self.assertRaisesRegex(GATE.GateError, 'PINNED_ENTRY_CHANGED'):
            GATE.run(self.args('verify'))
        path.write_bytes(original)
        receipt = self.root / 'pinned/entry-receipt.json'
        value = json.loads(receipt.read_bytes())
        value['manifest_sha256'] = '0' * 64
        receipt.write_bytes(GATE.encoded(value))
        with self.assertRaisesRegex(GATE.GateError, 'ENTRY_RECEIPT_CHANGED'):
            GATE.run(self.args('verify'))

    def test_existing_output_is_preserved(self):
        GATE.run(self.args('prepare'))
        before = (self.root / 'pinned/index.html').read_bytes()
        with self.assertRaisesRegex(GATE.GateError, 'PRESERVE_EXISTING_OUTPUT'):
            GATE.run(self.args('prepare'))
        self.assertEqual((self.root / 'pinned/index.html').read_bytes(), before)

    def test_duplicate_json_keys_rejected(self):
        self.acceptance_path.write_text('{"passed":false,"passed":true}', encoding='utf-8')
        with self.assertRaisesRegex(GATE.GateError, 'DUPLICATE_JSON_KEY'):
            GATE.run(self.args())

    def test_cli_failure_has_json_false_and_nonzero_exit(self):
        process = subprocess.run([sys.executable, '-B', str(Path(__file__).with_name('release_gate.py')),
                                  'check-inputs', '--build-dir', str(self.build), '--manifest', str(self.manifest_path),
                                  '--build-proof', str(self.proof_path),
                                  '--cdn-acceptance', str(self.acceptance_path), '--cdn-origin', 'https://yia-static-pilot.pages.dev'],
                                 capture_output=True, text=True, encoding='utf-8', timeout=10)
        self.assertNotEqual(process.returncode, 0)
        self.assertIs(json.loads(process.stdout)['passed'], False)
        self.assertEqual(process.stderr, '')


if __name__ == '__main__':
    unittest.main()
