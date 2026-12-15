ALTER TABLE rules ADD COLUMN name TEXT NOT NULL DEFAULT '';
UPDATE rules SET name='转发 ' || port WHERE name='';

-- 保留旧节点历史；协议端口单独按入口、配置 ID 与端点版本记录。
CREATE TABLE profile_samples (
  line_uid TEXT NOT NULL REFERENCES lines(uid) ON DELETE CASCADE,
  profile_id TEXT NOT NULL REFERENCES exit_profiles(id) ON DELETE CASCADE,
  endpoint_rev INTEGER NOT NULL, minute INTEGER NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('ok','timeout','refused','dns_error','unreachable','blocked','local_error')),
  delay_us INTEGER, measured_at INTEGER NOT NULL, received_at INTEGER NOT NULL,
  CHECK((status='ok' AND delay_us IS NOT NULL AND delay_us>=0) OR (status<>'ok' AND delay_us IS NULL)),
  PRIMARY KEY(line_uid,profile_id,endpoint_rev,minute)
) WITHOUT ROWID;
CREATE INDEX profile_samples_age ON profile_samples(minute);
CREATE TABLE profile_latest (
  line_uid TEXT NOT NULL REFERENCES lines(uid) ON DELETE CASCADE,
  profile_id TEXT NOT NULL REFERENCES exit_profiles(id) ON DELETE CASCADE,
  endpoint_rev INTEGER NOT NULL, measured_at INTEGER NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('ok','timeout','refused','dns_error','unreachable','blocked','local_error')),
  delay_us INTEGER,
  CHECK((status='ok' AND delay_us IS NOT NULL AND delay_us>=0) OR (status<>'ok' AND delay_us IS NULL)),
  PRIMARY KEY(line_uid,profile_id)
) WITHOUT ROWID;
-- 通知仍在线的旧 Agent 重新取目录；不改已发布的线路快照或监听。
UPDATE config_meta SET catalog_rev=catalog_rev+1;
UPDATE refresh_lines SET state='cancelled' WHERE state='pending';
PRAGMA user_version=8;
