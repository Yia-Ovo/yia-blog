"""发布入口 HTML 与静态 JS/CSS 依赖验证。"""
from html.parser import HTMLParser
import os
from pathlib import Path, PurePosixPath
import posixpath
import re
from urllib.parse import urlsplit

from .release_common import ASSET_TYPES, IDENTIFIER, JAVASCRIPT_TYPES, local_path, need, safe_path, sha

__all__ = ['asset_inventory', 'javascript_tokens', 'javascript_dependencies', 'dependency_graph', 'Entry']


def asset_inventory(inputs, build):
    root = local_path(build / 'assets', directory=True)
    output = {}
    for directory, children, filenames in os.walk(root, followlinks=False):
        for name in children:
            local_path(Path(directory) / name, directory=True)
        for name in filenames:
            source = Path(directory) / name
            relative = safe_path(source.relative_to(build).as_posix())
            need(PurePosixPath(relative).suffix.lower() in ASSET_TYPES, 'UNKNOWN_BUILD_ASSET')
            output[relative] = inputs.read(source)
    return output



def javascript_tokens(text):
    """仅识别静态资源语句；跳过字符串、注释和正则，避免把报错示例当 import。"""
    output, offset = [], 0
    while offset < len(text):
        char = text[offset]
        if char.isspace():
            offset += 1
            continue
        if text.startswith('//', offset):
            end = text.find('\n', offset + 2)
            offset = len(text) if end < 0 else end + 1
            continue
        if text.startswith('/*', offset):
            end = text.find('*/', offset + 2)
            need(end >= 0, 'UNCLOSED_JAVASCRIPT_COMMENT')
            offset = end + 2
            continue
        if char in ('"', "'", '`'):
            quote = char
            offset += 1
            value = []
            while offset < len(text) and text[offset] != quote:
                if text[offset] == '\\':
                    value.append(text[offset:offset + 2])
                    offset += 2
                else:
                    value.append(text[offset])
                    offset += 1
            need(offset < len(text), 'UNCLOSED_JAVASCRIPT_STRING')
            output.append(('template' if quote == '`' else 'string', ''.join(value)))
            offset += 1
            continue
        previous = output[-1][1] if output else ''
        if char == '/' and (not output or previous in ('(', '[', '{', '=', ':', ',', ';', '!', '?',
                                                        '&&', '||', 'return', 'case', '=>')):
            offset += 1
            character_class = False
            while offset < len(text):
                if text[offset] == '\\':
                    offset += 2
                    continue
                if text[offset] == '[':
                    character_class = True
                elif text[offset] == ']':
                    character_class = False
                elif text[offset] == '/' and not character_class:
                    offset += 1
                    while offset < len(text) and text[offset].isalpha():
                        offset += 1
                    break
                offset += 1
            output.append(('regex', 'REGEX'))
            continue
        match = IDENTIFIER.match(text, offset)
        if match:
            output.append(('identifier', match.group()))
            offset += len(match.group())
        else:
            double = text[offset:offset + 2]
            item = double if double in ('&&', '||', '=>') else char
            output.append(('punctuation', item))
            offset += len(item)
    return output



def javascript_dependencies(text):
    tokens = javascript_tokens(text)
    references = []
    for index, (kind, item) in enumerate(tokens):
        if kind != 'identifier':
            continue
        rest = tokens[index + 1:index + 400]
        if item == 'import' and rest:
            if rest[0][1] == '(':
                # React Router 等库携带 import(variable) 通用分支；静态门禁不能证明其运行值。
                if len(rest) >= 3 and rest[1][0] in ('string', 'template') and '${' not in rest[1][1] and rest[2][1] == ')':
                    references.append(rest[1][1])
            elif rest[0][0] == 'string':
                references.append(rest[0][1])
            elif rest[0][1] != '.':
                for position, token in enumerate(rest[:-1]):
                    if token[1] == ';':
                        break
                    if token == ('identifier', 'from') and rest[position + 1][0] == 'string':
                        references.append(rest[position + 1][1])
                        break
        elif item == 'export':
            for position, token in enumerate(rest[:-1]):
                if token[1] == ';':
                    break
                if token == ('identifier', 'from') and rest[position + 1][0] == 'string':
                    references.append(rest[position + 1][1])
                    break
        elif item == 'new' and len(rest) > 9:
            if [value for _, value in rest[:2]] == ['URL', '('] and rest[2][0] == 'string' \
                    and [value for _, value in rest[3:9]] == [',', 'import', '.', 'meta', '.', 'url']:
                references.append(rest[2][1])
        elif item == '__vite__mapDeps':
            for position in range(len(rest) - 3):
                if [value for _, value in rest[position:position + 3]] == ['f', '=', '[']:
                    for token in rest[position + 3:]:
                        if token[1] == ']':
                            break
                        need(token[0] == 'string' or token[1] == ',', 'INVALID_VITE_PRELOAD_ARRAY')
                        if token[0] == 'string':
                            references.append(token[1])
                    break
    return list(dict.fromkeys(references))



