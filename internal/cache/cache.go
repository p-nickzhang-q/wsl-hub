// Package cache provides small JSON file helpers for ~/.cache/wsl-hub.
package cache

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// ReadJSON loads path into v. A missing file is reported as os.ErrNotExist
// (wrapped), malformed content as a decode error.
func ReadJSON[T any](path string, v *T) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return err
		}
		return err
	}
	if len(data) == 0 {
		return errors.New("cache: empty file " + path)
	}
	return json.Unmarshal(data, v)
}

// WriteJSON atomically writes v as indented JSON, creating parent folders.
func WriteJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
