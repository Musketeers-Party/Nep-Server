BEGIN;
DO $$
DECLARE
    author uuid := gen_random_uuid();
    visitor uuid := gen_random_uuid();
    request_id uuid := gen_random_uuid();
    zone uuid;
    gem_id uuid;
    first_pin jsonb;
    vote jsonb;
    fix jsonb;
    public_pin jsonb;
    new_account jsonb;
    local_id uuid;
    avatar_update jsonb;
    test_username text := 'test-' || left(request_id::text, 8);
BEGIN
    ASSERT NOT has_function_privilege('anon', 'public.nep_unlock(uuid,uuid,jsonb)', 'EXECUTE');
    ASSERT NOT has_function_privilege('authenticated', 'public.nep_nearby(jsonb)', 'EXECUTE');
    ASSERT NOT has_table_privilege('anon', 'public.nep_accounts', 'SELECT');
    ASSERT has_function_privilege('service_role', 'public.nep_unlock(uuid,uuid,jsonb)', 'EXECUTE');
    ASSERT NOT has_function_privilege('anon', 'public.nep_create_account(text,text)', 'EXECUTE');
    new_account := public.nep_create_account(test_username, 'fixture-hash');
    ASSERT new_account->>'username' = test_username AND new_account->>'id' IS NOT NULL;
    local_id := (new_account->>'id')::uuid;
    ASSERT new_account->>'anonymous' = 'false' AND NOT (new_account ? 'password_hash');
    ASSERT EXISTS (SELECT 1 FROM public.nep_accounts WHERE id = local_id AND role = 'user');
    ASSERT NOT has_column_privilege('authenticated', 'public.nep_accounts', 'role', 'SELECT');
    UPDATE nep.accounts SET role = 'admin' WHERE id = local_id;
    ASSERT EXISTS (SELECT 1 FROM public.nep_accounts WHERE id = local_id AND role = 'admin');
    ASSERT NOT has_function_privilege('authenticated', 'public.nep_change_password(uuid,text,text)', 'EXECUTE');
    ASSERT NOT public.nep_change_password(local_id, 'wrong-hash', 'updated-hash');
    ASSERT public.nep_change_password(local_id, 'fixture-hash', 'updated-hash');
    ASSERT NOT public.nep_change_password(local_id, 'fixture-hash', 'stale-update');
    ASSERT EXISTS (SELECT 1 FROM nep.accounts WHERE id = local_id AND password_hash = 'updated-hash');
    BEGIN
        PERFORM public.nep_create_account(test_username, 'another-fixture-hash');
        RAISE EXCEPTION 'expected duplicate username';
    EXCEPTION WHEN unique_violation THEN
        NULL;
    END;
    ASSERT NOT has_function_privilege('anon', 'public.nep_register_account(text,text,text)', 'EXECUTE');
    new_account := public.nep_register_account('', test_username || '@example.org', 'fixture-hash');
    ASSERT new_account->>'email' = test_username || '@example.org' AND NOT (new_account ? 'username');
    ASSERT NOT (new_account ? 'password_hash');
    ASSERT EXISTS (SELECT 1 FROM public.nep_accounts WHERE email = new_account->>'email' AND username IS NULL);
    BEGIN
        PERFORM public.nep_register_account('different-' || test_username, new_account->>'email', 'fixture-hash');
        RAISE EXCEPTION 'expected duplicate email';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'EMAIL_TAKEN', SQLERRM;
    END;
    BEGIN
        PERFORM public.nep_register_account(test_username, '', 'fixture-hash');
        RAISE EXCEPTION 'expected duplicate username';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'USERNAME_TAKEN', SQLERRM;
    END;
    ASSERT NOT has_function_privilege('authenticated', 'public.nep_set_avatar(uuid,boolean,text)', 'EXECUTE');
    ASSERT public.nep_update_username(local_id, true, test_username || '-new')->>'username' = test_username || '-new';
    ASSERT EXISTS (SELECT 1 FROM nep.accounts WHERE id = local_id AND username = test_username || '-new');
    ASSERT public.nep_update_username(local_id, false, 'anonymous-name')->>'username' = 'anonymous-name';
    ASSERT public.nep_user_profile(local_id, true)->>'username' = test_username || '-new';
    avatar_update := public.nep_set_avatar(local_id, true, 'accounts/first.png');
    ASSERT avatar_update->'profile'->>'avatar_key' = 'accounts/first.png';
    ASSERT avatar_update->>'previous_avatar_key' IS NULL;
    avatar_update := public.nep_set_avatar(local_id, true, 'accounts/second.png');
    ASSERT avatar_update->>'previous_avatar_key' = 'accounts/first.png';
    ASSERT public.nep_user_profile(local_id, true)->>'avatar_key' = 'accounts/second.png';
    ASSERT NOT (public.nep_user_profile(local_id, false) ? 'avatar_key');
    INSERT INTO nep.zones (name,latitude,longitude,radius_m)
    VALUES ('fixture ' || request_id,10.2,106.2,100) RETURNING id INTO zone;
    fix := jsonb_build_object('latitude',10.2,'longitude',106.2,'accuracy_m',5,'captured_at',clock_timestamp());
    first_pin := public.nep_post(author, request_id, 'story','Test message',fix);
    gem_id := (first_pin->>'id')::uuid;
    ASSERT first_pin = public.nep_post(author, request_id, 'story','Test message',fix);
    BEGIN
        PERFORM public.nep_post(author, request_id, 'story','Different message',fix);
        RAISE EXCEPTION 'expected idempotency conflict';
    EXCEPTION WHEN raise_exception THEN
        ASSERT SQLERRM = 'IDEMPOTENCY_CONFLICT', SQLERRM;
    END;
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
    UPDATE nep.gems SET hidden_at=clock_timestamp() WHERE id=gem_id;
    ASSERT NOT EXISTS (SELECT 1 FROM jsonb_array_elements(public.nep_nearby(fix)) WHERE value->>'id'=gem_id::text);
END $$;
ROLLBACK;
