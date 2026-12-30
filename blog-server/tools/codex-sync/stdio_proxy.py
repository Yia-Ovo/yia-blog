"""桌面 stdio 共用代理；仅以带 HMAC 的本机 named pipe 提供受限桥接。"""
import argparse
import base64
import copy
import ctypes
from ctypes import wintypes
import json
from multiprocessing import connection
import os
from pathlib import Path
import queue
import secrets
import subprocess
import sys
import threading
from collections import deque, namedtuple



MAX_FRAME_BYTES = 8 << 20
MAX_QUEUE_BYTES = 16 << 20
MAX_QUEUE_ITEMS = 64
MAX_BRIDGE_CLIENTS = 8
MAX_PENDING_DESKTOP = 256
MAX_PENDING_BRIDGE = 32
MAX_PENDING_TOTAL = MAX_PENDING_DESKTOP + MAX_BRIDGE_CLIENTS * MAX_PENDING_BRIDGE
MAX_QUEUED_ACTIONS = MAX_PENDING_TOTAL + MAX_QUEUE_ITEMS + MAX_BRIDGE_CLIENTS + 1
AUTH_TIMEOUT_SECONDS = 5
REGISTRY_VERSION = 1
DESKTOP = 'desktop'
BRIDGE_METHODS = frozenset(('thread/list', 'thread/read', 'thread/turns/list',
                          'thread/resume', 'turn/start', 'thread/unsubscribe', 'turn/interrupt'))
SUBSCRIBE_METHODS = frozenset(('thread/start', 'thread/resume', 'thread/fork', 'turn/start'))

# File-based launchers and test loaders need the adjacent runtime modules too.
_module_directory = str(Path(__file__).resolve().parent)
sys.path.insert(0, _module_directory)
try:
    import stdio_protocol as _protocol
    import stdio_native as _native
    from stdio_router import RouterEngine, RouterLimits
    from stdio_io import BrokerIO
    from stdio_output import OutputDispatcher
finally:
    sys.path.remove(_module_directory)

ProxyError = _protocol.ProxyError
Action = _protocol.Action
Pending = _protocol.Pending
QueuedAction = _protocol.QueuedAction
CleanupBatch = _protocol.CleanupBatch
FrameQueue = _protocol.FrameQueue
request_key = _protocol.request_key
thread_id = _protocol.thread_id
reject_json_constant = _protocol.reject_json_constant
atomic_json = _native.atomic_json
close_pipe = _native.close_pipe
windows_kernel = _native.windows_kernel


def protect(data, decrypt=False):
    return _native.protect(data, decrypt, platform=os.name)


def encode_frame(packet, *, trusted=False):
    return _protocol.encode_frame(packet, trusted=trusted, max_bytes=MAX_FRAME_BYTES)


def decode_frame(value, *, trusted=False):
    return _protocol.decode_frame(value, trusted=trusted, max_bytes=MAX_FRAME_BYTES)


def create_local_listener(address):
    return _native.create_local_listener(address, platform=os.name)


class Registry(_native.RegistryResource):
    def __init__(self, directory, app_pid):
        super().__init__(directory, app_pid, lambda path, data: atomic_json(path, data),
                         lambda value: protect(value), lambda: REGISTRY_VERSION)


class WindowsJob(_native.WindowsJob):
    def __init__(self, process):
        super().__init__(process, kernel_factory=windows_kernel)


class WindowsAppWatch(_native.WindowsAppWatch):
    def __init__(self, pid, stop):
        super().__init__(pid, stop, kernel_factory=windows_kernel)


class Router(RouterEngine):
    def __init__(self):
        super().__init__(lambda: RouterLimits(MAX_BRIDGE_CLIENTS, MAX_PENDING_DESKTOP, MAX_PENDING_BRIDGE,
                                             MAX_PENDING_TOTAL, MAX_FRAME_BYTES, MAX_QUEUE_BYTES, MAX_QUEUE_ITEMS),
                         lambda packet, **kwargs: encode_frame(packet, **kwargs),
                         lambda frame, **kwargs: decode_frame(frame, **kwargs))


