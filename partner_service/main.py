"""Consume partner location events and persist their latest locations."""

from __future__ import annotations

import asyncio
import json
import logging
import math
import ssl
import uuid
from datetime import datetime, timezone
from typing import Any

import h3
from aiokafka import AIOKafkaConsumer
from aiokafka.structs import TopicPartition
from geoalchemy2 import Geography
from geoalchemy2.elements import WKTElement
from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict
from sqlalchemy import BigInteger, DateTime, String, func
from sqlalchemy.dialects.postgresql import UUID, insert
from sqlalchemy.ext.asyncio import AsyncSession, async_sessionmaker, create_async_engine
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column

logger = logging.getLogger("partner_service")


class Settings(BaseSettings):
    kafka_endpoint: str = "kafka:9092"
    kafka_consumer_topic: str = "partner.location.v1"
    kafka_consumer_group: str = "partner-service"
    kafka_ssl_ca_file: str = "/run/secrets/kafka/ca.crt"
    kafka_partner_service_username: str = "partner-service"
    kafka_partner_service_password: str
    database_url: str
    h3_resolution: int = Field(default=7, ge=0, le=15)

    model_config = SettingsConfigDict(env_file=".env", extra="ignore", case_sensitive=False)


class Base(DeclarativeBase):
    pass


class DeliveryPartnerLocation(Base):
    __tablename__ = "delivery_partner_locations"

    partner_id: Mapped[uuid.UUID] = mapped_column(UUID(as_uuid=True), primary_key=True)
    location: Mapped[str] = mapped_column(Geography("POINT", srid=4326), nullable=False)
    h3_cell: Mapped[str] = mapped_column(String(32), nullable=False)
    captured_at: Mapped[datetime] = mapped_column(DateTime(timezone=True), nullable=False)
    sequence: Mapped[int] = mapped_column(BigInteger, nullable=False)
    is_available: Mapped[bool] = mapped_column(nullable=False, default=False)
    updated_at: Mapped[datetime] = mapped_column(
        DateTime(timezone=True), server_default=func.now(), nullable=False
    )


def parse_location_event(payload: dict[str, Any], h3_resolution: int) -> dict[str, Any]:
    """Validate the event fields and prepare values for the location upsert."""
    try:
        partner_id = uuid.UUID(str(payload["partner_id"]))
        raw_latitude = payload["latitude"]
        raw_longitude = payload["longitude"]
        if isinstance(raw_latitude, bool) or isinstance(raw_longitude, bool):
            raise ValueError("latitude and longitude must be numbers")
        latitude = float(raw_latitude)
        longitude = float(raw_longitude)
        captured_at_value = payload["captured_at"]
        is_available = payload["is_available"]
    except (KeyError, OverflowError, TypeError, ValueError) as exc:
        raise ValueError(f"invalid partner location event: {exc}") from exc

    if not math.isfinite(latitude) or not -90 <= latitude <= 90:
        raise ValueError("latitude must be a finite number between -90 and 90")
    if not math.isfinite(longitude) or not -180 <= longitude <= 180:
        raise ValueError("longitude must be a finite number between -180 and 180")
    if not isinstance(captured_at_value, str):
        raise ValueError("captured_at must be an ISO 8601 timestamp")
    try:
        captured_at = datetime.fromisoformat(captured_at_value.replace("Z", "+00:00"))
    except ValueError as exc:
        raise ValueError("captured_at must be an ISO 8601 timestamp") from exc
    if captured_at.tzinfo is None or captured_at.utcoffset() is None:
        raise ValueError("captured_at must include a timezone")
    if not isinstance(is_available, bool):
        raise ValueError("is_available must be a boolean")

    captured_at = captured_at.astimezone(timezone.utc)
    elapsed = captured_at - datetime(1970, 1, 1, tzinfo=timezone.utc)
    return {
        "partner_id": partner_id,
        "latitude": latitude,
        "longitude": longitude,
        "h3_cell": h3.latlng_to_cell(latitude, longitude, h3_resolution),
        "captured_at": captured_at,
        "sequence": elapsed.days * 86_400_000_000
        + elapsed.seconds * 1_000_000
        + elapsed.microseconds,
        "is_available": is_available,
    }


