"""Match delivery requests with nearby delivery partners."""

from __future__ import annotations

import asyncio
import json
import logging
import math
import ssl
import uuid
from datetime import datetime, timedelta, timezone
from typing import Any

from aiokafka import AIOKafkaConsumer, AIOKafkaProducer
from geoalchemy2 import Geography
import httpx
import h3
from pydantic_settings import BaseSettings, SettingsConfigDict
from sqlalchemy import BigInteger, CheckConstraint, DateTime, String, func, select, text
from sqlalchemy.dialects.postgresql import JSONB, UUID
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker, create_async_engine
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column

logger = logging.getLogger("matching_service")


class Settings(BaseSettings):
    kafka_endpoint: str = "kafka:9092"
    kafka_consumer_topic: str = "delivery.requested.v1"
    kafka_consumer_group: str = "delivery-matching"
    kafka_ssl_ca_file: str = "/run/secrets/kafka/ca.crt"
    kafka_sasl_username: str = "matching-service"
    kafka_sasl_password: str
    database_url: str = "postgresql+asyncpg://appuser:routerunner@postgres:5432/routerunner"
    geocoder_url: str = "https://nominatim.openstreetmap.org/search"
    geocoder_user_agent: str = "routerunner-matching-service/1.0"
    model_config = SettingsConfigDict(env_file=".env", extra="ignore", case_sensitive=False)
    h3_resolution: int = 9
    h3_search_k: int = 8


class Base(DeclarativeBase):
    pass


class Customer(Base):
    __tablename__ = "customers"

    customer_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    home_address: Mapped[str] = mapped_column(String(500), nullable=False)
    is_delivery_partner: Mapped[bool] = mapped_column(nullable=False)


class DeliveryPartnerDeliveryNotification(Base):
    __tablename__ = "deliery_partner_delivery_notifications"
    __table_args__ = (CheckConstraint(
        "status IN ('notified', 'accepted', 'rejected')",
        name="deliery_partner_delivery_notifications_status_check",
    ),)

    delivery_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    delivery_partner_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    status: Mapped[str] = mapped_column(String(16), nullable=False)
    created_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now(), nullable=False)
    updated_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), server_default=func.now(), nullable=False)


class DeliveryPartnerLocation(Base):
    __tablename__ = "delivery_partner_locations"

    partner_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    location: Mapped[str] = mapped_column(Geography("POINT", srid=4326), nullable=False)
    h3_cell: Mapped[str] = mapped_column(String(32), nullable=False)
    accuracy_m: Mapped[float | None] = mapped_column(nullable=True)
    captured_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), nullable=False)
    sequence: Mapped[int] = mapped_column(BigInteger, nullable=False)
    is_available: Mapped[bool] = mapped_column(nullable=False, default=False)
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


def normalize_kafka_endpoint(endpoint: str) -> str:
    value = endpoint.strip()
    for prefix in ("https://", "http://"):
        if value.lower().startswith(prefix):
            value = value[len(prefix):]
            break
    return value.rstrip("/")


def create_kafka_ssl_context(settings: Settings) -> ssl.SSLContext:
    return ssl.create_default_context(ssl.Purpose.SERVER_AUTH, cafile=settings.kafka_ssl_ca_file)


def kafka_options(settings: Settings, ssl_context: ssl.SSLContext) -> dict[str, Any]:
    return {
        "bootstrap_servers": normalize_kafka_endpoint(settings.kafka_endpoint),
        "security_protocol": "SASL_SSL",
        "sasl_mechanism": "SCRAM-SHA-512",
        "sasl_plain_username": settings.kafka_sasl_username,
        "sasl_plain_password": settings.kafka_sasl_password,
        "ssl_context": ssl_context,
    }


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


def distance_meters(
    first_latitude: float,
    first_longitude: float,
    second_latitude: float,
    second_longitude: float,
) -> float:
    earth_radius_m = 6_371_000
    latitude_delta = math.radians(second_latitude - first_latitude)
    longitude_delta = math.radians(second_longitude - first_longitude)
    first_latitude_radians = math.radians(first_latitude)
    second_latitude_radians = math.radians(second_latitude)
    haversine = (
        math.sin(latitude_delta / 2) ** 2
        + math.cos(first_latitude_radians)
        * math.cos(second_latitude_radians)
        * math.sin(longitude_delta / 2) ** 2
    )
    return 2 * earth_radius_m * math.asin(math.sqrt(haversine))


