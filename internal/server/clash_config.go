package server

import (
	"astral/internal/protocol"
	"errors"
	"io"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type clashSubscription struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Template string `json:"template"`
	// 仅旧订阅保留显式范围和额外组；空范围表示从规则和兜底策略推导。
	Nodes       []string `json:"nodes"`
	Policies    []string `json:"policies"`
	PolicyOrder []string `json:"policyOrder,omitempty"`
	Rules       []string `json:"rules"`
	Fallback    string   `json:"fallback"`
}

type clashSettings struct {
	Subscriptions []clashSubscription `json:"subscriptions"`
	Templates     []clashTemplate     `json:"templates"`
	Policies      []clashPolicy       `json:"policies"`
	Rules         []clashRule         `json:"rules"`
	Sets          []clashSet          `json:"sets"`
}

type clashTemplate struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Header string `json:"header"`
}

type clashPolicy struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	All      bool     `json:"all"`
	Nodes    []string `json:"nodes,omitempty"` // beta.13 仅含转发 ID
	Members  []string `json:"members"`         // 有序：node:<id>、group:<id>、DIRECT、REJECT
	URL      string   `json:"url"`
	Interval int      `json:"interval"`
}

type clashRule struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Match   string `json:"match"`
	Value   string `json:"value"`
	Target  string `json:"target"`
}

type clashSet struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Source   string `json:"source"`
	Behavior string `json:"behavior"`
	Format   string `json:"format"`
	URL      string `json:"url"`
	Interval int    `json:"interval"`
	Payload  string `json:"payload"`
}

func (c *clashSettings) normalize() {
	if c.Subscriptions == nil {
		c.Subscriptions = []clashSubscription{}
	}
	if c.Templates == nil {
		c.Templates = []clashTemplate{}
	}
	if c.Policies == nil {
		c.Policies = []clashPolicy{}
	}
	if c.Rules == nil {
		c.Rules = []clashRule{}
	}
	if c.Sets == nil {
		c.Sets = []clashSet{}
	}
	for i := range c.Subscriptions {
		s := &c.Subscriptions[i]
		if s.Nodes == nil {
			s.Nodes = []string{}
		}
		if s.Policies == nil {
			s.Policies = []string{}
		}
		if s.Rules == nil {
			s.Rules = []string{}
		}
	}
	for i := range c.Policies {
		p := &c.Policies[i]
		// beta.13 的指定组按每份订阅的节点顺序导出。成员未调整前保留这一顺序。
		previous := []string{}
		if !p.All {
			for _, id := range p.Nodes {
				previous = append(previous, "node:"+id)
			}
		}
		if p.Members == nil {
			p.Members = previous
		}
		if p.All || !slices.Equal(previous, p.Members) {
			p.Nodes = nil
		}
	}
}

var clashID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
var clashReserved = []string{"DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL", "PROXY", "MATCH"}
var clashGenerated = []string{"proxies", "proxy-groups", "rule-providers", "rules"}
var yamlEnd = regexp.MustCompile(`(?m)^\.\.\.(?:[\t ]+[^\r\n]*)?\r?$`)

func clashText(s string, max int) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= max &&
		!strings.ContainsRune(s, ',') && strings.IndexFunc(s, unicode.IsControl) < 0
}

func clashIndex[T any](list []T, key func(T) string) map[string]T {
	require(len(list) <= 256, "每类订阅配置最多 256 条")
	out := make(map[string]T, len(list))
	for _, item := range list {
		id := key(item)
		require(clashID.MatchString(id), "订阅配置编号无效")
		_, duplicate := out[id]
		require(!duplicate, "订阅配置编号重复")
		out[id] = item
	}
	return out
}

func clashNames[T any](list []T, name func(T) string) {
	names := map[string]bool{}
	for _, item := range list {
		n := name(item)
		require(clashText(n, 100) && !names[n], "名称为空、过长、包含逗号或重复")
		names[n] = true
	}
}

