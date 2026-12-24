-- 独立展示顺序；不改变资源 rowid、转发优先级或订阅节点顺序。
ALTER TABLE lines ADD COLUMN grid_position INTEGER;
ALTER TABLE exits ADD COLUMN grid_position INTEGER;
ALTER TABLE rules ADD COLUMN grid_position INTEGER;
ALTER TABLE direct_nodes ADD COLUMN grid_position INTEGER;
PRAGMA user_version=11;
