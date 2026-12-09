-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION nep.provision_auth_user()
RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    INSERT INTO nep.user_profiles (account_id) VALUES (NEW.id);
    INSERT INTO nep.account_roles (user_id, role) VALUES (NEW.id, 'user');
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION nep.provision_auth_user() FROM PUBLIC, anon, authenticated, service_role;

CREATE TRIGGER nep_provision_auth_user
AFTER INSERT ON auth.users
FOR EACH ROW EXECUTE FUNCTION nep.provision_auth_user();

-- +goose Down
DROP TRIGGER nep_provision_auth_user ON auth.users;
DROP FUNCTION nep.provision_auth_user();
