$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath $PSScriptRoot
try {
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw 'Tests failed' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
    go build -trimpath -ldflags '-H=windowsgui -s -w' -o PhotoRotator.exe ./cmd/wallpaperflow
    if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
    go run ./cmd/icon .\PhotoRotator.exe
    if ($LASTEXITCODE -ne 0) { throw 'Icon embedding failed' }
    if ((Get-Content -LiteralPath .\internal\desktop\release_windows.go -Raw) -notmatch 'const productVersion = "([^"]+)"') { throw 'Missing version' }
    go run ./cmd/setup/version .\PhotoRotator.exe $Matches[1]
    if ($LASTEXITCODE -ne 0) { throw 'Version or icon validation failed' }
    Copy-Item -LiteralPath .\PhotoRotator.exe -Destination .\PhotoRotator.scr -Force
} finally {
    Pop-Location
}
