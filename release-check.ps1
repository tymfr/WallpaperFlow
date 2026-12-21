# Optional release gates. All dynamic state lives in Go test temporary folders.
[CmdletBinding()]
param(
 [ValidateRange(3,604800)][int]$Seconds=60,
 [ValidateRange(2,10000)][int]$Pictures=12,
 [ValidateSet('10','11')][string]$RequireWindows,
 [ValidateRange(100,500)][int]$RequireScale,
 [switch]$Catalog,
 [switch]$Catalog500k,
 [switch]$CatalogMillion,
 [switch]$SevenDays,
 [switch]$EnforceTargets,
 [string]$ReportDir
)
$ErrorActionPreference='Stop'
if($SevenDays){$Seconds=604800}
if(!$ReportDir){$ReportDir=Join-Path $PSScriptRoot ('checks\'+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+[guid]::NewGuid().ToString('N').Substring(0,8))}
$ReportDir=$ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ReportDir)
if(Test-Path -LiteralPath $ReportDir){throw 'Use a new report directory for each run.'}
[void][IO.Directory]::CreateDirectory($ReportDir)
Write-Host "Validation output: $ReportDir"
$work=Join-Path ([IO.Path]::GetTempPath()) ('wf-check-'+[guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($work)
$old=@{}
$envValues=@{WF_REQUIRE_WINDOWS=$RequireWindows;WF_REQUIRE_SCALE=$null;WF_RELEASE_DURATION="$($Seconds)s";WF_RELEASE_PICTURES="$Pictures"}
if($RequireScale){$envValues.WF_REQUIRE_SCALE=$RequireScale.ToString()}
Push-Location -LiteralPath $PSScriptRoot
try{
 foreach($k in $envValues.Keys){
  $old[$k]=[Environment]::GetEnvironmentVariable($k,'Process')
  [Environment]::SetEnvironmentVariable($k,$envValues[$k],'Process')
 }
 $exe=Join-Path $work 'ReleaseCheck.test.exe'
 go vet -tags releasecheck ./internal/desktop
 if($LASTEXITCODE -ne 0){throw 'Release gate static checks failed'}
 go test -c -tags releasecheck -trimpath -ldflags '-s -w' -o $exe ./internal/desktop
 if($LASTEXITCODE -ne 0){throw 'Release gate compilation failed'}
 $cases=@('TestReleaseResidence')
 $expectedRecords=100000
 if($CatalogMillion){$cases=@('TestReleaseCatalogMillion')+$cases;$expectedRecords=1000000}
 elseif($Catalog500k){$cases=@('TestReleaseCatalog500k')+$cases;$expectedRecords=500000}
 elseif($Catalog){$cases=@('TestReleaseCatalogScale')+$cases}
 $results=@()
 foreach($caseName in $cases){
  $timeout=if($caseName -eq 'TestReleaseResidence'){$Seconds+300}else{300}
  $stdout=Join-Path $ReportDir "$caseName.log"
  $stderr=Join-Path $ReportDir "$caseName.stderr.log"
  $process=Start-Process -FilePath $exe -ArgumentList @("-test.run=^$caseName$","-test.timeout=$($timeout)s",'-test.v') -PassThru -WindowStyle Hidden -RedirectStandardOutput $stdout -RedirectStandardError $stderr
  Write-Host "Running $caseName, pid $($process.Id), output $stdout"
  $process.WaitForExit()
  if($process.ExitCode -ne 0){Get-Content -LiteralPath $stdout,$stderr -Tail 18;throw "$caseName failed"}
  if(!(Select-String -LiteralPath $stdout -Pattern "^--- PASS: $caseName " -Quiet)){throw "Missing pass marker for $caseName"}
  foreach($line in (Get-Content -LiteralPath $stdout)){
   if($line -match 'WFREPORT (.+)$'){$results+=($Matches[1] | ConvertFrom-Json)}
  }
 }
 $panel=$results | Where-Object kind -eq 'isolated-panel'
 $sample=$results | Where-Object kind -eq 'residence'
 $scale=$results | Where-Object kind -eq 'sqlite-memory-synthetic'
 if(!$sample -or !$panel -or $sample.seconds -lt $Seconds -or $sample.items -ne $Pictures -or $panel.items -ne $Pictures -or (($Catalog -or $Catalog500k -or $CatalogMillion) -and $scale.records -ne $expectedRecords) -or !$sample.dashboardSampleBytes){throw 'Incomplete measurements'}
 $summary=[ordered]@{
  scope="Isolated native test app, local temporary SQLite, two simulated monitors, $Pictures synthetic PNGs, no live wallpaper writes or global hooks"
  pictures=$Pictures
  codeVersion=$panel.version
  compiledTestSHA256=(Get-FileHash -LiteralPath $exe).Hash
  windows=$panel.system
  osBuild=$panel.build
  monitorScalePercent=$panel.monitorScale
  dpiVisibleToApp=$panel.windowDPI
  firstInitializationMs=$panel.coldMs
  repeatedInitializationMs=$panel.warmMs
  steadyCPUPercent=$sample.cpuPercent
  maxSampledWorkingSetMiB=[math]::Round(($sample.peakSampleBytes/1MB),2)
  observedSeconds=$sample.seconds
  simulatedWallpaperWrites=$sample.writes
  completedSevenDays=($sample.seconds -ge 604800)
  dashboardSampledWorkingSetMiB=[math]::Round(($sample.dashboardSampleBytes/1MB),2)
  targetLimits=[ordered]@{initializationMs=1000;idleCPUPercent=0.1;trayMiB=40;dashboardMiB=150}
  sampledTargetsMet=($panel.coldMs -le 1000 -and $panel.warmMs -le 1000 -and $sample.cpuPercent -le 0.1 -and $sample.peakSampleBytes -le 40MB -and $sample.dashboardSampleBytes -le 150MB)
  largeMetadataCatalog=$scale
  measurements=$results
 }
 $summary | ConvertTo-Json -Depth 9 | Set-Content -LiteralPath (Join-Path $ReportDir 'summary.json') -Encoding utf8
 [pscustomobject]$summary | Select-Object -Property * -ExcludeProperty measurements | Format-List
 if($EnforceTargets -and !$summary.sampledTargetsMet){throw 'Resource or startup targets missed'}
}finally{
 foreach($key in $old.Keys){[Environment]::SetEnvironmentVariable($key,$old[$key],'Process')}
 Pop-Location
 if((Split-Path -Parent $work) -eq [IO.Path]::GetTempPath().TrimEnd('\') -and (Split-Path -Leaf $work) -match '^wf-check-[a-f0-9]{32}$'){Remove-Item -LiteralPath $work -Recurse -Force}
}
