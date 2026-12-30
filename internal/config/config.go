// Package config holds path resolution, on-disk formats shared with rs/ds
// (run-selector config.conf, dir-selector dirs.conf) and wsl-hub's own
// runtime config.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Paths bundles every location wsl-hub reads or writes.
type Paths struct {
	Home            string
	ConfigDir       string // ~/.config/wsl-hub
	CacheDir        string // ~/.cache/wsl-hub
	RunSelectorConf string // ~/.config/run-selector/config.conf
	DirSelectorConf string // ~/.config/dir-selector/dirs.conf
}

// DefaultPaths derives all paths from the current user's home directory.
func DefaultPaths() Paths {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return PathsForHome(home)
}

// PathsForHome builds a Paths rooted at an explicit home directory.
func PathsForHome(home string) Paths {
	cfg := filepath.Join(home, ".config")
	cache := filepath.Join(home, ".cache")
	return Paths{
		Home:            home,
		ConfigDir:       filepath.Join(cfg, "wsl-hub"),
		CacheDir:        filepath.Join(cache, "wsl-hub"),
		RunSelectorConf: filepath.Join(cfg, "run-selector", "config.conf"),
		DirSelectorConf: filepath.Join(cfg, "dir-selector", "dirs.conf"),
	}
}

// RuntimeFileName is the name of the optional runtime config file.
const RuntimeFileName = "config.json"

// RuntimeConfig is the optional ~/.config/wsl-hub/config.json.
type RuntimeConfig struct {
	// Mouse toggles mouse reporting. nil means the default (true).
	Mouse *bool `json:"mouse,omitempty"`
	// MouseMotion selects "all" (hover + drag, default) or "cell" (drag only;
	// lighter on tmux/slow SSH links).
	MouseMotion string `json:"mouse_motion,omitempty"`
	// ImagePreview selects the Files-view image preview: "blocks" (default,
	// ANSI block art in the preview pane) or "sixel" (Enter on an image
	// opens the full-screen pixel-level sixel viewer; needs a sixel-capable
	// terminal such as Windows Terminal 1.22+).
	ImagePreview string `json:"image_preview,omitempty"`
}

// MouseEnabled reports whether mouse reporting should be on.
func (c RuntimeConfig) MouseEnabled() bool {
	if c.Mouse == nil {
		return true
	}
	return *c.Mouse
}

// SixelEnabled reports whether the full-screen sixel image viewer is on.
func (c RuntimeConfig) SixelEnabled() bool {
	return strings.EqualFold(c.ImagePreview, "sixel")
}

// LoadRuntimeConfig reads config.json. Missing or malformed files fall back to
// defaults (mouse enabled) rather than failing startup.
func LoadRuntimeConfig(path string) RuntimeConfig {
	var cfg RuntimeConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	return cfg
}

// ExpandPath expands ~, $HOME and ${HOME} and cleans the result.
func ExpandPath(p, home string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if home != "" {
		if p == "~" {
			p = home
		} else if strings.HasPrefix(p, "~/") {
			p = filepath.Join(home, p[2:])
		}
		p = strings.ReplaceAll(p, "${HOME}", home)
		p = strings.ReplaceAll(p, "$HOME", home)
	}
	p = filepath.Clean(p)
	return p
}

// ShortenHome replaces a leading home directory with ~ for display.
func ShortenHome(p, home string) string {
	if home == "" || p == "" {
		return p
	}
	home = filepath.Clean(home)
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}
