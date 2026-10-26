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
    ON mobile_auth_challenges (phone, created_at DESC);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_ip_created_idx
    ON mobile_auth_challenges (request_ip, created_at DESC);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_created_idx
    ON mobile_auth_challenges (created_at);

CREATE INDEX IF NOT EXISTS mobile_auth_challenges_active_lookup_idx
    ON mobile_auth_challenges (phone, device_hash, created_at DESC)
    WHERE used_at IS NULL;
