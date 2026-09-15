from __future__ import annotations

import asyncio
import json
import logging
import ssl
import uuid
from contextlib import asynccontextmanager
from datetime import datetime, timezone
from typing import Any, AsyncIterator

from aiokafka import AIOKafkaConsumer, AIOKafkaProducer
from fastapi import FastAPI
from geoalchemy2 import Geography
from pydantic_settings import BaseSettings, SettingsConfigDict
from sqlalchemy import BigInteger, DateTime, String, Text, func, select, text
from sqlalchemy.dialects.postgresql import JSONB, UUID
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker, create_async_engine
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column

logger = logging.getLogger("delivery_service")


def normalize_kafka_endpoint(endpoint: str) -> str:
    value = endpoint.strip()
    for prefix in ("https://", "http://"):
        if value.lower().startswith(prefix):
            value = value[len(prefix) :]
            break
    return value.rstrip("/")


class Settings(BaseSettings):
    kafka_endpoint: str = "kafka:9092"
    kafka_consumer_topic: str = "delivery.requested.v1"
    kafka_consumer_group: str = "delivery-service"
    kafka_ssl_ca_file: str = "/run/secrets/kafka/ca.crt"
    kafka_sasl_username: str = "delivery-service"
    kafka_sasl_password: str

    database_url: str = "postgresql+asyncpg://appuser:routerunneruser@postgres:5432/routerunner"
    model_config = SettingsConfigDict(env_file=".env", extra="ignore", case_sensitive=False)


class Base(DeclarativeBase):
    pass


class Delivery(Base):
    __tablename__ = "deliveries"

    id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    customer_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), nullable=False)
    assigned_partner_id: Mapped[uuid.UUID | None] = mapped_column(UUID(as_uuid=True))
    status: Mapped[str] = mapped_column(String(32), nullable=False, default="pending")
    pickup_address: Mapped[str] = mapped_column(Text, nullable=False)
    pickup_location: Mapped[str] = mapped_column(Geography("POINT", srid=4326), nullable=False)
    dropoff_address: Mapped[str] = mapped_column(Text, nullable=False)
    dropoff_location: Mapped[str] = mapped_column(Geography("POINT", srid=4326), nullable=False)
    status_version: Mapped[int] = mapped_column(BigInteger, nullable=False, default=0)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now(), nullable=False)
    updated_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now(), nullable=False)


class OutboxEvent(Base):
    __tablename__ = "outbox_events"

    id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    aggregate_type: Mapped[str] = mapped_column(String(100), nullable=False)
    aggregate_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), nullable=False)
    event_type: Mapped[str] = mapped_column(String(200), nullable=False)
    payload: Mapped[dict[str, Any]] = mapped_column(JSONB, nullable=False)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now(), nullable=False)
    published_at: Mapped[datetime | None] = mapped_column(DateTime(timezone=True))


class ConsumedMessage(Base):
    __tablename__ = "consumed_messages"

    id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    topic: Mapped[str] = mapped_column(String(255), nullable=False)
    partition: Mapped[int] = mapped_column(nullable=False)
    offset: Mapped[int] = mapped_column(BigInteger, nullable=False)
    payload: Mapped[dict[str, Any]] = mapped_column(JSONB, nullable=False)
    received_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now(), nullable=False)


def create_kafka_ssl_context(settings: Settings) -> ssl.SSLContext:
    context = ssl.create_default_context(ssl.Purpose.SERVER_AUTH, cafile=settings.kafka_ssl_ca_file)
    return context


async def outbox_publisher(app: FastAPI) -> None:
    settings: Settings = app.state.settings
    session_factory: async_sessionmaker[AsyncSession] = app.state.session_factory
    ssl_context = create_kafka_ssl_context(settings)
    producer: AIOKafkaProducer | None = None
    try:
        while True:
            try:
                if producer is None:
                    producer = AIOKafkaProducer(
                        bootstrap_servers=normalize_kafka_endpoint(settings.kafka_endpoint),
                        security_protocol="SASL_SSL",
                        sasl_mechanism="SCRAM-SHA-512",
                        sasl_plain_username=settings.kafka_sasl_username,
                        sasl_plain_password=settings.kafka_sasl_password,
                        ssl_context=ssl_context,
                    )
                    await producer.start()
                async with session_factory() as session:
                    result = await session.execute(
                        select(OutboxEvent)
                        .where(OutboxEvent.published_at.is_(None))
                        .order_by(OutboxEvent.created_at, OutboxEvent.id)
                        .limit(100)
                    )
                    events = result.scalars().all()
                    for event in events:
                        await producer.send_and_wait(
                            event.event_type,
                            json.dumps(event.payload).encode(),
                            key=str(event.aggregate_id).encode(),
                        )
                        event.published_at = datetime.now(timezone.utc)
                    if events:
                        await session.commit()
                    else:
                        await asyncio.sleep(2)
            except asyncio.CancelledError:
                raise
            except Exception:
                logger.exception("outbox publisher error; retrying")
                if producer is not None:
                    await producer.stop()
                    producer = None
                await asyncio.sleep(5)

    finally:
        if producer is not None:
            await producer.stop()


