CREATE TABLE operations_tariff_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    admin_id uuid NOT NULL REFERENCES admin_accounts (id),
    order_number bigint REFERENCES guest_orders (number),
    action text NOT NULL CHECK (action IN ('city_tariff', 'waive', 'checkpoint')),
    old_fee_kopecks bigint NOT NULL CHECK (old_fee_kopecks >= 0),
    new_fee_kopecks bigint NOT NULL CHECK (new_fee_kopecks >= 0),
    old_total_kopecks bigint,
    new_total_kopecks bigint,
    consent boolean NOT NULL DEFAULT false,
    reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((action = 'city_tariff') = (order_number IS NULL)),
    CHECK ((order_number IS NULL) = (old_total_kopecks IS NULL)),
    CHECK ((order_number IS NULL) = (new_total_kopecks IS NULL)),
    CHECK (action <> 'checkpoint' OR (consent AND btrim(reason) <> ''))
);

CREATE INDEX operations_tariff_audit_date_idx ON operations_tariff_audit (created_at);
CREATE INDEX guest_order_history_date_idx ON guest_order_history (created_at);
CREATE INDEX menu_audit_date_idx ON menu_audit (created_at);
CREATE INDEX guest_orders_created_date_idx ON guest_orders (created_at);
