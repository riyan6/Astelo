-- 首个映射保留原列和线路身份。仅追加的映射存这里，不复制 Agent、规则或快照。
CREATE TABLE additional_mappings (
  line_id TEXT NOT NULL COLLATE NOCASE REFERENCES lines(id) ON DELETE CASCADE,
  entry_host TEXT NOT NULL COLLATE NOCASE CHECK(length(entry_host)>0),
  entry_port INTEGER NOT NULL CHECK(entry_port BETWEEN 1 AND 65535),
  listen_port INTEGER NOT NULL CHECK(listen_port BETWEEN 1 AND 65535),
  type TEXT NOT NULL CHECK(type IN ('Shadowsocks','VLESS')),
  PRIMARY KEY(line_id,listen_port), UNIQUE(entry_host,entry_port)
);
CREATE VIEW line_mappings AS
  SELECT id,host,entry_host,entry_port,listen_port,type FROM lines WHERE listen_port<>0
  UNION ALL
  SELECT l.id,l.host,m.entry_host,m.entry_port,m.listen_port,m.type
    FROM additional_mappings m JOIN lines l ON l.id=m.line_id;

-- 只有通过面板的一次性安装流程创建的绑定参与固定映射热更新。手动签发的仍按原配置。
ALTER TABLE agents ADD COLUMN panel_enrolled INTEGER NOT NULL DEFAULT 0 CHECK(panel_enrolled IN (0,1));
UPDATE agents SET panel_enrolled=1 WHERE EXISTS (
  SELECT 1 FROM audit a JOIN lines l ON l.uid=agents.line_uid
  WHERE a.actor='enrollment' AND a.action='安装绑定' AND a.detail=l.id||' '||agents.binding_id
);
PRAGMA user_version = 5;
