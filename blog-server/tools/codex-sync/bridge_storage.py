"""Bridge checkpoint persistence port; the JSON shape is unchanged."""
from pathlib import Path
from typing import Any, Callable

class BridgeJournal:
    def __init__(self, path: Callable[[], Path], state: Callable[[], dict[str, Any]], write: Callable[..., None]):
        self.path = path
        self.state = state
        self.write = write

    def save(self) -> None:
        self.write(self.path(), self.state())
