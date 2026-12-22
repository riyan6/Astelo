package server

import (
	"astral/internal/protocol"
	"fmt"
	"testing"
)

func verify(t *testing.T, s *Server, code string, f func(tx)) {
	t.Helper()
	e := s.transact(f)
	if code == "" && e == nil {
		return
	}
	if p, ok := e.(problem); !ok || p.code != code {
		t.Fatalf("expected %s, got %v", code, e)
	}
}
func TestWrites(t *testing.T) {
	s := database(t)
	if err := s.Admin("admin@example.org", "temporary-test-password", false); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"id":"L","host":"Entry.example","region":"日本","type":"VLESS","name":"line"}`)
	var result string
	for i := 0; i < 2; i++ {
		verify(t, s, "", func(x tx) {
			_, a := x.write("POST", "lines", `"0"`, "key", body)
			if i == 1 && result != string(encode(a)) {
				t.Fatal("replay")
			}
			result = string(encode(a))
		})
	}
	verify(t, s, "IDEMPOTENCY_CONFLICT", func(x tx) { x.write("POST", "lines", `"0"`, "key", append(body, ' ')) })
	verify(t, s, "INVALID_JSON", func(x tx) { x.mutate("POST", "lines", []byte(`{"id":"L","ID":"M"}`)) })
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			results <- s.transact(func(x tx) {
				x.write("POST", "lines", `"1"`, fmt.Sprint(i), []byte(fmt.Sprintf(`{"id":"L%d","name":"new","region":"日本","type":"VLESS","host":"new.example"}`, i)))
			})
		}()
	}
	failed := 0
	for range 2 {
		if e := <-results; e != nil {
			if p, ok := e.(problem); !ok || p.status != 412 {
				t.Fatal(e)
			}
			failed++
		}
	}
	if failed != 1 {
		t.Fatal(failed)
	}
	verify(t, s, "COMPAT_GROUP_REQUIRED", func(x tx) {
		x.mutate("POST", "exits/import", []byte(`{"items":[{"id":"a","name":"a","host":"a.example","region":"日本","port":443,"protocol":"TCP","ipType":"VLESS","compatGroup":"g"},{"name":"b","host":"b.example","region":"日本","port":443,"protocol":"TCP","ipType":"VLESS"}]}`))
	})
	verify(t, s, "", func(x tx) {
		if len(x.backup().Exits) != 0 || x.revision() != 2 {
			t.Fatal("partial change")
		}
	})
}
func TestLineAutoUUID(t *testing.T) {
	s := database(t)
	if err := s.Admin("admin@example.org", "temporary-test-password", false); err != nil {
		t.Fatal(err)
	}
	var firstID string
	var firstResp string
	body := []byte(`{"host":"auto.example","region":"日本","type":"VLESS","name":"自动编号线路"}`)
	for i := range 2 {
		verify(t, s, "", func(x tx) {
			_, raw := x.write("POST", "lines", `"0"`, "auto-key", body)
			if i == 0 {
				res := raw.(M)
				ids, ok := res["ids"].([]string)
				if !ok || len(ids) != 1 || !uuidPattern.MatchString(ids[0]) || ids[0][14] != '4' {
					t.Fatalf("expected uuid v4 in ids, got %#v", res["ids"])
				}
				firstID = ids[0]
				firstResp = string(encode(res))
				return
			}
			if string(encode(raw)) != firstResp {
				t.Fatalf("idempotent replay mismatch: %s vs %s", encode(raw), firstResp)
			}
		})
	}
	verify(t, s, "", func(x tx) {
		x.mutate("PUT", "lines/"+firstID, []byte(`{"host":"auto.example","region":"日本","type":"VLESS","name":"已更新"}`))
		var name string
		if !x.scan("select name from lines where id=?", []any{firstID}, &name) || name != "已更新" {
			t.Fatalf("expected updated line %s, got %q", firstID, name)
		}
	})
	verify(t, s, "VALIDATION_FAILED", func(x tx) {
		x.mutate("PUT", "lines/"+firstID, []byte(`{"id":"other","host":"auto.example","region":"日本","type":"VLESS","name":"错误"}`))
	})
}
func seed(t *testing.T, s *Server) (string, string) {
	t.Helper()
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L","host":"entry.example","region":"日本","type":"VLESS","name":"线路"}`))
		for _, id := range []string{"A", "B", "C"} {
			x.mutate("POST", "exits", encode(M{"id": id, "host": id + ".example", "name": id, "protocol": "TCP", "ipType": "VLESS", "region": "日本", "port": 443, "compatGroup": "g"}))
		}
	})
	m, e := s.Binding("issue", "L")
	if e != nil {
		t.Fatal(e)
	}
	return m["lineUid"].(string), m["bindingId"].(string)
}
func TestOfflineAndReceipts(t *testing.T) {
	s := database(t)
	uid, id := seed(t, s)
	var first, last protocol.Reply
	var op string
	report := protocol.Report{Binding: id, Seq: 1, Runtime: "unknown"}
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules", []byte(`{"id":"R","lineId":"L","exitId":"A","port":10001,"enabled":true,"compatGroup":"g"}`))
		first = x.sync(uid, id, encode(report), true)
		old := x.mutate("POST", "rules/R/switch", []byte(`{"exitId":"B","mode":"force"}`))
		op = x.mutate("POST", "rules/R/switch", []byte(`{"exitId":"C"}`))["operationId"].(string)
		if x.operation(old["operationId"].(string))["state"] != "superseded" {
			t.Fatal("not superseded")
		}
		report.Seq++
		report.Applied = &protocol.Version{Rev: first.Desired, Hash: first.Hash}
		report.Runtime = "ready"
		last = x.sync(uid, id, encode(report), true)
		r := routesOf(last.Snapshot)[0]
		if r.ID != "C" || r.Epoch != 2 || last.Desired != 3 {
			t.Fatal(r, last.Desired)
		}
		report.Seq++
		report.Applied = &protocol.Version{Rev: last.Desired, Hash: last.Hash}
		x.sync(uid, id, encode(report), true)
		report.Seq++
		if x.sync(uid, id, encode(report), true).Snapshot != nil {
			t.Fatal("ACK replay")
		}
		var n int
		x.scan("select count(*) from audit where operation_id=? and action='applied'", []any{op}, &n)
		if n != 1 || x.operation(op)["state"] != "applied" {
			t.Fatal(n)
		}
	})
	verify(t, s, "STALE_REPORT", func(x tx) { x.sync(uid, id, encode(report), true) })
	report.Seq++
	report.Applied = &protocol.Version{Rev: first.Desired, Hash: first.Hash}
	verify(t, s, "REPORT_MISMATCH", func(x tx) { x.sync(uid, id, encode(report), true) })
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "rules/R/enabled", []byte(`{"enabled":false}`))
		raw, _ := x.snapshot(uid, 4)
		if string(encode(routesOf(raw))) != "[]" {
			t.Fatal(string(raw))
		}
		if x.mutate("POST", "rules/R/switch", []byte(`{"exitId":"A"}`))["state"] != "saved" {
			t.Fatal("disabled switch")
		}
	})
	verify(t, s, "DRAIN_REQUIRED", func(x tx) { x.mutate("DELETE", "exits/C", nil) })
	if _, e := s.Binding("revoke", "L"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Binding("issue", "L"); e == nil {
		t.Fatal("retired binding reused")
	}
	if _, e := s.Binding("confirm-retired", "L"); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Binding("issue", "L"); e != nil {
		t.Fatal(e)
	}
}
func TestMeasurements(t *testing.T) {
	s := database(t)
	uid, id := seed(t, s)
	var a protocol.Batch
	verify(t, s, "", func(x tx) {
		var rev int64
		x.scan("select catalog_rev from config_meta", nil, &rev)
		u := x.targets()[0].UID
		end := now() / 60000
		for i, status := range []string{"ok", "timeout", "dns_error", "ok", "ok"} {
			d := []int{10000, 0, 0, 12000, 20000}[i]
			var delay any
			if status == "ok" {
				delay = d
			}
			x.exec("insert into samples values(?,?,?,?,?,?,?,?)", uid, u, 1, end-4+int64(i), status, delay, now(), now())
		}
		data := x.history("L", "A", "1h", now())
		sum := data["summary"].(M)
		if sum["jitterMs"] != 5.0 || sum["avgMs"] != 14.0 || sum["failurePct"] != 25.0 || sum["missing"] != int64(55) {
			t.Fatal(sum)
		}
		for span, n := range map[string]int{"1h": 60, "24h": 96, "7d": 84} {
			if len(x.history("L", "A", span, now())["points"].([]M)) != n {
				t.Fatal(span)
			}
		}
		a = protocol.Batch{Binding: id, Catalog: rev, Minute: end, Items: []protocol.Sample{{UID: x.targets()[1].UID, Rev: 1, At: now(), Status: "ok", Delay: new(int64)}}}
		if x.samples(uid, id, encode(a))["accepted"] != 1 || x.samples(uid, id, encode(a))["duplicates"] != 1 {
			t.Fatal("duplicate")
		}
		if x.history("L", "B", "1h", now())["summary"].(M)["avgMs"] != 0.0 {
			t.Fatal("zero")
		}
		if x.history("L", "C", "1h", now())["summary"].(M)["failurePct"] != nil {
			t.Fatal("missing")
		}
		x.mutate("PUT", "exits/B", []byte(`{"id":"B","host":"new.example","region":"日本","port":8443,"name":"B","protocol":"TCP","ipType":"VLESS","compatGroup":"g"}`))
		if x.history("L", "B", "1h", now())["summary"].(M)["avgMs"] != nil {
			t.Fatal("endpoint revision")
		}
	})
	verify(t, s, "CATALOG_STALE", func(x tx) { x.samples(uid, id, encode(a)) })
}

