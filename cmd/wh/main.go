// Command wh is the wsl-hub TUI: an app launcher, directory jumper and
// read-only file browser with Windows Explorer integration for WSL.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/config"
	"wsl-hub/internal/ui"
	"wsl-hub/internal/win"
)

// Version is the wsl-hub release shown by --version.
const Version = "0.1.1"

const usageText = `wsl-hub (wh) — WSL 终端工作台：启动程序、跳转目录、浏览文件并联动 Windows 资源管理器

用法:
  wh [选项]

视图与按键（fzf 风格：普通模式下所有可打印字符都输入到当前视图的筛选框）:
  页签 1 启动台 / 2 目录 / 3 文件 或 ? 帮助 可点击；Tab / Shift+Tab 切换视图
  任意可打印字符       输入即筛选（Backspace 删最后一个字符）
  ↑/↓ 或 Ctrl+P/N      移动选中行；PgUp/PgDn 翻页；Home/End 首尾
  Enter                启动程序 / 进入目录 / 打开文件
  Ctrl+Enter (或 Alt+Enter)  在 Windows 资源管理器中打开
  启动台: Ctrl+E 编辑参数；Ctrl+R 刷新；Ctrl+X 显示/隐藏 PATH exe；
          Ctrl+L / Ctrl+W 只看 Linux / Windows；Ctrl+G / Ctrl+U 只看 GUI / CLI
  目录:   Ctrl+B 收藏；Ctrl+D 删除书签（y/n 确认）；Ctrl+R 刷新
  文件:   Ctrl+W Windows 默认程序打开；Ctrl+Y 复制 Windows 路径；
          Ctrl+Shift+Y 复制 WSL 路径（不支持时用预览区按钮）；Ctrl+B 收藏选中目录（否则当前目录）；
          F2 切换隐藏文件；Ctrl+R 刷新；Backspace 上级目录（筛选为空时）
  Ctrl+R               刷新当前视图
  鼠标: 左键单击选中/触发；双击默认动作；左键拖拽选中文本并复制；右键打开
        上下文菜单（↑↓/j/k 移动，Enter 执行，Esc 关闭）；悬停高亮；滚轮滚动
        列表/预览/长菜单；溢出时显示可点击/拖拽的滚动条
  F1                   帮助层（Esc 或 F1 关闭）
  Esc                  有筛选先清空；为空时退出并写 --cwd-file
  Ctrl+C               立即退出（任何模式）并写 --cwd-file 以便 shell cd
  确认框（删除书签）保留 y / Enter 确认，n / Esc 取消

选项:
  --cwd-file <path>    退出时把当前目录写入该文件（配合 shell/wh.sh 实现退出后 cd）
  --no-mouse           关闭鼠标捕获（保留终端原生文本选择 / 右键粘贴）
  --mouse-motion <mode> 鼠标上报模式: all（默认，含悬停 + 拖拽）或 cell（仅拖拽，
                       更省带宽；也可写 ~/.config/wsl-hub/config.json
                       {"mouse_motion": "cell"}）
  --sixel              开启全屏 sixel 图片查看器（文件视图选中图片按 Enter 像素级
                       全屏查看，按任意键返回；需支持 sixel 的终端，如 Windows
                       终端 1.22+；也可写 config.json {"image_preview": "sixel"}）
  --sixel-view <path>  内部使用：直接以 sixel 全屏查看指定图片
  --dir <path>         启动时文件视图所在目录（默认当前目录）
  --view <apps|places|files>  启动时显示的视图（默认 apps）
  --version            显示版本
  --help               显示本帮助

配置与缓存:
  ~/.config/wsl-hub/config.json          {"mouse": false} 关闭鼠标；{"mouse_motion": "cell"} 仅拖拽上报；
                                         {"image_preview": "sixel"} 开启全屏 sixel 图片查看
  ~/.config/run-selector/config.conf     程序额外参数（兼容 rs）
  ~/.config/dir-selector/dirs.conf       目录书签（兼容 ds）
  ~/.cache/wsl-hub/apps.json             程序缓存（24h）
  ~/.cache/wsl-hub/usage.json            启动次数 / 最近启动
  ~/.cache/wsl-hub/visits.json           目录访问记录
  ~/.cache/wsl-hub/launch.log            最近一次后台启动的日志

Shell wrapper（退出后自动 cd）:
  source shell/wh.sh
  wh            # 在 TUI 里选好目录，按 Esc（筛选为空）或 Ctrl+C 退出后 shell 已在该目录
`

func main() {
	fs := flag.NewFlagSet("wh", flag.ExitOnError)
	fs.Usage = func() { fmt.Print(usageText) }
	cwdFile := fs.String("cwd-file", "", "write the current directory to this file on exit")
	noMouse := fs.Bool("no-mouse", false, "disable mouse reporting")
	mouseMotion := fs.String("mouse-motion", "", "mouse reporting mode: all (default, hover + drag) or cell (drag only)")
	dir := fs.String("dir", "", "initial directory for the Files view")
	view := fs.String("view", "apps", "initial view: apps, places or files")
	sixelView := fs.String("sixel-view", "", "internal: full-screen sixel viewer for this image path")
	sixelFlag := fs.Bool("sixel", false, "enable the full-screen sixel image viewer")
	showVersion := fs.Bool("version", false, "print version and exit")
	showHelp := fs.Bool("help", false, "print help and exit")
	_ = fs.Parse(os.Args[1:])

	if *sixelView != "" {
		if err := runSixelViewer(*sixelView); err != nil {
			fmt.Fprintf(os.Stderr, "wh: %v\n", err)
			os.Exit(1)
		}
		return
	}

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
	motion := strings.ToLower(strings.TrimSpace(*mouseMotion))
	if motion == "" {
		motion = strings.ToLower(strings.TrimSpace(runtimeCfg.MouseMotion))
	}
	if motion != "cell" {
		motion = "all"
	}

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
		MouseMotion: motion,
		Sixel:       *sixelFlag || runtimeCfg.SixelEnabled(),
		InitialDir:  *dir,
		InitialView: initialView,
		Distro:      win.DistroLabel(),
	})

	programOpts := []tea.ProgramOption{tea.WithAltScreen()}
	if mouse {
		if motion == "cell" {
			programOpts = append(programOpts, tea.WithMouseCellMotion())
		} else {
			programOpts = append(programOpts, tea.WithMouseAllMotion())
		}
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