async def kafka_consumer(app: FastAPI) -> None:
    settings: Settings = app.state.settings
    session_factory: async_sessionmaker[AsyncSession] = app.state.session_factory
    ssl_context = create_kafka_ssl_context(settings)
    consumer: AIOKafkaConsumer | None = None
    try:
        while True:
            try:
                if consumer is None:
                    consumer = AIOKafkaConsumer(
                        settings.kafka_consumer_topic,
                        bootstrap_servers=normalize_kafka_endpoint(settings.kafka_endpoint),
                        group_id=settings.kafka_consumer_group,
                        security_protocol="SASL_SSL",
                        sasl_mechanism="SCRAM-SHA-512",
                        sasl_plain_username=settings.kafka_sasl_username,
                        sasl_plain_password=settings.kafka_sasl_password,
                        ssl_context=ssl_context,
                        enable_auto_commit=False,
                        auto_offset_reset="earliest",
                    )
                    await consumer.start()
                    logger.info(
                        "Kafka consumer started topic=%s group=%s",
                        settings.kafka_consumer_topic,
                        settings.kafka_consumer_group,
                    )

                message = await consumer.getone()
                try:
                    payload = json.loads(message.value.decode("utf-8"))
                    event_id = uuid.UUID(str(payload["event_id"]))
                except (UnicodeDecodeError, json.JSONDecodeError, KeyError, TypeError, ValueError) as exc:
                    logger.error(
                        "Skipping invalid Kafka message topic=%s partition=%s offset=%s: %s",
                        message.topic,
                        message.partition,
                        message.offset,
                        exc,
                    )
                    await consumer.commit()
                    continue

                async with session_factory() as session:
                    async with session.begin():
                        existing = await session.scalar(
                            select(ConsumedMessage.id).where(ConsumedMessage.id == event_id)
                        )
                        if existing is None:
                            session.add(
                                ConsumedMessage(
                                    id=event_id,
                                    topic=message.topic,
                                    partition=message.partition,
                                    offset=message.offset,
                                    payload=payload,
                                )
                            )
                            logger.info(
                                "Persisted Kafka message event_id=%s topic=%s partition=%s offset=%s",
                                event_id,
                                message.topic,
                                message.partition,
                                message.offset,
                            )
                        else:
                            logger.info("Kafka message already processed event_id=%s", event_id)
                await consumer.commit()
            except asyncio.CancelledError:
                raise
            except Exception:
                logger.exception("Kafka consumer error; reconnecting")
                if consumer is not None:
                    await consumer.stop()
                    consumer = None
                await asyncio.sleep(5)
    finally:
        if consumer is not None:
            await consumer.stop()


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncIterator[None]:
    settings = Settings()
    engine = create_async_engine(settings.database_url, pool_pre_ping=True)
    session_factory = async_sessionmaker(engine, expire_on_commit=False)
    async with engine.begin() as connection:
        await connection.execute(text("CREATE EXTENSION IF NOT EXISTS postgis"))
        await connection.run_sync(Base.metadata.create_all)
    app.state.settings = settings
    app.state.engine = engine
    app.state.session_factory = session_factory
    publisher_task = asyncio.create_task(outbox_publisher(app))
    consumer_task = asyncio.create_task(kafka_consumer(app))
    try:
        yield
    finally:
        publisher_task.cancel()
        consumer_task.cancel()
        await asyncio.gather(publisher_task, consumer_task, return_exceptions=True)
        await engine.dispose()


app = FastAPI(title="Delivery Service", version="1.0.0", lifespan=lifespan)


@app.get("/health")
async def health() -> dict[str, str]:
    return {"status": "ok"}
