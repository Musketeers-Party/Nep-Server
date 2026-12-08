-- +goose Up
ALTER TABLE nep.accounts
    ALTER COLUMN username DROP NOT NULL,
    ADD COLUMN email text CONSTRAINT accounts_email_key UNIQUE,
    ADD CONSTRAINT accounts_has_identifier CHECK (username IS NOT NULL OR email IS NOT NULL),
    ADD CONSTRAINT accounts_email_normalized CHECK (email <> '' AND email = lower(email));

CREATE OR REPLACE VIEW public.nep_accounts AS
SELECT id, username, password_hash, email FROM nep.accounts;

-- +goose StatementBegin
CREATE FUNCTION public.nep_register_account(p_username text, p_email text, p_hash text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    created jsonb;
    constraint_name text;
BEGIN
    INSERT INTO nep.accounts (username, email, password_hash)
    VALUES (nullif(p_username, ''), nullif(p_email, ''), p_hash)
    RETURNING jsonb_strip_nulls(jsonb_build_object(
        'id', id, 'username', username, 'email', email, 'anonymous', false
    )) INTO created;
    RETURN created;
EXCEPTION WHEN unique_violation THEN
    GET STACKED DIAGNOSTICS constraint_name = CONSTRAINT_NAME;
    CASE constraint_name
        WHEN 'accounts_username_key' THEN RAISE EXCEPTION 'USERNAME_TAKEN';
        WHEN 'accounts_email_key' THEN RAISE EXCEPTION 'EMAIL_TAKEN';
        ELSE RAISE;
    END CASE;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.nep_register_account(text,text,text) FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_register_account(text,text,text) TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM nep.accounts WHERE email IS NOT NULL) THEN
        RAISE EXCEPTION 'Cannot roll back auth email while accounts use email';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP FUNCTION public.nep_register_account(text,text,text);
DROP VIEW public.nep_accounts;
ALTER TABLE nep.accounts DROP CONSTRAINT accounts_has_identifier;
ALTER TABLE nep.accounts
    ALTER COLUMN username SET NOT NULL,
    DROP COLUMN email;
CREATE VIEW public.nep_accounts AS SELECT id, username, password_hash FROM nep.accounts;
REVOKE ALL ON public.nep_accounts FROM PUBLIC, anon, authenticated;
GRANT SELECT ON public.nep_accounts TO service_role;
NOTIFY pgrst, 'reload schema';
