-- +goose Up
CREATE TABLE nep.account_roles (
    user_id uuid PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('guest', 'user', 'admin'))
);

-- +goose StatementBegin
CREATE FUNCTION public.nep_account_role(p_id uuid)
RETURNS text LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT coalesce(r.role, 'user') FROM auth.users u
    LEFT JOIN nep.account_roles r ON r.user_id = u.id WHERE u.id = p_id;
$$;

CREATE FUNCTION public.nep_user_profile(p_id uuid)
RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT public.nep_user_profile(p_id, false)
        || jsonb_strip_nulls(jsonb_build_object('email', u.email))
    FROM auth.users u WHERE u.id = p_id;
$$;

CREATE FUNCTION public.nep_update_username(p_id uuid, p_username text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM public.nep_update_username(p_id, false, p_username);
    RETURN public.nep_user_profile(p_id);
END;
$$;

CREATE FUNCTION public.nep_set_avatar(p_id uuid, p_key text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    changed jsonb;
BEGIN
    changed := public.nep_set_avatar(p_id, false, p_key);
    RETURN changed || jsonb_build_object('profile', public.nep_user_profile(p_id));
END;
$$;

CREATE FUNCTION public.nep_post(
    p_user uuid, p_request uuid, p_category text, p_message text, p_fix jsonb, p_expires_at timestamptz
) RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT public.nep_post(p_user, p_request, p_category, p_message, p_fix, false, p_expires_at);
$$;
-- +goose StatementEnd

REVOKE ALL ON public.nep_accounts FROM service_role;
REVOKE ALL ON FUNCTION public.nep_create_account(text,text), public.nep_register_account(text,text,text),
    public.nep_change_password(uuid,text,text), public.nep_user_profile(uuid,boolean),
    public.nep_update_username(uuid,boolean,text), public.nep_set_avatar(uuid,boolean,text),
    public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamptz) FROM service_role;

REVOKE ALL ON FUNCTION public.nep_account_role(uuid), public.nep_user_profile(uuid),
    public.nep_update_username(uuid,text), public.nep_set_avatar(uuid,text),
    public.nep_post(uuid,uuid,text,text,jsonb,timestamptz) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_account_role(uuid), public.nep_user_profile(uuid),
    public.nep_update_username(uuid,text), public.nep_set_avatar(uuid,text),
    public.nep_post(uuid,uuid,text,text,jsonb,timestamptz) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
DROP FUNCTION public.nep_post(uuid,uuid,text,text,jsonb,timestamptz),
    public.nep_set_avatar(uuid,text), public.nep_update_username(uuid,text),
    public.nep_user_profile(uuid), public.nep_account_role(uuid);
DROP TABLE nep.account_roles;
GRANT SELECT ON public.nep_accounts TO service_role;
GRANT EXECUTE ON FUNCTION public.nep_create_account(text,text), public.nep_register_account(text,text,text),
    public.nep_change_password(uuid,text,text), public.nep_user_profile(uuid,boolean),
    public.nep_update_username(uuid,boolean,text), public.nep_set_avatar(uuid,boolean,text),
    public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamptz) TO service_role;
NOTIFY pgrst, 'reload schema';
