-- 030_users_auth_provider.down.sql
ALTER TABLE users DROP COLUMN IF EXISTS auth_provider;
