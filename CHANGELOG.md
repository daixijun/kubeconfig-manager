# 更新日志

本文件的格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，
版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

每个 `## <版本号>` 章节就是该版本的应用内 Release Notes（Markdown 渲染），
**发布前必须为 `mygo.json` 中的 `version` 补上对应章节**，否则构建失败。

## 0.3.0

### 新增

- 在线更新：启动后及每天在后台检查新版本，有更新时弹出窗口展示 Release Notes，安装完成后可一键重启应用。
- 应用菜单（「Kubeconfig Manager」菜单）与托盘菜单新增「检查更新…」。

### 变更

- 迁移到 MyGo 1.0，界面与交互优化。
