"""Owner-only Codex bridge. Connects out over HTTPS; never exposes a local port."""
import argparse
import base64
import ctypes
from ctypes import wintypes
import hashlib
import json
import os
from pathlib import Path
import time
from bridge_ports import LegacySymbols
from bridge_protocol import BridgeError, RPCDisconnected, DeviceAuthError

def main(symbols: LegacySymbols):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--config', type=Path, default=symbols.default_config())
    parser.add_argument('--pair', action='store_true', help='Read a one-time website pairing code interactively')
    parser.add_argument('--server', default='https://sryia.cn')
    parser.add_argument('--project', action='append', default=[])
    parser.add_argument('--codex')
    parser.add_argument('--once', action='store_true')
    args = parser.parse_args()
    if args.pair:
        projects = args.project or [str(Path(__file__).resolve().parents[3])]
        symbols.exporter().roots_for(projects)
        code = input('Paste the one-time pairing code from your owner account: ').strip()
        value = symbols.HTTP(args.server).post('register', {'code': code, 'name': os.environ.get('COMPUTERNAME', 'Windows PC')})
        data = {'server': args.server, 'projects': projects, 'codex': args.codex or symbols.exporter().find_codex(), 'device_id': value['device_id'], 'protected_token': base64.b64encode(symbols.protect(value['token'].encode())).decode()}
        symbols.atomic_json(args.config, data)
        # Re-pairing must start a fresh sync catalog for the new server-side device.
        state = args.config.with_name('progress.json')
        symbols.atomic_json(state, {'sync': {}, 'jobs': {}})
        print('Device paired. Credential stored with Windows DPAPI.')
        return
    data = json.loads(args.config.read_text(encoding='utf-8'))
    data['token'] = symbols.protect(base64.b64decode(data.pop('protected_token')), decrypt=True).decode()
    # Ensure only one bridge process can run for this local device.
    mutex = None
    if os.name == 'nt':
        ctypes.windll.kernel32.CreateMutexW.restype = wintypes.HANDLE
        mutex = ctypes.windll.kernel32.CreateMutexW(None, False, 'Local\\YiaCodexBridge-' + hashlib.sha256(str(args.config.resolve()).encode()).hexdigest()[:24])
        if ctypes.windll.kernel32.GetLastError() == 183:
            raise BridgeError('This device bridge is already running')
    log_path = args.config.with_name('bridge.log')
    keeper = None
    if not args.once and data.get('server') and data.get('token'):
        keeper = symbols.HeartbeatKeeper(data['server'], data['token'], log_path=log_path)
        keeper.start()
        symbols.bridge_log(log_path, 'bridge_started', pid=os.getpid())
    bridge = None
    try:
        while True:
            if keeper is not None and keeper.auth_revoked.is_set():
                raise DeviceAuthError('Device permission was revoked; pair again')
            rpc_phase = True
            try:
                # 用户登录时桌面可能稍后才打开；连接缺席不耗尽计划任务的重启次数。
                if bridge is None:
                    bridge = symbols.Bridge(data, args.config.with_name('progress.json'), log_path=log_path)
                    if keeper is not None:
                        keeper.set_ready(True)
                    symbols.bridge_log(log_path, 'bridge_connected', shared=getattr(bridge.rpc, 'shared', False))
                else:
                    bridge.ensure_desktop_endpoint()
                    if keeper is not None:
                        keeper.set_ready(True)
                rpc_phase = False
                bridge.once()
            except DeviceAuthError:
                if keeper is not None:
                    keeper.set_ready(False)
                symbols.bridge_log(log_path, 'device_auth_revoked')
                raise
            except RPCDisconnected as exc:
                if keeper is not None:
                    keeper.set_ready(False)
                symbols.bridge_log(log_path, 'rpc_disconnected', err=type(exc).__name__)
                if args.once:
                    raise
                if bridge is not None:
                    try:
                        bridge.reconnect()
                        if keeper is not None:
                            keeper.set_ready(True)
                        symbols.bridge_log(log_path, 'rpc_reconnected')
                    except (BridgeError, OSError, ValueError) as rec_exc:
                        symbols.bridge_log(log_path, 'rpc_reconnect_failed', err=type(rec_exc).__name__)
            except (BridgeError, OSError, ValueError) as exc:
                # Do not log prompts, credentials or raw Codex/provider errors.
                if keeper is not None and (rpc_phase or bridge is None or symbols._is_rpc_dead(getattr(bridge, 'rpc', None))):
                    keeper.set_ready(False)
                symbols.bridge_log(log_path, 'loop_error', err=type(exc).__name__, connected=bridge is not None)
                if args.once:
                    raise
            if args.once:
                break
            time.sleep(5)
    finally:
        if keeper is not None:
            keeper.stop()
        if bridge is not None:
            bridge.rpc.close()
        if mutex:
            ctypes.windll.kernel32.CloseHandle(mutex)
