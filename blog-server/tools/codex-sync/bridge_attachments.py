"""手机附件仅落在登记项目的私有目录；摘要验证后才提供给原聊天。"""
import hashlib
import errno
import json
import os
from pathlib import Path
import re
import secrets
import stat
import tempfile
import time
import unicodedata
import zlib

MAX_FILES = 3
MAX_FILE_BYTES = 5 << 20
PREPARE_SECONDS = 300
CHUNK_BYTES = 256 << 10
CHUNK_RETRIES = 3
PARTIAL_NAME = '.partial.bin'
MAX_PATH_UNITS = 259
PARTS = ('.private', 'bridge-attachments')
IDENTITY = re.compile(r'[a-zA-Z0-9_-]{16,64}\Z')
SHA256 = re.compile(r'[a-f0-9]{64}\Z')
MEDIA_TYPE = re.compile(r'[a-zA-Z0-9!#$&^_.+-]+/[a-zA-Z0-9!#$&^_.+-]+\Z')
DEVICE_NAME = re.compile(r'(CON|PRN|AUX|NUL|COM[1-9¹²³]|LPT[1-9¹²³])\Z', re.I)
TEMP_NAME = re.compile(r'\.attachment-[a-zA-Z0-9_-]{8,32}\.tmp\Z')

if os.name == 'nt':
    import ctypes
    from ctypes import wintypes

    class _WindowsFileInfo(ctypes.Structure):
        _fields_ = [('attributes', wintypes.DWORD), ('created', wintypes.FILETIME),
                    ('accessed', wintypes.FILETIME), ('written', wintypes.FILETIME),
                    ('volume', wintypes.DWORD), ('size_high', wintypes.DWORD),
                    ('size_low', wintypes.DWORD), ('links', wintypes.DWORD),
                    ('index_high', wintypes.DWORD), ('index_low', wintypes.DWORD)]

    _kernel32 = ctypes.WinDLL('kernel32', use_last_error=True)
    _kernel32.CreateFileW.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD,
                                    wintypes.LPVOID, wintypes.DWORD, wintypes.DWORD, wintypes.HANDLE]
    _kernel32.CreateFileW.restype = wintypes.HANDLE
    _kernel32.GetFileInformationByHandle.argtypes = [wintypes.HANDLE, ctypes.POINTER(_WindowsFileInfo)]
    _kernel32.GetFileInformationByHandle.restype = wintypes.BOOL
    _kernel32.CloseHandle.argtypes = [wintypes.HANDLE]
    _kernel32.CloseHandle.restype = wintypes.BOOL


class AttachmentError(Exception):
    pass


def normalize(values):
    if values is None:
        return []
    if not isinstance(values, list) or len(values) > MAX_FILES:
        raise AttachmentError('Invalid attachment count')
    result, seen = [], set()
    for value in values:
        if not isinstance(value, dict):
            raise AttachmentError('Invalid attachment metadata')
        identity, name = value.get('id'), value.get('name')
        media, size, sha = value.get('media_type'), value.get('size'), value.get('sha256')
        if not isinstance(identity, str) or not IDENTITY.fullmatch(identity) or identity in seen:
            raise AttachmentError('Invalid attachment identity')
        if not isinstance(name, str) or not 0 < len(name) <= 120:
            raise AttachmentError('Invalid attachment name')
        try:
            encoded_name = name.encode('utf-8')
        except UnicodeError:
            raise AttachmentError('Invalid attachment name') from None
        if len(encoded_name) > 240 or name in ('.', '..') or name[-1] in (' ', '.') or any(
                unicodedata.category(char) == 'Cc' or char in '/\\<>:"|?*' for char in name
        ) or DEVICE_NAME.fullmatch(name.split('.', 1)[0]):
            raise AttachmentError('Invalid attachment name')
        if not isinstance(media, str) or len(media) > 128 or not MEDIA_TYPE.fullmatch(media):
            raise AttachmentError('Invalid attachment media type')
        if type(size) is not int or not 0 <= size <= MAX_FILE_BYTES or not isinstance(sha, str) or not SHA256.fullmatch(sha):
            raise AttachmentError('Invalid attachment byte identity')
        result.append({'id': identity, 'name': name, 'media_type': media, 'size': size, 'sha256': sha})
        seen.add(identity)
    return result


