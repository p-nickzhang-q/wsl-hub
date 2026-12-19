// Command wh is the wsl-hub TUI: an app launcher, directory jumper and
// read-only file browser with Windows Explorer integration for WSL.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/config"
	"wsl-hub/internal/ui"
	"wsl-hub/internal/win"
)

// Version is the wsl-hub release shown by --version.
const Version = "0.1.0"

const usageText = `wsl-hub (wh) — WSL 终端工作台：启动程序、跳转目录、浏览文件并联动 Windows 资源管理器

用法:
  wh [选项]

视图与按键:
  1 / 2 / 3 或 Tab     切换 启动台 / 目录 / 文件
  / 或直接输入         筛选；Esc 清空
  j/k ↑/↓ g/G          移动；h/l ←/→ 上级 / 进入
  Enter                启动程序 / 进入目录 / 打开文件
  启动台: L/W/G/C 过滤 Linux/Windows/GUI/CLI；X 显示/隐藏 Windows PATH exe（默认隐藏）
  Ctrl+Enter (或 Alt+Enter)  在 Windows 资源管理器中打开
  ?                    帮助层；Esc 关闭
  q / Ctrl+C           退出（写 --cwd-file 以便 shell cd）

选项:
  --cwd-file <path>    退出时把当前目录写入该文件（配合 shell/wh.sh 实现退出后 cd）
  --no-mouse           关闭鼠标捕获（保留终端原生文本选择）
  --dir <path>         启动时文件视图所在目录（默认当前目录）
  --view <apps|places|files>  启动时显示的视图（默认 apps）
  --version            显示版本
  --help               显示本帮助

配置与缓存:
  ~/.config/wsl-hub/config.json          {"mouse": false} 可关闭鼠标
  ~/.config/run-selector/config.conf     程序额外参数（兼容 rs）
  ~/.config/dir-selector/dirs.conf       目录书签（兼容 ds）
  ~/.cache/wsl-hub/apps.json             程序缓存（24h）
  ~/.cache/wsl-hub/usage.json            启动次数 / 最近启动
  ~/.cache/wsl-hub/visits.json           目录访问记录
  ~/.cache/wsl-hub/launch.log            最近一次后台启动的日志

Shell wrapper（退出后自动 cd）:
  source shell/wh.sh
  wh            # 在 TUI 里选好目录，按 q 退出后 shell 已经在那个目录
`

func main() {
	fs := flag.NewFlagSet("wh", flag.ExitOnError)
	fs.Usage = func() { fmt.Print(usageText) }
	cwdFile := fs.String("cwd-file", "", "write the current directory to this file on exit")
	noMouse := fs.Bool("no-mouse", false, "disable mouse reporting")
	dir := fs.String("dir", "", "initial directory for the Files view")
	view := fs.String("view", "apps", "initial view: apps, places or files")
	showVersion := fs.Bool("version", false, "print version and exit")
	showHelp := fs.Bool("help", false, "print help and exit")
	_ = fs.Parse(os.Args[1:])

	if *showHelp {
		fmt.Print(usageText)
		return
	}
	if *showVersion {
		fmt.Printf("wsl-hub %s\n", Version)
		return
	}

	paths := config.DefaultPaths()
	runtimeCfg := config.LoadRuntimeConfig(filepath.Join(paths.ConfigDir, config.RuntimeFileName))
	mouse := runtimeCfg.MouseEnabled() && !*noMouse

	initialView := ui.ViewApps
	switch *view {
	case "places":
		initialView = ui.ViewPlaces
	case "files":
		initialView = ui.ViewFiles
	case "apps", "":
		initialView = ui.ViewApps
	default:
		fmt.Fprintf(os.Stderr, "wh: 未知视图 %q（可用: apps, places, files）\n", *view)
		os.Exit(2)
	}

	model := ui.NewModel(ui.Options{
		Paths:       paths,
		CwdFile:     *cwdFile,
		NoMouse:     !mouse,
		InitialDir:  *dir,
		InitialView: initialView,
		Distro:      win.DistroLabel(),
	})

	programOpts := []tea.ProgramOption{tea.WithAltScreen()}
	if mouse {
		programOpts = append(programOpts, tea.WithMouseCellMotion())
	}
	program := tea.NewProgram(model, programOpts...)
	if _, err := program.Run(); err != nil {
		model.Finalize()
		fmt.Fprintf(os.Stderr, "wh: %v\n", err)
		os.Exit(1)
	}
	// Belt and braces: persist cwd/usage/visits even on an unexpected exit.
	model.Finalize()
}
