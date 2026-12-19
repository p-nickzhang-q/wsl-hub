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

// helpSections mirror the three-column key table in docs/design-board.html,
// plus mouse and navigation sections. Strings are kept short so the table
// fits 80×24 in two columns.
var helpSections = []helpSection{
	{
		title: "全局",
		rows: []helpRow{
			{"Tab/⇧Tab · 1 2 3", "切换视图"},
			{"/ 或直接输入", "筛选 / 搜索"},
			{"Esc", "清空 / 关闭"},
			{"j k · ↑ ↓", "移动选中行"},
			{"g / G", "首 / 尾 (G=GUI)"},
			{"h l · ← →", "上级 / 进入"},
			{"Ctrl+Enter", "资源管理器(Alt+Enter)"},
			{"y / Y", "复制 WSL / Win 路径"},
			{"?", "帮助"},
			{"q / Ctrl+C", "退出并回 shell cd"},
		},
	},
	{
		title: "启动台",
		rows: []helpRow{
			{"Enter", "启动选中程序"},
			{"L / W", "Linux / Windows"},
			{"G / C", "GUI / CLI"},
			{"X", "显示/隐藏 Windows PATH exe"},
			{"e", "编辑额外启动参数"},
			{"r", "刷新程序缓存"},
		},
	},
	{
		title: "目录",
		rows: []helpRow{
			{"Enter", "进入并切到文件"},
			{"Ctrl+Enter", "资源管理器"},
			{"b", "收藏选中目录"},
			{"d", "删除选中书签"},
			{"Tab", "切到文件视图"},
		},
	},
	{
		title: "文件",
		rows: []helpRow{
			{"Enter / l / →", "进入 / 打开"},
			{"Backspace / h", "上级目录"},
			{"w", "Windows 默认程序"},
			{"y / Y", "复制 WSL / Win 路径"},
			{"b", "收藏当前目录"},
			{".", "切换隐藏文件"},
			{"r", "刷新目录"},
			{"Ctrl+Enter", "资源管理器 /select"},
		},
	},
	{
		title: "鼠标",
		rows: []helpRow{
			{"单击列表行", "选中并刷新预览"},
			{"双击列表行", "执行默认动作"},
			{"单击页签 / 徽标", "切换视图 / 筛选"},
			{"单击面包屑", "跳到该级目录"},
			{"单击预览按钮", "同对应快捷键"},
			{"滚轮", "滚动列表 / 预览"},
			{"右键", "无动作（保留粘贴）"},
		},
	},
}