func TestRestoreAndValidation(t *testing.T) {
	s := database(t)
	raw := []byte(`{"lines":[{"id":"L","agent":"在线","host":"2001:db8::1","name":"line","region":"日本"}],"exits":[{"id":"A","name":"a","host":"a.example","port":443,"protocol":"TCP","compatGroup":"g","region":"日本"}],"rules":[{"id":"r","lineId":"L","exitId":"A","enabled":false,"port":10001,"compatGroup":"g","connections":17,"speed":24}],"logs":[{"action":"test"}]}`)
	verify(t, s, "", func(x tx) {
		x.restore(raw, true)
		if len(x.backup().Lines) > 0 {
			t.Fatal("preview modified database")
		}
		x.mutate("POST", "restore", raw)
		if len(x.backup().Rules) != 1 || x.backup().Schema != 2 {
			t.Fatal("restore")
		}
	})
	verify(t, s, "RESTORE_NOT_EMPTY", func(x tx) { x.restore(raw, false) })
	verify(t, s, "COMPAT_GROUP_IN_USE", func(x tx) {
		x.mutate("PUT", "exits/A", []byte(`{"id":"A","host":"a.example","name":"a","region":"日本","port":443,"protocol":"TCP","ipType":"VLESS","compatGroup":"other"}`))
	})
	verify(t, s, "VALIDATION_FAILED", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L2","host":"a.example","region":"日本","type":"VLESS","name":"line","expires":"2026-02-29"}`))
	})
	if protocol.Host("2001:0db8:0:0::1") != "2001:db8::1" || protocol.Host("bad:443") != "" || protocol.Host("1.2.3") != "" {
		t.Fatal("host validation")
	}
}
func TestPartialAndRetry(t *testing.T) {
	s := database(t)
	uid, id := seed(t, s)
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L2","name":"two","host":"two.example","region":"日本","type":"VLESS"}`))
	})
	bind, e := s.Binding("issue", "L2")
	if e != nil {
		t.Fatal(e)
	}
	second := bind["lineUid"].(string)
	verify(t, s, "", func(x tx) {
		for _, l := range []string{"L", "L2"} {
			x.mutate("POST", "rules", encode(M{"id": "r" + l, "lineId": l, "exitId": "A", "enabled": true, "port": 10001, "compatGroup": "g"}))
		}
		for _, u := range []string{uid, second} {
			_, h := x.snapshot(u, 1)
			binding := id
			if u == second {
				binding = bind["bindingId"].(string)
			}
			x.sync(u, binding, encode(protocol.Report{Binding: binding, Seq: 1, Runtime: "ready", Applied: &protocol.Version{Rev: 1, Hash: h}}), true)
		}
		// 同一批签名目标下，模拟两个不同的入口本机端口策略。
		op := publish(x, "test", "", uid)
		if op["state"] != "pending" {
			t.Fatal(op)
		}
	})
	verify(t, s, "", func(x tx) {
		x.exec("update rules set port=10002")
		op := publish(x, "test", "", "")
		_, a := x.snapshot(uid, 3)
		_, b := x.snapshot(second, 2)
		_, previous := x.snapshot(second, 1)
		x.sync(uid, id, encode(protocol.Report{Binding: id, Seq: 2, Runtime: "ready", Applied: &protocol.Version{Rev: 3, Hash: a}}), true)
		x.sync(second, bind["bindingId"].(string), encode(protocol.Report{Binding: bind["bindingId"].(string), Seq: 2, Runtime: "ready", Applied: &protocol.Version{Rev: 1, Hash: previous}, Rejected: &protocol.Version{Rev: 2, Hash: b, Code: "LISTEN_DENIED"}}), true)
		if x.operation(op["operationId"].(string))["state"] != "partial" {
			t.Fatal(op)
		}
		retry := x.mutate("POST", "lines/L2/retry", []byte(`{"failedRev":2}`))
		if retry["state"] != "pending" {
			t.Fatal(retry)
		}
	})
}

