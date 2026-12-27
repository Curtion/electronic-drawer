# Windows 端采用固定名便携版与 v* GitHub Release 接入 MyGo 签名自更新

Windows 桌面端接入 `mygo.Updater` 自更新能力时，采用 `-skip-installer` 单文件便携分发，将可执行文件固定命名为 `electronic-drawer.exe`（`mygo.json` 设 `"name": "electronic-drawer"` 并通过 `windows.displayName` 保留中文显示名 `电子元件盒`），并使用 MyGo 默认 `v*` Tag 发布至 `Curtion/electronic-drawer` GitHub Release（默认 `deltas: 3` 增量补丁与 Ed25519 公钥固化在 `mygo.json`）。客户端直接复用 `mygo.Updater` 底层验签、增量补丁与原地替换能力，在应用内自绘顶部可收起更新横幅与「设置 → 关于」更新控件，并从 `releases/latest/download/update-windows-amd64.json` 检查正式版更新以避开 GitHub API 匿名限流。

## Considered Options

- **保留带空格的 `Electronic Drawer.exe` 或带版本号文件名**：带版本号文件名无法用于原地自更新（MyGo 更新归档内打包固定文件名，替换后会留下正在运行的旧文件并在 `App.Relaunch` 时拉起旧版）；去掉空格统一为 `electronic-drawer.exe` 也更利于分发、脚本调用与文件名校验。
- **改用 Windows NSIS 安装版（`mygo build` 默认安装器 + `install.ps1`）**：虽自带 `%LOCALAPPDATA%\Programs` 固定安装目录与卸载项，但引入安装器构建与维护成本；本应用体量小且面向个人自用，固定名便携版即可完整获得 `mygo.Updater` 的验签、增量补丁与原地替换。
- **跨平台构建与分发（Windows + macOS / Linux）**：当前主要使用与验证环境为 Windows，多平台矩阵会显著增加签名、公证与多端测试维护负担，后续有明确跨平台需求时再扩展。
- **直接接入 MyGo 官方 `plugins/updater` 独立更新窗口**：独立弹窗风格与本应用内建浅/深双主题切换及「设置 → 关于」集成体验割裂，且不易与数据库连接等应用内状态联动；基于 `mygo.Updater` 自绘紧凑横幅与「关于」控件可在统一视觉体系下完整复用底层更新引擎。

## Consequences

- `mygo.json` 固化 Ed25519 公钥（`updates.publicKey`）与仓库源（`updates.github`）；对应私钥仅存于离线备份与 GitHub Actions Secret `MYGO_UPDATER_PRIVATE_KEY` 中，首个带更新的正式版发布后不可丢失，否则存量客户端将无法自更新。
- 便携版运行期要求可执行文件保持为 `electronic-drawer.exe` 且位于可写目录（自更新会在同目录维护 `.mygo-files` 并在下次启动清理旧备份）；若用户重命名或目录不可写，应用须在检查与安装更新前拦截并明确提示。
- 建议将便携版单独放在可写文件夹内。MyGo 在窗口创建前就会处理回滚与旧备份，若可能清理其他程序的文件，启动时会提示将本程序单独移到新目录。仅有其他程序或旧版的清单时可正常使用，但会禁用更新。首次下载无需清单，升级后的清单只应列出本程序。
- 每个 `v*` GitHub Release 除便携版 `electronic-drawer.exe` 外，必须包含签名后的 `electronic-drawer-<version>-windows-amd64.tar.gz`、最多 3 个历史版本的 `*.delta` 增量补丁，以及校验无误后最后上传的 `update-windows-amd64.json`；正式版更新走 GitHub Release 的 latest 静态直链，预发布标签标记为 prerelease 且不覆盖 latest。
