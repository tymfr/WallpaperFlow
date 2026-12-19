# Build a self-contained, per-user Windows Installer package with the native MSI engine.
[CmdletBinding()]
param(
 [Parameter(Mandatory)][string]$SourceDir,
 [Parameter(Mandatory)][string]$Output,
 [Parameter(Mandatory)][string]$Version,
 [string[]]$Documentation=@()
)
$ErrorActionPreference='Stop'
if ($Version -notmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-beta\.(0|[1-9][0-9]?))?$') { throw 'Invalid product version' }
$iteration=if ($Matches[4]) {[int]$Matches[4]} else {99}
if ([int]$Matches[1] -gt 255 -or [int]$Matches[2] -gt 255 -or [int]$Matches[3] -gt 654 -or ($Matches[4] -and $iteration -ge 99)) { throw 'Version outside MSI limits' }
$msiVersion='{0}.{1}.{2}' -f $Matches[1],$Matches[2],(100*[int]$Matches[3]+$iteration)
$SourceDir=(Resolve-Path -LiteralPath $SourceDir).Path
$Output=$ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Output)
if (Test-Path -LiteralPath $Output) {throw "Destination exists $Output"}
$work=Join-Path ([IO.Path]::GetTempPath()) ('wf-msi-'+[guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($work)
function Invoke-MsiCall($Object,[string]$Name,[object[]]$Arguments=@(),[string]$Operation='InvokeMethod') {
 $Object.GetType().InvokeMember($Name,$Operation,$null,$Object,$Arguments)
}
function Invoke-MsiQuery([string]$Sql,[object[]]$Values=@()) {
 $query=Invoke-MsiCall $database 'OpenView' @($Sql)
 try {
  if ($Values.Count -eq 0) { [void](Invoke-MsiCall $query 'Execute'); return }
  $record=Invoke-MsiCall $engine 'CreateRecord' @($Values.Count)
  for($i=0;$i -lt $Values.Count;$i++){
   $v=$Values[$i]
   if ($null -eq $v) {continue}
   if ($v -is [int]) {[void](Invoke-MsiCall $record 'IntegerData' @(($i+1),$v) 'SetProperty')}
   elseif ($v -is [IO.FileInfo]) {[void](Invoke-MsiCall $record 'SetStream' @(($i+1),$v.FullName))}
   else {[void](Invoke-MsiCall $record 'StringData' @(($i+1),[string]$v) 'SetProperty')}
  }
  [void](Invoke-MsiCall $query 'Execute' @($record))
 } catch {throw "$Sql  $($_.Exception.Message)"}
 finally {
  [void](Invoke-MsiCall $query 'Close')
  [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($query)
  if($null -ne $record){[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($record)}
 }
}
$insert=@{}
function New-MsiTable([string]$Name,[string]$Columns,[string]$Keys) {
 $fields=@(); $columnNames=@(); $question=@()
 foreach ($col in $Columns.Split(',')){
  $parts=$col.Trim().Split(' ',2)
  $n=([char]96).ToString()+$parts[0]+([char]96).ToString()
  $fields+=$n+' '+$parts[1]
  $columnNames+=$n
  $question+='?'
 }
 $pk=($Keys.Split(',') | ForEach-Object {([char]96).ToString()+$_+([char]96).ToString()}) -join ','
 $table=([char]96).ToString()+$Name+([char]96).ToString()
 Invoke-MsiQuery "CREATE TABLE $table ($($fields -join ',') PRIMARY KEY $pk)"
 $insert[$Name]="INSERT INTO $table ($($columnNames -join ',')) VALUES ($($question -join ','))"
}
function Add-MsiRow([string]$Table,[object[]]$Values) { Invoke-MsiQuery $insert[$Table] $Values }
function New-MsiCode { [guid]::NewGuid().ToString('B').ToUpperInvariant() }

$upgrade='{25A90E75-3F12-4641-BF58-DB59186A4080}'
$product=New-MsiCode
$payload=[ordered]@{FlowEXE='PhotoRotator.exe';FlowSCR='PhotoRotator.scr';HelpText='README.md';UpdateHelp='release.md';CatalogHelp='catalog.md';RenderHelp='render.md';AutomationHelp='automation.md'}
foreach($name in $Documentation){
 if ($payload.Values -contains $name) {continue}
 if ($name -ne [IO.Path]::GetFileName($name) -or [IO.Path]::GetExtension($name) -notin '.md','.png') {throw "Unexpected documentation file $name"}
 $payload['Document'+$payload.Count]=$name
}
Push-Location -LiteralPath $work
try {
 $ddf=@('.OPTION EXPLICIT','.Set CabinetNameTemplate=payload.cab','.Set DiskDirectoryTemplate=.','.Set Cabinet=on','.Set Compress=on','.Set CompressionType=LZX','.Set CompressionMemory=21','.Set MaxDiskSize=0','.Set MaxCabinetSize=0')
 foreach ($id in $payload.Keys) {
  Copy-Item -LiteralPath (Join-Path $SourceDir $payload[$id]) -Destination (Join-Path $work $id)
  $ddf+=$id
 }
 Set-Content -LiteralPath '.\payload.ddf' -Value $ddf -Encoding ascii
 & "$env:SystemRoot\System32\makecab.exe" /V0 /F payload.ddf | Out-Null
 if ($LASTEXITCODE -ne 0) {throw 'MSI cabinet compression failed'}
 $engine=New-Object -ComObject WindowsInstaller.Installer
 $database=Invoke-MsiCall $engine 'OpenDatabase' @($Output,[int]3)
 # Database code page must be initialized before inserting localized rows.
 [IO.File]::WriteAllText((Join-Path $work 'codepage.idt'),([string]::Join([Environment]::NewLine,@('','',('936'+[char]9+'_ForceCodepage'),''))),[Text.Encoding]::ASCII)
 [void](Invoke-MsiCall $database 'Import' @([string]$work,'codepage.idt'))
 $summary=Invoke-MsiCall $database 'SummaryInformation' @(20) 'GetProperty'
 foreach($pair in @(@(1,936),@(2,'Installation Database'),@(3,'WallpaperFlow'),@(4,'WallpaperFlow'),@(7,'x64;2052'),@(9,(New-MsiCode)),@(14,500),@(15,10),@(18,'WallpaperFlow'),@(19,2))){
  [void](Invoke-MsiCall $summary 'Property' $pair 'SetProperty')
 }
 [void](Invoke-MsiCall $summary 'Persist')
 New-MsiTable Property 'Property CHAR(72) NOT NULL,Value CHAR(0) NOT NULL LOCALIZABLE' Property
 $properties=@{
  ProductCode=$product; UpgradeCode=$upgrade; ProductName='拾景 · WallpaperFlow'; ProductLanguage='2052'; ProductVersion=$msiVersion
  Manufacturer='WallpaperFlow'; INSTALLLEVEL='1'; ARPNOMODIFY='1'; ARPNOREPAIR='1'; ARPCOMMENTS="拾景 · WallpaperFlow $Version"
  DefaultUIFont='Body'; SecureCustomProperties='WFOLD;WFNEW;INSTALLDIR;WFEXPLORER;WFLOGIN;WFOWNER;WFBUILD'; MSIRESTARTMANAGERCONTROL='DisableShutdown'
  LoginBranch='WallpaperFlow'
  StartQuote='"'; StartTail='\PhotoRotator.exe" --startup'
 }
 foreach ($k in $properties.Keys){ Add-MsiRow Property @($k,$properties[$k]) }
 # Reuse the actual program icon for Windows' installed-apps list.
 Add-Type -AssemblyName System.Drawing
 $icon=[Drawing.Icon]::ExtractAssociatedIcon((Join-Path $SourceDir 'PhotoRotator.exe'))
 if ($null -ne $icon) {
  $stream=[IO.File]::Create((Join-Path $work 'wallpaper.ico'))
  try{$icon.Save($stream)}finally{$stream.Dispose();$icon.Dispose()}
  New-MsiTable Icon 'Name CHAR(72) NOT NULL,Data OBJECT NOT NULL' Name
  Add-MsiRow Icon @('WallpaperFlow.ico',(Get-Item -LiteralPath '.\wallpaper.ico'))
  Add-MsiRow Property @('ARPPRODUCTICON','WallpaperFlow.ico')
 }
 New-MsiTable Directory 'Directory CHAR(72) NOT NULL,Directory_Parent CHAR(72),DefaultDir CHAR(255) NOT NULL LOCALIZABLE' Directory
 Add-MsiRow Directory @('TARGETDIR',$null,'SourceDir')
 Add-MsiRow Directory @('LocalAppDataFolder','TARGETDIR','.')
 Add-MsiRow Directory @('ProgramsRoot','LocalAppDataFolder','Programs')
 Add-MsiRow Directory @('INSTALLDIR','ProgramsRoot','WPFLOW|WallpaperFlow')
 Add-MsiRow Directory @('ProgramMenuFolder','TARGETDIR','.')
 New-MsiTable Feature 'Feature CHAR(38) NOT NULL,Feature_Parent CHAR(38),Title CHAR(64) LOCALIZABLE,Description CHAR(255) LOCALIZABLE,Display SHORT,Level SHORT NOT NULL,Directory_ CHAR(72),Attributes SHORT NOT NULL' Feature
 Add-MsiRow Feature @('Main',$null,'WallpaperFlow',$null,1,1,'INSTALLDIR',0)
 New-MsiTable Component 'Component CHAR(72) NOT NULL,ComponentId CHAR(38),Directory_ CHAR(72) NOT NULL,Attributes SHORT NOT NULL,Condition CHAR(255),KeyPath CHAR(72)' Component
 New-MsiTable FeatureComponents 'Feature_ CHAR(38) NOT NULL,Component_ CHAR(72) NOT NULL' 'Feature_,Component_'
 New-MsiTable File 'File CHAR(72) NOT NULL,Component_ CHAR(72) NOT NULL,FileName CHAR(255) NOT NULL LOCALIZABLE,FileSize LONG NOT NULL,Version CHAR(72),Language CHAR(20),Attributes SHORT,Sequence SHORT NOT NULL' File
 $seq=0
 foreach ($id in $payload.Keys) {
  $seq++
  $f=Get-Item -LiteralPath (Join-Path $work $id)
  $name=$payload[$id]
  $short='FILE'+$seq+[IO.Path]::GetExtension($name)
  $guid=('{A44860D0-6D42-404E-98F9-20C0000'+$seq.ToString('00000')+'}')
  if ($id.StartsWith('Document')) {
   $digest=[Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes("WallpaperFlow/Help/$name"))
   $guid=[guid]::new([byte[]]$digest[0..15]).ToString('B').ToUpperInvariant()
  }
  Add-MsiRow Component @($id,$guid,'INSTALLDIR',256,$null,$id)
  Add-MsiRow FeatureComponents @('Main',$id)
  $fileVersion=$null
  if($id -in 'FlowEXE','FlowSCR'){
   $info=[Diagnostics.FileVersionInfo]::GetVersionInfo($f.FullName)
   if($info.ProductVersion -ne $Version){throw "Unexpected file version for $name"}
   $fileVersion='{0}.{1}.{2}.{3}' -f $info.FileMajorPart,$info.FileMinorPart,$info.FileBuildPart,$info.FilePrivatePart
  }
  Add-MsiRow File @($id,$id,"$short|$name",[int]$f.Length,$fileVersion,$null,512,$seq)
 }
 New-MsiTable Media 'DiskId SHORT NOT NULL,LastSequence SHORT NOT NULL,DiskPrompt CHAR(64) LOCALIZABLE,Cabinet CHAR(255),VolumeLabel CHAR(32),Source CHAR(72)' DiskId
 Add-MsiRow Media @(1,$seq,$null,'#payload.cab',$null,$null)
 $insert['_Streams']='INSERT INTO _Streams (Name,Data) VALUES (?,?)'
 Add-MsiRow '_Streams' @('payload.cab',(Get-Item -LiteralPath '.\payload.cab'))
 New-MsiTable Registry 'Registry CHAR(72) NOT NULL,Root SHORT NOT NULL,Key CHAR(255) NOT NULL LOCALIZABLE,Name CHAR(255) LOCALIZABLE,Value CHAR(0) LOCALIZABLE,Component_ CHAR(72) NOT NULL' Registry
 Add-MsiRow Component @('Menu','{E7FA54A6-D455-4043-95A9-62B571227EC1}','ProgramMenuFolder',260,$null,'InstallPath')
 Add-MsiRow FeatureComponents @('Main','Menu')
 Add-MsiRow Registry @('InstallPath',1,'Software\WallpaperFlow','InstallDir','[INSTALLDIR]','Menu')
 # Migrate only an enabled entry in the exact format generated by our app.
 # Never execute any text obtained from the registry.
 $runKey='Software\Microsoft\Windows\CurrentVersion\Run'
 # Both rows belong to an always-installed component. Inactive login targets
 # the same private marker, never the Run key. When the app enables login
 # later, uninstall removes that value only if it still matches the marker.
 Add-MsiRow Registry @('LoginOwner',1,'Software\WallpaperFlow','PhotoRotator','"[#FlowEXE]" --startup','Menu')
 Add-MsiRow Registry @('LoginValue',1,'Software\[LoginBranch]','PhotoRotator','"[#FlowEXE]" --startup','Menu')
 New-MsiTable CustomAction 'Action CHAR(72) NOT NULL,Type SHORT NOT NULL,Source CHAR(72),Target CHAR(0) LOCALIZABLE' Action
 # Type 51 assigns a fixed property string. Nothing is executed.
 Add-MsiRow CustomAction @('UseLoginBranch',51,'LoginBranch','Microsoft\Windows\CurrentVersion\Run')
 $loginCondition='WFLOGIN AND WFLOGIN ~<< StartQuote AND WFLOGIN ~>> StartTail AND ((NOT Installed AND NOT REMOVE AND NOT WFOWNER) OR (WFOWNER AND WFLOGIN ~= WFOWNER))'
 Add-MsiRow Component @('ShellMenu','{686D387D-408A-43CA-9F82-5FEF532889E8}','INSTALLDIR',260,'WFEXPLORER = "1"','ShellEnabled')
 Add-MsiRow FeatureComponents @('Main','ShellMenu')
 Add-MsiRow Registry @('ShellEnabled',1,'Software\WallpaperFlow','ExplorerMenu','1','ShellMenu')
 foreach ($ext in 'jpg','jpeg','png','bmp') {
  $verb="Software\Classes\SystemFileAssociations\.$ext\shell\WallpaperFlow"
  Add-MsiRow Registry @("Verb$ext",1,$verb,$null,'用拾景设为壁纸','ShellMenu')
  Add-MsiRow Registry @("Icon$ext",1,$verb,'Icon','"[#FlowEXE]",0','ShellMenu')
  Add-MsiRow Registry @("Single$ext",1,$verb,'MultiSelectModel','Single','ShellMenu')
  Add-MsiRow Registry @("Command$ext",1,"$verb\command",$null,'"[#FlowEXE]" --wallpaper "%1"','ShellMenu')
 }
 # AppSearch probes Signature even for registry-only raw values. Keep the
 # table empty so these locators return values, not matched file paths.
 New-MsiTable Signature 'Signature CHAR(72) NOT NULL,FileName CHAR(255) NOT NULL,MinVersion CHAR(20),MaxVersion CHAR(20),MinSize LONG,MaxSize LONG,MinDate LONG,MaxDate LONG,Languages CHAR(255)' Signature
 New-MsiTable RegLocator 'Signature_ CHAR(72) NOT NULL,Root SHORT NOT NULL,Key CHAR(255) NOT NULL,Name CHAR(255),Type SHORT' Signature_
 Add-MsiRow RegLocator @('PastLocation',1,'Software\WallpaperFlow','InstallDir',18)
 Add-MsiRow RegLocator @('PastExplorer',1,'Software\WallpaperFlow','ExplorerMenu',18)
 Add-MsiRow RegLocator @('ExistingLogin',1,$runKey,'PhotoRotator',18)
 Add-MsiRow RegLocator @('OwnedLogin',1,'Software\WallpaperFlow','PhotoRotator',18)
 Add-MsiRow RegLocator @('WindowsBuildNumber',2,'SOFTWARE\Microsoft\Windows NT\CurrentVersion','CurrentBuildNumber',18)
 New-MsiTable AppSearch 'Property CHAR(72) NOT NULL,Signature_ CHAR(72) NOT NULL' 'Property,Signature_'
 Add-MsiRow AppSearch @('INSTALLDIR','PastLocation')
 Add-MsiRow AppSearch @('WFEXPLORER','PastExplorer')
 Add-MsiRow AppSearch @('WFLOGIN','ExistingLogin')
 Add-MsiRow AppSearch @('WFOWNER','OwnedLogin')
 Add-MsiRow AppSearch @('WFBUILD','WindowsBuildNumber')
 New-MsiTable Shortcut 'Shortcut CHAR(72) NOT NULL,Directory_ CHAR(72) NOT NULL,Name CHAR(128) NOT NULL LOCALIZABLE,Component_ CHAR(72) NOT NULL,Target CHAR(72) NOT NULL,Arguments CHAR(255),Description CHAR(255) LOCALIZABLE,Hotkey SHORT,Icon_ CHAR(72),IconIndex SHORT,ShowCmd SHORT,WkDir CHAR(72)' Shortcut
 Add-MsiRow Shortcut @('MenuLink','ProgramMenuFolder','WPFLOW|拾景 · WallpaperFlow','Menu','[#FlowEXE]',$null,'拾景 · WallpaperFlow',$null,$null,$null,1,'INSTALLDIR')
 New-MsiTable Upgrade 'UpgradeCode CHAR(38) NOT NULL,VersionMin CHAR(20),VersionMax CHAR(20),Language CHAR(255),Attributes LONG NOT NULL,Remove CHAR(255),ActionProperty CHAR(72) NOT NULL' 'UpgradeCode,VersionMin,VersionMax,Language,Attributes'
 Add-MsiRow Upgrade @($upgrade,$null,$msiVersion,$null,512,$null,'WFOLD')
 Add-MsiRow Upgrade @($upgrade,$msiVersion,$null,$null,2,$null,'WFNEW')
 New-MsiTable LaunchCondition 'Condition CHAR(255) NOT NULL,Description CHAR(255) NOT NULL LOCALIZABLE' Condition
 Add-MsiRow LaunchCondition @('Installed OR NOT WFNEW','已经安装了更新版本。')
 Add-MsiRow LaunchCondition @('Installed OR (VersionNT64 AND WFBUILD AND WFBUILD >= 10240)','请使用 64 位 Windows 10 或更新系统。')
 New-MsiTable TextStyle 'TextStyle CHAR(72) NOT NULL,FaceName CHAR(32) NOT NULL,Size SHORT NOT NULL,Color LONG,StyleBits SHORT' TextStyle
 Add-MsiRow TextStyle @('Body','Microsoft YaHei UI',9,4476442,0)
 Add-MsiRow TextStyle @('Hero','Microsoft YaHei UI',15,6846728,1)
 New-MsiTable Dialog 'Dialog CHAR(72) NOT NULL,HCentering SHORT NOT NULL,VCentering SHORT NOT NULL,Width SHORT NOT NULL,Height SHORT NOT NULL,Attributes LONG,Title CHAR(128) LOCALIZABLE,Control_First CHAR(50) NOT NULL,Control_Default CHAR(50),Control_Cancel CHAR(50)' Dialog
 Add-MsiRow Dialog @('Welcome',50,50,378,211,3,'安装拾景 · WallpaperFlow','Install','Install','Cancel')
 New-MsiTable Control 'Dialog_ CHAR(72) NOT NULL,Control CHAR(50) NOT NULL,Type CHAR(20) NOT NULL,X SHORT NOT NULL,Y SHORT NOT NULL,Width SHORT NOT NULL,Height SHORT NOT NULL,Attributes LONG,Property CHAR(72),Text CHAR(0) LOCALIZABLE,Control_Next CHAR(50),Help CHAR(50) LOCALIZABLE' 'Dialog_,Control'
 Add-MsiRow Control @('Welcome','Heading','Text',18,13,343,25,3,$null,'{\Hero}拾景 · WallpaperFlow',$null,$null)
 Add-MsiRow Control @('Welcome','Caption','Text',19,45,342,30,3,$null,"版本 $Version    ·    为当前用户安装，保留图片和设置。",$null,$null)
 Add-MsiRow Control @('Welcome','Location','Text',19,76,338,16,3,$null,'安装位置    可直接修改下方路径',$null,$null)
 Add-MsiRow Control @('Welcome','Path','PathEdit',19,95,340,20,3,'INSTALLDIR',$null,'Explorer',$null)
 New-MsiTable CheckBox 'Property CHAR(72) NOT NULL,Value CHAR(255)' Property
 Add-MsiRow CheckBox @('WFEXPLORER','1')
 Add-MsiRow Control @('Welcome','Explorer','CheckBox',19,121,336,19,3,'WFEXPLORER','在资源管理器右键菜单添加“用拾景设为壁纸”','Install',$null)
 Add-MsiRow Control @('Welcome','Hint','Text',19,145,342,20,3,$null,'更新前请退出旧版。原有开机启动项会随安装路径迁移。',$null,$null)
 Add-MsiRow Control @('Welcome','Install','PushButton',169,171,112,25,3,$null,'一键安装','Cancel',$null)
 Add-MsiRow Control @('Welcome','Cancel','PushButton',291,171,68,25,3,$null,'取消','Path',$null)
 New-MsiTable ControlEvent 'Dialog_ CHAR(72) NOT NULL,Control_ CHAR(50) NOT NULL,Event CHAR(50) NOT NULL,Argument CHAR(255) NOT NULL,Condition CHAR(255),Ordering SHORT' 'Dialog_,Control_,Event,Argument,Condition'
 Add-MsiRow ControlEvent @('Welcome','Install','SetTargetPath','INSTALLDIR','1',1)
 Add-MsiRow ControlEvent @('Welcome','Install','EndDialog','Return','1',2)
 Add-MsiRow ControlEvent @('Welcome','Cancel','EndDialog','Exit','1',1)
 # Only the explicit finish-page button launches the installed application.
 Add-MsiRow CustomAction @('OpenApp',210,'FlowEXE',$null)
 Add-MsiRow Dialog @('Complete',50,50,354,138,3,'拾景 · WallpaperFlow','Open','Open','Done')
 Add-MsiRow Control @('Complete','Heading','Text',18,14,320,24,3,$null,'{\Hero}拾景已安装',$null,$null)
 Add-MsiRow Control @('Complete','Caption','Text',19,48,318,36,3,$null,'选择图片目录，设置轮换间隔，即可开始。已有配置会继续沿用。',$null,$null)
 Add-MsiRow Control @('Complete','Open','PushButton',166,96,170,24,3,$null,'打开拾景，设置第一张壁纸','Done',$null)
 Add-MsiRow Control @('Complete','Done','PushButton',54,96,102,24,3,$null,'稍后打开','Open',$null)
 Add-MsiRow ControlEvent @('Complete','Open','DoAction','OpenApp','1',1)
 Add-MsiRow ControlEvent @('Complete','Open','EndDialog','Return','1',2)
 Add-MsiRow ControlEvent @('Complete','Done','EndDialog','Return','1',1)
 foreach ($table in @('InstallUISequence','InstallExecuteSequence','AdminExecuteSequence')){
  New-MsiTable $table 'Action CHAR(72) NOT NULL,Condition CHAR(255),Sequence SHORT' Action
  if ($table -ne 'AdminExecuteSequence'){
   Add-MsiRow $table @('FindRelatedProducts',$null,25)
   Add-MsiRow $table @('AppSearch',$null,50)
   Add-MsiRow $table @('LaunchConditions',$null,100)
  }
  Add-MsiRow $table @('CostInitialize',$null,800)
  Add-MsiRow $table @('FileCost',$null,900)
  Add-MsiRow $table @('CostFinalize',$null,1000)
  if ($table -eq 'InstallUISequence'){
   Add-MsiRow $table @('Welcome','NOT Installed',1200)
   Add-MsiRow $table @('ExecuteAction',$null,1300)
   Add-MsiRow $table @('Complete','NOT REMOVE',-1)
  } else {
   Add-MsiRow $table @('InstallValidate',$null,1400)
   Add-MsiRow $table @('InstallInitialize',$null,1500)
   if ($table -eq 'InstallExecuteSequence'){
    Add-MsiRow $table @('UseLoginBranch',$loginCondition,1450)
    # Preserve the previous registration until the new files are in place.
    Add-MsiRow $table @('InstallExecute','WFOLD AND NOT Installed AND NOT REMOVE',4100)
    Add-MsiRow $table @('RemoveExistingProducts','WFOLD AND NOT Installed AND NOT REMOVE',4200)
    Add-MsiRow $table @('ProcessComponents',$null,1600)
    Add-MsiRow $table @('UnpublishFeatures',$null,1800)
    Add-MsiRow $table @('RemoveRegistryValues',$null,2600)
    Add-MsiRow $table @('RemoveShortcuts',$null,3200)
    Add-MsiRow $table @('RemoveFiles',$null,3500)
    Add-MsiRow $table @('CreateShortcuts',$null,4500)
    Add-MsiRow $table @('WriteRegistryValues',$null,5000)
    Add-MsiRow $table @('RegisterUser',$null,6000)
    Add-MsiRow $table @('RegisterProduct',$null,6100)
    Add-MsiRow $table @('PublishFeatures',$null,6300)
    Add-MsiRow $table @('PublishProduct',$null,6400)
   } else {
    Add-MsiRow $table @('InstallAdminPackage',$null,3900)
   }
   Add-MsiRow $table @('InstallFiles',$null,4000)
   Add-MsiRow $table @('InstallFinalize',$null,6600)
  }
 }
 [void](Invoke-MsiCall $database 'Commit')
}finally{
 foreach ($obj in @($summary,$database,$engine)){if($null -ne $obj){[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($obj)}}
 Pop-Location
 if ((Split-Path -Parent $work) -eq [IO.Path]::GetTempPath().TrimEnd('\') -and (Split-Path -Leaf $work) -match '^wf-msi-[a-f0-9]{32}$') {Remove-Item -LiteralPath $work -Recurse -Force}
}
