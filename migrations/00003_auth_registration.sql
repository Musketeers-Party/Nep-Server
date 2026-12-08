-- +goose Up
DROP FUNCTION public.nep_create_account(text,text);
-- +goose StatementBegin
CREATE FUNCTION public.nep_create_account(p_username text, p_hash text)
RETURNS jsonb LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    INSERT INTO nep.accounts (username, password_hash) VALUES (p_username, p_hash)
    RETURNING jsonb_build_object('id', id, 'username', username, 'anonymous', false);
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION public.nep_create_account(text,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_create_account(text,text) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
DROP FUNCTION public.nep_create_account(text,text);
-- +goose StatementBegin
CREATE FUNCTION public.nep_create_account(p_username text, p_hash text)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    INSERT INTO nep.accounts (username, password_hash) VALUES (p_username, p_hash) RETURNING true;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION public.nep_create_account(text,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_create_account(text,text) TO service_role;
NOTIFY pgrst, 'reload schema';
