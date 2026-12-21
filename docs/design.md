# WSL Hub · TUI 设计提案 v0.1

> 一句话：一个给 WSL 用的终端工作台 —— 启动 Linux / Windows 程序，跳到常用目录，浏览文件，并把目录或文件交给 Windows 资源管理器打开。

项目目录：`~/develop/wsl-hub`（工作名，可改）。可视化设计板：`docs/design-board.html`。

> 输入模型（v0.1.1 修订）：普通模式下采用 **fzf 风格**，**所有可打印字符**都进入当前视图的筛选框；不存在单字母快捷键（避免输入 `idea` 时 `e` 打开 vim 这类冲突）。动作全部放在 `Enter` / `Tab` / `Esc` / `F1` `F2` 和 `Ctrl+<键>` 上。

## 1. 从 rs / ds 继承什么

| 现有 | 保留 | 升级 |
| --- | --- | --- |
| `rs` 应用启动器 | `.desktop` + 用户 bin 扫描、`config.conf` 额外参数、GUI/CLI 区分、启动失败提示 | 增加 Windows 开始菜单 `.lnk` / `.exe` 来源；频繁启动排序（frecency）；同一界面内筛选 Linux/Windows/CLI/GUI；Windows 列表策展（过滤噪音，PATH `.exe` 默认由 `Ctrl+X` 显示） |
| `ds` 常用目录 | `dirs.conf` 书签格式、shell 函数真 `cd` | 最近访问（zoxide/内置记录）、Windows 盘符、目录预览、界面内收藏/删除（`Ctrl+B` / `Ctrl+D`） |
| fzf 交互 | 直接输入即过滤、全键盘流 | 三视图统一顶部输入行，所有可打印字符直接筛选，`Tab` 切换视图 |

## 2. 三个视图

### 1 · 启动台（Apps）
- 列表：名称 + 来源徽标（`WIN` 琥珀 / `LNX` 蓝 / `GUI` 青 / `CLI` 灰）+ 简短来源；右侧详情：类型、实际命令、来源文件、目标、额外参数、启动次数与上次启动。
- 筛选：`全部 / Linux / Windows / CLI / GUI`（`Ctrl+L` / `Ctrl+W` / `Ctrl+G` / `Ctrl+U`）+ `EXE` 开关（`Ctrl+X`，默认隐藏 Windows PATH `.exe`）；输入任意字符即搜索。
- 动作：`Enter` 启动（GUI 后台 + 1.5s 存活检测；CLI 前台接管），`Ctrl+Enter` 打开所在位置，`Ctrl+E` 编辑 `config.conf` 中该程序的额外参数，`Ctrl+R` 刷新缓存。
- 缓存：`~/.cache/wsl-hub/apps.*`（schema 版本 2），24 小时；首次扫描 Windows 开始菜单时后台补齐、不阻塞。

### 2 · 目录（Places）
- 分组：书签（`dirs.conf`）、最近（zoxide 历史或内置访问记录）、Windows 盘符（从 `/mnt` 自动发现）。
- 右侧：WSL 路径、Windows 路径、内容数量、最近访问、目录预览前 N 项。
- 动作：`Enter` 进入并切到文件视图；`Ctrl+Enter` 用资源管理器打开；`Ctrl+B` 收藏选中的目录、`Ctrl+D` 删除选中书签（确认框 `y`/`n`/`Enter`/`Esc`）、`Ctrl+R` 刷新。
- 退出 TUI 后 shell 自动 `cd` 到当前目录（`--cwd-file` + shell wrapper），原地替代 `ds`。

### 3 · 文件（Files）
- 路径面包屑 + Windows 路径提示（`/mnt/c`、`/mnt/d` 显示 `WIN` 徽标）。
- 列表：目录优先、大小/修改时间；`F2` 切换隐藏文件；右侧预览文本前 N 行（后续可接 chafa 图片、PDF 文本）。
- 动作：`Enter` 进入/打开；`Backspace`（筛选为空时）上级目录；`Ctrl+Enter` 在 Windows 资源管理器中打开当前目录（文件用 `explorer.exe /select,"<win path>"` 定位）；`Ctrl+W` 用 Windows 默认程序打开；`Ctrl+Y` / `Ctrl+Shift+Y` 复制 Windows / WSL 路径（`clip.exe`）；`Ctrl+B` 收藏光标所在目录（在文件/上级行时收藏当前目录）；`Ctrl+R` 刷新。
- 预览区按钮：`资源管理器`、`Windows 打开`、`复制 Win 路径`、`复制 WSL 路径` 全部可点击，等价于快捷键。
- MVP 只读浏览；新建 / 重命名 / 删除 / 多选放在 v0.2（带确认）。

### 帮助层（F1）
- 三栏键位表：全局 / 启动台 / 目录 / 文件 / 鼠标；`F1` 或点击 `? 帮助` 页签打开，`Esc` / `F1` 关闭。
- 说明“输入任意字符筛选；`Esc` 清空 / 退出；`Ctrl+C` 立即退出”。

