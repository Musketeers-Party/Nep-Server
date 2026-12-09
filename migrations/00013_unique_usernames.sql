-- +goose Up
CREATE UNIQUE INDEX user_profiles_username_unique
    ON nep.user_profiles (lower(btrim(username)));

-- +goose StatementBegin
CREATE FUNCTION public.nep_username_available(p_username text)
RETURNS boolean LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT NOT EXISTS (
        SELECT 1 FROM nep.user_profiles WHERE lower(btrim(username)) = p_username
    );
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_username_available(text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_username_available(text) TO service_role;

-- +goose Down
DROP FUNCTION public.nep_username_available(text);
DROP INDEX nep.user_profiles_username_unique;
