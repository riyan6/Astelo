package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestActiveProfileLatencyFromUnchangedAgentProtocol(t *testing.T) {
	s := database(t)
	uid, binding := seed(t, s)
	var first, second, inactive, same, legacy, other string
	var catalogRev, desired int64
	verify(t, s, "", func(x tx) {
		x.addLine(Line{Asset: Asset{ID: "O", Name: "另一条线路", Region: "日本", Host: "another-entry.example"}})
		x.scan("select uid from lines where id='O'", nil, &other)
		p := profile{Protocol: "Shadowsocks", Exit: "A", Host: "a.example", Port: 8443, Method: "aes-256-gcm", Password: "fixture-password"}
		first = x.changeProfile("POST", "", encode(p))
		p.Port = 9443
		second = x.changeProfile("POST", "", encode(p))
		p.Port = 10443
		inactive = x.changeProfile("POST", "", encode(p))
		p.Port = 443
		same = x.changeProfile("POST", "", encode(p))
		on := true
		x.mutate("POST", "rules", encode(Rule{ID: "r1", Name: "香港日常", Line: "L", Exit: "A", Port: 10001, Enabled: &on, ProfileID: first, ProfileIDs: []string{first, second, inactive, same}}))
		x.mutate("POST", "rules", encode(Rule{ID: "r2", Name: "新加坡备用", Line: "L", Exit: "A", Port: 10002, Enabled: &on, ProfileID: second, ProfileIDs: []string{second}}))
		x.mutate("POST", "rules", encode(Rule{ID: "r3", Line: "L", Exit: "A", Port: 10003, Enabled: &on, ProfileID: same, ProfileIDs: []string{same}}))
		x.scan("select uid from exits where id='A'", nil, &legacy)
		x.scan("select catalog_rev from config_meta", nil, &catalogRev)
		reply := x.sync(uid, binding, encode(protocol.Report{Binding: binding, Seq: 1, Version: "v0.1.0-beta.12", Runtime: "unknown"}), true)
		desired = reply.Desired
		if reply.Catalog != catalogRev || len(routesOf(reply.Snapshot)) != 3 {
			t.Fatal("old agent cannot sync new catalog or routes")
		}
		catalog := protocol.Catalog{Rev: reply.Catalog, Targets: x.targetsFor(uid)}
		var clientCatalog protocol.Catalog
		if err := protocol.Strict(encode(catalog), &clientCatalog); err != nil {
			t.Fatal(err)
		}
		targets := map[string]int{}
		for _, target := range clientCatalog.Targets {
			targets[target.UID] = target.Port
			if !target.Approved(s.signingKey.Public().(ed25519.PublicKey)) {
				t.Fatal("unsigned target")
			}
		}
		if targets[first] != 8443 || targets[second] != 9443 || targets[legacy] != 443 || targets[inactive] != 0 || targets[same] != 0 || len(x.targetsFor(other)) != 3 {
			t.Fatal("wrong probe ports, duplicated probe, or unrelated profile exposed")
		}
		at := now()
		primary, secondary, defaultDelay := int64(23100), int64(44700), int64(11500)
		b := protocol.Batch{
			Binding: binding, Catalog: catalogRev, Minute: at / 60000,
			Items: []protocol.Sample{
				{UID: first, Rev: 1, At: at, Status: "ok", Delay: &primary},
				{UID: second, Rev: 1, At: at, Status: "ok", Delay: &secondary},
				{UID: legacy, Rev: 1, At: at, Status: "ok", Delay: &defaultDelay},
			},
		}
		if r := x.samples(uid, binding, encode(b)); r["accepted"] != 3 {
			t.Fatal(r)
		}
		if r := x.samples(uid, binding, encode(b)); r["duplicates"] != 3 {
			t.Fatal(r)
		}
		_, response := x.latency(httptest.NewRequest("GET", "/latency/matrix?lineId=L", nil), "latency/matrix", nil, true)
		readings := map[string]float64{}
		for _, r := range response.(M)["items"].([]M) {
			if r["exitId"] == "A" {
				id, _ := r["profileId"].(string)
				readings[id] = r["delayMs"].(float64)
			}
		}
		if len(readings) != 3 || readings[first] != 23.1 || readings[second] != 44.7 || readings[""] != 11.5 {
			t.Fatal(readings)
		}
		for prof, want := range map[string]float64{first: 23.1, second: 44.7, "": 11.5} {
			if got := x.historyFor("L", "A", prof, "1h", at)["summary"].(M)["avgMs"]; got != want {
				t.Fatalf("want %v, got %v", want, got)
			}
		}
		before, _ := x.snapshot(uid, desired)
		r := x.backup().Rules[0]
		r.Name = "香港 443"
		x.mutate("PUT", "rules/r1", encode(r))
		after, _ := x.snapshot(uid, desired)
		if !bytes.Equal(before, after) || x.scan("select 1 from snapshots where line_uid=? and rev>?", []any{uid, desired}, new(int)) ||
			x.scan("select 1 from config_meta where catalog_rev<>?", []any{catalogRev}, new(int)) || x.backup().Rules[0].Name != r.Name {
			t.Fatal("renaming must not modify listeners, target selection or catalog")
		}
		if got := x.clashChoices()[0].Name; got != "香港 443 · 10001" {
			t.Fatal(got)
		}
		r.Name = ""
		x.mutate("PUT", "rules/r1", encode(r))
		if got := x.backup().Rules[0].Name; got != "香港 443" {
			t.Fatal("old client dropped the name", got)
		}
	})
	verify(t, s, "VALIDATION_FAILED", func(x tx) {
		at, delay := now(), int64(123)
		x.samples(uid, binding, encode(protocol.Batch{Binding: binding, Catalog: catalogRev, Minute: at / 60000,
			Items: []protocol.Sample{{UID: inactive, Rev: 1, At: at, Status: "ok", Delay: &delay}},
		}))
	})
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules/r1/switch", encode(M{"profileId": inactive, "exitId": "A"}))
		if !x.scan("select 1 from config_meta where catalog_rev>?", []any{catalogRev}, new(int)) {
			t.Fatal("active-profile switch did not refresh the catalog")
		}
	})
	verify(t, s, "CATALOG_STALE", func(x tx) {
		x.samples(uid, binding, encode(protocol.Batch{Binding: binding, Catalog: catalogRev, Items: []protocol.Sample{}}))
	})
}

