package scheduler

import (
	"testing"
	"time"
)

func TestWindowAcrossMidnight(t *testing.T) {
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	cases := []struct {
		hour, min int
		inside    bool
		date      string
	}{{19, 29, false, "2026-12-19"}, {19, 30, true, "2026-12-19"}, {23, 59, true, "2026-12-19"}, {0, 29, true, "2026-12-18"}, {0, 30, false, "2026-12-19"}}
	for _, c := range cases {
		got, d := Window(time.Date(2026, 12, 19, c.hour, c.min, 0, 0, loc), "19:30", "00:30")
		if got != c.inside || d != c.date {
			t.Fatalf("%d:%d got %v %s", c.hour, c.min, got, d)
		}
	}
}
