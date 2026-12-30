#!/usr/bin/env python3
"""Unit tests: temporary files and mocked services only; no server connections."""
import importlib.util
import io
import json
import os
from pathlib import Path
import stat
import sys
import tarfile
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import MagicMock, patch

if sys.platform == 'win32':
    sys.modules['fcntl'] = MagicMock()
    sys.modules['resource'] = MagicMock()
spec = importlib.util.spec_from_file_location('backup', Path(__file__).with_name('backup.py'))
b = importlib.util.module_from_spec(spec)
spec.loader.exec_module(b)

class BackupTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)

    def archive(self, corrupt=False, extra=None):
        manifest = {'sha256': {}}
        for name in b.PAYLOADS:
            (self.root / name).write_bytes(name.encode())
            manifest['sha256'][name] = b.digest(self.root / name)
        (self.root / 'manifest.json').write_text(json.dumps(manifest))
        if corrupt:
            (self.root / 'database.sql').write_bytes(b'changed')
        target = self.root / 'snapshot.tar.gz'
        with tarfile.open(target, 'w:gz') as out:
            for name in (*b.PAYLOADS, 'manifest.json'):
                out.add(self.root / name, arcname=name)
            if extra:
                entry = tarfile.TarInfo(extra)
                entry.size = 1
                out.addfile(entry, io.BytesIO(b'x'))
        return target, manifest

    def test_archive_accepts_complete_hash_verified_payload(self):
        b.validate_archive(*self.archive())

    def test_private_ai_state_and_knowledge_are_in_config_backup_inventory(self):
        config = self.root / 'etc/yia-blog/config.prod.yaml'
        config.parent.mkdir(parents=True)
        config.write_text('server: {}')
        ai = self.root / 'var/lib/yia-blog/ai'
        (ai / 'state').mkdir(parents=True)
        (ai / 'knowledge').mkdir()
        (ai / 'state/admin-1.json').write_text('{"memory":"private progress"}')
        (ai / 'knowledge/project.md').write_text('private project notes')
        with patch.object(b, 'Path', side_effect=lambda raw: self.root / str(raw).lstrip('/')), patch.object(b, 'AI_PRIVATE', ai):
            paths, _ = b.config_paths()
        self.assertIn(ai, paths)
        target = self.root / 'private-backup.tar'
        with tarfile.open(target, 'w') as out:
            for item in paths:
                out.add(item, arcname=str(item.relative_to(self.root)))
        with tarfile.open(target) as archive:
            self.assertEqual(archive.extractfile('var/lib/yia-blog/ai/state/admin-1.json').read(), b'{"memory":"private progress"}')
            self.assertIn('var/lib/yia-blog/ai/knowledge/project.md', archive.getnames())

    def test_archive_rejects_corrupted_payload(self):
        with self.assertRaises(b.Failure):
            b.validate_archive(*self.archive(corrupt=True))

    def test_archive_rejects_traversal_and_unknown_members(self):
        for extra in ('../escape', 'unknown', 'database.sql'):
            with self.subTest(extra=extra), self.assertRaises(b.Failure):
                b.validate_archive(*self.archive(extra=extra))

    def test_archive_rejects_missing_payload(self):
        target, manifest = self.archive()
        with tarfile.open(target, 'w:gz'):
            pass
        with self.assertRaises(b.Failure):
            b.validate_archive(target, manifest)

    def test_schema_accepts_new_innodb_table(self):
        with patch.object(b, 'sql', side_effect=['article\tBASE TABLE\tInnoDB\nnovel\tBASE TABLE\tInnoDB', '0', '0', '0']):
            self.assertEqual(b.schema(), ['article', 'novel'])

    def test_schema_rejects_empty_noninnodb_view(self):
        for result in ('', 'a\tBASE TABLE\tMyISAM', 'a\tVIEW\t'):
            with patch.object(b, 'sql', return_value=result), self.assertRaises(b.Failure):
                b.schema()

    def test_schema_rejects_omitted_objects(self):
        for responses in (['1'], ['0', '1'], ['0', '0', '1']):
            with patch.object(b, 'sql', side_effect=['a\tBASE TABLE\tInnoDB', *responses]), self.assertRaises(b.Failure):
                b.schema()

    def test_schema_rejects_unsafe_identifiers(self):
        with patch.object(b, 'sql', side_effect=['a`\tBASE TABLE\tInnoDB', '0', '0', '0']), self.assertRaises(b.Failure):
            b.schema()

    def test_snapshot_failure_resumes_service(self):
        with patch.object(b, 'mark_resume') as marker, patch.object(b, 'recover') as recovery, \
             patch.object(b, 'run', side_effect=b.Failure('stop failed')), patch.object(b.signal, 'alarm', create=True):
            with self.assertRaises(b.Failure):
                b.snapshot(self.root, {})
            marker.assert_called_once()
            recovery.assert_called_once()

    def test_snapshot_dump_failure_resumes_service(self):
        with patch.object(b, 'mark_resume'), patch.object(b, 'recover') as recovery, \
             patch.object(b, 'run', side_effect=[b'', b'inactive', b.Failure('dump failed')]), \
             patch.object(b.signal, 'alarm', create=True):
            with self.assertRaises(b.Failure):
                b.snapshot(self.root, {})
            recovery.assert_called_once()

    def test_preflight_inactive_never_creates_marker_or_starts(self):
        with patch.object(b.os, 'geteuid', return_value=0, create=True), patch.object(b, 'MARKER', self.root / 'missing'), \
             patch.object(b, 'active', return_value=False), patch.object(b, 'mark_resume') as marker, \
             patch.object(b, 'run') as command:
            with self.assertRaises(b.Failure):
                b.preflight()
            marker.assert_not_called()
            command.assert_not_called()

    def test_recover_without_marker_never_starts(self):
        with patch.object(b.os, 'geteuid', return_value=0, create=True), patch.object(b, 'MARKER', self.root / 'missing'), \
             patch.object(b, 'run') as command:
            self.assertFalse(b.recover())
            command.assert_not_called()

    def recovery_context(self, boot='boot'):
        marker, boot_file = self.root / 'marker', self.root / 'boot'
        marker.write_text(json.dumps({'owner': b.OWNER, 'service': b.SERVICE, 'boot_id': boot}))
        boot_file.write_text('boot')
        return marker, boot_file

    def test_recover_valid_marker_starts_checks_health_removes_marker(self):
        marker, boot_file = self.recovery_context()
        with patch.object(b.os, 'geteuid', return_value=0, create=True), patch.object(b, 'MARKER', marker), \
             patch.object(b, 'BOOT_ID', boot_file), patch.object(b, 'safe_file', return_value=SimpleNamespace(st_size=100)), \
             patch.object(b, 'active', return_value=True), patch.object(b, 'run') as command:
            self.assertTrue(b.recover())
            self.assertEqual(command.call_count, 2)
            self.assertEqual(command.call_args_list[0].args[0][:2], ['systemctl', 'start'])
            self.assertFalse(marker.exists())

    def test_recover_failed_health_retains_marker(self):
        marker, boot_file = self.recovery_context()
        with patch.object(b.os, 'geteuid', return_value=0, create=True), patch.object(b, 'MARKER', marker), \
             patch.object(b, 'BOOT_ID', boot_file), patch.object(b, 'safe_file', return_value=SimpleNamespace(st_size=100)), \
             patch.object(b, 'active', return_value=True), patch.object(b, 'run', side_effect=[b'', b.Failure('health')]):
            with self.assertRaises(b.Failure):
                b.recover()
            self.assertTrue(marker.exists())

    def test_recover_wrong_boot_never_starts(self):
        marker, boot_file = self.recovery_context('old-boot')
        with patch.object(b.os, 'geteuid', return_value=0, create=True), patch.object(b, 'MARKER', marker), \
             patch.object(b, 'BOOT_ID', boot_file), patch.object(b, 'safe_file', return_value=SimpleNamespace(st_size=100)), \
             patch.object(b, 'run') as command:
            with self.assertRaises(b.Failure):
                b.recover()
            command.assert_not_called()

    def test_lock_conflict_closes_descriptor(self):
        info = SimpleNamespace(st_mode=stat.S_IFREG | 0o600, st_uid=0)
        path = MagicMock()
        path.parent.exists.return_value = True
        path.parent.lstat.return_value = SimpleNamespace(st_mode=stat.S_IFDIR | 0o700, st_uid=0)
        with patch.object(b, 'LOCKS', [path]), patch.object(b.os, 'open', return_value=99), \
             patch.object(b.os, 'O_NOFOLLOW', 0, create=True), patch.object(b.os, 'fstat', return_value=info), \
             patch.object(b.os, 'close') as close, patch.object(b.fcntl, 'flock', side_effect=BlockingIOError):
            with self.assertRaises(b.Failure):
                with b.Locks():
                    self.fail('lock conflict was ignored')
            close.assert_called_once_with(99)

    def test_inventory_rejects_size_limit(self):
        (self.root / 'large').write_bytes(b'12345')
        with self.assertRaises(b.Failure):
            b.inventory(self.root, 4)

    def test_retention_keeps_seven_and_preserves_unknown_partial_links(self):
        valid = []
        for i in range(9):
            folder = self.root / ('202610%02dT000000Z_1234abcd' % (i + 1))
            folder.mkdir(mode=0o700)
            archive = folder / 'snapshot.tar.gz'
            archive.write_bytes(b'test')
            (folder / 'success.json').write_text(json.dumps({'owner': b.OWNER, 'name': folder.name,
                                                          'archive_sha256': b.digest(archive), 'status': 'BACKUP_OK'}))
            valid.append(folder)
        unknown = self.root / '20260901T000000Z_1234abcd'
        unknown.mkdir()
        (unknown / 'do-not-delete').write_text('keep')
        partial = self.root / '20260902T000000Z_1234abcd.partial'
        partial.mkdir()
        link = self.root / '20260903T000000Z_1234abcd'
        linked = False
        try:
            link.symlink_to(unknown, target_is_directory=True)
            linked = True
        except OSError:
            pass
        real_lstat = Path.lstat
        def portable_lstat(path):
            actual = real_lstat(path)
            if path in valid:
                return SimpleNamespace(st_uid=0, st_mode=stat.S_IFDIR | 0o700)
            return actual
        with patch.object(b, 'ROOT', self.root), patch.object(b, 'safe_file'), patch.object(Path, 'lstat', portable_lstat):
            b.prune()
        self.assertEqual(sum(folder.exists() for folder in valid), 7)
        self.assertTrue(unknown.exists())
        self.assertTrue(partial.exists())
        if linked:
            self.assertTrue(link.is_symlink())


    def test_orphan_recovery_busy_lock_never_starts_service(self):
        with patch.object(b, 'Locks') as locks, patch.object(b, 'recover') as recover:
            locks.return_value.__enter__.side_effect = b.Failure('busy')
            with self.assertRaises(b.Failure):
                b.recover_orphan()
            locks.assert_called_once_with(paths=[b.LOCKS[0]])
            recover.assert_not_called()

    def test_orphan_recovery_holds_deployment_lock(self):
        held = []
        with patch.object(b, 'Locks') as locks, patch.object(b, 'recover') as recover:
            locks.return_value.__enter__.side_effect = lambda: held.append(True)
            locks.return_value.__exit__.side_effect = lambda *args: held.pop()
            recover.side_effect = lambda: self.assertEqual(held, [True]) or True
            self.assertTrue(b.recover_orphan())
            self.assertEqual(held, [])

    def test_child_file_limit_does_not_apply_to_recovery_commands(self):
        with patch.object(b.subprocess, 'run', return_value=SimpleNamespace(returncode=0, stdout=b'')) as command, \
             patch.object(b.resource, 'setrlimit') as limit:
            b.run(['docker'], output_limit=123)
            command.call_args.kwargs['preexec_fn']()
            limit.assert_called_once_with(b.resource.RLIMIT_FSIZE, (123, 123))
            b.run(['systemctl', 'start', b.SERVICE])
            self.assertNotIn('preexec_fn', command.call_args.kwargs)

    def test_dump_limit_failure_recovers_service(self):
        with patch.object(b, 'mark_resume'), patch.object(b, 'recover') as recovery, \
             patch.object(b, 'run', side_effect=[b'', b'inactive', b.Failure('file limit')]) as command, \
             patch.object(b.signal, 'alarm', create=True):
            with self.assertRaises(b.Failure):
                b.snapshot(self.root, {})
            self.assertEqual(command.call_args.kwargs['output_limit'], b.SQL_LIMIT)
            recovery.assert_called_once()

    def test_inventory_stops_consuming_after_file_limit(self):
        root = MagicMock()
        root.is_dir.return_value = True
        root.is_symlink.return_value = False
        root.lstat.return_value = SimpleNamespace(st_mode=stat.S_IFDIR)
        def entries():
            yield root
            raise AssertionError('eagerly consumed beyond the bound')
        root.rglob.return_value = entries()
        with patch.object(b, 'FILE_LIMIT', 1), self.assertRaises(b.Failure):
            b.inventory(root, 100)

    def complete_snapshot(self, folder, settings):
        for name in b.PAYLOADS:
            (folder / name).write_bytes(b'preserved snapshot')
        settings.update(table_rows={}, upload_hashes={}, snapshot_pause_seconds=0.1)

    def test_failed_validation_preserves_previous_backups_and_partial(self):
        old = self.root / '20261001T000000Z_1234abcd'
        old.mkdir()
        (old / 'snapshot.tar.gz').write_bytes(b'old backup')
        with patch.object(b, 'ROOT', self.root), patch.object(b, 'Locks'), \
             patch.object(b, 'preflight', return_value={'table_count': 0, 'config_paths': []}), \
             patch.object(b, 'secure_directory'), patch.object(b, 'snapshot', side_effect=self.complete_snapshot), \
             patch.object(b.signal, 'alarm', create=True), patch.object(b, 'prune') as prune, \
             patch.object(b, 'validate_archive', side_effect=b.Failure('checksum')):
            with self.assertRaises(b.Failure):
                b.backup()
            prune.assert_not_called()
        self.assertEqual((old / 'snapshot.tar.gz').read_bytes(), b'old backup')
        self.assertEqual(len(list(self.root.glob('*.partial'))), 1)

    def test_success_is_synced_before_publication_and_retention(self):
        events = []
        def synced(path):
            events.append(path.name)
            if path == self.root:
                self.assertEqual(list(self.root.glob('*.partial')), [])
                self.assertEqual(len(list(self.root.glob('*/success.json'))), 1)
            else:
                self.assertTrue(path.exists())
                self.assertTrue(path.name.endswith('.partial') or path.parent.name.endswith('.partial'))
        with patch.object(b, 'ROOT', self.root), patch.object(b, 'Locks'), \
             patch.object(b, 'preflight', return_value={'table_count': 0, 'config_paths': []}), \
             patch.object(b, 'secure_directory'), patch.object(b, 'snapshot', side_effect=self.complete_snapshot), \
             patch.object(b.signal, 'alarm', create=True), patch.object(b, 'sync_path', side_effect=synced), \
             patch.object(b, 'prune', side_effect=lambda: events.append('prune')):
            record = b.backup()
        self.assertEqual(events[:2], ['snapshot.tar.gz', 'success.json'])
        self.assertTrue(events[2].endswith('.partial'))
        self.assertEqual(events[3:], [self.root.name, 'prune'])
        self.assertEqual(record['status'], 'BACKUP_OK')
        self.assertEqual(record['snapshot_pause_seconds'], 0.1)
        self.assertGreaterEqual(record['elapsed_seconds'], 0)

if __name__ == '__main__':
    unittest.main()
