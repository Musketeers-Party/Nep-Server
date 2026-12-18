-- +goose Up
ALTER TABLE nep.gems ADD COLUMN deleted_at timestamptz,
    ADD CONSTRAINT deleted_gems_are_hidden CHECK (deleted_at IS NULL OR hidden_at IS NOT NULL);
ALTER TABLE nep.reports
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    ADD COLUMN resolved_at timestamptz;

CREATE TABLE nep.admin_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id uuid NOT NULL,
    action text NOT NULL,
    target_id uuid NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose StatementBegin
CREATE FUNCTION public.nep_admin(p_actor uuid, p_action text, p_target uuid, p_data jsonb, p_offset int)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    changed uuid;
    gem nep.gems;
    zone uuid;
    lat float8;
    lon float8;
    expiry timestamptz;
    now_at timestamptz := clock_timestamp();
    restricted boolean;
BEGIN
    -- Hold the operator's role for the transaction so a concurrent demotion cannot pass a stale check.
    PERFORM 1 FROM nep.account_roles WHERE user_id = p_actor AND role = 'admin' FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'NOT_FOUND';
    END IF;
    IF p_offset IS NULL OR p_offset NOT BETWEEN 0 AND 10000 THEN
        RAISE EXCEPTION 'INVALID_INPUT';
    END IF;

    CASE p_action
    WHEN 'monitor' THEN
        RETURN jsonb_build_object(
            'active_gems', (SELECT count(*) FROM nep.gems WHERE hidden_at IS NULL AND deleted_at IS NULL AND expires_at > now_at),
            'open_reports', (SELECT count(*) FROM nep.reports WHERE resolved_at IS NULL),
            'users', (SELECT count(*) FROM auth.users),
            'recent_actions', (SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY a.id DESC), '[]'::jsonb)
                FROM (SELECT id, actor_id, action, target_id, occurred_at FROM nep.admin_audit ORDER BY id DESC LIMIT 20) a)
        );
    WHEN 'list_gems' THEN
        RETURN (SELECT coalesce(jsonb_agg(to_jsonb(g) ORDER BY g.created_at DESC, g.id DESC), '[]'::jsonb)
            FROM (SELECT id, category, message, latitude, longitude, created_at, expires_at, hidden_at, deleted_at,
                         author_id IS NULL AS seeded
                  FROM nep.gems ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET p_offset) g);
    WHEN 'list_reports' THEN
        RETURN (SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY r.resolved_at IS NOT NULL, r.reported_at DESC, r.id DESC), '[]'::jsonb)
            FROM (SELECT r.id, r.gem_id, r.reason, r.reported_at, r.resolved_at, g.message,
                         g.deleted_at IS NOT NULL AS gem_deleted
                  FROM nep.reports r JOIN nep.gems g ON g.id = r.gem_id
                  ORDER BY r.resolved_at IS NOT NULL, r.reported_at DESC, r.id DESC LIMIT 50 OFFSET p_offset) r);
    WHEN 'list_users' THEN
        RETURN (SELECT coalesce(jsonb_agg(to_jsonb(u) ORDER BY u.id), '[]'::jsonb)
            FROM (SELECT a.id, p.username, coalesce(r.role = 'guest', false) AS restricted FROM auth.users a
                  LEFT JOIN nep.user_profiles p ON p.account_id = a.id
                  LEFT JOIN nep.account_roles r ON r.user_id = a.id
                  WHERE r.role IS DISTINCT FROM 'admin'
                  ORDER BY a.id LIMIT 50 OFFSET p_offset) u);
    WHEN 'create_gem', 'update_gem' THEN
        IF p_action = 'update_gem' THEN
            SELECT * INTO gem FROM nep.gems WHERE id = p_target AND deleted_at IS NULL FOR UPDATE;
            IF NOT FOUND THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
        END IF;
        lat := (p_data->>'latitude')::float8;
        lon := (p_data->>'longitude')::float8;
        expiry := coalesce((p_data->>'expires_at')::timestamptz, gem.expires_at, now_at + interval '24 hours');
        IF lat IS NULL OR NOT (lat BETWEEN -90 AND 90) OR lon IS NULL OR NOT (lon BETWEEN -180 AND 180)
           OR p_data->>'category' IS NULL OR p_data->>'category' NOT IN ('scenery', 'food', 'story', 'other')
           OR coalesce(char_length(btrim(p_data->>'message')), 0) NOT BETWEEN 1 AND 280 THEN
            RAISE EXCEPTION 'INVALID_INPUT';
        END IF;
        IF (p_action = 'create_gem' OR expiry IS DISTINCT FROM gem.expires_at)
           AND (expiry <= now_at OR expiry > coalesce(gem.created_at, now_at) + interval '720 hours') THEN
            RAISE EXCEPTION 'INVALID_EXPIRY';
        END IF;
        zone := gem.zone_id;
        IF lat IS DISTINCT FROM gem.latitude OR lon IS DISTINCT FROM gem.longitude THEN
            SELECT z.id INTO zone FROM nep.zones z
            WHERE z.active AND nep.distance_m(z.latitude, z.longitude, lat, lon) <= z.radius_m
            ORDER BY z.id LIMIT 1 FOR SHARE;
            IF NOT FOUND THEN RAISE EXCEPTION 'OUTSIDE_ZONE'; END IF;
        END IF;
        IF p_action = 'create_gem' THEN
            INSERT INTO nep.gems (zone_id, latitude, longitude, category, message, created_at, original_expiry, expires_at)
            VALUES (zone, lat, lon, p_data->>'category', p_data->>'message', now_at, expiry, expiry)
            RETURNING id INTO changed;
        ELSE
            UPDATE nep.gems SET zone_id = zone, latitude = lat, longitude = lon, category = p_data->>'category',
                message = p_data->>'message', expires_at = expiry WHERE id = p_target RETURNING id INTO changed;
        END IF;
    WHEN 'delete_gem' THEN
        UPDATE nep.gems SET hidden_at = coalesce(hidden_at, now_at), deleted_at = now_at
        WHERE id = p_target AND deleted_at IS NULL RETURNING id INTO changed;
    WHEN 'review_report' THEN
        IF jsonb_typeof(p_data->'resolved') IS DISTINCT FROM 'boolean' THEN RAISE EXCEPTION 'INVALID_INPUT'; END IF;
        UPDATE nep.reports SET resolved_at = CASE WHEN (p_data->>'resolved')::boolean THEN coalesce(resolved_at, now_at) END
        WHERE id = p_target RETURNING id INTO changed;
        p_action := CASE WHEN (p_data->>'resolved')::boolean THEN 'resolve_report' ELSE 'reopen_report' END;
    WHEN 'set_user_access' THEN
        IF jsonb_typeof(p_data->'restricted') IS DISTINCT FROM 'boolean' THEN RAISE EXCEPTION 'INVALID_INPUT'; END IF;
        IF coalesce(public.nep_account_role(p_target), '') NOT IN ('user', 'guest') THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
        PERFORM 1 FROM auth.users WHERE id = p_target FOR KEY SHARE;
        IF NOT FOUND THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
        restricted := (p_data->>'restricted')::boolean;
        INSERT INTO nep.account_roles AS roles (user_id, role)
        VALUES (p_target, CASE WHEN restricted THEN 'guest' ELSE 'user' END)
        ON CONFLICT (user_id) DO UPDATE SET role = EXCLUDED.role WHERE roles.role <> 'admin'
        RETURNING user_id INTO changed;
        p_action := CASE WHEN restricted THEN 'restrict_user' ELSE 'restore_user' END;
    ELSE
        RAISE EXCEPTION 'INVALID_INPUT';
    END CASE;
    IF changed IS NULL THEN RAISE EXCEPTION 'NOT_FOUND'; END IF;
    INSERT INTO nep.admin_audit (actor_id, action, target_id) VALUES (p_actor, p_action, changed);
    RETURN jsonb_build_object('id', changed);
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_admin(uuid,text,uuid,jsonb,int) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_admin(uuid,text,uuid,jsonb,int) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM nep.admin_audit) THEN
        RAISE EXCEPTION 'Cannot roll back while operator audit records exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP FUNCTION public.nep_admin(uuid,text,uuid,jsonb,int);
DROP TABLE nep.admin_audit;
ALTER TABLE nep.reports DROP COLUMN id, DROP COLUMN resolved_at;
ALTER TABLE nep.gems DROP CONSTRAINT deleted_gems_are_hidden, DROP COLUMN deleted_at;
NOTIFY pgrst, 'reload schema';
