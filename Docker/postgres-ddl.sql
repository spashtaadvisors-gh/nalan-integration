CREATE TYPE delivery_status AS ENUM (
    'REQUESTED',
    'MATCHING',
    'ASSIGNED',
    'PICKED_UP',
    'DELIVERED',
    'CANCELLED',
    'FAILED'
);

CREATE TYPE partner_status AS ENUM (
    'ACTIVE',
    'OFFLINE',
    'SUSPENDED'
);

CREATE TYPE offer_status AS ENUM (
    'SENT',
    'ACCEPTED',
    'REJECTED',
    'EXPIRED',
    'CANCELLED'
);

CREATE TYPE payment_status AS ENUM (
    'PENDING',
    'AUTHORIZED',
    'CAPTURED',
    'FAILED',
    'REFUNDED'
);

CREATE TYPE vehicle_type AS ENUM (
    'BICYCLE',
    'MOTORCYCLE',
    'CAR',
    'VAN'
);

CREATE TABLE users (
    user_id UUID PRIMARY KEY,
    full_name VARCHAR(200) NOT NULL,
    phone_number VARCHAR(30) NOT NULL UNIQUE,
    email VARCHAR(255) UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_addresses (
    address_id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(user_id),
    label VARCHAR(50),
    line1 VARCHAR(255) NOT NULL,
    line2 VARCHAR(255),
    city VARCHAR(100) NOT NULL,
    state VARCHAR(100),
    postal_code VARCHAR(20),
    country VARCHAR(100) NOT NULL,
    latitude NUMERIC(10,7) NOT NULL,
    longitude NUMERIC(10,7) NOT NULL,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_user_addresses_user ON user_addresses(user_id);

CREATE TABLE delivery_partners (
    user_id UUID PRIMARY KEY REFERENCES users(user_id),
    vehicle_type vehicle_type NOT NULL,
    status partner_status NOT NULL,
    rating NUMERIC(3,2),
    total_completed_deliveries BIGINT NOT NULL DEFAULT 0,
    approved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE deliveries (
    delivery_id UUID PRIMARY KEY,
    customer_user_id UUID NOT NULL REFERENCES users(user_id),
    partner_user_id UUID REFERENCES delivery_partners(user_id),
    status delivery_status NOT NULL,
    pickup_contact_name VARCHAR(200) NOT NULL,
    pickup_contact_phone VARCHAR(30) NOT NULL,
    pickup_line1 VARCHAR(255) NOT NULL,
    pickup_line2 VARCHAR(255),
    pickup_city VARCHAR(100) NOT NULL,
    pickup_state VARCHAR(100),
    pickup_postal_code VARCHAR(20),
    pickup_country VARCHAR(100) NOT NULL,
    pickup_latitude NUMERIC(10,7) NOT NULL,
    pickup_longitude NUMERIC(10,7) NOT NULL,
    dropoff_contact_name VARCHAR(200) NOT NULL,
    dropoff_contact_phone VARCHAR(30) NOT NULL,
    dropoff_line1 VARCHAR(255) NOT NULL,
    dropoff_line2 VARCHAR(255),
    dropoff_city VARCHAR(100) NOT NULL,
    dropoff_state VARCHAR(100),
    dropoff_postal_code VARCHAR(20),
    dropoff_country VARCHAR(100) NOT NULL,
    dropoff_latitude NUMERIC(10,7) NOT NULL,
    dropoff_longitude NUMERIC(10,7) NOT NULL,
    estimated_fee NUMERIC(10,2),
    actual_fee NUMERIC(10,2),
    requested_at TIMESTAMPTZ NOT NULL,
    assigned_at TIMESTAMPTZ,
    picked_up_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_deliveries_customer ON deliveries(customer_user_id);

CREATE INDEX idx_deliveries_partner ON deliveries(partner_user_id);

CREATE INDEX idx_deliveries_status ON deliveries(status);

CREATE INDEX idx_deliveries_requested_at ON deliveries(requested_at);

CREATE TABLE delivery_offers (
    offer_id UUID PRIMARY KEY,
    delivery_id UUID NOT NULL REFERENCES deliveries(delivery_id),
    partner_user_id UUID NOT NULL REFERENCES delivery_partners(user_id),
    status offer_status NOT NULL,
    offered_at TIMESTAMPTZ NOT NULL,
    responded_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_delivery_offers_delivery
    ON delivery_offers(delivery_id);

CREATE INDEX idx_delivery_offers_partner
    ON delivery_offers(partner_user_id);

CREATE INDEX idx_delivery_offers_status
    ON delivery_offers(status);

CREATE UNIQUE INDEX idx_delivery_offers_delivery_partner
    ON delivery_offers(delivery_id, partner_user_id);

CREATE TABLE payments (
    payment_id UUID PRIMARY KEY,
    delivery_id UUID NOT NULL UNIQUE REFERENCES deliveries(delivery_id),
    customer_user_id UUID NOT NULL REFERENCES users(user_id),
    amount NUMERIC(10,2) NOT NULL,
    status payment_status NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE outbox_events (
    event_id UUID PRIMARY KEY,
    aggregate_type VARCHAR(50) NOT NULL,
    aggregate_id UUID NOT NULL,
    event_type VARCHAR(100) NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published BOOLEAN NOT NULL DEFAULT FALSE,
    published_at TIMESTAMPTZ
);

CREATE INDEX idx_outbox_unpublished
    ON outbox_events(published, created_at);

CREATE INDEX idx_outbox_aggregate
    ON outbox_events(aggregate_type, aggregate_id);

CREATE TABLE delivery_event_audit (
    event_id UUID PRIMARY KEY,
    delivery_id UUID NOT NULL REFERENCES deliveries(delivery_id),
    event_type VARCHAR(100) NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);