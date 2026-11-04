# Kubeconfig Manager

基于 [Wails v3](https://v3.wails.io/)（Go + React + Ant Design）的 macOS 桌面应用，用于管理 `~/.kube/config`：在一个表格里查看、添加、合并、删除、修改、导出 kubeconfig context。

## 功能

- **查看**：表格列出全部 context（名称 / API Server / 用户 / Namespace / 凭证类型），当前 context 高亮；可查看配置文件原文
- **添加 / 合并**：导入 kubeconfig 文件（拖拽或选择）或直接粘贴 YAML 内容，合并进当前配置；重名冲突支持 *自动重命名*（`ctx-a` → `ctx-a-1`）或 *覆盖同名*；内容完全相同的条目自动跳过
- **切换**：一键设置 `current-context`
- **修改**：编辑 API Server、Namespace、Token、用户名/密码、客户端证书/私钥与 CA 证书（支持 PEM 与 base64 粘贴，CA 与 insecure-skip-tls-verify 互斥）、跳过 TLS 校验；支持重命名 context
- **删除**：删除 context，可选同时清理不再被引用的 cluster / user 条目
- **导出**：将选中的 context（含完整凭证）导出为独立可用的 kubeconfig 文件；通过系统保存对话框自选目录与文件名（默认 `<context>-kubeconfig.yaml`）
- **复制**：在表格操作列一键把单个 context（含完整凭证）的 kubeconfig YAML 复制到剪贴板，免去落盘，可直接粘贴到终端或分享
- **用户授权（RBAC）**：在选中的集群中创建用户并授权，一键生成新 kubeconfig——支持 *ServiceAccount 令牌*（永不过期或自定义有效期）与 *客户端证书*（提供集群 CA 证书 + 私钥签发，CN/O 映射用户与组）两种凭证；角色支持内置（view/edit/admin/cluster-admin）、绑定已有角色或自定义权限规则；授权范围可选命名空间内或集群级；生成的 kubeconfig 可保存为文件或直接导入当前配置。同时可按命名空间查看已有用户及其绑定角色、删除用户（ServiceAccount 级联清理令牌与绑定；证书用户仅解除授权，证书本身无法吊销）
- **系统托盘**：菜单栏常驻舵轮图标，下拉菜单直接勾选切换当前 context，并提供打开主窗口 / 刷新列表 / 退出入口
- **主题**：窗口右上角可切换浅色 / 深色 / 跟随系统（默认），偏好自动记忆；跟随系统时实时响应 macOS 外观变化
- **安全**：导入、删除、重命名、编辑等结构变更写入前自动备份到 `~/.kube/kube-backup/`（保留最近 20 份）；切换 current-context 只改一行，不产生备份

管理的文件路径与 kubectl 一致：优先使用 `$KUBECONFIG` 的第一个路径，否则使用 `~/.kube/config`。窗口顶栏会显示实际管理的文件路径。

### 系统托盘行为

- 托盘菜单按名称排序列出全部 context，当前项带 ✓ 勾选；点击任一项即切换 `current-context`
- 通过应用内或托盘做出的任何修改都会实时同步：托盘菜单与主窗口表格同时刷新（`kubeconfig:changed` 事件）
- 应用每 5 秒轮询配置文件，**外部修改**（如 `kubectl config use-context`）也会自动反映到托盘菜单
- 关闭主窗口后应用驻留托盘继续可用；点击 Dock 图标可重新打开主窗口，彻底退出请使用托盘菜单的「退出」
- 托盘图标为 macOS 模板图标（`build/trayicon.png`），自动适配浅色 / 深色菜单栏

## 开发

```bash
wails3 task dev          # 开发模式（前端热更新）
wails3 task darwin:build # 构建 macOS 产物到 bin/（默认纯 Go 后端，无需 C 工具链）
go test ./internal/...   # 后端单元测试（kube / rbac）
```

> 构建默认使用 Wails v3.1.0 的 CGO-free（purego）后端。需要回退到 cgo 时执行
> `PUREGO=false wails3 task darwin:build`。直接 `go build ./...` 会因缺少构建标签而失败，
> 请使用上面的 wails3 命令。构建产物要求 macOS 13 (Ventura) 及以上（Go 1.27 工具链下限）。

## 项目结构

- `internal/kube/` — 核心逻辑：加载/保存/备份、导入合并、删除清理、重命名、编辑、切换、导出（含单元测试）
- `internal/rbac/` — 用户授权核心逻辑：集群连接（按 context 复用 kubectl 凭证）、ServiceAccount/证书用户创建、角色与绑定、令牌签发（长期 Secret / TokenRequest）、用户列表与级联删除、kubeconfig 生成（含单元测试）
- `kubeconfigservice.go` / `rbacservice.go` — Wails 服务层，薄包装 `internal/kube` 与 `internal/rbac` 暴露给前端；变更后广播 `kubeconfig:changed` 事件
- `tray.go` — 系统托盘：菜单构建/切换/文件监听，图标嵌入自 `build/trayicon.png`
- `frontend/src/` — React + Ant Design 界面（上下文表格、导入/编辑/重命名/导出弹窗、用户授权 RBAC 弹窗、原文抽屉、主题切换）
- `frontend/bindings/` — wails3 自动生成的 TS bindings（勿手改）
