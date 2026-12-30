"""Bounded response decoding independent of request transport."""
import http.client
import zlib
from typing import Callable
from bridge_protocol import BridgeError, BridgePolicy, HTTP_JSON_MAX_BYTES

class ResponseDecoder:
    def __init__(self, policy: Callable[[], BridgePolicy], deadline: Callable[..., float]):
        self._policy = policy
        self.deadline = deadline

    @property
    def policy(self) -> BridgePolicy:
        return self._policy()

    def response_bytes(self, response, deadline=None, limit=HTTP_JSON_MAX_BYTES, read_timeout=20):
        """在同一截止时间内受限解码 HTTP；预算和文件校验针对解压后的原字节。"""
        self.deadline(read_timeout, deadline)
        if type(limit) is not int or not 0 <= limit <= self.policy.HTTP_JSON_MAX_BYTES:
            raise BridgeError('Website response exceeds the byte budget')
        headers = getattr(response, 'headers', None)
        encoding = headers.get('Content-Encoding', '') if headers is not None else ''
        # 旧无头部测试替身的 get() 返回 Mock，按缺省未编码响应兼容。
        if not isinstance(encoding, str):
            encoding = ''
        get_all = getattr(headers, 'get_all', None)
        encodings = get_all('Content-Encoding') if callable(get_all) else None
        if isinstance(encodings, (list, tuple)) and len(encodings) > 1:
            raise BridgeError('Website response encoding is unsupported')
        encoding = encoding.strip().lower()
        if encoding not in ('', 'identity', 'gzip'):
            raise BridgeError('Website response encoding is unsupported')
        encoded_limit = limit + self.policy.HTTP_ENCODED_OVERHEAD_BYTES if encoding == 'gzip' else limit
        length = headers.get('Content-Length') if headers is not None else None
        if not isinstance(length, str):
            length = None
        if length is not None:
            if not length.isascii() or not length.isdecimal() or len(length) > 20:
                raise BridgeError('Website response length is invalid')
            length = int(length)
            if length > encoded_limit:
                raise BridgeError('Website response exceeds the byte budget')
        single_read = deadline is None and encoding != 'gzip'
        reader = response.read if single_read else getattr(response, 'read1', response.read)

        def read_chunk(amount):
            timeout = self.deadline(read_timeout, deadline)
            # HTTPSResponse 的 SocketIO 持有实际连接；每次读一块前收紧剩余等待时间。
            connection = getattr(getattr(getattr(response, 'fp', None), 'raw', None), '_sock', None)
            if connection is not None:
                connection.settimeout(timeout)
            try:
                chunk = reader(amount)
            except http.client.HTTPException:
                self.deadline(read_timeout, deadline)
                raise BridgeError('Website response is incomplete') from None
            self.deadline(read_timeout, deadline)
            if not isinstance(chunk, bytes):
                raise BridgeError('Website response is invalid')
            return chunk

        if single_read:
            value = read_chunk(limit + 1)
            if len(value) > limit:
                raise BridgeError('Website response exceeds the byte budget')
            if length is not None and len(value) != length:
                raise BridgeError('Website response is incomplete')
            return value
        decoder = zlib.decompressobj(16 + zlib.MAX_WBITS) if encoding == 'gzip' else None
        value, encoded_size = bytearray(), 0
        while True:
            chunk = read_chunk(min(self.policy.HTTP_RESPONSE_CHUNK_BYTES, encoded_limit + 1 - encoded_size))
            if not chunk:
                if decoder is not None and not decoder.eof:
                    raise BridgeError('Website compressed response is incomplete')
                if length is not None and encoded_size != length:
                    raise BridgeError('Website response is incomplete')
                return bytes(value)
            encoded_size += len(chunk)
            if encoded_size > encoded_limit:
                raise BridgeError('Website response exceeds the byte budget')
            if decoder is not None:
                if decoder.eof:
                    raise BridgeError('Website compressed response has trailing data')
                try:
                    # 多留一个字节识别超限；max_length=0 会解除 zlib 的输出上限。
                    chunk = decoder.decompress(chunk, limit + 1 - len(value))
                except zlib.error:
                    self.deadline(20, deadline)
                    raise BridgeError('Website compressed response is invalid') from None
                self.deadline(20, deadline)
                if decoder.unused_data:
                    raise BridgeError('Website compressed response has trailing data')
            value.extend(chunk)
            if len(value) > limit or (decoder is not None and decoder.unconsumed_tail):
                raise BridgeError('Website response exceeds the byte budget')
