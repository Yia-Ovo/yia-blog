"""The stdio/named-pipe transport collaborator; routing stays in the loop."""
from multiprocessing import connection
import queue
import threading
from typing import Any, Callable, Protocol
from stdio_protocol import DESKTOP

class BrokerIOPort(Protocol):
    stop: threading.Event
    wake: threading.Event
    controls: queue.Queue
    incoming: dict
    outputs: dict
    connections: dict
    registry: Any
    listener: Any
    connection_lock: Any
    slots: Any
    connection_sequence: int
    exit_code: int

    def _thread(self, target: Callable, *args: Any) -> None: ...
    def _control(self, kind: str, client: str, value: Any = None) -> None: ...
    def _post(self, client: str, frame: bytes) -> bool: ...
    def _serve(self, client: str, pipe: Any) -> None: ...
    @property
    def router(self) -> Any: ...


class BrokerIO:
    """Transport threads only exchange frames/control events with the loop port."""
    def __init__(self, port: BrokerIOPort, close_pipe: Callable, frame_bytes: Callable[[], int], auth_timeout: Callable[[], float]):
        self.port = port
        self._close_pipe = close_pipe
        self._frame_bytes = frame_bytes
        self._auth_timeout = auth_timeout

    def control(self, kind, client, value=None):
        port = self.port
        while not port.stop.is_set():
            try:
                port.controls.put((kind, client, value), timeout=0.1)
                port.wake.set()
                return
            except queue.Full:
                continue

    def post(self, client, frame):
        port = self.port
        source = client if client in (DESKTOP, 'backend') else 'bridge'
        if not port.incoming[source].put((client, frame), len(frame), block=source != 'bridge', stop=port.stop):
            return False
        port.wake.set()
        return True

    def read_stdio(self, client, stream):
        port = self.port
        try:
            while not port.stop.is_set():
                line = stream.readline()
                if not line:
                    break
                frame = line.rstrip(b'\r\n')
                if not line.endswith(b'\n') or not port._post(client, frame):
                    break
        except Exception:
            pass
        finally:
            if client == DESKTOP:
                port.stop.set()
                port.wake.set()
            elif not port.stop.is_set():
                port.exit_code = 1
                port.stop.set()
                port.wake.set()

    def write_stdio(self, client, stream):
        port = self.port
        try:
            while not port.stop.is_set():
                frame = port.outputs[client].get()
                if frame is None:
                    return
                stream.write(frame + b'\n')
                stream.flush()
        except Exception:
            port.stop.set()
            port.wake.set()

    def accept(self):
        port = self.port
        while not port.stop.is_set():
            try:
                pipe = port.listener.accept()
            except Exception:
                if not port.stop.is_set():
                    port.stop.set()
                return
            if not port.slots.acquire(blocking=False):
                self._close_pipe(pipe)
                continue
            port.connection_sequence += 1
            client = 'bridge-' + str(port.connection_sequence)
            with port.connection_lock:
                port.connections[client] = pipe
            port._thread(port._serve, client, pipe)

    def serve(self, client, pipe):
        port = self.port
        authenticated = threading.Event()
        def expire():
            if not authenticated.is_set():
                self._close_pipe(pipe)
        timer = threading.Timer(self._auth_timeout(), expire)
        timer.daemon = True
        timer.start()
        try:
            connection.deliver_challenge(pipe, port.registry.authkey)
            connection.answer_challenge(pipe, port.registry.authkey)
            authenticated.set()
            timer.cancel()
            port._control('connect', client, pipe)
            while not port.stop.is_set():
                frame = pipe.recv_bytes(self._frame_bytes())
                if not frame or len(frame) > self._frame_bytes() or not port._post(client, frame):
                    break
        except Exception:
            pass
        finally:
            timer.cancel()
            self._close_pipe(pipe)
            port._control('disconnect', client)
            with port.connection_lock:
                port.connections.pop(client, None)
            port.slots.release()

    def write_pipe(self, client, pipe, output):
        port = self.port
        try:
            while not port.stop.is_set():
                frame = output.get()
                if frame is None:
                    return
                pipe.send_bytes(frame)
        except Exception:
            port._control('disconnect', client)

    def disconnect(self, client):
        port = self.port
        output = port.outputs.pop(client, None)
        if output is not None:
            output.close()
        with port.connection_lock:
            pipe = port.connections.get(client)
        if pipe is not None:
            self._close_pipe(pipe)
        return port.router.disconnect(client, defer_cleanup=True)
