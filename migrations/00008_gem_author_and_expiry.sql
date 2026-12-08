-- +goose Up
ALTER TABLE nep.gems ADD COLUMN author_is_local boolean;

UPDATE nep.gems AS g
SET author_is_local = EXISTS (SELECT 1 FROM nep.accounts a WHERE a.id = g.author_id)
WHERE g.author_id IS NOT NULL;

ALTER TABLE nep.gems
    ADD CONSTRAINT gems_author_kind_check CHECK ((author_id IS NULL) = (author_is_local IS NULL)),
    ADD COLUMN local_author_id uuid GENERATED ALWAYS AS (
        CASE WHEN author_is_local THEN author_id END
    ) STORED,
    ADD COLUMN supabase_author_id uuid GENERATED ALWAYS AS (
        CASE WHEN NOT author_is_local THEN author_id END
    ) STORED,
    ADD CONSTRAINT gems_local_author_fk FOREIGN KEY (local_author_id) REFERENCES nep.accounts(id),
    ADD CONSTRAINT gems_supabase_author_fk FOREIGN KEY (supabase_author_id) REFERENCES auth.users(id) NOT VALID;

-- +goose StatementBegin
DO $$
BEGIN
    -- Keep historical Gems from already-deleted Supabase sessions.
    IF NOT EXISTS (
        SELECT 1 FROM nep.gems g LEFT JOIN auth.users u ON u.id = g.supabase_author_id
        WHERE g.supabase_author_id IS NOT NULL AND u.id IS NULL
    ) THEN
        ALTER TABLE nep.gems VALIDATE CONSTRAINT gems_supabase_author_fk;
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER FUNCTION public.nep_post(uuid,uuid,text,text,jsonb) SET SCHEMA nep;
ALTER FUNCTION public.nep_rate(uuid,uuid,text) SET SCHEMA nep;
REVOKE ALL ON FUNCTION nep.nep_post(uuid,uuid,text,text,jsonb), nep.nep_rate(uuid,uuid,text) FROM service_role;

-- +goose StatementBegin
CREATE FUNCTION public.nep_post(
    p_user uuid, p_request uuid, p_category text, p_message text, p_fix jsonb,
    p_local boolean, p_expires_at timestamptz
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
       OR p_user IS NULL OR p_request IS NULL OR p_local IS NULL THEN
        RAISE EXCEPTION 'INVALID_INPUT';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended(p_user::text || ':' || p_request::text, 0));
    SELECT * INTO g FROM nep.gems WHERE author_id=p_user AND request_id=p_request;
    IF FOUND THEN
        IF g.author_is_local <> p_local OR g.latitude <> fix_lat OR g.longitude <> fix_lon
           OR g.category <> p_category OR g.message <> p_message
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
        author_id, author_is_local, request_id, zone_id, latitude, longitude,
        category, message, created_at, original_expiry, expires_at
    ) VALUES (p_user,p_local,p_request,zone,fix_lat,fix_lon,p_category,p_message,now_at,expiry,expiry)
    RETURNING * INTO g;
    RETURN nep.pin(g,0,g.expires_at);
EXCEPTION WHEN foreign_key_violation THEN
    RAISE EXCEPTION 'UNAUTHORIZED';
END;
$$;

CREATE FUNCTION public.nep_rate(p_user uuid, p_id uuid, p_choice text) RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    g nep.gems;
    previous nep.ratings;
    now_at timestamptz;
    expiry timestamptz;
BEGIN
    IF p_choice IS NULL OR p_choice NOT IN ('good','trap') THEN RAISE EXCEPTION 'INVALID_INPUT'; END IF;
    SELECT * INTO g FROM nep.gems WHERE id=p_id FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION 'GEM_UNAVAILABLE'; END IF;
    SELECT * INTO previous FROM nep.ratings WHERE gem_id=p_id AND user_id=p_user;
    IF FOUND THEN
        IF previous.choice <> p_choice THEN RAISE EXCEPTION 'ALREADY_RATED'; END IF;
        RETURN jsonb_build_object('expires_at', previous.resulting_expiry, 'recorded', false);
    END IF;
    now_at := clock_timestamp();
    IF g.hidden_at IS NOT NULL OR g.expires_at <= now_at THEN RAISE EXCEPTION 'GEM_UNAVAILABLE'; END IF;
    IF NOT EXISTS (SELECT 1 FROM nep.unlocks WHERE gem_id=p_id AND user_id=p_user) THEN
        RAISE EXCEPTION 'NOT_UNLOCKED';
    END IF;
    expiry := CASE p_choice WHEN 'good' THEN least(g.expires_at + interval '2 hours', g.created_at + interval '720 hours')
        ELSE greatest(g.expires_at - interval '4 hours', now_at) END;
    UPDATE nep.gems SET expires_at=expiry WHERE id=p_id;
    INSERT INTO nep.ratings (gem_id,user_id,choice,resulting_expiry) VALUES (p_id,p_user,p_choice,expiry);
    RETURN jsonb_build_object('expires_at', expiry, 'recorded', true);
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamptz),
    public.nep_rate(uuid,uuid,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamptz),
    public.nep_rate(uuid,uuid,text) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM nep.gems WHERE author_id IS NOT NULL
        AND greatest(original_expiry, expires_at) > created_at + interval '48 hours'
    ) THEN
        RAISE EXCEPTION 'Cannot roll back Gem expiry while Gems use a longer lifetime';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP FUNCTION public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamptz), public.nep_rate(uuid,uuid,text);
ALTER FUNCTION nep.nep_post(uuid,uuid,text,text,jsonb) SET SCHEMA public;
ALTER FUNCTION nep.nep_rate(uuid,uuid,text) SET SCHEMA public;
GRANT EXECUTE ON FUNCTION public.nep_post(uuid,uuid,text,text,jsonb), public.nep_rate(uuid,uuid,text) TO service_role;
ALTER TABLE nep.gems DROP COLUMN local_author_id, DROP COLUMN supabase_author_id,
    DROP COLUMN author_is_local;
NOTIFY pgrst, 'reload schema';
