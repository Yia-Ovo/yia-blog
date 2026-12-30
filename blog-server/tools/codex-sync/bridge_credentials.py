"""Local credential codec; no pairing or server requests."""
import ctypes
from ctypes import wintypes
import os
from bridge_protocol import BridgeError

def protect(data, decrypt=False):
    """Windows DPAPI binds the persistent device secret to this Windows user."""
    if os.name != 'nt':
        raise BridgeError('Windows DPAPI is required for device credentials')
    class Blob(ctypes.Structure):
        _fields_ = [('length', wintypes.DWORD), ('data', ctypes.POINTER(ctypes.c_byte))]
    buffer = ctypes.create_string_buffer(data)
    source = Blob(len(data), ctypes.cast(buffer, ctypes.POINTER(ctypes.c_byte)))
    target = Blob()
    fn = ctypes.windll.crypt32.CryptUnprotectData if decrypt else ctypes.windll.crypt32.CryptProtectData
    if not fn(ctypes.byref(source), None, None, None, None, 1, ctypes.byref(target)):
        raise BridgeError('Cannot access device credential for this Windows user')
    try:
        return ctypes.string_at(target.data, target.length)
    finally:
        ctypes.windll.kernel32.LocalFree(target.data)
