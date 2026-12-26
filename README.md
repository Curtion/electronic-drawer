# 电子元件盒 · Electronic Drawer

用中文桌面界面管理元件盒、格子和元器件。应用基于 MyGo 原生 UI，使用 pgx 连接个人 PostgreSQL 数据库。

## 运行

安装 Go 1.27.5。在项目根目录执行以下命令，Go 会按 `go.mod` 下载 MyGo v1.0.0-beta.16 和其他依赖。

```powershell
go run .
```

首次启动时粘贴完整的 PostgreSQL URL，或选择「分项填写」。未指定 `sslmode` 时默认采用 `verify-full`；如需连接未启用 TLS 的自建或内网数据库，可显式选择或填写 `disable`、`allow`、`prefer` 等标准 PostgreSQL SSL 模式（非本机回环地址使用允许明文的模式时，设置页会显示风险提示）。点击「测试连接」，通过后点击「保存并连接」。首次迁移需要在目标 Schema 中建表的权限。更换数据库时，从左下角「数据库设置」重新测试并保存。

连接信息含密码，以明文 JSON 存在当前用户配置目录的 `ElectronicDrawer/connection.json`，Windows 下位于 `%APPDATA%\ElectronicDrawer\connection.json`。请保护此文件。应用忽略 `DATABASE_URL` 和 pgx 支持的 `PG*` 连接变量。

连接同一数据库的设备可共享库存。在前台每 3 秒检查一次更新，切回窗口也会刷新。正在录入或核对格子时，元件盒页会等你返回列表后再刷新。编辑分类或确认删除时也会暂缓刷新，提交时若遇到数据变更，请按提示重新核对。

调整分类默认量纲会按原文重新解析本分类的主值，保留显式单位。移除扩展参数后，历史值仍保存在原元器件中，不再用于显示和检索。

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
