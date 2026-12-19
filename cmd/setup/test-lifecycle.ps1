# Only the opt-in mode registers a test product. Preflight uses the Windows
# Installer database and cost calculations without executing a transaction.
[CmdletBinding()]
param(
 [switch]$InstallIsolated,
 [switch]$NormalOnly,
 [string]$PreflightDirectory,
 [ValidatePattern('^\d+\.\d+\.\d+(-beta\.\d+)?$')][string]$PreviousVersion
)
$ErrorActionPreference='Stop'
if($NormalOnly -and !$InstallIsolated){throw 'NormalOnly requires InstallIsolated'}
$root=(Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\..')).Path
$dist=Join-Path $root 'dist'
if($PreflightDirectory){
 if($InstallIsolated -or $PreviousVersion){throw 'Staged package only supports preflight'}
 $dist=(Resolve-Path -LiteralPath $PreflightDirectory).Path
}
$manifest=Get-Content -LiteralPath (Join-Path $dist 'WallpaperFlow.json') -Raw -Encoding UTF8 | ConvertFrom-Json
if($manifest.Product -ne 'WallpaperFlow' -or $manifest.File -notmatch '^WallpaperFlow-[0-9.]+(-beta\.[0-9]+)?-x64\.msi$'){throw 'Invalid release identity'}
$source=Join-Path $dist $manifest.File
if((Get-FileHash -LiteralPath $source).Hash -ne $manifest.SHA256){throw 'Invalid MSI digest'}
$baselineDir=$dist
$baselineSource=$source
if($PreviousVersion){
 $baselineDir=Join-Path $dist $PreviousVersion
 $baselineSource=Join-Path $baselineDir "WallpaperFlow-$PreviousVersion-x64.msi"
 foreach($dir in $baselineDir,$dist){
  $item=Get-Content -LiteralPath (Join-Path $dir 'WallpaperFlow.json') -Raw -Encoding UTF8 | ConvertFrom-Json
  $expected=if($dir -eq $dist){$manifest.Version}else{$PreviousVersion}
  if($item.Product -ne 'WallpaperFlow' -or $item.Version -ne $expected -or $item.File -ne "WallpaperFlow-$expected-x64.msi"){throw 'Invalid release pair'}
  $inventory=Get-Content -LiteralPath (Join-Path $root "checks\$expected\SHA256SUMS.txt")
  foreach($leaf in 'PhotoRotator.exe','PhotoRotator.scr','WallpaperFlow.json',$item.File){
   $hash=(Get-FileHash -LiteralPath (Join-Path $dir $leaf)).Hash
   if("$hash  $leaf" -notin $inventory){throw "Archived file mismatch: $expected $leaf"}
  }
 }
 if((Get-FileHash -LiteralPath (Join-Path $baselineDir 'PhotoRotator.exe')).Hash -eq (Get-FileHash -LiteralPath (Join-Path $dist 'PhotoRotator.exe')).Hash){throw 'Upgrade requires two distinct program payloads'}
}
$uid=[guid]::NewGuid().ToString('N')
$base="Software\WallpaperFlowQA-$uid"
$regRoot="HKCU:\$base"
$folder=Join-Path ([IO.Path]::GetTempPath()) "wf-lifecycle-$uid"
$install=Join-Path $folder "安装 测试 $uid"
$evidence=Join-Path $root ("checks\msi-"+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+$uid.Substring(0,8))
if((Test-Path -LiteralPath $folder) -or (Test-Path -LiteralPath $regRoot)){throw 'Test identity collision'}
[void][IO.Directory]::CreateDirectory($folder)
[void][IO.Directory]::CreateDirectory($evidence)
$report=Join-Path $evidence 'lifecycle.log'
function Write-Check([string]$message){
 Add-Content -LiteralPath $report -Value $message -Encoding utf8
 Write-Output $message
}
function New-TestGuid { [guid]::NewGuid().ToString('B').ToUpperInvariant() }
$family=New-TestGuid
$isolatedIds=@{}
$payloadNames=@{}
$products=@{}
$hashes=@{}
$engine=New-Object -ComObject WindowsInstaller.Installer
function Invoke-InstallerApi($object,[string]$method,[object[]]$paramsList=@(),[string]$operation='InvokeMethod'){
 $object.GetType().InvokeMember($method,$operation,$null,$object,$paramsList)
}
function Invoke-TestQuery([string]$sql,[object[]]$values=@(),[int]$fields=0) {
 try{$view=Invoke-InstallerApi $db 'OpenView' @($sql)}catch{throw "MSI query invalid: $sql"}
 $row=$null
 try{
  if($values.Count -gt 0){
   $row=Invoke-InstallerApi $engine 'CreateRecord' @($values.Count)
   for($i=0;$i -lt $values.Count;$i++){
    if($null -ne $values[$i]){[void](Invoke-InstallerApi $row 'StringData' @(($i+1),[string]$values[$i]) 'SetProperty')}
   }
   [void](Invoke-InstallerApi $view 'Execute' @($row))
  }else{[void](Invoke-InstallerApi $view 'Execute')}
  if($fields -gt 0){
   while($null -ne ($rec=Invoke-InstallerApi $view 'Fetch')){
    try{
     $out=@()
     for($n=1;$n -le $fields;$n++){$out+=[string](Invoke-InstallerApi $rec 'StringData' @($n) 'GetProperty')}
     Write-Output -NoEnumerate $out
    }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($rec)}
   }
  }
 } catch { throw "MSI database operation failed ($sql) $($_.Exception.Message)" }
 finally {
  if($null -ne $row){[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($row)}
  [void](Invoke-InstallerApi $view 'Close')
  [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($view)
 }
}
function Read-ReleaseDetails([string]$path){
 $db=Invoke-InstallerApi $engine 'OpenDatabase' @($path,0)
 try{
  $values=@{}
  foreach($row in @(Invoke-TestQuery 'SELECT `Property`,`Value` FROM `Property`' @() 2)){$values[$row[0]]=$row[1]}
  if($values['UpgradeCode'] -ne '{25A90E75-3F12-4641-BF58-DB59186A4080}' -or $values['MSIRESTARTMANAGERCONTROL'] -ne 'DisableShutdown'){throw 'Unexpected product family or shutdown policy'}
  $ver=$values['ProductVersion']
  $ranges=@(Invoke-TestQuery 'SELECT `UpgradeCode`,`VersionMin`,`VersionMax`,`Attributes`,`ActionProperty` FROM `Upgrade`' @() 5)
  $rangeKeys=@($ranges|ForEach-Object {$_ -join '|'})
  if($ranges.Count -ne 2 -or "$($values['UpgradeCode'])||$ver|512|WFOLD" -notin $rangeKeys -or "$($values['UpgradeCode'])|$ver||2|WFNEW" -notin $rangeKeys){throw 'Upgrade or downgrade range mismatch'}
  $dialogs=@(Invoke-TestQuery 'SELECT `Dialog`,`Width`,`Height`,`Control_First`,`Control_Default`,`Control_Cancel` FROM `Dialog`' @() 6)
  foreach($d in $dialogs){
   $controls=@{}
   $focus=@()
   foreach($r in @(Invoke-TestQuery 'SELECT `Control`,`Type`,`X`,`Y`,`Width`,`Height`,`Attributes`,`Property`,`Text`,`Control_Next` FROM `Control` WHERE `Dialog_`=?' @($d[0]) 10)){
    if([int]$r[2] -lt 0 -or [int]$r[3] -lt 0 -or [int]$r[4] -le 0 -or [int]$r[5] -le 0 -or ([int]$r[2]+[int]$r[4]) -gt [int]$d[1] -or ([int]$r[3]+[int]$r[5]) -gt [int]$d[2]){throw 'Control outside dialog'}
    $controls[$r[0]]=$r
    if($r[1] -ne 'Text'){
     if(([int]$r[6] -band 3) -ne 3){throw 'Hidden or disabled control'}
     $focus+=$r[0]
    }
   }
   $current=$d[3]
   $seen=@()
   while($current -notin $seen){
    if($current -notin $focus){throw 'Broken keyboard navigation'}
    $seen+=$current
    $current=$controls[$current][9]
   }
   if($current -ne $d[3] -or $seen.Count -ne $focus.Count -or $d[4] -notin $seen -or $d[5] -notin $seen){throw 'Incomplete keyboard navigation'}
   if($d[0] -eq 'Welcome'){
    if($d[4] -ne 'Install' -or $d[5] -ne 'Cancel' -or $controls['Install'][8] -ne '一键安装' -or $controls['Path'][7] -ne 'INSTALLDIR' -or $controls['Explorer'][7] -ne 'WFEXPLORER'){throw 'Welcome dialog mismatch'}
   }
  }
  $events=@(Invoke-TestQuery 'SELECT `Dialog_`,`Control_`,`Event`,`Argument`,`Condition`,`Ordering` FROM `ControlEvent`' @() 6|ForEach-Object {$_ -join '|'})
  $expected=@('Welcome|Install|SetTargetPath|INSTALLDIR|1|1','Welcome|Install|EndDialog|Return|1|2','Welcome|Cancel|EndDialog|Exit|1|1','Complete|Done|EndDialog|Return|1|1')
  $hasActions=@(Invoke-TestQuery 'SELECT `Name` FROM `_Tables` WHERE `Name` = ''CustomAction''' @() 1)
  $open=@()
  if($hasActions.Count){$open=@(Invoke-TestQuery 'SELECT `Type`,`Source`,`Target` FROM `CustomAction` WHERE `Action` = ''OpenApp''' @() 3)}
  if($open.Count){
   if(($open[0] -join '|') -ne '210|FlowEXE|'){throw 'Unexpected launch target'}
   foreach($sequence in 'InstallExecuteSequence','InstallUISequence'){
    if(@(Invoke-TestQuery ("SELECT {0}Action{0} FROM {0}$sequence{0} WHERE {0}Action{0} = 'OpenApp'" -f [char]96) @() 1).Count){throw 'Unattended application launch'}
   }
   $expected+=@('Complete|Open|DoAction|OpenApp|1|1','Complete|Open|EndDialog|Return|1|2')
  }
  if($dialogs.Count -ne 2 -or (Compare-Object $expected $events)){throw 'Unexpected installer dialog actions'}
  return $values
 }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($db)}
}
function New-Fixture([string]$label,[string]$version,[switch]$FailTransaction){
 $path=Join-Path $folder "$label.msi"
 $payload=if($label -eq 'baseline'){$baselineSource}else{$source}
 Copy-Item -LiteralPath $payload -Destination $path
 $products[$label]=New-TestGuid
 $db=Invoke-InstallerApi $engine 'OpenDatabase' @([string]$path,1)
 try{
  # Isolated clones must never start a real desktop application.
  if(@(Invoke-TestQuery 'SELECT `Name` FROM `_Tables` WHERE `Name` = ''CustomAction''' @() 1).Count -and @(Invoke-TestQuery 'SELECT `Action` FROM `CustomAction` WHERE `Action` = ''OpenApp''' @() 1).Count){
   Invoke-TestQuery 'DELETE FROM `ControlEvent` WHERE `Argument` = ''OpenApp'''
   Invoke-TestQuery 'DELETE FROM `CustomAction` WHERE `Action` = ''OpenApp'''
  }
  $signatureTable=@(Invoke-TestQuery 'SELECT `Name` FROM `_Tables` WHERE `Name` = ''Signature''' @() 1)
  if(!$signatureTable.Count){
   if($label -ne 'baseline' -or $PreviousVersion -notin '1.0.0-beta.1','1.0.0-beta.2','1.0.0-beta.3'){throw 'Missing Signature table for AppSearch'}
   # The archived MSIs failed before installation. Repair the test baseline
   # database only, keeping the original cabinet and all archived files intact.
   Invoke-TestQuery 'CREATE TABLE `Signature` (`Signature` CHAR(72) NOT NULL, `FileName` CHAR(255) NOT NULL, `MinVersion` CHAR(20), `MaxVersion` CHAR(20), `MinSize` LONG, `MaxSize` LONG, `MinDate` LONG, `MaxDate` LONG, `Languages` CHAR(255) PRIMARY KEY `Signature`)'
   Write-Check "Legacy baseline clone $PreviousVersion only: added missing empty Signature table before AppSearch."
  }
  $si=Invoke-InstallerApi $db 'SummaryInformation' @(1) 'GetProperty'
  try{
   [void](Invoke-InstallerApi $si 'Property' @(9,(New-TestGuid)) 'SetProperty')
   [void](Invoke-InstallerApi $si 'Persist')
  }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($si)}
  $properties=@{ProductCode=$products[$label];UpgradeCode=$family;ProductName="WallpaperFlow QA $uid";ProductVersion=$version}
  foreach($name in $properties.Keys){
   Invoke-TestQuery 'UPDATE `Property` SET `Value`=? WHERE `Property`=?' @($properties[$name],$name)
  }
  $original=@(Invoke-TestQuery 'SELECT `UpgradeCode` FROM `Upgrade`' @() 1)
  if($original.Count -ne 2 -or $original[0][0] -ne '{25A90E75-3F12-4641-BF58-DB59186A4080}'){throw 'Unknown product family'}
  Invoke-TestQuery 'DELETE FROM `Upgrade`'
  Invoke-TestQuery "INSERT INTO ``Upgrade`` (``UpgradeCode``,``VersionMax``,``Attributes``,``ActionProperty``) VALUES (?, ?, 512, 'WFOLD')" @($family,$version)
  Invoke-TestQuery "INSERT INTO ``Upgrade`` (``UpgradeCode``,``VersionMin``,``Attributes``,``ActionProperty``) VALUES (?, ?, 2, 'WFNEW')" @($family,$version)
  # Document numbers are local row keys, not cross-version identities.
  # Preserve each original GUID relationship using a fresh private GUID.
  $components=@{}
  $rows=@(Invoke-TestQuery 'SELECT `Component`,`Directory_`,`ComponentId` FROM `Component`' @() 3)
  foreach($r in $rows){
   if($r[1] -notin 'INSTALLDIR','ProgramMenuFolder'){throw 'Unexpected component directory'}
   $sourceId=$r[2]
   if(!$sourceId -or $sourceId -ne ([guid]$sourceId).ToString('B')){throw 'Missing original component ID'}
   if(!$isolatedIds.ContainsKey($sourceId)){$isolatedIds[$sourceId]=New-TestGuid}
   $components[$r[0]]=$isolatedIds[$sourceId]
   Invoke-TestQuery 'UPDATE `Component` SET `ComponentId`=?,`Directory_`=? WHERE `Component`=?' @($components[$r[0]],'INSTALLDIR',$r[0])
  }
  foreach($r in @(Invoke-TestQuery 'SELECT `Component_`,`FileName` FROM `File`' @() 2)){
   $longName=($r[1] -split '\|')[-1]
   $privateId=$components[$r[0]]
   if(!$privateId){throw 'Missing payload identity'}
   if($payloadNames.ContainsKey($privateId) -and $payloadNames[$privateId] -ne $longName){throw "Changed key path for $longName"}
   $payloadNames[$privateId]=$longName
  }
  Invoke-TestQuery "UPDATE ``Shortcut`` SET ``Directory_``='INSTALLDIR'"
  Invoke-TestQuery 'UPDATE `Directory` SET `DefaultDir`=? WHERE `Directory`=?' @("wf-qa-$uid",'INSTALLDIR')
  foreach($t in 'Registry','RegLocator'){
   $id=if($t -eq 'Registry'){'Registry'}else{'Signature_'}
   $rows=@(Invoke-TestQuery ("SELECT ``$id``,``Root``,``Key`` FROM ``$t``") @() 3)
   foreach($r in $rows){
    if($t -eq 'RegLocator' -and $r[0] -eq 'WindowsBuildNumber' -and $r[1] -eq '2'){continue}
    if($r[1] -ne '1' -or !$r[2].StartsWith('Software\')){throw 'Unknown registry target'}
    $key=$base+'\'+$r[2].Substring(9)
    Invoke-TestQuery ("UPDATE ``$t`` SET ``Key``=? WHERE ``$id``=?") @($key,$r[0])
   }
  }
  if($FailTransaction){
   # Type 19 stops the test with an error after InstallExecute has run.
   # No executable custom actions or external commands are embedded.
   Invoke-TestQuery "INSERT INTO ``CustomAction`` (``Action``,``Type``,``Target``) VALUES ('WFTestStop',19,'WF-ROLLBACK-PROBE')"
   $execute=@(Invoke-TestQuery 'SELECT `Sequence` FROM `InstallExecuteSequence` WHERE `Action`=''InstallExecute''' @() 1)
   $remove=@(Invoke-TestQuery 'SELECT `Sequence` FROM `InstallExecuteSequence` WHERE `Action`=''RemoveExistingProducts''' @() 1)
   if($execute.Count -ne 1 -or $execute[0][0] -ne '4100' -or $remove.Count -ne 1 -or $remove[0][0] -ne '4200'){throw 'Missing file replacement checkpoint'}
   # Never inject a second failure into cleanup, maintenance or an uninstall.
   Invoke-TestQuery "INSERT INTO ``InstallExecuteSequence`` (``Action``,``Condition``,``Sequence``) VALUES ('WFTestStop',?,4150)" @('WFQAFAIL = "1" AND WFOLD AND NOT Installed AND NOT REMOVE')
  }
  [void](Invoke-InstallerApi $db 'Commit')
 }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($db)}
 # Reopen read-only. Verify the clone cannot use any live product or shell keys.
 $db=Invoke-InstallerApi $engine 'OpenDatabase' @([string]$path,0)
 try{
  $found=0
  foreach($r in @(Invoke-TestQuery 'SELECT `Property`,`Value` FROM `Property`' @() 2)){
   if($properties.ContainsKey($r[0])){
    if($properties[$r[0]] -ne $r[1]){throw 'Identity mismatch'}
    $found++
   }
   if($r[0] -eq 'ALLUSERS'){throw 'Machine scope not allowed'}
  }
  if($found -ne $properties.Count){throw 'Missing identifying properties'}
  foreach($r in @(Invoke-TestQuery 'SELECT `UpgradeCode` FROM `Upgrade`' @() 1)){if($r[0] -ne $family){throw 'Unisolated family'}}
  foreach($r in @(Invoke-TestQuery 'SELECT `Component`,`ComponentId`,`Directory_` FROM `Component`' @() 3)){
   if($r[1] -ne $components[$r[0]] -or $r[2] -ne 'INSTALLDIR'){throw 'Component identity mismatch'}
  }
  foreach($r in @(Invoke-TestQuery 'SELECT `Root`,`Key` FROM `Registry`' @() 2)){
   if($r[0] -ne '1' -or !$r[1].StartsWith($base+'\')){throw 'Unisolated registry target'}
  }
  foreach($r in @(Invoke-TestQuery 'SELECT `Signature_`,`Key` FROM `RegLocator`' @() 2)){
   if($r[0] -ne 'WindowsBuildNumber' -and !$r[1].StartsWith($base+'\')){throw 'Unisolated app search'}
  }
  foreach($r in @(Invoke-TestQuery 'SELECT `Directory_` FROM `Shortcut`' @() 1)){if($r[0] -ne 'INSTALLDIR'){throw 'Unisolated shortcut'}}
  foreach($r in @(Invoke-TestQuery 'SELECT `Name` FROM `_Tables`' @() 1)){
   if($r[0] -in 'ServiceInstall','ServiceControl','Environment','RemoveFile','MoveFiles','RemoveRegistry','Class','Extension','ProgId','TypeLib','SelfReg','IniFile','PublishComponent','BindImage'){throw 'Unanticipated system table'}
   if($r[0] -eq 'CustomAction'){
    $actions=@(Invoke-TestQuery 'SELECT `Action`,`Type`,`Source`,`Target` FROM `CustomAction`' @() 4 | ForEach-Object {$_ -join '|'})
    $allowed=@('UseLoginBranch|51|LoginBranch|Microsoft\Windows\CurrentVersion\Run')
    if($FailTransaction){$allowed+='WFTestStop|19||WF-ROLLBACK-PROBE'}
    if(Compare-Object $allowed $actions){throw 'Unexpected custom action'}
    if(!$FailTransaction){continue}
    $stop=@(Invoke-TestQuery 'SELECT `Condition` FROM `InstallExecuteSequence` WHERE `Action` = ''WFTestStop''' @() 1)
    if($stop.Count -ne 1 -or $stop[0][0] -ne 'WFQAFAIL = "1" AND WFOLD AND NOT Installed AND NOT REMOVE'){throw 'Unconditional fault injection is forbidden'}
   }
  }
 }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($db)}
 $hashes[$label]=(Get-FileHash -LiteralPath $path).Hash
 Write-Check "Verified isolation for $label $version $($products[$label])"
}
function Get-FixtureState([string]$label){
 [int](Invoke-InstallerApi $engine 'ProductState' @($products[$label]) 'GetProperty')
}
function Test-PackageCost([string]$package,[string]$target,[switch]$Custom,[switch]$CheckSearch){
 # Search only the redirected keys of verified isolated packages.
 $session=Invoke-InstallerApi $engine 'OpenPackage' @($package,1)
 try{
  if($CheckSearch){
   if([IO.Path]::GetDirectoryName($package) -ne $folder){throw 'Expected isolated package for AppSearch'}
   foreach($action in 'AppSearch','LaunchConditions'){
    $code=Invoke-InstallerApi $session 'DoAction' @($action)
    if($code -ne 1){throw "Isolated $action failed ($code)"}
   }
   $build=Invoke-InstallerApi $session 'Property' @('WFBUILD') 'GetProperty'
   if($build -notmatch '^\d+$' -or [int]$build -lt 10240){throw 'Missing or unsupported Windows build'}
   Write-Check "Verified AppSearch and LaunchConditions in $(Split-Path -Leaf $package), Windows build $build."
   if((Split-Path -Leaf $package) -eq 'faulty.msi'){
    foreach($case in @(@('','','',0),@('1','','',0),@('','old','',0),@('1','old','',1),@('1','old','ALL',0))){
     foreach($index in 0..2){
      $prop=@('WFQAFAIL','WFOLD','REMOVE')[$index]
      [void](Invoke-InstallerApi $session 'Property' @($prop,$case[$index]) 'SetProperty')
     }
     if((Invoke-InstallerApi $session 'EvaluateCondition' @('WFQAFAIL = "1" AND WFOLD AND NOT Installed AND NOT REMOVE')) -ne $case[3]){throw 'Unexpected fault condition'}
    }
    foreach($prop in 'WFQAFAIL','WFOLD','REMOVE'){[void](Invoke-InstallerApi $session 'Property' @($prop,'') 'SetProperty')}
    Write-Check 'Verified failure condition for clean install, upgrade and uninstall.'
   }
  }
  if($Custom){[void](Invoke-InstallerApi $session 'Property' @('INSTALLDIR',$target) 'SetProperty')}
  foreach($action in 'CostInitialize','FileCost','CostFinalize'){
   $code=Invoke-InstallerApi $session 'DoAction' @($action)
   if($code -ne 1){throw "Cost calculation failed for $action ($code)"}
  }
  $resolved=Invoke-InstallerApi $session 'TargetPath' @('INSTALLDIR') 'GetProperty'
  if($resolved.TrimEnd('\') -ne $target.TrimEnd('\')){throw "Cost calculation resolved an unexpected directory ($resolved)"}
  $mode=if($Custom){'custom Unicode path'}else{'default path'}
  Write-Check "Verified $mode by cost calculation in $(Split-Path -Leaf $package)"
 }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($session)}
}
function Invoke-TestInstall([string]$label,[string]$step,[int]$expected=0,[switch]$Uninstall,[switch]$NoShell){
 $path=Join-Path $folder "$label.msi"
 if((Get-FileHash -LiteralPath $path).Hash -ne $hashes[$label]){throw 'Changed package'}
 $log=Join-Path $folder "$step.log"
 if($Uninstall){$argument="/x $($products[$label])"}
 else{
  $argument="/i ""$path"" INSTALLDIR=""$install"""
  if(!$NoShell){$argument+=' WFEXPLORER=1'}
  if($label -eq 'faulty' -and $step -eq 'rollback'){$argument+=' WFQAFAIL=1'}
 }
 $argument+=" /qn /norestart REBOOT=ReallySuppress /L*v ""$log"""
 $p=Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList $argument -WindowStyle Hidden -Wait -PassThru
 Write-Check "$step exit=$($p.ExitCode), expected=$expected"
 if($p.ExitCode -ne $expected){throw "MSI operation $step failed. Inspect $log"}
 if($step -eq 'rollback'){
  $text=Get-Content -LiteralPath $log -Raw
  $stop=$text.IndexOf('WF-ROLLBACK-PROBE')
  if($stop -lt 0){throw 'Failure did not reach the rollback injection point'}
  if($PreviousVersion){
   foreach($leaf in 'PhotoRotator.exe','PhotoRotator.scr'){
    if($text.Substring(0,$stop) -notmatch ('FileCopy\([^\r\n]*'+[regex]::Escape($leaf))){throw "Missing actual file replacement for $leaf"}
   }
   Write-Check 'Installer executed both file copies before the injected failure.'
  }
 }
 if($step -eq 'downgrade' -and !(Select-String -LiteralPath $log -SimpleMatch '已经安装了更新版本' -Quiet)){throw 'Downgrade did not reach the newer-version check'}
}
function Assert-Fixture([string]$label,[bool]$shell){
 if((Get-FixtureState $label) -ne 5){throw "Not installed: $label"}
 $expectedDir=if($label -eq 'baseline'){$baselineDir}else{$dist}
 foreach($name in 'PhotoRotator.exe','PhotoRotator.scr'){
  if((Get-FileHash -LiteralPath (Join-Path $install $name)).Hash -ne (Get-FileHash -LiteralPath (Join-Path $expectedDir $name)).Hash){throw 'File mismatch'}
 }
 Write-Check "Verified $label EXE and SCR hashes $((Get-FileHash -LiteralPath (Join-Path $install 'PhotoRotator.exe')).Hash)"
 # The current ZIP is always present. Minimal verification kits omit the older ZIP.
 $zipPath=Join-Path $expectedDir 'WallpaperFlow-portable.zip'
 if($label -ne 'baseline' -or (Test-Path -LiteralPath $zipPath)){
  Add-Type -AssemblyName System.IO.Compression.FileSystem
  $zip=[IO.Compression.ZipFile]::OpenRead($zipPath)
  try{
   $seen=@{}
   foreach($entry in $zip.Entries){
    if($entry.FullName -eq 'portable.flag'){continue}
    if($entry.FullName -ne $entry.Name -or !$entry.Name -or $seen.ContainsKey($entry.Name)){throw 'Invalid portable file list'}
    $seen[$entry.Name]=$true
    $stream=$entry.Open()
    try{$expectedHash=(Get-FileHash -InputStream $stream).Hash}finally{$stream.Dispose()}
    $installedHash=(Get-FileHash -LiteralPath (Join-Path $install $entry.Name)).Hash
    if($installedHash -ne $expectedHash){throw "Installed payload mismatch: $($entry.Name)"}
   }
   if(Test-Path -LiteralPath (Join-Path $install 'portable.flag')){throw 'Installer enabled portable mode'}
   Write-Check "Verified all $($seen.Count) $label payload files against the corresponding ZIP."
  }finally{$zip.Dispose()}
 }
 $links=@(Get-ChildItem -LiteralPath $install -Filter '*.lnk')
 if($links.Count -ne 1){throw 'Missing shortcut'}
 $shellApi=New-Object -ComObject WScript.Shell
 try{
  $link=$shellApi.CreateShortcut($links[0].FullName)
  try{
   if($link.TargetPath -ne (Join-Path $install 'PhotoRotator.exe') -or $link.Arguments){throw 'Invalid shortcut'}
  }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($link)}
 }finally{[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($shellApi)}
 $stored=Get-ItemPropertyValue -LiteralPath "$regRoot\WallpaperFlow" -Name InstallDir
 if($stored.TrimEnd('\') -ne $install){throw 'Wrong install path'}
 foreach($ext in 'jpg','jpeg','png','bmp'){
  $command="$regRoot\Classes\SystemFileAssociations\.$ext\shell\WallpaperFlow\command"
  if((Test-Path -LiteralPath $command) -ne $shell){throw "Shell choice not respected for $ext"}
  if($shell -and (Get-Item -LiteralPath $command).GetValue('') -ne ('"'+$install+'\PhotoRotator.exe" --wallpaper "%1"')){throw 'Unexpected image command'}
 }
}
function Invoke-Lifecycle {
 foreach($name in $products.Keys){if((Get-FixtureState $name) -ne -1){throw 'Test product already exists'}}
 $runPath="$regRoot\Microsoft\Windows\CurrentVersion\Run"
 try {
  [void](New-Item -Path $runPath -Force)
  [void](New-ItemProperty -LiteralPath $runPath -Name PhotoRotator -Value '"C:\Previous\PhotoRotator.exe" --startup' -PropertyType String)
  Invoke-TestInstall baseline install
  Assert-Fixture baseline $true
  $expected='"'+$install+'\PhotoRotator.exe" --startup'
  if((Get-ItemPropertyValue -LiteralPath $runPath -Name PhotoRotator) -ne $expected){throw 'Login migration failed'}
  $keep=Join-Path $install 'unmanaged-user-file.txt'
  Set-Content -LiteralPath $keep -Value 'preserve' -Encoding ascii
  if($NormalOnly){
   Write-Check 'Normal lifecycle only. No rollback injection. This result does not certify rollback.'
  }else{
   Invoke-TestInstall faulty rollback 1603
   Assert-Fixture baseline $true
   if((Get-FixtureState faulty) -ne -1){throw 'Failed product still installed'}
   Write-Check 'Verified rollback to previous executable, screen saver, shortcut and private registry.'
  }
  Invoke-TestInstall newer upgrade
  Assert-Fixture newer $true
  if((Get-FixtureState baseline) -ne -1){throw 'Obsolete product still installed'}
  if((Get-ItemPropertyValue -LiteralPath $runPath -Name PhotoRotator) -ne $expected){throw 'Upgrade lost login setting'}
  Invoke-TestInstall baseline downgrade 1603
  Assert-Fixture newer $true
  Invoke-TestInstall newer uninstall -Uninstall
  if((Get-FixtureState newer) -ne -1 -or (Test-Path -LiteralPath (Join-Path $install 'PhotoRotator.exe'))){throw 'Incomplete uninstall'}
  if((Get-Content -LiteralPath $keep -Raw).Trim() -ne 'preserve'){throw 'Unmanaged file lost'}
  Invoke-TestInstall newer reinstall -NoShell
  Assert-Fixture newer $false
  if(Get-ItemPropertyValue -LiteralPath $runPath -Name PhotoRotator -ErrorAction SilentlyContinue){throw 'Unexpected startup registration'}
  if($runPath -ne "HKCU:\Software\WallpaperFlowQA-$uid\Microsoft\Windows\CurrentVersion\Run"){throw 'Expected isolated login key'}
  [void](New-Item -Path $runPath -Force)
  [void](New-ItemProperty -LiteralPath $runPath -Name PhotoRotator -Value $expected -PropertyType String)
  if((Get-ItemPropertyValue -LiteralPath $runPath -Name PhotoRotator) -ne $expected){throw 'Missing simulated login command'}
  Write-Check 'Enabled login after a clean installation in the private registry.'
  Invoke-TestInstall newer final-uninstall -Uninstall
  if(Get-ItemPropertyValue -LiteralPath $runPath -Name PhotoRotator -ErrorAction SilentlyContinue){throw 'Uninstall left the application login entry enabled after installation'}
  if(Get-ItemPropertyValue -LiteralPath "$regRoot\WallpaperFlow" -Name PhotoRotator -ErrorAction SilentlyContinue){throw 'Uninstall left the login ownership marker'}
  Write-Check 'Uninstall removed the login command enabled after installation.'
  Invoke-TestInstall newer separate-owner -NoShell
  Assert-Fixture newer $false
  $foreign='"C:\Other App\PhotoRotator.exe" --startup'
  [void](New-Item -Path $runPath -Force)
  [void](New-ItemProperty -LiteralPath $runPath -Name PhotoRotator -Value $foreign -PropertyType String)
  Invoke-TestInstall newer preserve-other -Uninstall
  if((Get-ItemPropertyValue -LiteralPath $runPath -Name PhotoRotator) -cne $foreign){throw 'Uninstall removed a different application login command'}
  if(Get-ItemPropertyValue -LiteralPath "$regRoot\WallpaperFlow" -Name PhotoRotator -ErrorAction SilentlyContinue){throw 'Ownership marker left after changed login command'}
  Write-Check 'Uninstall preserved a replacement login entry pointing to another path.'
  if((Get-Content -LiteralPath $keep -Raw).Trim() -ne 'preserve'){throw 'Unmanaged file lost'}
  if(@(Get-ChildItem -LiteralPath $install -Force).Count -ne 1){throw 'Unexpected installed files left behind'}
  Write-Check 'Verified payloads, private registry, shortcut, upgrade, downgrade guard, reinstall and preservation.'
 } finally {
  foreach($name in 'faulty','newer','baseline'){
   $state=Get-FixtureState $name
   Write-Check "Before cleanup $name state=$state"
   if($state -in 1,5){
    try{Invoke-TestInstall $name "cleanup-$name" -Uninstall}
    catch{Write-Check "Failed cleanup $name. $($_.Exception.Message)"}
   }
  }
  $pending=@($products.Keys|Where-Object {(Get-FixtureState $_) -ne -1})
  if($pending.Count){throw "Cleanup incomplete: $($pending -join ', ')"}
  if($regRoot -eq "HKCU:\Software\WallpaperFlowQA-$uid" -and $uid -match '^[0-9a-f]{32}$' -and (Test-Path -LiteralPath $regRoot)){
   Remove-Item -LiteralPath $regRoot -Recurse -Force
  }
  Write-Check 'All test product codes absent. Test registry subtree removed.'
 }
}
try{
 Write-Check "Source $($manifest.File) $($manifest.SHA256)"
 Write-Check "Test identity $uid"
 [void](Invoke-InstallerApi $engine 'UILevel' @(2) 'SetProperty')
 $currentRelease=Read-ReleaseDetails $source
 Write-Check 'Verified dialog bounds, keyboard navigation, install/cancel events, upgrade ranges and shutdown policy.'
 $oldVersion='1.0.1'
 $newVersion='1.0.2'
 if($PreviousVersion){
  $previousRelease=Read-ReleaseDetails $baselineSource
  $oldVersion=$previousRelease['ProductVersion']
  $newVersion=$currentRelease['ProductVersion']
  if([version]$oldVersion -ge [version]$newVersion -or $previousRelease['ProductCode'] -eq $currentRelease['ProductCode']){throw 'Invalid MSI version ordering or product identity'}
  Write-Check "Verified distinct archived payloads: $PreviousVersion -> $($manifest.Version), MSI $oldVersion -> $newVersion."
  Test-PackageCost $baselineSource $install -Custom
 }
 Test-PackageCost $source (Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\WallpaperFlow')
 Test-PackageCost $source $install -Custom
 New-Fixture baseline $oldVersion
 New-Fixture newer $newVersion
 New-Fixture faulty $newVersion -FailTransaction
 foreach($name in $products.Keys){
  if((Get-FixtureState $name) -ne -1){throw 'Test product already exists'}
  Test-PackageCost (Join-Path $folder "$name.msi") $install -Custom -CheckSearch
 }
 if($InstallIsolated){Invoke-Lifecycle}
 else{Write-Check 'Preflight only. No product installed.'}
 foreach($name in $products.Keys){
  $file=Join-Path $folder "$name.msi"
  if((Get-FileHash -LiteralPath $file).Hash -ne $hashes[$name]){throw 'Unexpected change in fixture'}
  Remove-Item -LiteralPath $file
 }
 if(!$InstallIsolated -and !(Get-ChildItem -LiteralPath $folder -Force)){Remove-Item -LiteralPath $folder}
 Write-Check 'PASS'
}finally{
 [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($engine)
 Write-Output "Test evidence: $report"
 if(Test-Path -LiteralPath $folder){Write-Output "Test folder: $folder"}
}
