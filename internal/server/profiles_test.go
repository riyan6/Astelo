package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// 从有生效转发、附加映射与签名快照的 beta.11 升级；新协议绝不隐式替换旧目标。
func TestProfileUpgradeAndSwitch(t *testing.T) {
	file := filepath.Join(t.TempDir(), "v5.db")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	pub, key, _ := ed25519.GenerateKey(nil)
	old := protocol.Target{UID: "exitUID", ID: "A", Rev: 1, Host: "a.example", Port: 443}
	old.Signature = enc.EncodeToString(ed25519.Sign(key, old.Message()))
	before := encode(protocol.Snapshot{Schema: 1, Line: "lineUID", Rev: 1, Routes: []protocol.Route{{Target: old, Listen: 443, Rule: "R"}}})
	for _, stmt := range []string{migrations.SQL, migrations.FixedEntry, migrations.Enrollment, migrations.LocalServices, migrations.MultiEntry,
		`insert into lines(id,uid,name,region,host,type,entry_host,entry_port,listen_port,desired_rev) values('L','lineUID','L','日本','entry.example','VLESS','external.example',443,443,1);
 insert into additional_mappings values('L','external.example',18443,8443,'Shadowsocks');
 insert into exits(id,uid,name,region,host,port,protocol,ip_type,compat_group) values('A','exitUID','A','日本','a.example',443,'TCP','VLESS','legacy');
 insert into rules(id,line_id,line_host,exit_id,port,enabled,compat_group) values('R','L','entry.example','A',443,1,'legacy');`} {
		if _, e := db.Exec(stmt); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := db.Exec("update exits set signature=?", old.Signature); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("insert into snapshots values('lineUID',1,?,?,1)", before, protocol.Hash(before)); e != nil {
		t.Fatal(e)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	open := func() *Server {
		s, e := Open(file)
		if e != nil {
			t.Fatal(e)
		}
		s.Origin = "https://panel.example"
		if e = s.SetSigningKey(pub, key); e != nil {
			t.Fatal(e)
		}
		return s
	}
	s := open()
	if err = s.Admin("admin@example.org", "test-profile-password", false); err != nil {
		t.Fatal(err)
	}
	defer func() { s.DB.Close() }()
	write := func(want, method, path string, v any) string {
		t.Helper()
		var id string
		verify(t, s, want, func(x tx) {
			var raw []byte
			if v != nil {
				raw = encode(v)
			}
			_, out := x.write(method, path, fmt.Sprintf("\"%d\"", x.revision()), random(16), raw)
			if ids, ok := out.(M)["ids"].([]string); ok {
				id = ids[0]
			}
		})
		return id
	}
	write("", "POST", "exits", M{"id": "B", "name": "B", "region": "日本", "protocol": "TCP", "host": "b.example", "port": 443})
	ss := profile{Protocol: "Shadowsocks", Method: "aes-256-gcm", Exit: "A", Password: "fixture!private", Host: "ss.example", Port: 9001}
	first := write("", "POST", "profiles", ss)
	ss.Port = 9002
	second := write("", "POST", "profiles", ss)
	ss.Port = 9003
	other := write("", "POST", "profiles", ss)
	ss.Password += "!"
	wrong := write("", "POST", "profiles", ss)
	ss.Host = "127.0.0.1"
	write("TARGET_DENIED", "POST", "profiles", ss)
	v := profile{Protocol: "Vless", Exit: "A", UUID: "ff000000-0000-4000-8000-000000000000", PublicKey: base64.RawURLEncoding.EncodeToString(pub), SNI: "one.example", ShortID: "aabb", Host: "v.example", Port: 9443}
	v1 := write("", "POST", "profiles", v)
	v.Port = 10443
	v.Exit = "B"
	v.UUID = strings.ToUpper(v.UUID)
	v.SNI = strings.ToUpper(v.SNI)
	v.ShortID = strings.ToUpper(v.ShortID)
	v2 := write("", "POST", "profiles", v)
	v.ShortID = "ac"
	v3 := write("", "POST", "profiles", v)
	verify(t, s, "", func(x tx) {
		snap, _ := x.snapshot("lineUID", 1)
		if x.scan("select 1 from snapshots where rev>1", nil, new(int)) || !bytes.Equal(snap, before) || len(x.backup().Rules[0].ProfileIDs) != 0 {
			t.Fatal("legacy target changed")
		}
	})
	sr := M{"id": "S", "lineId": "L", "exitId": "A", "port": 8443, "enabled": true}
	write("VALIDATION_FAILED", "POST", "rules", sr)
	sr["profileId"] = first
	for _, bad := range []string{wrong, v1} {
		sr["profileIds"] = []string{first, bad}
		write("PROFILE_MISMATCH", "POST", "rules", sr)
	}
	sr["profileIds"] = []string{first, second}
	write("", "POST", "rules", sr)
	vr := M{"id": "R", "lineId": "L", "exitId": "A", "port": 443, "enabled": true, "profileId": v1, "profileIds": []string{v1, v3}}
	write("PROFILE_MISMATCH", "PUT", "rules/R", vr)
	vr["profileIds"] = []string{v1, v2}
	write("", "PUT", "rules/R", vr)
	write("VALIDATION_FAILED", "POST", "rules/S/switch", M{"profileId": other, "exitId": "A"})
	write("", "POST", "rules/S/switch", M{"profileId": second, "exitId": "A"})
	write("", "POST", "rules/R/switch", M{"profileId": v2, "exitId": "B"})
	write("PROFILE_IN_USE", "DELETE", "profiles/"+first, nil)
	write("PROFILE_IN_USE", "DELETE", "exits/A", nil)
	write("", "DELETE", "profiles/"+wrong, nil)
	if e := s.DB.Close(); e != nil {
		t.Fatal(e)
	}
	s = open()
	wrongPub, wrongKey, _ := ed25519.GenerateKey(nil)
	if s.SetSigningKey(wrongPub, wrongKey) == nil {
		t.Fatal("accepted mismatched backup key")
	}
	verify(t, s, "", func(x tx) {
		r := x.backup().Rules
		if len(r) != 2 || r[0].ProfileID != v2 || r[1].ProfileID != second || len(r[1].ProfileIDs) != 2 {
			t.Fatal("selection not persisted")
		}
		var rev int64
		x.scan("select desired_rev from lines", nil, &rev)
		raw, _ := x.snapshot("lineUID", rev)
		routes := routesOf(raw)
		if len(routes) != 2 || routes[0].Port != 10443 || routes[1].Port != 9002 || routes[0].Epoch != 2 || routes[1].Epoch != 1 || !routes[0].Approved(pub) || !routes[1].Approved(pub) {
			t.Fatal("wrong endpoints, signatures or independent epochs")
		}
		net := encode(x.network())
		if !bytes.Contains(net, []byte(`"matchKey"`)) {
			t.Fatal("missing safe metadata")
		}
		for _, secret := range []string{"fixture!private", strings.ToLower(v.UUID)} {
			for _, b := range [][]byte{raw, net, encode(x.backup()), encode(x.targets())} {
				if bytes.Contains(b, []byte(secret)) {
					t.Fatal("secret exposed")
				}
			}
			if x.scan("select 1 from exit_profiles where instr(payload,?)>0 union all select 1 from audit where instr(detail,?)>0", []any{[]byte(secret), secret}, new(int)) {
				t.Fatal("secret stored as plaintext")
			}
		}
		if x.scan("select 1 from pragma_foreign_key_check", nil, new(int)) {
			t.Fatal("invalid relation after migration")
		}
	})
}

// 已选候选不是当前运行目标。既可修正地址，也不能破坏仍引用它的规则/未撤下监听。
func TestInactiveCandidateProfileEdit(t *testing.T) {
	s := database(t)
	uid, binding := seed(t, s)
	var a, b string
	var fixed profile
	var report = protocol.Report{Binding: binding, Seq: 1, Runtime: "unknown", Version: "v0.1.0-beta.18"}
	var original protocol.Reply
	p := profile{Protocol: "Vless", UUID: "ff000000-0000-4000-8000-000000000000",
		PublicKey: base64.RawURLEncoding.EncodeToString(make([]byte, 32)), SNI: "site.example",
		ShortID: "aabb", Host: "a.example", Port: 443, Exit: "A"}
	edit := func(code string, body profile) {
		t.Helper()
		verify(t, s, code, func(x tx) { x.mutate("PUT", "profiles/"+b, encode(body)) })
	}
	verify(t, s, "", func(x tx) {
		a = x.mutate("POST", "profiles", encode(p))["ids"].([]string)[0]
		p.Exit = "B" // B's resource has its own correct host. Its copied protocol does not.
		b = x.mutate("POST", "profiles", encode(p))["ids"].([]string)[0]
		x.addLine(Line{Asset: Asset{ID: "Elsewhere", Name: "另一条入口", Host: "elsewhere.example", Region: "日本"}})
		x.mutate("POST", "rules", encode(M{"id": "R", "lineId": "L", "port": 10001, "exitId": "A", "enabled": true, "profileId": a, "profileIds": []string{a, b}}))
		// B is also the selected target of a disabled rule; this is not an active forwarding listener.
		x.mutate("POST", "rules", encode(M{"id": "D", "lineId": "L", "port": 10002, "exitId": "B", "enabled": false, "profileId": b, "profileIds": []string{b}}))
		original = x.sync(uid, binding, encode(report), true)
		report.Seq++
		report.Runtime = "ready"
		report.Applied = &protocol.Version{Rev: original.Desired, Hash: original.Hash}
		x.sync(uid, binding, encode(report), true)
	})
	fixed = p
	fixed.Host, fixed.Port = "b.example", 8443
	edit("", fixed)
	verify(t, s, "", func(x tx) {
		target, metadata := x.readProfile(b)
		if target.Host != "b.example" || target.Port != 8443 || target.Rev != 2 || !target.Approved(s.signingKey.Public().(ed25519.PublicKey)) || metadata.UUID != p.UUID {
			t.Fatal("edited inactive endpoint not signed/revisioned correctly")
		}
		raw, hash := x.snapshot(uid, original.Desired)
		var desired int64
		x.scan("select desired_rev from lines where uid=?", []any{uid}, &desired)
		if desired != original.Desired || hash != original.Hash || !bytes.Equal(raw, original.Snapshot) {
			t.Fatal("editing a candidate changed active routes")
		}
		rules := x.backup().Rules
		if rules[0].ProfileID != a || len(rules[0].ProfileIDs) != 2 || rules[0].ProfileIDs[1] != b || rules[1].ProfileID != b {
			t.Fatal("candidate order or disabled rule changed")
		}
	})
	// Unrelated changes must not silently make this candidate unusable in any referring rule.
	bad := fixed
	bad.ShortID = "abcd"
	edit("PROFILE_MISMATCH", bad)
	bad = fixed
	bad.Host = "elsewhere.example"
	edit("VALIDATION_FAILED", bad)
	bad = fixed
	bad.Host, bad.Port = "entry.example", 10001
	edit("LISTENER_CONFLICT", bad)
	verify(t, s, "", func(x tx) {
		got, _ := x.readProfile(b)
		if got.Host != fixed.Host || got.Port != fixed.Port || got.Rev != 2 {
			t.Fatal("rejected edits mutated the endpoint")
		}
		x.mutate("POST", "rules/R/switch", encode(M{"exitId": "B", "profileId": b, "mode": "force"}))
		report.Seq++
		reply := x.sync(uid, binding, encode(report), true)
		route := routesOf(reply.Snapshot)[0]
		if route.UID != b || route.Host != fixed.Host || route.Port != fixed.Port || route.Rev != 2 || route.Epoch != 1 || !route.Approved(s.signingKey.Public().(ed25519.PublicKey)) {
			t.Fatal("switch did not publish corrected candidate")
		}
		report.Seq++
		report.Applied = &protocol.Version{Rev: reply.Desired, Hash: reply.Hash}
		x.sync(uid, binding, encode(report), true)
	})
	another := fixed
	another.Port++
	edit("PROFILE_IN_USE", another)
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules/R/switch", encode(M{"exitId": "A", "profileId": a, "mode": "force"}))
	})
	// Desired state is already A; Agent has not yet confirmed that B has stopped serving.
	edit("DRAIN_REQUIRED", another)
	verify(t, s, "", func(x tx) {
		report.Seq++
		reply := x.sync(uid, binding, encode(report), true)
		report.Seq++
		report.Applied = &protocol.Version{Rev: reply.Desired, Hash: reply.Hash}
		x.sync(uid, binding, encode(report), true)
	})
	edit("", another)
	verify(t, s, "", func(x tx) {
		got, _ := x.readProfile(b)
		if got.Port != another.Port || got.Rev != 3 {
			t.Fatal("candidate edit should succeed after old listener is acknowledged withdrawn")
		}
	})
}
