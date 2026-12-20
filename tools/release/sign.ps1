# Detached ECDSA signature over the exact bytes of the public checksum inventory.
[CmdletBinding(DefaultParameterSetName='Sign')]
param(
 [Parameter(Mandatory,ParameterSetName='Setup')][switch]$Initialize,
 [Parameter(Mandatory,ParameterSetName='Sign')][string]$Inventory
)
$ErrorActionPreference='Stop'
$name='WallpaperFlow.Release.Inventory.1'
$provider=[Security.Cryptography.CngProvider]::MicrosoftSoftwareKeyStorageProvider
if(![Security.Cryptography.CngKey]::Exists($name,$provider)){
 if(!$Initialize){throw 'Signing identity is missing. Do not replace the pinned key.'}
 $policy=[Security.Cryptography.CngKeyCreationParameters]::new()
 $policy.Provider=$provider
 $policy.ExportPolicy=[Security.Cryptography.CngExportPolicies]::None
 $policy.KeyUsage=[Security.Cryptography.CngKeyUsages]::Signing
 $k=[Security.Cryptography.CngKey]::Create([Security.Cryptography.CngAlgorithm]::ECDsaP256,$name,$policy)
 $k.Dispose()
}
$key=[Security.Cryptography.CngKey]::Open($name,$provider)
$signer=[Security.Cryptography.ECDsaCng]::new($key)
try {
 $public=[Convert]::ToBase64String($signer.ExportSubjectPublicKeyInfo())
 if($Initialize){Write-Output $public;return}
 $pin=Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot '../../internal/release/inventory.go')
 if(!$pin.Contains('"'+$public+'"')){throw 'The key does not match the public verification key'}
 $file=(Resolve-Path -LiteralPath $Inventory).Path
 if([IO.Path]::GetFileName($file) -cne 'SHA256SUMS.txt' -or (Get-Item -LiteralPath $file).Length -gt 4096){throw 'Invalid inventory'}
 $bytes=[IO.File]::ReadAllBytes($file)
 $lines=@(Get-Content -LiteralPath $file)
 if($lines.Count -lt 3 -or $lines.Count -gt 4){throw 'Unexpected file count'}
 foreach($line in $lines){
  if($line -cnotmatch '^([a-f0-9]{64})  (WallpaperFlow-(?:[0-9.]+-x64\.(?:msi|wfdiff)|portable\.zip)|WallpaperFlow\.json)$'){throw 'Invalid asset'}
  if((Get-FileHash -LiteralPath (Join-Path ([IO.Path]::GetDirectoryName($file)) $Matches[2])).Hash -ne $Matches[1]){throw 'Inventory mismatch'}
 }
 $sig=$signer.SignData($bytes,[Security.Cryptography.HashAlgorithmName]::SHA256,[Security.Cryptography.DSASignatureFormat]::Rfc3279DerSequence)
 [IO.File]::WriteAllBytes($file+'.sig',$sig)
}finally{$signer.Dispose();$key.Dispose()}