## 3. 全局键位

- **任意可打印字符**：输入即筛选当前视图（含 `q j k g l e d w r y b h`、`1 2 3`、`/`、`?`、`.`、空格）；`Backspace` 删除最后一个字符（文件视图筛选为空时返回上级）。
- `Esc`：有筛选 → 清空；为空 → 退出（写 `--cwd-file`）；帮助层 / 确认框打开时先关闭 / 取消。
- `Ctrl+C`：立即退出（任何模式，写 `--cwd-file`）。
- `↑`/`↓` 或 `Ctrl+P`/`Ctrl+N`：移动；`PgUp`/`PgDn` 翻页；`Home`/`End` 首尾。
- `Tab` / `Shift+Tab` 或点击页签：切换视图（页签上的 `1/2/3` 只是标签，不再作为快捷键）。
- `Enter`：默认动作（启动程序 / 进入目录 / 打开文件）。
- `Ctrl+Enter`（或 `Alt+Enter`，及 kitty/xterm 的 `CSI 13;5u` 等序列）：在 Windows 资源管理器打开（全局）。
- `Ctrl+Y` / `Ctrl+Shift+Y`：复制 Windows / WSL 路径（多数终端把 `Ctrl+Shift+Y` 折叠为 `Ctrl+Y`，此时 WSL 路径用文件预览区「复制 WSL 路径」按钮）。
- `F1` 帮助（或点击 `? 帮助` 页签）；`F2` 文件视图切换隐藏文件。
- `Ctrl+R` 刷新当前视图；`Ctrl+E` 启动台编辑额外参数；`Ctrl+X` 启动台显示/隐藏 PATH `.exe`。
- `Ctrl+B` 目录 / 文件视图收藏（文件视图优先收藏光标所在目录，否则收藏当前目录）；`Ctrl+D` 目录视图删除选中书签；`Ctrl+W` 文件视图 Windows 默认程序打开。
- 旧的 `j/k/g/G/h/l`、`1/2/3`、`?`、`q`、`e`、`r`、`b`、`d`、`w`、`y/Y`、`.` 等单字母/数字快捷键已全部移除。

## 4. WSL 特化

- **Windows 程序发现**：解析开始菜单 `.lnk`（PowerShell/WScript 一次并缓存，跳过目标缺失/文档/卸载/帮助/更新器等噪音并按目标去重）+ Windows `%PATH%` 中的 `.exe`，经 `wslpath` 映射到 `/mnt/c`；PATH `.exe` 默认隐藏，`Ctrl+X` 显示；UWP/Store 应用留到后续。
- **/mnt/c 性能**：目录懒加载、短 TTL 缓存、不做递归目录大小、不在 `/mnt/c` 跑 git；预览只读前 N 行；光标移动期间预览异步去抖（80ms），不在按键路径做磁盘读取。
- **Windows 集成命令**：`explorer.exe`、`wslpath -w`、`clip.exe`、`cmd.exe /c start`（或 `wslview`，可配置）。
- **兼容**：直接读 `~/.config/run-selector/config.conf` 与 `~/.config/dir-selector/dirs.conf`；旧的 `rs`/`ds` 保持可用。

## 5. 视觉规范

- 终端深色固定调色板（14 色）：底色 `#0b1016`、面板 `#111a24`、浮起 `#16222f`、边框 `#223244`；正文 `#e6edf5`、次文本 `#9fb0c3`、弱文本 `#64768a`；焦点青 `#4cc9f0`；成功/GUI 青绿 `#2dd4bf`；Linux/目录蓝 `#5b9dff`；Windows/强调琥珀 `#f2b24c`；错误红 `#f07178`。
- 字体：界面 Space Grotesk / Inter / Noto Sans SC；终端 JetBrains Mono（13px，行高 1.65）。无 Nerd Font 也能用（徽标用文字）。
- 选中行：`#16222f` 底 + 内阴影 3px 焦点色；右侧/底部按键提示用 `kbd` 胶囊；1 cell 内边距。
- 状态：默认 / 选中 / 键盘焦点（`focus-visible`）/ 不可用；加载用骨架行（扫描开始菜单时）。

## 6. 技术形态与范围

- 推荐：**Go + Bubble Tea + Lipgloss**，单二进制 `wsl-hub`（命令名待定，可用 `wh` / `wslh`）；Rust + Ratatui 为备选。
- 结构：`cmd/`（入口与 shell wrapper）、`internal/apps`（Linux + Windows 程序源、策展与缓存）、`internal/places`（书签、zoxide、盘符）、`internal/files`（浏览、预览）、`internal/ui`（Bubble Tea 模型/视图/主题）、`internal/win`（explorer/clip/wslpath 封装）。
- MVP（v0.1）：三视图 + 帮助层 + 启动 + cd 回传 + 资源管理器/默认程序/复制路径 + 缓存。
- v0.2：文件操作（确认 + 回收站）、多选、ripgrep 全文搜索、重命名/批量。
- 以后：Windows Terminal 配置、压缩包/图片/PDF 预览、标签页、tmux 联动。