func clashUnique(refs []string) bool {
	if len(refs) > 256 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range refs {
		if !clashID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func clashURL(raw string) bool {
	p, e := url.Parse(raw)
	return e == nil && len(raw) <= 4096 && p.User == nil && p.Hostname() != "" &&
		(p.Scheme == "https" || p.Scheme == "http") && !strings.ContainsAny(raw, "\r\n\t ")
}
func clashInterval(n int) bool { return n >= 1 && n <= 31536000 }

func clashMatch(m, value string) bool {
	if !clashText(value, 253) {
		return false
	}
	switch m {
	case "DOMAIN", "DOMAIN-SUFFIX":
		return protocol.Host(value) != "" && !strings.Contains(value, ":")
	case "IP-CIDR", "IP-CIDR6":
		p, e := netip.ParsePrefix(value)
		return e == nil && p.Addr().Is4() == (m == "IP-CIDR")
	case "DOMAIN-KEYWORD", "GEOIP", "GEOSITE":
		return true
	}
	return false
}

func clashEntries(payload string) []string {
	out := []string{}
	for _, raw := range strings.Split(payload, "\n") {
		if value := strings.TrimSpace(raw); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func validateClashSet(set clashSet) {
	require(set.Kind == "sets" && slices.Contains([]string{"domain", "classical", "ipcidr"}, set.Behavior), "规则集行为无效")
	if set.Source == "http" {
		require(clashURL(set.URL) && clashInterval(set.Interval) &&
			(slices.Contains([]string{"yaml", "text"}, set.Format) || set.Format == "mrs" && set.Behavior != "classical"),
			"请检查规则集格式、HTTP(S) 地址和更新周期")
		return
	}
	require(set.Source == "inline" && len(set.Payload) <= 128<<10, "规则集来源无效或内容过大")
	entries := clashEntries(set.Payload)
	require(len(entries) > 0 && len(entries) <= 4096, "请填写 1–4096 条规则")
	for _, value := range entries {
		switch set.Behavior {
		case "domain":
			host := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(value, "+."), "*."), ".")
			require(!strings.Contains(host, ":") && protocol.Host(host) != "", "内联规则集含无效域名")
		case "ipcidr":
			_, e := netip.ParsePrefix(value)
			require(e == nil, "内联规则集含无效 IP 网段")
		case "classical":
			mode, pattern, _ := strings.Cut(value, ",")
			require(clashMatch(mode, pattern), "内联 classical 规则不应包含目标策略")
		}
	}
}

func (c clashSettings) validate() {
	templates := clashIndex(c.Templates, func(t clashTemplate) string { return t.ID })
	policies := clashIndex(c.Policies, func(p clashPolicy) string { return p.ID })
	sets := clashIndex(c.Sets, func(s clashSet) string { return s.ID })
	rules := clashIndex(c.Rules, func(r clashRule) string { return r.ID })
	clashIndex(c.Subscriptions, func(s clashSubscription) string { return s.ID })
	clashNames(c.Templates, func(t clashTemplate) string { return t.Name })
	clashNames(c.Policies, func(p clashPolicy) string { return p.Name })
	clashNames(c.Sets, func(s clashSet) string { return s.Name })
	clashNames(c.Subscriptions, func(s clashSubscription) string { return s.Name })
	hasTarget := func(id string) bool {
		if node, ok := nodeTarget(id); ok {
			return clashID.MatchString(node)
		}
		return id == "DIRECT" || id == "REJECT" || policies[id].ID != ""
	}
	for _, t := range c.Templates {
		require(t.Kind == "templates", "模板类型无效")
		if _, _, e := clashHeader(t.Header); e != nil {
			fail(422, "INVALID_TEMPLATE", e.Error())
		}
	}
	for _, p := range c.Policies {
		require(p.Kind == "policies" && !slices.Contains(clashReserved, strings.ToUpper(p.Name)) &&
			!slices.Contains(clashReserved, strings.ToUpper(p.ID)), "策略名称或编号无效")
		require(len(p.Members) <= 256 && (p.All == (len(p.Members) == 0)), "请选择全部转发或指定 1–256 个成员")
		require(p.Type == "select" || (p.Type == "fallback" || p.Type == "url-test") && clashURL(p.URL) && clashInterval(p.Interval),
			"策略类型、测试地址或周期无效")
	}
	validatePolicyGraph(policies)
	for _, set := range c.Sets {
		validateClashSet(set)
	}
	for _, r := range c.Rules {
		require(r.Kind == "rules" && hasTarget(r.Target), "请选择规则的目标策略")
		require(r.Match == "RULE-SET" && sets[r.Value].ID != "" || clashMatch(r.Match, r.Value), "规则内容或规则集无效")
	}
	for _, s := range c.Subscriptions {
		require(s.Kind == "subscriptions" && templates[s.Template].ID != "" && hasTarget(s.Fallback), "请选择订阅的模板和兜底策略")
		require(clashUnique(s.Nodes) && clashUnique(s.Policies) && clashUnique(s.Rules) && clashUnique(s.PolicyOrder), "订阅项目不能重复")
		for _, id := range s.PolicyOrder {
			require(policies[id].ID != "", "订阅排序引用了不存在的策略组")
		}
		for _, id := range s.Policies {
			require(policies[id].ID != "", "订阅引用了不存在的策略组")
		}
		for _, id := range s.Rules {
			require(rules[id].ID != "", "订阅引用了不存在的规则")
		}
	}
}

// 解析开头只用于验证，不重新序列化用户的 DNS、注释与缩进。
func clashHeader(raw string) (end, indent int, err error) {
	if len(raw) > 128<<10 {
		return 0, 0, errors.New("YAML 开头不能超过 128 KiB")
	}
	end = len(raw)
	d := yaml.NewDecoder(strings.NewReader(raw))
	var doc, next yaml.Node
	if e := d.Decode(&doc); errors.Is(e, io.EOF) {
		return end, 0, nil
	} else if e != nil {
		return 0, 0, errors.New("YAML 开头格式有误，请检查缩进")
	}
	if err := d.Decode(&next); !errors.Is(err, io.EOF) {
		return 0, 0, errors.New("请只保留一个 YAML 文档")
	}
	node := doc.Content[0]
	if !(node.Kind == yaml.ScalarNode && node.Tag == "!!null" && node.Value == "") {
		if node.Kind != yaml.MappingNode || node.Style&yaml.FlowStyle != 0 || node.Tag != "!!map" {
			return 0, 0, errors.New("YAML 开头应为逐行的键值配置")
		}
		keys := map[string]bool{}
		for i := 0; i < len(node.Content); i += 2 {
			k := node.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag != "!!str" {
				return 0, 0, errors.New("模板的顶层字段名须为文本")
			}
			if slices.Contains(clashGenerated, k.Value) {
				return 0, 0, errors.New(k.Value + " 由订阅管理自动生成，请从模板移除")
			}
			if keys[k.Value] {
				return 0, 0, errors.New("YAML 开头包含重复的顶层字段")
			}
			keys[k.Value] = true
		}
		if len(node.Content) > 0 {
			lines := strings.SplitN(raw, "\n", node.Line+1)
			if node.Line > 0 && node.Line <= len(lines) {
				line := strings.TrimPrefix(lines[node.Line-1], "\uFEFF")
				indent = len(line) - len(strings.TrimLeft(line, " "))
			}
		}
	}
	if loc := yamlEnd.FindStringIndex(raw); loc != nil {
		end = loc[0]
	}
	return end, indent, nil
}
