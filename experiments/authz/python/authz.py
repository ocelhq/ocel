from dataclasses import dataclass
from typing import Literal, Protocol

from store import Row

DocAction = Literal["view", "edit", "delete", "publish", "share", "lock"]
Action = DocAction | Literal["add", "manage"]
DOC_ACTIONS: list[DocAction] = ["view", "edit", "delete", "publish", "share", "lock"]


@dataclass(frozen=True)
class Who:
    """A person, or an agent acting for them that may only do what `only` lists."""

    id: str
    only: list[str] | None = None

    def agent_can(self, action: str) -> bool:
        return self.only is None or action in self.only


@dataclass(frozen=True)
class Thing:
    type: Literal["doc", "folder", "comment", "company"]
    id: str

    def __str__(self) -> str:
        return f"{self.type}:{self.id}"


class Authz(Protocol):
    """Everything the app asks of an authorization tool. One file in tools/ per tool."""

    def start(self) -> None:
        """The app has started, or its data was reset."""

    def can(self, who: Who, action: Action, thing: Thing) -> bool: ...

    def allowed(self, who: Who, doc: str) -> list[DocAction]:
        """Which buttons to show on a doc."""
        ...

    def docs(self, who: Who) -> list[str]:
        """The docs someone can see."""
        ...

    def people(self, doc: str) -> list[str]:
        """The people who can see a doc."""
        ...

    def changed(self, before: Row | None, after: Row | None) -> None:
        """The app changed a row. Only tools that keep their own copy of the data need to know."""
