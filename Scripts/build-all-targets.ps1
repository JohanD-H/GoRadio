param(
    [string]$Version = ""
)

$ErrorActionPreference = "Stop"

# Auto-detect version from git tag/commit if -Version is not passed
if (-not $Version) {
    $gitVer = git describe --tags --always --dirty 2>$null
    $Version = if ($LASTEXITCODE -eq 0 -and $gitVer) { $gitVer.Trim() } else { "dev" }
}

$targets = @(
    @{ OS = "windows"; Arch = "amd64"; Arm = "";  Out = "goradio-windows-amd64.exe" },
    @{ OS = "linux";   Arch = "amd64"; Arm = "";  Out = "goradio-linux-amd64" },
    @{ OS = "linux";   Arch = "arm64"; Arm = "";  Out = "goradio-linux-arm64" },
    @{ OS = "linux";   Arch = "arm";   Arm = "7"; Out = "goradio-linux-armv7" },
    @{ OS = "darwin";  Arch = "amd64"; Arm = "";  Out = "goradio-macos-amd64" },
    @{ OS = "darwin";  Arch = "arm64"; Arm = "";  Out = "goradio-macos-arm64" }
)

# Clean and recreate dist directory so old builds don't pollute checksums.txt
if (Test-Path "dist") { Remove-Item -Recurse -Force "dist" }
New-Item -ItemType Directory -Force -Path "dist" | Out-Null

$env:CGO_ENABLED=0

Write-Host "Verifying web/app.js..." -ForegroundColor Yellow
node --check web/app.js
if ($LASTEXITCODE -ne 0) {
    Write-Error "web/app.js syntax check failed! Build aborted."
    exit $LASTEXITCODE
}

Write-Host "Scanning source code for suspicious constructs/bugs..." -ForegroundColor Yellow
foreach ($os in @("windows", "linux", "darwin")) {
    $env:GOOS = $os
    go vet ./...
    $vetCode = $LASTEXITCODE
    Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
    if ($vetCode -ne 0) {
        Write-Error "go vet failed for GOOS=$os! Build aborted."
        exit $vetCode
    }
}

Write-Host "Running tests..." -ForegroundColor Yellow
go test ./...
if ($LASTEXITCODE -ne 0) {
    Write-Error "GoRadio tests failed! Build aborted."
    exit $LASTEXITCODE
}

Write-Host "Building GoRadio ($Version)..." -ForegroundColor Yellow

$ldflags = "-s -w -X main.version=$Version"
$checksumLines = @()

foreach ($t in $targets) {
    Write-Host "  -> $($t.Out)" -ForegroundColor Cyan
    $outPath = "dist/$($t.Out)"

    & {
        $env:CGO_ENABLED = "0"
        $env:GOOS        = $t.OS
        $env:GOARCH      = $t.Arch
        if ($t.Arm) { $env:GOARM = $t.Arm }

        go build -trimpath -ldflags="$ldflags" -o $outPath .
    }

    if ($LASTEXITCODE -ne 0) {
        Write-Error "Failed to build $($t.Out)"
        exit $LASTEXITCODE
    }

    # Compute lowercase SHA256 hash in standard sha256sum format
    $hash = (Get-FileHash -Path $outPath -Algorithm SHA256).Hash.ToLower()
    $checksumLines += "$hash  $($t.Out)"
}

# Write UTF-8 without BOM so Linux/macOS 'sha256sum -c checksums.txt' works cleanly
[System.IO.File]::WriteAllLines("$PWD/dist/checksums.txt", $checksumLines)

Write-Host "`nBuild complete! Output in ./dist (Version: $Version):" -ForegroundColor Green
Get-ChildItem "dist" | Format-Table Name, @{Name="Size (MB)"; Expression={[math]::Round($_.Length / 1MB, 2)}} -AutoSize

Remove-Item Env:\CGO_ENABLED, Env:\GOOS, Env:\GOARCH, Env:\GOARM -ErrorAction SilentlyContinue