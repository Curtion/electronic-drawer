-- Preserve version history while giving both legacy and fresh databases
-- the same generated primary key.
ALTER TABLE schema_migrations
    DROP CONSTRAINT schema_migrations_pkey,
    ADD COLUMN id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    ADD UNIQUE (version);
