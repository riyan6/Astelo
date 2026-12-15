package server

import (
	"astral/internal/protocol"
	"database/sql"
	"math"
	"net/http"
	"strings"
)

func (t tx) samples(uid, id string, b []byte) M {
	var a protocol.Batch
	decode(b, &a)
	var catalog int64
	t.scan("select catalog_rev from config_meta", nil, &catalog)
	if a.Catalog != catalog {
		fail(409, "CATALOG_STALE", "目录已更新")
	}
	start, end := a.Minute*60000, a.Minute*60000+60000
	require(a.Binding == id && a.Items != nil, "绑定或样本无效")
	duplicate := false
	if a.Job != "" {
		var status string
		require(t.scan("select created_at,expires_at,state from refresh_jobs join refresh_lines on job_id=id where id=? and line_uid=? and catalog_rev=?", []any{a.Job, uid, catalog}, &start, &end, &status), "任务不存在")
		duplicate = status == "done"
		require(duplicate || status == "pending" && end > now(), "任务已过期")
	} else {
		require(a.Minute <= now()/60000 && a.Minute >= now()/60000-1 && now() < start+120000, "采样过期")
	}
	services := t.support(uid)
	profiles := map[string]int64{}
	for _, target := range t.profileTargetsFor(uid, services) {
		profiles[target.UID] = target.Rev
	}
	seen := map[string]bool{}
	accepted := 0
	for _, s := range a.Items {
		require(!seen[s.UID] && s.At >= start && s.At < end && s.At <= now()+5000, "样本目标或时间无效")
		rev, isProfile := profiles[s.UID]
		if isProfile {
			require(s.Rev == rev, "样本目标或时间无效")
		} else {
			var target protocol.Target
			require(t.scan("select host,port,coalesce(local_line_uid,'') from exits where uid=? and endpoint_rev=? and protocol='TCP'", []any{s.UID, s.Rev}, &target.Host, &target.Port, &target.LocalLine) &&
				serviceAllowed(uid, services, target), "样本目标或时间无效")
		}
		seen[s.UID] = true
		switch s.Status {
		case "ok":
			require(s.Delay != nil && *s.Delay >= 0 && *s.Delay <= 3000000, "延迟无效")
		case "timeout", "refused", "unreachable", "dns_error", "blocked", "local_error":
			require(s.Delay == nil, "失败样本不能有延迟")
		default:
			fail(422, "VALIDATION_FAILED", "状态无效")
		}
		if duplicate {
			continue
		}
		sampleTable, latestTable, targetColumn := "samples", "latest", "exit_uid"
		if isProfile {
			sampleTable, latestTable, targetColumn = "profile_samples", "profile_latest", "profile_id"
		}
		if a.Job == "" && t.exec("insert into "+sampleTable+" values(?,?,?,?,?,?,?,?) on conflict do nothing", uid, s.UID, s.Rev, a.Minute, s.Status, s.Delay, s.At, now()) == 0 {
			continue
		}
		accepted++
		t.exec(`insert into `+latestTable+` values(?,?,?,?,?,?) on conflict(line_uid,`+targetColumn+`) do update set endpoint_rev=excluded.endpoint_rev,measured_at=excluded.measured_at,status=excluded.status,delay_us=excluded.delay_us where excluded.measured_at>`+latestTable+`.measured_at or excluded.endpoint_rev>`+latestTable+`.endpoint_rev`, uid, s.UID, s.Rev, s.At, s.Status, s.Delay)
	}
	if a.Job != "" && !duplicate {
		t.exec("update refresh_lines set state='done' where job_id=? and line_uid=?", a.Job, uid)
	}
	return M{"accepted": accepted, "duplicates": len(a.Items) - accepted}
}
func (t tx) latency(r *http.Request, path string, b []byte, measure bool) (int, any) {
	q := r.URL.Query()
	line := q.Get("lineId")
	at := now()
	switch r.Method + " " + path {
	case "GET latency/matrix":
		items := []M{}
		t.each(`select l.id,x.id,x.endpoint_rev,coalesce(m.status,'unknown'),m.measured_at,m.delay_us from lines l cross join exits x left join latest m on l.uid=m.line_uid and x.uid=m.exit_uid and x.endpoint_rev=m.endpoint_rev where x.protocol='TCP' and (x.local_line_uid is null or x.local_line_uid=l.uid) and (?='' or l.id=?)`, []any{line, line}, func(row *sql.Rows) {
			var l, x, s string
			var rev int64
			var ts, d *int64
			check(row.Scan(&l, &x, &rev, &s, &ts, &d))
			var delay any
			if d != nil {
				delay = ms(float64(*d))
			}
			items = append(items, M{"lineId": l, "exitId": x, "endpointRev": rev, "status": s, "measuredAt": ts, "delayMs": delay, "stale": ts != nil && at-*ts > 120000})
		})
		t.each(`select l.id,p.exit_id,p.id,p.endpoint_rev,m.status,m.measured_at,m.delay_us
 from profile_latest m join lines l on l.uid=m.line_uid join exit_profiles p on p.id=m.profile_id and p.endpoint_rev=m.endpoint_rev
 where (?='' or l.id=?) and (p.local_line_uid is null or p.local_line_uid=l.uid)`, []any{line, line}, func(row *sql.Rows) {
			var l, exit, p, status string
			var rev, ts int64
			var d *int64
			check(row.Scan(&l, &exit, &p, &rev, &status, &ts, &d))
			var delay any
			if d != nil {
				delay = ms(float64(*d))
			}
			items = append(items, M{"lineId": l, "exitId": exit, "profileId": p, "endpointRev": rev, "status": status, "measuredAt": ts, "delayMs": delay, "stale": at-ts > 120000})
		})
		return 200, M{"revision": t.revision(), "serverTime": at, "items": items}
	case "GET latency/history":
		return 200, t.historyFor(line, q.Get("exitId"), q.Get("profileId"), q.Get("range"), at)
	case "POST latency/refresh":
		if !measure {
			fail(409, "MEASUREMENT_DISABLED", "延迟测量已关闭")
		}
		var a struct{ LineID string }
		decode(b, &a)
		t.exec("update refresh_lines set state='expired' where state='pending' and job_id in (select id from refresh_jobs where expires_at<=?)", at)
		if t.scan(`select 1 from refresh_lines f join refresh_jobs j on j.id=f.job_id join lines l on l.uid=f.line_uid where (?='' or l.id=?) and (f.state='pending' or j.created_at>?)`, []any{a.LineID, a.LineID, at - 30000}, new(int)) {
			fail(429, "RATE_LIMITED", "已有任务或刷新过快")
		}
		id := random(16)
		t.exec("insert into refresh_jobs select ?,catalog_rev,?,? from config_meta", id, at, at+60000)
		require(t.exec(`insert into refresh_lines select ?,uid,case when last_seen>=? then 'pending' else 'skipped' end from lines left join agents on uid=line_uid where (?='' or id=?)`, id, at-15000, a.LineID, a.LineID) > 0, "线路不存在")
		return 202, M{"jobId": id, "expiresAt": at + 60000}
	}
	if r.Method == "GET" && strings.HasPrefix(path, "latency/refresh/") {
		id := strings.TrimPrefix(path, "latency/refresh/")
		var end int64
		if !t.scan("select expires_at from refresh_jobs where id=?", []any{id}, &end) {
			fail(404, "NOT_FOUND", "任务不存在")
		}
		items := []M{}
		finished := true
		t.each("select id,state from refresh_lines join lines on uid=line_uid where job_id=?", []any{id}, func(row *sql.Rows) {
			var l, s string
			check(row.Scan(&l, &s))
			if s == "pending" {
				if at >= end {
					s = "expired"
				} else {
					finished = false
				}
			}
			items = append(items, M{"lineId": l, "state": s})
		})
		return 200, M{"jobId": id, "finished": finished, "lines": items}
	}
	fail(404, "NOT_FOUND", "接口不存在")
	return 404, nil
}

