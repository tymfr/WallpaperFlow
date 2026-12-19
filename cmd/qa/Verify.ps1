# Runs from an extracted kit using 64-bit Windows PowerShell 5.1 or PowerShell 7.
[CmdletBinding()]
param(
 [ValidateSet('10','11')][string]$RequireWindows,
 [ValidateRange(100,500)][int]$RequireScale,
 [ValidateRange(1,64)][int]$RequireScreens,
 [ValidateRange(3,604800)][int]$Seconds=60,
 [switch]$InstallIsolated
)
$ErrorActionPreference='Stop'
if(![Environment]::Is64BitProcess){throw 'Start 64-bit PowerShell'}
$kit=Get-Content -LiteralPath (Join-Path $PSScriptRoot 'kit.json') -Encoding UTF8 -Raw|ConvertFrom-Json
foreach($v in $kit.version,$kit.previous){if($v -notmatch '^\d+\.\d+\.\d+(-beta\.\d+)?$'){throw 'Invalid kit version'}}
$expected=@('Checks.exe','Verify.ps1','README.md','cmd\setup\test-lifecycle.ps1','testdata\media\bars.mp4','testdata\media\bars.webm','dist\WallpaperFlow-portable.zip')
foreach($v in $kit.version,$kit.previous){
 $dir=if($v -eq $kit.version){'dist'}else{"dist\$v"}
 $expected+="checks\$v\SHA256SUMS.txt"
 foreach($leaf in 'WallpaperFlow.json','PhotoRotator.exe','PhotoRotator.scr',"WallpaperFlow-$v-x64.msi"){$expected+="$dir\$leaf"}
}
if(Compare-Object $expected @($kit.files.name)){throw 'Incomplete kit inventory'}
foreach($item in $kit.files){
 if((Get-FileHash -LiteralPath (Join-Path $PSScriptRoot $item.name)).Hash -ne $item.hash){throw "Kit hash mismatch: $($item.name)"}
}
$report=Join-Path $PSScriptRoot ('checks\run-'+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+[guid]::NewGuid().ToString('N').Substring(0,8))
[void][IO.Directory]::CreateDirectory($report)
Write-Host "Report: $report"
$results=[ordered]@{
 version=$kit.version; previous=$kit.previous; powershell=$PSVersionTable.PSVersion.ToString()
 scope='Hidden native windows and temporary test images. Wallpaper output simulated except for EXE and SCR preview hosts.'
 passed=$false; tests=@(); displays=@(); measurements=@(); installer='not run'
}
function Invoke-KitTest([string]$name){
 $log=Join-Path $report "$name.log"
 $stderr=Join-Path $report "$name.stderr.log"
 Write-Host "Running $name"
 $p=Start-Process -FilePath (Join-Path $PSScriptRoot 'Checks.exe') -WorkingDirectory $PSScriptRoot -ArgumentList @("-test.run=^$name$","-test.timeout=$($Seconds+180)s",'-test.v') -PassThru -WindowStyle Hidden -RedirectStandardOutput $log -RedirectStandardError $stderr
 $p.WaitForExit()
 $lines=Get-Content -LiteralPath $log -Encoding UTF8
 if($p.ExitCode -ne 0 -or !($lines -match "^--- PASS: $name ") -or ($lines -match '--- SKIP:')){throw "$name failed or skipped. See $log"}
 $results.tests+=$name
 foreach($line in $lines){
  if($line -match 'WFREPORT (.+)$'){
   $sample=$Matches[1]|ConvertFrom-Json
   if($sample.version -ne $kit.version){throw 'Wrong harness build'}
   $results.measurements+=$sample
  }
  if($line -match 'physical screen (\d+): (\d+)x(\d+), Windows scale (\d+)%, DPI visible to app (\d+)'){
   $results.displays+=[pscustomobject]@{index=[int]$Matches[1];width=[int]$Matches[2];height=[int]$Matches[3];scale=[int]$Matches[4];dpi=[int]$Matches[5]}
  }
 }
}
$old=@{}
try{
 foreach($key in 'WF_REQUIRE_WINDOWS','WF_REQUIRE_SCALE','WF_RELEASE_DURATION','WF_RELEASE_PICTURES','WF_RELEASE_STAGE','WF_STARTUP_FIXTURE','WF_FIXTURE_CRASH_PHASE','PHOTO_ROTATOR_CAPTURE'){
  $old[$key]=[Environment]::GetEnvironmentVariable($key,'Process')
  [Environment]::SetEnvironmentVariable($key,$null,'Process')
 }
 $env:WF_REQUIRE_WINDOWS=$RequireWindows
 $env:WF_RELEASE_DURATION="$($Seconds)s"
 Invoke-KitTest TestReleaseDisplayLayout
 if(!$results.displays.Count -or ($RequireScreens -and $results.displays.Count -ne $RequireScreens)){throw 'Unexpected display count'}
 if($RequireScale -and $RequireScale -notin $results.displays.scale){throw 'No display at requested scale'}
 foreach($case in 'TestPackagedBinary','TestPackagedPreview','TestPackagedUpdatePair','TestReleaseProcessStartup','TestCurationProcessRecovery','TestProfileImportWithLockedSettings','TestMediaRealDecoding','TestMediaPlaybackLoop','TestMediaOffscreenHost','TestReleaseResidence'){
  Invoke-KitTest $case
 }
 $sample=$results.measurements|Where-Object kind -eq 'residence'
 $panel=$results.measurements|Where-Object kind -eq 'isolated-panel'
 if(!$sample -or !$panel -or $sample.seconds -lt $Seconds -or $sample.items -ne 12 -or $sample.samples -lt 1){throw 'Incomplete measurements'}
 if($panel.coldMs -gt 2000 -or $panel.warmMs -gt 2000 -or $sample.cpuPercent -ge 0.5 -or $sample.peakSampleBytes -ge 80MB){throw 'Resource target missed'}
 $msiLog=Join-Path $report 'installer.log'
 & (Join-Path $PSScriptRoot 'cmd\setup\test-lifecycle.ps1') -PreviousVersion $kit.previous -InstallIsolated:$InstallIsolated | Set-Content -LiteralPath $msiLog -Encoding UTF8
 $marker=if($InstallIsolated){'All test product codes absent. Test registry subtree removed.'}else{'Preflight only. No product installed.'}
 $lines=Get-Content -LiteralPath $msiLog -Encoding UTF8
 if('PASS' -notin $lines -or $marker -notin $lines){throw 'Incomplete installer checks'}
 $results.installer=if($InstallIsolated){'isolated lifecycle'}else{'preflight only'}
 $results.passed=$true
 Write-Host "Passed $($results.tests.Count) test groups and installer $($results.installer)"
}catch{
 $results.failure=$_.Exception.Message
 throw
}finally{
 foreach($key in $old.Keys){[Environment]::SetEnvironmentVariable($key,$old[$key],'Process')}
 $results|ConvertTo-Json -Depth 8|Set-Content -LiteralPath (Join-Path $report 'summary.json') -Encoding UTF8
}
