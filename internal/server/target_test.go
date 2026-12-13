package server

import (
	"astral/internal/protocol"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func TestPublicHost(t *testing.T) {
	for _, host := range []string{"", "localhost", "foo.local", "metadata.google.internal", "127.0.0.1", "::ffff:127.0.0.1", "169.254.169.254", "168.63.129.16", "192.168.0.1", "100.64.1.1", "::1", "fc00::1", "2001:db8::1", "https://example.org", "target.example:80"} {
		if publicHost(host) {
			t.Errorf("accepted %q", host)
		}
	}
	for _, host := range []string{"target.example", "1.1.1.1", "2606:4700:4700::1111"} {
		if !publicHost(host) {
			t.Errorf("rejected %q", host)
		}
	}
}

func TestTargetLifecycle(t *testing.T) {
	s := database(t)
	pub := s.signingKey.Public().(ed25519.PublicKey)
	wrong, _, _ := ed25519.GenerateKey(rand.Reader)
	if s.SetSigningKey(wrong, s.signingKey) == nil || s.SetSigningKey(pub, nil) == nil {
		t.Fatal("accepted invalid key")
	}
	exit := func(id, host string) []byte {
		return encode(M{"id": id, "host": host, "name": id, "port": 443, "region": "日本", "protocol": "TCP", "ipType": "VLESS", "compatGroup": "jp"})
	}
	rule := func(id string, enabled bool) []byte {
		return encode(M{"id": "R", "lineId": "L", "exitId": id, "port": 12345, "enabled": enabled, "compatGroup": "jp"})
	}
	var original protocol.Target
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", encode(M{"id": "L", "name": "line", "region": "日本", "type": "VLESS", "host": "entry.example"}))
		x.mutate("POST", "exits", exit("A", "a.example"))
		original = x.targets()[0]
		if !original.Approved(pub) {
			t.Fatal("new exit not signed")
		}
		x.mutate("POST", "rules", rule("A", true))
		x.mutate("PUT", "exits/A", exit("A", "changed.example"))
		updated := x.targets()[0]
		if !updated.Approved(pub) || updated.Signature == original.Signature || updated.Rev != original.Rev+1 {
			t.Fatal("edit did not replace signature")
		}
		original = updated
	})
	for _, host := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "entry.example", "panel.example"} {
		verify(t, s, "TARGET_DENIED", func(x tx) { x.mutate("PUT", "exits/A", exit("A", host)) })
	}
	verify(t, s, "NOT_FOUND", func(x tx) { x.mutate("POST", "exits/A/approve", []byte("{}")) })
	verify(t, s, "", func(x tx) {
		if x.targets()[0] != original {
			t.Fatal("rejected edit damaged previous exit")
		}
		x.mutate("POST", "exits/import", encode(M{"items": []M{
			{"name": "B", "id": "B", "host": "b.example", "port": 443, "protocol": "TCP", "ipType": "VLESS", "region": "日本", "compatGroup": "jp"},
			{"name": "C", "id": "C", "host": "c.example", "port": 443, "protocol": "TCP", "ipType": "VLESS", "region": "日本", "compatGroup": "jp"},
		}}))
		if !x.targets()[1].Approved(pub) || !x.targets()[2].Approved(pub) {
			t.Fatal("incomplete import")
		}
		// 升级旧库的待签落地。读取页面和保存停用规则都不能替用户激活它们。
		x.exec("update exits set signature='' where id in ('B','C')")
		x.network()
		x.mutate("PUT", "rules/R", rule("B", false))
		if x.targets()[1].Signature != "" {
			t.Fatal("disabled rule activated target")
		}
		x.mutate("POST", "rules/R/enabled", encode(M{"enabled": true}))
		targets := x.targets()
		if targets[0] != original || !targets[1].Approved(pub) || targets[2].Signature != "" {
			t.Fatal("wrong migration scope")
		}
		var uid string
		var rev int64
		x.scan("select uid,desired_rev from lines where id='L'", nil, &uid, &rev)
		snapshot, _ := x.snapshot(uid, rev)
		routes := routesOf(snapshot)
		if len(routes) != 1 || routes[0].Target != targets[1] {
			t.Fatal("latest snapshot is not signed")
		}
	})
}
