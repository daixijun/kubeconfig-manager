# AGENTS.md

MyGo（纯 Go Native UI，无 WebView/无 cgo）macOS 桌面应用，管理 `~/.kube/config`：查看、添加/合并、切换、修改、删除、导出 kubeconfig context，并支持集群内用户授权（RBAC）。功能细节见 README.md。

## 常用命令

```bash
go tool mygo dev        # 开发运行（改动自动重建重启）
go tool mygo build      # 构建 .app + DMG 到 build/bin/
go tool mygo vet        # 检查 UI 误用（视图主体里读/写信号、静态副作用等）
go build ./...          # 普通 Go 编译（无构建标签要求）
go vet ./...            # 静态检查
go test ./internal/...  # 单元测试（kube / rbac / ui：Tester 驱动的交互测试 + 离屏渲染）
```

⚠️ MyGo 锁定 `v1.0.0-beta.14`（go.mod 精确版本；1.0 仍是预发布版，尚无正式 1.0.0），要求 Go ≥ 1.27。
API 以模块缓存中 `github.com/egoist/mygo@v1.0.0-beta.14` 的源码与文档为准（`docs-zh/ui/`
是完整中文文档，`docs/ui/migration.md` 讲清了 1.0 的模型），文档站 https://mygo.run 可能滞后。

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
- `internal/ui/theme.go` — 分层主题（浅色浅灰底+白色面板 / 深色多层灰+细边框，Accent 保持跟随系统：`View` 开头 `c.SetThemes(light, dark)` 各套 `.WithAccent(c.Preferences().Accent)`）与凭证类型徽章配色（token 蓝 / basic 紫 / client-cert 青 / exec 橙，深色提亮；用 `s.Palette.X` / `s.LightDark(浅, 深)` 常量属性，自动跟随主题，不需要绑定）
- `internal/ui/icons.go` — Lucide 图标（内联 SVG，currentColor 跟随文字色）+ `iconButton`/`iconMenuButton` 扁平图标按钮（hover 着色）
- `internal/ui/modals.go` `newYamlViewer` — `ui/editor` 只读 YAML 高亮查看器（原文弹窗与 RBAC 结果预览共用）；`newYamlEditor` 为同款可编辑状态（编辑弹窗「Kubeconfig 录入」tab）；`editor.State`/Buffer 挂在各弹窗的 session 上（保留式元素只创建一次）
- `internal/ui/edit.go` — 编辑弹窗两个 tab：**表单编辑**（就地修改 context 当前引用的 cluster / user 条目）与 **Kubeconfig 录入**（`ReplaceContext` 整体替换）。录入 tab 用 `ui.Watch(st.kubeEd.Version, …)` 在文本变化时后台 `SummarizeKubeconfig`，结果经 `a.post` 写回并用 `parseSeq` + context 名丢弃过期结果（解析结果是普通字段，改完调 `st.changed()` 通知 `kubeStatus` 信号，状态框包在 `ui.Dynamic` 里跟随）；保存按钮仅在解析通过时可用
- `tray.go` — 系统托盘（radio 菜单/切换/5 秒轮询），图标来自 `resources/trayicon.png`
- `main.go` — 生命周期：窗口创建、关闭驻托盘（`OnClose` → `PreventDefault`+`Hide`，`OnBeforeQuit` 置 quitting 标志）、Dock 重开（`App.OnActivate`）
- `mygo.json` — 应用配置（名称/Bundle ID/输出目录）；`resources/icon.png`（1024²）与 `resources/trayicon.png` 由 `mygo build` 自动识别

编辑守则：

