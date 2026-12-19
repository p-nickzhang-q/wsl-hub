# 交互性能：为什么上下移动会卡，以及修复前后对比

反馈："wh 上下移动有点卡顿，不如 rs(fzf) 丝滑"。结论：光标移动本身没有节流，卡顿来自**每次按键都同步重算大量派生数据并做预览 I/O**。v0.1 修复后，`Update + View` 的一次移动在 118×32 终端下约 **0.35–0.7 ms**（1000 条列表），且**不做任何磁盘 / 子进程调用**；随后鼠标优先（Herdr 风格）改造把渲染改为统一纯单元格 canvas（`Frame.Grid`），一次移动进一步降到 ~0.68 ms，悬停目标不变的鼠标移动仅 **~118 ns / 48 B**（复用缓存帧，不重绘）。

## 测量方法

```sh
# 标准基准（临时目录，验证 CPU 路径）
go test -run '^$' -bench . -benchmem ./internal/ui

# 慢文件系统（/mnt/c）：设置一个可写目录后启用
WH_BENCH_DIR=/mnt/c/Users/<you>/AppData/Local/Temp/wh-bench \
  go test -run '^$' -bench BenchmarkCursorMoveFilesSlowFS -benchmem ./internal/ui

# 真实环境扫描（Windows .lnk / PATH exe 数量）
WH_INTEGRATION=1 go test -count=1 ./internal/apps -run TestIntegrationRealScan -v
```

基准文件：`internal/ui/bench_test.go`（`ViewApps1000`、`CursorMoveApps1000`、`CursorMoveFiles1000`、`CursorMovePlaces200`、`ViewFiles1000`、`CursorMoveFilesSlowPreview`、`CursorMoveFilesSlowFS`）。机器：Intel i7-9750H，Go 1.27.5，WSL2。

## 根因（按影响排序）

1. **每帧重复排序 + 重复过滤 1000 条程序列表（主因，~157 ms/帧）**
   `visibleApps()` 每次调用都执行 `apps.SortApps`：复制切片、对每个比较器调用 `UsageStore.Score(app)` → `App.UsageKey()` → `strings.ToLower`（每次比较都做 map 查找 + 大小写转换 + 字符串分配）。更糟的是渲染每一行都调用一次 `visibleApps()`（`renderListLine`），`itemKey()` 每行又调用一次，`clampCursor` / `selectionKey` / 预览也各调用多次。1000 个程序、~20 行可见 → 每帧约 40+ 次 `O(n log n)` 排序，`cpuprofile` 中 `SortApps.func1` + `strings.ToLower` 占 56%+ 的 CPU，单帧 **157 ms / 102 MB 分配 / 114 万次 alloc**。
2. **Places / Files 预览在光标移动时同步做 I/O**
   `moveCursor → refreshPreview → computePreview` 同步执行：
   - Files：`files.PreviewEntry` 读文件前 64KB、做二进制检测、分行；目录则 `StatDir`（`os.ReadDir` + 顶层条目 stat）。
   - Places：每次移动都对选中目录跑 `StatDir`；首次还会调用 `wslpath -w`（`winPathOf`）子进程，甚至可能发生在 `View` 里。
   在 `/mnt/c`（9p）上单次读预览约 **2.4 ms**（45KB 文件基准），且大文件/慢盘更差；按住 `j` 时每次按键都重复读。Places 基准 200 书签每步 ~3 ms / 5.6 MB 分配，`cpuprofile` 主要是 `Syscall6`（目录 stat）和重复的 `places.Build`。
3. **渲染每行重复构建派生列表**
   `buildAppLines` / `visiblePlaces` / `visibleFiles` 每帧重新过滤、分配新切片；`renderListLine` 每行再取一次列表。`files.Filter` 每行分配一个新 slice（3–4k alloc/帧）。
4. **导航时同步 `wslpath`**
   旧 `changeDir → updateDirWin → winPathOf → wslpath -w`（非 `/mnt` 路径）在按键处理里同步启动子进程；第一次 Places 预览同样。