func TestSwitchOnlyDisconnectsAffectedEndpoints(t *testing.T) {
	s := database(t)
	seed(t, s)
	verify(t, s, "", func(x tx) {
		for i, exit := range []string{"A", "B", "C"} {
			x.mutate("POST", "rules", encode(M{"id": exit, "lineId": "L", "port": 10001 + i, "exitId": exit, "enabled": true, "compatGroup": "g"}))
		}
	})
	verify(t, s, "VALIDATION_FAILED", func(x tx) {
		x.mutate("POST", "rules/A/switch", encode(M{"exitId": "B", "mode": "smooth"}))
	})
	verify(t, s, "", func(x tx) {
		checkEpoch := func(want ...int) {
			t.Helper()
			for i, id := range []string{"A", "B", "C"} {
				var got int
				if !x.scan("select epoch from rules where id=?", []any{id}, &got) || got != want[i] {
					t.Fatalf("rule %s epoch %d, want %d", id, got, want[i])
				}
			}
		}
		x.mutate("POST", "rules/A/switch", encode(M{"exitId": "A"}))
		x.mutate("POST", "exits", encode(M{"id": "Alias", "host": "A.example", "name": "Alias", "protocol": "TCP", "ipType": "VLESS", "region": "日本", "port": 443, "compatGroup": "g"}))
		x.mutate("POST", "rules/A/switch", encode(M{"exitId": "Alias"}))
		checkEpoch(0, 0, 0)
		edit := M{"id": "A", "lineId": "L", "port": 10001, "exitId": "B", "enabled": true, "compatGroup": "g"}
		x.mutate("PUT", "rules/A", encode(edit))
		edit["remark"] = "only remark"
		x.mutate("PUT", "rules/A", encode(edit))
		shared := M{"id": "B", "name": "renamed", "host": "B.EXAMPLE", "region": "日本", "protocol": "TCP", "ipType": "VLESS", "port": 443, "compatGroup": "g"}
		x.mutate("PUT", "exits/B", encode(shared))
		checkEpoch(1, 0, 0)
		shared["port"] = 444
		x.mutate("PUT", "exits/B", encode(shared))
		checkEpoch(2, 1, 0)
		shared["host"] = "new.example"
		x.mutate("PUT", "exits/B", encode(shared))
		checkEpoch(3, 2, 0)
	})
}
