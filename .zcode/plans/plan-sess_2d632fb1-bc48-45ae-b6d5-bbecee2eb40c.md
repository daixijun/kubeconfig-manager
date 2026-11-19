# Wails v3 → MyGo (Native UI 纯 Go) 迁移计划

## 背景

当前应用基于 Wails v3.1.0（Go + WebView + React 18/antd 6，约 2100 行前端代码）。目标：迁移到 **MyGo v0.10.0**（[github.com/egoist/mygo](https://github.com/egoist/mygo)，MIT，6.6k★）的 **Native UI 模式**——用 `package ui`（GPU 直接绘制，Metal/D3D/OpenGL）重写全部界面，彻底移除 WebView/HTML/JS/Bun，得到单个纯 Go 无 cgo 二进制。用户已确认：Native UI 模式 + 当前仓库内替换。

**调研结论：MyGo 能力完整覆盖本应用全部功能点**（托盘模板图标、radio 菜单、关闭驻托盘、Dock reopen、原生文件对话框、剪贴板、ShowItemInFolder、暗色模式、列宽拖拽表格、复杂表单）。主要风险是框架很新（API 可能破坏性变更）和 UI 重写工作量。

## 可复用部分（零改动）

- `internal/kube/`（775 行）+ `internal/rbac/`（1063 行）+ 1134 行单元测试——纯逻辑层，只依赖 client-go/x509，**原样保留**
- `build/trayicon.png`——托盘图标（MyGo `IconIsTemplate: true` 直接用 PNG 字节）

## 目标架构

```
main.go                  — App 生命周期 + 窗口 + 托盘装配（重写）
tray.go                  — mygo.NewTray + radio 菜单 + 5s 轮询（重写）
services.go              — kube/rbac 服务方法（改自 kubeconfigservice/rbacservice.go，去 Wails 化）
internal/kube, rbac      — 原样复用 ✅
internal/ui/             — 全新 Native UI（约 2500 行，替代 frontend/）
  app.go       — App 状态 struct + 根 view + 数据刷新
  theme.go     — system/light/dark 切换（mygo.Theme.SetSource）
  header.go    — 顶栏：当前 context Badge、配置路径、主题 Segmented
  toolbar.go   — 导入/导出/原文/RBAC/搜索/刷新（ui.Toolbar）
  table.go     — context 表格（ui.Table）
  modal_import.go / modal_export.go / modal_edit.go / modal_rename.go / modal_raw.go / modal_rbac.go
```

MyGo 关键机制（已从官方文档确认）：
- **状态→视图**：view 是纯函数每帧重建（ImGui/Elm 风格）；状态放 App struct；控件可绑定指针（`ui.TextInput(c, &app.draft)`）
- **goroutine 更新 UI**：`win.Update(func(){...})`（主线程改状态+重绘）、`mygo.RunOnMain`（轮询比较后 `win.Invalidate()`）
- **`kubeconfig:changed` 事件不再需要**——native UI 无 JS 层，数据变更直接函数调用 + `win.Update` 刷新状态

## 功能映射表

| 现状 (Wails/antd) | MyGo 方案 |
|---|---|
| `application.New` + Services | `mygo.Bind` 不需要（无 JS）；服务为普通 Go struct |
| 窗口 1100×720 / min 880×560 / 背景色 | `WindowOptions{Width/Height/MinWidth/MinHeight, BackgroundColor: "light-dark(#f5f6fa,#1e1e1e)"}` |
| 关闭驻托盘 + Dock reopen | `win.OnClose(PreventDefault+Hide)` + `OnBeforeQuit` quitting 标志 + `App.OnActivate(hasVisibleWindows)` 重开 |
| 托盘模板图标 + radio 菜单 + 动态重建 | `mygo.NewTray(TrayOptions{Icon, IconIsTemplate:true})`；`MenuItemRadio`（相邻互斥，分隔线分组）；`SetMenu` 整体替换重建（与现状一致） |
| 5s os.Stat 轮询 | 保留原逻辑不变（可选后续换 `mygo.WatchFiles`） |
| 原生错误框 / 保存对话框(sheet) | `mygo.Dialog.Error` / `mygo.Dialog.Save(SaveDialogOptions{Parent: win, DefaultPath})` |
| 删除确认 Popconfirm | `mygo.Dialog.Message`（`DestructiveButtons`）或 ui.AlertDialog |
| 导入文件选择 | `mygo.Dialog.Open(OpenDialogOptions{Parent, Filters})` |
| RevealPath（open -R） | `mygo.Shell.ShowItemInFolder`（顺带获得跨平台） |
| copyText | `mygo.Clipboard.WriteText` |
| theme.tsx（matchMedia+SetThemeBackground） | `ui.Segmented`（跟随系统/浅色/深色）→ `mygo.Theme.SetSource`；删掉 SetThemeBackground 服务方法 |
| ContextTable（6 列/行内操作/多选/拖宽） | `ui.Table`：`TableColumn{Title,Width,Sortable}`、`Selection` 多选、行内操作按钮或 `CellMenu` 右键菜单、列宽由 `ListState.Columns` 自动持久化 |
| 6 个 Modal/Drawer | `ui.Modal(c, &app.showX, contentFn)`（Escape/点外部自动关闭；`Dismissed()` 可拦截） |
| EditModal 表单校验（CA/insecure 互斥） | `ui.Form`+`ui.Field(...).Error(msg)`；Switch/TextInput/RadioGroup |
| RbacModal 双 Tab + 级联表单 + 规则编辑器 | `ui.Tabs` + `ui.Form`：凭证类型 `Segmented`、作用域 `RadioGroup`、角色模式 `Segmented`+级联 `ui.Select`、自定义规则=规则行列表（`ui.Select`×3 + 删除按钮 + 添加行）；用户管理=列表+确认删除 |
| RawDrawer 只读原文 | `ui.Modal` + 只读可选择文本（或 `ui.CodeEditor`）+ 复制按钮 |
| message.success / 结果提示 | `ui.Toast` |
| antd 图标 icons.tsx | `ui.Icon` + 内嵌 SVG（精简为实际用到的几个） |
| Vite dev（端口 9245）| `go tool mygo dev`（Go 热重建，无前端构建） |
| `wails3 task darwin:build`（.app 产物）| `go tool mygo build` → build/ 下 .app + DMG（无 cgo 可交叉编译） |

## 实施步骤（分支 `mygo` 上进行）

**阶段 0 — 工程准备**
1. `git checkout -b mygo`
2. go.mod：Go 版本升到 ≥1.27（MyGo 硬性要求，当前 1.26）；`go get github.com/egoist/mygo@v0.10.0`；`go get -tool github.com/egoist/mygo/cmd/mygo@latest`
3. 删除 Wails：移除 go.mod 中 wails 依赖、`frontend/`、`frontend/bindings`、`build/`（Wails 配置）、`internal/buildguard`（purego 构建守卫已无意义）、旧 Taskfile；保留 `build/trayicon.png` 移到 `resources/trayicon.png`
4. 新增 `mygo.json`（native 模板配置：应用名 KubeconfigManager、图标）

**阶段 1 — 壳层（可先跑起来）**
5. 重写 `main.go`：`mygo.App.WhenReady` → 创建主窗口（Content: `ui.View(app.view)`）、`OnWindowAllClosed`（darwin 保持运行）、`OnActivate` Dock 重开、`OnClose→Hide` + `OnBeforeQuit` 标志
6. 重写 `tray.go`：托盘构建（标题项/radio context 列表/分隔线/打开/刷新/退出）、`refreshTray()` 重建菜单、保留 5 秒轮询 `watchFile()`；配置变更通知改为直接调 `app.Refresh()`（内部 `win.Update`）
7. 改写服务层为 `services.go`：沿用现 `KubeconfigService`/`RbacService` 方法签名，去掉事件广播；`ExportContexts`/`SaveKubeconfigFile` 改用 `mygo.Dialog.Save`；`RevealPath` 改用 `mygo.Shell.ShowItemInFolder`；删除 `SetThemeBackground`。验证：`go test ./internal/...` 通过 + `go tool mygo dev` 能起窗口和托盘

**阶段 2 — 主界面**
8. `internal/ui/app.go`：App 状态 struct（contexts、current、configPath、search、多选、各 modal 开关 bool、loading/error 状态）+ 根 view（Column: header/toolbar/table）+ `Refresh()`/`SwitchContext()` 等动作方法（goroutine + `win.Update` 回写）
9. `header.go`/`toolbar.go`/`table.go`：ui.Table 六列 + 行内操作（切换/编辑/重命名/导出/删除→确认框）+ Selection 多选 + 搜索框过滤 + 手动刷新按钮

**阶段 3 — 五个简单弹窗**
10. import/export/rename/raw/edit 五个 Modal 逐个实现（每个 60~200 行），表单用 `ui.Form`+`Field.Error` 校验（重命名去重、编辑 CA/insecure 互斥）

**阶段 4 — RBAC（最大单体）**
11. `modal_rbac.go`：`ui.Tabs` 双页。创建用户页：凭证类型/有效期/作用域/角色模式级联 + 自定义规则行编辑器；用户管理页：用户列表 + 已绑定角色展开 + 删除确认。所有调用走 goroutine + 60s 超时（保持现语义），结果 Toast + 失败 errText

**阶段 5 — 收尾**
12. 更新 `README.md`/`AGENTS.md`（架构、命令：`go tool mygo dev` / `go tool mygo build`、依赖说明）
13. 清理残留引用，`go vet ./...`

## 验证

1. `go test ./internal/...` — 1134 行既有单测全绿（逻辑层零改动，这是迁移安全网）
2. `go tool mygo dev` 手动全流程走查：列表/切换 context（托盘+界面双向同步）/外部 kubectl 修改 5s 内反映/导入（含冲突策略）/编辑/重命名/删除（purge 两种）/导出多选+Reveal/查看原文复制/RBAC 连接测试+建用户(SA 与证书两种)+用户管理/主题三态切换/关窗驻托盘+Dock 重开+托盘退出
3. `go tool mygo build` 产出 .app + DMG，实机启动验证
4. `mygo vet` 检查状态误用（build 值存入 struct 等）

## 风险与对策

- **框架年轻（v0.10.0）**：go.mod 锁定精确版本；如遇 API 与文档不符以源码为准；破坏性升级成本已在计划外注明
- **Go 1.26 → 1.27+**：仅工具链升级，client-go v0.37.0 兼容
- **macOS 最低版本未验证**：MyGo 文档未标注 macOS 下限（现应用声称 13.0）；构建后需在 macOS 13 实机验证，README 中的版本声明待实测后定稿
- **RBAC 表单复杂度**：拆分为独立文件、按 Tab 分步实现，行为对照现 RbacModal.tsx 逐项核对