# 电子元件盒 · Electronic Drawer

用中文桌面界面管理元件盒、格子和元器件。应用基于 MyGo 原生 UI，使用 pgx 连接个人 PostgreSQL 数据库。

## 运行

安装 Go 1.27.5。在项目根目录执行以下命令，Go 会按 `go.mod` 下载 MyGo v1.0.0-beta.16 和其他依赖。

```powershell
go run .
```

**请使用全新的 PostgreSQL Schema。** 本版重新编排了初始迁移，不会自动转换旧版分类数据。如果已有旧版库存，请保留原库，另建空数据库或空 Schema 后再连接。

首次启动时粘贴完整的 PostgreSQL URL，或选择「分项填写」。未指定 `sslmode` 时默认采用 `verify-full`；如需连接未启用 TLS 的自建或内网数据库，可显式选择或填写 `disable`、`allow`、`prefer` 等标准 PostgreSQL SSL 模式（非本机回环地址使用允许明文的模式时，设置页会显示风险提示）。点击「测试连接」，通过后点击「保存并连接」。首次迁移需要在目标 Schema 中建表的权限。更换数据库时，从左下角「数据库设置」重新测试并保存。

连接信息含密码，以明文 JSON 存在当前用户配置目录的 `ElectronicDrawer/connection.json`，Windows 下位于 `%APPDATA%\ElectronicDrawer\connection.json`。请保护此文件。应用忽略 `DATABASE_URL` 和 pgx 支持的 `PG*` 连接变量。

连接同一数据库的设备可共享库存。在前台每 3 秒检查一次更新，切回窗口也会刷新。正在录入或核对格子时，元件盒页会等你返回列表后再刷新。编辑标签或确认删除时也会暂缓刷新，提交时若遇到数据变更，请按提示重新核对。

## AI 接入

桌面应用启动后自动监听 `http://127.0.0.1:17654`，退出时停止。打开侧栏「AI 接入」即可查看实际地址和运行状态，点击「复制 Skill」把接口说明交给能访问本机 HTTP 的工具。尚未连接数据库时也能访问该页和 `GET /api/health`，其他数据接口会返回 `503`。

如遇端口冲突，请在该页输入可用端口（1 到 65535）并点击「保存端口」。新地址立即生效，保存在同一配置目录下的 `preferences.json`。改动后请重新复制 Skill。

本地接口支持建盒、整理标签、维护元器件目录、单格放置和移动、按坐标批量入盒。请先核对 AI 的入库预览，再用 `dry_run: true` 演练。批量填写默认拒绝覆盖已占格子，任一项失败时整批回滚。删除元件盒和彻底删除元器件请在桌面端手动确认。完整请求示例见「AI 接入」页。

本机 HTTP 写入成功后会立即通知当前库存页刷新，正在编辑时保留草稿，退出编辑后补刷。其他设备写入仍按前台轮询同步。

**仅在受信任的个人电脑上使用。** 服务只绑定 IPv4 回环地址，并检查 Host 和 Origin。接口免令牌，能访问本机端口的其他程序也能读写库存。请勿通过代理或端口转发对外开放。

## 录入与检索

- 元器件至少填写「型号 / 名称」或「主值」中的一项。可以添加多个标签和任意键值对扩展参数，主值会按单位自动识别。无法识别的写法仍保留原文。
- 全局搜索用空格分隔多个关键词。例如输入 `电容 0603 0.1uF` 可以找到带「电容」标签、封装为 `0603`、主值为 `100nF` 的元器件。点击结果中的位置可跳到元件盒并高亮对应格子。
- 多选标签要求全部匹配。封装和扩展参数的选项随所选标签更新，同一项多选时任一值匹配即可，不同项需要同时满足。默认只查看在盒元器件，勾选「包含 0 格未入盒」可查完整目录。
- 当前结果中的可比主值量纲一致时，会自动启用主值区间和排序。也可以手动选择量纲。区间包括上下限，按主值排序时其他量纲和不可比的值排在末尾。

## 构建 Windows 桌面程序

```powershell
go tool mygo vet .
go tool mygo build -skip-installer
```

可执行文件位于 `build/windows-amd64/Electronic Drawer.exe`。

## 测试

设置仅供测试的 `ED_TEST_DSN`，指向允许建 Schema 的**专用测试库**。每次测试使用独立 Schema，结束时自动清理。省略此变量会跳过需要 PostgreSQL 的用例。

已有测试库时，给变量赋完整 PostgreSQL URL，执行 `go test -count=1 ./...`。也可以在 PowerShell 用 Podman 启动临时数据库。

```powershell
$password = [guid]::NewGuid().ToString("N")
$container = podman run --rm -d -p 127.0.0.1:55432:5432 -e "POSTGRES_PASSWORD=$password" postgres:18
if ($LASTEXITCODE -ne 0) { throw "PostgreSQL 启动失败" }
try {
    for ($i = 0; $i -lt 30; $i++) {
        podman exec $container pg_isready -q -h 127.0.0.1 -U postgres
        if ($LASTEXITCODE -eq 0) { break }
        Start-Sleep -Seconds 1
    }
    $env:ED_TEST_DSN = "postgres://postgres:$password@127.0.0.1:55432/postgres?sslmode=disable"
    go test -count=1 ./...
} finally {
    Remove-Item Env:ED_TEST_DSN -ErrorAction SilentlyContinue
    podman stop $container
}
```

迁移脚本位于 `internal/drawer/migrations/`，按文件名顺序在事务中应用。新增版本请创建下一个三位数编号的 SQL 文件，已执行的文件不会重新应用。
