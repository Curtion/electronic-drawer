# 03: 固定名便携版打包配置与 GitHub Actions 测试及签名发布流水线

**What to build:** 按 ADR-0007 完成 Windows `amd64` 固定名便携版 `electronic-drawer.exe` 的打包配置与仓库 Ed25519 公钥固化，并补齐 GitHub Actions 自动化测试 CI 与 `v*` 标签签名发布工作流，打通从推送代码/标签、自动全量测试、签名打包与增量补丁生成到草稿上传校验后正式发布 GitHub Release 的完整分发闭环。

**Blocked by:** None (can start immediately)

**Status:** resolved

- [x] 更新应用打包配置：设应用名称为 `electronic-drawer`（固定产出 `electronic-drawer.exe`）、保留应用标识 `com.curtion.electronicdrawer` 与图标配置、设置 Windows 显示名为「电子元件盒」、配置 `updates.github` 为 `Curtion/electronic-drawer` 并写入仓库专属 Ed25519 公钥 `K+F0g89FxB7DXUH1vRzgCIrVwN7mG3/rPxbHFSGYbvc=`，同时移除静态 `version` 字段与模板残留的移动端平台配置
- [x] 新增自动化测试工作流（在推送 `main`、Pull Request 以及被发布工作流复用时触发）：在 `ubuntu-latest` 启动 `postgres:18` 服务并使用 `go.mod` 对应的 Go 版本运行完整 `go test ./...`、`go vet ./...` 与 `go tool mygo vet .`
- [x] 新增 `v*` 语义化标签发布工作流（支持推送 `v*` 标签与 `workflow_dispatch` 指定既有标签触发）：校验语义化标签格式、区分正式版与预发布版（`vX.Y.Z-<pre>` 标为 prerelease 且不覆盖 latest）并锁定标签指向提交；前置依赖测试工作流全部通过
- [x] 发布工作流的 Windows 构建作业在 `windows-latest` 上校验 `MYGO_UPDATER_PRIVATE_KEY` 机密非空后执行 `go tool mygo build -platform windows/amd64 -skip-installer -version <version>`（透传 `GH_TOKEN` 供生成最多 3 个历史版本的增量补丁），并校验 `electronic-drawer.exe`、`electronic-drawer-<version>-windows-amd64.tar.gz`、`update-windows-amd64.json` 与全部 `*.delta` 产物非空且与清单版本号、归档 URL、非空签名及增量列表完全一致
- [x] 发布作业以草稿方式创建或复用对应 Tag 的 GitHub Release，先上传便携 `.exe`、完整 `.tar.gz` 与全部 `.delta`，最后上传 `update-windows-amd64.json`；校验远端全部资产已成功上传且非空后取消草稿正式发布（预发布版本带 `--prerelease --latest=false`）
- [x] 本地验证 `go tool mygo vet .` 与 `go tool mygo build -platform windows/amd64 -skip-installer` 顺利通过并产出固定名称的 `electronic-drawer.exe`（且清理测试构建产物不污染工作树），仓库完整测试脚本保持通过

## Comments

`aa618af` 固定 Windows 便携版文件名与更新公钥，加入[测试工作流](../../../.github/workflows/test.yml)和[签名发布工作流](../../../.github/workflows/release.yml)。`ba2eb14` 修复复用草稿时旧补丁残留的问题。

`pwsh -File scripts/test.ps1`、`actionlint`、临时密钥签名构建、63 个 CI 脚本离线模拟场景及 26 项草稿复用回归均通过。[最终构建](../spec.md#comments)确认固定产物名为 `electronic-drawer.exe`。未使用正式私钥，未在线运行 GitHub Actions 或发布 Release。
