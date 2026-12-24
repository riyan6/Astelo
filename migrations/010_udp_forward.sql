-- Historical routes remain TCP-only; persisted snapshot bytes and hashes are not rewritten.
ALTER TABLE rules ADD COLUMN udp INTEGER NOT NULL DEFAULT 0 CHECK (udp IN (0, 1));
ALTER TABLE agents ADD COLUMN udp_capable INTEGER NOT NULL DEFAULT 0 CHECK (udp_capable IN (0, 1));
PRAGMA user_version = 10;
