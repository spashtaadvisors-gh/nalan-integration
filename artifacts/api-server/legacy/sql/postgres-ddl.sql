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
    -- The application uses the string ID; the UUID alias keeps the Go
    -- delivery and matching services on the same account identity.
    id VARCHAR(36) PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id UUID GENERATED ALWAYS AS (id::uuid) STORED UNIQUE,
    full_name VARCHAR(200),
    phone VARCHAR(30) UNIQUE,
    phone_number VARCHAR(30) GENERATED ALWAYS AS (phone) STORED UNIQUE,
    email VARCHAR(255) UNIQUE,
    first_name VARCHAR(255),
    last_name VARCHAR(255),
    profile_image_url VARCHAR(255),
    created_at TIMESTAMPTZ DEFAULT now(),
    updated_at TIMESTAMPTZ DEFAULT now()
);

CREATE TABLE sessions (
    sid VARCHAR PRIMARY KEY,
    sess JSONB NOT NULL,
    expire TIMESTAMP NOT NULL
);

CREATE INDEX idx_session_expire ON sessions(expire);

CREATE TABLE otp_codes (
    id SERIAL PRIMARY KEY,
    target VARCHAR NOT NULL,
    code VARCHAR(6) NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('phone', 'email')),
    user_id VARCHAR,
    expires_at TIMESTAMP NOT NULL,
    used_at TIMESTAMP
);

CREATE TABLE profiles (
    id SERIAL PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id),
    role TEXT NOT NULL DEFAULT 'customer'
        CHECK (role IN ('customer', 'driver', 'admin')),
    current_lat DOUBLE PRECISION,
    current_lng DOUBLE PRECISION,
    is_available BOOLEAN NOT NULL DEFAULT FALSE,
    display_name TEXT,
    phone TEXT,
    default_address TEXT,
    default_address_lat DOUBLE PRECISION,
    default_address_lng DOUBLE PRECISION,
    service_radius_km DOUBLE PRECISION,
    max_weight_kg DOUBLE PRECISION,
    allow_role_switching BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE INDEX idx_profiles_user ON profiles(user_id);

CREATE TABLE trusted_mobile_devices (
    id VARCHAR(36) PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    secret_hash VARCHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ
);

CREATE INDEX trusted_mobile_devices_user_active_idx
    ON trusted_mobile_devices(user_id, revoked_at);

