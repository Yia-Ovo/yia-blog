#!/usr/bin/env python3
"""Run isolated CI contracts and reject unexpected skips without retrying failures."""
from __future__ import annotations

import argparse
import contextlib
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import unittest
import xml.etree.ElementTree as ET

CODEX_MODULES = (
    'test_bridge_attachments', 'test_bridge_scheduler', 'test_desktop_proxy_integration',
    'test_desktop_transport', 'test_stdio_proxy',
)
LINUX_SKIPS = {
    'test_bridge_attachments.DiskAttachmentTests.test_windows_junction_is_rejected_without_writing_target': 'Windows junction regression',
    'test_bridge_attachments.DiskAttachmentTests.test_windows_mkstemp_window_cannot_replace_payload_or_ancestors': 'Windows mkstemp and junction regression',
    'test_bridge_attachments.DiskAttachmentTests.test_windows_junction_inserted_before_directory_handle_is_rejected': 'Windows handle acquisition and junction regression',
    'test_stdio_proxy.BrokerTests.test_named_pipe_creation_rejects_remote_clients': 'Windows pipe flags',
}
for _name in (
    'test_shared_client_dpapi_initialize_id_fields_approval_and_disconnect',
    'test_wrong_client_hmac_is_rejected_and_correct_client_can_still_connect',
    'test_client_checks_server_hmac_proof_in_the_reverse_direction',
    'test_desktop_eof_closes_native_shared_client_and_backend_job_tree',
    'test_fake_parent_exit_stops_broker_without_desktop_stdin_eof',
    'test_abrupt_broker_exit_kills_owned_job_descendants_and_stale_registry_is_ignored',
):
    LINUX_SKIPS['test_desktop_proxy_integration.WindowsNativeIntegrationTests.' + _name] = 'Windows native IPC and process Job integration'
WINDOWS_SKIPS = {
    'test_bridge_attachments.DiskAttachmentTests.test_symlink_directory_and_payload_cannot_escape_the_project':
        'Creating a symlink is unavailable on this Windows test account',
}
NATIVE_REQUIRED = set(LINUX_SKIPS) | {
    'test_desktop_launcher.DesktopLauncherTests.test_argv_stdin_stdout_stderr_and_ordinary_exit_are_preserved',
    'test_desktop_launcher.DesktopLauncherTests.test_proxy_job_closes_child_and_descendant_even_with_stdin_held_open',
    'test_desktop_launcher.DesktopLauncherTests.test_ordinary_cli_does_not_inherit_proxy_only_job_lifetime',
}


def skip_errors(skipped: list[tuple[str, str]], group: str, platform: str) -> list[str]:
    """A platform exception is tied to its exact test ID and diagnostic."""
    allowed = {}
    if group in ('codex', 'native'):
        allowed = WINDOWS_SKIPS if platform == 'win32' else LINUX_SKIPS if platform.startswith('linux') else {}
    return [test + ': ' + reason for test, reason in skipped if allowed.get(test) != reason]


def junit_counts(path: Path) -> dict[str, int]:
    cases = list(ET.parse(path).getroot().iter('testcase'))
    return {'tests': len(cases), 'failures': sum(case.find('failure') is not None for case in cases),
            'errors': sum(case.find('error') is not None for case in cases),
            'skipped': sum(case.find('skipped') is not None for case in cases)}


def suite_ids(suite: unittest.TestSuite) -> set[str]:
    ids = set()
    for item in suite:
        if isinstance(item, unittest.TestSuite):
            ids.update(suite_ids(item))
        else:
            ids.add(item.id())
    return ids


def collection_errors(ids: set[str], group: str) -> list[str]:
    """A green unrelated suite cannot replace missing native or bridge contracts."""
    missing = []
    if group in ('codex', 'native'):
        for module in (*CODEX_MODULES, 'test_bridge_extra', 'test_export_extra'):
            if not any(identity.startswith(module + '.') for identity in ids):
                missing.append('missing test module: ' + module)
    if group == 'native':
        missing.extend('missing native contract: ' + identity for identity in sorted(NATIVE_REQUIRED - ids))
    return missing


def load_file(loader: unittest.TestLoader, name: str, path: Path) -> unittest.TestSuite:
    spec = importlib.util.spec_from_file_location(name, path)
    if spec is None or spec.loader is None:
        raise RuntimeError('Cannot load test contract: ' + str(path))
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return loader.loadTestsFromModule(module)


def prepare_environment(temp: Path) -> None:
    # Test fixtures use their own files; inherited live service settings are not inputs.
    for key in list(os.environ):
        if key.startswith(('YIA_', 'QUOTE_')) or key in ('API_PROXY_TARGET', 'ETCD_ADDR'):
            os.environ.pop(key, None)
    os.environ.update(TEMP=str(temp), TMP=str(temp), TMPDIR=str(temp), PYTHONDONTWRITEBYTECODE='1',
                      QUOTE_ENABLE_LIVE_FETCH='false', QUOTE_DATA_FILE=str(temp / 'quotes.json'),
                      QUOTE_INTERNAL_TOKEN='', PYTEST_DISABLE_PLUGIN_AUTOLOAD='1')
    tempfile.tempdir = str(temp)


