"""使用真实门禁输入、合成归档和独立临时目录验证审批边界。"""
import json
from pathlib import Path
import shutil
import tempfile
import time
import unittest
from unittest.mock import patch

import delivery as cd
import delivery_probe as probe
import test_deployment_cli as fixtures
import test_release_gate as gate


def candidate(test, folder):
    fixture = gate.ReleaseGateTest()
    fixture.setUp()
    test.addCleanup(fixture.doCleanups)
    root = folder / 'candidate'
    shutil.copytree(fixture.build, root / 'frontend')
    shutil.copytree(fixture.build / 'assets', root / 'cdn-upload/assets')
    (root / 'cdn-upload/_headers').write_bytes(b'/*\n')
    (root / 'cdn-upload/404.html').write_bytes(b'<html>404</html>')
    fixture.tests_path = Path(shutil.copyfile(fixture.tests_path, root / 'frontend-tests.json'))
    fixture.refresh_proof()
    shutil.copyfile(fixture.manifest_path, root / 'cdn-manifest.json')
    shutil.copyfile(fixture.proof_path, root / 'build-proof.json')
    override = patch.object(cd.evidence, 'ROOT', fixture.source_root)
    override.start()
    test.addCleanup(override.stop)


def package(archive, change):
    files = fixtures.archive_fixture(archive.parent.parent / 'sample.tar.gz')
    source = dict(json.loads(files['SOURCE.json']), **cd.evidence.bindings(archive.parent.parent))
    source.update(base_commit='b' * 40, source_status=[], frontend_public_cdn_origin='https://abcdef12.yia-static-pilot.pages.dev')
    source.update(change)
    receipt = json.loads(files['FRONTEND-GATE.json'])
    receipt.update(manifest_sha256=source['frontend_cdn_manifest_sha256'],
                   build_proof_sha256=source['frontend_build_proof_sha256'],
                   cdn_acceptance_sha256=source['frontend_cdn_acceptance_sha256'])
    raw = json.dumps(receipt).encode()
    source['frontend_gate_receipt_sha256'] = cd.P.sha(raw)
    for name, data in [('-entry/entry-receipt.json', raw), ('-backend/backend-build-proof.json', files['BACKEND-BUILD.json'])]:
        target = archive.parent / (fixtures.NEW + name)
        target.parent.mkdir()
        target.write_bytes(data)
    fixtures.archive_fixture(archive, changes={'FRONTEND-GATE.json': raw, 'SOURCE.json': json.dumps(source).encode()})


class SafetyTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()

    def test_snapshot_is_independent_and_rechecked(self):
        candidate(self, self.root)
        root = self.root / 'candidate'
        snapshot, files, _ = cd.evidence.freeze_upload(root)
        (root / 'cdn-upload/_headers').write_bytes(b'changed')
        cd.evidence.verify_snapshot(snapshot, files)
        (snapshot / 'hidden').mkdir()
        with self.assertRaisesRegex(ValueError, 'UNEXPECTED_UPLOAD_MEMBER'):
            cd.evidence.verify_snapshot(snapshot, files)

    def test_concurrent_execution_does_not_stop_the_owner(self):
        with cd.recovery.exclusive(self.root):
            with self.assertRaises(FileExistsError), cd.recovery.exclusive(self.root):
                self.fail('duplicate execution')
            self.assertTrue((self.root / 'execute.lock').exists())
        self.assertFalse((self.root / 'STOP-SERVER-SESSION').exists())

    def test_close_unconfirmed(self):
        cd.save(self.root / 'server-session-state.json', dict(status='closed', authenticated=True))
        self.assertFalse(cd.recovery.closed(self.root))
        with patch.object(cd.recovery.time, 'monotonic', side_effect=[0, 11]), self.assertRaisesRegex(
                ValueError, 'SESSION_CLOSE_UNCONFIRMED'):
            cd.recovery.stop(self.root)
        self.assertTrue((self.root / 'STOP-SERVER-SESSION').is_file())

    def test_recovery_refuses_existing_target(self):
        with patch.object(probe.Path, 'lstat', return_value=None), self.assertRaisesRegex(ValueError, 'TARGET_ALREADY_EXISTS'):
            probe.partial_state('/root/staging-' + fixtures.NEW[:-12], fixtures.NEW, 'a' * 64, 20, 'b' * 64)

    def test_readonly_probe_matches_backup_and_partial_then_detects_drift(self):
        stage = '/root/staging-' + fixtures.NEW.removesuffix('-linux-amd64')
        plan_sha, archive_sha = 'a' * 64, 'b' * 64
        folder = self.root / stage[1:]
        folder.mkdir(parents=True)
        success = self.root / 'var/backups/yia-blog/daily/fixture/success.json'
        success.parent.mkdir(parents=True)
        success.write_bytes(b'{}')
        cd.save(folder / 'backup-receipt.json', dict(backup='fixture', status='BACKUP_OK', at=time.time(),
                                                      plan_sha256=plan_sha, success_sha256=cd.digest(success)))
        (folder / (archive_sha + '.partial')).write_bytes(b'abc')
        with patch.object(probe, 'Path', side_effect=lambda name: self.root / name.lstrip('/')):
            actual = probe.partial_state(stage, fixtures.NEW, archive_sha, 10, plan_sha)
            self.assertEqual(actual, dict(offset=3, prefix=cd.P.sha(b'abc'), plan_sha256=plan_sha))
            success.write_bytes(b'changed')
            with self.assertRaisesRegex(ValueError, 'BASELINE_UNCONFIRMED'):
                probe.partial_state(stage, fixtures.NEW, archive_sha, 10, plan_sha)

    def test_recovery_requires_original_plan_and_prefix(self):
        archive = self.root / 'fixture'
        archive.write_bytes(b'12345678')
        plan = dict(tarball_path=str(archive), tarball_bytes=8)
        cd.save(self.root / 'plan.json', plan)
        good = dict(offset=3, prefix=cd.P.sha(b'123'), plan_sha256=cd.digest(self.root / 'plan.json'))
        cd.recovery.verify_prefix(self.root, plan, good)
        for bad in [dict(offset=9), dict(prefix='f' * 64), dict(plan_sha256='c' * 64)]:
            with self.assertRaises(ValueError):
                cd.recovery.verify_prefix(self.root, plan, dict(good, **bad))
