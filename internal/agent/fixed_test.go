package agent

import (
	"astral/internal/protocol"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestScopedFixedPorts(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	on := true
	a := Agent{Config: Config{Line: "L", Binding: "B", ServerURL: "https://panel.example:1443", Ports: [][2]int{{443, 443}}, ManagedMappings: &on}, key: pub}
	dst := protocol.Target{Host: "sg.example", Port: 1234}
	sign := func(b []byte) string { return base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, b)) }
	dst.Signature = sign(dst.Message())
	// 面板原机升级保留现有权限；高端口安装不能反向静默升权。
	low := protocol.Route{Listen: 443, Rule: "tw", Target: dst}
	high := protocol.Route{Listen: 8443, Rule: "sg", Target: dst}
	raw, _ := json.Marshal(protocol.Snapshot{Schema: 1, Rev: 3, Line: "L", Routes: []protocol.Route{low, high}})
	v := &protocol.Version{Hash: protocol.Hash(raw), Rev: 3}
	proof := sign(protocol.FixedMessage("L", "B", v.Hash))
	a.ManagedMappings = nil
	a.TokenFile = "/etc/astelo-agent/agent.token"
	a.StateDir = "/var/lib/astelo-agent"
	if _, err := a.validateFixed(raw, v, proof); err != nil {
		t.Fatal(err)
	}
	a.Ports = [][2]int{{8443, 8443}}
	if _, err := a.validateFixed(raw, v, proof); err == nil || err.Error() != "LOW_PORT_REQUIRED" {
		t.Fatal(err)
	}
	a.Ports = [][2]int{{443, 443}, {8443, 8443}}
	if _, err := a.validate(raw, v); err != nil {
		t.Fatal(err)
	}
	a.Ports = [][2]int{{443, 443}}
	a.ManagedMappings = &on
	for _, port := range []int{8443, 9443, 80, 22, 1443, 8080, 65536} {
		snap := protocol.Snapshot{Schema: 1, Rev: 2, Line: "L", Routes: []protocol.Route{{Listen: port, Rule: "sg", Target: dst}}}
		raw, _ := json.Marshal(snap)
		v := &protocol.Version{Hash: protocol.Hash(raw), Rev: 2}
		proof := sign(protocol.FixedMessage("L", "B", v.Hash))
		if _, err := a.validateFixed(raw, v, proof); (err == nil) != (port == 8443 || port == 9443) {
			t.Fatal(port, err)
		}
		for _, bad := range []string{"", sign(protocol.FixedMessage("L", "other", v.Hash)), sign(protocol.FixedMessage("other", "B", v.Hash)), sign(protocol.FixedMessage("L", "B", "other"))} {
			if _, err := a.validateFixed(raw, v, bad); err == nil {
				t.Fatal("unscoped port accepted")
			}
		}
		on = false
		if _, err := a.validateFixed(raw, v, proof); err == nil {
			t.Fatal("ignored static configuration")
		}
		on = true
	}
}
