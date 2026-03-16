-- 001_initial_schema.down.sql
-- Reverse of 001_initial_schema.up.sql. Drop in dependency order.

DROP TABLE IF EXISTS idempotency_records;
DROP TABLE IF EXISTS review_acl;
DROP TABLE IF EXISTS auth_registry;
DROP TABLE IF EXISTS execution_event_logs;
DROP TABLE IF EXISTS review_records;
DROP TABLE IF EXISTS artifacts;
DROP TABLE IF EXISTS seats;
DROP TABLE IF EXISTS room_instances;
DROP TABLE IF EXISTS tasks;
DROP TABLE IF EXISTS room_definitions;
DROP TABLE IF EXISTS petals;
DROP TABLE IF EXISTS workflow_templates;
DROP TABLE IF EXISTS node_templates;
DROP TABLE IF EXISTS cell_specs;
DROP TABLE IF EXISTS skill_specs;

DROP TYPE IF EXISTS auth_status;
DROP TYPE IF EXISTS event_entity;
DROP TYPE IF EXISTS event_emitter;
DROP TYPE IF EXISTS review_decision;
DROP TYPE IF EXISTS node_type;
DROP TYPE IF EXISTS asset_status;
DROP TYPE IF EXISTS seat_status;
DROP TYPE IF EXISTS room_instance_status;
DROP TYPE IF EXISTS task_status;