5. **排查过但未发现问题的项**
   - 鼠标：使用的是 `tea.WithMouseCellMotion()`（1002，仅按住拖动才报 motion），不是 `WithMouseAllMotion`；`handleMouse` 对非 wheel / 非左键 press 的事件直接返回，不触发动作。
   - 定时器：除 toast 外没有周期 tick；加载指示只在 `appScanning` 状态行显示，没有高频重绘。
   - 移动逻辑：`moveCursor` 没有 debounce，每次按键立即改 `cursor` 并重绘选中行。

## 修复

1. **`apps.SortApps` 预计算（`internal/apps/usage.go`）**
   每个 app 只算一次 usage key、计数、last、frecency score、小写名；比较器只读结构体字段，零分配、零 map 查找、零 `ToLower`。
2. **派生视图缓存（`internal/ui/model.go`）**
   `appsViewCache` / `placesViewCache` / `filesViewCache`：记录输入（数据 revision、过滤、查询、时间 bucket 等），只在输入变化时重建 `list` 与 `listLine`。`visibleApps()`、`buildListLines()`、`selectedApp()`、`itemKey()` 全部 O(1) 命中缓存；每帧不再排序、过滤或分配列表。revision 在扫描结果、usage、书签、最近、盘符、目录列表变化时递增。
3. **预览异步 + 去抖（80 ms）+ 代数（generation）检查**
   - `refreshPreview()` 只做 bookkeeping（`previewGen++`、重置滚动），不做 I/O。
   - `Update` 末尾 `ensurePreviewScheduled()` 在当前选中项无预览且没有挂起定时器/加载时，安排**唯一**一个 `tea.Tick(PreviewDebounce=80ms)`；按住 `↓` / `Ctrl+N` 快速连续移动时 `previewGen` 不断递增，定时器只对最新一代生效，移动期间**零磁盘读取**。
   - `previewDueMsg(gen)` 校验 `gen == previewGen` 后返回 `previewLoadCmd`（`tea.Cmd` 在 UI goroutine 之外执行 `StatDir` / `PreviewEntry` / `wslpath`）；`previewLoadedMsg(gen,key,...)` 再次校验代数与 key，过期结果直接丢弃。
   - 选中行高亮不等待预览：光标和列表立即更新，预览区在加载期间显示已有元数据（size/mtime/mode 来自目录列表）+「载入预览…」，不会渲染旧文件内容。
   - 预览缓存（按 selection key，上限 128 条）：移回看过的条目不再读盘；`r` / 切换目录时清空。
   - 预览 I/O 通过 `Options.StatDir` / `Options.LoadFilePreview` 注入（默认 `files.StatDir` / `files.PreviewEntry`），测试可计数、模拟慢盘。
4. **`View` 纯函数化**
   `View` 只读缓存和已加载预览：不再有 `os.Stat`、`StatDir`、`PreviewEntry`、`wslpath`。Places 预览的 Windows 路径在预览 `tea.Cmd` 内解析并缓存；面包屑的 `dirWin` 在切换目录时仅做纯 `/mnt` 映射，其余路径交给 `winPathCmd` 异步填充。
5. **导航 I/O 移出按键同步路径（能异步的都异步）**
   面包屑 Windows 路径解析、Places 目录统计与 Windows 路径转换都在 `tea.Cmd` 中；目录列表 `files.List` 仍在 Enter 时同步执行（一次性），但光标移动不再触发任何目录读取。
6. **新缓存版本**
   `apps.json` 增加 `version`（当前 2）；旧缓存加载时先 `NormalizeCachedApps`（隐藏旧 PATH exe / 过滤旧噪音）并触发后台重扫。

## 修复前后对比

同一台机器、同一份基准（`go test -run '^$' -bench . -benchmem ./internal/ui`）。

