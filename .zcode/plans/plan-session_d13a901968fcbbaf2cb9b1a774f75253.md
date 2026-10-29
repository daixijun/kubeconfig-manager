## 背景结论(探查后确认)

- **需求 1(搜索)已在当前代码中实现**:`frontend/src/App.tsx:132-141`(过滤 name/cluster/server/user/namespace)+ `215-222`(搜索框)。前端源码均为未跟踪新文件(此前会话所加),用户运行的是旧构建 → 只需验证编译 + 占位文案补「集群」。
- 菜单栏 "My Product" ← `build/darwin/Info.plist` / `Info.dev.plist` 的 `CFBundleName` 仍是脚手架默认值(config.yml 已改名但从未重新生成资产)。
- Dock 显示 "kubeconfigmanager" ← dev 的 `darwin:run` 任务直接 exec bundle 内二进制,Dock 显示进程名 = 可执行文件名 = 根 `Taskfile.yml:4` 的 `APP_NAME`。
- 路径只显示 "…" ← `App.tsx:177-186` 的 `Typography.Text ellipsis`(antd JS 测量截断)+ `maxWidth: 420` 坍缩为省略号。
- 操作列偏宽 ← `ContextTable.tsx:198` 固定 `width: 170`。

## 修改方案

### 1. 集群搜索(验证 + 润色)
- 现有实现保持不变;`App.tsx:218` 占位文案改为「搜索名称 / 集群 / 服务器 / 用户 / Namespace」(cluster 字段本来就在过滤范围内)。

### 2. 操作列收窄:170 → 140
- `ContextTable.tsx`:操作列 `width: 140` + 列 `className: "actions-col"`;`scroll.x` 1100 → 1070。
- `app.css` 新增 `.actions-col { padding-inline: 8px !important; }`(单元格内边距 16→8,保证 5 个 24px 图标按钮共 ~120px 在 140−16=124px 内不换行)。

### 3+4. 应用名称统一为 "Kubeconfig Manager"
- `Taskfile.yml:4`:`APP_NAME` → `"Kubeconfig Manager"`(两条 Taskfile 中所有引用均已带引号,含空格安全;产物变为 `bin/Kubeconfig Manager.app`,dev 模式 Dock 名 = 进程名 "Kubeconfig Manager")。
- `build/darwin/Info.plist` 与 `Info.dev.plist` 同步修改:
  - `CFBundleName` → "Kubeconfig Manager"(修菜单栏标题)
  - 新增 `CFBundleDisplayName` → "Kubeconfig Manager"
  - `CFBundleExecutable` → "Kubeconfig Manager"(必须与 bundle 内二进制名一致,否则产物无法从 Finder 启动)
  - `CFBundleIdentifier` → `com.daixijun.kubeconfig-manager`(与 config.yml 对齐)
  - 顺带修正 `NSHumanReadableCopyright`(© 2026, daixijun)与 `CFBundleGetInfoString`(现为 "My Company"/"This is a comment")
- 清理 `bin/` 下旧 `kubeconfigmanager*` 产物(gitignored 构建输出)。
- 不动 windows/linux/ios 模板(项目仅面向 macOS);以后如需可运行 `wails3 task common:update:build-assets` 按 config.yml 重新生成全部平台资产。

### 5. 顶部配置路径显示
- `App.tsx` 新增 `shortenPath()`:`/Users/<name>` 前缀替换为 `~`;仍超 44 字符则中段省略(保留首尾)。
- 渲染改为缩短文本、**去掉 `ellipsis`**(根因);`maxWidth` 一并去掉;Tooltip 悬浮看全路径;`copyable` 显式传 `{ text: configPath }` 确保复制的仍是完整路径。

## 验证
1. `cd frontend && npx tsc --noEmit`
2. `go test ./internal/...`(后端无改动,回归确认)
3. `wails3 task darwin:build`:确认生成 `bin/Kubeconfig Manager.app`、Info.plist 内容正确、ad-hoc 签名通过
4. 最终目检(菜单栏/Dock 名称、搜索框、路径显示)请你运行 `wails3 task dev` 或 `open "bin/Kubeconfig Manager.app"` 确认