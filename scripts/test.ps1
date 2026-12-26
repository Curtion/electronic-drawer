param(
    [string]$Run = "",
    [string[]]$Packages = @("./..."),
    [int]$Port = 15432,
    [string]$Image = "docker.io/library/postgres:18"
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

function Resolve-ContainerCli {
    foreach ($name in @("podman", "docker")) {
        $cmd = Get-Command $name -ErrorAction SilentlyContinue
        if (-not $cmd) { continue }
        & $name info *> $null
        if ($LASTEXITCODE -eq 0) { return $name }
    }
    throw "未找到可用的 podman 或 docker（请先启动对应服务）"
}

$cli = Resolve-ContainerCli
$container = "ed-test-pg-$PID"
$repoRoot = Split-Path -Parent $PSScriptRoot
$prevDsn = $env:ED_TEST_DSN
$started = $false

Push-Location $repoRoot
try {
    & $cli run -d --rm --name $container `
        -e POSTGRES_USER=postgres `
        -e POSTGRES_PASSWORD=postgres `
        -e POSTGRES_DB=postgres `
        -p "127.0.0.1:${Port}:5432" `
        $Image | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "启动临时 PostgreSQL 容器失败（端口 $Port 可能已被占用）"
    }
    $started = $true

    $ready = $false
    for ($i = 0; $i -lt 60; $i++) {
        & $cli exec $container pg_isready -h 127.0.0.1 -U postgres -d postgres *> $null
        if ($LASTEXITCODE -eq 0) {
            $ready = $true
            break
        }
        Start-Sleep -Milliseconds 500
    }
    if (-not $ready) {
        throw "临时 PostgreSQL 容器等待就绪超时"
    }

    try {
        $tcp = [System.Net.Sockets.TcpClient]::new("127.0.0.1", $Port)
        $tcp.Close()
    } catch {
        throw "容器已启动但无法连接 127.0.0.1:$Port（端口可能被占用或处于 Windows 动态保留段），请使用 -Port 指定其他端口"
    }

    $env:ED_TEST_DSN = "postgresql://postgres:postgres@127.0.0.1:${Port}/postgres?sslmode=disable"

    $testArgs = @("test")
    if ($Run -ne "") { $testArgs += @("-v", "-run", $Run) }
    $testArgs += $Packages

    & go @testArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    if ($Run -eq "") {
        & go vet ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        & go tool mygo vet .
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }
} finally {
    if ($null -eq $prevDsn) {
        Remove-Item Env:ED_TEST_DSN -ErrorAction SilentlyContinue
    } else {
        $env:ED_TEST_DSN = $prevDsn
    }
    if ($started) {
        & $cli rm -f $container *> $null
    }
    Pop-Location
}
