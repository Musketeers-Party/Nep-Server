-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION public.nep_metrics() RETURNS jsonb
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT jsonb_build_object(
        'active_gems', (SELECT count(*) FROM nep.gems WHERE hidden_at IS NULL AND deleted_at IS NULL AND expires_at > now()),
        'open_reports', (SELECT count(*) FROM nep.reports WHERE resolved_at IS NULL),
        'users', (SELECT count(*) FROM auth.users)
    );
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION public.nep_metrics() FROM PUBLIC, anon, authenticated;
GRANT EXECUTE ON FUNCTION public.nep_metrics() TO service_role;

-- +goose Down
DROP FUNCTION public.nep_metrics();
