REVOKE EXECUTE ON FUNCTION public.account_email(text) FROM PUBLIC;
CREATE ROLE __ADMIN_PORTAL_ROLE__ NOLOGIN;
GRANT USAGE ON SCHEMA public TO __ADMIN_PORTAL_ROLE__;
GRANT EXECUTE ON FUNCTION public.account_email(text) TO __ADMIN_PORTAL_ROLE__;
GRANT SELECT (id, email, scope, granted_at, granted_by, revoked_at, revoked_by, revoke_reason),
      INSERT (email, scope, granted_by),
      UPDATE (revoked_at, revoked_by, revoke_reason)
ON public.framework_entitlement TO __ADMIN_PORTAL_ROLE__;
GRANT SELECT (id, entitlement_id, occurred_at, actor, action, email, scope, reason),
      INSERT (entitlement_id, occurred_at, actor, action, email, scope, reason)
ON public.framework_entitlement_event TO __ADMIN_PORTAL_ROLE__;
