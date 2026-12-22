"""附件回归使用临时项目、假 HTTP/RPC；不读取配对或启动真实任务。"""
import base64
import gzip
import hashlib
import http.client
import importlib.util
import io
import json
import os
from pathlib import Path
import queue
import subprocess
import tempfile
import time
import unittest
from unittest.mock import Mock, patch
import urllib.error

spec = importlib.util.spec_from_file_location('attachment_bridge_test', Path(__file__).with_name('bridge.py'))
bridge = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bridge)
files = bridge.attachments
JOB = 'fixture-phone-request-0001'
THREAD = 'fixture-original-thread-0001'
FILE = 'fixture-attachment-0001'
PNG = base64.b64decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=')


def metadata(data=b'%PDF-1.7\x00\xfffixture binary', name='手机资料.pdf', identity=FILE, media='application/pdf'):
    return {'id': identity, 'name': name, 'media_type': media, 'size': len(data), 'sha256': hashlib.sha256(data).hexdigest()}


def payload_path(root, info, job=JOB):
    return Path(root, *files.PARTS, files.short_id(job), files.short_id(info['id']), 'payload', info['name'])


def prepare_inputs(root, job, entries, prompt, download, thread=THREAD):
    return files.prepare_inputs(root, job, entries, prompt, download, thread_id=thread)


class Response(io.BytesIO):
    status = 200
    def __init__(self, data, media='application/octet-stream', length=None, encoding=None):
        super().__init__(data)
        self.headers = {'Content-Type': media}
        if length is not None:
            self.headers['Content-Length'] = str(length)
        if encoding is not None:
            self.headers['Content-Encoding'] = encoding


def http_response(data, media='application/octet-stream', encoding=None, length=None, chunked=False, chunk_size=17):
    """通过内存 SocketIO 构造真实 HTTPResponse，不建立网络连接。"""
    headers = ['HTTP/1.1 200 OK', 'Content-Type: ' + media, 'Connection: close']
    for value in encoding if isinstance(encoding, (list, tuple)) else (() if encoding is None else (encoding,)):
        headers.append('Content-Encoding: ' + value)
    if chunked:
        headers.append('Transfer-Encoding: chunked')
        chunks = (data[offset:offset + chunk_size] for offset in range(0, len(data), chunk_size))
        data = b''.join(f'{len(chunk):x}\r\n'.encode() + chunk + b'\r\n' for chunk in chunks) + b'0\r\n\r\n'
    elif length is not None:
        headers.append('Content-Length: ' + str(length))
    wire = ('\r\n'.join(headers) + '\r\n\r\n').encode() + data
    class MemorySocket:
        def makefile(self, *_):
            return io.BytesIO(wire)
    response = http.client.HTTPResponse(MemorySocket())
    response.begin()
    return response


