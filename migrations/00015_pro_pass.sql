-- +goose Up
CREATE TABLE nep.pro_passes (
    user_id uuid PRIMARY KEY REFERENCES auth.users(id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL
);
CREATE TABLE nep.pro_payments (
    session_id text PRIMARY KEY,
    user_id uuid NOT NULL,
    paid_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE nep.gem_images (
    gem_id uuid PRIMARY KEY REFERENCES nep.gems(id) ON DELETE CASCADE,
    content_type text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png')),
    data bytea NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 2097152)
);
CREATE INDEX gems_author_created ON nep.gems (author_id, created_at) WHERE author_id IS NOT NULL;

ALTER FUNCTION public.nep_post(uuid,uuid,text,text,jsonb,timestamptz) SET SCHEMA nep;
ALTER FUNCTION public.nep_unlock(uuid,uuid,jsonb) SET SCHEMA nep;
REVOKE EXECUTE ON FUNCTION nep.nep_post(uuid,uuid,text,text,jsonb,timestamptz), nep.nep_unlock(uuid,uuid,jsonb) FROM service_role;

-- +goose StatementBegin
CREATE FUNCTION nep.daily_gem_limit() RETURNS int LANGUAGE sql IMMUTABLE AS $$ SELECT 10 $$;

CREATE FUNCTION nep.pro_active(p_id uuid, p_at timestamptz) RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog AS $$
    SELECT EXISTS (SELECT FROM nep.pro_passes WHERE user_id = p_id AND expires_at > p_at);
$$;

CREATE FUNCTION public.nep_pass_status(p_id uuid) RETURNS jsonb
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'plan', CASE WHEN pro.active THEN 'pro' ELSE 'free' END,
        'can_upload_picture', pro.active,
        'gems_posted_today', (SELECT count(*) FROM nep.gems WHERE author_id = p_id AND created_at >= pro.day_start),
        'resets_at', pro.day_start + interval '24 hours',
        'pro_expires_at', CASE WHEN pro.active THEN p.expires_at END
    )) || jsonb_build_object('daily_gem_limit', CASE WHEN NOT pro.active THEN nep.daily_gem_limit() END)
    FROM auth.users u LEFT JOIN nep.pro_passes p ON p.user_id = u.id
    CROSS JOIN LATERAL (SELECT nep.pro_active(u.id, statement_timestamp()) AS active,
        date_trunc('day', statement_timestamp(), 'UTC') AS day_start) pro
    WHERE u.id = p_id;
$$;

CREATE OR REPLACE FUNCTION public.nep_user_profile(p_id uuid)
RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'id', u.id, 'username', p.username, 'email', u.email, 'avatar_key', p.avatar_key
    )) || jsonb_build_object('pass', public.nep_pass_status(p_id))
    FROM auth.users u LEFT JOIN nep.user_profiles p ON p.account_id = u.id WHERE u.id = p_id;
$$;

CREATE FUNCTION public.nep_post(p_user uuid, p_request uuid, p_category text, p_message text, p_fix jsonb, p_expires_at timestamptz)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    replay boolean;
    pin jsonb;
    posted_at timestamptz;
    day_start timestamptz;
BEGIN
    -- Serialize quota checks per author, including simultaneous requests with different IDs.
    PERFORM pg_advisory_xact_lock(hashtextextended(p_user::text, 15481));
    SELECT EXISTS (SELECT FROM nep.gems WHERE author_id = p_user AND request_id = p_request) INTO replay;
    pin := nep.nep_post(p_user, p_request, p_category, p_message, p_fix, p_expires_at);
    IF NOT replay THEN
        SELECT created_at INTO posted_at FROM nep.gems WHERE id = (pin->>'id')::uuid;
        day_start := date_trunc('day', posted_at, 'UTC');
        IF NOT nep.pro_active(p_user, posted_at) AND (
            SELECT count(*) FROM nep.gems WHERE author_id = p_user AND created_at >= day_start
        ) > nep.daily_gem_limit() THEN
            RAISE EXCEPTION 'DAILY_GEM_LIMIT';
        END IF;
    END IF;
    RETURN pin;
END;
$$;

CREATE FUNCTION public.nep_unlock(p_user uuid, p_id uuid, p_fix jsonb)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    unlocked jsonb;
BEGIN
    unlocked := nep.nep_unlock(p_user, p_id, p_fix);
    RETURN unlocked || jsonb_build_object('has_image', EXISTS (SELECT FROM nep.gem_images WHERE gem_id = p_id));
