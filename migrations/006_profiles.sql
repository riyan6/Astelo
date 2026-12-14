-- 保留旧分类，允许新端口由规则选中的协议决定类型。
DROP VIEW line_mappings;
ALTER TABLE additional_mappings RENAME TO previous_mappings;
CREATE TABLE additional_mappings (
  line_id TEXT NOT NULL COLLATE NOCASE REFERENCES lines(id) ON DELETE CASCADE,
  entry_host TEXT NOT NULL COLLATE NOCASE CHECK(length(entry_host)>0),
  entry_port INTEGER NOT NULL CHECK(entry_port BETWEEN 1 AND 65535),
  listen_port INTEGER NOT NULL CHECK(listen_port BETWEEN 1 AND 65535),
  type TEXT NOT NULL CHECK(type IN ('','Shadowsocks','VLESS')),
  PRIMARY KEY(line_id,listen_port), UNIQUE(entry_host,entry_port)
);
CREATE VIEW line_mappings AS
  SELECT id,host,entry_host,entry_port,listen_port,type FROM lines WHERE listen_port<>0
  UNION ALL
  SELECT l.id,l.host,m.entry_host,m.entry_port,m.listen_port,m.type
    FROM additional_mappings m JOIN lines l ON l.id=m.line_id;

INSERT INTO additional_mappings SELECT * FROM previous_mappings ORDER BY rowid;
DROP TABLE previous_mappings;

CREATE TABLE exit_profiles (
  id TEXT PRIMARY KEY NOT NULL,
  exit_id TEXT NOT NULL COLLATE NOCASE REFERENCES exits(id) ON DELETE CASCADE,
  host TEXT NOT NULL, port INTEGER NOT NULL CHECK(port BETWEEN 1 AND 65535),
  endpoint_rev INTEGER NOT NULL CHECK(endpoint_rev>0),
  local_line_uid TEXT REFERENCES lines(uid) ON DELETE RESTRICT,
  signature TEXT NOT NULL CHECK(length(signature)>0),
  payload BLOB NOT NULL
);
CREATE INDEX profiles_exit ON exit_profiles(exit_id);
CREATE INDEX profiles_endpoint ON exit_profiles(host,port);
-- 只有明确选择过的配置才能成为候选；首项是当前目标。旧转发没有关联记录。
CREATE TABLE rule_profiles (
  rule_id TEXT NOT NULL COLLATE NOCASE REFERENCES rules(id) ON DELETE CASCADE,
  position INTEGER NOT NULL CHECK(position>=0),
  profile_id TEXT NOT NULL REFERENCES exit_profiles(id) ON DELETE RESTRICT,
  PRIMARY KEY(rule_id,position), UNIQUE(rule_id,profile_id)
);
CREATE INDEX profiles_rule ON rule_profiles(profile_id);
PRAGMA user_version = 6;
