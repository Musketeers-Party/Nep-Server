-- +goose Up
ALTER TABLE nep.accounts
    ADD COLUMN role text NOT NULL DEFAULT 'user'
    CONSTRAINT accounts_role_check CHECK (role IN ('guest', 'user', 'admin'));

CREATE OR REPLACE VIEW public.nep_accounts AS
SELECT id, username, password_hash, email, role FROM nep.accounts;
REVOKE ALL ON public.nep_accounts FROM PUBLIC, anon, authenticated;
GRANT SELECT ON public.nep_accounts TO service_role;
NOTIFY pgrst, 'reload schema';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM nep.accounts WHERE role <> 'user') THEN
        RAISE EXCEPTION 'Cannot roll back RBAC while non-default account roles exist';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP VIEW public.nep_accounts;
ALTER TABLE nep.accounts DROP COLUMN role;
CREATE VIEW public.nep_accounts AS
SELECT id, username, password_hash, email FROM nep.accounts;
REVOKE ALL ON public.nep_accounts FROM PUBLIC, anon, authenticated;
GRANT SELECT ON public.nep_accounts TO service_role;
NOTIFY pgrst, 'reload schema';
