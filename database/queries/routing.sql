-- name: ActiveRoutingRules :many
SELECT coalesce(v.id,s.id)::uuid AS version_id, coalesce(v.default_action,'allow')::text AS default_action,
       coalesce(r.action,'')::text AS action,
       coalesce(r.kind,'')::text AS kind,
       coalesce(r.domain,r.network::text,r.country,'')::text AS target
FROM subscriptions s CROSS JOIN nodes n
LEFT JOIN routing_policies p ON p.active_revision IS NOT NULL AND (
    p.scope = 'global' OR p.subscription_id = s.id OR p.version_id = s.version_id OR p.node_id = n.id
    OR EXISTS (SELECT 1 FROM node_members m WHERE m.node_id = n.id AND m.group_id = p.group_id)
)
LEFT JOIN routing_versions v ON v.policy_id = p.id AND v.revision = p.active_revision
LEFT JOIN routing_rules r ON r.routing_version_id = v.id
WHERE s.id = sqlc.arg(subscription_id) AND n.id = sqlc.arg(node_id)
ORDER BY v.id, r.priority;
