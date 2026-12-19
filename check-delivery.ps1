# Read-only audit of the two distribution formats and any ongoing endurance run.
[CmdletBinding()]
param(
    [string]$PackageDirectory = (Join-Path $PSScriptRoot 'dist'),
    [string]$SoakDirectory
)
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$manifest=Get-Content -Raw -LiteralPath (Join-Path $PackageDirectory 'WallpaperFlow.json') | ConvertFrom-Json
if($manifest.Product -ne 'WallpaperFlow' -or $manifest.Version -notmatch '^\d+\.\d+\.\d+(-beta\.\d+)?$'){throw 'Unexpected product or version'}
$version=$manifest.Version
if($manifest.File -ne "WallpaperFlow-$version-x64.msi"){throw 'Unexpected installer name'}
$pinned=Join-Path $PSScriptRoot "checks\$version\SHA256SUMS.txt"
if(Test-Path -LiteralPath $pinned -PathType Leaf){
    $remaining=@('PhotoRotator.exe','PhotoRotator.scr',$manifest.File,'WallpaperFlow.json','WallpaperFlow-portable.zip')
    foreach($line in (Get-Content -LiteralPath $pinned)){
        if($line -notmatch '^([a-f0-9]{64})  (.+)$' -or $Matches[2] -notin $remaining){throw 'Invalid release hash inventory'}
        $file=$Matches[2]
        $expected=$Matches[1]
        if((Get-FileHash -LiteralPath (Join-Path $PackageDirectory $file)).Hash -ne $expected){throw "Archived SHA-256 mismatch for $file"}
        $remaining=@($remaining | Where-Object {$_ -ne $file})
    }
    if($remaining.Count){throw 'Missing release hashes'}
}
$installer=Get-Item -LiteralPath (Join-Path $PackageDirectory $manifest.File)
if((Get-FileHash -LiteralPath $installer.FullName).Hash -ne $manifest.SHA256){throw 'Installer does not match release manifest'}
$program=Get-Item -LiteralPath (Join-Path $PackageDirectory 'PhotoRotator.exe')
$programHash=(Get-FileHash -LiteralPath $program.FullName).Hash
if($programHash -ne (Get-FileHash -LiteralPath (Join-Path $PackageDirectory 'PhotoRotator.scr')).Hash){throw 'EXE and SCR differ'}
$metadata=[Diagnostics.FileVersionInfo]::GetVersionInfo($program.FullName)
if($metadata.ProductName -ne '拾景 · WallpaperFlow' -or $metadata.ProductVersion -ne $version){throw 'Product resource mismatch'}
$archive=Get-Item -LiteralPath (Join-Path $PackageDirectory 'WallpaperFlow-portable.zip')
$zip=[IO.Compression.ZipFile]::OpenRead($archive.FullName)
try{
    $seen=@{}
    foreach($entry in $zip.Entries){
        $name=$entry.FullName
        if($seen.ContainsKey($name) -or $name -ne $entry.Name -or ($name -notin 'PhotoRotator.exe','PhotoRotator.scr','portable.flag' -and [IO.Path]::GetExtension($name) -notin '.md','.png')){throw "Unexpected portable entry $name"}
        $seen[$name]=$true
        if($name -eq 'portable.flag'){
            if($entry.Length -ne 0){throw 'Nonempty portable marker'}
            continue
        }
        $stream=$entry.Open()
        try{$hash=(Get-FileHash -InputStream $stream).Hash}finally{$stream.Dispose()}
        if($name -in 'PhotoRotator.exe','PhotoRotator.scr' -and $hash -ne $programHash){throw 'Portable binaries mismatch'}
    }
    foreach($name in 'PhotoRotator.exe','PhotoRotator.scr','portable.flag','README.md','jobs.md','media.md','catalog.md','TESTING.md','LICENSE.md'){
        if(!$seen.ContainsKey($name)){throw "Missing $name"}
    }
}finally{$zip.Dispose()}
[pscustomobject]@{
    Version=$version
    ArchivedHashesVerified=(Test-Path -LiteralPath $pinned -PathType Leaf)
    InstallerMiB=[Math]::Round($installer.Length/1MB,2)
    PortableMiB=[Math]::Round($archive.Length/1MB,2)
    ExecutableMiB=[Math]::Round($program.Length/1MB,2)
    InstallerSHA256=$manifest.SHA256
    ExecutableSHA256=$programHash
    PortableEntries=$seen.Count
}
if(!$SoakDirectory){
    $latest=Get-ChildItem -LiteralPath (Join-Path $PSScriptRoot 'checks') -Directory -Filter 'soak-*' | Sort-Object Name -Descending | Where-Object {
        $log=Join-Path $_.FullName 'TestReleaseResidence.log'
        if(Test-Path -LiteralPath $log){
            $first=Get-Content -LiteralPath $log -TotalCount 8 | Where-Object {$_ -match 'WFREPORT \{'} | Select-Object -First 1
            if($first){(($first -replace '^.*WFREPORT ','')|ConvertFrom-Json).version -eq $version}
        }
    } | Select-Object -First 1
    if(!$latest){[pscustomobject]@{Endurance='No matching run';Version=$version};return}
    $SoakDirectory=$latest.FullName
}
$summaryPath=Join-Path $SoakDirectory 'summary.json'
if(Test-Path -LiteralPath $summaryPath){
    $result=Get-Content -LiteralPath $summaryPath -Raw|ConvertFrom-Json
    $result | Select-Object codeVersion,completedSevenDays,observedSeconds,simulatedWallpaperWrites,sampledTargetsMet
    $residence=@($result.measurements|Where-Object kind -eq 'residence')
    if(!$result.completedSevenDays -or !$result.sampledTargetsMet -or $result.codeVersion -ne $version -or
        $result.observedSeconds -lt 604800 -or $residence.Count -ne 1 -or $residence[0].seconds -ne $result.observedSeconds -or
        $residence[0].version -ne $version -or $residence[0].rotations -lt [Math]::Floor($result.observedSeconds/310) -or
        $residence[0].writes -lt $residence[0].rotations -or $residence[0].writes -ne $result.simulatedWallpaperWrites -or
        $residence[0].cpuPercent -ge 0.5 -or $residence[0].peakSampleBytes -ge 80MB -or
        $result.firstInitializationMs -gt 2000 -or $result.repeatedInitializationMs -gt 2000){throw 'Long-duration gate did not pass'}
    return
}
$logPath=Join-Path $SoakDirectory 'TestReleaseResidence.log'
$last=Get-Content -LiteralPath $logPath -Tail 8 | Where-Object {$_ -match 'WFREPORT \{'} | Select-Object -Last 1
if(!$last){throw 'No endurance samples'}
$sample=($last -replace '^.*WFREPORT ','')|ConvertFrom-Json
if($sample.version -ne $version){throw 'Endurance run uses another product version'}
$sampleTime=([datetimeoffset]$sample.timestamp).ToLocalTime()
$age=([datetimeoffset]::Now-$sampleTime).TotalSeconds
if($age -gt 150 -or $age -lt -5){throw 'Stale or invalid endurance sample'}
# Match the actual test executable, output redirection and command line.
$handle=Get-CimInstance Win32_Process -Filter "Name='ReleaseCheck.test.exe'" | Where-Object {
    $_.CommandLine -match 'TestReleaseResidence' -and $_.CommandLine -match '605100s' -and
    $_.CreationDate -le (Get-Item -LiteralPath $logPath).CreationTime.AddSeconds(15) -and
    $_.CreationDate -ge (Get-Item -LiteralPath $logPath).CreationTime.AddSeconds(-15)
}
if(!$handle){throw 'Endurance test process not found, no final verification result'}
$process=Get-Process -Id $handle.ProcessId
[pscustomobject]@{
    Endurance='Running'
    PID=$process.Id
    Started=$process.StartTime
    LastLocalSample=$sampleTime.ToString('yyyy-MM-dd HH:mm:ss zzz')
    SampleAgeSeconds=[math]::Round($age,1)
    Rotations=$sample.rotations
    WorkingSetMiB=[math]::Round($process.WorkingSet64/1MB,2)
    Handles=$process.HandleCount
}