def short_id(value):
    return hashlib.sha256(value.encode('ascii')).hexdigest()[:16]


def check_path_length(path, windows=None):
    if windows is None:
        windows = os.name == 'nt'
    if windows and len(str(path).encode('utf-16-le')) // 2 > MAX_PATH_UNITS:
        raise AttachmentError('Attachment path exceeds the supported Windows bound')


def linked(info):
    return stat.S_ISLNK(info.st_mode) or bool(getattr(info, 'st_file_attributes', 0) & getattr(stat, 'FILE_ATTRIBUTE_REPARSE_POINT', 0x400))


def _entry_name(name):
    if not isinstance(name, str) or name in ('', '.', '..') or any(char in name for char in '/\\'):
        raise AttachmentError('Invalid attachment directory entry')
    return name


def _windows_directory_info(handle):
    info = _WindowsFileInfo()
    if not _kernel32.GetFileInformationByHandle(handle, ctypes.byref(info)):
        raise ctypes.WinError(ctypes.get_last_error())
    if not info.attributes & 0x10 or info.attributes & 0x400:
        raise AttachmentError('Invalid attachment directory')
    return info.volume, info.index_high, info.index_low


def _open_windows_directory(path):
    # 禁止共享 DELETE，固定整条祖先链；OPEN_REPARSE_POINT 避免跟随 junction。
    # FILE_LIST_DIRECTORY 使共享删除约束生效；仅 READ_ATTRIBUTES 不足以固定目录。
    handle = _kernel32.CreateFileW(str(path), 0x81, 0x3, None, 3, 0x02200000, None)
    if handle == ctypes.c_void_p(-1).value:
        raise ctypes.WinError(ctypes.get_last_error())
    return handle


class _PinnedDirectory:
    """保存期间持有祖先目录，POSIX 文件操作只相对已打开的目录执行。"""
    def __init__(self, root, parts, create=False):
        root = Path(root)
        if not root.is_absolute():
            raise AttachmentError('Attachment root must be absolute')
        self.root = Path(os.path.abspath(root))
        self.parts = tuple(_entry_name(part) for part in parts)
        self.create, self.path, self.entries = create, None, []

    def __enter__(self):
        try:
            current = Path(self.root.anchor)
            self._open(current, None)
            for index, part in enumerate((*self.root.parts[1:], *self.parts)):
                current = current / part
                check_path_length(current)
                try:
                    self._open(current, part)
                except FileNotFoundError:
                    if index < len(self.root.parts) - 1:
                        raise
                    if not self.create:
                        return self
                    try:
                        if os.name == 'nt':
                            current.mkdir(mode=0o700)
                        else:
                            os.mkdir(part, mode=0o700, dir_fd=self.entries[-1][1])
                    except FileExistsError:
                        pass
                    self._open(current, part)
            self.path = current
            self.verify()
            return self
        except BaseException:
            self._close()
            raise

    def _open(self, path, part):
        if os.name == 'nt':
            handle = _open_windows_directory(path)
            self.entries.append((path, handle, None))
            identity = _windows_directory_info(handle)
        else:
            flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
            try:
                handle = os.open(path if part is None else part, flags,
                                 dir_fd=None if part is None else self.entries[-1][1])
            except OSError as error:
                if error.errno in (errno.ENOTDIR, errno.ELOOP):
                    raise AttachmentError('Invalid attachment directory') from None
                raise
            self.entries.append((path, handle, None))
            info = os.fstat(handle)
            if not stat.S_ISDIR(info.st_mode):
                raise AttachmentError('Invalid attachment directory')
            identity = (info.st_dev, info.st_ino)
        self.entries[-1] = (path, handle, identity)

    @property
    def fd(self):
        return None if os.name == 'nt' else self.entries[-1][1]

    def verify(self):
        for index, (path, handle, identity) in enumerate(self.entries):
            if os.name == 'nt':
                if _windows_directory_info(handle) != identity or linked(path.lstat()):
                    raise AttachmentError('Attachment directory changed during saving')
            else:
                info = path.lstat() if index == 0 else os.stat(
                    path.name, dir_fd=self.entries[index - 1][1], follow_symlinks=False)
                if linked(info) or not stat.S_ISDIR(info.st_mode) or (info.st_dev, info.st_ino) != identity:
                    raise AttachmentError('Attachment directory changed during saving')

    def info(self, name):
        name = _entry_name(name)
        if os.name == 'nt':
            return (self.path / name).lstat()
        return os.stat(name, dir_fd=self.fd, follow_symlinks=False)

    def read(self, name, limit):
        name = _entry_name(name)
        return read_regular(self.path / name if os.name == 'nt' else Path(name), limit, dir_fd=self.fd)

    def link(self, temporary, name):
        if os.name == 'nt':
            os.link(self.path / temporary, self.path / name, follow_symlinks=False)
        else:
            os.link(temporary, name, src_dir_fd=self.fd, dst_dir_fd=self.fd, follow_symlinks=False)

    def remove_temporary(self, name, identity):
        try:
            info = self.info(name)
            if not linked(info) and (info.st_dev, info.st_ino) == identity:
                if os.name == 'nt':
                    (self.path / name).unlink()
                else:
                    os.unlink(name, dir_fd=self.fd)
        except OSError:
            pass

    def _close(self):
        for _, handle, _ in reversed(self.entries):
            if os.name == 'nt':
                _kernel32.CloseHandle(handle)
            else:
                os.close(handle)
        self.entries = []

    def __exit__(self, *_):
        self._close()


