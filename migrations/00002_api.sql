-- +goose Up
CREATE VIEW public.nep_readiness AS SELECT true AS ready;
CREATE VIEW public.nep_accounts AS SELECT id, username, password_hash FROM nep.accounts;
REVOKE ALL ON public.nep_readiness, public.nep_accounts FROM PUBLIC, anon, authenticated;
GRANT SELECT ON public.nep_readiness, public.nep_accounts TO service_role;

-- +goose StatementBegin
CREATE FUNCTION public.nep_create_account(p_username text, p_hash text)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    INSERT INTO nep.accounts (username, password_hash) VALUES (p_username, p_hash) RETURNING true;
$$;

CREATE FUNCTION nep.validate_coordinates(f jsonb) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF (f->>'latitude')::float8 BETWEEN -90 AND 90
       AND (f->>'longitude')::float8 BETWEEN -180 AND 180 THEN
        RETURN;
    END IF;
    RAISE EXCEPTION 'INVALID_INPUT';
END;
$$;

CREATE FUNCTION nep.validate_fix(f jsonb, at_time timestamptz) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    captured timestamptz := (f->>'captured_at')::timestamptz;
    accuracy float8 := (f->>'accuracy_m')::float8;
BEGIN
    PERFORM nep.validate_coordinates(f);
    IF accuracy IS NULL OR accuracy < 0 THEN RAISE EXCEPTION 'INVALID_INPUT'; END IF;
    IF accuracy > 15 THEN RAISE EXCEPTION 'LOW_ACCURACY'; END IF;
    IF captured IS NULL OR captured < at_time - interval '30 seconds'
       OR captured > at_time + interval '5 seconds' THEN RAISE EXCEPTION 'STALE_FIX'; END IF;
END;
$$;

CREATE FUNCTION nep.pin(g nep.gems, distance float8, expiry timestamptz)
RETURNS jsonb LANGUAGE sql AS $$
    SELECT jsonb_build_object('id', g.id, 'latitude', g.latitude, 'longitude', g.longitude,
        'category', g.category, 'hint', CASE g.category WHEN 'scenery' THEN 'Scenery'
            WHEN 'food' THEN 'Food' WHEN 'story' THEN 'A local story' ELSE 'A local discovery' END,
        'distance_m', distance, 'expires_at', expiry, 'seeded', g.author_id IS NULL);
$$;

CREATE FUNCTION public.nep_nearby(p_center jsonb) RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    result jsonb;
BEGIN
    PERFORM nep.validate_coordinates(p_center);
    SELECT coalesce(jsonb_agg(nep.pin(q.gem, q.distance, q.expiry) ORDER BY q.distance, q.id), '[]'::jsonb)
    INTO result FROM (
        SELECT g AS gem, g.id, g.expires_at AS expiry, nep.distance_m(g.latitude, g.longitude,
            (p_center->>'latitude')::float8, (p_center->>'longitude')::float8) AS distance
        FROM nep.gems g WHERE g.hidden_at IS NULL AND g.expires_at > statement_timestamp()
        ORDER BY distance, g.id LIMIT 100
    ) q WHERE q.distance <= 5000;
    RETURN result;
END;
$$;

CREATE FUNCTION public.nep_unlock(p_user uuid, p_id uuid, p_fix jsonb) RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    g nep.gems;
    now_at timestamptz;
    distance float8;
    vote text;
BEGIN
    SELECT * INTO g FROM nep.gems WHERE id=p_id FOR SHARE;
    now_at := clock_timestamp();
    IF g.id IS NULL OR g.hidden_at IS NOT NULL OR g.expires_at <= now_at THEN
        RAISE EXCEPTION 'GEM_UNAVAILABLE';
    END IF;
    PERFORM nep.validate_fix(p_fix, now_at);
    distance := nep.distance_m(g.latitude, g.longitude, (p_fix->>'latitude')::float8, (p_fix->>'longitude')::float8);
    IF distance > 20 THEN RAISE EXCEPTION 'OUT_OF_RANGE'; END IF;
    INSERT INTO nep.unlocks (gem_id,user_id) VALUES (p_id,p_user) ON CONFLICT DO NOTHING;
    SELECT choice INTO vote FROM nep.ratings WHERE gem_id=p_id AND user_id=p_user;
    RETURN nep.pin(g,distance,g.expires_at) || jsonb_build_object('message', g.message, 'rating', vote);
END;
$$;

