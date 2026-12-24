package server

import (
	"database/sql"
	"slices"
)

func gridTable(kind string) string {
	switch kind {
	case "lines", "exits", "rules":
		return kind
	case "proxy-nodes":
		return "direct_nodes"
	default:
		fail(404, "NOT_FOUND", "资源列表不存在")
		return ""
	}
}

// 仅为展示返回用户显式排序的数据；新建项按原始插入顺序追加。
// all=true 用于验证并发操作的完整旧顺序，不接受过时或缺失的资源集合。
func (t tx) gridOrder(kind string, all bool) []string {
	query := "select id from " + gridTable(kind)
	if !all {
		query += " where grid_position is not null"
	}
	query += " order by grid_position is null,grid_position,rowid"
	ids := []string{}
	t.each(query, nil, func(row *sql.Rows) {
		var id string
		check(row.Scan(&id))
		ids = append(ids, id)
	})
	return ids
}

func (t tx) saveGridOrder(kind string, body []byte) M {
	var request struct {
		Previous []string
		IDs      []string
	}
	decode(body, &request)
	current := t.gridOrder(kind, true)
	require(request.IDs != nil && request.Previous != nil, "请选择完整的资源列表")
	if slices.Equal(current, request.IDs) {
		// 无变化或重试，不重复写入版本。
		return M{"order": t.gridOrder(kind, false), "revision": t.revision()}
	}
	if !slices.Equal(current, request.Previous) {
		fail(409, "RESOURCE_ORDER_STALE", "列表已变化，请刷新后重新排序")
	}
	require(len(request.IDs) == len(current), "排序须包含全部资源")
	remaining := map[string]bool{}
	for _, id := range current {
		remaining[id] = true
	}
	for _, id := range request.IDs {
		require(remaining[id], "排序含重复或不存在的资源")
		delete(remaining, id)
	}
	for i, id := range request.IDs {
		t.exec("update "+gridTable(kind)+" set grid_position=? where id=?", i, id)
	}
	// UI 顺序持久化，与业务配置并发检测共用 revision，不生成或下发 Agent 快照。
	t.exec("update config_meta set revision=revision+1")
	t.audit("资源排序", kind, "")
	return M{"order": request.IDs, "revision": t.revision()}
}
