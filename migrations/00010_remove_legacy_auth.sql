-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM nep.accounts) OR EXISTS (SELECT 1 FROM nep.user_profiles WHERE local_account) THEN
        RAISE EXCEPTION 'Retire or migrate remaining legacy accounts and profiles before removing legacy auth';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP VIEW public.nep_accounts;
DROP FUNCTION public.nep_create_account(text,text), public.nep_register_account(text,text,text),
    public.nep_change_password(uuid,text,text), public.nep_user_profile(uuid,boolean),
    public.nep_update_username(uuid,boolean,text), public.nep_set_avatar(uuid,boolean,text),
    public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamptz),
    nep.nep_post(uuid,uuid,text,text,jsonb), nep.nep_rate(uuid,uuid,text);

ALTER TABLE nep.gems DROP COLUMN local_author_id, DROP COLUMN supabase_author_id,
    DROP COLUMN author_is_local;
DROP TABLE nep.accounts;
ALTER TABLE nep.user_profiles DROP CONSTRAINT user_profiles_pkey, DROP COLUMN local_account,
    ADD PRIMARY KEY (account_id);

-- Existing Gems whose Supabase user was deleted remain readable; new writes require a valid author.
ALTER TABLE nep.gems ADD CONSTRAINT gems_author_fk FOREIGN KEY (author_id) REFERENCES auth.users(id) NOT VALID;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM nep.gems g LEFT JOIN auth.users u ON u.id = g.author_id
        WHERE g.author_id IS NOT NULL AND u.id IS NULL
    ) THEN
        ALTER TABLE nep.gems VALIDATE CONSTRAINT gems_author_fk;
    END IF;
END;
$$;

CREATE OR REPLACE FUNCTION public.nep_user_profile(p_id uuid)
RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'id', u.id, 'username', p.username, 'email', u.email, 'avatar_key', p.avatar_key
    ))
    FROM auth.users u LEFT JOIN nep.user_profiles p ON p.account_id = u.id WHERE u.id = p_id;
$$;

CREATE OR REPLACE FUNCTION public.nep_update_username(p_id uuid, p_username text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM 1 FROM auth.users WHERE id = p_id FOR KEY SHARE;
    IF NOT FOUND THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
    INSERT INTO nep.user_profiles (account_id, username) VALUES (p_id, p_username)
    ON CONFLICT (account_id) DO UPDATE SET username = EXCLUDED.username;
    RETURN public.nep_user_profile(p_id);
END;
$$;

CREATE OR REPLACE FUNCTION public.nep_set_avatar(p_id uuid, p_key text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    previous text;
BEGIN
    PERFORM 1 FROM auth.users WHERE id = p_id FOR KEY SHARE;
    IF NOT FOUND THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
    INSERT INTO nep.user_profiles (account_id) VALUES (p_id)
    ON CONFLICT (account_id) DO NOTHING;
    SELECT avatar_key INTO previous FROM nep.user_profiles WHERE account_id = p_id FOR UPDATE;
    UPDATE nep.user_profiles SET avatar_key = p_key WHERE account_id = p_id;
    RETURN jsonb_build_object('profile', public.nep_user_profile(p_id), 'previous_avatar_key', previous);
END;
$$;

CREATE OR REPLACE FUNCTION public.nep_post(
    p_user uuid, p_request uuid, p_category text, p_message text, p_fix jsonb, p_expires_at timestamptz
) RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    g nep.gems;
    now_at timestamptz;
    expiry timestamptz;
    zone uuid;
    fix_lat float8 := (p_fix->>'latitude')::float8;
    fix_lon float8 := (p_fix->>'longitude')::float8;
BEGIN
    PERFORM nep.validate_coordinates(p_fix);
    IF p_category NOT IN ('scenery','food','story','other') OR p_category IS NULL
       OR char_length(p_message) NOT BETWEEN 1 AND 280 OR p_message IS NULL
       OR p_user IS NULL OR p_request IS NULL THEN
        RAISE EXCEPTION 'INVALID_INPUT';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended(p_user::text || ':' || p_request::text, 0));
    SELECT * INTO g FROM nep.gems WHERE author_id=p_user AND request_id=p_request;
    IF FOUND THEN
        IF g.latitude <> fix_lat OR g.longitude <> fix_lon OR g.category <> p_category OR g.message <> p_message
           OR g.original_expiry <> coalesce(p_expires_at, g.created_at + interval '24 hours') THEN
            RAISE EXCEPTION 'IDEMPOTENCY_CONFLICT';
        END IF;
        RETURN nep.pin(g,0,g.original_expiry);
    END IF;
    now_at := clock_timestamp();
    expiry := coalesce(p_expires_at, now_at + interval '24 hours');
    IF expiry <= now_at OR expiry > now_at + interval '720 hours' THEN
        RAISE EXCEPTION 'INVALID_EXPIRY';
    END IF;
    PERFORM nep.validate_fix(p_fix, now_at);
    SELECT z.id INTO zone FROM nep.zones z
    WHERE z.active AND nep.distance_m(z.latitude,z.longitude,fix_lat,fix_lon) <= z.radius_m
    ORDER BY z.id LIMIT 1 FOR SHARE;
    IF NOT FOUND THEN RAISE EXCEPTION 'OUTSIDE_ZONE'; END IF;
    INSERT INTO nep.gems (
        author_id, request_id, zone_id, latitude, longitude,
        category, message, created_at, original_expiry, expires_at
    ) VALUES (p_user,p_request,zone,fix_lat,fix_lon,p_category,p_message,now_at,expiry,expiry)
    RETURNING * INTO g;
    RETURN nep.pin(g,0,g.expires_at);
EXCEPTION WHEN foreign_key_violation THEN
    RAISE EXCEPTION 'UNAUTHORIZED';
END;
$$;
-- +goose StatementEnd
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION 'Legacy auth removal is irreversible; restore a pre-migration backup to revert';
END;
$$;
-- +goose StatementEnd
