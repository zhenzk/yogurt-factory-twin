# Build a clean, offline Studio runtime folder. This does not copy any instance database or credentials.
[CmdletBinding()]
param([Parameter(Mandatory=$true)][string]$OutputDir,[string]$SourceRoot=(Join-Path $PSScriptRoot '..'),[switch]$RequireTrustedStartup)
$ErrorActionPreference='Stop'
$src=(Resolve-Path -LiteralPath $SourceRoot).Path
$dst=[IO.Path]::GetFullPath($OutputDir)
$prefix=$src.TrimEnd([IO.Path]::DirectorySeparatorChar)+[IO.Path]::DirectorySeparatorChar
if($dst.Equals($src,[StringComparison]::OrdinalIgnoreCase) -or $dst.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase)){throw 'OutputDir must be outside the development checkout'}
if(Test-Path -LiteralPath $dst){throw 'OutputDir already exists; choose a new empty destination'}
$parent=Split-Path -Parent $dst
if(!(Test-Path -LiteralPath $parent -PathType Container)){throw 'Output parent must already exist'}
$parentInfo=Get-Item -LiteralPath $parent
if($parentInfo.Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Output parent must not be a reparse point'}
# Diagnose launch trust without executing either entry, changing policy, or
# altering origin streams. A build-host result cannot certify the target PC.
function Get-StudioStartupTrust([string]$Root,[string]$Name){
 $full=Join-Path $Root $Name
 $item=Get-Item -LiteralPath $full
 if($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)){throw "Unsafe startup script $Name"}
 $signature='Unknown';$zone='Unknown';$policy='Unknown';$result='NeedsReview'
 if([Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT){
  $policy=(Get-ExecutionPolicy).ToString()
  $signature=(Get-AuthenticodeSignature -LiteralPath $item.FullName).Status.ToString()
  try{
   $streams=Get-Item -LiteralPath $item.FullName -Stream '*' -ErrorAction Stop
   if($streams.Stream -contains 'Zone.Identifier'){
    $origin=Get-Content -LiteralPath $item.FullName -Raw -Stream 'Zone.Identifier' -ErrorAction Stop
    if($origin -match '(?im)^\s*ZoneId\s*=\s*(\d+)\s*$'){$zone=$Matches[1]}
   }else{$zone='None'}
  }catch{$zone='Unknown'}
  $remote=$zone -in @('3','4')
  if($policy -eq 'Restricted' -or ($signature -ne 'Valid' -and ($policy -eq 'AllSigned' -or ($policy -eq 'RemoteSigned' -and $remote)))){$result='Blocked'}
  elseif($signature -eq 'Valid' -and $policy -notin @('Unknown','Undefined')){$result='SignatureValid'}
 }
 [pscustomobject]@{Name=$Name;Policy=$policy;Signature=$signature;ZoneId=$zone;Result=$result}
}
$entryNames=@('start-platform.ps1','supervise-platform.ps1')
$sourceTrust=@($entryNames|ForEach-Object {Get-StudioStartupTrust $src $_})
if($RequireTrustedStartup -and @($sourceTrust|Where-Object {$_.Result -ne 'SignatureValid'}).Count){
 throw 'Startup trust preflight failed. Obtain IT-approved signed entry scripts and verify execution policy. No files were created.'
}
New-Item -ItemType Directory -Path $dst | Out-Null
$files=[Collections.Generic.List[object]]::new()
function Copy-ReleaseFile([string]$rel){
 if($rel -notmatch '^[A-Za-z0-9_.\/-]+$' -or $rel.Split('/') -contains '..' -or $rel.StartsWith('.') -or $rel -match '(^|/)(data|\.git|\.env)(/|$)' -or $rel -match '\.db(-wal|-shm)?$'){throw "Unsafe release path $rel"}
 $path=Join-Path $src ($rel.Replace('/',[IO.Path]::DirectorySeparatorChar));$info=Get-Item -LiteralPath $path -ErrorAction Stop
 if($info.PSIsContainer -or $info.Attributes -band [IO.FileAttributes]::ReparsePoint){throw "Not a regular source file: $rel"}
 $walk=$info.Directory
 while($walk -and !$walk.FullName.Equals($src,[StringComparison]::OrdinalIgnoreCase)){
   if($walk.Attributes -band [IO.FileAttributes]::ReparsePoint){throw "Source parent reparse point: $rel"}
   if(!$walk.FullName.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase)){throw "Source escaped: $rel"}
   $walk=$walk.Parent
 }
 if(!$walk){throw "Invalid source ancestry: $rel"}
 $target=Join-Path $dst ($rel.Replace('/',[IO.Path]::DirectorySeparatorChar));$tdir=Split-Path -Parent $target
 if(!(Test-Path -LiteralPath $tdir)){New-Item -ItemType Directory -Path $tdir -Force|Out-Null}
 Copy-Item -LiteralPath $info.FullName -Destination $target
 $actual=Get-FileHash -LiteralPath $target -Algorithm SHA256
 if($actual.Hash -ne (Get-FileHash -LiteralPath $info.FullName -Algorithm SHA256).Hash){throw "Copy checksum mismatch: $rel"}
 $files.Add([pscustomobject]@{Path=$rel;Bytes=(Get-Item -LiteralPath $target).Length;SHA256=$actual.Hash.ToLowerInvariant()})
}
function Write-SyntheticSeed([string]$rel,[string]$body){
 $target=Join-Path $dst ($rel.Replace('/',[IO.Path]::DirectorySeparatorChar));$tdir=Split-Path -Parent $target
 if(!(Test-Path -LiteralPath $tdir)){New-Item -ItemType Directory -Path $tdir -Force|Out-Null}
 [IO.File]::WriteAllText($target,$body,[Text.UTF8Encoding]::new($false))
 $files.Add([pscustomobject]@{Path=$rel;Bytes=(Get-Item -LiteralPath $target).Length;SHA256=(Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant()})
}
# Exact reviewed static paths come from the checked source table, not a directory-wide copy.
$go=Get-Content -LiteralPath (Join-Path $src 'cmd/twin/studio_static.go') -Raw -Encoding utf8
$paths=[Collections.Generic.HashSet[string]]::new([StringComparer]::Ordinal)
foreach($match in [regex]::Matches($go,'(?m)"(/[^"]+)":\s*true')){
 $r=$match.Groups[1].Value.TrimStart('/')
 if($r -notin @('config/bindings.json','config/datasource.json')){[void]$paths.Add($r)}
}
# The new UI bundles are enumerated by the generated Go allowlist.
$generated=Join-Path $src 'cmd/twin/studio_frontend_assets.go'
if(Test-Path -LiteralPath $generated){
 $reactGo=Get-Content -LiteralPath $generated -Raw -Encoding utf8
 $reactMatches=[regex]::Matches($reactGo,'studioStaticFiles\["(/ui/[A-Za-z0-9_-]+\.(?:js|css))"\]\s*=\s*true')
 if($reactMatches.Count -lt 1 -or $reactMatches.Count -ge 100){throw 'Generated React static file inventory invalid'}
 foreach($reactMatch in $reactMatches){[void]$paths.Add($reactMatch.Groups[1].Value.TrimStart('/'))}
}
$assetBlock=[regex]::Match($go,'(?s)var studioBuiltinNames = \[\]string\{(.*?)\}')
if(!$assetBlock.Success){throw 'Static builtin list not found'}
foreach($match in [regex]::Matches($assetBlock.Groups[1].Value,'"([a-z0-9_-]+)"')){
 $name=$match.Groups[1].Value
 [void]$paths.Add("assets/glb/$name.glb");[void]$paths.Add("assets/thumbnails/$name.png")
}
foreach($r in @('twin-platform.exe','studio-maint.exe','studio-blender-mcp.exe','start-platform.ps1','supervise-platform.ps1','tools/studio_ai_build.py','README.md','STUDIO_README.md','DEPLOY_FACTORY.md','docs/STABILITY_RUNBOOK.md','docs/PRIVATE_CONFIGURATION.md','docs/DASHBOARD_DESIGN.md','docs/SIMULATION_ASSET_SOURCES.md','docs/SIMULATION_ACCEPTANCE.md')){[void]$paths.Add($r)}
# Only explicitly declared builtins may have b64 source fallback. Preserve real binary where present.
foreach($r in ($paths | Sort-Object)){
 if(!(Test-Path -LiteralPath (Join-Path $src $r)) -and $r -match '^assets/(?:glb/[a-z0-9_-]+\.glb|textures/[a-z0-9_-]+\.jpg|thumbnails/region-[a-z0-9_-]+\.png)$' -and (Test-Path -LiteralPath (Join-Path $src ($r+'.b64')))){
   Copy-ReleaseFile ($r+'.b64')
 }else{Copy-ReleaseFile $r}
}
# Old compatibility endpoints are not a source of real factory data. Deliberately do not copy historical seed files.
Write-SyntheticSeed 'config/bindings.json' '{"bindings":[]}'
Write-SyntheticSeed 'config/datasource.json' '{"mode":"mock"}'
$startupTrust=@($entryNames|ForEach-Object {Get-StudioStartupTrust $dst $_})
$trustText=foreach($check in $startupTrust){
 $line="$($check.Name)  $($check.Result)  Policy=$($check.Policy)  Signature=$($check.Signature)  ZoneId=$($check.ZoneId)"
 if($check.Result -ne 'SignatureValid'){Write-Warning ("Startup preflight requires IT review. "+$line)}
 $line
}
if($RequireTrustedStartup -and @($startupTrust|Where-Object {$_.Result -ne 'SignatureValid'}).Count){
 throw 'Packaged entry verification failed. Do not distribute this output.'
}
$startNote=@'
先核对以下启动预检和目标机策略。Blocked 表示预计被阻止，NeedsReview 表示需 IT 审核。请使用厂方批准的签名或可信分发方式，禁止降低执行策略。SignatureValid 仅表示构建机签名检查通过，目标机仍须实测。
{0}
数字孪生工厂 Studio 离线运行目录（仅本地启动）
只有目标机信任检查通过后，才可在本目录的 PowerShell 中运行 .\start-platform.ps1 -Visit -Db .\data\studio.db
默认生产模式127.0.0.1；按提示配置不同的管理/业务查看口令，不写入日志。未接真实数据不显示模拟值。请先读 STUDIO_README.md、docs/STABILITY_RUNBOOK.md、docs/PRIVATE_CONFIGURATION.md、docs/DASHBOARD_DESIGN.md、docs/SIMULATION_ACCEPTANCE.md。
此包不含正式SQLite数据、凭据、历史工厂绑定、审批或真实生产配置。旧示例兼容种子为清空的合成默认值；Studio显式 -Demo 可验证独立模拟组态，不代表真实采集。
仅需要已兼容Windows系统/本地浏览器；Blender为AI生成单模型的可选本地依赖，真实AI提供商须另行明确配置授权；现有GLB显示不依赖AI或Blender。不要启动公网LAN，不注册服务。
升级请使用一致性快照与独立新目录/恢复演练，保留原实例。运行文件SHA见 OFFLINE-MANIFEST.json；完整性清单不等于数字签名。
'@
Write-SyntheticSeed 'OFFLINE-START.txt' ($startNote -f ($trustText -join [Environment]::NewLine))
$main=Get-Content -LiteralPath (Join-Path $src 'cmd/twin/main.go') -Raw -Encoding utf8
$version=[regex]::Match($main,'StudioVersion\s*=\s*"([^"]+)"').Groups[1].Value
$manifest=[ordered]@{Format='studio-offline-runtime';ManifestVersion=1;StudioVersion=$version;BuiltAtUTC=[DateTime]::UtcNow.ToString('o');StartupPreflight=$startupTrust;ContainsInstanceDatabase=$false;ContainsConfiguredCredentials=$false;Files=@($files | Sort-Object Path)}
[IO.File]::WriteAllText((Join-Path $dst 'OFFLINE-MANIFEST.json'),($manifest|ConvertTo-Json -Depth 6),[Text.UTF8Encoding]::new($false))
Write-Output ($manifest|ConvertTo-Json -Depth 6)
