ALTER TABLE clash_config ADD COLUMN acceleration_domain TEXT NOT NULL DEFAULT '';
PRAGMA user_version = 12;
