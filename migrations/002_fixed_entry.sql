-- 空值表示沿用直连线路；外部映射是管理元数据，不写进 Agent 的监听快照。
ALTER TABLE lines ADD COLUMN entry_host TEXT NOT NULL DEFAULT '' COLLATE NOCASE;
ALTER TABLE lines ADD COLUMN entry_port INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lines ADD COLUMN listen_port INTEGER NOT NULL DEFAULT 0 CHECK (
  (entry_host='' AND entry_port=0 AND listen_port=0) OR
  (entry_host<>'' AND entry_port BETWEEN 1 AND 65535 AND listen_port BETWEEN 1 AND 65535)
);
CREATE UNIQUE INDEX lines_external ON lines(entry_host,entry_port) WHERE entry_port<>0;
CREATE UNIQUE INDEX lines_listener ON lines(host,listen_port) WHERE listen_port<>0;
PRAGMA user_version = 2;
