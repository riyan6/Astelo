package server

import (
	"astral/internal/protocol"
	"astral/migrations"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestFixedEntry(t *testing.T) {
	s := database(t)
	uid, binding := seed(t, s)
	line := Line{Type: "VLESS", Asset: Asset{ID: "L", Name: "线路", Region: "日本", Host: "entry.example"}, EntryHost: "IEPL.example", EntryPort: 35896, ListenPort: 18986}
	save := func(l Line, code string) {
		t.Helper()
		verify(t, s, code, func(x tx) { x.mutate("PUT", "lines/L", encode(l)) })
	}
	for _, bad := range []Line{
		{Asset: line.Asset, EntryHost: "external.example"},
		{Asset: line.Asset, EntryHost: "invalid:host", EntryPort: 35896, ListenPort: 18986},
		{Asset: line.Asset, EntryHost: "external.example", EntryPort: 65536, ListenPort: 18986},
		{Asset: line.Asset, EntryHost: "external.example", EntryPort: 35896, ListenPort: -1},
	} {
		save(bad, "VALIDATION_FAILED")
	}
	save(line, "")
	rule := func(id string, port int) []byte {
		return encode(M{"id": id, "lineId": "L", "exitId": "A", "port": port, "enabled": true, "compatGroup": "g"})
	}
	verify(t, s, "LISTEN_PORT_MISMATCH", func(x tx) { x.mutate("POST", "rules", rule("R", 35896)) })
	verify(t, s, "", func(x tx) {
		var rev int64
		x.scan("select desired_rev from lines where id='L'", nil, &rev)
		if rev != 0 {
			t.Fatal("saving mapping activated a listener")
		}
		x.mutate("POST", "rules", rule("R", 18986))
		first := x.sync(uid, binding, encode(protocol.Report{Binding: binding, Seq: 1, Runtime: "unknown"}), true)
		routes := routesOf(first.Snapshot)
		if len(routes) != 1 || routes[0].Listen != 18986 || routes[0].ID != "A" || routes[0].Host != "a.example" || routes[0].Port != 443 {
			t.Fatal(routes)
		}
	})
	verify(t, s, "LISTENER_CONFLICT", func(x tx) { x.mutate("POST", "rules", rule("R2", 18986)) })
	verify(t, s, "LISTEN_PORT_MISMATCH", func(x tx) { x.mutate("PUT", "rules/R", rule("R", 18987)) })
	changed := line
	changed.ListenPort++
	save(changed, "LISTENER_IN_USE")
	changed = line
	changed.EntryHost = "a.example"
	changed.EntryPort = 443
	save(changed, "ENTRY_CONFLICT")
	for _, dup := range []Line{
		{Type: "VLESS", Asset: Asset{ID: "L2", Name: "重名入口", Region: "日本", Host: "second.example"}, EntryHost: "iepl.example", EntryPort: 35896, ListenPort: 18001},
		{Type: "VLESS", Asset: Asset{ID: "L3", Name: "重复监听", Region: "日本", Host: "entry.example"}, EntryHost: "another.example", EntryPort: 35897, ListenPort: 18986},
	} {
		verify(t, s, "LISTENER_CONFLICT", func(x tx) { x.mutate("POST", "lines", encode(dup)) })
	}
	line.EntryPort = 35897
	save(line, "")
	var backup []byte
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules/R/switch", encode(M{"exitId": "B"}))
		next := x.sync(uid, binding, encode(protocol.Report{Binding: binding, Seq: 2, Runtime: "unknown"}), true)
		routes := routesOf(next.Snapshot)
		if next.Desired != 2 || len(routes) != 1 || routes[0].Listen != 18986 || routes[0].ID != "B" || routes[0].Host != "b.example" || routes[0].Epoch != 1 {
			t.Fatal(next.Desired, routes)
		}
		backup = encode(x.backup())
	})
	verify(t, database(t), "", func(x tx) {
		x.mutate("POST", "restore", backup)
		b := x.backup()
		if len(b.Lines) != 1 || b.Lines[0].EntryHost != "iepl.example" || b.Lines[0].EntryPort != 35897 || b.Lines[0].ListenPort != 18986 || b.Rules[0].Port != 18986 {
			t.Fatal(b)
		}
	})
}

func TestMigrateDirectLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(migrations.SQL); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`insert into lines(id,uid,name,region,host) values('L','test','direct','日本','direct.example');
 insert into exits(id,uid,name,region,host,port,protocol,compat_group) values('A','dest','target','日本','exit.example',443,'TCP','g');
 insert into rules(id,line_id,line_host,exit_id,port,enabled,compat_group) values('R','L','direct.example','A',12345,1,'g');`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		verify(t, s, "", func(x tx) {
			b := x.backup()
			var version int
			x.scan("pragma user_version", nil, &version)
			if version != migrations.Version || b.Lines[0].Host != "direct.example" || b.Lines[0].EntryHost != "" || b.Lines[0].EntryPort != 0 || b.Lines[0].ListenPort != 0 || b.Rules[0].Port != 12345 || !*b.Rules[0].Enabled {
				t.Fatal(version, b)
			}
		})
		if err = s.DB.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
