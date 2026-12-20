-- +goose Up
-- 即使会话提前执行 SET CONSTRAINTS，随后新增的分录也必须重新触发平衡校验。
-- +goose StatementBegin
CREATE FUNCTION check_entry_balance() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT sum(amount) FROM ledger_entries WHERE transaction_id = NEW.transaction_id) <> 0 THEN
        RAISE EXCEPTION 'unbalanced entries' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER entries_balanced AFTER INSERT ON ledger_entries
DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_entry_balance();

-- +goose Down
DROP TRIGGER entries_balanced ON ledger_entries;
DROP FUNCTION check_entry_balance();