| 基准（118×32） | 修复前（13ee546） | 修复后（纯单元格 canvas） | 提升 |
| --- | --- | --- | --- |
| `ViewApps1000`（1000 程序单帧） | **157.6 ms**，102.1 MB，1,144,530 allocs | **0.69 ms**，177 KB，5,551 allocs | **~229×**，分配 ↓ 577× |
| `CursorMoveApps1000`（↓ + View） | **161.4 ms**，104.0 MB，1,165,202 allocs | **0.68 ms**，177 KB，5,611 allocs | **~237×** |
| `CursorMoveFiles1000`（1000 文件 ↓ + View） | 0.87 ms（tmpfs，另有同步读预览） | **0.35 ms**，120 KB，2,493 allocs | CPU ↓ 60%，**不再读盘** |
| `ViewFiles1000`（单帧） | 0.87 ms，136 KB，3,833 allocs | **0.37 ms**，120 KB，2,491 allocs | 2.4× |
| `CursorMovePlaces200`（200 书签 ↓ + View） | **2.97 ms**，5.65 MB，5,386 allocs | **0.50 ms**，143 KB，3,924 allocs | **~6×**，分配 ↓ 39× |
| `CursorMoveFilesSlowPreview`（注入 3 ms 预览读取） | （同步路径下每步 ≥ 3 ms） | **0.34 ms** | 证明 Update+View 不等待预览 I/O |
| `CursorMoveFilesSlowFS`（`/mnt/c` 上 45 KB 文件） | **2.38 ms** | **0.52 ms** | **~4.6×**，无每步磁盘读取 |
| `HoverMotionNoChange`（悬停同一目标，Update+View） | — | **118 ns**，48 B，1 alloc | 复用缓存帧、0 I/O |

说明：

- 修复前 `CursorMoveFiles1000` 在 tmpfs 上看起来不慢（0.87 ms），因为读文件很快；真实 `/mnt/c` 上每步多出一次 45 KB 读取（约 1.6–2.4 ms，取决于 9p 缓存），所以 `/mnt/c` 基准从 2.38 ms 降到 0.81 ms，并且预览去抖后连续按键完全不读盘。
- 修复后单步 0.34–0.69 ms，主要成本是把 ~30 行可见行绘制进 canvas 并对连续同样式单元格做 ANSI 输出；与列表总长度无关（O(可见行)）。canvas 为每帧保留 `Frame.Grid []Cell`（约 30–60 KB）以支持拖选复制、菜单浮层、滚动条和命中测试的精确对齐；这些额外分配换来渲染 CPU 反而比之前的 span 字符串拼接更低。
- 鼠标移动：悬停目标不变时 `Update` 不改变状态、`View` 直接返回上一帧字符串；只有悬停目标变化才重绘（`BenchmarkHoverMotionNoChange`）。`View` 本身仍然零磁盘/零子进程 I/O。

## 回归测试

- `TestPreviewAsyncDebouncedAndCoalesced`：12 次快速按 `↓`（原 `j`）期间 `LoadFilePreview`/`StatDir` 调用次数 = 0；过期定时器 / 过期代数的加载结果被丢弃；最终选中项只加载 1 次；回到已缓存条目 0 次 I/O。
- `TestSelectionImmediateWhilePreviewPending`：去抖未触发时选中行已更新、显示「载入预览…」占位，不阻塞、不显示旧内容。
- `TestViewIsPureNoDiskOrRunnerCalls`：连续 30 次 `View()` 的 `StatDir` / `LoadFilePreview` 计数为 0、`Runner` 调用数不变；磁盘文件改动不会被 `View` 读到，按 `r` 后才刷新；Places 视图同样为 0 I/O、0 子进程。
- `BenchmarkCursorMoveFilesSlowPreview`：3 ms 慢预览加载下 `Update+View` 仍 ~0.6 ms。
- `BenchmarkCursorMoveFilesSlowFS`（`WH_BENCH_DIR` 门槛）：`/mnt/c` 上实测。
- 鼠标测试：`internal/ui/mousefirst_test.go` 覆盖悬停/右键菜单/拖选/CJK/滚动条/底部提示/模态归属；`TestViewIsPureNoDiskOrRunnerCalls` 继续保证 View 零 I/O。
