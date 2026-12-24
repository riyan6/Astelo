package server

import (
	"astral/internal/protocol"
	"bytes"
	"testing"
)

// Freeze beta.18's strictly decoded shape so adding any field to a TCP-only
// route, even a false bool, fails this test.
type legacyRoute18 struct {
	Rule   string `json:"ruleId"`
	Listen int    `json:"port"`
	Epoch  int64  `json:"epoch"`
	protocol.Target
}
type legacySnapshot18 struct {
	Schema int             `json:"schema"`
	Line   string          `json:"lineUid"`
	Rev    int64           `json:"revision"`
	Routes []legacyRoute18 `json:"listeners"`
}

func TestUDPWireAndOldAgent(t *testing.T) {
	s := database(t)
	uid, binding := seed(t, s)
	on, off := true, false
	rule := Rule{ID: "r", Name: "A", Line: "L", Exit: "A", Port: 40443, Group: "g", Enabled: &on}
	seq := int64(0)
	sync := func(x tx, capable bool) protocol.Reply {
		seq++
		x.udpCapable = capable
		return x.sync(uid, binding, encode(protocol.Report{Seq: seq, Version: "v0.1.0-beta.18", Runtime: "unknown", Binding: binding}), false)
	}
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules", encode(rule))
		r := sync(x, false)
		var old legacySnapshot18
		if err := protocol.Strict(r.Snapshot, &old); err != nil || len(old.Routes) != 1 || !bytes.Equal(encode(old), r.Snapshot) || protocol.Hash(encode(old)) != r.Hash {
			t.Fatal("old agent must decode identical bytes", err)
		}
	})
	rule.UDP = &on
	verify(t, s, "AGENT_UPGRADE_REQUIRED", func(x tx) { x.mutate("PUT", "rules/r", encode(rule)) })
	verify(t, s, "", func(x tx) {
		sync(x, true)
		x.mutate("PUT", "rules/r", encode(rule))
		r := sync(x, true)
		var old legacySnapshot18
		if len(r.Snapshot) == 0 || protocol.Strict(r.Snapshot, &old) == nil || !routesOf(r.Snapshot)[0].UDP {
			t.Fatal("new agent did not receive actual dual snapshot")
		}
		// Old editor doesn't send the field; the desired route and delivery revision cannot change.
		prev := rule
		prev.UDP = nil
		prev.Remark = "edit"
		x.mutate("PUT", "rules/r", encode(prev))
		next := sync(x, true)
		if next.Desired != r.Desired || next.Hash != r.Hash {
			t.Fatal("old editor cleared UDP")
		}
		stale := sync(x, false)
		if stale.Snapshot != nil || stale.Hash != "" || stale.Desired != r.Desired {
			t.Fatal("unsafe downgrade: old agent received a dual or rehashed partial snapshot")
		}
		var state string
		x.scan("select state from deliveries where line_uid=? and rev=?", []any{uid, r.Desired}, &state)
		if state == "applied" {
			t.Fatal("false ACK")
		}
		rule.UDP = &off
		x.mutate("PUT", "rules/r", encode(rule))
		restored := sync(x, false)
		if protocol.Strict(restored.Snapshot, &old) != nil || len(old.Routes) != 1 || bytes.Contains(restored.Snapshot, []byte(`"udp"`)) {
			t.Fatal("legacy recovery did not restore TCP-only shape")
		}
	})
}

func TestEnrollmentOnlyPreflightsEnabledUDPPorts(t *testing.T) {
	releaseFixture(t)
	s := database(t)
	_, _ = seed(t, s)
	// Plan is normally generated before binding a new Agent.
	verify(t, s, "", func(x tx) {
		x.exec("delete from agents")
		for _, r := range []struct {
			id      string
			n       int
			on, udp bool
		}{{"dual", 1443, true, true}, {"tcp", 1444, true, false}, {"off", 1445, false, true}} {
			x.mutate("POST", "rules", encode(Rule{ID: r.id, Line: "L", Exit: "A", Group: "g", Port: r.n, Enabled: &r.on, UDP: &r.udp}))
		}
		p := x.plan("L", 0)
		if len(p.Ports) != 3 || len(p.UDPPorts) != 1 || p.UDPPorts[0] != 1443 {
			t.Fatal(p.Ports, p.UDPPorts)
		}
	})
}