class Broker:
    """Coordinates the loop and resource lifetime; IO and output own their responsibilities."""
    def __init__(self, executable, cli_args, app_pid, registry_dir, stdin=None, stdout=None):
        self.executable = executable
        self.cli_args = list(cli_args)
        self.stdin = stdin if stdin is not None else sys.stdin.buffer
        self.stdout = stdout if stdout is not None else sys.stdout.buffer
        self.registry = Registry(registry_dir, app_pid)
        self.router = Router()
        self.stop = threading.Event()
        self.wake = threading.Event()
        self.incoming = {DESKTOP: FrameQueue(allow_oversized=True), 'backend': FrameQueue(allow_oversized=True), 'bridge': FrameQueue()}
        self.controls = queue.Queue(maxsize=MAX_BRIDGE_CLIENTS * 4)
        self.outputs = {DESKTOP: FrameQueue(allow_oversized=True), 'backend': FrameQueue(allow_oversized=True)}
        self.connections = {}
        self.connection_lock = threading.Lock()
        self.slots = threading.BoundedSemaphore(MAX_BRIDGE_CLIENTS)
        self.process = self.listener = self.guard = self.watch = None
        self.connection_sequence = 0
        self.exit_code = 0
        self._output_dispatcher = OutputDispatcher(self, lambda packet, **kwargs: encode_frame(packet, **kwargs),
                                                   lambda: MAX_QUEUED_ACTIONS, lambda: MAX_BRIDGE_CLIENTS)
        self._io_transport = BrokerIO(self, lambda pipe: close_pipe(pipe),
                                      lambda: MAX_FRAME_BYTES, lambda: AUTH_TIMEOUT_SECONDS)


    # Compatibility properties expose the collaborator's actual state, not copies.
    @property
    def pending_outputs(self):
        return self._output_dispatcher.pending_outputs

    @pending_outputs.setter
    def pending_outputs(self, value):
        self._output_dispatcher.pending_outputs = value

    @property
    def pending_output_counts(self):
        return self._output_dispatcher.pending_output_counts

    @pending_output_counts.setter
    def pending_output_counts(self, value):
        self._output_dispatcher.pending_output_counts = value

    @property
    def cleanup_clients(self):
        return self._output_dispatcher.cleanup_clients

    @cleanup_clients.setter
    def cleanup_clients(self, value):
        self._output_dispatcher.cleanup_clients = value


    def _control(self, kind, client, value=None):
        return self._io_transport.control(kind, client, value)

    def _post(self, client, frame):
        return self._io_transport.post(client, frame)

    def _read_stdio(self, client, stream):
        return self._io_transport.read_stdio(client, stream)

    def _write_stdio(self, client, stream):
        return self._io_transport.write_stdio(client, stream)

    def _accept(self):
        return self._io_transport.accept()

    def _serve(self, client, pipe):
        return self._io_transport.serve(client, pipe)

    def _write_pipe(self, client, pipe, output):
        return self._io_transport.write_pipe(client, pipe, output)

    def _disconnect(self, client):
        return self._io_transport.disconnect(client)

    def _queue_action(self, action):
        return self._output_dispatcher.queue_action(action)

    def _queue_cleanup(self, batch):
        return self._output_dispatcher.queue_cleanup(batch)

    def _flush_outputs(self, target=None):
        return self._output_dispatcher.flush_outputs(target)

    @staticmethod
    def _prepend(work, actions):
        return OutputDispatcher.prepend(work, actions)

    def _fail_bridge(self, work, owner, action):
        return self._output_dispatcher.fail_bridge(work, owner, action)

    def _dispatch(self, actions):
        return self._output_dispatcher.dispatch(actions)

    def _thread(self, target, *args):
        thread = threading.Thread(target=target, args=args, daemon=True)
        thread.start()

    def start(self):
        if os.name != 'nt':
            raise ProxyError('The desktop broker requires Windows')
        self.watch = WindowsAppWatch(self.registry.app_pid, self.stop)
        # env/cwd 默认继承桌面本次启动的数据，包括新的原生 MCP 管道地址。
        self.process = subprocess.Popen([self.executable, *self.cli_args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        stderr=None, creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
        self.guard = WindowsJob(self.process)
        self.listener = create_local_listener(self.registry.pipe)
        self.registry.publish()
        self.watch.start()
        self._thread(self._read_stdio, DESKTOP, self.stdin)
        self._thread(self._read_stdio, 'backend', self.process.stdout)
        self._thread(self._write_stdio, DESKTOP, self.stdout)
        self._thread(self._write_stdio, 'backend', self.process.stdin)
        self._thread(self._accept)

    def _handle_frame(self, client, frame):
        try:
            packet = decode_frame(frame, trusted=client in (DESKTOP, 'backend'))
            self._dispatch(self.router.backend(packet) if client == 'backend' else self.router.receive(client, packet))
        except ProxyError:
            if client in (DESKTOP, 'backend'):
                self.exit_code = 1
                self.stop.set()
            else:
                self._dispatch(self._disconnect(client))

    def run(self):
        try:
            self.start()
            while not self.stop.is_set():
                self.wake.clear()
                for _ in range(MAX_BRIDGE_CLIENTS * 4):
                    try:
                        kind, client, pipe = self.controls.get_nowait()
                    except queue.Empty:
                        break
                    if kind == 'connect':
                        output = FrameQueue()
                        self.outputs[client] = output
                        self._dispatch(self.router.connect(client))
                        if client in self.outputs:
                            self._thread(self._write_pipe, client, pipe, output)
                    else:
                        self._dispatch(self._disconnect(client))
                self._flush_outputs()
                # 桥接的输入也有独立预算；其流量不能挤掉桌面及后台输入。
                progress = False
                for source in (DESKTOP, 'backend', 'bridge'):
                    if source == DESKTOP and (self.pending_outputs[DESKTOP] or self.pending_outputs['backend']):
                        continue
                    if source == 'backend' and self.pending_outputs[DESKTOP]:
                        continue
                    if source == 'bridge' and self.pending_outputs['backend']:
                        continue
                    event = self.incoming[source].get(block=False)
                    if event is None:
                        continue
                    progress = True
                    client, frame = event
                    self._handle_frame(client, frame)
                if not progress:
                    self.wake.wait(0.1)
            return self.exit_code
        finally:
            self.shutdown()

    def shutdown(self):
        self.stop.set()
        self.wake.set()
        try:
            if self.listener is not None:
                close_pipe(self.listener)
            with self.connection_lock:
                pipes = list(self.connections.values())
            for pipe in pipes:
                close_pipe(pipe)
            for output in list(self.outputs.values()) + list(self.incoming.values()):
                output.close()
            for waiting in self.pending_outputs.values():
                waiting.clear()
            self.pending_output_counts = {DESKTOP: 0, 'backend': 0}
            self.cleanup_clients.clear()
            if self.guard is not None:
                self.guard.close()
            if self.process is not None:
                if self.process.poll() is None:
                    try:
                        self.process.terminate()
                    except OSError:
                        # Job 关闭可能已令进程退出；仍必须等句柄确认退出。
                        pass
                try:
                    self.process.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    self.process.kill()
                    self.process.wait(timeout=3)
                for stream in (self.process.stdin, self.process.stdout):
                    close_pipe(stream)
        finally:
            try:
                if self.watch is not None:
                    self.watch.close()
            finally:
                self.registry.cleanup()
                self.router.disconnect(DESKTOP)

def _global_option_width(cli_args, index):
    """与桌面启动器保持相同的全局选项范围，选项值不参与子命令识别。"""
    value = cli_args[index]
    if value in ('-c', '--config', '--enable', '--disable'):
        return 2 if index + 1 < len(cli_args) else -1
    if value.startswith(('--config=', '--enable=', '--disable=')) or (value.startswith('-c') and len(value) > 2):
        return 1
    return 0

def uses_stdio_app_server(cli_args):
    # 桌面可在 app-server 前后传配置；原参数仅用于识别，启动时完整保留。
    index = 0
    while index < len(cli_args):
        if cli_args[index] == 'app-server':
            index += 1
            break
        width = _global_option_width(cli_args, index)
        if width <= 0:
            return False
        index += width
    else:
        return False
    while index < len(cli_args):
        width = _global_option_width(cli_args, index)
        if width < 0:
            return False
        if width:
            index += width
            continue
        value = cli_args[index]
        if value in ('--help', '-h', '--', '--version', '-V'):
            return False
        if value == '--listen':
            if index + 1 == len(cli_args) or cli_args[index + 1] != 'stdio://':
                return False
            index += 2
            continue
        if value.startswith('--listen='):
            if value != '--listen=stdio://':
                return False
        elif not value.startswith('-'):
            return False
        index += 1
    return True

def main(argv=None):
    values = list(sys.argv[1:] if argv is None else argv)
    try:
        split = values.index('--')
    except ValueError:
        sys.stderr.write('Codex stdio proxy requires a CLI argument separator\n')
        return 2
    parser = argparse.ArgumentParser(allow_abbrev=False)
    parser.add_argument('--real-codex', required=True)
    parser.add_argument('--desktop-app-pid', required=True, type=int)
    parser.add_argument('--registry-dir', required=True)
    args = parser.parse_args(values[:split])
    cli_args = values[split + 1:]
    try:
        executable = Path(args.real_codex)
        if not executable.is_absolute() or not executable.is_file() or args.desktop_app_pid <= 0:
            raise ProxyError('Invalid launcher parameters')
        if not uses_stdio_app_server(cli_args):
            return subprocess.call([str(executable), *cli_args])
        return Broker(str(executable), cli_args, args.desktop_app_pid, args.registry_dir).run()
    except KeyboardInterrupt:
        return 130
    except Exception:
        sys.stderr.write('Codex stdio proxy could not continue\n')
        return 1

def finish_process(code):
    """finish_process 只用于独立进程的最终出口，Broker.run 必须已完成清理。

    父应用退出时 stdin 可能仍被其他句柄持有；daemon reader 仍在等数据，
    CPython 析构 buffered stdin 会等待它的锁。Job、pipe、registry 由
    Broker.shutdown 显式处理后，直接退出自身，避免再次做阻塞的 I/O 析构。
    """
    try:
        sys.stderr.flush()
    except (OSError, ValueError):
        pass
    os._exit(code)

if __name__ == '__main__':
    result = main()
    values = sys.argv[1:]
    if '--' in values and uses_stdio_app_server(values[values.index('--') + 1:]):
        finish_process(result)
    raise SystemExit(result)
