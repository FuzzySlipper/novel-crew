package activity

import (
	"strings"
	"testing"
	"time"
)

func TestParseSkipsBadLinesAndWaitsForPartialOnes(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	good := Line(Entry{Time: t0, Op: "op-1", Event: Started, Actor: "a", Command: "write"})
	data := string(good) + "not json\n" + `{"op":"op-1","event":"exploded"}` + "\n" + string(good) + `{"op":"op-1","ev`
	entries, bad, used := Parse([]byte(data))
	if len(entries) != 2 || bad != 2 {
		t.Errorf("entries %d, bad %d", len(entries), bad)
	}
	if used != len(data)-len(`{"op":"op-1","ev`) {
		t.Errorf("used %d of %d: the partial last line must be left", used, len(data))
	}
}

func TestOps(t *testing.T) {
	t0 := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	entries := []Entry{
		{Time: at(0), Op: "a", Actor: "planner", Command: "run", Event: Started, Host: "here", PID: 10},
		{Time: at(1), Op: "a", Event: RunMade, Run: "r1"},
		{Time: at(2), Op: "b", Actor: "pages", Command: "triage", Event: Started},
		{Time: at(3), Op: "a", Event: Written, Run: "r1", Cost: Float(0.25)},
		{Time: at(4), Op: "b", Event: Finished},
		{Time: at(5), Op: "c", Command: "write", Event: Started, Host: "here", PID: 11},
		{Time: at(6), Op: "d", Command: "write", Event: Started, Host: "elsewhere", PID: 12},
	}
	alive := func(host string, pid int) (bool, bool) {
		if host != "here" {
			return false, false
		}
		return pid == 10, true
	}
	ops := Ops(entries, alive)
	got := []string{}
	for _, o := range ops {
		got = append(got, o.ID+":"+o.State)
	}
	if strings.Join(got, " ") != "a:running b:finished c:interrupted d:running" {
		t.Errorf("ops = %v", got)
	}
	if ops[0].Cost != 0.25 || len(ops[0].Runs) != 1 || ops[0].Last.Event != Written {
		t.Errorf("a = %+v", ops[0])
	}
}
