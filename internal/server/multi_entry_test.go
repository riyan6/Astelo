package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"crypto/ed25519"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

// v4 有单一入口和面板安装的 Agent；升级后新增映射，既不换绑也不改变原端口的转发。
func TestMultiEntryUpgrade(t *testing.T) {
	releaseFixture(t)
	path := filepath.Join(t.TempDir(), "v4.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{migrations.SQL, migrations.FixedEntry, migrations.Enrollment, migrations.LocalServices,
		`insert into lines(id,uid,name,region,host,type,entry_host,entry_port,listen_port) values('L','lineUid','HK','中国香港','vps.example','VLESS','iepl.example',443,443);
        insert into agents(line_uid,binding_id,token_hash,issued_at) values('lineUid','binding','unused',1);
        insert into audit(time,actor,action,detail,request_id) values(1,'enrollment','安装绑定','L binding','req')`} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	raw := encode(protocol.Snapshot{Line: "lineUid", Schema: 1, Routes: []protocol.Route{}})
	if _, err = db.Exec("insert into snapshots values('lineUid',0,?,?,1)", raw, protocol.Hash(raw)); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	s.Origin = "https://panel.example"
	pub, priv, _ := ed25519.GenerateKey(nil)
	if err = s.SetSigningKey(pub, priv); err != nil {
		t.Fatal(err)
	}
	var line Line
	verify(t, s, "", func(x tx) {
		if !x.scan("select 1 from agents where line_uid='lineUid' and binding_id='binding' and panel_enrolled", nil, new(int)) {
			t.Fatal("lost panel binding")
		}
		line = x.backup().Lines[0]
		for _, dest := range []struct{ id, typ, group string }{{"hk", "Vless", "hktw"}, {"tw", "Vless", "hktw"}, {"sg", "Shadowsocks", "sg"}, {"wrong", "Vless", "sg"}} {
			x.mutate("POST", "exits", encode(M{"id": dest.id, "name": dest.id, "region": "中国香港", "host": dest.id + ".example", "protocol": "TCP", "ipType": dest.typ, "port": 443, "compatGroup": dest.group}))
		}
		x.mutate("POST", "rules", encode(M{"id": "one", "lineId": "L", "exitId": "hk", "port": 443, "compatGroup": "hktw", "enabled": true}))
	})
	add := func(extra EntryMapping, want string) {
		l := line
		l.Additional = []EntryMapping{extra}
		verify(t, s, want, func(x tx) { x.mutate("PUT", "lines/L", encode(l)) })
	}
	add(EntryMapping{"iepl.example", 443, 8443, "Shadowsocks"}, "LISTENER_CONFLICT")
	add(EntryMapping{"iepl.example", 18443, 443, "Shadowsocks"}, "LISTENER_CONFLICT")
	add(EntryMapping{"sg.example", 443, 8443, "Shadowsocks"}, "ENTRY_CONFLICT")
	add(EntryMapping{"iepl.example", 18443, 8443, "Shadowsocks"}, "")
	verify(t, s, "MAPPINGS_REQUIRED", func(x tx) { x.mutate("PUT", "lines/L", encode(line)) })
	verify(t, s, "TARGET_DENIED", func(x tx) {
		x.mutate("POST", "exits", encode(M{"id": "X", "ipType": "SS", "name": "X", "region": "日本", "host": "iepl.example", "port": 18443, "protocol": "TCP", "compatGroup": "sg"}))
	})
	verify(t, s, "LISTENER_CONFLICT", func(x tx) {
		x.mutate("POST", "exits", encode(M{"id": "X", "ipType": "SS", "name": "X", "region": "日本", "host": "vps.example", "port": 8443, "protocol": "TCP", "compatGroup": "sg"}))
	})
	verify(t, s, "LISTENER_CONFLICT", func(x tx) {
		x.mutate("POST", "lines", encode(M{"id": "M", "type": "SS", "name": "M", "region": "日本", "host": "m.example", "entryHost": "iepl.example", "entryPort": 18443, "listenPort": 9443}))
	})
	verify(t, s, "AGENT_UPGRADE_REQUIRED", func(x tx) {
		x.exec("update agents set version='v0.1.0-beta.10'")
		x.mutate("POST", "rules", encode(M{"id": "two", "lineId": "L", "exitId": "sg", "port": 8443, "compatGroup": "sg", "enabled": true}))
	})
	var saved []byte
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules", encode(M{"id": "two", "lineId": "L", "exitId": "sg", "port": 8443, "compatGroup": "sg", "enabled": true}))
		x.mutate("POST", "rules/one/switch", encode(M{"exitId": "tw"}))
		report := protocol.Report{Seq: 1, Binding: "binding", Runtime: "unknown", Version: "v0.1.0-beta.10"}
		if x.sync("lineUid", "binding", encode(report), true).FixedProof != "" {
			t.Fatal("incompatible field delivered to old agent")
		}
		report.Seq++
		report.Version = "v0.1.0-beta.11"
		r := x.sync("lineUid", "binding", encode(report), true)
		sig, _ := enc.DecodeString(r.FixedProof)
		if !ed25519.Verify(pub, protocol.FixedMessage("lineUid", "binding", r.Hash), sig) {
			t.Fatal("missing proof")
		}
		routes := routesOf(r.Snapshot)
		if len(routes) != 2 || routes[0].ID != "tw" || routes[0].Listen != 443 || routes[0].Epoch != 1 || routes[1].Listen != 8443 || routes[1].ID != "sg" || routes[1].Epoch != 0 {
			t.Fatal(routes)
		}
		saved = encode(x.backup())
	})
	verify(t, s, "PROXY_TYPE_MISMATCH", func(x tx) { x.mutate("POST", "rules/two/switch", encode(M{"exitId": "wrong"})) })
	verify(t, s, "PROXY_TYPE_MISMATCH", func(x tx) {
		l := x.backup().Lines[0]
		l.Additional[0].Type = "Vless"
		x.mutate("PUT", "lines/L", encode(l))
	})
	verify(t, s, "COMPAT_GROUP_MISMATCH", func(x tx) { x.mutate("POST", "rules/one/switch", encode(M{"exitId": "sg"})) })
	verify(t, s, "LISTENER_IN_USE", func(x tx) {
		x.mutate("PUT", "lines/L", encode(M{"id": "L", "name": "line", "type": "VLESS", "host": "vps.example", "region": "日本", "entryHost": "iepl.example", "entryPort": 443, "listenPort": 443, "additionalMappings": []EntryMapping{}}))
	})
	verify(t, database(t), "", func(x tx) {
		x.mutate("POST", "restore", saved)
		p := x.plan("L", 0)
		if !slices.Equal(p.Ports, []int{443, 8443}) || !slices.Contains(p.DenyHosts, "iepl.example") || string(encode(x.backup())) != string(saved) {
			t.Fatal("multi-port backup or enrollment changed")
		}
	})
}
