[CmdletBinding()]
param(
 [string]$CertificateThumbprint,
 [uri]$TimestampServer,
 [uri]$FeedURL,
 [switch]$ValidateOnly,
 [switch]$RequireSignature,
 [string]$DeltaFrom,
 [string]$Notes='FTP 和 SFTP 默认跳过同路径同大小文件。等大改图请开启完整校验。同步记录区分校验和传输。'
)
$ErrorActionPreference='Stop'
Push-Location -LiteralPath $PSScriptRoot
$stage=Join-Path ([IO.Path]::GetTempPath()) ('wf-release-'+[guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($stage)
try {
 $source=Get-Content -LiteralPath .\internal\desktop\release_windows.go -Raw
 if ($source -notmatch 'const productVersion = "([0-9]+\.[0-9]+\.[0-9]+(?:-beta\.[0-9]+)?)"'){throw 'Set a valid productVersion in release_windows.go'}
 $version=$Matches[1]
 if ([Text.Encoding]::UTF8.GetByteCount($Notes) -gt 160) {throw 'Notes too long'}
 if($RequireSignature -and (!$CertificateThumbprint -or !$TimestampServer)){throw 'Signed release requires a trusted certificate and timestamp URL'}
 $cert=$null
 if ($CertificateThumbprint) {
  if($CertificateThumbprint -notmatch '^[0-9a-f]{40}$'){throw 'Invalid certificate thumbprint'}
  $cert=Get-ChildItem Cert:\CurrentUser\My,Cert:\LocalMachine\My -CodeSigningCert |
   Where-Object { $_.Thumbprint -eq $CertificateThumbprint -and $_.HasPrivateKey } | Select-Object -First 1
  if(!$cert -or $cert.NotAfter -le (Get-Date) -or $cert.NotBefore -gt (Get-Date)){throw 'A valid code signing key is required'}
 }
 $linkOptions='-H=windowsgui -s -w'
 if($cert){$linkOptions+=' -X photo-rotator/internal/release.signerSHA256='+$cert.GetCertHashString([Security.Cryptography.HashAlgorithmName]::SHA256)}
 if ($FeedURL) {throw 'Custom feeds are disabled. Use the approved release channel or a local manifest.'}
 function Set-ReleaseSignature([string]$Path) {
  if (!$cert){return}
  $sign=@{FilePath=$Path;Certificate=$cert;HashAlgorithm='SHA256'}
  if($TimestampServer){$sign.TimestampServer=$TimestampServer.AbsoluteUri}
  $s=Set-AuthenticodeSignature @sign
  if($s.Status -ne 'Valid'){throw "Code signing failed $($s.StatusMessage)"}
 }
 & .\privacy-check.ps1 -SelfTest
 go vet ./...
 if($LASTEXITCODE -ne 0){throw 'Static validation failed'}
 go test -count=1 -timeout 8m ./...
 if($LASTEXITCODE -ne 0){throw 'Tests failed'}
 $exe=Join-Path $stage 'PhotoRotator.exe'
 go build -buildvcs=false -trimpath -ldflags $linkOptions -o $exe ./cmd/wallpaperflow
 if($LASTEXITCODE -ne 0){throw 'Compile failed'}
 go run ./cmd/icon $exe
 if($LASTEXITCODE -ne 0){throw 'Resource update failed'}
 go run ./cmd/setup/version $exe $version
 if($LASTEXITCODE -ne 0){throw 'Version update failed'}
 $metadata=[Diagnostics.FileVersionInfo]::GetVersionInfo($exe)
 if ($metadata.ProductVersion -ne $version -or $metadata.FileVersion -ne $version -or $metadata.ProductName -ne '拾景 · WallpaperFlow' -or $metadata.FileDescription -ne $metadata.ProductName) {throw 'Product metadata mismatch'}
 Set-ReleaseSignature $exe
 Copy-Item -LiteralPath $exe -Destination (Join-Path $stage 'PhotoRotator.scr')
 # Curated public files only. Do not collect screenshots, logs or settings by wildcard.
 $docs=@(
  'file-sync.md','v20.md','photo-desk.md','settings-redesign.md',
  'README.md','release.md','assets-42.md','photography-41.md','roadmap.md','CONTRIBUTING.md','catalog.md','automation.md','render.md','jobs.md','media.md','TESTING.md','LICENSE.md',
  'AI.md','NOTICE.md','ai-studio.png','ai-search.png','ai-models.png','ai-pick.png',
  'guide-111.md','plan-111.md','guide-110.md','plan-110.md','guide-105.md','plan-105.md','people-95.md','study-95.md','desktop-95.md','gallery-95.md','assistant-95.md','assets-95.md',
  'people-85.md','scores-85.md','desktop-85.md','photo-85.md',
  'scores-77.md','people-76.md','gallery-76.md','appearance-76.md','intelligence-76.md','photo-76.md',
  'experience-66.md','picks-64.md','semantic-66.md','pro-66.png','simple-66.png','deck-66.png','curated-66.png',
  'home-59.png','proof-59.png','intelligence-59.md','wall-lab-59.md','experience-59.md','home-39.png','culling-39.png','rotation-source.png','panel.png','journal.png','overview.png','overview-dark.png','overview-pair.png','overview-popup.png','welcome-1.png','welcome-2.png','mini.png','mini-paused.png','advanced.png','gallery.png','options.png','automation-0.png','automation-1.png','automation-2.png',
  'curation.png','albums.png','duplicates.png','jobs.png','jobs-new.png','media.png'
 )
 $files=@('PhotoRotator.exe','PhotoRotator.scr')
 foreach ($name in $docs){
  $sourceFile=if($name -in 'README.md','CONTRIBUTING.md','TESTING.md','LICENSE.md','NOTICE.md'){$name}else{"docs/$name"}
  if(Test-Path -LiteralPath $sourceFile -PathType Leaf){
   if($name.EndsWith('.md')){
    # Keep installed help flat and usable offline, including older MSI paths.
    $text=[IO.File]::ReadAllText((Join-Path $PWD $sourceFile)).Replace('](docs/','](').Replace('](../','](')
    [IO.File]::WriteAllText((Join-Path $stage $name),$text)
   }else{Copy-Item -LiteralPath $sourceFile -Destination (Join-Path $stage $name)}
   $files+=$name
  }
 }
 & .\privacy-check.ps1 -Stage $stage
 $msiName="WallpaperFlow-$version-x64.msi"
 $msi=Join-Path $stage $msiName
 $helpFiles=@($files | Where-Object { $_ -match '\.(md|png)$' })
 & .\cmd\setup\make-msi.ps1 -SourceDir $stage -Output $msi -Version $version -Documentation $helpFiles
 Set-ReleaseSignature $msi
 if($cert){
  foreach($file in $exe,(Join-Path $stage 'PhotoRotator.scr'),$msi){
   $verify=Get-AuthenticodeSignature -LiteralPath $file
   if($verify.Status -ne 'Valid' -or $verify.SignerCertificate.Thumbprint -ne $cert.Thumbprint -or ($TimestampServer -and !$verify.TimeStamperCertificate)){throw 'Release signature or timestamp verification failed'}
  }
 }
 & .\cmd\setup\verify-msi.ps1 -Package $msi -SourceDir $stage -Documentation $helpFiles
 $manifest=[ordered]@{Product='WallpaperFlow';Version=$version;File=$msiName;SHA256=(Get-FileHash -LiteralPath $msi).Hash;Notes=$Notes}
 [IO.File]::WriteAllText((Join-Path $stage 'WallpaperFlow.json'),($manifest|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
 & .\cmd\setup\test-lifecycle.ps1 -PreflightDirectory $stage
 Add-Type -AssemblyName System.IO.Compression.FileSystem
 $bundle=Join-Path $stage 'WallpaperFlow-portable.zip'
 $zip=[IO.Compression.ZipFile]::Open($bundle,[IO.Compression.ZipArchiveMode]::Create)
 try {
  foreach ($file in $files){[void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,(Join-Path $stage $file),$file)}
  [void]$zip.CreateEntry('portable.flag')
 }finally{$zip.Dispose()}
 $zip=[IO.Compression.ZipFile]::OpenRead($bundle)
 try {
  foreach ($file in $files){
   $stream=$zip.GetEntry($file).Open()
   try{
    if((Get-FileHash -InputStream $stream).Hash -ne (Get-FileHash -LiteralPath (Join-Path $stage $file)).Hash){throw "Portable file mismatch $file"}
   }finally{$stream.Dispose()}
  }
 }finally{$zip.Dispose()}
 # Exercise precisely the binaries in the staged ZIP before publishing.
 $priorStage=$env:WF_RELEASE_STAGE
 try {
  $env:WF_RELEASE_STAGE=$stage
  go test -tags packaged -count=1 -timeout 55s -v -run '^TestPackaged(Preview|Binary)$' ./internal/desktop
  if($LASTEXITCODE -ne 0){throw 'Packaged preview test failed'}
 } finally { $env:WF_RELEASE_STAGE=$priorStage }
 $deltaName="WallpaperFlow-$version-x64.wfdiff"
 if($DeltaFrom){
  $prev=Get-Content -Raw -LiteralPath (Join-Path $DeltaFrom 'WallpaperFlow.json') | ConvertFrom-Json
  if($prev.Version -notmatch '^\d+\.\d+\.\d+(-beta\.\d+)?$' -or $prev.File -ne "WallpaperFlow-$($prev.Version)-x64.msi"){throw 'Invalid delta base'}
  $prevMSI=Join-Path $DeltaFrom $prev.File
  if((Get-FileHash -LiteralPath $prevMSI).Hash -ne $prev.SHA256){throw 'Invalid delta base digest'}
  go run ./cmd/delta $prevMSI $msi (Join-Path $stage $deltaName)
  if($LASTEXITCODE){throw 'Incremental update test failed'}
 }
 if($ValidateOnly){Write-Host "Validation passed for $version. Distribution files unchanged.";return}
 $out=Join-Path $PSScriptRoot 'dist'
 [void][IO.Directory]::CreateDirectory($out)
 if(Test-Path -LiteralPath (Join-Path $stage $deltaName)){Copy-Item -LiteralPath (Join-Path $stage $deltaName) -Destination (Join-Path $out $deltaName) -Force}
 foreach ($file in 'PhotoRotator.exe','PhotoRotator.scr','WallpaperFlow-portable.zip',$msiName,'WallpaperFlow.json'){
  Copy-Item -LiteralPath (Join-Path $stage $file) -Destination (Join-Path $out $file) -Force
  Get-Item -LiteralPath (Join-Path $out $file) | Select-Object FullName,Length
 }
}finally{
 Pop-Location
 if ((Split-Path -Parent $stage) -eq [IO.Path]::GetTempPath().TrimEnd('\') -and (Split-Path -Leaf $stage) -match '^wf-release-[a-f0-9]{32}$') {
  for($attempt=0;$attempt -lt 5;$attempt++){
   try{Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction Stop;break}
   catch{if($attempt -eq 4){Write-Warning "Temporary build folder still locked. $stage"}else{Start-Sleep -Milliseconds 400}}
  }
 }
}
