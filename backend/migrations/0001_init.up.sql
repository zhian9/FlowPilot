-- 0001_init: baseline migration.
--
-- P0 only establishes the migration pipeline (golang-migrate creates and
-- owns the schema_migrations table). Business tables are added by the
-- migrations introduced with their modules in P1-P4, following
-- docs/database.md.

SELECT 1;
