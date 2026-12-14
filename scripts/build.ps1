$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot

try {
    Write-Host "[1/4] 运行静态检查 (go vet)..." -ForegroundColor Cyan
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet 失败" }

    Write-Host "[2/4] 运行单元测试 (go test -count=1)..." -ForegroundColor Cyan
    go test -v -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw "go test 失败" }

    $sysoPath = "cmd\memoryguard\rsrc_windows_amd64.syso"
    if (Get-Command windres -ErrorAction SilentlyContinue) {
        Write-Host "[3/4] 嵌入 Windows 清单资源 (app.manifest)..." -ForegroundColor Cyan
        windres -F pe-x86-64 -i "cmd\memoryguard\resource.rc" -o $sysoPath --include-dir="cmd\memoryguard"
        if ($LASTEXITCODE -ne 0) { throw "windres 编译资源失败" }
    } else {
        Write-Host "[3/4] 未检测到 windres，跳过资源嵌入（高 DPI 已在代码入口启用）..." -ForegroundColor Yellow
    }

    Write-Host "[4/4] 构建单文件 GUI 程序 dist\MemoryGuard.exe..." -ForegroundColor Cyan
    New-Item -ItemType Directory -Force -Path "dist" | Out-Null

    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"

    go build -trimpath -ldflags="-H=windowsgui -s -w" -o "dist\MemoryGuard.exe" ./cmd/memoryguard
    if ($LASTEXITCODE -ne 0) { throw "go build 失败" }

    $info = Get-Item "dist\MemoryGuard.exe"
    Write-Host ("构建完成: {0} ({1:N2} MB)" -f $info.FullName, ($info.Length / 1MB)) -ForegroundColor Green
}
finally {
    Pop-Location
}
