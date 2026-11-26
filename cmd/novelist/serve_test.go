package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestServe(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	h.out.Reset()
	code := run(ctx, []string{"serve", "--listen", "127.0.0.1:0"}, h.env)
	if out := h.out.String(); code != exitOK || !strings.Contains(out, "serving on http://127.0.0.1:") || !strings.Contains(out, "stopped") {
		t.Errorf("code %d\n%s%s", code, out, h.err.String())
	}
	for _, args := range [][]string{{"serve", "--listen", "not an address"}, {"serve", "extra"}} {
		if code, _, _ := h.run(args...); code != exitUsage {
			t.Errorf("%v: code %d", args, code)
		}
	}
	if DefaultListen != "0.0.0.0:7480" {
		t.Errorf("default listen = %s", DefaultListen)
	}
}