CREATE TABLE mobile_sessions (
    id VARCHAR(36) PRIMARY KEY DEFAULT gen_random_uuid()::text,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id VARCHAR(36) NOT NULL REFERENCES trusted_mobile_devices(id) ON DELETE CASCADE,
    token_hash VARCHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE INDEX mobile_sessions_token_active_idx
    ON mobile_sessions(token_hash, expires_at, revoked_at);

CREATE INDEX mobile_sessions_user_idx ON mobile_sessions(user_id);

CREATE TABLE IF NOT EXISTS mobile_auth_challenges (
    id VARCHAR(36) PRIMARY KEY,
    phone VARCHAR(32) NOT NULL,
    device_hash VARCHAR(64) NOT NULL,
    code_hash VARCHAR(64) NOT NULL,
    request_ip INET NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_phone_created_idx
    ON mobile_auth_challenges(phone, created_at DESC);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_ip_created_idx
    ON mobile_auth_challenges(request_ip, created_at DESC);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_created_idx
    ON mobile_auth_challenges(created_at);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_active_lookup_idx
    ON mobile_auth_challenges(phone, device_hash, created_at DESC)
    WHERE used_at IS NULL;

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

-- Both delivery APIs share this table. `id` and its text-based fields serve
-- the application schema; `delivery_id` and UUID-based fields serve the
-- Go delivery/matching services.
CREATE TABLE deliveries (
    id SERIAL PRIMARY KEY,
    delivery_id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    customer_id VARCHAR(36) REFERENCES users(id),
    driver_id VARCHAR(36) REFERENCES users(id),
    pickup_address TEXT,
    pickup_lat DOUBLE PRECISION,
    pickup_lng DOUBLE PRECISION,
    dropoff_address TEXT,
    dropoff_lat DOUBLE PRECISION,
    dropoff_lng DOUBLE PRECISION,
    weight_in_lb DOUBLE PRECISION NOT NULL DEFAULT 0,
    delivery_fee NUMERIC(10,2) NOT NULL DEFAULT 0,
    special_instructions TEXT NOT NULL DEFAULT '',
    description TEXT,
    price INTEGER,
    weight_kg DOUBLE PRECISION,
    notes TEXT,
    customer_user_id UUID REFERENCES users(user_id),
    partner_user_id UUID REFERENCES delivery_partners(user_id),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending', 'assigned', 'picked_up', 'delivered',
        'REQUESTED', 'MATCHING', 'ASSIGNED', 'PICKED_UP',
        'DELIVERED', 'CANCELLED', 'FAILED'
    )),
    pickup_contact_name VARCHAR(200),
    pickup_contact_phone VARCHAR(30),
    pickup_line1 VARCHAR(255),
    pickup_line2 VARCHAR(255),
    pickup_city VARCHAR(100),
    pickup_state VARCHAR(100),
    pickup_postal_code VARCHAR(20),
    pickup_country VARCHAR(100),
    pickup_latitude NUMERIC(10,7),
    pickup_longitude NUMERIC(10,7),
    dropoff_contact_name VARCHAR(200),
    dropoff_contact_phone VARCHAR(30),
    dropoff_line1 VARCHAR(255),
    dropoff_line2 VARCHAR(255),
    dropoff_city VARCHAR(100),
    dropoff_state VARCHAR(100),
    dropoff_postal_code VARCHAR(20),
    dropoff_country VARCHAR(100),
    dropoff_latitude NUMERIC(10,7),
    dropoff_longitude NUMERIC(10,7),
    estimated_fee NUMERIC(10,2),
    actual_fee NUMERIC(10,2),
    requested_at TIMESTAMPTZ,
    assigned_at TIMESTAMPTZ,
    picked_up_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (customer_id IS NOT NULL OR customer_user_id IS NOT NULL),
    CHECK (
        customer_id IS NULL OR (
            pickup_address IS NOT NULL AND pickup_lat IS NOT NULL AND pickup_lng IS NOT NULL
            AND dropoff_address IS NOT NULL AND dropoff_lat IS NOT NULL AND dropoff_lng IS NOT NULL
            AND description IS NOT NULL AND price IS NOT NULL
        )
    ),
    CHECK (
        customer_user_id IS NULL OR (
            pickup_contact_name IS NOT NULL AND pickup_contact_phone IS NOT NULL
            AND pickup_line1 IS NOT NULL AND pickup_city IS NOT NULL AND pickup_country IS NOT NULL
            AND pickup_latitude IS NOT NULL AND pickup_longitude IS NOT NULL
            AND dropoff_contact_name IS NOT NULL AND dropoff_contact_phone IS NOT NULL
            AND dropoff_line1 IS NOT NULL AND dropoff_city IS NOT NULL AND dropoff_country IS NOT NULL
            AND dropoff_latitude IS NOT NULL AND dropoff_longitude IS NOT NULL
            AND requested_at IS NOT NULL
        )
    )
);

CREATE INDEX idx_deliveries_customer ON deliveries(customer_user_id);
CREATE INDEX idx_deliveries_partner ON deliveries(partner_user_id);
CREATE INDEX idx_deliveries_customer_history ON deliveries(customer_user_id, created_at DESC, delivery_id DESC);
CREATE INDEX idx_deliveries_partner_history ON deliveries(partner_user_id, created_at DESC, delivery_id DESC);
CREATE INDEX idx_deliveries_customer_active ON deliveries(customer_user_id, created_at DESC, delivery_id DESC)
    WHERE lower(status) NOT IN ('delivered', 'cancelled', 'failed');
CREATE INDEX idx_deliveries_partner_active ON deliveries(partner_user_id, created_at DESC, delivery_id DESC)
    WHERE lower(status) NOT IN ('delivered', 'cancelled', 'failed');
CREATE INDEX idx_deliveries_status ON deliveries(status);
CREATE INDEX idx_deliveries_requested_at ON deliveries(requested_at);
CREATE INDEX idx_deliveries_app_customer ON deliveries(customer_id);
CREATE INDEX idx_deliveries_app_driver ON deliveries(driver_id);

CREATE TABLE delivery_offers (
    offer_id UUID PRIMARY KEY,
    delivery_id UUID NOT NULL REFERENCES deliveries(delivery_id),
    partner_user_id UUID NOT NULL REFERENCES delivery_partners(user_id),
    status offer_status NOT NULL,
    offered_at TIMESTAMPTZ NOT NULL,
    responded_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX idx_delivery_offers_delivery ON delivery_offers(delivery_id);
CREATE INDEX idx_delivery_offers_partner ON delivery_offers(partner_user_id);
CREATE INDEX idx_delivery_offers_status ON delivery_offers(status);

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