type stats struct {
	success, failed, excluded    int
	sum, low, high, last, jitter float64
}

func (s *stats) add(status string, d *int64) {
	if d != nil {
		v := float64(*d)
		if s.success == 0 {
			s.low = v
		} else {
			s.jitter += math.Abs(v - s.last)
		}
		s.success++
		s.sum += v
		s.low = min(s.low, v)
		s.high = max(s.high, v)
		s.last = v
	} else if status == "timeout" || status == "refused" || status == "unreachable" {
		s.failed++
	} else {
		s.excluded++
	}
}
func ms(us float64) float64 { return math.Round(us/100) / 10 }
func (s stats) values() (avg, failure any, status string) {
	status = "missing"
	if s.excluded > 0 {
		status = "excluded"
	}
	if n := s.success + s.failed; n > 0 {
		failure = math.Round(float64(s.failed)*10000/float64(n)) / 100
		status = "failed"
	}
	if s.success > 0 {
		avg = ms(s.sum / float64(s.success))
		status = "ok"
		if s.failed > 0 {
			status = "mixed"
		}
	}
	return
}
func (t tx) history(line, exit, span string, at int64) M {
	return t.historyFor(line, exit, "", span, at)
}
func (t tx) historyFor(line, exit, profileID, span string, at int64) M {
	interval := map[string][2]int64{"1h": {60, 1}, "24h": {1440, 15}, "7d": {10080, 120}}[span]
	n, step := interval[0], interval[1]
	require(n > 0, "时间范围无效")
	var l, x, p string
	var rev int64
	require(t.scan("select lines.uid,exits.uid,protocol,endpoint_rev from lines,exits where lines.id=? and exits.id=?", []any{line, exit}, &l, &x, &p, &rev), "线路或落地不存在")
	if p != "TCP" {
		fail(422, "UNSUPPORTED_PROTOCOL", "仅支持 TCP")
	}
	table, column := "samples", "exit_uid"
	if profileID != "" {
		require(t.scan(`select p.endpoint_rev from exit_profiles p where p.id=? and p.exit_id=? and (p.local_line_uid is null or p.local_line_uid=?)`, []any{profileID, exit, l}, &rev), "落地协议不存在")
		table, column, x = "profile_samples", "profile_id", profileID
	}
	end := at/60000 + 1
	start := end - n
	buckets := make([]stats, n/step)
	var all stats
	missing := n
	t.each("select minute,status,delay_us from "+table+" where line_uid=? and "+column+"=? and endpoint_rev=? and minute>=? and minute<? order by minute", []any{l, x, rev, start, end}, func(row *sql.Rows) {
		var minute int64
		var status string
		var d *int64
		check(row.Scan(&minute, &status, &d))
		missing--
		all.add(status, d)
		buckets[(minute-start)/step].add(status, d)
	})
	points := []M{}
	for i, s := range buckets {
		avg, failure, status := s.values()
		points = append(points, M{"time": (start + int64(i)*step) * 60000, "delay": avg, "failure": failure, "status": status})
	}
	avg, failure, _ := all.values()
	summary := M{"avgMs": avg, "minMs": nil, "maxMs": nil, "jitterMs": nil, "failurePct": failure, "successes": all.success, "failures": all.failed, "excluded": all.excluded, "missing": missing}
	if all.success > 0 {
		summary["minMs"] = ms(all.low)
		summary["maxMs"] = ms(all.high)
	}
	if all.success > 1 {
		summary["jitterMs"] = ms(all.jitter / float64(all.success-1))
	}
	out := M{"lineId": line, "exitId": exit, "range": span, "from": start * 60000, "to": end * 60000, "stepMinutes": step, "summary": summary, "points": points}
	if profileID != "" {
		out["profileId"] = profileID
	}
	return out
}