class DiskAttachmentTests(unittest.TestCase):
    def test_media_type_accepts_server_tokens_and_the_same_length_bound(self):
        for media in ('application/vnd.fixture!#$&^+json', 'application/' + 'x' * 116):
            with self.subTest(media=media):
                self.assertEqual(files.normalize([metadata(media=media)])[0]['media_type'], media)
        for media in ('application/' + 'x' * 117, 'application/pdf\n', 'application'):
            with self.subTest(media=media), self.assertRaises(files.AttachmentError):
                files.normalize([metadata(media=media)])

    def test_binary_originals_images_empty_files_and_local_input_stay_bounded(self):
        pdf = b'%PDF-1.7\x00\xfffixture binary'
        data = {FILE: pdf, 'fixture-image-0001': PNG, 'fixture-empty-0001': b''}
        entries = [metadata(pdf), metadata(PNG, '拍照.png', 'fixture-image-0001', 'image/png'), metadata(b'', 'empty.txt', 'fixture-empty-0001', 'text/plain')]
        with tempfile.TemporaryDirectory() as root:
            download = Mock(side_effect=lambda entry, deadline: data[entry['id']])
            inputs = prepare_inputs(root, JOB, entries, '请分析这几份附件', download)
            for entry in entries:
                self.assertEqual(payload_path(root, entry).read_bytes(), data[entry['id']])
            self.assertEqual(download.call_count, 3)
            self.assertEqual(inputs[0]['type'], 'text')
            self.assertIn('请分析这几份附件', inputs[0]['text'])
            self.assertIn('手机资料.pdf', inputs[0]['text'])
            self.assertIn(payload_path(root, entries[0]).as_posix(), inputs[0]['text'])
            self.assertEqual(inputs[1:], [{'type': 'localImage', 'path': str(payload_path(root, entries[1]))}])
            self.assertLess(len(json.dumps(inputs)), 4096)

    def test_retry_reuses_verified_files_and_keeps_full_identifiers_in_short_directories(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root:
            download = Mock(return_value=data)
            before = prepare_inputs(root, JOB, [info], 'first question', download)
            after = prepare_inputs(root, JOB, [info], 'first question', download)
            self.assertEqual(before, after)
            self.assertEqual(download.call_count, 1)
            folder = payload_path(root, info).parent.parent
            self.assertEqual(len(folder.name), 16)
            self.assertEqual(json.loads((folder / 'metadata.json').read_bytes())['file'], info)
            self.assertEqual(json.loads((folder.parent / 'job.json').read_bytes())['job_id'], JOB)

    def test_same_identity_cannot_change_file_hash_name_or_metadata(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root:
            prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            for change in ({'name': 'other.pdf'}, {'media_type': 'text/plain'}, {'sha256': 'a' * 64}, {'size': len(data) + 1}):
                with self.subTest(change=change), self.assertRaises(files.AttachmentError):
                    prepare_inputs(root, JOB, [{**info, **change}], 'question', lambda *_: b'replacement')
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', lambda *_: b'replacement', thread='another-original-thread-0001')
            self.assertEqual(payload_path(root, info).read_bytes(), data)

    def test_modified_payload_and_unknown_metadata_are_preserved_without_download(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root:
            prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            path = payload_path(root, info)
            path.write_bytes(b'user edited content')
            download = Mock(return_value=data)
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', download)
            self.assertEqual(path.read_bytes(), b'user edited content')
            self.assertEqual(download.call_count, 0)
            manifest = path.parent.parent / 'metadata.json'
            manifest.write_bytes(b'{"user": "owned notes"}')
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', download)
            self.assertEqual(manifest.read_bytes(), b'{"user": "owned notes"}')

    def test_digest_directory_collision_never_changes_first_owner(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root, patch.object(files, 'short_id', return_value='f' * 16):
            prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB + 'other', [info], 'question', lambda *_: b'other')
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [{**info, 'id': 'different-attachment-0001'}], 'question', lambda *_: b'other')
            self.assertEqual(payload_path(root, info).read_bytes(), data)

    def test_untrusted_paths_and_byte_declarations_fail_before_directory_creation(self):
        info = metadata()
        names = ['../outside.pdf', 'C:\\outside.pdf', 'folder/file.pdf', 'file:stream', 'CON.txt', 'lpt9', 'aux', 'trailing.', 'trailing ', 'a\n.pdf', 'a\u0085.pdf', '文' * 81, 'a' * 121]
        entries = [[{**info, 'name': name}] for name in names]
        entries.extend([[{**info, 'id': '../invalid'}], [{**info, 'size': True}], [{**info, 'size': files.MAX_FILE_BYTES + 1}], [{**info, 'sha256': 'F' * 64}], [info, info], [info] * 4])
        with tempfile.TemporaryDirectory() as root:
            download = Mock()
            for values in entries:
                with self.subTest(values=values), self.assertRaises(files.AttachmentError):
                    prepare_inputs(root, JOB, values, 'question', download)
            self.assertEqual(list(Path(root).iterdir()), [])
            download.assert_not_called()

    def test_incomplete_corrupt_or_oversized_download_never_creates_payload(self):
        data = b'original byte fixture'
        info = metadata(data)
        for returned in (data[:-1], data + b'x', b'x' * len(data), b'x' * (files.MAX_FILE_BYTES + 1)):
            with self.subTest(size=len(returned)), tempfile.TemporaryDirectory() as root:
                with self.assertRaises(files.AttachmentError):
                    prepare_inputs(root, JOB, [info], 'question', lambda *_: returned)
                self.assertFalse(payload_path(root, info).exists())

    def test_maximum_file_does_not_enter_rpc_text(self):
        data = b'x' * files.MAX_FILE_BYTES
        info = metadata(data, 'source.bin', media='application/octet-stream')
        with tempfile.TemporaryDirectory() as root:
            inputs = prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            self.assertEqual(payload_path(root, info).stat().st_size, files.MAX_FILE_BYTES)
            self.assertLess(len(json.dumps(inputs)), 2048)
            self.assertNotIn(base64.b64encode(data[:64]).decode(), json.dumps(inputs))

    def test_chinese_and_long_names_preserve_original_and_windows_path_units_are_bounded(self):
        data = b'text'
        for name in ('文' * 78 + '.txt', 'a' * 116 + '.txt'):
            with self.subTest(name=name), tempfile.TemporaryDirectory() as root:
                info = metadata(data, name, media='text/plain')
                prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
                self.assertEqual(payload_path(root, info).name, name)
                self.assertEqual(payload_path(root, info).read_bytes(), data)
        worktree = Path('C:/Users/13725/.codex/worktrees/4dc8/yia-blog')
        info = metadata(data, 'a' * 116 + '.txt', media='text/plain')
        files.check_path_length(payload_path(worktree, info), windows=True)
        with self.assertRaises(files.AttachmentError):
            files.check_path_length('D:/' + '😀' * 129, windows=True)
        with self.assertRaises(files.AttachmentError):
            files.check_path_length(payload_path(worktree / ('extra' * 12), info), windows=True)

    def make_symlink(self, path, target, directory=False):
        try:
            path.symlink_to(target, target_is_directory=directory)
        except OSError:
            self.skipTest('Creating a symlink is unavailable on this Windows test account')

    def test_symlink_directory_and_payload_cannot_escape_the_project(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as outside:
            self.make_symlink(Path(root) / '.private', Path(outside), True)
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            self.assertEqual(list(Path(outside).iterdir()), [])
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as outside:
            prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            path = payload_path(root, info)
            path.unlink()
            external = Path(outside) / 'user.pdf'
            external.write_bytes(b'user content')
            self.make_symlink(path, external)
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            self.assertEqual(external.read_bytes(), b'user content')

    @unittest.skipUnless(os.name == 'nt', 'Windows junction regression')
    def test_windows_junction_is_rejected_without_writing_target(self):
        info = metadata()
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as outside:
            link = Path(root) / '.private'
            result = subprocess.run(['cmd', '/c', 'mklink', '/J', str(link), outside], capture_output=True, creationflags=subprocess.CREATE_NO_WINDOW)
            if result.returncode:
                self.skipTest('Creating a junction is unavailable on this test account')
            try:
                with self.assertRaises(files.AttachmentError):
                    prepare_inputs(root, JOB, [info], 'question', lambda *_: b'')
                self.assertEqual(list(Path(outside).iterdir()), [])
            finally:
                link.rmdir()

    def test_directory_replaced_during_download_and_shared_deadline_stop_before_payload(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root:
            def changed(*_):
                parent = payload_path(root, info).parent
                parent.rename(parent.with_name('user-preserved-payload'))
                parent.write_bytes(b'user file at former directory path')
                return data
            with self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', changed)
            self.assertEqual(payload_path(root, info).parent.read_bytes(), b'user file at former directory path')
        with tempfile.TemporaryDirectory() as root:
            clock = [100.0]
            def late(*_):
                clock[0] += files.PREPARE_SECONDS + 1
                return data
            with patch.object(files.time, 'monotonic', side_effect=lambda: clock[0]), self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', late)
            self.assertFalse(payload_path(root, info).exists())

    def make_directory_link(self, path, target):
        if os.name != 'nt':
            self.make_symlink(path, target, True)
            return
        result = subprocess.run(['cmd', '/c', 'mklink', '/J', str(path), str(target)],
                                capture_output=True, creationflags=subprocess.CREATE_NO_WINDOW)
        if result.returncode:
            self.skipTest('Creating a junction is unavailable on this test account')

    def assert_save_window_isolated(self, boundary, target_kind):
        data = b'private original bytes at the creation window\x00\xff'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as sandbox, tempfile.TemporaryDirectory() as outside:
            root = Path(sandbox) / 'ancestor' / 'project'
            root.mkdir(parents=True)
            payload = payload_path(root, info)
            target = {'payload': payload.parent, 'private': root / '.private',
                      'project': root, 'ancestor': root.parent}[target_kind]
            preserved = target.with_name('user-preserved-' + target.name)
            external_parent = Path(outside) / payload.parent.relative_to(target)
            external_parent.mkdir(parents=True, exist_ok=True)
            external_file = external_parent / info['name']
            external_file.write_bytes(b'user owned external file')
            before = {path.relative_to(outside): path.read_bytes() for path in Path(outside).rglob('*') if path.is_file()}
            attempted, blocked, swapped, downloaded = [], [], [], []

            def replace_directory():
                attempted.append(target)
                self.assertTrue(target.resolve().is_relative_to(Path(sandbox).resolve()))
                self.assertTrue(preserved.parent.resolve().is_relative_to(Path(sandbox).resolve()))
                try:
                    target.rename(preserved)
                except OSError as error:
                    if os.name != 'nt' or error.winerror not in (5, 32, 33):
                        raise
                    blocked.append(error.winerror)
                else:
                    swapped.append(preserved)
                    self.make_directory_link(target, Path(outside))

            def download(*_):
                downloaded.append(True)
                return data

            original_create = files._create_temporary
            original_mkstemp = files.tempfile.mkstemp
            original_open = files._open_windows_directory
            original_link = files._PinnedDirectory.link
            original_cleanup = files._PinnedDirectory.remove_temporary

            def create(parent):
                if parent.path == payload.parent:
                    replace_directory()
                return original_create(parent)

            def mkstemp(*args, **kwargs):
                if Path(kwargs['dir']) == payload.parent:
                    replace_directory()
                return original_mkstemp(*args, **kwargs)

            def open_directory(path):
                if downloaded and not attempted and path == target:
                    replace_directory()
                return original_open(path)

            def link(parent, temporary, name):
                if parent.path == payload.parent:
                    replace_directory()
                return original_link(parent, temporary, name)

            def cleanup(parent, temporary, identity):
                if parent.path == payload.parent:
                    replace_directory()
                return original_cleanup(parent, temporary, identity)

            patches = {'create': (files, '_create_temporary', create),
                       'mkstemp': (files.tempfile, 'mkstemp', mkstemp),
                       'open': (files, '_open_windows_directory', open_directory),
                       'link': (files._PinnedDirectory, 'link', link),
                       'cleanup': (files._PinnedDirectory, 'remove_temporary', cleanup)}
            owner, method, replacement = patches[boundary]
            error = None
            try:
                with patch.object(owner, method, replacement):
                    try:
                        prepare_inputs(root, JOB, [info], 'question', download)
                    except files.AttachmentError as caught:
                        error = caught
                self.assertEqual(len(attempted), 1)
                if swapped:
                    self.assertIsNotNone(error)
                    saved_parent = preserved / payload.parent.relative_to(target)
                    self.assertFalse(any(files.TEMP_NAME.fullmatch(path.name) for path in saved_parent.iterdir()))
                    if boundary in ('create', 'open'):
                        self.assertFalse((saved_parent / info['name']).exists())
                else:
                    self.assertEqual(len(blocked), 1)
                    self.assertIsNone(error)
                    self.assertEqual(payload.read_bytes(), data)
                    self.assertFalse(any(files.TEMP_NAME.fullmatch(path.name) for path in payload.parent.iterdir()))
                after = {path.relative_to(outside): path.read_bytes() for path in Path(outside).rglob('*') if path.is_file()}
                self.assertEqual(before, after)
                self.assertEqual(external_file.read_bytes(), b'user owned external file')
                self.assertNotIn(data, after.values())
            finally:
                if swapped and target.exists():
                    if os.name == 'nt':
                        target.rmdir()
                    else:
                        target.unlink()

    def test_creation_window_directory_replacement_writes_no_original_bytes_outside(self):
        for target in ('payload', 'private', 'project', 'ancestor'):
            with self.subTest(target=target):
                self.assert_save_window_isolated('create', target)

    @unittest.skipUnless(os.name == 'nt', 'Windows mkstemp and junction regression')
    def test_windows_mkstemp_window_cannot_replace_payload_or_ancestors(self):
        for target in ('payload', 'private', 'project', 'ancestor'):
            with self.subTest(target=target):
                self.assert_save_window_isolated('mkstemp', target)

    @unittest.skipUnless(os.name == 'nt', 'Windows handle acquisition and junction regression')
    def test_windows_junction_inserted_before_directory_handle_is_rejected(self):
        for target in ('payload', 'private', 'project', 'ancestor'):
            with self.subTest(target=target):
                self.assert_save_window_isolated('open', target)

    def test_link_window_uses_the_pinned_directory_and_preserves_external_user_files(self):
        for target in ('payload', 'private', 'project', 'ancestor'):
            with self.subTest(target=target):
                self.assert_save_window_isolated('link', target)

    def test_cleanup_window_keeps_the_directory_pinned_and_removes_only_its_temp(self):
        for target in ('payload', 'private', 'project', 'ancestor'):
            with self.subTest(target=target):
                self.assert_save_window_isolated('cleanup', target)

    def test_user_file_created_in_the_save_window_is_never_overwritten(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root:
            original_create = files._create_temporary
            payload = payload_path(root, info)

            def create(parent):
                if parent.path == payload.parent:
                    payload.write_bytes(b'user saved this file meanwhile')
                return original_create(parent)

            with patch.object(files, '_create_temporary', create), self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            self.assertEqual(payload.read_bytes(), b'user saved this file meanwhile')
            self.assertEqual(list(payload.parent.iterdir()), [payload])

    def test_temporary_descriptor_must_belong_to_the_checked_directory_before_writing(self):
        data = b'original byte fixture'
        info = metadata(data)
        with tempfile.TemporaryDirectory() as root, tempfile.TemporaryDirectory() as outside:
            external = Path(outside) / 'user.bin'
            external.write_bytes(b'user owned external file')
            payload = payload_path(root, info)
            original_create = files._create_temporary

            def create(parent):
                descriptor, name = original_create(parent)
                if parent.path == payload.parent:
                    os.close(descriptor)
                    descriptor = os.open(external, os.O_RDWR)
                return descriptor, name

            with patch.object(files, '_create_temporary', create), self.assertRaises(files.AttachmentError):
                prepare_inputs(root, JOB, [info], 'question', lambda *_: data)
            self.assertEqual(external.read_bytes(), b'user owned external file')
            self.assertFalse(payload.exists())
            self.assertTrue(all(path.stat().st_size == 0 for path in payload.parent.iterdir()))


class HTTPAttachmentTests(unittest.TestCase):
    def client(self, response):
        client = bridge.HTTP('https://fixture.invalid', 'fixture-device-token')
        client.opener = Mock()
        client.opener.open.return_value = response
        return client

    def test_success_uses_only_the_authenticated_fixed_device_endpoint_and_raw_bytes(self):
        data = b'\x00\xff\x01raw binary'
        info = metadata(data)
        client = self.client(Response(data, length=len(data)))
        actual = client.download_attachment(JOB, info, 'fixture-lease', time.monotonic() + 60)
        self.assertEqual(actual, data)
        request = client.opener.open.call_args.args[0]
        self.assertEqual(request.full_url, 'https://fixture.invalid/api/blog/v1/device/ai/attachment')
        self.assertEqual(request.method, 'POST')
        self.assertEqual(request.get_header('Authorization'), 'Bearer fixture-device-token')
        self.assertEqual(request.get_header('Accept-encoding'), 'identity')
        self.assertEqual(json.loads(request.data), {'job_id': JOB, 'attachment_id': FILE, 'lease': 'fixture-lease'})

    def test_gzip_image_is_saved_with_original_size_hash_and_local_image_input(self):
        info = metadata(PNG, '手机原图.png', media='image/png')
        encoded = gzip.compress(PNG, mtime=0)
        self.assertNotEqual(len(encoded), info['size'])
        for chunked in (True, False):
            response = http_response(encoded, encoding='gzip', length=None if chunked else len(encoded), chunked=chunked)
            with self.subTest(chunked=chunked), tempfile.TemporaryDirectory() as root:
                client = self.client(response)
                inputs = prepare_inputs(root, JOB, [info], '查看原图',
                                        lambda entry, deadline: client.download_attachment(JOB, entry, 'fixture-lease', deadline))
                path = payload_path(root, info)
                actual = path.read_bytes()
                self.assertEqual(actual, PNG)
                self.assertEqual(len(actual), info['size'])
                self.assertEqual(hashlib.sha256(actual).hexdigest(), info['sha256'])
                self.assertEqual(inputs[1:], [{'type': 'localImage', 'path': str(path)}])
                self.assertEqual(client.opener.open.call_args.args[0].get_header('Accept-encoding'), 'identity')

    def test_gzip_empty_file_and_identity_responses_keep_original_bytes(self):
        for data, encoding in ((b'', 'gzip'), (PNG, 'identity'), (PNG, ''), (PNG, None), (PNG, ' GZIP ')):
            encoded = gzip.compress(data, mtime=0) if encoding and encoding.strip().lower() == 'gzip' else data
            with self.subTest(encoding=encoding, size=len(data)):
                response = Response(encoded, length=len(encoded), encoding=encoding)
                self.assertEqual(self.client(response).download_attachment(JOB, metadata(data), 'lease', time.monotonic() + 60), data)

    def test_gzip_json_post_preserves_long_claim_and_three_attachment_metadata(self):
        value = {'job': {'id': JOB, 'content': '较长的手机问题' * 2000,
                         'attachments': [metadata(PNG, identity=FILE + str(index)) for index in range(3)]}}
        raw = json.dumps({'code': 200, 'data': value}, ensure_ascii=False).encode()
        encoded = gzip.compress(raw, mtime=0)
        for deadline in (None, time.monotonic() + 60):
            with self.subTest(deadline=deadline):
                client = self.client(http_response(encoded, 'application/json', 'gzip', length=len(encoded)))
                self.assertEqual(client.post('claim', {'supports_attachments': True}, deadline), value)
                self.assertEqual(client.opener.open.call_args.args[0].get_header('Accept-encoding'), 'identity')

    def test_gzip_permission_envelopes_remain_auth_errors_for_post_and_attachment(self):
        for method in ('post', 'attachment'):
            for code in (401, 403, 11009, 15001):
                raw = json.dumps({'code': code, 'err_msg': 'private fixture diagnostic'}).encode()
                encoded = gzip.compress(raw, mtime=0)
                client = self.client(http_response(encoded, 'application/json', 'gzip', chunked=True))
                with self.subTest(method=method, code=code), self.assertRaises(bridge.DeviceAuthError) as error:
                    if method == 'post':
                        client.post('heartbeat', deadline=time.monotonic() + 60)
                    else:
                        client.download_attachment(JOB, metadata(), 'lease', time.monotonic() + 60)
                self.assertNotIn('private fixture diagnostic', str(error.exception))

    def test_unknown_combined_and_duplicate_encodings_are_rejected(self):
        for encoding in ('br', 'deflate', 'gzip, gzip', 'identity, gzip', ['gzip', 'gzip']):
            for method in ('post', 'attachment'):
                response = http_response(gzip.compress(PNG, mtime=0), encoding=encoding)
                client = self.client(response)
                with self.subTest(method=method, encoding=encoding), self.assertRaises(bridge.BridgeError):
                    if method == 'post':
                        client.post('claim')
                    else:
                        client.download_attachment(JOB, metadata(PNG), 'lease', time.monotonic() + 60)

    def test_gzip_truncation_crc_size_and_trailing_members_are_rejected(self):
        encoded = gzip.compress(PNG, mtime=0)
        bad_crc, bad_size = bytearray(encoded), bytearray(encoded)
        bad_crc[-8] ^= 1
        bad_size[-4] ^= 1
        invalid = (encoded[:-1], encoded[:len(encoded) // 2], bytes(bad_crc), bytes(bad_size),
                   encoded + b'\x00', encoded + gzip.compress(b'', mtime=0))
        for data in invalid:
            response = http_response(data, encoding='gzip', chunked=True, chunk_size=len(encoded))
            with self.subTest(length=len(data)), self.assertRaises(bridge.BridgeError):
                self.client(response).download_attachment(JOB, metadata(PNG), 'lease', time.monotonic() + 60)
        with self.assertRaises(bridge.BridgeError):
            self.client(Response(encoded, length=len(encoded) + 1, encoding='gzip')).download_attachment(JOB, metadata(PNG), 'lease', time.monotonic() + 60)
        response = http_response(encoded, encoding='gzip', chunked=True)
        response.fp = io.BytesIO(f'{len(encoded) + 3:x}\r\n'.encode() + encoded)
        with self.assertRaises(bridge.BridgeError):
            self.client(response).download_attachment(JOB, metadata(PNG), 'lease', time.monotonic() + 60)

    def test_gzip_file_json_and_error_decoded_budgets_are_enforced(self):
        for limit in (len(PNG), 64 << 10, 9 << 20):
            encoded = gzip.compress(b'x' * (limit + 1), mtime=0)
            response = Response(encoded, encoding='gzip')
            with self.subTest(limit=limit), self.assertRaises(bridge.BridgeError):
                bridge.response_bytes(response, time.monotonic() + 60, limit)
        with self.assertRaises(bridge.BridgeError):
            bridge.HTTP.read_attachment_body(Response(b''), files.MAX_FILE_BYTES + 1, time.monotonic() + 60)

    def test_gzip_encoded_budget_bounds_long_headers_with_and_without_content_length(self):
        data, limit = b'ab', 2
        encoded = gzip.compress(data, mtime=0)
        budget = limit + (64 << 10)
        comment_size = budget - len(encoded) - 1
        at_budget = encoded[:3] + b'\x10' + encoded[4:10] + b'x' * comment_size + b'\x00' + encoded[10:]
        self.assertEqual(len(at_budget), budget)
        self.assertEqual(bridge.response_bytes(Response(at_budget, encoding='gzip'), time.monotonic() + 60, limit), data)
        over_budget = at_budget[:10] + b'x' + at_budget[10:]
        for length in (None, len(over_budget)):
            response = Response(over_budget, length=length, encoding='gzip')
            with self.subTest(length=length), self.assertRaisesRegex(bridge.BridgeError, 'byte budget'):
                bridge.response_bytes(response, time.monotonic() + 60, limit)
            self.assertLessEqual(response.tell(), budget + 1)

    def test_plain_response_without_headers_and_deadline_uses_one_bounded_read(self):
        response = Mock(spec=['read'])
        response.read.return_value = b'{"code":200,"data":{}}'
        self.assertEqual(bridge.response_bytes(response), response.read.return_value)
        response.read.assert_called_once_with((9 << 20) + 1)

    def test_gzip_reads_and_decoding_keep_deadline_priority_over_revocation(self):
        raw = b'{"code":403,"data":null}'
        encoded = gzip.compress(raw, mtime=0)
        for stage in ('read', 'decode', 'json'):
            response = Response(encoded, 'application/json', encoding='gzip')
            clock = [100.0]
            client = self.client(response)
            if stage == 'read':
                old_read = response.read1
                def late_read(amount):
                    clock[0] += 3
                    return old_read(amount)
                response.read1 = late_read
                delay = patch.object(bridge.zlib, 'decompressobj', wraps=bridge.zlib.decompressobj)
            elif stage == 'decode':
                original = bridge.zlib.decompressobj
                class SlowDecoder:
                    def __init__(self, *args):
                        self.decoder = original(*args)
                    def __getattr__(self, name):
                        return getattr(self.decoder, name)
                    def decompress(self, *args):
                        result = self.decoder.decompress(*args)
                        clock[0] += 3
                        return result
                delay = patch.object(bridge.zlib, 'decompressobj', SlowDecoder)
            else:
                original_loads = bridge.json.loads
                def late_loads(value):
                    result = original_loads(value)
                    clock[0] += 3
                    return result
                delay = patch.object(bridge.json, 'loads', late_loads)
            with self.subTest(stage=stage), delay, patch.object(bridge.time, 'monotonic', side_effect=lambda: clock[0]), self.assertRaises(bridge.DeadlineExpired):
                client.download_attachment(JOB, metadata(), 'lease', 102)
        for code in (401, 403):
            clock = [100.0]
            error = urllib.error.HTTPError('https://fixture.invalid', code, 'fixture denial', {}, None)
            self.addCleanup(error.close)
            client = self.client(Response(b''))
            def late_open(*args, **kwargs):
                clock[0] += 3
                raise error
            client.opener.open.side_effect = late_open
            with self.subTest(http=code), patch.object(bridge.time, 'monotonic', side_effect=lambda: clock[0]), self.assertRaises(bridge.DeadlineExpired):
                client.download_attachment(JOB, metadata(), 'lease', 102)

    def test_json_diagnostics_and_unexpected_types_are_never_returned_as_file(self):
        info = metadata(b'ab')
        for response in (Response(b'{"code":400,"err_msg":"private fixture diagnostic"}', 'application/json'), Response(b'not JSON', 'application/json'), Response(b'ab', 'text/html')):
            with self.subTest(media=response.headers['Content-Type']), self.assertRaises(bridge.BridgeError) as error:
                self.client(response).download_attachment(JOB, info, 'lease', time.monotonic() + 60)
            self.assertNotIn('private fixture diagnostic', str(error.exception))
        with self.assertRaises(bridge.BridgeError):
            self.client(Response(b'x' * ((64 << 10) + 1), 'application/json')).download_attachment(JOB, info, 'lease', time.monotonic() + 60)

    def test_device_revocation_both_envelope_and_http_escapes_as_auth_error(self):
        for code in (401, 403, 11009, 15001):
            with self.subTest(code=code), self.assertRaises(bridge.DeviceAuthError):
                self.client(Response(json.dumps({'code': code}).encode(), 'application/json')).download_attachment(JOB, metadata(), 'lease', time.monotonic() + 60)
        for code in (401, 403):
            client = self.client(Response(b''))
            error = urllib.error.HTTPError('https://fixture.invalid', code, 'fixture denial', {}, None)
            self.addCleanup(error.close)
            client.opener.open.side_effect = error
            with self.subTest(http=code), self.assertRaises(bridge.DeviceAuthError):
                client.download_attachment(JOB, metadata(), 'lease', time.monotonic() + 60)

    def test_truncated_excess_and_false_length_fail_in_the_binary_reader(self):
        info = metadata(b'ab')
        for response in (Response(b'a'), Response(b'abc'), Response(b'ab', length=3), Response(b'ab', length='invalid')):
            with self.subTest(length=response.headers.get('Content-Length')), self.assertRaises(bridge.BridgeError):
                self.client(response).download_attachment(JOB, info, 'lease', time.monotonic() + 60)

    def test_socket_reads_share_the_remaining_deadline(self):
        info = metadata(b'ab')
        response = Response(b'ab')
        clock = [100.0]
        old_read = response.read1
        def late(amount):
            clock[0] += 3
            return old_read(amount)
        response.read1 = late
        with patch.object(bridge.time, 'monotonic', side_effect=lambda: clock[0]), self.assertRaises(bridge.DeadlineExpired):
            self.client(response).download_attachment(JOB, info, 'lease', 102)


class FakeHTTP:
    def __init__(self, data=None, error=None):
        self.data, self.error, self.calls, self.downloads = data, error, [], []
    def post(self, method, data=None, deadline=None):
        self.calls.append((method, data))
        return {'offline_history': False} if method == 'heartbeat' else None
    def download_attachment(self, job, entry, lease, deadline):
        self.downloads.append((job, entry, lease, deadline))
        if self.error:
            raise self.error
        return self.data


class FakeRPC:
    approval_blocked = False
    def __init__(self, thread, obj):
        self.thread, self.obj, self.calls, self.events = thread, obj, [], queue.Queue()
    def call(self, method, params, timeout=45, deadline=None):
        self.calls.append((method, params))
        if method == 'thread/resume':
            return {'thread': self.thread}
        if method == 'turn/start':
            if self.obj.state['jobs'][JOB]['phase'] != 'intent':
                raise AssertionError('Execution intent was not saved before starting')
            raise bridge.RPCDisconnected('turn/start')
        return {}


class BridgeAttachmentIntegrationTests(unittest.TestCase):
    def fixture(self, root, error=None):
        data = b'%PDF-1.7\x00\xfffixture binary'
        info = metadata(data)
        obj = object.__new__(bridge.Bridge)
        obj.state = {'sync': {}, 'jobs': {}}
        obj.state_path = Path(root) / 'progress.json'
        obj.roots = {os.path.normcase(str(Path(root).resolve())): 'yia-blog'}
        obj.http = FakeHTTP(data, error)
        obj.settings = {'projects': [root]}
        thread = {'id': THREAD, 'cwd': root, 'turns': [], 'status': {'type': 'idle'}}
        obj.rpc = FakeRPC(thread, obj)
        obj.offline_context = Mock(return_value=('请查看附件', []))
        claim = {'lease': 'fixture-lease', 'job': {'id': JOB, 'thread_id': THREAD, 'status': 'claimed', 'content': '请查看附件', 'attachments': [info]}}
        return obj, thread, claim, info, data

    def test_download_and_verified_file_precede_intent_and_ambiguous_start_is_not_repeated(self):
        with tempfile.TemporaryDirectory() as root:
            obj, thread, claim, info, data = self.fixture(root)
            download = obj.http.download_attachment
            def before_start(*args):
                self.assertNotIn(JOB, obj.state['jobs'])
                return download(*args)
            obj.http.download_attachment = before_start
            with patch.object(bridge, 'hydrate', return_value=thread), self.assertRaises(bridge.RPCDisconnected):
                obj.execute(claim)
            self.assertEqual(payload_path(root, info).read_bytes(), data)
            self.assertEqual(obj.state['jobs'][JOB]['phase'], 'intent')
            self.assertEqual(obj.rpc.calls[-1][0], 'turn/start')
            self.assertEqual(obj.rpc.calls[-1][1]['clientUserMessageId'], JOB)
            self.assertLess(len(json.dumps(obj.rpc.calls[-1][1])), 4096)
            self.assertIn(info['name'], obj.rpc.calls[-1][1]['input'][0]['text'])
            turn = {'id': 'fixture-accepted-turn', 'status': 'completed', 'items': [{'type': 'userMessage', 'clientId': JOB}]}
            thread['turns'] = [turn]
            obj.finish_turn = Mock()
            claim['job']['status'] = 'running'
            claim['job']['attachments'] = [{'invalid': 'recovery must not read new files'}]
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(claim)
            self.assertEqual(len(obj.http.downloads), 1)
            self.assertEqual([method for method, _ in obj.rpc.calls].count('turn/start'), 1)
            obj.finish_turn.assert_called_once()

    def test_failed_download_returns_to_queue_without_execution_intent(self):
        with tempfile.TemporaryDirectory() as root:
            obj, thread, claim, info, data = self.fixture(root, bridge.BridgeError('fixture connection failed'))
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertNotIn(JOB, obj.state['jobs'])
            self.assertFalse(payload_path(root, info).exists())
            self.assertFalse(any(method == 'turn/start' for method, _ in obj.rpc.calls))

    def test_decoded_gzip_with_wrong_hash_never_writes_or_starts(self):
        with tempfile.TemporaryDirectory() as root:
            obj, thread, claim, info, data = self.fixture(root)
            info['sha256'] = 'a' * 64
            client = bridge.HTTP('https://fixture.invalid', 'fixture-device-token')
            client.opener = Mock()
            client.opener.open.return_value = http_response(gzip.compress(data, mtime=0), encoding='gzip', chunked=True)
            obj.http.download_attachment = client.download_attachment
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertNotIn(JOB, obj.state['jobs'])
            self.assertFalse(payload_path(root, info).exists())
            self.assertFalse(any(method == 'turn/start' for method, _ in obj.rpc.calls))

    def test_revoked_download_propagates_without_queue_report_or_start(self):
        with tempfile.TemporaryDirectory() as root:
            obj, thread, claim, info, data = self.fixture(root, bridge.DeviceAuthError('fixture revoked'))
            with patch.object(bridge, 'hydrate', return_value=thread), self.assertRaises(bridge.DeviceAuthError):
                obj.execute(claim)
            self.assertEqual(obj.http.calls, [])
            self.assertNotIn(JOB, obj.state['jobs'])
            self.assertFalse(any(method == 'turn/start' for method, _ in obj.rpc.calls))

    def test_busy_original_and_disallowed_project_do_not_download(self):
        with tempfile.TemporaryDirectory() as root:
            obj, thread, claim, info, data = self.fixture(root)
            thread['status'] = {'type': 'active'}
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'queued')
            self.assertEqual(obj.http.downloads, [])
            thread['status'] = {'type': 'idle'}
            obj.roots = {}
            with patch.object(bridge, 'hydrate', return_value=thread), self.assertRaises(bridge.BridgeError):
                obj.execute(claim)
            self.assertEqual(obj.http.downloads, [])
            obj.roots = {os.path.normcase(str(Path(root).resolve())): 'yia-blog'}
            thread['id'] = 'unexpected-original-thread-0001'
            with patch.object(bridge, 'hydrate', return_value=thread):
                obj.execute(claim)
            self.assertEqual(obj.http.calls[-1][1]['phase'], 'failed')
            self.assertEqual(obj.http.downloads, [])

    def test_heartbeat_and_claim_advertise_capability_without_changing_old_offline_response(self):
        with tempfile.TemporaryDirectory() as root:
            obj, _, _, _, _ = self.fixture(root)
            obj.last_sync = time.monotonic()
            obj.once()
            self.assertEqual(obj.http.calls, [('heartbeat', {'supports_attachments': True}), ('claim', {'supports_attachments': True})])
            self.assertFalse(obj.offline_history_supported)

    def test_long_sync_pages_keep_attachment_support_in_every_heartbeat(self):
        with tempfile.TemporaryDirectory() as root:
            obj, _, _, _, _ = self.fixture(root)
            obj.secrets = set()
            obj.state['jobs'][JOB] = {'phase': 'started', 'thread': THREAD, 'turn': 'fixture-prior-turn', 'deadline': 1234567890}
            original_jobs = json.loads(json.dumps(obj.state['jobs']))
            threads = []
            for index in range(51):
                identity = 'fixture-sync-thread-' + str(index)
                turns = [{'id': identity + '-turn-' + str(turn), 'status': 'completed', 'error': None,
                          'startedAt': 10 + turn, 'completedAt': 20 + turn,
                          'items': [{'id': identity + '-user-' + str(turn), 'type': 'userMessage',
                                     'content': [{'type': 'text', 'text': 'fixture question ' + str(turn)}]},
                                    {'id': identity + '-answer-' + str(turn), 'type': 'agentMessage',
                                     'phase': 'final_answer', 'text': 'fixture answer ' + str(turn)}]}
                         for turn in range(23 if index == 0 else 1)]
                threads.append({'id': identity, 'cwd': root, 'updatedAt': 200 + index,
                                'status': {'type': 'idle'}, 'turns': turns})
            by_id = {thread['id']: thread for thread in threads}
            def reply(method, params, timeout=45, deadline=None):
                if method == 'thread/list':
                    self.assertEqual(params['limit'], 50)
                    offset = int(params.get('cursor') or 0)
                    available = [] if params['archived'] else threads
                    end = offset + params['limit']
                    return {'data': available[offset:end], 'nextCursor': str(end) if end < len(available) else None}
                if method == 'thread/read':
                    self.assertFalse(params['includeTurns'])
                    return {'thread': {key: value for key, value in by_id[params['threadId']].items() if key != 'turns'}}
                if method == 'thread/turns/list':
                    self.assertEqual((params['limit'], params['sortDirection'], params['itemsView']), (10, 'asc', 'full'))
                    offset = int(params.get('cursor') or 0)
                    turns = by_id[params['threadId']]['turns']
                    end = offset + params['limit']
                    return {'data': turns[offset:end], 'nextCursor': str(end) if end < len(turns) else None}
                raise AssertionError('Unexpected synchronization fixture method: ' + method)
            obj.rpc.call = Mock(side_effect=reply)
            deadline = time.monotonic() + 60
            obj.sync(deadline=deadline)
            heartbeats = [data for method, data in obj.http.calls if method == 'heartbeat']
            self.assertEqual(heartbeats, [{'supports_attachments': True}] * len(threads))
            synced = [data for method, data in obj.http.calls if method == 'sync']
            self.assertEqual([value['id'] for value in synced], list(by_id))
            self.assertEqual(len(synced[0]['messages']), 46)
            first_pages = [call.args[1]['cursor'] for call in obj.rpc.call.call_args_list
                           if call.args[0] == 'thread/turns/list' and call.args[1]['threadId'] == threads[0]['id']]
            self.assertEqual(first_pages, [None, '10', '20'])
            self.assertEqual(obj.state['jobs'], original_jobs)
            self.assertEqual(json.loads(obj.state_path.read_bytes())['jobs'], original_jobs)
            self.assertEqual(obj.state['sync'], {thread['id']: thread['updatedAt'] for thread in threads})

    def test_observing_an_accepted_turn_keeps_attachment_support_and_original_deadline(self):
        with tempfile.TemporaryDirectory() as root:
            obj, thread, claim, _, _ = self.fixture(root)
            turn_id = 'fixture-accepted-turn'
            running = {'id': turn_id, 'status': 'inProgress', 'items': []}
            completed = {'id': turn_id, 'status': 'completed', 'items': []}
            thread['turns'] = [running]
            original_deadline = 1234567890
            obj.state['jobs'][JOB] = {'phase': 'started', 'thread': THREAD, 'turn': turn_id, 'deadline': original_deadline}
            claim['job']['status'] = 'running'
            def reply(method, params, timeout=45, deadline=None):
                if method == 'thread/read':
                    return {'thread': {key: value for key, value in thread.items() if key != 'turns'}}
                if method == 'thread/turns/list':
                    return {'data': [running], 'nextCursor': None}
                if method == 'thread/list':
                    return {'data': [], 'nextCursor': None}
                raise AssertionError('Unexpected observation fixture method: ' + method)
            obj.rpc.call = Mock(side_effect=reply)
            obj.http.post = Mock(wraps=obj.http.post)
            clock, events = [100.0], [
                {'method': 'fixture/notification', 'params': {'threadId': THREAD}},
                {'method': 'turn/completed', 'params': {'threadId': THREAD, 'turn': completed}},
            ]
            def next_event(timeout):
                self.assertLessEqual(timeout, 1)
                clock[0] += 11
                return events.pop(0)
            obj.rpc.events.get = Mock(side_effect=next_event)
            with patch.object(bridge.time, 'monotonic', side_effect=lambda: clock[0]):
                obj.observe_turn(claim, turn_id, 160)
            heartbeats = [call for call in obj.http.post.call_args_list if call.args[0] == 'heartbeat']
            self.assertEqual(len(heartbeats), 2)
            for call in heartbeats:
                self.assertEqual(call.args, ('heartbeat', {'supports_attachments': True}))
                self.assertEqual(call.kwargs['deadline'], 160)
            self.assertEqual(obj.state['jobs'][JOB]['deadline'], original_deadline)
            self.assertEqual(obj.state['jobs'][JOB]['phase'], 'completed')
            self.assertEqual(obj.state['jobs'][JOB]['turn'], turn_id)
            self.assertEqual(obj.http.downloads, [])
            self.assertFalse(any(call.args[0] in ('turn/start', 'turn/interrupt', 'thread/resume')
                                 for call in obj.rpc.call.call_args_list))

    def test_resumable_chunked_download_persists_progress_and_recovers_after_interruption(self):
        data = os.urandom((files.CHUNK_BYTES * 2) + 1234)
        info = metadata(data, 'recording.mp4', media='video/mp4')
        calls = []
        fail_once = [True]

        def flaky_chunk(entry, offset, limit, deadline):
            calls.append((offset, limit))
            if offset == files.CHUNK_BYTES and fail_once[0]:
                fail_once[0] = False
                raise bridge.BridgeError('transient chunk stall')
            return data[offset:offset + limit]

        with tempfile.TemporaryDirectory() as root:
            # 模拟第一轮在第二个分片连续失败后中断，已下载的第一分片保留在 .partial.bin 中。
            def abort_second(entry, offset, limit, deadline):
                calls.append((offset, limit))
                if offset >= files.CHUNK_BYTES:
                    raise bridge.BridgeError('connection dropped mid-file')
                return data[offset:offset + limit]

            with self.assertRaises(bridge.BridgeError):
                files.prepare_inputs(root, JOB, [info], '请查收录屏', lambda *_: b'', thread_id=THREAD, download_chunk=abort_second)
            partial = payload_path(root, info).parent.parent / files.PARTIAL_NAME
            self.assertEqual(partial.read_bytes(), data[:files.CHUNK_BYTES])
            self.assertFalse(payload_path(root, info).exists())
            calls.clear()
            inputs = files.prepare_inputs(root, JOB, [info], '请查收录屏', lambda *_: b'', thread_id=THREAD, download_chunk=flaky_chunk)
            # 第二轮直接从第一个分片之后续传，不重下已落盘字节；完成后清理 .partial.bin。
            self.assertEqual(calls[0][0], files.CHUNK_BYTES)
            self.assertEqual(payload_path(root, info).read_bytes(), data)
            self.assertFalse(partial.exists())
            self.assertIn('recording.mp4', inputs[0]['text'])

    def test_http_chunked_download_sends_offset_limit_and_verifies_headers(self):
        data = b'0123456789abcdef'
        info = metadata(data)
        response = Response(data[4:10], length=6)
        response.headers['X-Attachment-Offset'] = '4'
        response.headers['X-Attachment-Size'] = str(len(data))
        client = bridge.HTTP('https://fixture.invalid', 'fixture-device-token')
        client.opener = Mock()
        client.opener.open.return_value = response
        chunk = client.download_attachment(JOB, info, 'fixture-lease', time.monotonic() + 60, offset=4, limit=6)
        self.assertEqual(chunk, data[4:10])
        req = client.opener.open.call_args.args[0]
        self.assertEqual(json.loads(req.data), {'job_id': JOB, 'attachment_id': FILE, 'lease': 'fixture-lease', 'offset': 4, 'limit': 6})


if __name__ == '__main__':
    unittest.main()
