# Kubeconfig Manager

基于 [MyGo](https://github.com/egoist/mygo)（纯 Go Native UI，无 WebView / 无 cgo）的 macOS 桌面应用，用于管理 `~/.kube/config`：在一个表格里查看、添加、合并、删除、修改、导出 kubeconfig context。

## 功能

- **查看**：表格列出全部 context（名称 / API Server / 用户 / Namespace / 凭证类型），列宽随窗口自适应，当前 context 高亮；可查看配置文件原文（YAML 语法高亮、行号）
- **添加 / 合并**：导入 kubeconfig 文件（系统文件对话框选择）或直接粘贴 YAML 内容，合并进当前配置；重名冲突支持 *自动重命名*（`ctx-a` → `ctx-a-1`）或 *覆盖同名*；内容完全相同的条目自动跳过
- **切换**：一键设置 `current-context`（行操作菜单或系统托盘）
- **修改**：编辑 API Server、Namespace、Token、用户名/密码、客户端证书/私钥与 CA 证书（支持 PEM 与 base64 粘贴，CA 与 insecure-skip-tls-verify 互斥）、跳过 TLS 校验；支持重命名 context。也可切换到 **Kubeconfig 录入**，直接粘贴一份完整的 kubeconfig（或先「载入当前配置」在其基础上修改）整体替换该 context 的 cluster / user 配置，exec、auth-provider 等表单无法表达的凭证同样生效；粘贴后实时解析校验并预览将录入的内容。context 名称保持不变；被其他 context 共享的条目不会被覆盖（重名且内容不同时另存为 `-1` 后缀条目），替换后不再被引用的旧条目自动清理
- **删除**：删除 context，可选同时清理不再被引用的 cluster / user 条目
- **导出**：将选中的 context（含完整凭证）导出为独立可用的 kubeconfig 文件；通过系统保存对话框自选目录与文件名（默认 `<context>-kubeconfig.yaml`），完成后可直接从通知打开所在文件夹
- **复制**：行操作菜单一键把单个 context（含完整凭证）的 kubeconfig YAML 复制到剪贴板，免去落盘，可直接粘贴到终端或分享
- **用户授权（RBAC）**：在选中的集群中创建用户并授权，一键生成新 kubeconfig——支持 *ServiceAccount 令牌*（永不过期或自定义有效期）与 *客户端证书*（提供集群 CA 证书 + 私钥签发，CN/O 映射用户与组）两种凭证；角色支持内置（view/edit/admin/cluster-admin）、绑定已有角色或自定义权限规则；授权范围可选命名空间内或集群级；生成的 kubeconfig 可保存为文件或直接导入当前配置。同时可按命名空间查看已有用户及其绑定角色、删除用户（ServiceAccount 级联清理令牌与绑定；证书用户仅解除授权，证书本身无法吊销）
- **系统托盘**：菜单栏常驻图标，下拉菜单以 radio 单选直接切换当前 context，并提供打开主窗口 / 刷新列表 / 退出入口
- **主题**：分层样式风格——浅色为浅灰底 + 白色面板、深色为多层灰 + 细边框，凭证类型徽章着色（token 蓝 / basic 紫 / client-cert 青 / exec 橙）；顶栏可切换浅色 / 深色 / 跟随系统（默认），实时跟随系统外观与强调色变化
- **安全**：导入、删除、重命名、编辑等结构变更写入前自动备份到 `~/.kube/kube-backup/`（保留最近 20 份）；切换 current-context 只改一行，不产生备份
- **在线更新**：启动后及每天在后台检查 GitHub Releases（签名校验，支持增量更新），有新版本时弹出更新窗口展示 Release Notes（Markdown 渲染），安装完成后可一键重启应用；应用菜单与托盘菜单的「检查更新…」可随时手动检查。v0.3.0 及以后安装的版本才具备此能力

管理的文件路径与 kubectl 一致：优先使用 `$KUBECONFIG` 的第一个路径，否则使用 `~/.kube/config`。窗口顶栏会显示实际管理的文件路径（点击复制）。

### 系统托盘行为

- 托盘菜单按 kubeconfig 顺序列出全部 context（radio 单选互斥），当前项带勾选；点击任一项即切换 `current-context`
- 通过应用内或托盘做出的任何修改都会实时同步：托盘菜单与主窗口表格同时刷新
- 应用每 5 秒轮询配置文件，**外部修改**（如 `kubectl config use-context`）也会自动反映到托盘菜单与表格
- 关闭主窗口后应用驻留托盘继续可用；点击 Dock 图标可重新打开主窗口，彻底退出请使用托盘菜单的「退出」
- 托盘图标为 macOS 模板图标（`resources/trayicon.png`），自动适配浅色 / 深色菜单栏

## 开发

需要 Go ≥ 1.27（无其他工具链依赖，无需 C 编译器、Node/Bun）：

```bash
go tool mygo dev        # 开发运行（改动自动重建重启）
go tool mygo build -platform darwin/arm64   # 构建 .app、DMG 与更新产物到 build/bin/（不带 -platform 会编本机平台）
go tool mygo vet        # 检查 UI 代码误用（信号读写位置等）
go test ./internal/...  # 单元测试（kube / rbac / ui 离屏渲染冒烟）
```

> MyGo 锁定 `v1.0.0-beta.14`（`go.mod` 精确版本；MyGo 1.0 目前为预发布版）。它是纯 Go 无 cgo 框架，界面由 GPU 直接绘制
> （macOS 上为 Metal），不使用系统 WebView，无 HTML/JS 前端。

### 发布新版本

1. 在 `mygo.json` 中把 `version` 改为新版本号，并在 `CHANGELOG.md` 中添加同名的 `## <版本号>` 章节——它就是应用内展示的 Release Notes（`go test` 与 Release 工作流都会校验两者一致）
2. 推送形如 `v<版本号>` 的 tag，Release 工作流会在 Ubuntu 上交叉构建 arm64 的 `.app`，用 `MYGO_UPDATER_PRIVATE_KEY` 签出更新归档、增量更新与 `update-<平台>.json` 清单，连同 `.app.zip` 一并上传到该 Release

发布在 Ubuntu runner 上做（macOS runner 经常排队到超时），所以 Release 里没有 DMG——磁盘映像需要 macOS，手动安装请下载 `.app.zip`。应用的签名由 `scripts/sign-macos.sh` 完成：macOS 上用系统的 `codesign`，Linux 上用 [rcodesign](https://github.com/indygreg/apple-platform-rs)。两种环境做的都是 ad-hoc 签名，首次打开需要右键「打开」放行。

改动发布流程后可以先预演：在 Actions 页面手动运行 Release 工作流，它会完整构建并校验产物，但**不创建 Release、不上传**。

更新密钥由 `go tool mygo keygen` 生成：公钥写在 `mygo.json` 的 `updates.publicKey`，私钥只保存在 GitHub 仓库的 `MYGO_UPDATER_PRIVATE_KEY` secret（以及你自己的密码管理器）中。已安装的应用只接受这把私钥签名的更新，**私钥丢失后已安装的应用将无法再在线更新**，请务必妥善备份。发布时不要把 Release 标为预发布，应用读取的是仓库的「最新发布版」。

## 项目结构

- `internal/kube/` — 核心逻辑：加载/保存/备份、导入合并、删除清理、重命名、编辑（逐字段更新与 kubeconfig 整体替换）、切换、导出（含单元测试）
- `internal/rbac/` — 用户授权核心逻辑：集群连接（按 context 复用 kubectl 凭证）、ServiceAccount/证书用户创建、角色与绑定、令牌签发（长期 Secret / TokenRequest）、用户列表与级联删除、kubeconfig 生成（含单元测试）
- `internal/services/` — 应用服务层，薄包装 `internal/kube` 与 `internal/rbac`；持有原生文件对话框（sheet 挂主窗口）与 Finder 定位
- `internal/ui/` — MyGo Native UI 界面：App 状态 + 根视图、顶栏、工具栏、context 表格（弹性列宽 + 图标操作）、导入/编辑（表单编辑 + Kubeconfig 录入两个 tab）/重命名/原文/RBAC 弹窗、分层主题与 Lucide 图标按钮（含离屏渲染冒烟测试）
- `tray.go` — 系统托盘：radio 菜单构建/切换、5 秒文件轮询，图标嵌入自 `resources/trayicon.png`
- `main.go` — 应用生命周期：窗口创建、关闭驻托盘（OnClose → Hide）、Dock 重开（OnActivate）、退出流程
- `mygo.json` — MyGo 应用配置（名称 / Bundle ID / 输出目录）