func TestBeta12UpgradePreservesConfirmedRoutesAndHistory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "beta12.db")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	pub, key, _ := ed25519.GenerateKey(nil)
	for _, stmt := range []string{
		"pragma foreign_keys=on", migrations.SQL, migrations.FixedEntry, migrations.Enrollment,
		migrations.LocalServices, migrations.MultiEntry, migrations.Profiles,
		`insert into lines(id,uid,name,region,host,type,entry_host,entry_port,listen_port,desired_rev)
 values('L','lineUID','Tokyo','日本','entry.example','Shadowsocks','external.example',443,443,3);
 insert into additional_mappings values('L','external.example',8443,8443,'Shadowsocks');
 insert into exits(id,uid,name,region,host,port,protocol,ip_type,compat_group)
 values('A','exitUID','A','日本','a.example',443,'TCP','Shadowsocks','legacy');
 insert into rules(id,line_id,line_host,exit_id,port,enabled,compat_group,epoch)
 values('R','L','entry.example','A',443,1,'legacy',1),('S','L','entry.example','A',8443,1,'legacy',2);`,
	} {
		if _, e := db.Exec(stmt); e != nil {
			t.Fatal(e)
		}
	}
	sqlTx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	x := tx{Tx: sqlTx, origin: "https://panel.example", signingKey: key}
	x.signExit("A")
	legacy := x.targets()[0]
	p := x.changeProfile("POST", "", encode(profile{Protocol: "Shadowsocks", Exit: "A", Host: "a.example", Port: 14443,
		Method: "aes-256-gcm", Password: "beta12-fixture-password"}))
	x.saveProfiles(Rule{ID: "S", ProfileID: p, ProfileIDs: []string{p}})
	current, _ := x.readProfile(p)
	before := encode(protocol.Snapshot{Schema: 1, Line: "lineUID", Rev: 3, Routes: []protocol.Route{
		{Target: legacy, Listen: 443, Rule: "R", Epoch: 1},
		{Target: current, Listen: 8443, Rule: "S", Epoch: 2},
	}})
	x.exec("insert into snapshots values('lineUID',3,?,?,1)", before, protocol.Hash(before))
	x.exec("insert into agents(line_uid,binding_id,token_hash,issued_at,applied_rev,version,last_seq) values('lineUID','bind','fixture',1,3,'v0.1.0-beta.12',1)")
	x.exec("insert into latest values('lineUID','exitUID',1,?,'ok',18000)", now())
	x.exec("insert into samples values('lineUID','exitUID',1,?,'ok',18000,?,?)", now()/60000, now(), now())
	if err = sqlTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Close() })
	s.Origin = "https://panel.example"
	if err := s.SetSigningKey(pub, key); err != nil {
		t.Fatal(err)
	}
	verify(t, s, "", func(x tx) {
		rules := x.backup().Rules
		after, hash := x.snapshot("lineUID", 3)
		if len(rules) != 2 || rules[0].Name != "转发 443" || rules[1].Name != "转发 8443" || rules[1].ProfileID != p || !bytes.Equal(before, after) {
			t.Fatal("migrating beta.12 changed old listeners, selected profiles or epochs")
		}
		reply := x.sync("lineUID", "bind", encode(protocol.Report{
			Binding: "bind", Seq: 2, Version: "v0.1.0-beta.12", Runtime: "ready",
			Applied: &protocol.Version{Rev: 3, Hash: hash},
		}), true)
		if reply.Desired != 3 || len(reply.Snapshot) > 0 || x.scan("select 1 from pragma_foreign_key_check", nil, new(int)) {
			t.Fatal("migration unexpectedly republishes routes or breaks references")
		}
		if v := x.history("L", "A", "1h", now())["summary"].(M)["avgMs"]; v != 18.0 {
			t.Fatal("legacy history changed", v)
		}
		if v := x.historyFor("L", "A", p, "1h", now())["summary"].(M)["avgMs"]; v != nil {
			t.Fatal("legacy 443 measurement leaked into a different protocol port")
		}
	})
}
