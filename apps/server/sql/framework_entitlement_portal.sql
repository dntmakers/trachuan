-- name: InsertPortalFrameworkAllowance :one
WITH allowed AS (
    INSERT INTO framework_entitlement (email, scope, granted_by)
    VALUES ($1, $2, $3) RETURNING id, email, scope, granted_at, granted_by
), event AS (
    INSERT INTO framework_entitlement_event (entitlement_id, occurred_at, actor, action, email, scope)
    SELECT id, granted_at, granted_by, 'allow', email, scope FROM allowed
)
SELECT id, email, scope, granted_at, granted_by FROM allowed;

-- name: ApplyPortalFrameworkRevocation :one
WITH revoked AS (
    UPDATE framework_entitlement SET revoked_at = now(), revoked_by = sqlc.arg(actor), revoke_reason = 'operator'
    WHERE framework_entitlement.id = sqlc.arg(id) AND revoked_at IS NULL
    RETURNING id, email, scope, revoked_at, revoked_by, revoke_reason
), event AS (
    INSERT INTO framework_entitlement_event (entitlement_id, occurred_at, actor, action, email, scope, reason)
    SELECT id, revoked_at, revoked_by, 'revoke', email, scope, revoke_reason FROM revoked
)
SELECT id FROM revoked;

-- name: GetPortalFrameworkLiveEntry :one
SELECT id, email, scope, granted_at, granted_by FROM framework_entitlement WHERE id = $1 AND revoked_at IS NULL;

-- name: GetPortalFrameworkAnchor :one
SELECT email, scope FROM framework_entitlement WHERE id = $1;

-- name: ReadPortalFrameworkEntitlements :many
SELECT id, email, scope, granted_at, granted_by FROM framework_entitlement
WHERE revoked_at IS NULL AND (sqlc.arg(first_page)::boolean OR (email, scope) > (sqlc.arg(anchor_email)::text, sqlc.arg(anchor_scope)::text))
ORDER BY email, scope, id LIMIT 51;

-- name: ReadPortalFrameworkEvents :many
SELECT id, entitlement_id, occurred_at, actor, action, email, scope, reason FROM framework_entitlement_event
WHERE (sqlc.arg(before_id)::bigint = 0 OR id < sqlc.arg(before_id)::bigint)
AND (sqlc.arg(filter_action)::text = '' OR action = sqlc.arg(filter_action)::text)
AND (sqlc.arg(filter_reason)::text = '' OR reason = sqlc.arg(filter_reason)::text)
AND (sqlc.arg(filter_scope)::text = '' OR scope = sqlc.arg(filter_scope)::text)
AND (sqlc.arg(filter_entry)::bigint = 0 OR entitlement_id = sqlc.arg(filter_entry)::bigint)
ORDER BY id DESC LIMIT 51;

-- name: ReadPortalFrameworkOtherScopes :many
SELECT id, email, scope, granted_at, granted_by FROM framework_entitlement
WHERE email = sqlc.arg(email) AND revoked_at IS NULL AND id <> sqlc.arg(entry_id)
ORDER BY scope, id LIMIT 51;

-- name: PortalReady :many
SELECT e.id, e.email, e.scope, e.granted_at, e.granted_by, e.revoked_at, e.revoked_by, e.revoke_reason,
       v.id, v.entitlement_id, v.occurred_at, v.actor, v.action, v.email, v.scope, v.reason
FROM framework_entitlement AS e CROSS JOIN framework_entitlement_event AS v
WHERE false;

-- name: PortalLatestFrameworkEntitlementEvent :one
SELECT action, reason FROM framework_entitlement_event ORDER BY id DESC LIMIT 1;

-- name: PortalLastFrameworkEntitlementPageAnchor :one
SELECT id FROM framework_entitlement WHERE revoked_at IS NULL
ORDER BY email DESC, scope DESC OFFSET 50 LIMIT 1;

-- name: HasLivePortalFrameworkScope :one
SELECT EXISTS (
    SELECT 1 FROM framework_entitlement
    WHERE email = sqlc.arg(email) AND scope = '*' AND revoked_at IS NULL
);
