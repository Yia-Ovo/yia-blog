"""Narrow ports shared by bridge collaborators; callbacks keep legacy wiring outside services."""
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Callable, Collection, Literal, Protocol
import queue
from bridge_protocol import BridgePolicy

JSON = dict[str, Any]
RuntimeField = Literal['last_sync', 'archive_catalog_supported', 'offline_history_supported',
                       'offline_history_ready', 'concurrent_jobs', 'chunked_attachments',
                       'active_jobs', 'deferred_threads']

class RPCPort(Protocol):
    events: queue.Queue[JSON]
    process: Any
    shared: bool
    approval_blocked: bool
    def call(self, method: str, params: JSON, timeout: float = 45, deadline: float | None = None) -> JSON: ...
    def close(self) -> None: ...

class HTTPPort(Protocol):
    def post(self, method: str, data: JSON | None = None, deadline: float | None = None) -> Any: ...
    def download_attachment(self, job_id: str, attachment: JSON, lease: str, deadline: float | None, **kwargs: Any) -> bytes: ...

class ExporterPort(Protocol):
    ALLOWED_NAMES: Collection[str]
    MAX_FILE: int
    def text_messages(self, thread: JSON, secrets: set[str]) -> list[JSON]: ...
    def thread_title(self, thread: JSON, secrets: set[str], summary: JSON | None = None) -> str: ...
    def utc_time(self, timestamp: Any) -> str: ...

class AttachmentPort(Protocol):
    MAX_FILE_BYTES: int
    AttachmentError: type[Exception]
    def prepare_inputs(self, *args: Any, **kwargs: Any) -> list[JSON]: ...

class ClockPort(Protocol):
    def monotonic(self) -> float: ...
    def time(self) -> float: ...
    def sleep(self, seconds: float) -> None: ...

@dataclass(frozen=True)
class RuntimePort:
    get: Callable[..., Any]
    set: Callable[[RuntimeField, Any], None]
    has: Callable[[RuntimeField], bool]

@dataclass(frozen=True)
class DataPorts:
    state: Callable[[], JSON]
    roots: Callable[[], dict[str, str]]
    secrets: Callable[[], set[str]]
    settings: Callable[[], JSON]
    state_path: Callable[[], Path]
    log_path: Callable[[], Path | None]
    runtime: RuntimePort

@dataclass(frozen=True)
class IOPorts:
    rpc: Callable[[], RPCPort]
    http: Callable[[], HTTPPort]

@dataclass(frozen=True)
class ModulePorts:
    exporter: Callable[[], ExporterPort]
    attachments: Callable[[], AttachmentPort]
    clock: Callable[[], ClockPort]


@dataclass(frozen=True)
class OfflineArchiveStoreHooks:
    offline_directory: Callable[..., Any]
    offline_job: Callable[..., Any]
    offline_link: Callable[..., Any]
    offline_timestamp: Callable[..., Any]
    read_offline_archive: Callable[..., Any]
    read_offline_bytes: Callable[..., Any]
    render_offline_archive: Callable[..., Any]


@dataclass(frozen=True)
class HistoryCheckpointsHooks:
    save: Callable[..., Any]


@dataclass(frozen=True)
class OfflineHistoryHooks:
    allowed_thread: Callable[..., Any]
    deadline_timeout: Callable[..., Any]
    merge_offline_archive: Callable[..., Any]
    offline_directory: Callable[..., Any]
    offline_job: Callable[..., Any]
    read_offline_archive: Callable[..., Any]


@dataclass(frozen=True)
class CatalogSyncHooks:
    check_history: Callable[..., Any]
    deadline_timeout: Callable[..., Any]
    hydrate: Callable[..., Any]
    reconnect: Callable[..., Any]
    save: Callable[..., Any]
    snapshot: Callable[..., Any]


@dataclass(frozen=True)
class ReceiptReporterHooks:
    interrupt_current: Callable[..., Any]


@dataclass(frozen=True)
class TurnSettlementHooks:
    allowed_thread: Callable[..., Any]
    report: Callable[..., Any]
    save: Callable[..., Any]
    sync: Callable[..., Any]


@dataclass(frozen=True)
class TaskExecutorHooks:
    allowed_thread: Callable[..., Any]
    bridge_log: Callable[..., Any]
    changed_history: Callable[..., Any]
    check_history: Callable[..., Any]
    finish_turn: Callable[..., Any]
    hydrate: Callable[..., Any]
    missing_deadline: Callable[..., Any]
    offline_context: Callable[..., Any]
    pull_offline_history: Callable[..., Any]
    recovery_deadline: Callable[..., Any]
    report: Callable[..., Any]
    save: Callable[..., Any]
    stop_expired: Callable[..., Any]
    watch_turn: Callable[..., Any]


@dataclass(frozen=True)
class TurnObserverHooks:
    allowed_thread: Callable[..., Any]
    changed_history: Callable[..., Any]
    check_history: Callable[..., Any]
    deadline_timeout: Callable[..., Any]
    finish_turn: Callable[..., Any]
    hydrate: Callable[..., Any]
    interrupt_current: Callable[..., Any]
    observe_turn: Callable[..., Any]
    report: Callable[..., Any]
    stop_expired: Callable[..., Any]
    sync: Callable[..., Any]


@dataclass(frozen=True)
class TaskSchedulerHooks:
    claim_scheduled: Callable[..., Any]
    execute: Callable[..., Any]
    interrupt_current: Callable[..., Any]
    observe_active_jobs: Callable[..., Any]
    pull_offline_history: Callable[..., Any]
    save: Callable[..., Any]
    sync: Callable[..., Any]


@dataclass(frozen=True)
class LegacySymbols:
    policy: Callable[[], BridgePolicy]
    exporter: Callable[[], Any]
    attachments: Callable[[], Any]
    clock: Callable[[], Any]
    Bridge: Callable[..., Any]
    HTTP: Callable[..., Any]
    HeartbeatKeeper: Callable[..., Any]
    RPC: Callable[..., Any]
    _is_rpc_dead: Callable[..., Any]
    allowed_thread: Callable[..., Any]
    atomic_json: Callable[..., Any]
    bridge_log: Callable[..., Any]
    deadline_timeout: Callable[..., Any]
    default_config: Callable[..., Any]
    hydrate: Callable[..., Any]
    merge_offline_archive: Callable[..., Any]
    offline_directory: Callable[..., Any]
    offline_job: Callable[..., Any]
    offline_link: Callable[..., Any]
    offline_timestamp: Callable[..., Any]
    protect: Callable[..., Any]
    read_offline_archive: Callable[..., Any]
    read_offline_bytes: Callable[..., Any]
    render_offline_archive: Callable[..., Any]
    snapshot: Callable[..., Any]
