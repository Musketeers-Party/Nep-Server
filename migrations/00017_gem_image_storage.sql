-- +goose Up
-- Keep pre-migration pictures readable until their owners replace them.
ALTER TABLE nep.gem_images
    ALTER COLUMN data DROP NOT NULL,
    ADD COLUMN object_key text,
    ADD CONSTRAINT gem_image_source CHECK (num_nonnulls(data, object_key) = 1),
    ADD CONSTRAINT gem_image_key CHECK (
        object_key IS NULL OR (
            split_part(object_key, '/', 1) = gem_id::text
            AND object_key ~ '^[a-f0-9-]+/[a-f0-9-]{36}\.(png|jpeg)$'
            AND split_part(object_key, '.', 2) = split_part(content_type, '/', 2)
        )
    );

ALTER FUNCTION public.nep_set_gem_image(uuid,uuid,text,text) SET SCHEMA nep;
ALTER FUNCTION public.nep_get_gem_image(uuid,uuid) SET SCHEMA nep;
REVOKE EXECUTE ON FUNCTION nep.nep_set_gem_image(uuid,uuid,text,text), nep.nep_get_gem_image(uuid,uuid) FROM service_role;

-- +goose StatementBegin
CREATE FUNCTION public.nep_check_gem_image_upload(p_user uuid, p_id uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM 1 FROM nep.gems WHERE id = p_id AND author_id = p_user
        AND hidden_at IS NULL AND expires_at > clock_timestamp() FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION 'GEM_UNAVAILABLE'; END IF;
    IF NOT nep.pro_active(p_user, clock_timestamp()) THEN RAISE EXCEPTION 'PRO_PASS_REQUIRED'; END IF;
    RETURN true;
END;
$$;

CREATE FUNCTION public.nep_set_gem_image(p_user uuid, p_id uuid, p_content_type text, p_key text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    previous text;
BEGIN
    -- Lock the Gem again after S3 acknowledges the upload, serializing concurrent replacements.
    PERFORM public.nep_check_gem_image_upload(p_user, p_id);
    SELECT object_key INTO previous FROM nep.gem_images WHERE gem_id = p_id;
    INSERT INTO nep.gem_images (gem_id, content_type, object_key) VALUES (p_id, p_content_type, p_key)
    ON CONFLICT (gem_id) DO UPDATE SET content_type = EXCLUDED.content_type, object_key = EXCLUDED.object_key, data = NULL;
    RETURN jsonb_build_object('previous_key', previous);
END;
$$;

CREATE FUNCTION public.nep_get_gem_image(p_user uuid, p_id uuid)
RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT jsonb_strip_nulls(jsonb_build_object(
        'content_type', i.content_type, 'object_key', i.object_key, 'data', encode(i.data, 'base64')
    ))
    FROM nep.gem_images i JOIN nep.gems g ON g.id = i.gem_id
    WHERE g.id = p_id AND g.hidden_at IS NULL AND g.expires_at > statement_timestamp()
        AND (g.author_id = p_user OR EXISTS (SELECT FROM nep.unlocks WHERE gem_id = p_id AND user_id = p_user));
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_check_gem_image_upload(uuid,uuid), public.nep_set_gem_image(uuid,uuid,text,text),
    public.nep_get_gem_image(uuid,uuid) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_check_gem_image_upload(uuid,uuid), public.nep_set_gem_image(uuid,uuid,text,text),
    public.nep_get_gem_image(uuid,uuid) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- SET NOT NULL prevents dropping keys for pictures that only exist in S3.
ALTER TABLE nep.gem_images ALTER COLUMN data SET NOT NULL, DROP COLUMN object_key;
DROP FUNCTION public.nep_set_gem_image(uuid,uuid,text,text), public.nep_get_gem_image(uuid,uuid),
    public.nep_check_gem_image_upload(uuid,uuid);
ALTER FUNCTION nep.nep_set_gem_image(uuid,uuid,text,text) SET SCHEMA public;
ALTER FUNCTION nep.nep_get_gem_image(uuid,uuid) SET SCHEMA public;
GRANT EXECUTE ON FUNCTION public.nep_set_gem_image(uuid,uuid,text,text), public.nep_get_gem_image(uuid,uuid) TO service_role;
NOTIFY pgrst, 'reload schema';