def create_kafka_ssl_context(ca_file: str) -> ssl.SSLContext:
    return ssl.create_default_context(cafile=ca_file)


async def persist_location(
    session_factory: async_sessionmaker[AsyncSession],
    location: dict[str, Any],
) -> None:
    statement = insert(DeliveryPartnerLocation).values(
        partner_id=location["partner_id"],
        location=WKTElement(
            f"POINT({location['longitude']} {location['latitude']})",
            srid=4326,
        ),
        h3_cell=location["h3_cell"],
        captured_at=location["captured_at"],
        sequence=location["sequence"],
        is_available=location["is_available"],
    )
    statement = statement.on_conflict_do_update(
        index_elements=[DeliveryPartnerLocation.partner_id],
        set_={
            "location": statement.excluded.location,
            "h3_cell": statement.excluded.h3_cell,
            "captured_at": statement.excluded.captured_at,
            "sequence": statement.excluded.sequence,
            "is_available": statement.excluded.is_available,
            "updated_at": func.now(),
        },
        where=DeliveryPartnerLocation.captured_at <= statement.excluded.captured_at,
    )
    async with session_factory() as session:
        async with session.begin():
            await session.execute(statement)


async def commit_message(
    consumer: AIOKafkaConsumer,
    topic: str,
    partition: int,
    offset: int,
) -> None:
    await consumer.commit({TopicPartition(topic, partition): offset + 1})


async def partner_location_consumer(
    settings: Settings,
    session_factory: async_sessionmaker[AsyncSession],
) -> None:
    consumer: AIOKafkaConsumer | None = None
    try:
        while True:
            try:
                if consumer is None:
                    consumer = AIOKafkaConsumer(
                        settings.kafka_consumer_topic,
                        bootstrap_servers=settings.kafka_endpoint,
                        group_id=settings.kafka_consumer_group,
                        enable_auto_commit=False,
                        auto_offset_reset="earliest",
                        security_protocol="SASL_SSL",
                        sasl_mechanism="SCRAM-SHA-512",
                        sasl_plain_username=settings.kafka_partner_service_username,
                        sasl_plain_password=settings.kafka_partner_service_password,
                        ssl_context=create_kafka_ssl_context(settings.kafka_ssl_ca_file),
                    )
                    await consumer.start()
                    logger.info(
                        "Kafka partner location consumer started topic=%s group=%s",
                        settings.kafka_consumer_topic,
                        settings.kafka_consumer_group,
                    )

                message = await consumer.getone()
                try:
                    payload = json.loads(message.value.decode("utf-8"))
                    if not isinstance(payload, dict):
                        raise ValueError("event must be a JSON object")
                    location = parse_location_event(payload, settings.h3_resolution)
                except (UnicodeDecodeError, json.JSONDecodeError, TypeError, ValueError) as exc:
                    logger.error(
                        "Skipping invalid partner location event topic=%s partition=%s offset=%s: %s",
                        message.topic,
                        message.partition,
                        message.offset,
                        exc,
                    )
                    await commit_message(
                        consumer, message.topic, message.partition, message.offset
                    )
                    continue

                await persist_location(session_factory, location)
                await commit_message(
                    consumer, message.topic, message.partition, message.offset
                )
                logger.debug(
                    "Persisted partner location partner_id=%s captured_at=%s h3_cell=%s",
                    location["partner_id"],
                    location["captured_at"].isoformat(),
                    location["h3_cell"],
                )
            except asyncio.CancelledError:
                raise
            except Exception:
                logger.exception("Partner location consumer failed; reconnecting")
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
    try:
        await partner_location_consumer(settings, session_factory)
    finally:
        await engine.dispose()


if __name__ == "__main__":
    logging.basicConfig(level=logging.INFO)
    asyncio.run(worker())
