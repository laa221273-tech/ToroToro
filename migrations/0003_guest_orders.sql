CREATE TABLE guest_orders (
    number bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'accepted', 'declined', 'paid')),
    status_token_hash bytea NOT NULL UNIQUE CHECK (octet_length(status_token_hash) = 32),
    fulfillment text NOT NULL CHECK (fulfillment IN ('delivery', 'pickup')),
    customer_name text NOT NULL CHECK (btrim(customer_name) <> ''),
    phone text NOT NULL CHECK (btrim(phone) <> ''),
    address text CHECK (btrim(address) <> ''),
    payment_method text NOT NULL CHECK (payment_method IN ('cash', 'card')),
    subtotal_kopecks bigint NOT NULL CHECK (subtotal_kopecks >= 0),
    delivery_kopecks bigint NOT NULL CHECK (delivery_kopecks >= 0),
    total_kopecks bigint NOT NULL CHECK (total_kopecks = subtotal_kopecks + delivery_kopecks),
    created_at timestamptz NOT NULL DEFAULT now(),
    paid_at timestamptz CHECK (paid_at >= created_at),
    decline_reason text CHECK (btrim(decline_reason) <> ''),
    CHECK ((fulfillment = 'delivery') = (address IS NOT NULL)),
    CHECK (fulfillment = 'delivery' OR delivery_kopecks = 0),
    CHECK ((status = 'paid') = (paid_at IS NOT NULL)),
    CHECK ((status = 'declined') = (decline_reason IS NOT NULL))
);

CREATE INDEX guest_orders_queue_idx ON guest_orders (created_at, number)
    WHERE status IN ('new', 'accepted');

CREATE INDEX guest_orders_archive_idx ON guest_orders (paid_at, number)
    WHERE status = 'paid';

CREATE TABLE guest_order_items (
    order_number bigint NOT NULL REFERENCES guest_orders (number) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position >= 0),
    dish_id uuid NOT NULL,
    name text NOT NULL CHECK (btrim(name) <> ''),
    composition text NOT NULL DEFAULT '',
    quantity integer NOT NULL CHECK (quantity > 0),
    unit_price_kopecks bigint NOT NULL CHECK (unit_price_kopecks >= 0),
    PRIMARY KEY (order_number, position)
);

CREATE TABLE guest_order_attempts (
    key_hash bytea PRIMARY KEY CHECK (octet_length(key_hash) = 32),
    request_hash bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    order_number bigint NOT NULL UNIQUE REFERENCES guest_orders (number) ON DELETE CASCADE
);

CREATE TABLE guest_order_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_number bigint NOT NULL REFERENCES guest_orders (number) ON DELETE CASCADE,
    admin_id uuid REFERENCES admin_accounts (id) ON DELETE SET NULL,
    from_status text,
    to_status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (order_number, to_status),
    CHECK (
        CASE from_status
            WHEN 'new' THEN to_status IN ('accepted', 'declined')
            WHEN 'accepted' THEN to_status = 'paid'
            ELSE from_status IS NULL AND to_status = 'new'
        END
    )
);

CREATE TABLE guest_order_requests (
    key_hash bytea PRIMARY KEY CHECK (octet_length(key_hash) = 32),
    attempts integer NOT NULL CHECK (attempts >= 0),
    window_started_at timestamptz NOT NULL
);

CREATE INDEX guest_order_requests_expiry_idx ON guest_order_requests (window_started_at);
