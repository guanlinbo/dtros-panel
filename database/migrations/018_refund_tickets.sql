-- +goose Up
ALTER TABLE tickets ADD COLUMN refund_order_id UUID REFERENCES orders(id),
    ADD CONSTRAINT refund_ticket_category CHECK (refund_order_id IS NULL OR category='refund');
CREATE UNIQUE INDEX one_open_refund ON tickets(refund_order_id)
    WHERE refund_order_id IS NOT NULL AND state<>'closed';
CREATE INDEX refund_history ON tickets(refund_order_id,id) WHERE refund_order_id IS NOT NULL;

-- +goose Down
DROP INDEX refund_history,one_open_refund;
ALTER TABLE tickets DROP CONSTRAINT refund_ticket_category, DROP COLUMN refund_order_id;
