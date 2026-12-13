package agent

import (
	"testing"
	"time"
)

func TestPeriodicDue(t *testing.T) {
	// 分钟边界前 1 ms 收到心跳，下一次已经过了该分钟第 5 秒。
	const start = int64(60000)
	at := start - 1 + (syncInterval + 199*time.Millisecond).Milliseconds()
	if !periodicDue(at, 0) {
		t.Fatal("missed first sync after minute boundary")
	}
	for _, ts := range []int64{at, at + 1, start - 1, start + 60000 - 1} {
		if periodicDue(ts, 1) {
			t.Fatalf("duplicate or regressed minute at %d", ts)
		}
	}
	if periodicDue(start+10000, 0) || !periodicDue(start+60000, 1) {
		t.Fatal("late round cannot fit its budget or next minute was skipped")
	}
}
