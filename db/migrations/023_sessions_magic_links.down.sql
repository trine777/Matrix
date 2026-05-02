-- 023_sessions_magic_links.down.sql · revert D36 schema additions.

DROP INDEX IF EXISTS idx_topics_creator;
ALTER TABLE topics DROP CONSTRAINT IF EXISTS topics_visibility_chk;
ALTER TABLE topics DROP COLUMN     IF EXISTS visibility;
ALTER TABLE topics DROP COLUMN     IF EXISTS created_by_user_id;

DROP INDEX IF EXISTS idx_magic_link_alive;
DROP INDEX IF EXISTS idx_magic_link_email;
DROP TABLE IF EXISTS magic_link_tokens;

DROP INDEX IF EXISTS idx_sessions_active;
DROP INDEX IF EXISTS idx_sessions_user;
DROP TABLE IF EXISTS sessions;
