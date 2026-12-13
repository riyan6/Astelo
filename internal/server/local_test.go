package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestSameVPSServiceScope(t *testing.T) {
	t.Run("legacy", func(t *testing.T) { testSameVPSService(t, false) })
	t.Run("public", func(t *testing.T) { testSameVPSService(t, true) })
}

func testSameVPSService(t *testing.T, direct bool) {
	s := database(t)
	uid, binding := seed(t, s)
	write := func(want, method, path string, b M) {
		t.Helper()
		verify(t, s, want, func(x tx) { x.mutate(method, path, encode(b)) })
	}
	local := func(port int) M {
		return M{"id": "Local", "name": "本机落地", "host": "entry.example", "region": "日本", "port": port, "protocol": "TCP", "ipType": "VLESS", "compatGroup": "g"}
	}
	rule := func(line, exit string, port int) M {
		return M{"id": "R", "lineId": line, "exitId": exit, "port": port, "enabled": true, "compatGroup": "g"}
	}
	write("", "POST", "lines", M{"id": "M", "name": "other", "host": "other.example", "region": "日本", "type": "VLESS"})
	second, err := s.Binding("issue", "M")
	if err != nil {
		t.Fatal(err)
	}
	otherUID := second["lineUid"].(string)
	write("TARGET_DENIED", "POST", "exits", local(22))
	write("TARGET_DENIED", "POST", "exits", local(8080))
	write("", "POST", "rules", rule("L", "A", 10001))
	write("LISTENER_CONFLICT", "POST", "exits", local(10001))
	write("", "POST", "exits", local(18443))
	write("LOCAL_SERVICE_IN_USE", "PUT", "lines/L", M{"id": "L", "name": "Entry", "host": "moved.example", "region": "日本", "type": "VLESS"})
	write("LOCAL_SERVICE_IN_USE", "PUT", "lines/L", M{"id": "L", "name": "Entry", "host": "entry.example", "region": "日本", "type": "VLESS", "entryHost": "iepl.example", "entryPort": 33001, "listenPort": 18443})
	write("LOCAL_SERVICE_PENDING", "POST", "rules/R/switch", M{"exitId": "Local"})
	write("LISTENER_CONFLICT", "PUT", "rules/R", rule("L", "A", 18443))
	cross := rule("M", "Local", 10002)
	cross["id"] = "Cross"
	write("LOCAL_LINE_MISMATCH", "POST", "rules", cross)
	svc := protocol.LocalService{Host: "entry.example", Port: 18443}
	report := protocol.Report{Binding: binding, Runtime: "unknown", Seq: 1}
	verify(t, s, "", func(x tx) {
		before := x.sync(uid, binding, encode(report), true)
		if bytes.Contains(before.Snapshot, []byte("localLineUid")) || len(x.targetsFor(uid)) != 3 {
			t.Fatal("legacy agent got local data")
		}
		if !bytes.Contains(encode(x.network()), []byte(`"localLineId":"L","localReady":false`)) {
			t.Fatal("pending status missing")
		}
		report.Seq++
		if direct {
			report.Version = "v0.1.0-beta.10"
		} else {
			report.Version = "v0.1.0-beta.9"
			report.LocalServices = []protocol.LocalService{svc}
		}
		x.sync(uid, binding, encode(report), true)
		x.sync(otherUID, second["bindingId"].(string), encode(protocol.Report{Binding: second["bindingId"].(string), Runtime: "unknown", Seq: 1, Version: report.Version, LocalServices: report.LocalServices}), true)
		if len(x.targetsFor(uid)) != 4 || len(x.targetsFor(otherUID)) != 3 || !bytes.Contains(encode(x.network()), []byte(`"localLineId":"L","localReady":true`)) {
			t.Fatal("service catalog scope or authorization")
		}
	})
	write("", "POST", "rules/R/switch", M{"exitId": "Local"})
	var backup []byte
	verify(t, s, "", func(x tx) {
		report.Seq++
		reply := x.sync(uid, binding, encode(report), true)
		route := routesOf(reply.Snapshot)[0]
		if route.Epoch != 1 || route.LocalLine != uid || route.Port != 18443 || route.Listen != 10001 || !route.Approved(s.signingKey.Public().(ed25519.PublicKey)) {
			t.Fatal("wrong scoped signed target")
		}
		backup = encode(x.backup())
		if direct {
			report.Seq++
			report.Rejected = &protocol.Version{Rev: reply.Desired, Hash: reply.Hash, Code: "LOCAL_SERVICE_UNREACHABLE"}
			x.sync(uid, binding, encode(report), true)
			if !bytes.Contains(encode(x.network()), []byte(`"errorCode":"LOCAL_SERVICE_UNREACHABLE"`)) {
				t.Fatal("preflight failure not visible")
			}
			report.Rejected = nil
		}
		report.Version = "v0.1.0-beta.9"
		report.LocalServices = nil
		report.Seq++
		legacy := x.sync(uid, binding, encode(report), true)
		if legacy.Snapshot != nil || legacy.Hash != "" || len(x.targetsFor(uid)) != 3 {
			t.Fatal("unauthorized snapshot")
		}
	})
	verify(t, database(t), "", func(x tx) {
		x.mutate("POST", "restore", backup)
		if *x.backup().Rules[0].Enabled {
			t.Fatal("restore auto-activated local service")
		}
	})
	write("", "POST", "rules/R/switch", M{"exitId": "B"})
	verify(t, s, "", func(x tx) {
		report.Seq++
		reply := x.sync(uid, binding, encode(report), true)
		if bytes.Contains(reply.Snapshot, []byte("localLineUid")) || routesOf(reply.Snapshot)[0].Epoch != 2 {
			t.Fatal("ordinary route changed")
		}
	})
}

func TestLegacyLocalAddressDoesNotAcquireScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(migrations.SQL + migrations.FixedEntry + migrations.Enrollment); err != nil {
		t.Fatal(err)
	}
	// 旧版中先录入普通落地、后新增同地址线路的存量记录，迁移不能重新签名或赋权。
	if _, err = db.Exec(`insert into exits(id,uid,name,region,host,port,protocol,ip_type,compat_group,signature)
 values('Old','o','old','日本','entry.example',18443,'TCP','VLESS','g','legacy-signature');
 insert into lines(id,uid,name,region,host,type) values('L','l','line','日本','entry.example','VLESS');
 insert into agents(line_uid,binding_id,token_hash,issued_at) values('l','b','token',1)`); err != nil {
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
	verify(t, s, "", func(x tx) {
		targets := x.targetsFor("l")
		if len(targets) != 1 || targets[0].LocalLine != "" || targets[0].Signature != "legacy-signature" || len(x.support("l").legacy) != 0 {
			t.Fatal("migration changed existing authority")
		}
	})
}
