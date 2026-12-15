ALTER TABLE guest_orders
    ADD COLUMN contact_retention_reason text,
    ADD COLUMN contact_retention_at timestamptz,
    ADD COLUMN contact_erase_by timestamptz,
    ADD COLUMN contacts_erased_at timestamptz,
    ALTER COLUMN status_token_hash DROP NOT NULL,
    DROP CONSTRAINT guest_orders_customer_name_check,
    DROP CONSTRAINT guest_orders_phone_check,
    -- Original equality between delivery fulfillment and presence of an address.
    DROP CONSTRAINT guest_orders_check2,
    ADD CONSTRAINT guest_orders_contact_retention_check CHECK (
        (contact_retention_reason IS NULL AND contact_retention_at IS NULL
            AND contact_erase_by IS NULL AND contacts_erased_at IS NULL)
        OR (contact_retention_reason IS NOT NULL AND contact_retention_reason IN ('purpose_ended', 'consent_withdrawn')
            AND contact_retention_at IS NOT NULL AND contact_erase_by IS NOT NULL
            AND contact_retention_at >= created_at
            AND contact_erase_by > contact_retention_at
            AND contact_erase_by <= contact_retention_at + interval '720 hours'
            AND status IN ('paid', 'declined')
            AND (contacts_erased_at IS NULL OR contacts_erased_at >= contact_retention_at))
    ),
    ADD CONSTRAINT guest_orders_contact_presence_check CHECK (
        (contacts_erased_at IS NULL AND btrim(customer_name) <> '' AND btrim(phone) <> ''
            AND status_token_hash IS NOT NULL AND ((fulfillment = 'delivery') = (address IS NOT NULL)))
        OR (contacts_erased_at IS NOT NULL AND customer_name = '' AND phone = ''
            AND status_token_hash IS NULL AND address IS NULL)
    );

ALTER TABLE guest_order_attempts ALTER COLUMN request_hash DROP NOT NULL;

CREATE INDEX guest_orders_contact_erasure_due_idx
    ON guest_orders (contact_erase_by, number)
    WHERE contact_erase_by IS NOT NULL AND contacts_erased_at IS NULL;

CREATE TABLE guest_order_contact_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_number bigint NOT NULL REFERENCES guest_orders (number),
    action text NOT NULL CHECK (action IN ('contact_scheduled', 'contact_schedule_cleared', 'contact_erased_manual', 'contact_erased_automatic')),
    reason text NOT NULL CHECK (reason IN ('purpose_ended', 'consent_withdrawn')),
    effective_at timestamptz NOT NULL,
    erase_by timestamptz NOT NULL,
    actor text NOT NULL CHECK (btrim(actor) <> ''),
    removed_address boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX guest_order_contact_audit_date_idx ON guest_order_contact_audit (created_at);
CREATE UNIQUE INDEX guest_order_contact_audit_erasure_idx ON guest_order_contact_audit (order_number)
    WHERE action IN ('contact_erased_manual', 'contact_erased_automatic');
