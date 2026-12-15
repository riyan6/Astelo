CREATE TABLE clash_config (
  singleton INTEGER PRIMARY KEY CHECK(singleton = 1),
  revision INTEGER NOT NULL,
  payload BLOB
);
INSERT INTO clash_config VALUES (1, 0, NULL);

CREATE TABLE clash_links (
  subscription_id TEXT PRIMARY KEY NOT NULL,
  nonce TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE
);
-- 转发删除后即使重用外部编号，旧订阅也不会因此获得新转发。
CREATE TABLE clash_routes (
  rule_id TEXT PRIMARY KEY COLLATE NOCASE REFERENCES rules(id) ON DELETE CASCADE,
  id TEXT NOT NULL UNIQUE
);
INSERT INTO clash_routes SELECT id, lower(hex(randomblob(16))) FROM rules;
CREATE TRIGGER clash_rule_insert AFTER INSERT ON rules
BEGIN INSERT INTO clash_routes VALUES (NEW.id, lower(hex(randomblob(16)))); END;
PRAGMA user_version = 7;
