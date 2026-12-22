# AGENTS.md

MyGo（纯 Go Native UI，无 WebView/无 cgo）macOS 桌面应用，管理 `~/.kube/config`：查看、添加/合并、切换、修改、删除、导出 kubeconfig context，并支持集群内用户授权（RBAC）。功能细节见 README.md。

## 常用命令

```bash
go tool mygo dev        # 开发运行（改动自动重建重启）
go tool mygo build      # 构建 .app + DMG 到 build/bin/
go tool mygo vet        # 检查 UI 误用（Element/build 值存入状态等）
go build ./...          # 普通 Go 编译（无构建标签要求）
go vet ./...            # 静态检查
go test ./internal/...  # 单元测试（kube / rbac / ui 离屏渲染冒烟）
```

⚠️ MyGo 锁定 `v0.10.0`（go.mod 精确版本），要求 Go ≥ 1.27。框架较新，API 以模块缓存中
`github.com/egoist/mygo@v0.10.0` 的源码为准（`ui/api_gen.go` 是全部组件 API 清单），
文档站 https://mygo.run 可能滞后。

## 架构与分层

```
internal/ui (MyGo package ui 界面：App 状态 + 视图)
   │ 调用
internal/services (薄包装：原生对话框 / Finder 定位)
   │
internal/kube  ·  internal/rbac（核心逻辑 + 单元测试）
```

- `internal/kube/` — kubeconfig 全部核心逻辑：加载/保存/备份、导入合并、删除清理、重命名、编辑（`UpdateContext` 逐字段更新 / `ReplaceContext` 整体替换）、切换、导出
- `internal/rbac/` — 用户授权核心逻辑：ServiceAccount/证书用户创建、角色与绑定、令牌签发、kubeconfig 生成
- `internal/services/` — 应用服务层，只做薄包装 + 原生对话框（`mygo.Dialog`，sheet 挂主窗口）与 `Shell.ShowItemInFolder`；业务逻辑一律放 `internal/`，不要写进服务层
- `internal/ui/app.go` — App 状态 struct（全部可变 UI 状态）+ 根视图；`Refresh()` 任何 goroutine 可调；UI 发起的 kubeconfig 变更后调 `notifyChange()`（main 把它接到托盘重建）
- `internal/ui/theme.go` — 分层主题（浅色浅灰底+白色面板 / 深色多层灰+细边框，Accent 保持跟随系统）与凭证类型徽章配色（token 蓝 / basic 紫 / client-cert 青 / exec 橙，深色提亮）；每帧在 `View` 根部 `customize(c)` 重新应用
- `internal/ui/icons.go` — Lucide 图标（内联 SVG，currentColor 跟随文字色）+ `iconButton`/`iconMenuButton` 扁平图标按钮（hover 着色）
- `internal/ui/modals.go` `newYamlViewer` — `ui/editor` 只读 YAML 高亮查看器（原文弹窗与 RBAC 结果预览共用）；`newYamlEditor` 为同款可编辑状态（编辑弹窗「Kubeconfig 录入」tab）；`editor.State`/Buffer 必须存 App 状态跨帧复用
- `internal/ui/edit.go` — 编辑弹窗两个 tab：**表单编辑**（就地修改 context 当前引用的 cluster / user 条目）与 **Kubeconfig 录入**（`ReplaceContext` 整体替换）。录入 tab 每帧比对 `Buffer.Version()`，变化才在后台 `SummarizeKubeconfig`，结果经 `win.Update` 写回并用 `parseSeq` + context 名丢弃过期结果；保存按钮仅在解析通过时可用
- `tray.go` — 系统托盘（radio 菜单/切换/5 秒轮询），图标来自 `resources/trayicon.png`
- `main.go` — 生命周期：窗口创建、关闭驻托盘（`OnClose` → `PreventDefault`+`Hide`，`OnBeforeQuit` 置 quitting 标志）、Dock 重开（`App.OnActivate`）
- `mygo.json` — 应用配置（名称/Bundle ID/输出目录）；`resources/icon.png`（1024²）与 `resources/trayicon.png` 由 `mygo build` 自动识别

编辑守则：

