package server

import (
	"astral/internal/protocol"
	"database/sql"
	"fmt"
	"strings"
)

const directNodePrefix = "dn_"

type directNode struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	profile
}

func (n directNode) aad() []byte {
	return []byte(fmt.Sprintf("astelo-direct-node-v1\n%s\n%d", n.ID, n.Revision))
}

func (t tx) openDirectNode(n directNode, payload []byte) directNode {
	raw, e := t.profileCipher().Open(nil, nil, payload, n.aad())
	if e != nil {
		fail(503, "NODE_KEY_MISMATCH", "无法读取独立节点，请核对数据库与原签名密钥")
	}
	decode(raw, &n.profile)
	return n
}
func (t tx) readDirectNode(id string) directNode {
	var n directNode
	var payload []byte
	if !strings.HasPrefix(id, directNodePrefix) || !protocol.ID.MatchString(id) ||
		!t.scan("select id,revision,payload from direct_nodes where id=?", []any{id}, &n.ID, &n.Revision, &payload) {
		fail(404, "NODE_NOT_FOUND", "节点不存在，请刷新列表")
	}
	return t.openDirectNode(n, payload)
}
func (t tx) directNodes() []directNode {
	rows := []directNode{}
	t.each("select id,revision,payload from direct_nodes order by rowid", nil, func(row *sql.Rows) {
		var n directNode
		var p []byte
		check(row.Scan(&n.ID, &n.Revision, &p))
		rows = append(rows, t.openDirectNode(n, p))
	})
	return rows
}
func (t tx) directNodeView() M {
	nodes := t.directNodes()
	for i := range nodes {
		nodes[i].Password, nodes[i].UUID = "", ""
	}
	return M{"nodes": nodes, "gridOrder": t.gridOrder("proxy-nodes", false)}
}

func (t tx) ensureNodeNotReferenced(id string) {
	ref := "node:" + id
	c := t.clashState().Library
	for _, p := range c.Policies {
		for _, m := range p.Members {
			if m == ref {
				fail(409, "NODE_IN_USE", "请先从策略组「"+p.Name+"」移除该节点")
			}
		}
	}
	for _, r := range c.Rules {
		if r.Target == ref {
			fail(409, "NODE_IN_USE", "请先调整分流规则「"+r.Match+","+r.Value+"」")
		}
	}
	for _, s := range c.Subscriptions {
		if s.Fallback == ref {
			fail(409, "NODE_IN_USE", "请先调整订阅「"+s.Name+"」的兜底策略")
		}
		for _, member := range s.Nodes {
			if member == id {
				fail(409, "NODE_IN_USE", "请先调整订阅「"+s.Name+"」的节点范围")
			}
		}
	}
}

// 只改变独立节点库与修订号。不会发布入口快照或在管理端拨号。
func (t tx) changeDirectNode(method, id, match string, b []byte) M {
	var n directNode
	if method == "POST" {
		var count int
		t.scan("select count(*) from direct_nodes", nil, &count)
		require(count < 256, "最多保存 256 个独立节点")
		n.ID = directNodePrefix + random(18)
	} else {
		n = t.readDirectNode(id)
		if match == "" {
			fail(428, "PRECONDITION_REQUIRED", "缺少节点版本，请刷新列表")
		}
		if match != fmt.Sprintf("\"%d\"", n.Revision) {
			fail(412, "NODE_STALE", "节点已更新，请刷新列表再编辑")
		}
	}
	if method == "DELETE" {
		require(len(b) == 0, "删除请求不接受正文")
		t.ensureNodeNotReferenced(id)
		t.exec("delete from direct_nodes where id=?", id)
		t.audit("删除独立节点", n.Name, "")
		return t.directNodeView()
	}
	var p profile
	decode(b, &p)
	require(p.Exit == "", "独立节点不属于落地")
	p.validate(n.profile)
	require(clashText(p.Name, 100), "请填写节点名称（不含逗号，最多 100 字）")
	for _, other := range t.directNodes() {
		require(other.ID == n.ID || other.Name != p.Name, "已有同名独立节点")
	}
	n.Revision++
	payload := t.profileCipher().Seal(nil, nil, encode(p), n.aad())
	t.exec("insert into direct_nodes(id,revision,payload) values(?,?,?) on conflict(id) do update set revision=excluded.revision,payload=excluded.payload",
		n.ID, n.Revision, payload)
	t.audit("保存独立节点", p.Name, "")
	return t.directNodeView()
}

func (t tx) subscriptionChoices() []clashChoice {
	options := t.clashChoices()
	for _, n := range t.directNodes() {
		options = append(options, clashChoice{ID: n.ID, Name: n.Name, Detail: n.Protocol + " · " + protocol.Address(n.Host, n.Port),
			Standalone: true, host: n.Host, port: n.Port, active: n.ID})
	}
	return options
}

func (t tx) subscriptionProfile(n clashChoice) profile {
	if n.Standalone {
		return t.readDirectNode(n.active).profile
	}
	_, p := t.readProfile(n.active)
	return p
}

func nodeTarget(s string) (string, bool) { return strings.CutPrefix(s, "node:") }