def dependency_graph(assets):
    edges = set()
    for owner, body in assets.items():
        suffix = PurePosixPath(owner).suffix
        if suffix not in JAVASCRIPT_TYPES | {'.css'}:
            continue
        text = body.decode('utf-8')
        references = []
        if suffix in JAVASCRIPT_TYPES:
            references = javascript_dependencies(text)
        else:
            references.extend(match.group(2).strip() for match in re.finditer(r'url\(\s*(["\x27]?)([^)"\x27]+)\1\s*\)', text))
            references.extend(match.group(2).strip() for match in re.finditer(r'@import\s+(["\x27])([^"\x27]+)\1', text, re.IGNORECASE))
        for reference in references:
            if suffix == '.css' and (reference.startswith('data:') or reference.startswith('#')):
                continue
            parsed = urlsplit(reference)
            need(not parsed.scheme and not parsed.netloc and not parsed.query and not parsed.fragment
                 and not reference.startswith('/') and '\\' not in reference, 'ASSET_DEPENDENCY_MUST_BE_RELATIVE')
            target = posixpath.normpath(posixpath.join(posixpath.dirname(owner), parsed.path))
            safe_path(target)
            need(target in assets, 'ASSET_DEPENDENCY_MISSING')
            edges.add((owner, target))
    return [{'from': owner, 'to': target} for owner, target in sorted(edges)]



class Entry(HTMLParser):
    def __init__(self, source, origin, assets, require_pinned=False):
        super().__init__(convert_charrefs=False)
        self.source, self.origin, self.assets = source, origin, assets
        self.require_pinned = require_pinned
        self.offsets = [0]
        for match in re.finditer('\n', source):
            self.offsets.append(match.end())
        self.replacements, self.refs, self.icons = [], [], []

    def handle_starttag(self, tag, attrs):
        need(len(attrs) == len({key for key, _ in attrs}), 'DUPLICATE_HTML_ATTRIBUTE')
        values = dict(attrs)
        raw = self.get_starttag_text()
        field = ('src' if tag == 'script' and values.get('src') is not None else
                 'href' if tag == 'link' and values.get('rel') in ('stylesheet', 'modulepreload') else None)
        replacement = None
        if field:
            need(tag != 'script' or values.get('type') == 'module', 'UNEXPECTED_SCRIPT_ENTRY')
            value = values.get(field, '')
            if value.startswith(self.origin + '/assets/'):
                relative = value[len(self.origin) + 1:]
            else:
                need(not self.require_pinned, 'ENTRY_NOT_PINNED_TO_VERIFIED_CDN')
                need(value.startswith(('./assets/', '/assets/', 'assets/')), 'ENTRY_OUTSIDE_BUILD_ASSETS')
                relative = value[2:] if value.startswith('./') else value.lstrip('/')
            safe_path(relative)
            need(relative in self.assets and PurePosixPath(relative).suffix in JAVASCRIPT_TYPES | {'.css'}, 'ENTRY_ASSET_MISSING')
            replacement = self.origin + '/' + relative
            self.refs.append({'tag': tag, 'attribute': field, 'path': relative, 'url': replacement,
                              'bytes': len(self.assets[relative]), 'sha256': sha(self.assets[relative])})
        elif tag == 'link' and values.get('rel') == 'icon':
            field, value = 'href', values.get('href', '')
            parsed = urlsplit(value)
            need(not parsed.scheme and not parsed.netloc and not parsed.fragment
                 and parsed.path in ('./favicon.svg', '/favicon.svg'), 'UNEXPECTED_FAVICON')
            replacement = value[1:] if value.startswith('./') else value
            need(not self.require_pinned or value == replacement, 'FAVICON_NOT_ROOT_RELATIVE')
            self.icons.append({'original': value, 'root_relative': replacement})
        if replacement is not None:
            pattern = re.compile(r'\b' + field + r'\s*=\s*(["\x27])' + re.escape(value) + r'\1', re.IGNORECASE)
            matches = list(pattern.finditer(raw))
            need(len(matches) == 1, 'EXPECTED_ONE_QUOTED_RESOURCE_ATTRIBUTE')
            match = matches[0]
            value_start = match.start() + len(match.group()) - len(value) - 1
            line, column = self.getpos()
            absolute = self.offsets[line - 1] + column + value_start
            self.replacements.append((absolute, absolute + len(value), replacement))

    handle_startendtag = handle_starttag

    def result(self):
        self.feed(self.source)
        self.close()
        need(sum(item['tag'] == 'script' for item in self.refs) == 1
             and any(item['tag'] == 'link' and item['path'].endswith('.css') for item in self.refs)
             and len(self.icons) == 1, 'EXPECTED_JS_CSS_AND_FAVICON_ENTRY')
        output = self.source
        for start, end, value in sorted(self.replacements, reverse=True):
            output = output[:start] + value + output[end:]
        return output.encode('utf-8')
