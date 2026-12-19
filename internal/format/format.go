// Package format contains small human-readable formatting helpers shared by
// the data packages and the UI.
package format

import (
	"fmt"
	"math"
	"time"
)

// Size renders a byte count compactly: 812 B, 1.8 KB, 2.1 MB.
func Size(n int64) string {
	if n < 0 {
		return "?"
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n)
	u := "B"
	for _, next := range units {
		v /= 1024
		u = next
		if v < 1024 {
			break
		}
	}
	if v < 10 {
		return fmt.Sprintf("%.1f %s", v, u)
	}
	return fmt.Sprintf("%.0f %s", v, u)
}

// Ago renders a timestamp relative to now in Chinese: 刚刚 / 3 分钟前 /
// 2 小时前 / 昨天 / 3 天前 / 11-20 / 2025-11-20.
func Ago(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(math.Floor(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(math.Floor(d.Hours())))
	case d < 48*time.Hour:
		return "昨天"
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(math.Floor(d.Hours()/24)))
	}
	if t.Year() == now.Year() {
		return t.Format("01-02")
	}
	return t.Format("2006-01-02")
}

// Stamp renders an absolute timestamp for detail panes.
func Stamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04")
}
