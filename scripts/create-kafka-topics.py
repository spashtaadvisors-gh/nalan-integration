#!/usr/bin/env python3
"""Create the Kafka topics used by the services."""

from __future__ import annotations

import argparse
import asyncio
import os
import ssl
from collections.abc import Sequence
from pathlib import Path

from aiokafka.admin import AIOKafkaAdminClient, NewTopic
from aiokafka.errors import TopicAlreadyExistsError


MATCHING_RETRY_STATE_TOPIC = "delivery-matching-retry-state"
TOPICS: tuple[str, ...] = (
    "delivery-events",
    "partner.location.v1",
    MATCHING_RETRY_STATE_TOPIC,
)


def parse_args(argv: Sequence[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Create the service Kafka topics if they do not exist."
    )
    parser.add_argument(
        "--bootstrap-server",
        default=os.getenv("KAFKA_BOOTSTRAP_SERVERS", "localhost:9094"),
        help="Kafka bootstrap server (default: KAFKA_BOOTSTRAP_SERVERS or localhost:9094)",
    )
    parser.add_argument(
        "--partitions",
        type=int,
        default=3,
        help="Number of partitions for each topic (default: 3)",
    )
    parser.add_argument(
        "--replication-factor",
        type=int,
        default=1,
        help="Replication factor for each topic (default: 1)",
    )
    parser.add_argument(
        "--security-protocol",
        default=os.getenv("KAFKA_SECURITY_PROTOCOL", "SASL_SSL"),
        choices=("PLAINTEXT", "SSL", "SASL_PLAINTEXT", "SASL_SSL"),
        help="Kafka security protocol (default: KAFKA_SECURITY_PROTOCOL or SASL_SSL)",
    )
    parser.add_argument(
        "--sasl-mechanism",
        default=os.getenv("KAFKA_SASL_MECHANISM", "SCRAM-SHA-512"),
        help="SASL mechanism when using SASL (default: KAFKA_SASL_MECHANISM or SCRAM-SHA-512)",
    )
    parser.add_argument(
        "--sasl-username",
        default=os.getenv("KAFKA_ADMIN_SASL_USERNAME"),
        help="SASL username (default: KAFKA_ADMIN_SASL_USERNAME)",
    )
    parser.add_argument(
        "--sasl-password",
        default=os.getenv("KAFKA_ADMIN_SASL_PASSWORD"),
        help="SASL password (default: KAFKA_ADMIN_SASL_PASSWORD)",
    )
    parser.add_argument(
        "--ssl-cafile",
        default=os.getenv("KAFKA_SSL_CA_FILE"),
        help="CA certificate file for SSL connections (default: KAFKA_SSL_CA_FILE)",
    )
    hostname_verification = parser.add_mutually_exclusive_group()
    hostname_verification.add_argument(
        "--ssl-disable-hostname-verification",
        dest="ssl_disable_hostname_verification",
        action="store_true",
        default=True,
        help="Disable TLS hostname verification (default)",
    )
    hostname_verification.add_argument(
        "--ssl-enable-hostname-verification",
        dest="ssl_disable_hostname_verification",
        action="store_false",
        help="Enable TLS hostname verification",
    )
    args = parser.parse_args(argv)
    if args.partitions < 1:
        parser.error("--partitions must be at least 1")
    if args.replication_factor < 1:
        parser.error("--replication-factor must be at least 1")
    if args.security_protocol.startswith("SASL_") and (
        not args.sasl_username or not args.sasl_password
    ):
        parser.error("SASL connections require --sasl-username and --sasl-password")
    if args.security_protocol in {"SSL", "SASL_SSL"}:
        if not args.ssl_cafile:
            parser.error("SSL connections require --ssl-cafile or KAFKA_SSL_CA_FILE")
        if not Path(args.ssl_cafile).is_file():
            parser.error(
                f"CA certificate file does not exist or is not a file: {args.ssl_cafile!r}. "
                "Check --ssl-cafile or KAFKA_SSL_CA_FILE; relative paths are resolved "
                "from the current working directory."
            )
    return args


async def create_topics(args: argparse.Namespace) -> tuple[str, ...]:
    admin_options: dict[str, object] = {
        "bootstrap_servers": args.bootstrap_server,
        "security_protocol": args.security_protocol,
    }
    if args.security_protocol.startswith("SASL_"):
        admin_options.update(
            sasl_mechanism=args.sasl_mechanism,
            sasl_plain_username=args.sasl_username,
            sasl_plain_password=args.sasl_password,
        )
    if args.security_protocol in {"SSL", "SASL_SSL"}:
        if not args.ssl_cafile:
            raise ValueError("SSL connections require --ssl-cafile or KAFKA_SSL_CA_FILE")
        ssl_context = ssl.create_default_context(
            purpose=ssl.Purpose.SERVER_AUTH,
            cafile=args.ssl_cafile,
        )
        if args.ssl_disable_hostname_verification:
            ssl_context.check_hostname = False
        admin_options["ssl_context"] = ssl_context

    admin = AIOKafkaAdminClient(**admin_options)
    await admin.start()
    try:
        existing_topics = await admin.list_topics()
        missing_topics = [
            topic
            for topic in TOPICS
            if topic not in existing_topics
        ]
        if not missing_topics:
            return ()

        new_topics = [
            NewTopic(
                name=topic,
                num_partitions=1 if topic == MATCHING_RETRY_STATE_TOPIC else args.partitions,
                replication_factor=args.replication_factor,
                topic_configs={"cleanup.policy": "compact"}
                if topic == MATCHING_RETRY_STATE_TOPIC
                else None,
            )
            for topic in missing_topics
        ]
        try:
            await admin.create_topics(new_topics)
        except TopicAlreadyExistsError:
            # A concurrent initializer may have created one of the topics.
            existing_topics = await admin.list_topics()
            return tuple(topic for topic in missing_topics if topic not in existing_topics)
        return tuple(missing_topics)
    finally:
        await admin.close()


def main(argv: Sequence[str] | None = None) -> None:
    args = parse_args(argv)
    created_topics = asyncio.run(create_topics(args))
    if created_topics:
        print("Created Kafka topics:")
        for topic in created_topics:
            print(f"  {topic}")
    else:
        print("All Kafka topics already exist.")


if __name__ == "__main__":
    main()
