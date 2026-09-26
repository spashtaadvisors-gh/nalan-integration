from __future__ import annotations

import asyncio
import json
import logging
import ssl
import uuid
from datetime import datetime, timezone
from typing import Any

from aiokafka import AIOKafkaConsumer, AIOKafkaProducer
import httpx
from geoalchemy2 import Geography
from geoalchemy2.elements import WKTElement
from pydantic_settings import BaseSettings, SettingsConfigDict
from sqlalchemy import BigInteger, CheckConstraint, DateTime, Numeric, String, Text, func, select, text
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
    kafka_consumer_topic: str = "delivery.offer.created.v1"
    kafka_consumer_group: str = "delivery-service"
    kafka_ssl_ca_file: str = "/run/secrets/kafka/ca.crt"
    kafka_delivery_service_username: str = "delivery-service"
    kafka_delivery_service_password: str
    geocoder_url: str = "https://nominatim.openstreetmap.org/search"
    geocoder_user_agent: str = "routerunner-delivery-service/1.0"

    database_url: str = "postgresql+asyncpg://appuser:routerunner@postgres:5432/routerunner"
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
    weight_in_lb: Mapped[float] = mapped_column(nullable=False, default=0)
    delivery_fee: Mapped[float] = mapped_column(Numeric(10, 2), nullable=False, default=0)
    special_instructions: Mapped[str] = mapped_column(Text, nullable=False, default="")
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


async def geocode_address(
    client: httpx.AsyncClient,
    settings: Settings,
    address: str,
) -> tuple[float, float]:
    response = await client.get(
        settings.geocoder_url,
        params={"q": address, "format": "jsonv2", "limit": 1},
        headers={"User-Agent": settings.geocoder_user_agent},
    )
    response.raise_for_status()
    results = response.json()
    if not results:
        raise ValueError(f"address could not be geocoded: {address}")
    try:
        return float(results[0]["lat"]), float(results[0]["lon"])
    except (KeyError, TypeError, ValueError) as exc:
        raise ValueError(f"geocoder returned an invalid result for: {address}") from exc


async def persist_delivery_offer(
    session: AsyncSession,
    settings: Settings,
    payload: dict[str, Any],
) -> None:
    try:
        delivery_id = uuid.UUID(str(payload["delivery_id"]))
        customer_id = uuid.UUID(str(payload["customer_id"]))
        pickup_address = str(payload["pickup_address"]).strip()
        dropoff_address = str(payload["dropoff_address"]).strip()
    except (KeyError, TypeError, ValueError) as exc:
        raise ValueError("delivery offer is missing valid delivery identifiers or addresses") from exc
    if not pickup_address or not dropoff_address:
        raise ValueError("delivery offer addresses must not be empty")

    async with httpx.AsyncClient(timeout=10) as client:
        pickup_latitude, pickup_longitude = await geocode_address(client, settings, pickup_address)
        dropoff_latitude, dropoff_longitude = await geocode_address(client, settings, dropoff_address)

    event_id = uuid.uuid4()
    event_payload = {
        "event_id": str(event_id),
        "delivery_id": str(delivery_id),
        "occurred_at": datetime.now(timezone.utc).isoformat(),
        "version": 0,
        "customer_id": str(customer_id),
        "status": "pending",
        "pickup_address": pickup_address,
        "pickup_location": {"latitude": pickup_latitude, "longitude": pickup_longitude},
        "dropoff_address": dropoff_address,
        "dropoff_location": {"latitude": dropoff_latitude, "longitude": dropoff_longitude},
        "weight_in_lb": float(payload.get("weight_in_lb", 0)),
        "delivery_fee": float(payload.get("delivery_fee", 0)),
        "special_instructions": str(payload.get("special_instructions", "")),
    }
    delivery = Delivery(
        id=delivery_id,
        customer_id=customer_id,
        status="pending",
        pickup_address=pickup_address,
        pickup_location=WKTElement(
            f"POINT({pickup_longitude} {pickup_latitude})",
            srid=4326,
        ),
        dropoff_address=dropoff_address,
        dropoff_location=WKTElement(
            f"POINT({dropoff_longitude} {dropoff_latitude})",
            srid=4326,
        ),
        weight_in_lb=event_payload["weight_in_lb"],
        delivery_fee=event_payload["delivery_fee"],
        special_instructions=event_payload["special_instructions"],
        status_version=0,
    )
    event = OutboxEvent(
        id=event_id,
        aggregate_type="delivery",
        aggregate_id=delivery_id,
        event_type="delivery.requested.v1",
        payload=event_payload,
    )
    session.add(delivery)
    session.add(event)


async def outbox_publisher(
    settings: Settings,
    session_factory: async_sessionmaker[AsyncSession],
) -> None:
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
                        sasl_plain_username=settings.kafka_delivery_service_username,
                        sasl_plain_password=settings.kafka_delivery_service_password,
                        ssl_context=ssl_context,
                    )
                    await producer.start()
                async with session_factory() as session:
                    result = await session.execute(
                        select(OutboxEvent)
                        .where(
                            OutboxEvent.published_at.is_(None),
                            OutboxEvent.event_type == "delivery.requested.v1",
                        )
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


async def kafka_consumer(
    settings: Settings,
    session_factory: async_sessionmaker[AsyncSession],
) -> None:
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
                        sasl_plain_username=settings.kafka_delivery_service_username,
                        sasl_plain_password=settings.kafka_delivery_service_password,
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

                try:
                    delivery_id = uuid.UUID(str(payload["delivery_id"]))
                    uuid.UUID(str(payload["customer_id"]))
                    if not str(payload["pickup_address"]).strip() or not str(payload["dropoff_address"]).strip():
                        raise ValueError("empty delivery address")
                except (KeyError, TypeError, ValueError) as exc:
                    logger.error(
                        "Skipping invalid delivery offer event_id=%s: %s",
                        event_id,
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
                            delivery_exists = await session.scalar(
                                select(Delivery.id).where(Delivery.id == delivery_id)
                            )
                            if delivery_exists is None:
                                await persist_delivery_offer(session, settings, payload)
                            session.add(
                                ConsumedMessage(
                                    id=event_id,
                                    topic=message.topic,
                                    partition=message.partition,
                                    offset=message.offset,
                                    payload=payload,
                                )
                            )
                            if delivery_exists is None:
                                logger.info(
                                    "Persisted delivery=%s from event_id=%s",
                                    delivery_id,
                                    event_id,
                                )
                            else:
                                logger.info("Delivery already persisted delivery=%s", delivery_id)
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


async def worker() -> None:
    settings = Settings()
    engine = create_async_engine(settings.database_url, pool_pre_ping=True)
    session_factory = async_sessionmaker(engine, expire_on_commit=False)
    async with engine.begin() as connection:
        await connection.execute(text("CREATE EXTENSION IF NOT EXISTS postgis"))
        await connection.run_sync(Base.metadata.create_all)
    publisher_task = asyncio.create_task(outbox_publisher(settings, session_factory))
    consumer_task = asyncio.create_task(kafka_consumer(settings, session_factory))
    try:
        await asyncio.gather(publisher_task, consumer_task)
    finally:
        publisher_task.cancel()
        consumer_task.cancel()
        await asyncio.gather(publisher_task, consumer_task, return_exceptions=True)
        await engine.dispose()


if __name__ == "__main__":
    logging.basicConfig(level=logging.INFO)
    asyncio.run(worker())
