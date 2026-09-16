import pytest

from delivery_service.main import is_valid_transition, normalize_kafka_endpoint


@pytest.mark.parametrize(
    ("endpoint", "expected"),
    [
        ("https://kafka:9092", "kafka:9092"),
        ("http://broker.example:29092/", "broker.example:29092"),
        ("broker.example:9092", "broker.example:9092"),
    ],
)
def test_normalize_kafka_endpoint(endpoint, expected):
    assert normalize_kafka_endpoint(endpoint) == expected


def test_transition_rules():
    assert is_valid_transition("pending", "matching")
    assert is_valid_transition("assigned", "picked_up")
    assert not is_valid_transition("delivered", "cancelled")
    assert not is_valid_transition("pending", "delivered")
