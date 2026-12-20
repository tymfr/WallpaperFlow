# Reproducible offline bundles. Never enumerate a model directory by wildcard.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$ClipModel,
 [string]$KitDirectory=(Join-Path $PSScriptRoot '..\..\checks\model-kit'),
 [string]$OutputDirectory=(Join-Path $PSScriptRoot '..\..\dist'))
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$root=(Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$expected=@{'vision_model_quantized.onnx'='583fd1110a514667812fee7d684952aaf82a99b959760c8d7dca7e0ab9839299'}
foreach($m in [regex]::Matches((Get-Content -LiteralPath (Join-Path $root 'internal/desktop/ai_models_windows.go') -Raw),'aiKitFile\{"([^"]+)",\s*"([a-f0-9]{64})"')){
 $expected[$m.Groups[1].Value]=$m.Groups[2].Value
}
if($expected.Count -ne 5){throw 'Missing pinned model hashes'}
$null=[IO.Directory]::CreateDirectory($OutputDirectory)
$inventory=@()
foreach($kind in @('standard','chinese')){
 $files=[ordered]@{'README.md'=(Join-Path $root 'docs/AI.md');'NOTICE.md'=(Join-Path $root 'NOTICE.md')}
 if($kind -eq 'standard'){
  $files['vision_model_quantized.onnx']=$ClipModel
  $files['nima-technical.onnx']=Join-Path $KitDirectory 'nima-technical.onnx'
  $files['LICENSE-idealo.txt']=Join-Path $PSScriptRoot 'LICENSE-idealo.txt'
 }else{
  foreach($n in 'rn50-image.onnx','rbt3-text.onnx','vocab.txt'){$files[$n]=Join-Path $KitDirectory $n}
  foreach($n in 'LICENSE-Apache-2.0.txt','LICENSE-Chinese-CLIP.txt'){$files[$n]=Join-Path $PSScriptRoot $n}
 }
 $name="WallpaperFlow-AI-$kind-1.0.0.zip"
 $target=Join-Path $OutputDirectory $name
 $temp=Join-Path $OutputDirectory ([guid]::NewGuid().ToString('N')+'.tmp')
 try{
  $zip=[IO.Compression.ZipFile]::Open($temp,'Create')
  try{
   foreach($n in $files.Keys){
    $hash=(Get-FileHash -LiteralPath $files[$n]).Hash
    if($expected.ContainsKey($n) -and $hash -ne $expected[$n]){throw "Unverified model $n"}
    $entry=$zip.CreateEntry($n,[IO.Compression.CompressionLevel]::Fastest)
    $entry.LastWriteTime=[DateTimeOffset]'2026-01-01T00:00:00Z'
    $sink=$entry.Open()
    try{
      $source=[IO.File]::OpenRead($files[$n])
      try{$source.CopyTo($sink)}finally{$source.Dispose()}
    }finally{$sink.Dispose()}
   }
  }finally{$zip.Dispose()}
  $zip=[IO.Compression.ZipFile]::OpenRead($temp)
  try{
   if($zip.Entries.Count -ne $files.Count){throw 'Incomplete bundle'}
   foreach($n in $files.Keys){
    $stream=$zip.GetEntry($n).Open()
    try{if((Get-FileHash -InputStream $stream).Hash -ne (Get-FileHash -LiteralPath $files[$n]).Hash){throw "Corrupt file $n"}}finally{$stream.Dispose()}
   }
  }finally{$zip.Dispose()}
  [IO.File]::Move($temp,$target,$true)
  $inventory+=((Get-FileHash -LiteralPath $target).Hash.ToLowerInvariant()+'  '+$name)
  Get-Item -LiteralPath $target|Select-Object Name,Length
 }finally{if(Test-Path -LiteralPath $temp){Remove-Item -LiteralPath $temp}}
}
$inventory|Set-Content -LiteralPath (Join-Path $OutputDirectory 'AI-SHA256SUMS.txt') -Encoding utf8
