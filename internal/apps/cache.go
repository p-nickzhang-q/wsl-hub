package apps

import (
	"time"

	"wsl-hub/internal/cache"
)

// CacheFileName is the app cache file under ~/.cache/wsl-hub.
const CacheFileName = "apps.json"

// UsageFileName is the launch history file under ~/.cache/wsl-hub.
const UsageFileName = "usage.json"

// LoadCache reads the app cache. A missing or malformed file returns an error
// and a nil cache so callers treat it as a cache miss.
func LoadCache(path string) (*Cache, error) {
	var c Cache
	if err := cache.ReadJSON(path, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// SaveCache writes the app cache atomically.
func SaveCache(path string, c Cache) error {
	if c.ScannedAt.IsZero() {
		c.ScannedAt = time.Now()
	}
	if c.Apps == nil {
		c.Apps = []App{}
	}
	return cache.WriteJSON(path, c)
}