## 7. 鼠标操作（Herdr 风格，v0.1.2 扩展）

- 终端开启 mouse reporting（默认 Bubble Tea `WithMouseAllMotion()`，含悬停 + 拖拽；`--mouse-motion cell` / `config.json` `{"mouse_motion":"cell"}` 退化为仅拖拽，适合 tmux / 慢速 SSH）；`--no-mouse` / `{"mouse":false}` 完全关闭并恢复终端原生选择与右键粘贴。
- **悬停**：行 / 页签 / 筛选徽标 / 面包屑 / 预览按钮 / 底部提示 / 滚动条轨道与滑块高亮；不改变选中行、不做 I/O；目标不变时复用上一帧（不重绘）。
- **单击列表行 / 页签 / 徽标 / 面包屑 / 预览按钮 / 底部按键提示**：选中并刷新预览、切换视图/筛选、跳转目录、执行对应动作；底部提示可点击且与按键等价；帮助层的顶栏「Esc 关闭帮助」、底部 `Esc/F1`、`Tab`、`Ctrl+C` 提示也可点击。
- **双击列表行**：执行默认动作 —— 启动程序 / 进入目录 / 打开文件（等价 `Enter`；双击判定：同一行 400ms 内两次）。
- **左键按住拖拽**：在文本区域（列表、预览、帮助层、右键菜单、顶栏）按单元格选区并高亮，松开复制到剪贴板 + toast `已复制 N 字符`；支持 CJK 双宽字符；移动阈值 2 格，未超过阈值仍按单击；拖选不触发行/按钮动作；点击别处、`Esc`、切换视图、打开菜单时清除选区。
- **右键上下文菜单**：在指针处打开（自动钳制在终端边界）；行 → 该项动作（启动台 / 目录 / 文件各自的菜单，含分隔线与灰显禁用项）；预览区 → 当前选中项动作；页签/顶栏/空白/底栏 → 全局动作（切换视图、帮助、刷新、退出）；行上右键会先选中该行并清除选区。菜单内：悬停高亮、单击执行、滚轮滚动长菜单、`↑↓`/`j/k`/`Ctrl+P/N` + `Enter` 执行、`Esc`/点击菜单外/再次右键关闭。若终端把右键映射为粘贴，使用 `Ctrl+Shift+V` / 中键粘贴或 `--no-mouse`。
- **滚轮**：按指针位置滚动列表或预览（`tea.MouseButtonWheelUp/Down`，每次 3 行）；菜单打开时滚动长菜单；tmux 需 `set -g mouse on`。
- **滚动条**：列表或预览内容溢出时在右缘显示（预留 1 列，不挡文字）：点击轨道按比例跳转并可直接继续拖动；按住滑块或轨道任意位置拖动按比例顺滑滚动（列表映射到可见首行并选中，预览映射到 `previewScroll`）；拖动不触发行点击/悬停/右键/拖选；resize 或列表变短时钳制滚动并取消失效拖动；滚轮照常。
- **模态归属**：确认框、帮助层、右键菜单打开时只有它们自己的控件可点，底层页签/列表/提示不响应。
- 实现：所有渲染写入统一纯单元格 canvas（`Frame.Grid []Cell` + 样式表，CJK 用 continuation 单元格）；菜单浮层、选择高亮、滚动条直接改同一网格。`Frame` 记录命中矩形（行/页签/徽标/面包屑/按钮/底部提示/菜单项/滚动条）及滚动条几何；`Update` 用上一帧的 `HitAt` 命中；终端开启 mouse reporting 后原生拖选文本需按住 `Shift`（Windows Terminal / GNOME Terminal 惯例）。

## 8. 启动程序时 wsl-hub 的去向

- **GUI 程序（Linux 或 Windows）**：后台拉起，不占用终端，wsl-hub 界面保持不动；启动失败 1.5 秒内提示错误与日志。
- **CLI 程序**：**不会结束 wsl-hub**。用 Bubble Tea 的 `tea.ExecProcess` 暂时挂起 TUI、释放终端给 CLI 程序（nvim、ssh、top、docker 等都能正常用），等它退出后自动恢复界面，并显示一条「xxx 已退出（code N）」的 toast。只有用户按 `Esc`（筛选为空）或 `Ctrl+C` 退出 wsl-hub 本身时，它才结束并让 shell `cd` 到当前目录。
- 例外：CLI 程序如果是常驻服务（不退出），界面会一直等它；`Ctrl+C` 只结束该程序并回到 wsl-hub。

## 9. 待拍板

1. 名字与命令名：`wsl-hub` / `wh` / `wslh`？
2. MVP 是否只读（建议是，操作放 v0.2）？
3. 技术栈：Go + Bubble Tea（推荐）还是 Rust + Ratatui？（两者都支持鼠标事件）