- **线程模型**：view 每帧重建，可变状态全部在 `App` struct 上；后台结果用 `a.win.Update(func(){...})` 回到主线程改状态；**不要**在 view 构建期间做 IO，不要把 `ui.Element` 存进 struct（`go tool mygo vet` 会抓）
- 服务方法成功修改 kubeconfig 后**必须**调用 `a.Refresh()` + `a.notifyChange()`（刷新表格 + 重建托盘菜单）；托盘侧轮询发现外部修改时反向调 `a.Refresh()`
- 布局铁律：`Fill()` 是填满父容器**整个内容盒**（宽+高）——Column 里堆叠区块用 `FillWidth()`，占剩余高度用 `Grow(1)`，Row 里不要用 `Fill()`；主题色用 `t.Accent`/`t.Surface` 等（`t.Inverse` 实测不绘制背景）
- 弹窗高度上限：`ui.Modal` 面板带 `MaxHeight(窗口高 − Space(10))`，窗口 `MinHeight` 560 时约 533，超出后内容溢出面板且不会滚动。编辑弹窗录入 tab 实测约 500，新增字段前先量：离屏 `ui.Render(view, 1100, 560, 2)` 后沿弹窗内一列扫描面板底色（`#f5f6f8`）范围
- `editor.View` 两个坑：① 无自带边框，且自绘会盖住自身 `Border`，要边框就套一层带 Border 的容器；② 默认行高 = round(13 × 1.5 × scale) / scale，**随屏幕 scale 变化**（1x 下 20、2x 下 19.5），高度只在其中一种 scale 下是整数倍，另一种就会露出半截行（真实窗口与 `ui.Render(…, 2)` 的结果可能不同）。`newYamlEditor` 已把 `LineHeight` 固定为 20 并让高度取其整数倍（`editorLineCount * editorLineDPs`），改动编辑器高度时务必保持
- 表格列宽：`TableColumn{Width: 0}` 是弹性列（平分剩余空间，至少 `MinWidth`），要表格随窗口拉伸就给宽列设 0；`Fixed: true` 的列钉在原位且不可拖拽。注意：拖动**任意**表头边缘会把该列之前的所有弹性列实测宽冻结进 `ListState.Columns.Widths`（弹性列因此固化、破坏「操作列贴右」布局）——`table()` 每帧清除弹性列的冻结宽度，列宽不可手动调整
- 图标按钮：`ButtonBase` + `.Children(ui.Icon)` + `Hovered()` 换色（参考 `icons.go`）；无内置图标集，需要新图标就从 Lucide 内联 SVG path 到 `icons.go`
- 通知提示用 `c.AddToast(ui.Toast{...})`（默认视口由引擎自动渲染，不要自己调 `ToastViewportBase`）；确认框用 `mygo.Dialog.Message`（须在 goroutine 里调，主线程调用会死锁）

## 约定与 Gotchas

- 管理路径与 kubectl 一致：`$KUBECONFIG` 的第一个路径，否则 `~/.kube/config`（由 `kube.NewManager()` 解析）；窗口顶栏显示实际路径，点击复制
- 导入、删除、重命名、编辑等结构变更写入前自动备份到 `~/.kube/kube-backup/`（保留最近 20 份）；切换 current-context 只改一行，不产生备份
- 仅面向 macOS：托盘为模板图标（`IconIsTemplate: true` 自动适配深浅菜单栏）；关闭主窗口后应用驻留托盘，Dock 点击重新打开（`OnActivate` + `hasVisibleWindows`），退出走托盘菜单（`RoleQuit`）
- 构建产物最低要求 macOS 13 (Ventura)（沿自旧 Wails 版本的声明；MyGo 文档未标注下限，升版前需实测）
- 编辑凭证时 CA 证书与 `insecure-skip-tls-verify` 互斥；PEM 与 base64 两种粘贴格式均支持；证书与私钥需成对填写（或同时留空）
- Kubeconfig 录入的语义：context 名称不变，粘贴内容中「同名 > 唯一 > current-context」的 context 胜出，其 cluster / user 条目**整体**替换；条目名被其他 context 共享且内容不同时另存 `-N` 名（不波及共享者），被编辑 context 独占的旧条目在无人引用后删除。表单编辑则是就地修改共享条目——两种模式语义不同，改动时勿混用
- RBAC 请求统一 60 秒超时（`services.RBACTimeout`）；证书凭证不支持永不过期，UI 层兜底 1 年
- 应用每 5 秒轮询配置文件（`tray.go` `watchFile()`），外部修改（如 `kubectl config use-context`）自动反映到托盘与界面
- 关键依赖：MyGo v0.10.0、client-go v0.37.0、Go ≥ 1.27