END;
$$;

CREATE FUNCTION public.nep_set_gem_image(p_user uuid, p_id uuid, p_content_type text, p_data text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM 1 FROM nep.gems WHERE id = p_id AND author_id = p_user
        AND hidden_at IS NULL AND expires_at > clock_timestamp() FOR SHARE;
    IF NOT FOUND THEN RAISE EXCEPTION 'GEM_UNAVAILABLE'; END IF;
    IF NOT nep.pro_active(p_user, clock_timestamp()) THEN RAISE EXCEPTION 'PRO_PASS_REQUIRED'; END IF;
    INSERT INTO nep.gem_images (gem_id, content_type, data) VALUES (p_id, p_content_type, decode(p_data, 'base64'))
    ON CONFLICT (gem_id) DO UPDATE SET content_type = EXCLUDED.content_type, data = EXCLUDED.data;
    RETURN true;
END;
$$;

CREATE FUNCTION public.nep_get_gem_image(p_user uuid, p_id uuid)
RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT jsonb_build_object('content_type', i.content_type, 'data', encode(i.data, 'base64'))
    FROM nep.gem_images i JOIN nep.gems g ON g.id = i.gem_id
    WHERE g.id = p_id AND g.hidden_at IS NULL AND g.expires_at > statement_timestamp()
        AND (g.author_id = p_user OR EXISTS (SELECT FROM nep.unlocks WHERE gem_id = p_id AND user_id = p_user));
$$;

CREATE FUNCTION public.nep_apply_pro_payment(p_user uuid, p_session text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    paid_at timestamptz;
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended(p_user::text, 15481));
    PERFORM 1 FROM auth.users WHERE id = p_user FOR KEY SHARE;
    IF NOT FOUND THEN RETURN false; END IF;
    INSERT INTO nep.pro_payments (session_id, user_id) VALUES (p_session, p_user) ON CONFLICT DO NOTHING
    RETURNING nep.pro_payments.paid_at INTO paid_at;
    IF NOT FOUND THEN RETURN false; END IF;
    INSERT INTO nep.pro_passes AS passes (user_id, expires_at)
    VALUES (p_user, paid_at + interval '720 hours')
    ON CONFLICT (user_id) DO UPDATE SET expires_at = greatest(passes.expires_at, paid_at) + interval '720 hours';
    RETURN true;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_pass_status(uuid), public.nep_post(uuid,uuid,text,text,jsonb,timestamptz),
    public.nep_unlock(uuid,uuid,jsonb), public.nep_set_gem_image(uuid,uuid,text,text),
    public.nep_get_gem_image(uuid,uuid), public.nep_apply_pro_payment(uuid,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_pass_status(uuid), public.nep_post(uuid,uuid,text,text,jsonb,timestamptz),
    public.nep_unlock(uuid,uuid,jsonb), public.nep_set_gem_image(uuid,uuid,text,text),
    public.nep_get_gem_image(uuid,uuid), public.nep_apply_pro_payment(uuid,text) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM nep.pro_payments) OR EXISTS (SELECT FROM nep.gem_images) THEN
        RAISE EXCEPTION 'Cannot roll back while Pro Pass payments or Gem images exist';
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
-- +goose StatementEnd
DROP FUNCTION public.nep_pass_status(uuid), public.nep_post(uuid,uuid,text,text,jsonb,timestamptz),
    public.nep_unlock(uuid,uuid,jsonb), public.nep_set_gem_image(uuid,uuid,text,text),
    public.nep_get_gem_image(uuid,uuid), public.nep_apply_pro_payment(uuid,text),
    nep.pro_active(uuid,timestamptz), nep.daily_gem_limit();
ALTER FUNCTION nep.nep_post(uuid,uuid,text,text,jsonb,timestamptz) SET SCHEMA public;
ALTER FUNCTION nep.nep_unlock(uuid,uuid,jsonb) SET SCHEMA public;
GRANT EXECUTE ON FUNCTION public.nep_post(uuid,uuid,text,text,jsonb,timestamptz), public.nep_unlock(uuid,uuid,jsonb) TO service_role;
DROP INDEX nep.gems_author_created;
DROP TABLE nep.gem_images, nep.pro_payments, nep.pro_passes;
NOTIFY pgrst, 'reload schema';
