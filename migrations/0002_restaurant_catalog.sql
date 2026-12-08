CREATE TABLE menu_categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (btrim(name) <> ''),
    sort_order integer NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    published boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX menu_categories_display_order_idx ON menu_categories (sort_order, name, id);

CREATE TABLE menu_items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    category_id uuid NOT NULL REFERENCES menu_categories (id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (btrim(name) <> ''),
    composition text NOT NULL DEFAULT '',
    weight_grams integer CHECK (weight_grams > 0),
    quantity integer CHECK (quantity > 0),
    calories numeric(10, 2) CHECK (calories BETWEEN 0 AND 99999999.99),
    protein_grams numeric(10, 2) CHECK (protein_grams BETWEEN 0 AND 99999999.99),
    fat_grams numeric(10, 2) CHECK (fat_grams BETWEEN 0 AND 99999999.99),
    carbohydrate_grams numeric(10, 2) CHECK (carbohydrate_grams BETWEEN 0 AND 99999999.99),
    allergens text[] NOT NULL DEFAULT '{}',
    tags text[] NOT NULL DEFAULT '{}',
    price_kopecks bigint NOT NULL CHECK (price_kopecks >= 0),
    sort_order integer NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    published boolean NOT NULL DEFAULT false,
    available boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX menu_items_category_display_order_idx ON menu_items (category_id, sort_order, name, id);

CREATE TABLE menu_photos (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id uuid NOT NULL REFERENCES menu_items (id) ON DELETE CASCADE,
    original_path text NOT NULL UNIQUE CHECK (btrim(original_path) <> ''),
    thumbnail_path text NOT NULL UNIQUE CHECK (btrim(thumbnail_path) <> ''),
    content_type text NOT NULL CHECK (btrim(content_type) <> ''),
    sort_order integer NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX menu_photos_item_display_order_idx ON menu_photos (item_id, sort_order, id);

CREATE TABLE admin_accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username text NOT NULL CHECK (username = btrim(username) AND username <> ''),
    password_hash text NOT NULL CHECK (btrim(password_hash) <> ''),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX admin_accounts_username_idx ON admin_accounts (lower(username));

CREATE TABLE admin_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    admin_id uuid NOT NULL REFERENCES admin_accounts (id) ON DELETE CASCADE,
    csrf_token text NOT NULL CHECK (btrim(csrf_token) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > created_at),
    revoked_at timestamptz CHECK (revoked_at >= created_at)
);

CREATE INDEX admin_sessions_admin_idx ON admin_sessions (admin_id);

CREATE TABLE admin_login_attempts (
    key text PRIMARY KEY,
    attempts integer NOT NULL CHECK (attempts >= 0),
    window_started_at timestamptz NOT NULL
);

CREATE TABLE menu_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    admin_id uuid REFERENCES admin_accounts (id) ON DELETE SET NULL,
    entity_type text NOT NULL CHECK (btrim(entity_type) <> ''),
    entity_id uuid NOT NULL,
    action text NOT NULL CHECK (btrim(action) <> ''),
    before_state jsonb,
    after_state jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (before_state IS NOT NULL OR after_state IS NOT NULL)
);

CREATE INDEX menu_audit_entity_timeline_idx ON menu_audit (entity_type, entity_id, created_at, id);
