-- Astral Eclipse v1 / SQLite。空库执行一次。生产连接池中每条连接另行打开 foreign_keys 并设置 busy_timeout。
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;



CREATE TABLE config_meta (
  id INTEGER PRIMARY KEY CHECK (id=1),
  revision INTEGER NOT NULL CHECK(revision>=0),
  catalog_rev INTEGER NOT NULL CHECK(catalog_rev>=0)
);
INSERT INTO config_meta VALUES (1,0,0);

CREATE TABLE admins (
  id TEXT PRIMARY KEY NOT NULL, email TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL, created_at INTEGER NOT NULL
);
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY NOT NULL, admin_id TEXT NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL, expires_at INTEGER NOT NULL
);
CREATE INDEX sessions_exp ON sessions(expires_at);

-- uid 是内部随机标识，业务 id 删除重建后不可复用旧 uid。
CREATE TABLE lines (
  id TEXT PRIMARY KEY NOT NULL COLLATE NOCASE, uid TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL, region TEXT NOT NULL, provider TEXT NOT NULL DEFAULT '',
  host TEXT NOT NULL COLLATE NOCASE, type TEXT NOT NULL DEFAULT '',
  expires TEXT NOT NULL DEFAULT '', remark TEXT NOT NULL DEFAULT '',
  desired_rev INTEGER NOT NULL DEFAULT 0 CHECK(desired_rev>=0),
  UNIQUE(id,host)
);
CREATE TABLE exits (
  id TEXT PRIMARY KEY NOT NULL COLLATE NOCASE, uid TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL, region TEXT NOT NULL, provider TEXT NOT NULL DEFAULT '',
  host TEXT NOT NULL COLLATE NOCASE, port INTEGER NOT NULL CHECK(port BETWEEN 1 AND 65535),
  protocol TEXT NOT NULL CHECK(protocol IN ('TCP','UDP')),
  ip_type TEXT NOT NULL DEFAULT '', expires TEXT NOT NULL DEFAULT '', remark TEXT NOT NULL DEFAULT '',
  compat_group TEXT NOT NULL, signature TEXT NOT NULL DEFAULT '',
  endpoint_rev INTEGER NOT NULL DEFAULT 1 CHECK(endpoint_rev>=1),
  CHECK(protocol='UDP' OR length(compat_group) BETWEEN 1 AND 64), UNIQUE(id,compat_group)
);
CREATE TABLE rules (
  id TEXT PRIMARY KEY NOT NULL COLLATE NOCASE,
  line_id TEXT NOT NULL COLLATE NOCASE, line_host TEXT NOT NULL COLLATE NOCASE,
  exit_id TEXT NOT NULL COLLATE NOCASE REFERENCES exits(id) ON DELETE RESTRICT,
  port INTEGER NOT NULL CHECK(port BETWEEN 1 AND 65535),
  enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), remark TEXT NOT NULL DEFAULT '',
  compat_group TEXT NOT NULL, epoch INTEGER NOT NULL DEFAULT 0,
  FOREIGN KEY(exit_id,compat_group) REFERENCES exits(id,compat_group),
  FOREIGN KEY(line_id,line_host) REFERENCES lines(id,host) ON UPDATE CASCADE ON DELETE RESTRICT,
  UNIQUE(line_id,port), UNIQUE(line_host,port)
);
CREATE INDEX rules_exit ON rules(exit_id);
CREATE TRIGGER rule_tcp_insert BEFORE INSERT ON rules
WHEN (SELECT protocol FROM exits WHERE id=NEW.exit_id)='UDP'
BEGIN SELECT RAISE(ABORT,'UNSUPPORTED_PROTOCOL'); END;
CREATE TRIGGER rule_tcp_update BEFORE UPDATE OF exit_id ON rules
WHEN (SELECT protocol FROM exits WHERE id=NEW.exit_id)='UDP'
BEGIN SELECT RAISE(ABORT,'UNSUPPORTED_PROTOCOL'); END;
CREATE TRIGGER exit_tcp_update BEFORE UPDATE OF protocol ON exits
WHEN NEW.protocol='UDP' AND EXISTS (SELECT 1 FROM rules WHERE exit_id=OLD.id)
BEGIN SELECT RAISE(ABORT,'UNSUPPORTED_PROTOCOL'); END;

-- 存放每一版发给 Agent 的原始 UTF-8 字节，0 版也要写入。
CREATE TABLE snapshots (
  line_uid TEXT NOT NULL,
  rev INTEGER NOT NULL CHECK(rev>=0), payload BLOB NOT NULL, sha256 TEXT NOT NULL,
  created_at INTEGER NOT NULL, PRIMARY KEY(line_uid,rev)
);
CREATE TABLE agents (
  line_uid TEXT PRIMARY KEY NOT NULL REFERENCES lines(uid) ON DELETE RESTRICT,
  binding_id TEXT NOT NULL UNIQUE, token_hash TEXT NOT NULL UNIQUE,
  issued_at INTEGER NOT NULL, last_seen INTEGER, last_seq INTEGER NOT NULL DEFAULT 0,
  issues TEXT NOT NULL DEFAULT '[]',version TEXT, applied_rev INTEGER, failed_rev INTEGER, error_code TEXT,
  runtime TEXT NOT NULL DEFAULT 'unknown' CHECK(runtime IN ('unknown','ready','degraded')),
  FOREIGN KEY(line_uid,applied_rev) REFERENCES snapshots(line_uid,rev),
  FOREIGN KEY(line_uid,failed_rev) REFERENCES snapshots(line_uid,rev)
);

