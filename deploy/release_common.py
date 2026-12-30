"""发布门禁共用契约：有界文件输入、路径规则、错误类型和编码。"""
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import stat

HASH = re.compile(r"[a-f0-9]{64}\Z")
PINNED = re.compile(r"https://[a-f0-9]{8}\.yia-static-pilot\.pages\.dev\Z")
IDENTIFIER = re.compile(r'[A-Za-z_$][A-Za-z0-9_$]*')
ASSET_TYPES = {'.js', '.mjs', '.css', '.jpg', '.jpeg', '.png', '.webp', '.avif', '.gif',
               '.svg', '.ico', '.woff', '.woff2', '.ttf', '.otf', '.wasm'}
JAVASCRIPT_TYPES = {'.js', '.mjs'}
MIME = {'.js': {'text/javascript', 'application/javascript', 'application/ecmascript',
                 'text/ecmascript', 'application/x-javascript'}, '.css': {'text/css'},
        '.jpg': {'image/jpeg'}, '.jpeg': {'image/jpeg'}, '.png': {'image/png'},
        '.webp': {'image/webp'}, '.avif': {'image/avif'}, '.gif': {'image/gif'},
        '.svg': {'image/svg+xml'}, '.ico': {'image/x-icon', 'image/vnd.microsoft.icon'},
        '.woff': {'font/woff', 'application/font-woff'}, '.woff2': {'font/woff2'},
        '.ttf': {'font/ttf', 'application/x-font-ttf'}, '.otf': {'font/otf', 'application/x-font-opentype'},
        '.wasm': {'application/wasm'}}
MIME['.mjs'] = MIME['.js']
RESERVED = {'.git', '.private', '.env', '.vite', 'node_modules', 'functions', '_worker.js', '_routes.json'}
MAX_TOTAL, MAX_FILE, MAX_REPORT = 256 << 20, 25 << 20, 32 << 20


__all__ = ['HASH', 'PINNED', 'IDENTIFIER', 'ASSET_TYPES', 'JAVASCRIPT_TYPES', 'MIME', 'RESERVED', 'MAX_TOTAL', 'MAX_FILE', 'MAX_REPORT', 'GateError', 'need', 'sha', 'encoded', 'safe_path', 'local_path', 'Inputs', 'integer', 'source_path']


class GateError(ValueError):
    pass



def need(condition, reason):
    if not condition:
        raise GateError(reason)



def sha(raw):
    return hashlib.sha256(raw).hexdigest()



def encoded(value):
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + '\n').encode('utf-8')



def safe_path(value):
    need(isinstance(value, str) and re.fullmatch(r'[A-Za-z0-9_./-]+', value) is not None,
         'UNSAFE_PUBLIC_PATH')
    path = PurePosixPath(value)
    need(not path.is_absolute() and path.as_posix() == value
         and all(part not in ('.', '..') and not part.startswith('.')
                 and part.lower() not in RESERVED for part in path.parts), 'UNSAFE_PUBLIC_PATH')
    return value



def local_path(value, directory=False, exists=True):
    need(not str(value).startswith(('\\\\', '//')), 'NETWORK_FILESYSTEM_INPUT_REJECTED')
    path = Path(value).absolute()
    need('..' not in path.parts, 'LOCAL_PATH_TRAVERSAL')
    for item in (path, *path.parents):
        try:
            info = item.lstat()
        except FileNotFoundError:
            need(not exists or item != path, 'LOCAL_INPUT_MISSING')
            continue
        need(not stat.S_ISLNK(info.st_mode) and not getattr(info, 'st_file_attributes', 0) & 0x400,
             'LOCAL_LINK_OR_REPARSE_REJECTED')
        if item == path and exists:
            need(stat.S_ISDIR(info.st_mode) if directory else stat.S_ISREG(info.st_mode),
                 'EXPECTED_LOCAL_DIRECTORY' if directory else 'EXPECTED_REGULAR_FILE')
        elif item != path:
            need(stat.S_ISDIR(info.st_mode), 'LOCAL_PARENT_NOT_DIRECTORY')
    return path



class Inputs:
    def __init__(self):
        self.raw = {}

    def read(self, value, limit=MAX_FILE):
        path = local_path(value)
        before = path.stat()
        need(before.st_size <= limit and before.st_nlink == 1, 'INPUT_SIZE_OR_HARDLINK_REJECTED')
        body = path.read_bytes()
        after = path.stat()
        signature = lambda info: (info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns, info.st_ctime_ns)
        need(signature(before) == signature(after) and len(body) <= limit, 'INPUT_CHANGED_DURING_READ')
        if str(path) in self.raw:
            need(self.raw[str(path)] == body, 'INPUT_CHANGED_DURING_CHECK')
        self.raw[str(path)] = body
        return body

    def document(self, value):
        raw = self.read(value, MAX_REPORT)
        def object_pairs(pairs):
            output = {}
            for key, item in pairs:
                need(key not in output, 'DUPLICATE_JSON_KEY')
                output[key] = item
            return output
        result = json.loads(raw, object_pairs_hook=object_pairs)
        need(isinstance(result, dict), 'EXPECTED_JSON_OBJECT')
        return result, sha(raw)

    def unchanged(self):
        for path, raw in list(self.raw.items()):
            need(self.read(path, MAX_REPORT) == raw, 'INPUT_CHANGED_DURING_CHECK')



def integer(value, lower=0, upper=MAX_TOTAL):
    return type(value) is int and lower <= value <= upper



def source_path(value):
    need(isinstance(value, str) and '\\' not in value and ':' not in value,
         'UNSAFE_SOURCE_PATH')
    path = PurePosixPath(value)
    need(not path.is_absolute() and path.as_posix() == value
         and all(part.lower() not in ('.', '..', '.git', '.private', 'node_modules')
                 and not part.lower().startswith('.env') for part in path.parts), 'UNSAFE_SOURCE_PATH')
    return path