- **线程模型（MyGo 1.0 保留式 UI）**：`View()` 只运行一次，界面由信号驱动。可变状态一律是 `App`/弹窗 session 上的 `*ui.Signal[T]`（切片等不可比较值用 `ui.NewSignalFunc(v, equal)`，多选用 `*ui.Set[K]`，派生值用 `ui.NewMemo`）。规则：
  - 视图里读信号必须在绑定里（传给 `ui.Text(func() string)`、`.Disabled(func() bool)`、`ui.Show / ui.For / ui.Dynamic / ui.Watch`），**不要**在视图主体里 `Get()` 后当普通值用（`mygo vet` 与 `Tester.Untracked()` 会抓）；有意的单次读取用 `Peek()` 或 `ui.Untrack`
  - 信号只在事件处理器、`ui.Watch` 的 apply 或 `a.post(fn)`（`win.Update` / `ctx.Post` 的封装）里写；不要在 memo/绑定/`ui.Effect` 里写
  - 弹窗统一用 `ui.DialogFor(a.xxx, func(st *session, panel ui.Element){…})`：session 指针非 nil 即打开，`Set(nil)` 关闭，重新 `Set(新 session)` 即重开并重置草稿（「继续导入」「继续创建」靠它）。`fn` 每次打开重新运行，草稿信号在打开时新建
  - 原生调用（`mygo.Theme.SetSource` 等）不要放进视图主体或 `ui.Effect` 的首次运行——没有窗口的测试进程里会阻塞；放在 `ui.Watch` 的 apply 中且仅在值变化时调用
  - 表格取消选择用引擎自带的 Cmd 点击（多选 `SelectMany`）；旧版「单击已选行即取消」在 1.0 下没有可靠挂钩点：单元格内容上的 `OnPointer`/`OnPress`/`OnClick` 会让该元素夺走指针、行不再被选中，`ObserveInput` 在单元格内收不到事件
- 服务方法成功修改 kubeconfig 后**必须**调用 `a.Refresh()` + `a.notifyChange()`（刷新表格 + 重建托盘菜单）；托盘侧轮询发现外部修改时反向调 `a.Refresh()`
- 布局（1.0 样式属性写法）：`ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12)).Children(func(){…})`；Column 里堆叠区块只给 `s.Width(s.Fill)`（`Width+Height` 都 Fill 会撑满整个内容盒），占剩余高度用 `s.Grow(1)`；`style` 包按文件导入为 `s`（`edit.go` 沿用迁移器写的 `style` 全名）。`ui.Dialog` 面板默认 `MaxWidth(560)`，更宽的弹窗要同时写 `s.Width(820), s.MaxWidth(820)`
- 弹窗高度：对话框画在窗口内并裁到窗口边缘，窗口 `MinHeight` 560 时面板可用高度约 500。编辑弹窗录入 tab（编辑器 13 行 + 状态框）接近上限，新增字段前先量：`renderApp(t, a, dark)`（`render_debug_test.go`，`ui.NewTesterWith` + `tt.Image()`）或设 `KM_RENDER_OUT*` 环境变量跑 `TestRender*Debug` 出 PNG
- `editor.View` 两个坑：① 无自带边框，且自绘会盖住自身 `Border`，要边框就套一层带 Border 的容器；② 默认行高 = round(13 × 1.5 × scale) / scale，**随屏幕 scale 变化**（1x 下 20、2x 下 19.5），高度只在其中一种 scale 下是整数倍，另一种就会露出半截行（真实窗口与 `ui.Render(…, 2)` 的结果可能不同）。`newYamlEditor` 已把 `LineHeight` 固定为 20 并让高度取其整数倍（`editorLineCount * editorLineDPs`），改动编辑器高度时务必保持
- 表格：`ui.Table(rows, key, cols, cell).Sort(a.sort).SelectMany(a.sel).CellSelect(a.cells).CellsStyle(…)`，行按 context 名 keyed；`TableColumn{Width: 0}` 是弹性列，首尾列给定宽度即可让「操作」贴右。**弹性列不要设 `MinWidth`、也不要用 `Fixed: true`**：beta.14 的弹性分配循环里，`MinWidth` 大于平均份额的弹性列（窄窗口下就会出现）会被反复取走空间，其余弹性列宽度归 0，Fixed 列混在其中同样触发（`TestViewFollowsSignals` 守护列宽）。1.0 用户可拖动表头调整列宽/顺序（`Columns(layout)` 可持久化），本项目未做持久化
- 图标按钮：`iconButton(a, t, icon, label, disabled, danger, onClick)`（`icons.go`，包级泛型函数，因为 Go 方法不能带类型参数）用 `s.Hover(…)` 做 hover 着色，图标靠 currentColor 继承按钮文字色；无内置图标集，需要新图标就从 Lucide 内联 SVG path 到 `icons.go`
- 通知提示用 `a.toast(ui.Toast{...})`（内部 `ui.Current().AddToast`，须在窗口线程调用）（默认视口由引擎自动渲染，不要自己调 `ToastViewportBase`）；确认框用 `mygo.Dialog.Message`（须在 goroutine 里调，主线程调用会死锁）

