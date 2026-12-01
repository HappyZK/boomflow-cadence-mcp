# PowerShell helper: builds boomflow-cadence-mcp.exe (if building from source) and runs `install`.
param(
    [switch]$SystemCapture
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
$BinPath = Join-Path $RepoRoot "bin\boomflow-cadence-mcp.exe"

if (-not (Test-Path $BinPath)) {
    Write-Host "Building boomflow-cadence-mcp.exe from source..."
    New-Item -ItemType Directory -Force -Path (Join-Path $RepoRoot "bin") | Out-Null
    Push-Location $RepoRoot
    try {
        go build -trimpath -ldflags "-s -w" -o $BinPath ./cmd/boomflow-cadence-mcp
    } finally {
        Pop-Location
    }
}

$installArgs = @("install")
if ($SystemCapture) {
    $installArgs += "--system"
}
& $BinPath @installArgs