def directory(root, parts, create=False):
    with _PinnedDirectory(root, parts, create) as parent:
        return parent.path


def _file_info(path, dir_fd):
    return path.lstat() if dir_fd is None else os.stat(path, dir_fd=dir_fd, follow_symlinks=False)


def read_regular(path, limit, *, dir_fd=None):
    try:
        before = _file_info(path, dir_fd)
    except FileNotFoundError:
        return None
    if linked(before) or not stat.S_ISREG(before.st_mode) or before.st_size > limit:
        raise AttachmentError('Invalid existing attachment file')
    fd = os.open(path, os.O_RDONLY | getattr(os, 'O_NOFOLLOW', 0), dir_fd=dir_fd)
    with os.fdopen(fd, 'rb') as stream:
        opened = os.fstat(stream.fileno())
        if not stat.S_ISREG(opened.st_mode) or (opened.st_dev, opened.st_ino) != (before.st_dev, before.st_ino):
            raise AttachmentError('Attachment file changed during reading')
        data = stream.read(limit + 1)
        after = _file_info(path, dir_fd)
        if linked(after) or (after.st_dev, after.st_ino) != (opened.st_dev, opened.st_ino) or len(data) > limit:
            raise AttachmentError('Attachment file changed during reading')
    return data


def _create_temporary(parent):
    if os.name == 'nt':
        check_path_length(parent.path / ('.attachment-' + 'x' * 8 + '.tmp'))
        descriptor, name = tempfile.mkstemp(prefix='.attachment-', suffix='.tmp', dir=parent.path)
        return descriptor, Path(name).name
    # mkstemp 的字符串目录不具备 dir_fd 语义；独占创建只使用固定目录描述符。
    for _ in range(32):
        name = '.attachment-' + secrets.token_hex(8) + '.tmp'
        try:
            return os.open(name, os.O_RDWR | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                           0o600, dir_fd=parent.fd), name
        except FileExistsError:
            pass
    raise AttachmentError('Could not create an attachment temporary file')


def write_new(root, parts, name, data, limit):
    """固定目录中独占创建临时文件，只链接原样内容，绝不 replace 用户文件。"""
    with _PinnedDirectory(root, parts, create=True) as parent:
        name = _entry_name(name)
        path = parent.path / name
        check_path_length(path)
        existing = parent.read(name, limit)
        if existing is not None:
            if existing != data:
                raise AttachmentError('Existing attachment identity changed; file preserved')
            return path
        descriptor, temporary = _create_temporary(parent)
        temporary_info = os.fstat(descriptor)
        identity = (temporary_info.st_dev, temporary_info.st_ino)
        try:
            with os.fdopen(descriptor, 'wb') as stream:
                # 第一字节写入前检查归属；权限来自独占创建的 0600，不再沿 pathname chmod。
                parent.verify()
                info = parent.info(temporary)
                if linked(info) or not stat.S_ISREG(temporary_info.st_mode) or (info.st_dev, info.st_ino) != identity:
                    raise AttachmentError('Temporary attachment directory changed before writing')
                stream.write(data)
                stream.flush()
                os.fsync(stream.fileno())
                parent.verify()
                if parent.read(temporary, limit) != data:
                    raise AttachmentError('Temporary attachment could not be verified')
                try:
                    parent.link(temporary, name)
                except FileExistsError:
                    pass
                parent.verify()
                if parent.read(name, limit) != data:
                    raise AttachmentError('Attachment changed during saving; existing file preserved')
        finally:
            # 目录被挪动时 POSIX 仍相对原描述符清理；Windows 祖先锁保持到清理结束。
            parent.remove_temporary(temporary, identity)
        return path


