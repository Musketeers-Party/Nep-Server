-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nep.provision_auth_user()
RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    signup_username text;
BEGIN
    IF NEW.raw_user_meta_data ? 'username' THEN
        signup_username := lower(btrim(NEW.raw_user_meta_data->>'username'));
        IF jsonb_typeof(NEW.raw_user_meta_data->'username') <> 'string'
            OR signup_username IS NULL
            OR signup_username !~ '^[a-z0-9][a-z0-9_.-]{2,31}$' THEN
            RAISE EXCEPTION 'Invalid signup username' USING ERRCODE = '22023';
        END IF;
    END IF;

    INSERT INTO nep.user_profiles (account_id, username) VALUES (NEW.id, signup_username);
    INSERT INTO nep.account_roles (user_id, role) VALUES (NEW.id, 'user');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION nep.provision_auth_user()
RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    INSERT INTO nep.user_profiles (account_id) VALUES (NEW.id);
    INSERT INTO nep.account_roles (user_id, role) VALUES (NEW.id, 'user');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