def native_launcher(root: Path, output: Path, loader: unittest.TestLoader) -> unittest.TestSuite:
    path = root / 'blog-server/tools/codex-sync/test_desktop_launcher.py'
    spec = importlib.util.spec_from_file_location('test_desktop_launcher', path)
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    launcher = output / 'DesktopProxyLauncher.exe'
    command = [str(module.compiler_path()), '/nologo', '/target:winexe', '/platform:x64',
               '/optimize+', '/debug-', '/checked+', '/warnaserror+', '/codepage:65001',
               '/reference:System.Web.Extensions.dll', '/out:' + str(launcher),
               str(root / 'blog-server/tools/codex-sync/DesktopProxyLauncher.cs')]
    with (output / 'launcher-build.log').open('xb') as log:
        subprocess.run(command, cwd=root, stdout=log, stderr=subprocess.STDOUT, check=True,
                       timeout=60, creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
    module.LAUNCHER = launcher
    return loader.loadTestsFromModule(module)


def collect(root: Path, group: str, output: Path) -> unittest.TestSuite:
    loader = unittest.TestLoader()
    if group in ('deploy', 'guards', 'ubuntu'):
        folder = {'deploy': root / 'deploy', 'guards': root / 'tools/repo-guard',
                  'ubuntu': root / 'deploy/ubuntu'}[group]
        return loader.discover(str(folder), pattern='test_*.py')
    codex = root / 'blog-server/tools/codex-sync'
    sys.path.insert(0, str(codex))
    suite = loader.loadTestsFromNames(CODEX_MODULES)
    suite.addTests(load_file(loader, 'test_bridge_extra', codex / 'test-bridge.py'))
    suite.addTests(load_file(loader, 'test_export_extra', codex / 'test-export-codex-chats.py'))
    if group == 'native':
        suite.addTests(native_launcher(root, output, loader))
    return suite


def run_unittest(root: Path, group: str, output: Path) -> dict:
    suite = collect(root, group, output)
    missing = collection_errors(suite_ids(suite), group)
    if missing:
        raise RuntimeError('; '.join(missing))
    with (output / 'tests.log').open('x', encoding='utf-8') as log:
        with contextlib.redirect_stdout(log), contextlib.redirect_stderr(log):
            result = unittest.TextTestRunner(stream=log, verbosity=2).run(suite)
    skipped = [(test.id(), reason) for test, reason in result.skipped]
    rejected = skip_errors(skipped, group, sys.platform)
    summary = {'tests': result.testsRun, 'failures': len(result.failures), 'errors': len(result.errors),
               'skipped': skipped, 'unexpected_skips': rejected,
               'passed': result.wasSuccessful() and result.testsRun > 0 and not rejected}
    if group == 'native':
        shell = 'powershell.exe'
        with (output / 'installer.log').open('xb') as log:
            process = subprocess.run([shell, '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File',
                                      str(root / 'blog-server/tools/codex-sync/test_desktop_proxy_install.ps1')],
                                     cwd=root, stdout=log, stderr=subprocess.STDOUT, timeout=60)
        summary['installer_exit'] = process.returncode
        try:
            contract = json.loads((output / 'installer.log').read_text(encoding='utf-8-sig'))
            summary['installer_checks'] = contract.get('passed')
            valid = contract.get('passed') == 5 and len(contract.get('checks', [])) == 5
        except (OSError, ValueError, TypeError):
            valid = False
        summary['passed'] = summary['passed'] and process.returncode == 0 and valid
    return summary


def run_quote(root: Path, output: Path) -> dict:
    report = output / 'pytest.xml'
    with (output / 'tests.log').open('xb') as log:
        process = subprocess.run([sys.executable, '-B', '-m', 'pytest', '-q', '-p', 'no:cacheprovider',
                                  '--junitxml=' + str(report), 'tests'], cwd=root / 'quote-service',
                                 stdout=log, stderr=subprocess.STDOUT, timeout=180)
    counts = junit_counts(report) if report.is_file() else {'tests': 0, 'failures': 0, 'errors': 0, 'skipped': 0}
    return {**counts, 'exit_code': process.returncode,
            'passed': process.returncode == 0 and counts['tests'] > 0 and not any(counts[key] for key in ('failures', 'errors', 'skipped'))}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('group', choices=('guards', 'deploy', 'ubuntu', 'codex', 'native', 'quote'))
    parser.add_argument('--repo-root', type=Path, default=Path(__file__).resolve().parents[2])
    parser.add_argument('--output-dir', type=Path, required=True)
    parser.add_argument('--temp-root', type=Path, required=True)
    args = parser.parse_args(argv)
    if args.group == 'native' and sys.platform != 'win32':
        parser.error('native contracts require Windows and must not be skipped')
    root = args.repo_root.resolve()
    output = args.output_dir.resolve()
    temp_root = args.temp_root.resolve()
    if len(str(temp_root).encode('utf-16-le')) // 2 > 64 and args.group in ('codex', 'native'):
        parser.error('Codex/native temporary root must be <=64 UTF-16 units; choose a short owned test directory')
    output.mkdir(parents=True, exist_ok=False)
    temp_root.mkdir(parents=True, exist_ok=True)
    started = time.monotonic()
    summary = {'group': args.group, 'platform': sys.platform, 'repo_root': str(root), 'attempts': 1}
    try:
        with tempfile.TemporaryDirectory(prefix='yc-', dir=temp_root) as temporary:
            prepare_environment(Path(temporary))
            os.chdir(root)
            summary.update(run_quote(root, output) if args.group == 'quote' else run_unittest(root, args.group, output))
    except Exception as error:
        summary.update(passed=False, exception=type(error).__name__ + ': ' + str(error))
    summary['elapsed_seconds'] = round(time.monotonic() - started, 3)
    with (output / 'results.json').open('x', encoding='utf-8') as handle:
        json.dump(summary, handle, ensure_ascii=False, indent=2)
    print(json.dumps(summary, ensure_ascii=False))
    return 0 if summary.get('passed') else 1


if __name__ == '__main__':
    raise SystemExit(main())
