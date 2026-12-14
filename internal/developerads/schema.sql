CREATE TABLE IF NOT EXISTS ts_ad_accounts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username text UNIQUE NOT NULL,
    password_hash text NOT NULL
);

CREATE TABLE IF NOT EXISTS ts_ad_sessions (
    token_hash bytea PRIMARY KEY,
    account_id bigint NOT NULL REFERENCES ts_ad_accounts(id),
    csrf_token text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS ts_ad_sessions_expiry ON ts_ad_sessions(expires_at);

CREATE TABLE IF NOT EXISTS ts_ad_login_attempts (
    key text PRIMARY KEY,
    attempts integer NOT NULL,
    window_started_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS ts_ad_login_expiry ON ts_ad_login_attempts(window_started_at);

CREATE TABLE IF NOT EXISTS ts_ad_slot (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    banner jsonb
);
INSERT INTO ts_ad_slot (singleton) VALUES (true) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS ts_ad_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id bigint NOT NULL REFERENCES ts_ad_accounts(id),
    action text NOT NULL CHECK (action IN ('create', 'update', 'disable')),
    previous_banner jsonb,
    banner jsonb NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now()
);
