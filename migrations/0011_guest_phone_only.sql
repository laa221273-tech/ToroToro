ALTER TABLE guest_orders
    ALTER COLUMN customer_name SET DEFAULT '',
    DROP CONSTRAINT guest_orders_contact_presence_check,
    ADD CONSTRAINT guest_orders_contact_presence_check CHECK (
        (contacts_erased_at IS NULL AND (customer_name = '' OR btrim(customer_name) <> '')
            AND btrim(phone) <> '' AND status_token_hash IS NOT NULL
            AND ((fulfillment = 'delivery') = (address IS NOT NULL)))
        OR (contacts_erased_at IS NOT NULL AND customer_name = '' AND phone = ''
            AND status_token_hash IS NULL AND address IS NULL)
    );

-- Orders erased before this migration always had a name.
ALTER TABLE guest_order_contact_audit ADD COLUMN removed_name boolean NOT NULL DEFAULT true;
