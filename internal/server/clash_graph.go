package server

import (
	"slices"
	"strings"
)

// 节点、策略组和内置策略有独立命名空间；组引用使用 ID，改名不影响依赖。
func validatePolicyGraph(policies map[string]clashPolicy) {
	const (
		visiting = iota + 1
		done
	)
	state := make(map[string]int)
	var visit func(string)
	visit = func(id string) {
		require(state[id] != visiting, "策略组不能引用自身或形成循环")
		if state[id] == done {
			return
		}
		p, ok := policies[id]
		require(ok, "策略组引用了不存在的成员组")
		state[id] = visiting
		seen := map[string]bool{}
		for _, m := range p.Members {
			require(!seen[m], "策略组成员重复")
			seen[m] = true
			if child, group := strings.CutPrefix(m, "group:"); group {
				visit(child)
			} else if route, node := strings.CutPrefix(m, "node:"); node {
				require(clashID.MatchString(route), "无效的转发成员")
			} else {
				require(m == "DIRECT" || m == "REJECT", "无效的策略组成员")
			}
		}
		state[id] = done
	}
	for id := range policies {
		visit(id)
	}
}

// 先求所有可达组，再按显式顺序或策略管理的顺序过滤，避免深度优先改变导出顺序。
func (c clashSettings) selectedPolicies(s clashSubscription) []clashPolicy {
	policies := make(map[string]clashPolicy, len(c.Policies))
	for _, p := range c.Policies {
		policies[p.ID] = p
	}
	needed := make(map[string]bool)
	var include func(string)
	include = func(id string) {
		p, found := policies[id]
		if !found || needed[id] {
			return
		}
		needed[id] = true
		for _, m := range p.Members {
			if child, ok := strings.CutPrefix(m, "group:"); ok {
				include(child)
			}
		}
	}
	include(s.Fallback)
	for _, id := range s.Policies {
		include(id)
	}
	for _, r := range c.Rules {
		if r.Enabled && slices.Contains(s.Rules, r.ID) {
			include(r.Target)
		}
	}
	out := make([]clashPolicy, 0, len(needed))
	appendGroup := func(id string) {
		if needed[id] {
			out = append(out, policies[id])
			delete(needed, id)
		}
	}
	for _, id := range s.PolicyOrder {
		appendGroup(id)
	}
	for _, p := range c.Policies {
		appendGroup(p.ID)
	}
	return out
}

func (c clashSettings) selectedRoutes(s clashSubscription, groups []clashPolicy, available []clashChoice) []string {
	// beta.13 的“全部”是订阅原有的转发集合，不能变成所有可用转发。
	if len(s.Nodes) != 0 {
		return s.Nodes
	}
	ids := []string{}
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, g := range groups {
		if g.All {
			for _, n := range available {
				if !n.Standalone {
					add(n.ID)
				}
			}
		}
		for _, m := range g.Members {
			if id, ok := strings.CutPrefix(m, "node:"); ok {
				add(id)
			}
		}
	}
	for _, r := range c.Rules {
		if id, ok := nodeTarget(r.Target); ok && r.Enabled && slices.Contains(s.Rules, r.ID) {
			add(id)
		}
	}
	if id, ok := nodeTarget(s.Fallback); ok {
		add(id)
	}
	return ids
}
