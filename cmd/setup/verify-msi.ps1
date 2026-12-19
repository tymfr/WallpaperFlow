# Exercise the native admin-image sequence only. Never install the product
# or alter a running application's per-user registration in this test.
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Package,[Parameter(Mandatory)][string]$SourceDir,[string[]]$Documentation=@())
$ErrorActionPreference='Stop'
$Package=(Resolve-Path -LiteralPath $Package).Path
$SourceDir=(Resolve-Path -LiteralPath $SourceDir).Path
$work=Join-Path ([IO.Path]::GetTempPath()) ('wf-verify-'+[guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($work)
function Invoke-MsiCall($Object,[string]$Name,[object[]]$Arguments=@(),[string]$Operation='InvokeMethod') {
 $Object.GetType().InvokeMember($Name,$Operation,$null,$Object,$Arguments)
}
function Read-MsiValue([string]$Sql) {
 $query=Invoke-MsiCall $database 'OpenView' @($Sql)
 try {
  [void](Invoke-MsiCall $query 'Execute')
  $row=Invoke-MsiCall $query 'Fetch'
  if ($null -ne $row) {Invoke-MsiCall $row 'StringData' @(1) 'GetProperty'}
 }finally{
  [void](Invoke-MsiCall $query 'Close')
  [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($query)
  if ($null -ne $row) {[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($row)}
 }
}

try{
 $engine=New-Object -ComObject WindowsInstaller.Installer
 $database=Invoke-MsiCall $engine 'OpenDatabase' @([string]$Package,[int]0)
 try {
  $exe="SELECT {0}Sequence{0} FROM {0}InstallExecuteSequence{0} WHERE {0}Action{0} = '{1}'"
  $init=[int](Read-MsiValue ($exe -f [char]96,'InstallInitialize'))
  $remove=[int](Read-MsiValue ($exe -f [char]96,'RemoveExistingProducts'))
  $write=[int](Read-MsiValue ($exe -f [char]96,'InstallFiles'))
  $final=[int](Read-MsiValue ($exe -f [char]96,'InstallFinalize'))
  $execute=[int](Read-MsiValue ($exe -f [char]96,'InstallExecute'))
  if (!($init -gt 0 -and $init -lt $write -and $write -lt $execute -and $execute -lt $remove -and $remove -lt $final)){throw 'Upgrade must execute file changes before removing the previous product'}
  foreach($id in 'FlowEXE','FlowSCR'){
   $leaf=if($id -eq 'FlowEXE'){'PhotoRotator.exe'}else{'PhotoRotator.scr'}
   $info=[Diagnostics.FileVersionInfo]::GetVersionInfo((Join-Path $SourceDir $leaf))
   $expected='{0}.{1}.{2}.{3}' -f $info.FileMajorPart,$info.FileMinorPart,$info.FileBuildPart,$info.FilePrivatePart
   $stored=Read-MsiValue ("SELECT {0}Version{0} FROM {0}File{0} WHERE {0}File{0} = '{1}'" -f [char]96,$id)
   if($stored -ne $expected){throw "Missing or incorrect MSI version for $leaf"}
  }
  foreach($action in 'RemoveFiles','RemoveShortcuts','RegisterProduct','PublishProduct','UnpublishFeatures','RemoveRegistryValues'){
   if(!(Read-MsiValue ($exe -f [char]96,$action))){throw "Missing install or uninstall action $action"}
  }
  $prop="SELECT {0}Value{0} FROM {0}Property{0} WHERE {0}Property{0} = '{1}'"
  if ((Read-MsiValue ($prop -f [char]96,'ProductName')) -ne '拾景 · WallpaperFlow'){throw 'Localized title mismatch'}
  if ((Read-MsiValue ($prop -f [char]96,'ARPPRODUCTICON')) -ne 'WallpaperFlow.ico'){throw 'Missing installed-apps icon'}
  if (Read-MsiValue ($prop -f [char]96,'ALLUSERS')){throw 'Not a current-user package'}
  if (!(Read-MsiValue 'SELECT `Name` FROM `_Tables` WHERE `Name` = ''Signature''')){throw 'Missing Signature table for AppSearch'}
  if (Read-MsiValue 'SELECT `Signature` FROM `Signature`'){throw 'Registry searches require raw values'}
  $path="SELECT {0}Property{0} FROM {0}Control{0} WHERE {0}Control{0} = 'Path'" -f [char]96
  if((Read-MsiValue $path) -ne 'INSTALLDIR'){throw 'Install path selector missing'}
  $condition="SELECT {0}Condition{0} FROM {0}Component{0} WHERE {0}Component{0} = 'ShellMenu'" -f [char]96
  if((Read-MsiValue $condition) -ne 'WFEXPLORER = "1"'){throw 'Explorer menu not optional'}
  $loginCondition=Read-MsiValue ("SELECT {0}Condition{0} FROM {0}InstallExecuteSequence{0} WHERE {0}Action{0} = 'UseLoginBranch'" -f [char]96)
  if((Read-MsiValue ($prop -f [char]96,'LoginBranch')) -ne 'WallpaperFlow'){throw 'Unsafe default login branch'}
  if((Read-MsiValue 'SELECT `Key` FROM `Registry` WHERE `Registry` = ''LoginValue''') -ne 'Software\[LoginBranch]'){throw 'Expected conditional login branch'}
  $buildCondition=Read-MsiValue ("SELECT {0}Condition{0} FROM {0}LaunchCondition{0} WHERE {0}Description{0} = '请使用 64 位 Windows 10 或更新系统。'" -f [char]96)
  $loginValue=Read-MsiValue ("SELECT {0}Value{0} FROM {0}Registry{0} WHERE {0}Registry{0} = 'LoginValue'" -f [char]96)
  if ($loginValue -ne '"[#FlowEXE]" --startup'){throw 'Unexpected login command'}
  foreach ($ext in 'jpg','jpeg','png','bmp') {
   $sql="SELECT {0}Value{0} FROM {0}Registry{0} WHERE {0}Registry{0} = 'Command$ext'" -f [char]96
   if((Read-MsiValue $sql) -ne '"[#FlowEXE]" --wallpaper "%1"'){throw 'Invalid Explorer command'}
  }
  if(Read-MsiValue ('SELECT {0}Action{0} FROM {0}AdminExecuteSequence{0} WHERE {0}Action{0} = ''RegisterProduct''' -f [char]96)){throw 'Unexpected registration during extraction'}
  # Use an isolated package session and synthetic properties. No install actions.
  [void](Invoke-MsiCall $engine 'UILevel' @(2) 'SetProperty')
  $session=Invoke-MsiCall $engine 'OpenPackage' @([string]$Package,1)
  try {
   foreach ($case in @(@('WFLOGIN','',$loginCondition,0),@('WFLOGIN','"C:\Other.exe" --startup',$loginCondition,0),@('WFLOGIN','"D:\My App\PhotoRotator.exe" --startup',$loginCondition,1),@('WFBUILD','9600',$buildCondition,0),@('WFBUILD','10240',$buildCondition,1),@('WFBUILD','22631',$buildCondition,1))){
    [void](Invoke-MsiCall $session 'Property' @($case[0],$case[1]) 'SetProperty')
    if ((Invoke-MsiCall $session 'EvaluateCondition' @($case[2])) -ne $case[3]){throw "MSI condition mismatch $($case[0])"}
   }
   $owned='"D:\My App\PhotoRotator.exe" --startup'
   [void](Invoke-MsiCall $session 'Property' @('REMOVE','ALL') 'SetProperty')
   foreach($case in @(@('',$owned,0),@($owned,$owned,1),@($owned,'',0),@($owned,'"D:\Other\PhotoRotator.exe" --startup',0),@($owned,$owned.ToUpperInvariant(),1))){
    [void](Invoke-MsiCall $session 'Property' @('WFOWNER',$case[0]) 'SetProperty')
    [void](Invoke-MsiCall $session 'Property' @('WFLOGIN',$case[1]) 'SetProperty')
    if((Invoke-MsiCall $session 'EvaluateCondition' @($loginCondition)) -ne $case[2]){throw 'MSI startup ownership mismatch'}
   }
  }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($session)}
 } finally {
  foreach ($obj in @($database,$engine)){if($null -ne $obj){[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($obj)}}
 }
 $img=Join-Path $work 'image'
 $log=Join-Path $work 'admin.log'
 $argsLine="/a ""$Package"" /qn /norestart TARGETDIR=""$img"" INSTALLDIR=""$img\app"" LocalAppDataFolder=""$img\local"" ProgramMenuFolder=""$img\menu"" /L*v ""$log"""
 $p=Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -WindowStyle Hidden -ArgumentList $argsLine -Wait -PassThru
 if($p.ExitCode -ne 0){throw "MSI image test failed $($p.ExitCode)"}
 $required=@('PhotoRotator.exe','PhotoRotator.scr','README.md','release.md','catalog.md','automation.md','render.md')+$Documentation
 foreach($name in ($required | Sort-Object -Unique)) {
  $path=Join-Path $img "Programs\WallpaperFlow\$name"
  if((Get-FileHash -LiteralPath $path).Hash -ne (Get-FileHash -LiteralPath (Join-Path $SourceDir $name)).Hash){throw "Unexpected MSI payload $name"}
 }
 'Verified MSI image, install path, localized title, per-user scope and upgrade transaction.'
}finally{
 if ((Split-Path -Parent $work) -eq [IO.Path]::GetTempPath().TrimEnd('\') -and (Split-Path -Leaf $work) -match '^wf-verify-[a-f0-9]{32}$') {Remove-Item -LiteralPath $work -Recurse -Force}
}