## 约定与 Gotchas

- 管理路径与 kubectl 一致：`$KUBECONFIG` 的第一个路径，否则 `~/.kube/config`（由 `kube.NewManager()` 解析）；窗口顶栏显示实际路径，点击复制
- 导入、删除、重命名、编辑等结构变更写入前自动备份到 `~/.kube/kube-backup/`（保留最近 20 份）；切换 current-context 只改一行，不产生备份
- 仅面向 macOS：托盘为模板图标（`IconIsTemplate: true` 自动适配深浅菜单栏）；关闭主窗口后应用驻留托盘，Dock 点击重新打开（`OnActivate` + `hasVisibleWindows`），退出走托盘菜单（`RoleQuit`）
- 构建产物最低要求 macOS 13 (Ventura)（沿自旧 Wails 版本的声明；MyGo 文档未标注下限，升版前需实测）
- 编辑凭证时 CA 证书与 `insecure-skip-tls-verify` 互斥；PEM 与 base64 两种粘贴格式均支持；证书与私钥需成对填写（或同时留空）
- Kubeconfig 录入的语义：context 名称不变，粘贴内容中「同名 > 唯一 > current-context」的 context 胜出，其 cluster / user 条目**整体**替换；条目名被其他 context 共享且内容不同时另存 `-N` 名（不波及共享者），被编辑 context 独占的旧条目在无人引用后删除。表单编辑则是就地修改共享条目——两种模式语义不同，改动时勿混用
- RBAC 请求统一 60 秒超时（`services.RBACTimeout`）；证书凭证不支持永不过期，UI 层兜底 1 年
- 应用每 5 秒轮询配置文件（`tray.go` `watchFile()`），外部修改（如 `kubectl config use-context`）自动反映到托盘与界面
- 在线更新用 MyGo 自带的 `plugins/updater`（`main.go` 里 `mygo.Use`，窗口语言固定 `zh-Hans`，`OfferRelaunch` 让安装后询问重启）：应用菜单与托盘菜单的「检查更新…」都是 `updater.MenuItem()`，Release Notes 来自 `CHANGELOG.md` 的 `## <version>` 章节并由插件做 Markdown 渲染，不要自己再写更新 UI。版本号在 `mygo.json` 的 `version`，必须与发布 tag（`v<version>`）和 `CHANGELOG.md` 章节一致（`config_test.go` 守护）；签名公钥在 `updates.publicKey`，私钥只在 CI 的 `MYGO_UPDATER_PRIVATE_KEY` secret 里，**绝不能进仓库**。`go tool mygo dev` 与 `go test` 跑的是开发构建，`mygo.Updater.Enabled()` 为 false，点「检查更新…」只会提示无法更新
- `go tool mygo build` 的 `-platform` 默认是**运行它的机器的平台**（`runtime.GOOS/GOARCH`，帮助文本里写的 `darwin/arm64` 不准）：在 Intel 或 Linux 机器上不写就会得到别的架构的产物和更新清单，发布一律显式写 `-platform darwin/arm64`。CI 与 Release 都跑在 `ubuntu-latest` 上（macOS runner 经常排队到超时，job 根本没被领取）。`.app` 的签名靠 `mygo.json` 的 `macos.signCommand` → `scripts/sign-macos.sh`：macOS 上用 `codesign`，Linux 上用 rcodesign（CI 下载固定版本并校验哈希），都是 ad-hoc 签名。DMG 需要 macOS，所以 Release 里没有 DMG，只发 `.app.zip` 和更新产物；本地构建仍有 DMG。Release 工作流手动触发（`workflow_dispatch`）是预演：只构建和校验，不发布
- 关键依赖：MyGo v1.0.0-beta.14、client-go v0.37.0、Go ≥ 1.27
- 图标的源文件是 `assets/icon.svg`（舵轮 + 配置列表卡片）与 `assets/trayicon.svg`（纯黑模板图像），`resources/icon.png`（1024²）与 `resources/trayicon.png`（64²）由它们渲染而来：`rsvg-convert -w 1024 -h 1024 assets/icon.svg -o resources/icon.png`、`rsvg-convert -w 64 -h 64 assets/trayicon.svg -o resources/trayicon.png`。改图标改 SVG 再重渲染，不要直接改 PNG；SVG 放在 `resources/` 之外，免得被打进安装包