-- 撤销凭据与确认原主机下线分开处理。确认时设置 confirmed_at，审计记录操作者。
CREATE TABLE retired_bindings (
  binding_id TEXT PRIMARY KEY NOT NULL, line_uid TEXT NOT NULL,
  applied_rev INTEGER, revoked_at INTEGER NOT NULL, confirmed_at INTEGER
);
CREATE UNIQUE INDEX retirement_open ON retired_bindings(line_uid) WHERE confirmed_at IS NULL;
CREATE TRIGGER retirement_no_reissue BEFORE INSERT ON agents
WHEN EXISTS (SELECT 1 FROM retired_bindings WHERE line_uid=NEW.line_uid AND confirmed_at IS NULL)
BEGIN SELECT RAISE(ABORT,'DRAIN_REQUIRED'); END;
CREATE TRIGGER retirement_no_delete BEFORE DELETE ON lines
WHEN EXISTS (SELECT 1 FROM retired_bindings WHERE line_uid=OLD.uid AND confirmed_at IS NULL)
BEGIN SELECT RAISE(ABORT,'DRAIN_REQUIRED'); END;

-- 历史和幂等记录独立保留，删除资源不级联清除操作证据。
CREATE TABLE operations (
  id TEXT PRIMARY KEY NOT NULL, config_rev INTEGER NOT NULL, action TEXT NOT NULL,
  resource_id TEXT NOT NULL, created_at INTEGER NOT NULL
);
CREATE TABLE deliveries (
  operation_id TEXT NOT NULL REFERENCES operations(id) ON DELETE CASCADE,
  line_uid TEXT NOT NULL, line_id TEXT NOT NULL, rev INTEGER NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('pending','applying','applied','failed','superseded')),
  error_code TEXT, updated_at INTEGER NOT NULL,
  PRIMARY KEY(operation_id,line_uid), UNIQUE(line_uid,rev)
);
CREATE TABLE idempotency (
  admin_id TEXT NOT NULL REFERENCES admins(id), key TEXT NOT NULL, request_hash TEXT NOT NULL,
  status INTEGER NOT NULL, response TEXT NOT NULL, expires_at INTEGER NOT NULL,
  PRIMARY KEY(admin_id,key)
);
CREATE INDEX idem_exp ON idempotency(expires_at);
CREATE TABLE audit (
  id INTEGER PRIMARY KEY, time INTEGER NOT NULL, actor TEXT NOT NULL,
  action TEXT NOT NULL, detail TEXT NOT NULL, request_id TEXT NOT NULL, operation_id TEXT
);
CREATE INDEX audit_op ON audit(operation_id);

-- 手动刷新覆盖最新读数，不混入按分钟统计的历史。
CREATE TABLE refresh_jobs (
  id TEXT PRIMARY KEY NOT NULL, catalog_rev INTEGER NOT NULL,
  created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL
);
CREATE TABLE refresh_lines (
  job_id TEXT NOT NULL REFERENCES refresh_jobs(id) ON DELETE CASCADE,
  line_uid TEXT NOT NULL REFERENCES lines(uid) ON DELETE CASCADE,
  state TEXT NOT NULL CHECK(state IN ('pending','done','expired','cancelled','skipped')),
  PRIMARY KEY(job_id,line_uid)
);
CREATE INDEX refresh_queue ON refresh_lines(line_uid,state);
CREATE TABLE samples (
  line_uid TEXT NOT NULL REFERENCES lines(uid) ON DELETE CASCADE,
  exit_uid TEXT NOT NULL REFERENCES exits(uid) ON DELETE CASCADE,
  endpoint_rev INTEGER NOT NULL, minute INTEGER NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('ok','timeout','refused','dns_error','unreachable','blocked','local_error')),
  delay_us INTEGER, measured_at INTEGER NOT NULL, received_at INTEGER NOT NULL,
  CHECK((status='ok' AND delay_us IS NOT NULL AND delay_us>=0) OR (status<>'ok' AND delay_us IS NULL)),
  PRIMARY KEY(line_uid,exit_uid,endpoint_rev,minute)
) WITHOUT ROWID;
CREATE INDEX samples_age ON samples(minute);
CREATE TABLE latest (
  line_uid TEXT NOT NULL REFERENCES lines(uid) ON DELETE CASCADE,
  exit_uid TEXT NOT NULL REFERENCES exits(uid) ON DELETE CASCADE,
  endpoint_rev INTEGER NOT NULL, measured_at INTEGER NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('ok','timeout','refused','dns_error','unreachable','blocked','local_error')),
  delay_us INTEGER,
  CHECK((status='ok' AND delay_us IS NOT NULL AND delay_us>=0) OR (status<>'ok' AND delay_us IS NULL)),
  PRIMARY KEY(line_uid,exit_uid)
) WITHOUT ROWID;

PRAGMA user_version = 1;
