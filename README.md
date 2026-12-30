# WSL Hub

给 WSL 用的终端 TUI 工作台 —— 一个二进制、三个视图：

- **启动台**：启动 Linux `.desktop` / 用户 bin / Windows 开始菜单 `.lnk`（已过滤安装器/帮助/更新器等噪音），Windows PATH `.exe` 默认隐藏、按 `Ctrl+X` 显示；带 frecency 排序、筛选、额外参数（兼容 `rs` 的 `config.conf`）。输入采用 fzf 风格：所有可打印字符直接进筛选框。
- **目录**：书签（兼容 `ds` 的 `dirs.conf`）+ 最近访问（zoxide / 内置记录）+ Windows 盘符，退出后 shell 自动 `cd`。
- **文件**：只读文件浏览 + 文本预览（png/jpg/jpeg/gif/webp/bmp 选中时直接显示图片；可选全屏 sixel 像素级查看），随时把目录 / 文件交给 Windows 资源管理器、Windows 默认程序或剪贴板。

鼠标和键盘都能完成全部动作；鼠标为 Herdr 风格：悬停高亮、右键上下文菜单、拖拽选择复制、可点/可拖滚动条、底部提示与帮助页签可点。设计与视觉规范见 [`docs/design.md`](docs/design.md) 与 [`docs/design-board.html`](docs/design-board.html)（v0.1.1）。

```
 ◆ wsl-hub   1 启动台   2 目录   3 文件   ? 帮助                    Ubuntu-24.04 · WSL2
 ⌕ 搜索程序…                                 全部  Linux  Windows  CLI  GUI  EXE
  常用 · 3 项                                    │ ◆ Visual Studio Code GUI LNX
▌▸ Visual Studio Code GUI LNX  ~/.local/share…  │ 类型      GUI · Linux 应用
 ▸ Windows Terminal GUI WIN    Start Menu       │ 命令      code --unity-launch
 ▸ docker CLI LNX              ~/.local/bin     │ 来源      ~/.local/share/applications/code.desktop
                                                 │ 启动      38 次 · 上次 2 小时前
                                                 │ Enter 启动 · Ctrl+Enter 打开位置 · Ctrl+E 编辑参数
                                                 │  启动 ⏎   打开位置 ⌃⏎   编辑参数 ⌃E
 3 个程序 · 缓存 3 分钟前
 输入  筛选   Enter  启动   Ctrl+Enter  资源管理器   Ctrl+E  参数   Ctrl+X  exe   F1  帮助   Esc  清空/退出
```

## 一键安装（Release）

```sh
curl -fsSL https://github.com/p-nickzhang-q/wsl-hub/releases/latest/download/install.sh | bash
```

脚本按 `uname -m` 选择 amd64 / arm64 包，把 `wh` 装到 `~/.local/bin/wh`，并把 `wh` 的 cd 包装函数写入 `~/.bashrc` / `~/.zshrc`（已存在则跳过）。之后执行 `source ~/.bashrc`（或新开终端）即可 `wh`。