def metadata_bytes(value):
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(',', ':')) + '\n').encode('utf-8')


def native_image(info, data):
    """仅常见且具有有界尺寸头的 PNG/JPEG 作为图片输入，其他文件保留路径。"""
    if info['media_type'] == 'image/png' and len(data) >= 33 and data[:8] == b'\x89PNG\r\n\x1a\n':
        if data[8:16] != b'\x00\x00\x00\rIHDR' or zlib.crc32(data[12:29]) != int.from_bytes(data[29:33], 'big'):
            return False
        width, height = int.from_bytes(data[16:20], 'big'), int.from_bytes(data[20:24], 'big')
        return 0 < width <= 8192 and 0 < height <= 8192 and width * height <= 16_000_000
    if info['media_type'] != 'image/jpeg' or not data.startswith(b'\xff\xd8'):
        return False
    offset = 2
    while offset + 4 <= len(data):
        if data[offset] != 255:
            return False
        while offset < len(data) and data[offset] == 255:
            offset += 1
        if offset + 3 > len(data):
            return False
        marker = data[offset]
        offset += 1
        if marker in (0xd9, 0xda):
            return False
        if marker == 1 or 0xd0 <= marker <= 0xd7:
            continue
        length = int.from_bytes(data[offset:offset + 2], 'big')
        if length < 2 or offset + length > len(data):
            return False
        if marker in (0xc0, 0xc1, 0xc2, 0xc3, 0xc5, 0xc6, 0xc7, 0xc9, 0xca, 0xcb, 0xcd, 0xce, 0xcf):
            if length < 8:
                return False
            height, width = int.from_bytes(data[offset + 3:offset + 5], 'big'), int.from_bytes(data[offset + 5:offset + 7], 'big')
            return 0 < width <= 8192 and 0 < height <= 8192 and width * height <= 16_000_000
        offset += length
    return False


def _remove_partial(root, parts):
    try:
        with _PinnedDirectory(root, parts, create=False) as parent:
            if parent.path is None:
                return
            info = parent.info(PARTIAL_NAME)
            if not linked(info) and stat.S_ISREG(info.st_mode):
                parent.remove_temporary(PARTIAL_NAME, (info.st_dev, info.st_ino))
    except OSError:
        pass


def _save_partial(root, parts, data):
    with _PinnedDirectory(root, parts, create=True) as parent:
        check_path_length(parent.path / PARTIAL_NAME)
        try:
            existing = parent.info(PARTIAL_NAME)
            if linked(existing) or not stat.S_ISREG(existing.st_mode):
                raise AttachmentError('Invalid partial attachment file')
        except FileNotFoundError:
            pass
        descriptor, temporary = _create_temporary(parent)
        temporary_info = os.fstat(descriptor)
        identity = (temporary_info.st_dev, temporary_info.st_ino)
        try:
            with os.fdopen(descriptor, 'wb') as stream:
                parent.verify()
                stream.write(data)
                stream.flush()
                os.fsync(stream.fileno())
            parent.verify()
            if os.name == 'nt':
                os.replace(parent.path / temporary, parent.path / PARTIAL_NAME)
            else:
                os.replace(temporary, PARTIAL_NAME, src_dir_fd=parent.fd, dst_dir_fd=parent.fd)
        finally:
            parent.remove_temporary(temporary, identity)


