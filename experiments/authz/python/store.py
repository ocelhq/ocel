import os
from dataclasses import dataclass, field
from datetime import datetime
from pathlib import Path
from typing import Any

import psycopg
from sqlalchemy import ARRAY, DateTime, Text, create_engine, func, or_, select, text
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column, sessionmaker


class Row(DeclarativeBase):
    type_annotation_map = {str: Text, list[str]: ARRAY(Text), datetime: DateTime(timezone=True)}

    def fields(self) -> dict[str, Any]:
        return {column.key: getattr(self, column.key) for column in self.__table__.columns}


class Person(Row):
    __tablename__ = "people"
    id: Mapped[str] = mapped_column(primary_key=True)
    company_id: Mapped[str]
    role: Mapped[str]


class Team(Row):
    __tablename__ = "teams"
    id: Mapped[str] = mapped_column(primary_key=True)
    company_id: Mapped[str]


class TeamMember(Row):
    __tablename__ = "team_members"
    team_id: Mapped[str] = mapped_column(primary_key=True)
    person_id: Mapped[str] = mapped_column(primary_key=True)


class Folder(Row):
    __tablename__ = "folders"
    id: Mapped[str] = mapped_column(primary_key=True)
    company_id: Mapped[str]
    parent_id: Mapped[str | None]
    owner_id: Mapped[str]


class Doc(Row):
    __tablename__ = "docs"
    id: Mapped[str] = mapped_column(primary_key=True)
    company_id: Mapped[str]
    folder_id: Mapped[str]
    author_id: Mapped[str]
    title: Mapped[str]
    status: Mapped[str] = mapped_column(default="draft")
    locked: Mapped[bool] = mapped_column(default=False)


class Comment(Row):
    __tablename__ = "comments"
    id: Mapped[str] = mapped_column(primary_key=True)
    doc_id: Mapped[str]
    author_id: Mapped[str]
    body: Mapped[str]


class Share(Row):
    __tablename__ = "shares"
    thing: Mapped[str] = mapped_column(primary_key=True)
    who: Mapped[str] = mapped_column(primary_key=True)
    role: Mapped[str]
    expires_at: Mapped[datetime | None]


class Role(Row):
    __tablename__ = "roles"
    id: Mapped[str] = mapped_column(primary_key=True)
    company_id: Mapped[str]
    actions: Mapped[list[str]]


class RoleMember(Row):
    __tablename__ = "role_members"
    role_id: Mapped[str] = mapped_column(primary_key=True)
    person_id: Mapped[str] = mapped_column(primary_key=True)


SERVER = os.environ.get("POSTGRES", "postgres://postgres:postgres@127.0.0.1:55450")
NAME = f"authz_python_{os.environ['TOOL']}"
SQL = Path(__file__).parent.parent / "app"

with psycopg.connect(f"{SERVER}/postgres", autocommit=True) as admin:
    if not admin.execute("select 1 from pg_database where datname = %s", [NAME]).fetchone():
        admin.execute(f"create database {NAME}")

engine = create_engine(f"{SERVER}/{NAME}".replace("postgres://", "postgresql+psycopg://"))
session = sessionmaker(engine, expire_on_commit=False)


def reset() -> None:
    with psycopg.connect(f"{SERVER}/{NAME}") as connection:
        for name in ("schema", "seed"):
            connection.execute((SQL / f"{name}.sql").read_text())


def get[T: Row](table: type[T], *key: str) -> T | None:
    with session() as db:
        return db.get(table, key)


def save[T: Row](row: T) -> T:
    with session() as db:
        saved = db.merge(row)
        db.commit()
        return saved


def delete(row: Row) -> None:
    with session() as db:
        db.delete(row)
        db.commit()


def everything() -> list[Row]:
    """Every row, for tools that keep their own copy."""
    tables = [Person, Team, TeamMember, Folder, Doc, Comment, Share, Role, RoleMember]
    with session() as db:
        return [row for table in tables for row in db.scalars(select(table))]


@dataclass
class Facts:
    id: str
    company_id: str
    role: str
    actions: list[str] = field(default_factory=list)
    """Doc actions from roles the company made."""
    owns: list[str] = field(default_factory=list)
    """Folders, with every folder inside them."""
    edits_folders: list[str] = field(default_factory=list)
    views_folders: list[str] = field(default_factory=list)
    edits_docs: list[str] = field(default_factory=list)
    views_docs: list[str] = field(default_factory=list)


FACTS = text("""
    with recursive held as (
      select thing, role from shares
      where (who = 'person:' || :id
          or who in (select 'team:' || team_id from team_members where person_id = :id))
        and (expires_at is null or expires_at > now())
    ), tree as (
      select id, 'owner' as role from folders where owner_id = :id
      union
      select substr(thing, 8), role from held where thing like 'folder:%'
      union
      select folders.id, tree.role from folders join tree on folders.parent_id = tree.id
    )
    select 'folder' as kind, role, array_agg(id) as ids from tree group by role
    union all
    select 'doc', role, array_agg(substr(thing, 5)) from held where thing like 'doc:%' group by role
    union all
    select 'actions', '', array_agg(distinct action)
    from role_members join roles on roles.id = role_id, unnest(actions) as action
    where person_id = :id
""")


def facts(id: str) -> Facts | None:
    """What someone holds, for tools that don't store it.

    Teams, nesting and end dates are worked out here.
    """
    with session() as db:
        me = db.get(Person, id)
        if not me:
            return None
        ids = {(kind, role): ids or [] for kind, role, ids in db.execute(FACTS, {"id": id})}
    return Facts(
        **me.fields(),
        actions=ids.get(("actions", ""), []),
        owns=ids.get(("folder", "owner"), []),
        edits_folders=ids.get(("folder", "editor"), []),
        views_folders=ids.get(("folder", "viewer"), []),
        edits_docs=ids.get(("doc", "editor"), []),
        views_docs=ids.get(("doc", "viewer"), []),
    )


@dataclass
class Held:
    teams: list[str]
    shares: list[Share]
    owns: list[Folder]
    roles: list[Role]


def held(id: str) -> Held:
    """What someone was given, as the rows say it.

    Nesting is left to the tool, end dates are not.
    """
    with session() as db:
        teams = list(db.scalars(select(TeamMember.team_id).where(TeamMember.person_id == id)))
        who = [f"person:{id}", *(f"team:{team}" for team in teams)]
        current = or_(Share.expires_at.is_(None), Share.expires_at > func.now())
        mine = select(RoleMember.role_id).where(RoleMember.person_id == id)
        return Held(
            teams=teams,
            shares=list(db.scalars(select(Share).where(Share.who.in_(who), current))),
            owns=list(db.scalars(select(Folder).where(Folder.owner_id == id))),
            roles=list(db.scalars(select(Role).where(Role.id.in_(mine)))),
        )


def in_company[T: Row](table: type[T], company_id: str) -> list[T]:
    with session() as db:
        return list(db.scalars(select(table).where(table.company_id == company_id)))


def camel(values: dict[str, Any]) -> dict[str, Any]:
    """The shared policies name fields the way the TypeScript app does."""

    def rename(key: str) -> str:
        first, *rest = key.split("_")
        return first + "".join(word.title() for word in rest)

    return {rename(key): value for key, value in values.items()}