CREATE FUNCTION public.nep_post(p_user uuid, p_request uuid, p_category text, p_message text, p_fix jsonb)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    g nep.gems;
    now_at timestamptz;
    zone uuid;
    fix_lat float8 := (p_fix->>'latitude')::float8;
    fix_lon float8 := (p_fix->>'longitude')::float8;
BEGIN
    PERFORM nep.validate_coordinates(p_fix);
    IF p_category NOT IN ('scenery','food','story','other') OR p_category IS NULL
       OR char_length(p_message) NOT BETWEEN 1 AND 280 OR p_message IS NULL THEN
        RAISE EXCEPTION 'INVALID_INPUT';
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended(p_user::text || ':' || p_request::text, 0));
    SELECT * INTO g FROM nep.gems WHERE author_id=p_user AND request_id=p_request;
    IF FOUND THEN
        IF g.latitude <> fix_lat OR g.longitude <> fix_lon OR g.category <> p_category OR g.message <> p_message THEN
            RAISE EXCEPTION 'IDEMPOTENCY_CONFLICT';
        END IF;
        RETURN nep.pin(g,0,g.original_expiry);
    END IF;
    now_at := clock_timestamp();
    PERFORM nep.validate_fix(p_fix, now_at);
    SELECT z.id INTO zone FROM nep.zones z
    WHERE z.active AND nep.distance_m(z.latitude,z.longitude,fix_lat,fix_lon) <= z.radius_m
    ORDER BY z.id LIMIT 1 FOR SHARE;
    IF NOT FOUND THEN RAISE EXCEPTION 'OUTSIDE_ZONE'; END IF;
    INSERT INTO nep.gems (author_id,request_id,zone_id,latitude,longitude,category,message,created_at,original_expiry,expires_at)
    VALUES (p_user,p_request,zone,fix_lat,fix_lon,p_category,p_message,now_at,now_at + interval '24 hours',now_at + interval '24 hours')
    RETURNING * INTO g;
    RETURN nep.pin(g,0,g.expires_at);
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
    expiry := CASE p_choice WHEN 'good' THEN least(g.expires_at + interval '2 hours', g.created_at + interval '48 hours')
        ELSE greatest(g.expires_at - interval '4 hours', now_at) END;
    UPDATE nep.gems SET expires_at=expiry WHERE id=p_id;
    INSERT INTO nep.ratings (gem_id,user_id,choice,resulting_expiry) VALUES (p_id,p_user,p_choice,expiry);
    RETURN jsonb_build_object('expires_at', expiry, 'recorded', true);
END;
$$;

CREATE FUNCTION public.nep_report(p_user uuid, p_id uuid, p_reason text) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    g nep.gems;
BEGIN
    IF p_reason IS NULL OR p_reason NOT IN ('unsafe','spam','abuse','other') THEN RAISE EXCEPTION 'INVALID_INPUT'; END IF;
    SELECT * INTO g FROM nep.gems WHERE id=p_id FOR SHARE;
    IF NOT FOUND OR g.hidden_at IS NOT NULL OR g.expires_at <= clock_timestamp() THEN
        RAISE EXCEPTION 'GEM_UNAVAILABLE';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM nep.unlocks WHERE gem_id=p_id AND user_id=p_user) THEN
        RAISE EXCEPTION 'NOT_UNLOCKED';
    END IF;
    INSERT INTO nep.reports (gem_id,user_id,reason) VALUES (p_id,p_user,p_reason) ON CONFLICT DO NOTHING;
    RETURN FOUND;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_create_account(text,text), public.nep_nearby(jsonb),
    public.nep_unlock(uuid,uuid,jsonb), public.nep_post(uuid,uuid,text,text,jsonb),
    public.nep_rate(uuid,uuid,text), public.nep_report(uuid,uuid,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_create_account(text,text), public.nep_nearby(jsonb),
    public.nep_unlock(uuid,uuid,jsonb), public.nep_post(uuid,uuid,text,text,jsonb),
    public.nep_rate(uuid,uuid,text), public.nep_report(uuid,uuid,text) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
DROP FUNCTION public.nep_report(uuid,uuid,text), public.nep_rate(uuid,uuid,text),
    public.nep_post(uuid,uuid,text,text,jsonb), public.nep_unlock(uuid,uuid,jsonb),
    public.nep_nearby(jsonb), public.nep_create_account(text,text),
    nep.pin(nep.gems,float8,timestamptz), nep.validate_fix(jsonb,timestamptz), nep.validate_coordinates(jsonb);
DROP VIEW public.nep_accounts, public.nep_readiness;
NOTIFY pgrst, 'reload schema';
