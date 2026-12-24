package server

import (
	"astral/internal/protocol"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

type profile struct {
	Exit        string `json:"exitId"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Method      string `json:"method,omitempty"`
	Password    string `json:"password,omitempty"`
	UUID        string `json:"uuid,omitempty"`
	PublicKey   string `json:"publicKey,omitempty"`
	SNI         string `json:"sni,omitempty"`
	ShortID     string `json:"shortId,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	SpiderX     string `json:"spiderX,omitempty"`
}
type profileSummary struct {
	profile
	ID         string `json:"id"`
	Rev        int64  `json:"endpointRev"`
	Match      string `json:"matchKey"`
	LocalLine  string `json:"localLineId,omitempty"`
	LocalReady *bool  `json:"localReady,omitempty"`
}

var uuidPattern = regexp.MustCompile("^[0-9a-f]{8}-([0-9a-f]{4}-){3}[0-9a-f]{12}$")
var shortPattern = regexp.MustCompile("^([0-9a-f]{2}){0,8}$")
var ssMethods = strings.Fields("aes-256-gcm aes-128-gcm aes-192-gcm chacha20-ietf-poly1305 xchacha20-ietf-poly1305 2022-blake3-aes-128-gcm 2022-blake3-aes-256-gcm 2022-blake3-chacha20-poly1305")

func (p *profile) validate(old profile) {
	p.Host = protocol.Host(p.Host)
	p.Name = clean(p.Name, 100)
	require(p.Host != "" && p.Port > 0 && p.Port <= 65535, "协议地址或端口无效")
	switch p.Protocol {
	case "Shadowsocks":
		require(p.UUID+p.PublicKey+p.SNI+p.ShortID+p.Fingerprint+p.SpiderX == "", "Shadowsocks 不能填写 Vless 字段")
		require(slices.Contains(ssMethods, p.Method), "不支持该加密方式")
		if p.Password == "" && old.Protocol == p.Protocol {
			p.Password = old.Password
		}
		require(strings.TrimSpace(p.Password) != "" && len(p.Password) <= 4096 && strings.IndexFunc(p.Password, unicode.IsControl) < 0, "请填写有效的密码")
		if strings.HasPrefix(p.Method, "2022-") {
			size := 32
			if strings.Contains(p.Method, "aes-128") {
				size = 16
			}
			key, e := base64.StdEncoding.DecodeString(p.Password)
			if e != nil {
				key, e = base64.RawStdEncoding.DecodeString(p.Password)
			}
			require(e == nil && len(key) == size, "密钥长度或格式不符")
		}
	case "Vless":
		require(p.Method+p.Password == "", "Vless 不能填写 Shadowsocks 字段")
		if p.UUID == "" && old.Protocol == p.Protocol {
			p.UUID = old.UUID
		}
		p.UUID = strings.ToLower(p.UUID)
		p.ShortID = strings.ToLower(p.ShortID)
		p.SNI = protocol.Host(p.SNI)
		_, ipErr := netip.ParseAddr(p.SNI)
		require(uuidPattern.MatchString(p.UUID) && shortPattern.MatchString(p.ShortID) && p.SNI != "" && ipErr != nil, "UUID、SNI 或 Short ID 无效")
		p.PublicKey = strings.TrimSuffix(p.PublicKey, "=")
		key, e := base64.RawURLEncoding.DecodeString(p.PublicKey)
		require(e == nil && len(key) == 32 && len(p.PublicKey) == 43, "REALITY 公钥无效")
		p.PublicKey = base64.RawURLEncoding.EncodeToString(key)
		p.Fingerprint = clean(p.Fingerprint, 64)
		p.SpiderX = clean(p.SpiderX, 1024)
	default:
		fail(422, "UNSUPPORTED_PROTOCOL", "仅支持 Shadowsocks 和 Vless REALITY Vision")
	}
}

// 管理端使用独立用途密钥，密文绑定配置 ID 与归属；不写入业务备份或 Agent 快照。
func (t tx) profileMAC(domain string, b []byte) []byte {
	if len(t.signingKey) != ed25519.PrivateKeySize {
		fail(503, "SIGNING_UNAVAILABLE", "管理服务缺少签名凭据")
	}
	h := hmac.New(sha256.New, t.signingKey.Seed())
	h.Write([]byte("astelo/profiles/v1/" + domain + "\x00"))
	h.Write(b)
	return h.Sum(nil)
}
func (t tx) profileCipher() cipher.AEAD {
	block, e := aes.NewCipher(t.profileMAC("encryption", nil))
	check(e)
	a, e := cipher.NewGCMWithRandomNonce(block)
	check(e)
	return a
}
func (t tx) openProfile(target protocol.Target, payload []byte) profile {
	raw, e := t.profileCipher().Open(nil, nil, payload, target.Message())
	if e != nil {
		fail(503, "PROFILE_KEY_MISMATCH", "协议配置无法解密，请核对数据库与签名密钥")
	}
	var p profile
	decode(raw, &p)
	return p
}
func (t tx) matchKey(p profile) string {
	return enc.EncodeToString(t.profileMAC("match", encode([]string{p.Protocol, p.Method, p.Password, p.SNI, p.UUID, p.ShortID})))
}

const profileColumns = "p.id,p.exit_id,p.endpoint_rev,p.host,p.port,p.signature,coalesce(p.local_line_uid,''),p.payload"

func profileDest(a *protocol.Target, payload *[]byte) []any {
	return []any{&a.UID, &a.ID, &a.Rev, &a.Host, &a.Port, &a.Signature, &a.LocalLine, payload}
}
func (t tx) readProfile(id string) (protocol.Target, profile) {
	var a protocol.Target
	var b []byte
	if !t.scan("select "+profileColumns+" from exit_profiles p where p.id=?", []any{id}, profileDest(&a, &b)...) {
		fail(422, "PROFILE_NOT_FOUND", "落地协议不存在，请重新选择")
	}
	return a, t.openProfile(a, b)
}
func (t tx) profiles() map[string][]profileSummary {
	result := map[string][]profileSummary{}
	t.each("select "+profileColumns+" from exit_profiles p order by p.rowid", nil, func(r *sql.Rows) {
		var a protocol.Target
		var b []byte
		check(r.Scan(profileDest(&a, &b)...))
		p := t.openProfile(a, b)
		s := profileSummary{profile: p, ID: a.UID, Rev: a.Rev, Match: t.matchKey(p)}
		s.Password, s.UUID = "", ""
		if a.LocalLine != "" {
			t.scan("select id from lines where uid=?", []any{a.LocalLine}, &s.LocalLine)
			ready := serviceAllowed(a.LocalLine, t.support(a.LocalLine), a)
			s.LocalReady = &ready
		}
		result[a.ID] = append(result[a.ID], s)
	})
	return result
}

func (t tx) changeProfile(method, id string, raw []byte) string {
	var a protocol.Target
	var old profile
	if method != "POST" {
		a, old = t.readProfile(id)
	}
	used := t.scan("select 1 from rule_profiles where profile_id=?", []any{id}, new(int))
	if method == "DELETE" {
		require(len(raw) == 0, "删除请求不接受正文")
		if used {
			fail(409, "PROFILE_IN_USE", "请先从转发候选中移除此协议")
		}
		t.exec("delete from exit_profiles where id=?", id)
		return id
	}
	var p profile
	decode(raw, &p)
	require(t.scan("select id from exits where id=? and protocol='TCP'", []any{p.Exit}, &p.Exit), "请选择 TCP 落地")
	if method == "POST" {
		a = protocol.Target{UID: random(18), ID: p.Exit}
	} else {
		require(a.ID == p.Exit, "不可更改协议所属落地")
	}
	p.validate(old)
	endpointChanged := a.Host != p.Host || a.Port != p.Port
	keyChanged := method == "PUT" && t.matchKey(old) != t.matchKey(p)
	if method == "PUT" && (endpointChanged || keyChanged || old.PublicKey != p.PublicKey) {
		// 候选不等于生效目标。只阻止已启用的当前协议或尚未确认撤下的旧监听。
		if t.scan(`select 1 from rule_profiles rp join rules r on r.id=rp.rule_id
 where rp.profile_id=? and rp.position=0 and r.enabled`, []any{id}, new(int)) {
			fail(409, "PROFILE_IN_USE", "该协议是已启用转发的当前落地，请先切换到其他落地")
		}
		t.reserved(func(_, _ string, r protocol.Route) bool { return r.UID == id })
		if keyChanged && used {
			// 同一候选组仍必须使用相同的认证配置；地址和端口不参与匹配。
			var peers []string
			t.each(`select distinct other.profile_id from rule_profiles selected
 join rule_profiles other on other.rule_id=selected.rule_id
 where selected.profile_id=? and other.profile_id<>?`, []any{id, id}, func(row *sql.Rows) {
				var peer string
				check(row.Scan(&peer))
				peers = append(peers, peer)
			})
			for _, peer := range peers {
				_, other := t.readProfile(peer)
				if t.matchKey(other) != t.matchKey(p) {
					fail(422, "PROFILE_MISMATCH", "候选协议类型或认证配置不一致")
				}
			}
		}
	}
	if endpointChanged {
		a.Host, a.Port, a.LocalLine = p.Host, p.Port, ""
		a.Rev++
		t.signTarget(&a, true)
		// 编辑候选也必须保持本机落地只用于所属线路。未激活的候选无需 Agent 在线。
		if used && a.LocalLine != "" && t.scan(`select 1 from rule_profiles rp
 join rules r on r.id=rp.rule_id join lines l on l.id=r.line_id
 where rp.profile_id=? and (l.uid<>? or l.host<>? or r.port=?)`,
			[]any{id, a.LocalLine, a.Host, a.Port}, new(int)) {
			fail(422, "VALIDATION_FAILED", "本机协议线路不匹配或监听端口冲突")
		}
	}
	payload := t.profileCipher().Seal(nil, nil, encode(p), a.Message())
	t.exec(`insert into exit_profiles(id,exit_id,host,port,endpoint_rev,local_line_uid,signature,payload) values(?,?,?,?,?,nullif(?,''),?,?)
 on conflict(id) do update set host=excluded.host,port=excluded.port,endpoint_rev=excluded.endpoint_rev,
 local_line_uid=excluded.local_line_uid,signature=excluded.signature,payload=excluded.payload`, a.UID, a.ID, a.Host, a.Port, a.Rev, a.LocalLine, a.Signature, payload)
	return a.UID
}

func (t tx) checkProfiles(r *Rule, host string, old *Rule, action ruleWrite) {
	require(action != restoreRule && len(r.ProfileIDs) > 0 && len(r.ProfileIDs) <= 256 && slices.Contains(r.ProfileIDs, r.ProfileID), "请选择当前落地及 1–256 个固定候选")
	var uid, key string
	t.scan("select uid from lines where id=?", []any{r.Line}, &uid)
	seen := map[string]bool{}
	for _, id := range r.ProfileIDs {
		require(!seen[id], "落地协议重复")
		seen[id] = true
		a, p := t.readProfile(id)
		if r.ProfileID == id {
			require(a.ID == r.Exit, "当前协议不属于此落地")
		}
		if key == "" {
			key = t.matchKey(p)
		} else if key != t.matchKey(p) {
			fail(422, "PROFILE_MISMATCH", "候选协议类型或认证配置不一致")
		}
		if a.LocalLine != "" {
			require(a.LocalLine == uid && a.Host == host && a.Port != r.Port, "本机协议线路不匹配或监听端口冲突")
			if old != nil && action == saveRule && old.Line == r.Line && old.Port == r.Port && (!*r.Enabled || *old.Enabled && old.ProfileID == r.ProfileID) && slices.Contains(old.ProfileIDs, id) {
				continue
			}
			if !serviceAllowed(uid, t.support(uid), a) {
				fail(409, "LOCAL_SERVICE_PENDING", "请等待所属线路 Agent 上线并确认支持本机转发")
			}
		}
	}
}
func (t tx) saveProfiles(r Rule) {
	t.exec("delete from rule_profiles where rule_id=?", r.ID)
	pos := 0
	for _, id := range append([]string{r.ProfileID}, r.ProfileIDs...) {
		if pos > 0 && id == r.ProfileID {
			continue
		}
		t.exec("insert into rule_profiles values(?,?,?)", r.ID, pos, id)
		pos++
	}
}
