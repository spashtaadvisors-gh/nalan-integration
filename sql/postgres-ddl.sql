CREATE TABLE IF NOT EXISTS Isessions (
    sid VARCHAR PRIMARY KEY,
    sess JSONB NOT NULL,
    expire TIMESTAMP NOT NULL
);

CREATE INDEX idx_session_expire ON Isessions(expire);

CREATE TABLE IF NOT EXISTS delivery_partners (
    user_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    full_name VARCHAR(200),
    phone VARCHAR(30) UNIQUE,
    phone_number VARCHAR(30) GENERATED ALWAYS AS (phone) STORED UNIQUE,
    email VARCHAR(255) UNIQUE,
    first_name VARCHAR(255),
    last_name VARCHAR(255),
    profile_image_url VARCHAR(255),
    rating NUMERIC(3,2),
    total_completed_deliveries BIGINT NOT NULL DEFAULT 0,
    address_label VARCHAR(50),
    address_line1 VARCHAR(255),
    address_line2 VARCHAR(255),
    address_city VARCHAR(100),
    address_state VARCHAR(100),
    address_postal_code VARCHAR(20),
    address_country VARCHAR(100),
    address_latitude NUMERIC(10,7),
    address_longitude NUMERIC(10,7),
    approved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS otp_codes (
    id SERIAL PRIMARY KEY,
    target VARCHAR NOT NULL,
    code VARCHAR(6) NOT NULL,
    type TEXT NOT NULL CHECK (type IN ('phone', 'email')),
    partner_user_id UUID REFERENCES delivery_partners(user_id),
    expires_at TIMESTAMP NOT NULL,
    used_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS delivery_state_partners (
    state_code VARCHAR(100) PRIMARY KEY
        CHECK (state_code = UPPER(BTRIM(state_code)) AND BTRIM(state_code) <> ''),
    partner_user_id UUID NOT NULL REFERENCES delivery_partners(user_id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Customer IDs are external references; partner IDs reference delivery partner accounts.
CREATE TABLE IF NOT EXISTS deliveries (
    id SERIAL PRIMARY KEY,
    delivery_id UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    freshmart_order_id int NOT NULL,
    freshmart_order_number VARCHAR(100) NOT NULL,
    driver_id UUID REFERENCES delivery_partners(user_id),
    freshmart_customer_id UUID,
    pickup_warehouse_id INTEGER NOT NULL,
    special_instructions TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'REQUESTED' CHECK (status IN (
        'REQUESTED', 'MATCHING', 'ASSIGNED', 'PICKED_UP',
        'DELIVERED', 'CANCELLED', 'FAILED'
    )),
    dropoff_line1 VARCHAR(255),
    dropoff_line2 VARCHAR(255),
    dropoff_city VARCHAR(100),
    dropoff_state VARCHAR(100),
    dropoff_postal_code VARCHAR(20),
    dropoff_country VARCHAR(100) DEFAULT 'US',
    requested_at TIMESTAMPTZ,
    assigned_at TIMESTAMPTZ,
    picked_up_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_deliveries_customer ON deliveries(freshmart_customer_id);
CREATE INDEX idx_deliveries_partner ON deliveries(driver_id);
CREATE INDEX idx_deliveries_status ON deliveries(status);
CREATE INDEX idx_deliveries_requested_at ON deliveries(requested_at);
CREATE INDEX idx_deliveries_app_customer ON deliveries(freshmart_customer_id);
CREATE INDEX idx_deliveries_app_driver ON deliveries(driver_id);

CREATE TABLE IF NOT EXISTS admin_email_challenges (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES delivery_partners(user_id) ON DELETE CASCADE,
    delivery_id UUID REFERENCES deliveries(delivery_id) ON DELETE CASCADE,
    code_hash VARCHAR(64) NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    attempts INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS admin_email_challenges_user_delivery_idx
    ON admin_email_challenges(user_id, delivery_id, created_at DESC);

CREATE TABLE IF NOT EXISTS admin_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES delivery_partners(user_id) ON DELETE CASCADE,
    token_hash VARCHAR(64) NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS admin_sessions_active_idx
    ON admin_sessions(token_hash, expires_at, revoked_at);

CREATE TABLE IF NOT EXISTS outbox_events (
    event_id UUID PRIMARY KEY,
    aggregate_type VARCHAR(50) NOT NULL,
    aggregate_id UUID NOT NULL,
    event_type VARCHAR(100) NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published BOOLEAN NOT NULL DEFAULT FALSE,
    published_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_outbox_unpublished
    ON outbox_events(published, created_at);

CREATE INDEX idx_outbox_aggregate
    ON outbox_events(aggregate_type, aggregate_id);

CREATE TABLE IF NOT EXISTS matching_event_retries (
    delivery_id UUID PRIMARY KEY REFERENCES deliveries(delivery_id) ON DELETE CASCADE,
    event_id VARCHAR(256) NOT NULL,
    payload JSONB NOT NULL,
    retry_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS matching_event_retries_due_idx
    ON matching_event_retries(retry_at);

CREATE TABLE IF NOT EXISTS delivery_event_audit (
    event_id UUID PRIMARY KEY,
    delivery_id UUID NOT NULL REFERENCES deliveries(delivery_id),
    event_type VARCHAR(100) NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS delivery_event_audit_delivery_idx
    ON delivery_event_audit(delivery_id, created_at DESC); 
