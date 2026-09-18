#!/usr/bin/env python3
"""Create the Routerunner PostgreSQL role, database, and schema."""

from __future__ import annotations

import asyncio
import os
from pathlib import Path

import asyncpg


SCHEMA_FILE = Path(__file__).resolve().parent.parent / "Docker" / "postgres-init.sql"


def required_env(name: str) -> str:
    value = os.getenv(name)
    if not value:
        raise ValueError(f"{name} must be set")
    return value


def quote_identifier(value: str) -> str:
    return '"' + value.replace('"', '""') + '"'


def quote_literal(value: str) -> str:
    return "'" + value.replace("'", "''") + "'"


async def create_role_and_database(
    admin_connection: asyncpg.Connection,
    role_name: str,
    role_password: str,
    database_name: str,
) -> None:
    role_identifier = quote_identifier(role_name)
    database_identifier = quote_identifier(database_name)
    role_exists = await admin_connection.fetchval(
        "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname = $1)",
        role_name,
    )
    if not role_exists:
        await admin_connection.execute(
            f"CREATE ROLE {role_identifier} LOGIN PASSWORD {quote_literal(role_password)}"
        )
        print(f"Created PostgreSQL role: {role_name}")
    else:
        await admin_connection.execute(
            f"ALTER ROLE {role_identifier} LOGIN PASSWORD {quote_literal(role_password)}"
        )
        print(f"PostgreSQL role already exists; password updated: {role_name}")
    database_exists = await admin_connection.fetchval(
        "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)",
        database_name,
    )
    if not database_exists:
        await admin_connection.execute(
            f"CREATE DATABASE {database_identifier} OWNER {role_identifier}"
        )


async def main() -> None:
    database_name = required_env("DB_NAME")
    role_name = required_env("DB_ROLE_NAME")
    role_password = required_env("DB_ROLE_PASSWORD")
    host = os.getenv("PGHOST", "localhost")
    port = int(os.getenv("PGPORT", "5432"))
    admin_database = os.getenv("PGADMIN_DATABASE", "postgres")
    admin_user = os.getenv("PGADMIN_USER", os.getenv("POSTGRES_USER", "postgres"))
    admin_password = os.getenv("PGADMIN_PASSWORD", os.getenv("POSTGRES_PASSWORD"))
    admin_host = os.getenv("PGADMIN_HOST", host)
    admin_connection_options: dict[str, object] = {
        "user": admin_user,
        "database": admin_database,
    }
    if admin_password:
        admin_connection_options.update(
            host=admin_host,
            port=port,
            password=admin_password,
        )
    else:
        admin_connection_options["host"] = os.getenv(
            "PGADMIN_SOCKET", "/var/run/postgresql"
        )

    admin_connection = await asyncpg.connect(**admin_connection_options)
    try:
        await create_role_and_database(
            admin_connection,
            role_name,
            role_password,
            database_name,
        )
    finally:
        await admin_connection.close()

    schema = SCHEMA_FILE.read_text(encoding="utf-8")
    database_connection = await asyncpg.connect(
        host=host,
        port=port,
        user=role_name,
        password=role_password,
        database=database_name,
    )
    try:
        await database_connection.execute(schema)
    finally:
        await database_connection.close()

    print(f"PostgreSQL database and schema are ready: {database_name}")


if __name__ == "__main__":
    asyncio.run(main())
