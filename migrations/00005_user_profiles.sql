-- +goose Up
CREATE TABLE nep.user_profiles (
    account_id uuid NOT NULL,
    local_account boolean NOT NULL,
    username text,
    avatar_key text,
    PRIMARY KEY (account_id, local_account),
    CHECK (username IS NULL OR NOT local_account)
);

-- +goose StatementBegin
CREATE FUNCTION public.nep_user_profile(p_id uuid, p_local boolean)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    account_username text;
    account_email text;
    user_profile nep.user_profiles;
BEGIN
    IF p_local THEN
        SELECT a.username, a.email INTO account_username, account_email FROM nep.accounts a WHERE a.id = p_id;
        IF NOT FOUND THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
    END IF;
    SELECT * INTO user_profile FROM nep.user_profiles WHERE account_id = p_id AND local_account = p_local;
    RETURN jsonb_strip_nulls(jsonb_build_object(
        'id', p_id,
        'username', CASE WHEN p_local THEN account_username ELSE user_profile.username END,
        'email', account_email,
        'avatar_key', user_profile.avatar_key
    ));
END;
$$;

CREATE FUNCTION public.nep_update_username(p_id uuid, p_local boolean, p_username text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF p_local THEN
        UPDATE nep.accounts SET username = p_username WHERE id = p_id;
        IF NOT FOUND THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
    ELSE
        INSERT INTO nep.user_profiles (account_id, local_account, username)
        VALUES (p_id, false, p_username)
        ON CONFLICT (account_id, local_account) DO UPDATE SET username = EXCLUDED.username;
    END IF;
    RETURN public.nep_user_profile(p_id, p_local);
EXCEPTION WHEN unique_violation THEN
    RAISE EXCEPTION 'USERNAME_TAKEN';
END;
$$;

CREATE FUNCTION public.nep_set_avatar(p_id uuid, p_local boolean, p_key text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    previous text;
BEGIN
    INSERT INTO nep.user_profiles (account_id, local_account)
    VALUES (p_id, p_local)
    ON CONFLICT (account_id, local_account) DO NOTHING;

    SELECT avatar_key INTO previous FROM nep.user_profiles
    WHERE account_id = p_id AND local_account = p_local FOR UPDATE;
    UPDATE nep.user_profiles SET avatar_key = p_key
    WHERE account_id = p_id AND local_account = p_local;

    RETURN jsonb_build_object(
        'profile', public.nep_user_profile(p_id, p_local),
        'previous_avatar_key', previous
    );
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_user_profile(uuid,boolean),
    public.nep_update_username(uuid,boolean,text), public.nep_set_avatar(uuid,boolean,text)
    FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_user_profile(uuid,boolean),
    public.nep_update_username(uuid,boolean,text), public.nep_set_avatar(uuid,boolean,text)
    TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM nep.user_profiles) THEN
        RAISE EXCEPTION 'Cannot roll back user profiles while profile data exists';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP FUNCTION public.nep_set_avatar(uuid,boolean,text), public.nep_update_username(uuid,boolean,text),
    public.nep_user_profile(uuid,boolean);
DROP TABLE nep.user_profiles;
NOTIFY pgrst, 'reload schema';
