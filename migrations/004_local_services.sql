-- 旧落地不自动转成本机目标；权限只来自当前绑定的 Agent，不随业务备份恢复。
ALTER TABLE exits ADD COLUMN local_line_uid TEXT REFERENCES lines(uid) ON DELETE RESTRICT;
ALTER TABLE agents ADD COLUMN local_services TEXT NOT NULL DEFAULT '[]';
CREATE INDEX exits_local_line ON exits(local_line_uid) WHERE local_line_uid IS NOT NULL;
PRAGMA user_version = 4;
