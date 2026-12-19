param(
    [switch]$Full,
    [switch]$Hotkeys,
    [switch]$Capture,
    [switch]$Shuffle
)
$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath $PSScriptRoot
$variables = @{
    PHOTO_ROTATOR_CHECK = $Full
    PHOTO_ROTATOR_CHECK_ICONS = $Full
    PHOTO_ROTATOR_CATALOG_FULL = $Full
    PHOTO_ROTATOR_CHECK_KEYS = $Hotkeys
    PHOTO_ROTATOR_CAPTURE = $Capture
}
$previous = @{}
try {
    foreach ($item in $variables.GetEnumerator()) {
        $previous[$item.Key] = [Environment]::GetEnvironmentVariable($item.Key,'Process')
        $value = if ($item.Value) {'1'} else {$null}
        [Environment]::SetEnvironmentVariable($item.Key,$value,'Process')
    }
    if ($Full -and !(Test-Path -LiteralPath .\PhotoRotator.exe)) { throw 'Build PhotoRotator.exe first.' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
    $timeout = if ($Full) {'90m'} else {'8m'}
    $options = @('test','-count=1','-v',"-timeout=$timeout",'-cover')
    if ($Shuffle) { $options += '-shuffle=on' }
    & go @options ./...
    if ($LASTEXITCODE -ne 0) { throw 'Tests failed' }
} finally {
    foreach ($item in $previous.GetEnumerator()) {
        [Environment]::SetEnvironmentVariable($item.Key,$item.Value,'Process')
    }
    Pop-Location
}
