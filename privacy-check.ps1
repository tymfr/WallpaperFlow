[CmdletBinding()]
param([string]$Stage,[switch]$PrePush,[switch]$SelfTest)
$ErrorActionPreference='Stop'
Push-Location -LiteralPath $PSScriptRoot
try{
 $known=@{}
 foreach($row in Get-Content -LiteralPath 'public-assets.txt'){
  if($row -notmatch '^([a-f0-9]{64})  ([a-zA-Z0-9/_.-]+)$'){throw 'Invalid public media inventory'}
  $known[$Matches[2]]=$Matches[1]
 }
 $roots=@($env:USERPROFILE,$env:LOCALAPPDATA,$PSScriptRoot,(Split-Path -Parent $PSScriptRoot))
 $deny=@($roots|Where-Object {$_ -and $_.Length -gt 4}|ForEach-Object { $_; $_.Replace('\','/');$_.Replace('\','\\') }|Select-Object -Unique)
 function Assert-PublicContent([string]$Name,[byte[]]$Bytes) {
  if($Name -match '(^|/)(checks|dist|Data|logs|Backups|thumbs-v1|render|PrivateVault|Reports|\.env|\.codex|\.ssh|\.vscode)(/|$)|(\.bak|\.db|\.sqlite3?(-wal|-shm)?|\.jsonl?|\.log|\.pfx|\.pem|\.key|\.part|\.onnx|\.dat|\.wfbak|\.zip|\.csv|\.exe|\.scr|\.msi|\.pyc|\.dmp)$'){throw 'Private artifacts are not allowed in the source tree'}
  if($known.ContainsKey($Name)){
    if([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($Bytes)) -ne $known[$Name]){throw 'Public media checksum mismatch'}
    return
  }
  if($Name -notmatch '(\.(go|md|ps1|py|mod|sum|txt)$|^\.git(ignore|attributes)$|^\.githooks/pre-push$|^\.github/workflows/windows\.yml$|^web/(index\.html|styles\.css)$)' -or $Bytes.Length -gt 2MB -or $Bytes -contains 0){throw 'Unapproved file type or binary content'}
  $text=[Text.UTF8Encoding]::new($false,$true).GetString($Bytes)
  foreach($root in $deny){if($text.Contains($root,[StringComparison]::OrdinalIgnoreCase)){throw 'User or workspace path detected'}}
  if($text -match '(?i)([A-Z]:[\\/]+Users[\\/]+(?!Public[\\/])[^\\/]+[\\/]+(AppData|Pictures|Desktop|Documents)|-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----|github_pat_[a-z0-9_]{32,}|gh[pousr]_[0-9a-zA-Z]{35,}|data:image/[a-z]+;base64,[a-z0-9+/]{80,})'){throw 'Private content signature detected'}
  if($Name -match '\.go$' -and $Name -notmatch '_test.go$'){
    if($Name -eq 'internal/lanshare/session.go'){
     if($text -match 'ProxyFromEnvironment|InsecureSkipVerify|net/smtp|winhttp\.dll|wininet\.dll|curl\.exe' -or $text -notmatch 'tls\.RequireAndVerifyClientCert' -or $text -notmatch 'target\.IsPrivate\(\)'){throw 'Unexpected LAN transport'}
    }elseif($Name -notin 'internal/desktop/privacy_network_windows.go','internal/desktop/ai_download_windows.go','internal/desktop/product_update_windows.go','internal/release/remote_windows.go' -and $text -match '"(net/http|net|net/smtp|winhttp.dll|wininet.dll|curl.exe)"'){throw 'Unreviewed network mechanism'}
    if($text -match 'http\.(Post|PostForm|MethodPost|MethodPut|MethodPatch)|"POST"|"PUT"'){throw 'Outbound method not permitted'}
    foreach($embed in [regex]::Matches($text,'(?m)^//go:embed\s+([^\r\n]+)')){
      if($Name -notin 'internal/art/resources_windows.go','internal/art/icon.go' -or $embed.Groups[1].Value.Trim() -notin 'ai-prompts.txt','laion-b32.f32','sface.bin','yunet.bin','contour.bin','mesh.bin','skin.bin','pose.bin','palm.bin','hand.bin','style.bin','WallpaperFlow.ico','welcome/*.jpg'){throw 'Unapproved embedded asset'}
    }
  }
 }
 if($SelfTest){
  foreach($sample in @(@('settings.json','{}'),@('Data/x.go','package main'),@('new.jpg','unreviewed'),@('overview.png','changed'),@('x.go','import "net/http"'),@('x.md',$env:USERPROFILE),@('x.go',('//go:embed '+'private/*')))){
   $rejected=$false
   try{Assert-PublicContent $sample[0] ([Text.Encoding]::UTF8.GetBytes($sample[1]))}catch{$rejected=$true}
   if(!$rejected){throw 'Negative privacy check did not block unsafe content'}
  }
  Write-Output 'PASS 7 negative release privacy checks'
 }
 if($PrePush){
  if(!(Test-Path -LiteralPath '.git')){throw 'Pre-push verification needs Git'}
  git diff --quiet HEAD --
  if($LASTEXITCODE){throw 'Commit and inspect changes before pushing'}
  $names=@(git -c core.quotepath=false ls-tree -r --name-only HEAD)
  if($LASTEXITCODE){throw 'Cannot read Git tree'}
  $untracked=@(git ls-files --others --exclude-standard -- '*.go' '*.syso')
  if($untracked.Count){throw 'Untracked source could make the package differ from the published tree'}
 }else{
  $names=@(Get-ChildItem -File -Path '*.go','*.md','*.ps1','go.mod','go.sum','public-assets.txt'|Where-Object {$_.Name -notin 'TESTS.md','拾景 · WallpaperFlow.md','交付记录.md'}|ForEach-Object {$_.Name})
  foreach($d in 'internal','cmd','testdata','docs'){
    $names+=@(Get-ChildItem -LiteralPath $d -File -Recurse|ForEach-Object {[IO.Path]::GetRelativePath($PWD.Path,$_.FullName).Replace('\','/')})
  }
  # Check build inputs only. Untracked working artwork is never packaged.
  $names=@($names|Where-Object {$_ -match '\.(go|md|ps1|py|mod|sum|txt|syso)$|^internal/art/welcome/.*\.jpg$'})
  $names+=@($known.Keys)

 }
 foreach($n in ($names|Sort-Object -Unique)){
   $file=Get-Item -LiteralPath $n
   if($file.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Links are not permitted in release inputs'}
   try{Assert-PublicContent $n ([IO.File]::ReadAllBytes($file.FullName))}catch{throw "Publication blocked in file #$([array]::IndexOf($names,$n)). $($_.Exception.Message)"}
 }
 if($Stage){
   $root=(Resolve-Path -LiteralPath $Stage).Path
   foreach($file in (Get-ChildItem -LiteralPath $root -Force)){
    if($file.PSIsContainer -or ($file.Attributes -band [IO.FileAttributes]::ReparsePoint)){throw 'Unexpected directory or link in package'}
    if($file.Name -in 'PhotoRotator.exe','PhotoRotator.scr'){
      $raw=[IO.File]::ReadAllBytes($file.FullName)
      $flat=[Text.Encoding]::Latin1.GetString($raw)
      foreach($d in $deny){foreach($enc in [Text.Encoding]::UTF8,[Text.Encoding]::Unicode){
       if($flat.Contains([Text.Encoding]::Latin1.GetString($enc.GetBytes($d)))){throw 'Local path found in binary'}
      }}
    }else{
      $source=if("docs/$($file.Name)" -in $names){"docs/$($file.Name)"}else{$file.Name}
      if($file.Extension -notin '.png','.md' -or $source -notin $names){throw 'File is not public documentation'}
      Assert-PublicContent $source ([IO.File]::ReadAllBytes($file.FullName))
    }
   }
 }
 Write-Output "PASS release privacy check, $($names.Count) entries, $($known.Count) approved media hashes"
}finally{Pop-Location}
