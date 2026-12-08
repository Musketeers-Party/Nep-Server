-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION public.nep_change_password(p_id uuid, p_current_hash text, p_new_hash text)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    WITH changed AS (
        UPDATE nep.accounts SET password_hash = p_new_hash
        WHERE id = p_id AND password_hash = p_current_hash
        RETURNING 1
    )
    SELECT EXISTS (SELECT 1 FROM changed);
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION public.nep_change_password(uuid,text,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_change_password(uuid,text,text) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
DROP FUNCTION public.nep_change_password(uuid,text,text);
NOTIFY pgrst, 'reload schema';