async def outbox_publisher(settings: Settings, session_factory: async_sessionmaker[AsyncSession]) -> None:
    producer: AIOKafkaProducer | None = None
    try:
        while True:
            try:
                if producer is None:
                    producer = AIOKafkaProducer(**kafka_options(settings, create_kafka_ssl_context(settings)))
                    await producer.start()
                async with session_factory() as session:
                    result = await session.execute(
                        select(OutboxEvent)
                        .where(
                            OutboxEvent.published_at.is_(None),
                            OutboxEvent.event_type == "delivery.partner_notifications.v1",
                        )
                        .order_by(OutboxEvent.created_at, OutboxEvent.id)
                        .limit(100)
                    )
                    events = result.scalars().all()
                    for event in events:
                        await producer.send_and_wait(
                            event.event_type, json.dumps(event.payload).encode(),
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


async def matching_consumer(settings: Settings, session_factory: async_sessionmaker[AsyncSession]) -> None:
    consumer: AIOKafkaConsumer | None = None
    try:
        while True:
            try:
                if consumer is None:
                    consumer = AIOKafkaConsumer(
                        settings.kafka_consumer_topic,
                        group_id=settings.kafka_consumer_group,
                        enable_auto_commit=False,
                        auto_offset_reset="earliest",
                        **kafka_options(settings, create_kafka_ssl_context(settings)),
                    )
                    await consumer.start()
                    logger.info("Kafka matching consumer started topic=%s group=%s",
                                settings.kafka_consumer_topic, settings.kafka_consumer_group)
                message = await consumer.getone()
                try:
                    payload = json.loads(message.value.decode("utf-8"))
                    event_id = uuid.UUID(str(payload["event_id"]))
                    delivery_id = uuid.UUID(str(payload["delivery_id"]))
                    customer_id = uuid.UUID(str(payload["customer_id"]))
                    pickup = payload["pickup_location"]
                    latitude, longitude = float(pickup["latitude"]), float(pickup["longitude"])
                    if not -90 <= latitude <= 90 or not -180 <= longitude <= 180:
                        raise ValueError("pickup coordinates are out of range")
                    pickup_cell = h3.latlng_to_cell(latitude, longitude, settings.h3_resolution)
                    candidate_cells = h3.grid_disk(pickup_cell, settings.h3_search_k)
                except (UnicodeDecodeError, json.JSONDecodeError, KeyError, TypeError, ValueError) as exc:
                    logger.error("Skipping invalid delivery request: %s", exc)
                    await consumer.commit()
                    continue

                async with session_factory() as session:
                    async with session.begin():
                        processed = await session.scalar(select(ConsumedMessage.id).where(
                            ConsumedMessage.id == event_id, ConsumedMessage.topic == message.topic))
                        if processed is not None:
                            await consumer.commit()
                            continue
                        requestor_home_address = await session.scalar(
                            select(Customer.home_address).where(Customer.customer_id == customer_id)
                        )
                        if not requestor_home_address:
                            raise ValueError(f"customer not found: {payload['customer_id']}")
                        point = func.ST_SetSRID(func.ST_MakePoint(longitude, latitude), 4326)
                        distance = func.ST_Distance(
                            DeliveryPartnerLocation.location,
                            point.cast(Geography("POINT", srid=4326)),
                        ).label("distance_m")
                        result = await session.execute(
                            select(
                                DeliveryPartnerLocation.partner_id,
                                distance,
                            )
                            .where(
                                DeliveryPartnerLocation.h3_cell.in_(candidate_cells),
                                DeliveryPartnerLocation.is_available.is_(True),
                                DeliveryPartnerLocation.captured_at >= datetime.now(timezone.utc) - timedelta(minutes=5),
                                func.ST_DWithin(
                                    DeliveryPartnerLocation.location,
                                    point.cast(Geography("POINT", srid=4326)), 1609.344,
                                ),
                            ).order_by(distance)
                        )
                        candidates = result.all()
                        candidate_partner_ids = [partner_id for partner_id, _ in candidates]
                        partner_addresses = {}
                        if candidate_partner_ids:
                            partner_result = await session.execute(
                                select(Customer.customer_id, Customer.home_address)
                                .where(
                                    Customer.customer_id.in_(candidate_partner_ids),
                                    Customer.is_delivery_partner.is_(True),
                                )
                            )
                            partner_addresses = dict(partner_result.all())
                        async with httpx.AsyncClient(timeout=10) as client:
                            requestor_latitude, requestor_longitude = await geocode_address(
                                client,
                                settings,
                                requestor_home_address,
                            )
                            matched = []
                            for partner_id, distance_m in candidates:
                                partner_home_address = partner_addresses.get(partner_id)
                                if not partner_home_address:
                                    continue
                                partner_latitude, partner_longitude = await geocode_address(
                                    client,
                                    settings,
                                    partner_home_address,
                                )
                                home_distance_m = distance_meters(
                                    requestor_latitude,
                                    requestor_longitude,
                                    partner_latitude,
                                    partner_longitude,
                                )
                                if home_distance_m <= 3218.688:
                                    matched.append((partner_id, distance_m, home_distance_m))
                        for partner_id, distance_m, home_distance_m in matched:
                            session.merge(DeliveryPartnerDeliveryNotification(
                                delivery_id=delivery_id, delivery_partner_id=partner_id, status="notified"))
                            session.add(OutboxEvent(
                                id=uuid.uuid4(),
                                aggregate_type="delivery_partner_delivery_notification",
                                aggregate_id=delivery_id,
                                event_type="delivery.partner_notifications.v1",
                                payload={
                                    "event_id": str(uuid.uuid4()), "delivery_id": str(delivery_id),
                                    "delivery_partner_id": str(partner_id), "status": "notified",
                                    "distance_m": float(distance_m),
                                    "home_distance_m": home_distance_m,
                                    "occurred_at": datetime.now(timezone.utc).isoformat(), "version": 0,
                                },
                            ))
                        session.add(ConsumedMessage(
                            id=event_id, topic=message.topic, partition=message.partition,
                            offset=message.offset, payload=payload,
                        ))
                await consumer.commit()
                logger.info("Matched delivery=%s with %s available partners", delivery_id, len(matched))
            except asyncio.CancelledError:
                raise
            except Exception:
                logger.exception("matching consumer error; reconnecting")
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
    tasks = [asyncio.create_task(outbox_publisher(settings, session_factory)),
             asyncio.create_task(matching_consumer(settings, session_factory))]
    try:
        await asyncio.gather(*tasks)
    finally:
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)
        await engine.dispose()


if __name__ == "__main__":
    logging.basicConfig(level=logging.INFO)
    asyncio.run(worker())
