"""Outer compatibility wiring; services receive narrow ports rather than the facade."""
from bridge_ports import DataPorts, IOPorts, ModulePorts, RuntimePort, LegacySymbols
from bridge_storage import BridgeJournal
from bridge_archive import OfflineArchiveStore
from bridge_history import HistoryCheckpoints, OfflineHistory, CatalogSync
from bridge_execution import ReceiptReporter, TurnSettlement, TaskExecutor
from bridge_observation import TurnObserver
from bridge_scheduler import TaskScheduler
from bridge_ports import OfflineArchiveStoreHooks, HistoryCheckpointsHooks, OfflineHistoryHooks, CatalogSyncHooks, ReceiptReporterHooks, TurnSettlementHooks, TaskExecutorHooks, TurnObserverHooks, TaskSchedulerHooks

class BridgeWiring:
    def __init__(self, facade, symbols: LegacySymbols):
        self.facade = facade
        self.symbols = symbols

    def data(self) -> DataPorts:
        return DataPorts(
            state=lambda: self.facade.state,
            roots=lambda: self.facade.roots,
            secrets=lambda: self.facade.secrets,
            settings=lambda: self.facade.settings,
            state_path=lambda: self.facade.state_path,
            log_path=lambda: self.facade.log_path,
            runtime=RuntimePort(
                get=lambda name, *default: getattr(self.facade, name, *default),
                set=lambda name, value: setattr(self.facade, name, value),
                has=lambda name: hasattr(self.facade, name),
            ),
        )

    def io(self) -> IOPorts:
        return IOPorts(rpc=lambda: self.facade.rpc, http=lambda: self.facade.http)

    def modules(self) -> ModulePorts:
        return ModulePorts(self.symbols.exporter, self.symbols.attachments, self.symbols.clock)

    def journal(self) -> BridgeJournal:
        return BridgeJournal(lambda: self.facade.state_path, lambda: self.facade.state, self.symbols.atomic_json)

    def OfflineArchiveStore(self) -> OfflineArchiveStore:
        return OfflineArchiveStore(
            modules=self.modules(),
            policy=self.symbols.policy,
            hooks=OfflineArchiveStoreHooks(
                offline_directory=lambda *args, **kwargs: self.symbols.offline_directory(*args, **kwargs),
                offline_job=lambda *args, **kwargs: self.symbols.offline_job(*args, **kwargs),
                offline_link=lambda *args, **kwargs: self.symbols.offline_link(*args, **kwargs),
                offline_timestamp=lambda *args, **kwargs: self.symbols.offline_timestamp(*args, **kwargs),
                read_offline_archive=lambda *args, **kwargs: self.symbols.read_offline_archive(*args, **kwargs),
                read_offline_bytes=lambda *args, **kwargs: self.symbols.read_offline_bytes(*args, **kwargs),
                render_offline_archive=lambda *args, **kwargs: self.symbols.render_offline_archive(*args, **kwargs),
            ),
        )

    def HistoryCheckpoints(self) -> HistoryCheckpoints:
        return HistoryCheckpoints(
            data=self.data(),
            hooks=HistoryCheckpointsHooks(
                save=lambda *args, **kwargs: self.facade.save(*args, **kwargs),
            ),
        )

    def OfflineHistory(self) -> OfflineHistory:
        return OfflineHistory(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            policy=self.symbols.policy,
            hooks=OfflineHistoryHooks(
                allowed_thread=lambda *args, **kwargs: self.symbols.allowed_thread(*args, **kwargs),
                deadline_timeout=lambda *args, **kwargs: self.symbols.deadline_timeout(*args, **kwargs),
                merge_offline_archive=lambda *args, **kwargs: self.symbols.merge_offline_archive(*args, **kwargs),
                offline_directory=lambda *args, **kwargs: self.symbols.offline_directory(*args, **kwargs),
                offline_job=lambda *args, **kwargs: self.symbols.offline_job(*args, **kwargs),
                read_offline_archive=lambda *args, **kwargs: self.symbols.read_offline_archive(*args, **kwargs),
            ),
        )

    def CatalogSync(self) -> CatalogSync:
        return CatalogSync(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            hooks=CatalogSyncHooks(
                check_history=lambda *args, **kwargs: self.facade.check_history(*args, **kwargs),
                deadline_timeout=lambda *args, **kwargs: self.symbols.deadline_timeout(*args, **kwargs),
                hydrate=lambda *args, **kwargs: self.symbols.hydrate(*args, **kwargs),
                reconnect=lambda *args, **kwargs: self.facade.reconnect(*args, **kwargs),
                save=lambda *args, **kwargs: self.facade.save(*args, **kwargs),
                snapshot=lambda *args, **kwargs: self.symbols.snapshot(*args, **kwargs),
            ),
        )

    def ReceiptReporter(self) -> ReceiptReporter:
        return ReceiptReporter(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            policy=self.symbols.policy,
            hooks=ReceiptReporterHooks(
                interrupt_current=lambda *args, **kwargs: self.facade.interrupt_current(*args, **kwargs),
            ),
        )

    def TurnSettlement(self) -> TurnSettlement:
        return TurnSettlement(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            hooks=TurnSettlementHooks(
                allowed_thread=lambda *args, **kwargs: self.symbols.allowed_thread(*args, **kwargs),
                report=lambda *args, **kwargs: self.facade.report(*args, **kwargs),
                save=lambda *args, **kwargs: self.facade.save(*args, **kwargs),
                sync=lambda *args, **kwargs: self.facade.sync(*args, **kwargs),
            ),
        )

    def TaskExecutor(self) -> TaskExecutor:
        return TaskExecutor(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            policy=self.symbols.policy,
            hooks=TaskExecutorHooks(
                allowed_thread=lambda *args, **kwargs: self.symbols.allowed_thread(*args, **kwargs),
                bridge_log=lambda *args, **kwargs: self.symbols.bridge_log(*args, **kwargs),
                changed_history=lambda *args, **kwargs: self.facade.changed_history(*args, **kwargs),
                check_history=lambda *args, **kwargs: self.facade.check_history(*args, **kwargs),
                finish_turn=lambda *args, **kwargs: self.facade.finish_turn(*args, **kwargs),
                hydrate=lambda *args, **kwargs: self.symbols.hydrate(*args, **kwargs),
                missing_deadline=lambda *args, **kwargs: self.facade.missing_deadline(*args, **kwargs),
                offline_context=lambda *args, **kwargs: self.facade.offline_context(*args, **kwargs),
                pull_offline_history=lambda *args, **kwargs: self.facade.pull_offline_history(*args, **kwargs),
                recovery_deadline=lambda *args, **kwargs: self.facade.recovery_deadline(*args, **kwargs),
                report=lambda *args, **kwargs: self.facade.report(*args, **kwargs),
                save=lambda *args, **kwargs: self.facade.save(*args, **kwargs),
                stop_expired=lambda *args, **kwargs: self.facade.stop_expired(*args, **kwargs),
                watch_turn=lambda *args, **kwargs: self.facade.watch_turn(*args, **kwargs),
            ),
        )

    def TurnObserver(self) -> TurnObserver:
        return TurnObserver(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            policy=self.symbols.policy,
            hooks=TurnObserverHooks(
                allowed_thread=lambda *args, **kwargs: self.symbols.allowed_thread(*args, **kwargs),
                changed_history=lambda *args, **kwargs: self.facade.changed_history(*args, **kwargs),
                check_history=lambda *args, **kwargs: self.facade.check_history(*args, **kwargs),
                deadline_timeout=lambda *args, **kwargs: self.symbols.deadline_timeout(*args, **kwargs),
                finish_turn=lambda *args, **kwargs: self.facade.finish_turn(*args, **kwargs),
                hydrate=lambda *args, **kwargs: self.symbols.hydrate(*args, **kwargs),
                interrupt_current=lambda *args, **kwargs: self.facade.interrupt_current(*args, **kwargs),
                observe_turn=lambda *args, **kwargs: self.facade.observe_turn(*args, **kwargs),
                report=lambda *args, **kwargs: self.facade.report(*args, **kwargs),
                stop_expired=lambda *args, **kwargs: self.facade.stop_expired(*args, **kwargs),
                sync=lambda *args, **kwargs: self.facade.sync(*args, **kwargs),
            ),
        )

    def TaskScheduler(self) -> TaskScheduler:
        return TaskScheduler(
            data=self.data(),
            io=self.io(),
            modules=self.modules(),
            policy=self.symbols.policy,
            hooks=TaskSchedulerHooks(
                claim_scheduled=lambda *args, **kwargs: self.facade.claim_scheduled(*args, **kwargs),
                execute=lambda *args, **kwargs: self.facade.execute(*args, **kwargs),
                interrupt_current=lambda *args, **kwargs: self.facade.interrupt_current(*args, **kwargs),
                observe_active_jobs=lambda *args, **kwargs: self.facade.observe_active_jobs(*args, **kwargs),
                pull_offline_history=lambda *args, **kwargs: self.facade.pull_offline_history(*args, **kwargs),
                save=lambda *args, **kwargs: self.facade.save(*args, **kwargs),
                sync=lambda *args, **kwargs: self.facade.sync(*args, **kwargs),
            ),
        )
