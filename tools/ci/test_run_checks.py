import importlib.util
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('run_checks', Path(__file__).with_name('run_checks.py'))
checks = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checks)


class SkipPolicyTests(unittest.TestCase):
    def test_expected_platform_skip_requires_exact_name_and_reason(self):
        name, reason = next(iter(checks.LINUX_SKIPS.items()))
        self.assertEqual(checks.skip_errors([(name, reason)], 'codex', 'linux'), [])
        self.assertTrue(checks.skip_errors([(name, reason)], 'codex', 'win32'))
        self.assertTrue(checks.skip_errors([(name, reason + ' changed')], 'codex', 'linux'))
        self.assertTrue(checks.skip_errors([(name + '_new', reason)], 'codex', 'linux'))

    def test_native_regression_cannot_skip_on_windows(self):
        name = next(name for name in checks.LINUX_SKIPS if 'WindowsNativeIntegrationTests' in name)
        self.assertTrue(checks.skip_errors([(name, 'Windows native IPC and process Job integration')], 'native', 'win32'))
        name, reason = next(iter(checks.WINDOWS_SKIPS.items()))
        self.assertEqual(checks.skip_errors([(name, reason)], 'native', 'win32'), [])

    def test_release_and_guard_contracts_allow_no_skips(self):
        name, reason = next(iter(checks.WINDOWS_SKIPS.items()))
        for group in ('guards', 'deploy', 'ubuntu'):
            self.assertTrue(checks.skip_errors([(name, reason)], group, 'win32'))

    def test_unrecognised_platform_is_not_an_implicit_allowlist(self):
        name, reason = next(iter(checks.LINUX_SKIPS.items()))
        self.assertTrue(checks.skip_errors([(name, reason)], 'codex', 'darwin'))


class PytestReportTests(unittest.TestCase):
    def parse(self, contents):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / 'pytest.xml'
            path.write_text(contents, encoding='utf-8')
            return checks.junit_counts(path)

    def test_counts_executed_cases_and_all_non_success_states(self):
        result = self.parse('<testsuites><testsuite><testcase/><testcase><failure/></testcase>'
                            '<testcase><error/></testcase><testcase><skipped/></testcase></testsuite></testsuites>')
        self.assertEqual(result, {'tests': 4, 'failures': 1, 'errors': 1, 'skipped': 1})

    def test_empty_report_does_not_claim_executed_tests(self):
        self.assertEqual(self.parse('<testsuites/>')['tests'], 0)


class CollectionTests(unittest.TestCase):
    def test_unrelated_tests_do_not_replace_a_missing_native_contract(self):
        ids = set(checks.NATIVE_REQUIRED)
        ids.update(module + '.Fixture.test_example' for module in
                   (*checks.CODEX_MODULES, 'test_bridge_extra', 'test_export_extra'))
        self.assertEqual(checks.collection_errors(ids, 'native'), [])
        removed = next(iter(checks.NATIVE_REQUIRED))
        ids.remove(removed)
        self.assertIn('missing native contract: ' + removed, checks.collection_errors(ids, 'native'))

    def test_partial_module_collection_is_rejected(self):
        self.assertTrue(checks.collection_errors({'test_bridge_extra.Fixture.test_example'}, 'codex'))
        self.assertEqual(checks.collection_errors({'Fixture.test_example'}, 'deploy'), [])


if __name__ == '__main__':
    unittest.main()
