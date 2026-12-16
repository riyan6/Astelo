package server

import (
	"astral/internal/protocol"
	"encoding/base64"
	"net/url"
	"strings"
)

func (p profile) clientFingerprint() string {
	if p.Fingerprint == "" {
		return "chrome"
	}
	return p.Fingerprint
}

// 订阅传入对外入口；单条导出传入协议自身的端点，不能用落地默认端口代替。
func (p profile) shareLink(name, host string, port int) string {
	address := protocol.Address(host, port)
	// 客户端按 URI 片段而非表单解析备注，空格和字面量 + 必须区分。
	tag := "#" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
	switch p.Protocol {
	case "Shadowsocks":
		// SIP002：AEAD-2022 不再对 method:password 做第二次 Base64。
		auth := p.Method + ":" + url.QueryEscape(p.Password)
		if !strings.HasPrefix(p.Method, "2022-") {
			auth = base64.RawURLEncoding.EncodeToString([]byte(p.Method + ":" + p.Password))
		}
		return "ss://" + auth + "@" + address + tag
	case "Vless":
		q := url.Values{
			"type": {"tcp"}, "security": {"reality"}, "flow": {"xtls-rprx-vision"},
			"encryption": {"none"}, "sni": {p.SNI}, "pbk": {p.PublicKey}, "fp": {p.clientFingerprint()},
		}
		if p.ShortID != "" {
			q.Set("sid", p.ShortID)
		}
		if p.SpiderX != "" {
			q.Set("spx", p.SpiderX)
		}
		return "vless://" + p.UUID + "@" + address + "?" + strings.ReplaceAll(q.Encode(), "+", "%20") + tag
	default:
		fail(422, "UNSUPPORTED_PROTOCOL", "不支持该协议")
		return ""
	}
}

func (t tx) v2rayNRender(c clashSettings, sub clashSubscription) []byte {
	nodes := t.subscriptionNodes(c, sub, c.selectedPolicies(sub))
	links := make([]string, 0, len(nodes))
	for _, n := range nodes {
		p := t.subscriptionProfile(n)
		links = append(links, p.shareLink(n.Name, n.host, n.port))
	}
	return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n"))))
}

func (t tx) exportProfile(id string) M {
	_, p := t.readProfile(id)
	if p.Name == "" {
		t.scan("select name from exits where id=?", []any{p.Exit}, &p.Name)
	}
	return M{"link": p.shareLink(p.Name, p.Host, p.Port)}
}
