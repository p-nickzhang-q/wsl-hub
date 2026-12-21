package ui

// helpRow is one key/description pair in the help overlay.
type helpRow struct {
	keys string
	desc string
}

// helpSection groups help rows under a heading.
type helpSection struct {
	title string
	rows  []helpRow
}

// helpSections mirror the three-column key table in docs/design-board.html.
// Normal mode is fzf-style: every printable character types into the filter
// query, so all actions live on Enter/Tab/Esc/F-keys and Ctrl combinations.
var helpSections = []helpSection{
	{
		title: "全局",
		rows: []helpRow{
			{"输入任意字符", "筛选 / 搜索（含 q j k e d 等）"},
			{"Esc", "清空筛选；空时退出"},
			{"↑↓ Ctrl+P/N", "移动选中行"},
			{"PgUp PgDn", "翻页（Home/End 首尾）"},
			{"Tab / Shift+Tab", "切换视图"},
			{"Enter", "启动 / 进入 / 打开"},
			{"Ctrl+Enter", "资源管理器 (Alt+Enter)"},
			{"Ctrl+Y", "复制 Windows 路径"},
			{"Ctrl+Shift+Y", "复制 WSL 路径"},
			{"Backspace", "删字符 / 上级目录"},
			{"F1", "帮助（点 ? 页签也可以）"},
			{"Ctrl+C", "立即退出（写 cwd-file）"},
		},
	},
	{
		title: "启动台",
		rows: []helpRow{
			{"Enter", "启动选中程序"},
			{"Ctrl+E", "编辑额外启动参数"},
			{"Ctrl+R", "刷新程序缓存"},
			{"Ctrl+X", "显示/隐藏 PATH exe"},
			{"Ctrl+L / Ctrl+W", "只看 Linux / Windows"},
			{"Ctrl+G / Ctrl+U", "只看 GUI / CLI"},
		},
	},
	{
		title: "目录",
		rows: []helpRow{
			{"Enter", "进入并切到文件"},
			{"Ctrl+Enter", "资源管理器"},
			{"Ctrl+B", "收藏选中目录"},
			{"Ctrl+D", "删除选中的书签"},
			{"Ctrl+R", "刷新目录列表"},
		},
	},
	{
		title: "文件",
		rows: []helpRow{
			{"Enter", "进入目录 / 打开文件"},
			{"Backspace", "上级目录"},
			{"Ctrl+W", "Windows 默认程序打开"},
			{"Ctrl+Y / Ctrl+Shift+Y", "复制 Win / WSL 路径"},
			{"Ctrl+B", "收藏选中目录，否则收藏当前目录"},
			{"F2", "切换隐藏文件"},
			{"Ctrl+R", "刷新目录"},
			{"Ctrl+Enter", "资源管理器 /select"},
		},
	},
	{
		title: "鼠标",
		rows: []helpRow{
			{"单击行/页签/徽标/面包屑", "选中 · 切换 · 跳转"},
			{"双击列表行", "执行默认动作（同 Enter）"},
			{"左键拖拽文本", "选中并复制（已复制 N 字符）"},
			{"右键", "上下文菜单（↑↓/j/k · Enter · Esc）"},
			{"悬停", "高亮可点项（行/页签/按钮/提示）"},
			{"单击预览按钮 / 底部提示", "同对应快捷键"},
			{"滚轮", "按指针滚动列表 / 预览 / 长菜单"},
			{"滚动条", "点轨道跳转 · 拖轨道/滑块比例滚动"},
		},
	},
}
