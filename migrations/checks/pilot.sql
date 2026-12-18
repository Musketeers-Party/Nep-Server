BEGIN;
DO $$
DECLARE
    author uuid := gen_random_uuid();
    visitor uuid := gen_random_uuid();
    request_id uuid := gen_random_uuid();
    zone uuid;
    gem_id uuid;
    first_pin jsonb;
    custom_pin jsonb;
    custom_expiry timestamptz;
    custom_id uuid;
    vote jsonb;
    fix jsonb;
    public_pin jsonb;
    avatar_update jsonb;
    staff_gem uuid;
    report_id uuid;
    operator_data jsonb;
    operator_gem jsonb := '{"latitude":10.2,"longitude":106.2,"category":"story","message":"Operator seed"}';
    test_username text := 'test-' || left(request_id::text, 8);
BEGIN
    ASSERT NOT has_function_privilege('anon', 'public.nep_unlock(uuid,uuid,jsonb)', 'EXECUTE');
    ASSERT NOT has_function_privilege('authenticated', 'public.nep_nearby(jsonb)', 'EXECUTE');
    ASSERT has_function_privilege('service_role', 'public.nep_unlock(uuid,uuid,jsonb)', 'EXECUTE');
    ASSERT NOT has_function_privilege('anon', 'public.nep_admin(uuid,text,uuid,jsonb,int)', 'EXECUTE');
    ASSERT NOT has_function_privilege('authenticated', 'public.nep_admin(uuid,text,uuid,jsonb,int)', 'EXECUTE');
    ASSERT has_function_privilege('service_role', 'public.nep_admin(uuid,text,uuid,jsonb,int)', 'EXECUTE');
    ASSERT to_regclass('public.nep_accounts') IS NULL AND to_regclass('nep.accounts') IS NULL;
    ASSERT to_regprocedure('public.nep_register_account(text,text,text)') IS NULL;
    ASSERT to_regprocedure('public.nep_change_password(uuid,text,text)') IS NULL;
    ASSERT to_regprocedure('public.nep_set_avatar(uuid,boolean,text)') IS NULL;
    ASSERT to_regprocedure('public.nep_post(uuid,uuid,text,text,jsonb,boolean,timestamp with time zone)') IS NULL;
    ASSERT NOT has_function_privilege('authenticated', 'public.nep_account_role(uuid)', 'EXECUTE');
    ASSERT public.nep_account_role(author) IS NULL;
    ASSERT NOT has_function_privilege('authenticated', 'nep.provision_auth_user()', 'EXECUTE');
    BEGIN
        INSERT INTO auth.users (id, raw_user_meta_data) VALUES (visitor, '{"username":"  "}');
        RAISE EXCEPTION 'Expected signup with a blank username to fail';
    EXCEPTION WHEN invalid_parameter_value THEN
        ASSERT NOT EXISTS (SELECT FROM auth.users WHERE id = visitor);
    END;
    INSERT INTO auth.users (id, email, raw_user_meta_data) VALUES
        (author, test_username || '@example.org', '{"role":"admin","username":" New_User "}'),
        (visitor, NULL, NULL);
    ASSERT (SELECT count(*) FROM nep.user_profiles WHERE account_id IN (author, visitor)) = 2;
    ASSERT (SELECT username FROM nep.user_profiles WHERE account_id = author) = 'new_user';
    ASSERT (SELECT username FROM nep.user_profiles WHERE account_id = visitor) IS NULL;
    ASSERT (SELECT count(*) FROM nep.account_roles WHERE user_id IN (author, visitor) AND role = 'user') = 2;
    ASSERT public.nep_account_role(author) = 'user' AND public.nep_account_role(visitor) = 'user';
    UPDATE nep.account_roles SET role = 'admin' WHERE user_id = author;
    ASSERT public.nep_account_role(author) = 'admin';
    ASSERT public.nep_update_username(author, 'display-name')->>'username' = 'display-name';
    ASSERT public.nep_user_profile(author)->>'email' = test_username || '@example.org';
    ASSERT NOT (public.nep_user_profile(visitor) ? 'email');
    avatar_update := public.nep_set_avatar(author, 'supabase/first.png');
    ASSERT avatar_update->'profile'->>'avatar_key' = 'supabase/first.png';
    ASSERT avatar_update->>'previous_avatar_key' IS NULL;
    avatar_update := public.nep_set_avatar(author, 'supabase/second.png');
    ASSERT avatar_update->>'previous_avatar_key' = 'supabase/first.png';
    ASSERT public.nep_user_profile(author)->>'avatar_key' = 'supabase/second.png';
    ASSERT NOT (public.nep_user_profile(visitor) ? 'avatar_key');
    INSERT INTO nep.zones (name,latitude,longitude,radius_m)
    VALUES ('fixture ' || request_id,10.2,106.2,100) RETURNING id INTO zone;
    fix := jsonb_build_object('latitude',10.2,'longitude',106.2,'accuracy_m',5,'captured_at',clock_timestamp());
    first_pin := public.nep_post(author, request_id, 'story','Test message',fix,NULL);
    gem_id := (first_pin->>'id')::uuid;
    ASSERT first_pin = public.nep_post(author, request_id, 'story','Test message',fix,NULL);
    ASSERT EXISTS (SELECT 1 FROM nep.gems WHERE id=gem_id AND author_id=author
        AND original_expiry=created_at + interval '24 hours');
    BEGIN
        PERFORM public.nep_post(author, request_id, 'story','Different message',fix,NULL);
        RAISE EXCEPTION 'expected idempotency conflict';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'IDEMPOTENCY_CONFLICT', SQLERRM;
    END;
    BEGIN
        PERFORM public.nep_post(gen_random_uuid(), gen_random_uuid(), 'story','Unknown author',fix,NULL);
        RAISE EXCEPTION 'expected foreign key rejection';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'UNAUTHORIZED', SQLERRM;
    END;
    custom_expiry := clock_timestamp() + interval '720 hours';
    custom_pin := public.nep_post(author, gen_random_uuid(), 'story','Long-lived test',fix,custom_expiry);
    custom_id := (custom_pin->>'id')::uuid;
    ASSERT (custom_pin->>'expires_at')::timestamptz = custom_expiry;
    ASSERT EXISTS (SELECT 1 FROM nep.gems WHERE id=custom_id AND author_id=author);
    BEGIN
        PERFORM public.nep_post(author, gen_random_uuid(), 'story','Too long',fix,clock_timestamp() + interval '721 hours');
        RAISE EXCEPTION 'expected expiry rejection';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'INVALID_EXPIRY', SQLERRM;
    END;
    BEGIN
        PERFORM public.nep_post(author, gen_random_uuid(), 'story','Already expired',fix,clock_timestamp());
        RAISE EXCEPTION 'expected expiry rejection';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'INVALID_EXPIRY', SQLERRM;
    END;
    PERFORM public.nep_unlock(visitor,custom_id,fix);
    vote := public.nep_rate(visitor,custom_id,'good');
    ASSERT EXISTS (SELECT 1 FROM nep.gems WHERE id=custom_id AND expires_at=created_at + interval '720 hours');
    SELECT value INTO public_pin FROM jsonb_array_elements(public.nep_nearby(fix)) WHERE value->>'id'=gem_id::text;
    ASSERT public_pin IS NOT NULL AND NOT (public_pin ? 'message') AND NOT (public_pin ? 'author_id');
    BEGIN
        PERFORM public.nep_rate(visitor, gem_id, 'good');
        RAISE EXCEPTION 'expected unlock gate';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'NOT_UNLOCKED', SQLERRM;
    END;
    BEGIN
        PERFORM public.nep_unlock(visitor, gem_id, fix || '{"accuracy_m":30}');
        RAISE EXCEPTION 'expected low accuracy';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'LOW_ACCURACY', SQLERRM;
    END;
    BEGIN
        PERFORM public.nep_unlock(visitor, gem_id, fix || '{"latitude":10.201}');
        RAISE EXCEPTION 'expected out of range';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'OUT_OF_RANGE', SQLERRM;
    END;
    ASSERT public.nep_unlock(visitor,gem_id,fix)->>'message' = 'Test message';
    vote := public.nep_rate(visitor, gem_id, 'good');
    ASSERT vote->>'recorded' = 'true';
    ASSERT (vote->>'expires_at')::timestamptz = (first_pin->>'expires_at')::timestamptz + interval '2 hours';
    ASSERT public.nep_rate(visitor, gem_id, 'good') = vote || '{"recorded":false}'::jsonb;
    ASSERT public.nep_report(visitor, gem_id, 'spam');
    ASSERT NOT public.nep_report(visitor, gem_id, 'spam');
    BEGIN
        PERFORM public.nep_admin(visitor, 'monitor', NULL, NULL, 0);
        RAISE EXCEPTION 'expected operator access check';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'NOT_FOUND', SQLERRM;
    END;
    staff_gem := (public.nep_admin(author, 'create_gem', NULL, operator_gem, 0)->>'id')::uuid;
    ASSERT EXISTS (SELECT 1 FROM nep.gems WHERE id = staff_gem AND author_id IS NULL
        AND expires_at = created_at + interval '24 hours');
    BEGIN
        PERFORM public.nep_admin(author, 'update_gem', staff_gem, operator_gem || '{"latitude":0}', 0);
        RAISE EXCEPTION 'expected moved Gem to require an approved zone';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'OUTSIDE_ZONE', SQLERRM;
    END;
    PERFORM public.nep_admin(author, 'update_gem', staff_gem, operator_gem || '{"message":"Edited by operator"}', 0);
    ASSERT public.nep_unlock(visitor, staff_gem, fix)->>'message' = 'Edited by operator';
    PERFORM public.nep_admin(author, 'delete_gem', staff_gem, NULL, 0);
    ASSERT NOT EXISTS (SELECT FROM jsonb_array_elements(public.nep_nearby(fix)) WHERE value->>'id' = staff_gem::text);
    BEGIN
        PERFORM public.nep_unlock(visitor, staff_gem, fix);
        RAISE EXCEPTION 'expected deleted Gem to be inaccessible even after unlock';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'GEM_UNAVAILABLE', SQLERRM;
    END;
    PERFORM public.nep_admin(author, 'delete_gem', gem_id, NULL, 0);
    SELECT value INTO operator_data FROM jsonb_array_elements(public.nep_admin(author, 'list_reports', NULL, NULL, 0))
    WHERE value->>'gem_id' = gem_id::text;
    ASSERT (operator_data->>'gem_deleted')::boolean AND NOT (operator_data ? 'user_id');
    report_id := (operator_data->>'id')::uuid;
    PERFORM public.nep_admin(author, 'review_report', report_id, '{"resolved":true}', 0);
    ASSERT EXISTS (SELECT FROM nep.reports WHERE id = report_id AND resolved_at IS NOT NULL);
    PERFORM public.nep_admin(author, 'review_report', report_id, '{"resolved":false}', 0);
    ASSERT EXISTS (SELECT FROM nep.reports WHERE id = report_id AND resolved_at IS NULL);
    PERFORM public.nep_admin(author, 'set_user_access', visitor, '{"restricted":true}', 0);
    ASSERT public.nep_account_role(visitor) = 'guest';
    SELECT value INTO operator_data FROM jsonb_array_elements(public.nep_admin(author, 'list_users', NULL, NULL, 0))
    WHERE value->>'id' = visitor::text;
    ASSERT (operator_data->>'restricted')::boolean AND NOT (operator_data ?| ARRAY['role','email']);
    PERFORM public.nep_admin(author, 'set_user_access', visitor, '{"restricted":false}', 0);
    ASSERT public.nep_account_role(visitor) = 'user';
    BEGIN
        PERFORM public.nep_admin(author, 'set_user_access', author, '{"restricted":true}', 0);
        RAISE EXCEPTION 'expected operator account to be protected';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'NOT_FOUND', SQLERRM;
    END;
    ASSERT (SELECT count(*) FROM nep.admin_audit WHERE actor_id = author) = 8;
    ASSERT EXISTS (SELECT FROM jsonb_array_elements(public.nep_admin(author, 'monitor', NULL, NULL, 0)->'recent_actions')
        WHERE value->>'target_id' = visitor::text AND value->>'action' = 'restore_user');
    UPDATE nep.gems SET hidden_at=clock_timestamp() WHERE id=gem_id;
    ASSERT NOT EXISTS (SELECT 1 FROM jsonb_array_elements(public.nep_nearby(fix)) WHERE value->>'id'=gem_id::text);
END $$;
ROLLBACK;
