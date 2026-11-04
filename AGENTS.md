# AGENTS.md

Wails v3（Go + React 18 + Ant Design 5）macOS 桌面应用，管理 `~/.kube/config`：查看、添加/合并、切换、修改、删除、导出 kubeconfig context，并支持集群内用户授权（RBAC）。功能细节见 README.md。

## 常用命令

```bash
wails3 task dev                    # 开发模式（前端热更新，Vite 端口 9245）
wails3 task darwin:build              # 构建 macOS 产物到 bin/（默认 purego，无需 C 工具链）
PUREGO=false wails3 task darwin:build # 回退到 cgo 构建
go test ./internal/...             # 后端单元测试
cd frontend && npx tsc --noEmit    # 前端类型检查
cd frontend && npm run build       # 前端生产构建
wails3 task common:generate:bindings # 重新生成 TS bindings
```

⚠️ 直接 `go build ./...` 会因缺少构建标签而失败，构建必须走 wails3 命令。离线检查请用 `go vet -tags purego ./...`（默认 purego 后端）或 `CGO_ENABLED=1 go vet ./...`。

## 架构与分层

```
frontend/src (React+antd)
   │ 调用
frontend/bindings (自动生成，勿手改)
   │
根目录服务层 kubeconfigservice.go / rbacservice.go（薄包装）
   │
internal/kube  ·  internal/rbac（核心逻辑 + 单元测试）
```

- `internal/kube/` — kubeconfig 全部核心逻辑：加载/保存/备份、导入合并、删除清理、重命名、编辑、切换、导出
- `internal/rbac/` — 用户授权核心逻辑：ServiceAccount/证书用户创建、角色与绑定、令牌签发、kubeconfig 生成
- 根目录 `*service.go` — Wails 服务层，只做薄包装 + 事件广播；业务逻辑一律放 `internal/`，不要写进服务层
- `tray.go` — 系统托盘（菜单构建/切换/文件监听），图标来自 `build/trayicon.png`
- `build/` — Wails 构建配置（`config.yml`、各平台 Taskfile）

编辑守则：

- 服务层方法成功修改 kubeconfig 后**必须**调用 `emitConfigChanged()` 广播 `kubeconfig:changed` 事件；托盘菜单与前端表格都靠它实时同步（事件在 `tray.go` 用 `application.RegisterEvent[string]` 注册，前端用 `Events.On(KubeconfigChanged)` 监听，常量由 bindings 生成）
- 前端只从 `frontend/bindings/github.com/daixijun/kubeconfig-manager/...` 导入生成的类型与方法；该目录由 wails3 生成，勿手改。修改服务层（新增方法/字段/类型）后需运行 `wails3 task common:generate:bindings`
- 升级 Wails 时三处版本必须同步：`go.mod` 的 wails 模块、本机 `wails3` CLI、`frontend/package.json` 的 `@wailsio/runtime`（固定精确版本，不要写 `latest`），否则 bindings 与运行时可能不匹配
- 应用每 5 秒轮询配置文件，外部修改（如 `kubectl config use-context`）会自动反映到界面与托盘

## 约定与 Gotchas

- 管理路径与 kubectl 一致：`$KUBECONFIG` 的第一个路径，否则 `~/.kube/config`（由 `kube.NewManager()` 解析）；窗口顶栏显示实际路径
- 导入、删除、重命名、编辑等结构变更写入前自动备份到 `~/.kube/kube-backup/`（保留最近 20 份）；切换 current-context 只改一行，不产生备份
- 仅面向 macOS：托盘为模板图标（自动适配深浅菜单栏）；关闭主窗口后应用驻留托盘（`ApplicationShouldTerminateAfterLastWindowClosed: false`），Dock 点击重新打开，退出走托盘菜单
- 构建产物最低要求 macOS 13 (Ventura)——Go 1.27 工具链的硬性下限；`build/darwin/Taskfile.yml` 的部署目标与 `Info.plist`/`Info.dev.plist` 的 `LSMinimumSystemVersion` 已同步为 13.0，勿单独回退其一
- 编辑凭证时 CA 证书与 `insecure-skip-tls-verify` 互斥；PEM 与 base64 两种粘贴格式均支持
- 前端 tsconfig：`strict` 开启但 `noImplicitAny: false`、`noUnusedParameters: false`；`verbatimModuleSyntax` 开启（类型导入必须用 `import type`）
- 默认启用 Wails v3.1.0 的实验性 CGO-free 后端（`-tags purego` + `CGO_ENABLED=0`，由 `build/darwin/Taskfile.yml` 的 `PUREGO` 变量控制，默认 `true`）；构建不再需要 C 工具链，`PUREGO=false` 可回退 cgo。直接 `go vet/build` 必须带 `-tags purego`，否则 `internal/buildguard` 会拒绝 `CGO_ENABLED=0`
- 关键依赖：Wails v3.1.0、client-go v0.37.0、Go 1.26
