-- 每条线路至多一张有效安装票。不存命令、明文短票或 Agent 长期凭据。
CREATE TABLE enrollments (
  line_uid TEXT PRIMARY KEY NOT NULL REFERENCES lines(uid) ON DELETE CASCADE,
  code_hash TEXT NOT NULL UNIQUE,
  plan_hash TEXT NOT NULL,
  config_rev INTEGER NOT NULL,
  manual_port INTEGER NOT NULL CHECK(manual_port BETWEEN 0 AND 65535),
  expires_at INTEGER NOT NULL
);
PRAGMA user_version = 3;
