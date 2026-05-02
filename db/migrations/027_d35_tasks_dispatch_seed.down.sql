-- 023e_tasks_dispatch_seed.down.sql
-- Dev-only rollback. Removes seed rows then drops columns.

DELETE FROM agent_tokens WHERE token_id='agt_system_d35_resolver';
DELETE FROM areas        WHERE area_id ='area_system';
DELETE FROM users        WHERE user_id ='usr_system';

DROP INDEX IF EXISTS idx_tasks_dispatch_quality;
ALTER TABLE tasks DROP COLUMN IF EXISTS dispatch_metadata;
ALTER TABLE tasks DROP COLUMN IF EXISTS dispatch_quality;
ALTER TABLE tasks DROP COLUMN IF EXISTS dispatch_question;
