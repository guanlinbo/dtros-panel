-- name: SchemaReady :one
SELECT (to_regclass('public.river_job') IS NOT NULL
    AND to_regclass('public.auth_limits') IS NOT NULL
    AND to_regclass('public.trial_claims') IS NOT NULL
    AND to_regclass('public.paying_orders') IS NOT NULL
    AND to_regclass('public.delivery_attempts') IS NOT NULL
    AND has_column_privilege(to_regclass('public.devices'), 'device_label', 'SELECT')
    AND has_column_privilege(to_regclass('public.tickets'), 'refund_order_id', 'SELECT')
    AND to_regprocedure('public.check_entry_balance()') IS NOT NULL
    AND current_setting('server_version_num')::integer >= 190000)::boolean AS ready;

-- name: PruneChallenges :execrows
DELETE FROM email_challenges WHERE id IN (
    SELECT id FROM email_challenges
    WHERE expires_at < now() - interval '1 day'
    ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED
);
