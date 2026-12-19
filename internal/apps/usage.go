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
// SortApps returns a new slice ordered by frecency: launched apps first
// (score desc, then last launch, then name), unused apps alphabetically.
// Usage keys, scores and lower-cased names are computed once per app so the
// comparator itself allocates nothing and does no map lookups or case folding.
func SortApps(list []App, usage UsageStore, now time.Time) []App {
	type scored struct {
		app   App
		count int
		last  time.Time
		score float64
		name  string
		id    string
	}
	items := make([]scored, len(list))
	for i, a := range list {
		key := a.UsageKey()
		e := usage[key]
		items[i] = scored{
			app:   a,
			count: e.Count,
			last:  e.Last,
			score: FrecencyScore(e, now),
			name:  strings.ToLower(a.Name),
			id:    a.ID,
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ei, ej := &items[i], &items[j]
		ui, uj := ei.count > 0, ej.count > 0
		if ui != uj {
			return ui
		}
		if ui && uj {
			if ei.score != ej.score {
				return ei.score > ej.score
			}
			if !ei.last.Equal(ej.last) {
				return ei.last.After(ej.last)
			}
		}
		if ei.name != ej.name {
			return ei.name < ej.name
		}
		return ei.id < ej.id
	})
	out := make([]App, len(items))
	for i := range items {
		out[i] = items[i].app
	}
	return out
}
