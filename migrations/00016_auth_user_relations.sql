-- +goose Up
ALTER TABLE nep.user_profiles ADD CONSTRAINT user_profiles_account_id_fkey
    FOREIGN KEY (account_id) REFERENCES auth.users(id) ON DELETE CASCADE NOT VALID;

-- Accounts created before the signup trigger may have no profile yet.
INSERT INTO nep.user_profiles (account_id)
SELECT u.id FROM auth.users u
WHERE NOT EXISTS (SELECT FROM nep.user_profiles p WHERE p.account_id = u.id)
ON CONFLICT (account_id) DO NOTHING;

-- Deleting an unlock cascades to ratings and reports. Require explicit cleanup.
ALTER TABLE nep.unlocks ADD CONSTRAINT unlocks_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE RESTRICT NOT VALID;
CREATE INDEX unlocks_user_id_idx ON nep.unlocks (user_id);

-- Keep the paid session ID for webhook deduplication after account deletion.
ALTER TABLE nep.pro_payments ALTER COLUMN user_id DROP NOT NULL,
    ADD CONSTRAINT pro_payments_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE SET NULL NOT VALID;
CREATE INDEX pro_payments_user_id_idx ON nep.pro_payments (user_id);

-- Enforce new writes even if historical rows refer to deleted Auth accounts.
-- +goose StatementBegin
DO $$
DECLARE
    fk record;
BEGIN
    FOR fk IN
        SELECT conrelid::regclass AS relation, conname
        FROM pg_constraint
        WHERE connamespace = 'nep'::regnamespace
          AND conname IN ('user_profiles_account_id_fkey', 'unlocks_user_id_fkey', 'pro_payments_user_id_fkey')
    LOOP
        BEGIN
            EXECUTE format('ALTER TABLE %s VALIDATE CONSTRAINT %I', fk.relation, fk.conname);
        EXCEPTION WHEN foreign_key_violation THEN
            RAISE WARNING 'Review historical rows in % before validating %', fk.relation, fk.conname;
        END;
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- SET NOT NULL fails safely if any payment has already been detached.
ALTER TABLE nep.pro_payments DROP CONSTRAINT pro_payments_user_id_fkey, ALTER COLUMN user_id SET NOT NULL;
ALTER TABLE nep.unlocks DROP CONSTRAINT unlocks_user_id_fkey;
ALTER TABLE nep.user_profiles DROP CONSTRAINT user_profiles_account_id_fkey;
DROP INDEX nep.unlocks_user_id_idx, nep.pro_payments_user_id_idx;
