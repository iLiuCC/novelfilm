$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path

Write-Host "=== 启动 NovelFilm Studio 全链路小说改编影视工作台 ===" -ForegroundColor Yellow

$backendExe = Join-Path $root "backend\bin\novelfilm.exe"
if (-not (Test-Path $backendExe)) {
    Write-Host "未检测到预编译后端，正在编译 Go 后端..." -ForegroundColor Cyan
    Push-Location (Join-Path $root "backend")
    New-Item -ItemType Directory -Force -Path "bin" | Out-Null
    go build -buildvcs=false -ldflags="-s -w" -o "bin\novelfilm.exe" ./cmd/novelfilm
    Pop-Location
}

$env:NOVELFILM_ADDR = "127.0.0.1:8090"
$env:NOVELFILM_DATA_DIR = Join-Path $root "data"

$backendProc = Start-Process -FilePath $backendExe -WorkingDirectory (Join-Path $root "backend") -PassThru
Write-Host "后端 API 已启动: http://127.0.0.1:8090 (PID: $($backendProc.Id))" -ForegroundColor Green

try {
    Start-Sleep -Seconds 1
    Start-Process "http://127.0.0.1:5173"
    Write-Host "前端开发服务器启动中: http://127.0.0.1:5173 (按 Ctrl+C 停止全部服务)" -ForegroundColor Green
    Push-Location (Join-Path $root "frontend")
    npm run dev
}
finally {
    Pop-Location -ErrorAction SilentlyContinue
    if ($backendProc -and -not $backendProc.HasExited) {
        Write-Host "正在关闭 NovelFilm 后端服务..." -ForegroundColor Yellow
        Stop-Process -Id $backendProc.Id -Force
    }
}
