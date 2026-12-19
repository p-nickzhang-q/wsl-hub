package format

import (
	"testing"
	"time"
)

func TestSize(t *testing.T) {
	cases := map[int64]string{
		0:               "0 B",
		812:             "812 B",
		1024:            "1.0 KB",
		1800:            "1.8 KB",
		10 * 1024:       "10 KB",
		86 * 1024:       "86 KB",
		2 * 1024 * 1024: "2.0 MB",
	}
	for in, want := range cases {
		if got := Size(in); got != want {
			t.Errorf("Size(%d) = %q, want %q", in, got, want)
		}
	}
	if Size(-1) != "?" {
		t.Errorf("Size(-1) = %q", Size(-1))
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		at   time.Time
		want string
	}{
		{now.Add(-10 * time.Second), "刚刚"},
		{now.Add(-3 * time.Minute), "3 分钟前"},
		{now.Add(-2 * time.Hour), "2 小时前"},
		{now.Add(-26 * time.Hour), "昨天"},
		{now.Add(-72 * time.Hour), "3 天前"},
		{time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC), "11-20"},
		{time.Date(2025, 11, 20, 9, 0, 0, 0, time.UTC), "2025-11-20"},
		{time.Time{}, "—"},
	}
	for _, c := range cases {
		if got := Ago(c.at, now); got != c.want {
			t.Errorf("Ago(%v) = %q, want %q", c.at, got, c.want)
		}
	}
	// Future timestamps clamp to "刚刚".
	if got := Ago(now.Add(time.Hour), now); got != "刚刚" {
		t.Errorf("future Ago = %q", got)
	}
}