也可以手动从 [Releases](https://github.com/p-nickzhang-q/wsl-hub/releases) 下载 `wsl-hub-linux-amd64.tar.gz` / `wsl-hub-linux-arm64.tar.gz`，解压后把 `wh` 放到 PATH。

## 构建与安装

需要 Go 1.21+（本机使用 Go 1.27.5）。依赖只有 Bubble Tea v1 + Lipgloss。

```sh
cd ~/develop/wsl-hub
go build -o wh ./cmd/wh                # 单二进制，约 7 MB
install -Dm755 wh ~/.local/bin/wh      # 放进 PATH
./wh --help                            # 查看选项
```

质量检查：

```sh
gofmt -l .                             # 应无输出
go vet ./...
go test ./...
WH_INTEGRATION=1 go test ./internal/apps -run TestIntegrationRealScan -v   # 可选：真实 WSL 环境扫描
```

## 在 WSL 里使用（退出后自动 cd）

`shell/wh.sh` 提供 `wh` 函数（以及 `wslh` 别名）：用临时 `--cwd-file` 启动 TUI，退出后读取文件并 `cd` 过去。

```sh
echo 'source ~/develop/wsl-hub/shell/wh.sh' >> ~/.bashrc   # 或 ~/.zshrc
source ~/develop/wsl-hub/shell/wh.sh

wh                # 打开工作台；在文件视图选好目录后按 Esc（空筛选）或 Ctrl+C，shell 就停在那里
wslh              # 同 wh
wh --view files   # 直接进文件视图
wh --dir /mnt/d/Android/Projects
```

- 不想改动 shell 时也可直接运行 `wh --cwd-file /tmp/wh-cwd`，自己读取该文件。
- 二进制不叫 `wh` 或不在 PATH 时：`export WH_BIN=/path/to/wh`。
- 如果 rc 文件里已有 `wh` 的旧别名，脚本里的 shell 函数会覆盖它；`source` 后再 `type wh` 确认是函数。

## 键位

输入是 **fzf 风格**：普通模式下**所有可打印字符**（字母 `q j k g l e d w r y b h`、数字 `1 2 3`、`/`、`?`、`.`、空格、中文……）都追加到当前视图的筛选框；**不再有单字母快捷键**，打字筛选不会被误触发（例如输入 `idea` 只会筛出 IntelliJ IDEA，不会打开编辑器）。动作全部在 `Enter` / `Tab` / `Esc` / `F1` `F2` 和 `Ctrl+<键>` 上。筛选查询按视图分别保存，输入后光标立即更新，`Enter` 对选中项执行默认动作。

| 全局 | 说明 |
| --- | --- |
| 任意可打印字符 | 输入即筛选当前视图（`/` 也是普通字符） |
| `Backspace` | 删除筛选的最后一个字符；筛选为空时在文件视图返回上级目录 |
| `Esc` | 有筛选 → 清空筛选；筛选为空 → 退出并写 `--cwd-file`；帮助层 / 删除确认框打开时 → 关闭 / 取消 |
| `Ctrl+C` | 立即退出并写 `--cwd-file`（任何模式都生效，包括帮助 / 确认框） |
| `↑` `↓` / `Ctrl+P` `Ctrl+N` | 移动选中行 |
| `PgUp` `PgDn` / `Home` `End` | 翻页 / 首尾 |
| `Tab` / `Shift+Tab` | 切换 启动台 / 目录 / 文件 视图（点击顶部页签同效） |
| `Enter` | 默认动作：启动程序 / 进入目录 / 打开文件 |
| `Ctrl+Enter` / `Alt+Enter` | 在 Windows 资源管理器打开（见下方终端说明） |
| `Ctrl+Y` / `Ctrl+Shift+Y` | 复制 Windows / WSL 路径（见下方终端说明） |
| `F1` | 打开帮助层（也可点击 `? 帮助` 页签）；`Esc` / `F1` 关闭 |
| `Ctrl+R` | 刷新当前视图（启动台重新扫描 / 目录重读 / 文件重读） |

**启动台**

| 键 | 说明 |
| --- | --- |
| `Enter` | 启动选中程序（Linux GUI/Windows 后台拉起；Linux CLI 前台接管终端，退出后回到 TUI） |
| `Ctrl+E` | 在 `$EDITOR` 中编辑 `config.conf` 里该程序的额外参数（不存在时追加 `命令名=` 模板） |
| `Ctrl+R` | 重新扫描并刷新缓存 |
| `Ctrl+X` | 显示 / 隐藏 Windows PATH `.exe` 条目（默认隐藏，对应筛选行 `EXE` 徽标） |
| `Ctrl+L` / `Ctrl+W` | 只看 Linux / Windows（再按一次取消） |
| `Ctrl+G` / `Ctrl+U` | 只看 GUI / CLI（再按一次取消） |

**目录**

| 键 | 说明 |
| --- | --- |
| `Enter` | 进入选中目录并切到文件视图，同时记录访问 |
| `Ctrl+Enter` | 在 Windows 资源管理器打开选中目录 |
| `Ctrl+B` | 把选中的目录（书签/最近/盘符）加入 `dirs.conf`，按 basename 命名，已存在则跳过 |
| `Ctrl+D` | 删除选中的书签（确认框：`y`/`Enter` 确认，`n`/`Esc` 取消） |
| `Ctrl+R` | 重新读取书签 / 盘符 / zoxide 最近 |

**文件**

| 键 | 说明 |
| --- | --- |
| `Enter` | 目录：进入；文件：用 Windows 默认程序打开（开启 sixel 后：图片为全屏 sixel 查看） |
| `Backspace` | 筛选为空时返回上级目录（并选中刚才所在的子目录） |
| `Ctrl+W` | 用 Windows 默认程序打开选中文件（`wslview` 优先，否则 `cmd.exe /c start "" "<winpath>"`） |
| `Ctrl+Enter` | 目录：资源管理器打开当前目录；文件：`explorer.exe /select,"<winpath>"` |
| `Ctrl+Y` | 复制 Windows 路径（`clip.exe`，回退 `wl-copy`/`xclip`/`xsel`） |
| `Ctrl+Shift+Y` | 复制 WSL 路径（终端不支持独立序列时见下方说明；预览区「复制 WSL 路径」按钮始终可用） |
| `Ctrl+B` | 收藏选中的目录（光标在文件 / 上级行时收藏当前目录） |
| `F2` | 显示 / 隐藏隐藏文件 |
| `Ctrl+R` | 刷新目录与预览 |

图片预览：文件视图选中 png / jpg / jpeg / gif / webp / bmp 时，右侧预览区直接以 ANSI 色块绘制图片（自适应缩放到预览区、居中、不放大；GIF/WebP 动图只显示第一帧并在提示里标帧数；透明像素落在预览区背景色上）。超过 32 MB 或超过 4800 万像素的图片不做图片预览，回退到二进制提示；图片预览不滚动、不占滚动条。其它文件仍走文本预览（前 40 行 / 64KB）。

### 全屏 sixel 图片查看器（可选）

字符块预览的分辨率上限是终端格子；要像素级清晰用 sixel 位图协议。开启后文件视图选中图片按 `Enter` 进入全屏 sixel 查看（像素级清晰、按任意键返回文件列表），`Ctrl+W` 仍交给 Windows 默认程序：

- `wh --sixel` 或 `~/.config/wsl-hub/config.json` 写 `{"image_preview": "sixel"}`；默认关闭（块状预览）。
- 需要支持 sixel 的终端：Windows 终端 1.22+、xterm（`--enable-sixel`）、foot、wezterm、mlterm、contour、iTerm2、tmux（需编译 sixel）等；不支持的终端会看到乱码，请勿开启。
- 实现：`cmd/wh/sixelview.go`（独立查看器，经 `tea.ExecProcess` 挂起 TUI 运行）+ `internal/sixel`（编码器：2:1 像素宽高比、`#n;2;R;G;B` 百分比色寄存器、每带最多 24 遍颜色 overdraw、`!n` 行内 RLE）；尺寸按终端格子与 10×20 虚拟格子几何自适应、不拉伸。截图 / 像素画近乎无损，照片为调色板近似。
- 也可直接跑 `wh --sixel-view <图片路径>` 单独看图。

确认框（删除书签）保留 `y` / `n` / `Enter` / `Esc`；帮助层里 `Esc` / `F1` 关闭、`Tab`/`Shift+Tab` 关掉帮助并切视图、`Ctrl+C` 退出，其他字符忽略。

### 关于 `Ctrl+Enter`

终端传统协议里 `Ctrl+Enter` 与 `Enter` 往往不可区分。wsl-hub 对以下输入都按 `Ctrl+Enter` 处理：

- `Alt+Enter`（大多数终端会发送 `ESC CR`，Bubble Tea 能识别）——**最可靠的替代键，全局可用**；
- kitty 键盘协议 / xterm `modifyOtherKeys` 的 `Ctrl+Enter` 序列（`CSI 13;5u`、`CSI 27;5;13~`），Bubble Tea v1 会当作未知 CSI 消息交给 wsl-hub 解析；
- 不支持这些协议的终端里，请用 `Alt+Enter`，或点击预览区的「资源管理器 / 打开位置」按钮。

### 关于 `Ctrl+Shift+Y`

多数终端会把 `Ctrl+Shift+Y` 折叠成 `Ctrl+Y`（不传 Shift 信息），此时 `Ctrl+Y` 复制 Windows 路径。支持 kitty CSI-u / xterm `modifyOtherKeys` 的终端会发送独立序列（`CSI 121;6u`、`CSI 27;6;121~`），wsl-hub 识别为复制 WSL 路径。所有终端都可以点击文件预览区的「复制 Win 路径」/「复制 WSL 路径」按钮完成两种复制。

## 鼠标（Herdr 风格，鼠标优先）

默认开启 mouse reporting（`tea.WithMouseAllMotion()`，同时上报悬停与拖拽）。鼠标可完成全部操作，键盘始终有等价键。

| 动作 | 结果 |
| --- | --- |
| 悬停 | 行 / 页签 / 筛选徽标 / 面包屑 / 预览按钮 / 底部按键提示 / 滚动条轨道与滑块高亮；不改变选中行、不做 I/O；目标不变时直接复用上一帧（`BenchmarkHoverMotionNoChange` ~118 ns / 48 B） |
| 单击列表行 | 选中并刷新预览（同 `↑↓` / `Ctrl+P N`） |
| 双击列表行 | 默认动作：启动程序 / 进入目录 / 打开文件（同 `Enter`；同一行 400ms 内） |
| 单击顶部页签 | 切换 `1 启动台` / `2 目录` / `3 文件` / `? 帮助`（页签上的 1/2/3 只是标签，键盘用 `Tab`） |
| 单击筛选徽标 | 切换过滤（启动台：全部/Linux/Windows/CLI/GUI + `EXE` 开关；目录：全部/书签/最近/盘符）；点当前激活的回到「全部」 |
| 单击面包屑（文件视图） | 跳到该级目录 |
| 单击预览区按钮 | 同对应快捷键（启动 / 打开位置 / 编辑参数 / 进入 / 资源管理器 / 收藏 / Windows 打开 / 复制 Win 路径 / 复制 WSL 路径） |
| 单击底部按键提示 | 执行对应按键动作（`Enter` 启动、`Ctrl+R` 刷新、`F1` 帮助、`F2` 隐藏、`Backspace` 上级、`Esc` 清空/退出…）；帮助层的 `Esc/F1` 关闭帮助（顶栏「Esc 关闭帮助」也可点）、`Tab` 切换视图、`Ctrl+C` 退出均可点 |
| 左键按住拖拽 | 从任意文本区域（列表、预览、帮助层、右键菜单、顶栏）选区：实时高亮，松开复制到剪贴板（`clip.exe` → `wl-copy` → `xclip`）并 toast `已复制 N 字符`；支持 CJK 双宽字符（选区落在宽字符任意半格都会包含整个字）；移动阈值 2 格，未超过阈值仍按普通单击处理；拖选不会触发所在行/按钮的点击动作；选区在点击别处、`Esc`、切换视图、打开右键菜单时清除 |
| 右键 | 在指针处打开上下文菜单（自动钳制在终端边界内）；在列表行上右键会先选中该行并清除选区；预览区右键给出当前选中项的动作；页签/顶栏/空白/底栏右键给出全局菜单 |
| 菜单内操作 | 悬停高亮菜单项；单击执行；滚轮滚动长菜单；键盘 `↑↓` / `j/k` / `Ctrl+P/N` 移动、`Enter` 执行、`Esc` / 点击菜单外 / 再次右键关闭；分隔线与灰显禁用项不可选 |
| 滚轮 | 指针在预览区 → 滚动预览文本；否则滚动列表（每次 3 行）；菜单打开且在菜单上 → 滚动长菜单 |
| 滚动条 | 列表或预览内容溢出时在右缘显示（预留 1 列，不遮挡文字）：点击轨道按比例跳转并可直接继续拖动；按住滑块或轨道任意位置拖动都按比例顺滑滚动（列表映射到可见首行并选中对应项，预览映射到 `previewScroll`）；拖动不会触发行点击/悬停/右键/拖选，窗口 resize 或列表变短时状态自动钳制/取消拖动；滚轮照常可用；轨道与滑块悬停高亮 |
| 右键粘贴冲突 | 若终端把右键映射为粘贴或不转发 SGR 右键事件（如 Windows Terminal 默认设置），用 `Ctrl+Shift+V` / 中键粘贴；`--no-mouse` 关闭捕获后恢复终端原生右键粘贴。开启 mouse reporting 后原生文本选择按住 `Shift`（Windows Terminal / GNOME Terminal 惯例） |

**右键上下文菜单内容**：

- **启动台行**：启动 (`Enter`)、打开位置 (`Ctrl+Enter`)、编辑额外参数 (`Ctrl+E`)、复制命令、复制名称、显示/隐藏 Windows PATH exe (`Ctrl+X`)、刷新 (`Ctrl+R`)
- **目录行**：进入 (`Enter`)、资源管理器打开 (`Ctrl+Enter`)、收藏 (`Ctrl+B`)、删除书签 (`Ctrl+D`，非书签行灰显不可点)、复制路径 (`Ctrl+Shift+Y`)、刷新 (`Ctrl+R`)
- **文件行**：打开/进入 (`Enter`)、资源管理器打开 (`Ctrl+Enter`)、Windows 默认程序打开 (`Ctrl+W`，目录/上级灰显)、复制 WSL 路径 (`Ctrl+Shift+Y`)、复制 Windows 路径 (`Ctrl+Y`)、收藏此目录 (`Ctrl+B`，仅目录行，收藏右击的那个目录)、显示/隐藏隐藏文件 (`F2`)、刷新 (`Ctrl+R`)
- **页签 / 顶栏 / 空白 / 底栏**：启动台 / 目录 / 文件（当前视图灰显）、帮助 (`F1`)、刷新 (`Ctrl+R`)、退出 (`Ctrl+C`)；文件视图下额外有收藏当前目录 (`Ctrl+B`)

模态归属：删除确认框、帮助层、右键菜单打开时，只有它们自己的控件可点（底层按钮/页签/列表/提示不会误触发）；确认框仍保留 `y` / `n` / `Enter` / `Esc`。

关闭 / 调整鼠标：

- `wh --no-mouse`：关闭全部鼠标上报，恢复终端原生选择与右键粘贴。
- `wh --mouse-motion cell` 或 `~/.config/wsl-hub/config.json` 写 `{"mouse_motion": "cell"}`：只在按住拖动时上报（无悬停高亮；适合 tmux / 慢速 SSH）；默认 `"all"`。
- `~/.config/wsl-hub/config.json` 写 `{"mouse": false}`：等价 `--no-mouse`。
- tmux 中需 `set -g mouse on`；悬停/拖选/滚动条依赖 SGR 鼠标上报（Windows Terminal、GNOME Terminal 等现代终端支持）。

实现：渲染写入统一的纯单元格 canvas（`internal/ui/canvas.go`）：`Frame.Grid []Cell` + 样式表，CJK 双宽字符用 continuation 单元格表示；选择高亮、右键菜单浮层、滚动条都直接写同一网格，所以“看到什么就能选什么/点什么”。`Frame` 记录命中矩形 `Hits`（行、页签、徽标、面包屑、按钮、底部提示、菜单项、滚动条）以及滚动条的轨道/滑块几何；`Update` 用上一帧做命中测试；悬停目标不变时运动事件复用缓存帧。相关单元测试覆盖：悬停状态与高亮、菜单内容/键盘/鼠标/禁用项/边界钳制/长菜单滚轮、拖选阈值与复制/CJK 映射/帮助与菜单文本、滚动条几何/轨道点击/滑块拖动、底部提示点击、模态归属。

## 启动行为

| 类型 | 行为 |
| --- | --- |
| Linux GUI（`.desktop`，`Terminal=false`） | `setsid` 后台拉起，TUI 不动；stdout/stderr 写到 `launch.log`。1.5s 内非零退出会弹出错误 toast 并附上 `launch.log` 末尾几行。 |
| Linux CLI（`.desktop` `Terminal=true` 或用户 bin） | 用 Bubble Tea `tea.ExecProcess` 挂起 TUI、把终端交给程序（`cwd` = 文件视图当前目录）。程序退出后**自动恢复 TUI**，并 toast `xxx 已退出（code N）`。wsl-hub 不会因为启动 CLI 程序而退出。 |
| Windows `.lnk` / `.exe` | `cmd.exe /c start "" "<winpath>"` 后台拉起，TUI 不动；失败（找不到文件、非零退出）→ 错误 toast。 |

`Ctrl+Enter` / `Alt+Enter`（资源管理器）：

- 启动台：Linux 应用打开其来源目录；Windows 应用对 `.lnk`/`.exe` 用 `/select,"<winpath>"`；
- 目录：打开选中目录；
- 文件：目录 → 打开该目录；文件 → `/select,"<winpath>"`。

## 数据、配置与缓存

| 路径 | 说明 |
| --- | --- |
| `~/.config/run-selector/config.conf` | 兼容 `rs`：`程序=额外参数`，程序名匹配显示名或命令 basename（不区分大小写），`#` 注释。启动时追加到参数末尾，`e` 可直接编辑。 |
| `~/.config/dir-selector/dirs.conf` | 兼容 `ds`：`名称\|路径`，`#` 注释，支持 `~`、`$HOME`、`${HOME}`。`Ctrl+B` / `Ctrl+D` 在界面内增删并保留注释。 |
| `~/.config/wsl-hub/config.json` | 可选：`{"mouse": false}` 关闭鼠标（等价 `--no-mouse`）；`{"mouse_motion": "cell"}` 仅拖拽上报（默认 `"all"`，含悬停）；`{"image_preview": "sixel"}` 开启全屏 sixel 图片查看（等价 `--sixel`）。 |
| `~/.cache/wsl-hub/apps.json` | 程序列表缓存（带 schema 版本，当前 v2），24h TTL。有缓存先秒开；过期/缺失/旧版本时在后台扫描（`tea.Cmd`），完成后合并并回写缓存。 |
| `~/.cache/wsl-hub/usage.json` | 启动次数与最近启动时间（frecency 排序 + 预览显示）。 |
| `~/.cache/wsl-hub/visits.json` | 内置目录访问记录（补充 zoxide）。 |
| `~/.cache/wsl-hub/launch.log` | 最近一次后台启动的 stdout/stderr（失败 toast 取末尾几行）。 |

## 程序发现来源

- Linux `.desktop`：`~/.local/share/applications`、`~/.local/share/flatpak/exports/share/applications`、`/usr/local/share/applications`、`/usr/share/applications`、`/var/lib/flatpak/exports/share/applications`。跳过 `NoDisplay` / `Hidden` / 非 `Application`；解析 `Exec` 字段码（`%f %F %u %U %i %c %k …`）；`Terminal=true` 记为 CLI，否则 GUI。
- 用户 CLI bin：`~/.local/bin`、`~/bin`、`~/go/bin`、`~/.cargo/bin`、`~/.npm-global/bin`、`~/.opencode/bin`（只收可执行普通文件）。
- Windows 开始菜单：`/mnt/c/ProgramData/Microsoft/Windows/Start Menu/Programs` 与 `/mnt/c/Users/*/AppData/Roaming/Microsoft/Windows/Start Menu/Programs`，一次性 batched PowerShell + `WScript.Shell` 解析所有 `.lnk` 目标（超时 6s）。**策展规则**：跳过目标缺失的快捷方式（`/mnt/c` 下不存在）、非可执行文档目标（`.txt/.md/.pdf/.chm/.html/.url/.doc*` 等），过滤名字/目标含卸载、README/帮助/文档、网站/URL/链接、更新/升级、安装程序/setup、修复、许可、release notes、反馈等关键词的维护类条目，并按目标（不区分大小写）去重、保留更短/更友好的名字；无目标的 UWP 快捷方式跳过。真实环境实测：198 条 `.lnk` → 115 条（5 条目标缺失 + 78 条噪音/重复）。
- Windows PATH：`cmd.exe /c echo %PATH%`，按 `;` 拆分，盘符映射到 `/mnt/<drive>`，只保留存在的目录里的 `.exe`。这些 `.exe` 仍会被扫描并缓存，但**默认不显示**在启动台；按 `Ctrl+X` 或点击筛选行 `EXE` 徽标才显示（默认 `全部` 与 `Windows` 过滤都只含开始菜单应用）。默认列表：84 个 Linux 应用 + 115 个 Windows 开始菜单应用 = 199 项；打开 `EXE` 后再加 504 项（共 703）。

所有外部命令都走 `internal/execx.Runner` 接口（单测注入 `Fake`）；非 WSL / 没有 `/mnt/c` / 没有 `cmd.exe`、`powershell.exe` 时 Windows 发现自动降级为空，不影响 Linux 部分。

**已知限制**：Windows 发现只在 WSL 环境有意义；非 WSL 下只扫描 Linux 来源，`explorer.exe` / `clip.exe` / `wslpath` 缺失时相关操作会给出错误 toast。

## MVP 限制（v0.1）

- 文件视图**只读**：不支持新建、重命名、删除、复制、移动、多选（v0.2）。
- 目录大小 / 递归统计不做；单目录最多列 2000 项、前 800 项带 size/mtime 元数据（`/mnt/c` 性能考虑）。
- 预览只读前 40 行 / 64KB；NUL 字节判定二进制；图片预览支持 png/jpg/jpeg/gif/webp/bmp（限 32MB / 4800 万像素，动图仅首帧），无 PDF、压缩包预览。全屏 sixel 查看器为 opt-in，需终端支持 sixel；照片为调色板近似（每带最多 24 色）。
- Windows 开始菜单不解析 UWP/Store 应用；不处理 `.url` / `.bat` 等非 `.lnk`/`.exe`。
- Windows PATH `.exe` 默认隐藏（数量多且多为系统工具/别名）；需要时按 `Ctrl+X` 显示，用搜索定位。策展是关键词 + 目标存在性规则，可能误隐藏名字含 Help/Update 等词的冷门工具（可在 `internal/apps/curate.go` 调整关键词）。
- 预览为异步去抖加载（80ms，按代数丢弃过期结果），快速移动时预览区短暂显示「载入预览…」；选中行高亮即时更新，不等待预览。
- `Ctrl+Enter`、`Ctrl+Shift+Y` 依赖终端协议（见上），请优先用 `Alt+Enter` / 鼠标按钮。
- 输入模式为 fzf 风格：要退出请按 `Esc`（清空筛选后再按一次）或 `Ctrl+C`；`q` 是筛选字符。
- 帮助层在 80×24 为两栏、≥100 列三栏、<60 列一栏，极窄终端会截断说明文字。
- 终端 < 50×12 时只显示「终端窗口太小」提示（`Ctrl+C` 仍可退出并写 `--cwd-file`）。
- 常驻 CLI 服务（不退出）会一直占用前台，`Ctrl+C` 只结束该程序并回到 wsl-hub。
- 缓存只按 24h TTL 刷新，不监听文件变化；`r` 手动刷新。

## v0.2 计划

- 文件操作：新建 / 重命名 / 删除（确认框 + 回收站）、多选、批量重命名、复制/移动。
- 全文搜索（ripgrep 集成到文件视图过滤）。
- 预览扩展：PDF（pdftotext）、压缩包目录、Git 状态。
- Windows Terminal 配置发现、UWP 应用、`.lnk` 参数预填。
- 标签页 / 会话恢复；最近访问与 frecency 的时间衰减可配置；自定义快捷键与主题。
- 更完善的 `Ctrl+Enter` 支持（Bubble Tea v2 / kitty 键盘协议）。

## 架构

```
cmd/wh/main.go            入口：flag、config、Bubble Tea Program（AltScreen + 可选 MouseCellMotion）
cmd/wh/sixelview.go       全屏 sixel 图片查看器（--sixel-view；termios raw、Winsize、图形层清理）
internal/config           config.json、run-selector config.conf、dir-selector dirs.conf、路径展开 / shell 分词
internal/apps             .desktop / bin / Windows 发现、Windows 列表策展（curate.go）、缓存、frecency、额外参数匹配
internal/places           书签 / 最近（zoxide + visits）/ 盘符 → Places 列表
internal/files            目录列表（不递归）、文本 / 二进制 / 图片预览（png/jpg/gif/webp/bmp 解码）、目录摘要
internal/sixel            sixel 位图编码器（DCS 流、色寄存器、RLE、格子几何自适应）+ 往返解码测试
internal/win              wslpath、/mnt 映射、explorer、剪贴板、Windows 默认打开、.lnk / PATH .exe 扫描
internal/ui               Bubble Tea Model：Update（键鼠）、异步预览调度/缓存、派生列表缓存、View（纯渲染）、图片色块渲染（imageart.go）、layout/hit rects、主题、帮助
internal/execx            Runner 接口 + 真实实现 + 测试用 Fake
internal/proc             后台进程启动（setsid）、launch.log、退出码描述
internal/cache            JSON 缓存读写（原子写）
internal/format           文件大小、相对时间
shell/wh.sh               wh 函数 + wslh 别名（--cwd-file → cd）
```

**扩展点（v0.2 文件操作）**：文件视图的动作集中在 `internal/ui/actions.go`（`defaultAction`、`runButton`、`reloadFiles`），文件系统操作集中在 `internal/files`；确认框复用 `Model.confirm`（`internal/ui/render.go` 的 `renderModal` 与 `confirmDelete`）。新增写操作只要在 `internal/files` 提供函数、在 `actions.go` 绑定按键 / 按钮、在 `renderModal` 增加确认类型即可，布局与鼠标命中会自动跟随。

## 性能

上下移动（`↑↓` / `Ctrl+P N`、滚轮）不阻塞、不做同步 I/O：派生列表按 revision 缓存（不再每帧排序/过滤），预览在 `tea.Cmd` 中异步加载并去抖 80ms（`previewGen` 代数校验丢弃过期结果，快速连按只加载最终选中项），渲染写入纯单元格 canvas。1000 条程序列表下 `Update+View` 从 **161 ms** 降到 **0.68 ms**，`/mnt/c` 上文件移动从 **2.38 ms** 降到 **0.52 ms**；悬停到同一目标的鼠标移动直接复用缓存帧（约 **118 ns / 48 B**），不做重绘或 I/O。详细根因、profile 证据、前后基准数据与回归测试见 [`docs/performance.md`](docs/performance.md)；基准用 `go test -run '^$' -bench . ./internal/ui` 运行。

## 开发说明

- 测试不需要 WSL：`win.Client`、`execx.Runner`、`StartBackground`、`ExecProcess`、时钟都可注入；`internal/apps/integration_test.go` 的真实扫描由 `WH_INTEGRATION=1` 控制。
- `go test ./...` 覆盖：`.desktop` 解析与字段码、`config.conf` / `dirs.conf` 解析与增删、Windows PATH → `/mnt` 转换、`wslpath` / `\wsl.localhost` 回退、剪贴板工具回退、预览二进制检测与截断、图片预览（扩展名判定、png/gif 解码、字节/像素上限、透明像素、色块布局与端到端渲染）、frecency 排序、缓存 TTL、键位 / 筛选 / 页签状态、鼠标命中矩形 / 双击时间窗 / 滚轮目标 / 右键上下文菜单 / 面包屑 / 预览按钮、`--cwd-file` 退出写入、鼠标悬停/右键菜单/拖选复制（CJK）/滚动条/底部提示点击/模态归属、fzf 输入（`idea` 筛出 IntelliJ 不触发编辑器、所有可打印字符进查询）、`Esc` 清空→退出优先级、`Ctrl+E/X/B/D/W/Y/Shift+Y` 快捷键、CLI 启动走 `ExecProcess` 且不退出 TUI、异步去抖预览 / 过期结果丢弃 / View 零 I/O、Windows 列表策展与 `X` 开关（默认隐藏 PATH exe）等。