def _download_resumable(root, parts, info, download_chunk, deadline):
    buffer = bytearray()
    with _PinnedDirectory(root, parts, create=True) as parent:
        existing = parent.read(PARTIAL_NAME, MAX_FILE_BYTES)
        if existing is not None:
            if len(existing) <= info['size']:
                buffer.extend(existing)
            else:
                _remove_partial(root, parts)
    while True:
        if time.monotonic() >= deadline:
            raise AttachmentError('Attachment preparation deadline reached')
        offset = len(buffer)
        if info['size'] > 0 and offset >= info['size']:
            break
        expected = min(CHUNK_BYTES, info['size'] - offset) if info['size'] > 0 else 0
        limit = expected if expected > 0 else CHUNK_BYTES
        chunk = None
        for attempt in range(CHUNK_RETRIES):
            try:
                chunk = download_chunk(info, offset, limit, deadline)
                break
            except Exception as error:
                if type(error).__name__ in ('DeviceAuthError', 'DeadlineExpired') or attempt + 1 >= CHUNK_RETRIES or time.monotonic() >= deadline:
                    raise
        if not isinstance(chunk, bytes) or len(chunk) != expected:
            raise AttachmentError('Downloaded attachment chunk size differs')
        buffer.extend(chunk)
        if info['size'] > 0 and len(buffer) < info['size']:
            _save_partial(root, parts, bytes(buffer))
        if info['size'] == 0 or len(buffer) >= info['size']:
            break
    data = bytes(buffer)
    if len(data) != info['size'] or hashlib.sha256(data).hexdigest() != info['sha256']:
        _remove_partial(root, parts)
        raise AttachmentError('Downloaded attachment byte identity differs')
    return data


def prepare_inputs(root, job_id, values, prompt, download, *, thread_id, download_chunk=None):
    attachments = normalize(values)
    if not attachments:
        return [{'type': 'text', 'text': prompt}]
    if not isinstance(job_id, str) or not IDENTITY.fullmatch(job_id) or not isinstance(thread_id, str) or not IDENTITY.fullmatch(thread_id):
        raise AttachmentError('Invalid attachment request identity')
    root = Path(root)
    job_parts = (*PARTS, short_id(job_id))
    for info in attachments:
        check_path_length(root / Path(*job_parts, short_id(info['id']), 'payload', info['name']))
    deadline = time.monotonic() + PREPARE_SECONDS
    write_new(root, job_parts, 'job.json', metadata_bytes({'version': 1, 'job_id': job_id, 'thread_id': thread_id}), 4096)
    files, images = [], []
    for info in attachments:
        if time.monotonic() >= deadline:
            raise AttachmentError('Attachment preparation deadline reached')
        parts = (*job_parts, short_id(info['id']))
        write_new(root, parts, 'metadata.json', metadata_bytes({'version': 1, 'job_id': job_id, 'thread_id': thread_id, 'file': info}), 4096)
        payload_parts = (*parts, 'payload')
        parent = directory(root, payload_parts, create=True)
        for candidate in parent.iterdir():
            if candidate.name != info['name'] and not TEMP_NAME.fullmatch(candidate.name):
                raise AttachmentError('Attachment directory has other files; preserved')
        path = parent / info['name']
        data = read_regular(path, MAX_FILE_BYTES)
        if data is None:
            if download_chunk is not None:
                data = _download_resumable(root, parts, info, download_chunk, deadline)
            else:
                data = download(info, deadline)
                if not isinstance(data, bytes) or len(data) != info['size'] or hashlib.sha256(data).hexdigest() != info['sha256']:
                    raise AttachmentError('Downloaded attachment byte identity differs')
            if time.monotonic() >= deadline:
                raise AttachmentError('Attachment preparation deadline reached')
            write_new(root, payload_parts, info['name'], data, MAX_FILE_BYTES)
            if download_chunk is not None:
                _remove_partial(root, parts)
        elif len(data) != info['size'] or hashlib.sha256(data).hexdigest() != info['sha256']:
            raise AttachmentError('Existing attachment content changed; file preserved')
        if directory(root, payload_parts) != parent or read_regular(path, MAX_FILE_BYTES) != data:
            raise AttachmentError('Attachment changed before delivery')
        label = info['name'].replace('[', '\\[').replace(']', '\\]')
        files.append('- [' + label + '](<' + path.as_posix() + '>)')
        if native_image(info, data):
            images.append({'type': 'localImage', 'path': str(path)})
    text = prompt + '\n\n手机附件已原样保存到电脑，可按本条问题使用下列文件：\n' + '\n'.join(files)
    return [{'type': 'text', 'text': text}, *images]
