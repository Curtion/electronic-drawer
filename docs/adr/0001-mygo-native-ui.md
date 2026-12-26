# 使用 MyGo 纯 Go 原生 UI 构建桌面界面

桌面客户端采用 MyGo 的 `native` 模板（纯 Go `package ui` 渲染），而非 `web`（WebView + TypeScript/Vite）模板，实现前需将本机与项目依赖升级至最新 MyGo 版本。

## Considered Options

- **MyGo `web` 模板（WebView2 + Vite/TypeScript）**：Web 布局与样式生态成熟，但引入前后端双语言工具链、IPC 绑定生成与 WebView 运行时。
- **MyGo `native` 模板（选用）**：单一 Go 技术栈、零前端构建与 WebView 依赖，原生支持 `ui.Grid`、`ui.Table`、`ui.ScrollView`、弹窗与响应式信号，满足本应用网格定位与多维筛选需求。

## Consequences

- 所有界面布局、组件样式与交互均以 Go `package ui` 实现，后续若改为 Web 前端相当于重写整个界面层。
- 项目初始化前需确认并升级 MyGo CLI 及 Go 工具链版本以匹配最新 `mygo` 发布要求。
