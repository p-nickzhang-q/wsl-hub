package ui

import (
	"time"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/files"
	"wsl-hub/internal/places"
)

// View identifies the three main views.
type View int

const (
	ViewApps View = iota
	ViewPlaces
	ViewFiles
)

// Title returns the tab label body (without the numeric prefix).
func (v View) Title() string {
	switch v {
	case ViewPlaces:
		return "目录"
	case ViewFiles:
		return "文件"
	default:
		return "启动台"
	}
}

// AppFilter is the 全部/Linux/Windows/CLI/GUI filter.
type AppFilter int

const (
	AppFilterAll AppFilter = iota
	AppFilterLinux
	AppFilterWindows
	AppFilterCLI
	AppFilterGUI
)

// Label returns the chip label.
func (f AppFilter) Label() string {
	switch f {
	case AppFilterLinux:
		return "Linux"
	case AppFilterWindows:
		return "Windows"
	case AppFilterCLI:
		return "CLI"
	case AppFilterGUI:
		return "GUI"
	default:
		return "全部"
	}
}

// PlaceFilter is the 全部/书签/最近/盘符 filter.
type PlaceFilter int

const (
	PlaceFilterAll PlaceFilter = iota
	PlaceFilterBookmarks
	PlaceFilterRecent
	PlaceFilterDrives
)

// Label returns the chip label.
func (f PlaceFilter) Label() string {
	switch f {
	case PlaceFilterBookmarks:
		return "书签"
	case PlaceFilterRecent:
		return "最近"
	case PlaceFilterDrives:
		return "盘符"
	default:
		return "全部"
	}
}

// ToastKind styles a toast line.
type ToastKind int

const (
	ToastOK ToastKind = iota
	ToastErr
	ToastInfo
)

type toastState struct {
	id      int
	text    string
	kind    ToastKind
	expires time.Time
}

type confirmState struct {
	bookmark bookmarkRef
}

// bookmarkRef mirrors config.Bookmark without importing it in the message
// file (keeps the model code tidy).
type bookmarkRef struct {
	Name string
	Path string
}

// appsScannedMsg is delivered when a background app scan finishes.
type appsScannedMsg struct {
	apps   []apps.App
	at     time.Time
	manual bool
	err    error
}

// recentLoadedMsg carries zoxide history (may be empty).
type recentLoadedMsg struct {
	items []places.RecentItem
}

// previewDueMsg fires after the debounce window for generation gen.
type previewDueMsg struct {
	gen int
}

// previewLoadedMsg carries the result of an async preview load.
type previewLoadedMsg struct {
	gen     int
	key     string
	path    string // places: WSL path whose Windows path was resolved
	preview files.Preview
	winPath string
}

// winPathMsg carries an async Windows-path translation for the breadcrumb.
type winPathMsg struct {
	path string
	win  string
}

// toastExpireMsg clears a toast when its timer fires.
type toastExpireMsg struct {
	id int
}

// launchResultMsg reports the outcome of a detached background launch.
type launchResultMsg struct {
	name    string
	err     error
	logTail string
	ok      bool
}

// cliExitMsg reports the exit of a CLI app run via tea.ExecProcess.
type cliExitMsg struct {
	name string
	err  error
}

// editorDoneMsg reports the $EDITOR session for config.conf.
type editorDoneMsg struct {
	err error
	key string
}

// explorerDoneMsg reports a Windows Explorer call.
type explorerDoneMsg struct {
	err error
}

// clipboardDoneMsg reports a clipboard copy.
type clipboardDoneMsg struct {
	err     error
	label   string // "WSL" or "Windows"
	winPath bool
	okToast string // custom success toast (menu copy / selection copy)
}

// openDefaultMsg reports opening a file with the Windows default program.
type openDefaultMsg struct {
	name string
	err  error
}
