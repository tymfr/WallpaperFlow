# Developer-side builder. Only the allowlisted test inputs enter this archive.
[CmdletBinding()]
param(
 [Parameter(Mandatory)][ValidatePattern('^\d+\.\d+\.\d+(-beta\.\d+)?$')][string]$PreviousVersion,
 [Parameter(Mandatory)][string]$Output
)
$ErrorActionPreference='Stop'
$root=(Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\..')).Path
$archive=$ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Output)
if([IO.Path]::GetExtension($archive) -ne '.zip' -or (Test-Path -LiteralPath $archive)){throw 'Specify a new .zip path'}
$work=Join-Path ([IO.Path]::GetTempPath()) ('wf-kit-'+[guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($work)
Push-Location -LiteralPath $root
try{
 $version=(Get-Content -LiteralPath 'dist\WallpaperFlow.json' -Encoding UTF8 -Raw|ConvertFrom-Json).Version
 if($version -notmatch '^\d+\.\d+\.\d+(-beta\.\d+)?$' -or $PreviousVersion -eq $version){throw 'Invalid release pair'}
 function Copy-Input([string]$name,[string]$source=$name){
  $out=Join-Path $work $name
  [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($out))
  if($name.EndsWith('.ps1')){
   # UTF-8 BOM is required by Windows PowerShell 5.1 for Chinese literals.
   [IO.File]::WriteAllText($out,[IO.File]::ReadAllText((Join-Path $root $source)),[Text.UTF8Encoding]::new($true))
  }else{Copy-Item -LiteralPath $source -Destination $out}
 }
 foreach($v in $version,$PreviousVersion){
  $dir=if($v -eq $version){'dist'}else{"dist\$v"}
  $inventory="checks\$v\SHA256SUMS.txt"
  Copy-Input $inventory
  $items=Get-Content -LiteralPath $inventory
  $files=@('WallpaperFlow.json','PhotoRotator.exe','PhotoRotator.scr',"WallpaperFlow-$v-x64.msi")
  if($v -eq $version){$files+='WallpaperFlow-portable.zip'}
  foreach($leaf in $files){
   $name="$dir\$leaf"
   Copy-Input $name
   $hash=(Get-FileHash -LiteralPath (Join-Path $work $name)).Hash
   if("$hash  $leaf" -notin $items){throw "Release mismatch: $name"}
  }
 }
 Copy-Input 'cmd\setup\test-lifecycle.ps1'
 Copy-Input 'testdata\media\bars.mp4'
 Copy-Input 'testdata\media\bars.webm'
 Copy-Input 'Verify.ps1' 'cmd\qa\Verify.ps1'
 Copy-Input 'README.md' 'cmd\qa\README.md'
 go test -c -tags 'releasecheck,recoverycheck,packaged' -trimpath -ldflags '-s -w' -o (Join-Path $work 'Checks.exe') ./internal/desktop
 if($LASTEXITCODE -ne 0){throw 'Cannot compile test harness'}
 $files=Get-ChildItem -LiteralPath $work -File -Recurse|ForEach-Object {
  [ordered]@{name=$_.FullName.Substring($work.Length+1);hash=(Get-FileHash -LiteralPath $_.FullName).Hash}
 }
 [ordered]@{version=$version;previous=$PreviousVersion;files=@($files)}|ConvertTo-Json -Depth 4|Set-Content -LiteralPath (Join-Path $work 'kit.json') -Encoding UTF8
 Add-Type -AssemblyName System.IO.Compression.FileSystem
 [IO.Compression.ZipFile]::CreateFromDirectory($work,$archive)
 Get-FileHash -LiteralPath $archive
}finally{
 Pop-Location
 $actual=(Resolve-Path -LiteralPath $work).Path
 if([IO.Path]::GetDirectoryName($actual) -eq [IO.Path]::GetTempPath().TrimEnd('\') -and [IO.Path]::GetFileName($actual) -match '^wf-kit-[a-f0-9]{32}$'){
  Remove-Item -LiteralPath $actual -Recurse -Force
 }
}
