package apps

import (
	"sort"
	"strings"
	"time"

	"wsl-hub/internal/cache"
)

// UsageEntry tracks how often and how recently an app was launched.
type UsageEntry struct {
	Count int       `json:"count"`
	Last  time.Time `json:"last"`
}

// UsageStore maps App.UsageKey to its launch history.
type UsageStore map[string]UsageEntry

// LoadUsage reads ~/.cache/wsl-hub/usage.json. Missing or malformed files
// yield an empty store.
func LoadUsage(path string) UsageStore {
	var u UsageStore
	if err := cache.ReadJSON(path, &u); err != nil || u == nil {
		return UsageStore{}
	}
	return u
}

// SaveUsage writes the usage store atomically.
func SaveUsage(path string, u UsageStore) error {
	if u == nil {
		u = UsageStore{}
	}
	return cache.WriteJSON(path, u)
}

// Record bumps the launch counter for key.
func (u UsageStore) Record(key string, now time.Time) {
	if key == "" {
		return
	}
	e := u[key]
	e.Count++
	e.Last = now
	u[key] = e
}

// FrecencyScore combines launch count with recency: recent launches count
// more, old launches decay towards a small fraction of the count.
func FrecencyScore(e UsageEntry, now time.Time) float64 {
	if e.Count <= 0 {
		return 0
	}
	mult := 0.25
	if !e.Last.IsZero() {
		age := now.Sub(e.Last)
		switch {
		case age < time.Hour:
			mult = 4
		case age < 24*time.Hour:
			mult = 2
		case age < 7*24*time.Hour:
			mult = 1
		case age < 30*24*time.Hour:
			mult = 0.5
		}
	}
	return float64(e.Count) * mult
}

// Score returns the frecency score and entry for an app.
func (u UsageStore) Score(a App, now time.Time) (float64, UsageEntry) {
	e := u[a.UsageKey()]
	return FrecencyScore(e, now), e
}

// SortApps returns a new slice ordered by frecency: launched apps first
// (score desc, then last launch, then name), unused apps alphabetically.
func SortApps(list []App, usage UsageStore, now time.Time) []App {
	out := make([]App, len(list))
	copy(out, list)
	sort.SliceStable(out, func(i, j int) bool {
		si, ei := usage.Score(out[i], now)
		sj, ej := usage.Score(out[j], now)
		ui, uj := ei.Count > 0, ej.Count > 0
		if ui != uj {
			return ui
		}
		if ui && uj {
			if si != sj {
				return si > sj
			}
			if !ei.Last.Equal(ej.Last) {
				return ei.Last.After(ej.Last)
			}
		}
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}
