package server

import "testing"

func TestProxyTypeGuard(t *testing.T) {
	for raw, want := range map[string]string{"  ss ": "Shadowsocks", "shadowsocks": "Shadowsocks", "vLeSs": "VLESS", "VMESS": "", "trojan": "", "socks5": "", "其他": "", "": ""} {
		if got := proxyType(raw); got != want {
			t.Fatalf("%q: got %q", raw, got)
		}
	}
	s := database(t)
	write := func(code, method, path string, b M) {
		t.Helper()
		verify(t, s, code, func(x tx) { x.mutate(method, path, encode(b)) })
	}
	l := M{"id": "L", "name": "L", "region": "日本", "host": "entry.example", "type": "IEPL"}
	a := M{"id": "A", "name": "A", "region": "日本", "host": "a.example", "port": 443, "protocol": "TCP", "ipType": "机房", "compatGroup": "g"}
	b := M{"id": "B", "name": "B", "region": "日本", "host": "b.example", "port": 443, "protocol": "TCP", "ipType": "VLESS", "compatGroup": "g"}
	r := M{"id": "R", "lineId": "L", "exitId": "A", "enabled": true, "port": 10001, "compatGroup": "g"}
	const missing = "PROXY_TYPE_REQUIRED"
	const mismatch = "PROXY_TYPE_MISMATCH"
	write(missing, "POST", "lines", l)
	write(missing, "POST", "exits", a)
	write(missing, "POST", "exits/import", M{"items": []M{b, a}})
	backup := M{"schemaVersion": 2, "lines": []M{l}, "exits": []M{a, b}, "rules": []M{r}}
	l["type"] = "VLESS"
	a["ipType"] = "SS"
	write(mismatch, "POST", "restore", backup)
	// 历史库即使两端保留相同的旧值，也不能将其当作新协议选用。
	l["type"] = "VMess"
	a["ipType"] = "VMess"
	write(missing, "POST", "lines", l)
	write(missing, "POST", "exits", a)
	write("", "POST", "restore", backup)
	verify(t, s, "", func(x tx) {
		m := x.backup()
		if m.Lines[0].Type != "VMess" || m.Exits[0].IPType != "VMess" || !*m.Rules[0].Enabled {
			t.Fatal("legacy config was rewritten")
		}
	})
	r["remark"] = "保留"
	write("", "PUT", "rules/R", r)
	write(missing, "POST", "rules", M{"id": "R2", "lineId": "L", "exitId": "A", "port": 10002, "enabled": true, "compatGroup": "g"})
	write(missing, "POST", "rules/R/switch", M{"exitId": "A"})
	write(missing, "POST", "rules/R/switch", M{"exitId": "B"})
	r["port"] = 10002
	write(missing, "PUT", "rules/R", r)
	r["port"] = 10001
	a["port"] = 8443
	write(missing, "PUT", "exits/A", a)
	a["port"] = 443
	l["type"] = " ss "
	write("", "PUT", "lines/L", l)
	a["ipType"] = "VLESS"
	write(mismatch, "PUT", "exits/A", a)
	a["ipType"] = "Shadowsocks"
	write("", "PUT", "exits/A", a)
	l["type"] = "VLESS"
	write(mismatch, "PUT", "lines/L", l)
	write(mismatch, "POST", "rules/R/switch", M{"exitId": "B"})
	r["exitId"] = "B"
	write(mismatch, "PUT", "rules/R", r)
	r["id"] = "R2"
	r["port"] = 10002
	r["enabled"] = false
	write(mismatch, "POST", "rules", r)
	verify(t, s, "", func(x tx) {
		var rev, epoch int
		if !x.scan("select desired_rev,epoch from lines join rules on lines.id=rules.line_id where rules.id='R'", nil, &rev, &epoch) || rev != 1 || epoch != 0 || x.backup().Lines[0].Type != "Shadowsocks" {
			t.Fatalf("classification or rejected edit disrupted route: rev=%d epoch=%d", rev, epoch)
		}
	})
	write("", "POST", "rules/R/enabled", M{"enabled": false})
	write("", "PUT", "lines/L", l)
	write(mismatch, "POST", "rules/R/enabled", M{"enabled": true})
	a["ipType"] = "VLESS"
	write("", "PUT", "exits/A", a)
	write("", "POST", "rules/R/enabled", M{"enabled": true})
}

func TestSharedUnsignedExitRequiresAllActivePairs(t *testing.T) {
	s := database(t)
	seed(t, s)
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules", encode(M{"id": "R", "lineId": "L", "exitId": "A", "enabled": true, "port": 10001, "compatGroup": "g"}))
		x.mutate("POST", "lines", encode(M{"id": "M", "host": "second.example", "region": "日本", "name": "M", "type": "VLESS"}))
		x.exec("update lines set type='' where id='L'")
		x.exec("update exits set signature='' where id='A'")
	})
	verify(t, s, "PROXY_TYPE_REQUIRED", func(x tx) {
		x.mutate("POST", "rules", encode(M{"id": "S", "lineId": "M", "exitId": "A", "enabled": true, "port": 10002, "compatGroup": "g"}))
	})
	verify(t, s, "", func(x tx) {
		if x.targets()[0].Signature != "" || len(x.backup().Rules) != 1 {
			t.Fatal("activated unrelated legacy route")
		}
	})
}
