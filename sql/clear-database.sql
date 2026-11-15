-- Destructively clear every table in the public schema, including tables
-- referenced by those tables. Table definitions are preserved.
BEGIN;

DO $$
DECLARE
    table_list TEXT;
BEGIN
    IF current_database() <> 'routerunnerdb' THEN
        RAISE EXCEPTION 'clear-database.sql must run against routerunnerdb, not %',
            current_database();
    END IF;

    SELECT string_agg(format('%I.%I', schemaname, tablename), ', ')
    INTO table_list
    FROM pg_tables
    WHERE schemaname = 'public';

    IF table_list IS NOT NULL THEN
        -- CASCADE includes any FK-dependent tables outside this schema list;
        -- foreign-key constraints remain enabled.
        EXECUTE 'TRUNCATE TABLE ' || table_list || ' RESTART IDENTITY CASCADE';
    END IF;
END;
$$;

COMMIT;
