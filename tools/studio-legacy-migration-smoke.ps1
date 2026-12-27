
[CmdletBinding()]
param([int]$Port=18987,[int]$RestorePort=18988,[string]$CurrentExe="",[string]$MaintExe="",[string]$OldRoot="")
$ErrorActionPreference='Stop'
$project=(Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$old=if($OldRoot){(Resolve-Path -LiteralPath $OldRoot).Path}else{Join-Path (Split-Path -Parent $project) '3D-platform-v07-backup'}
$fixture=Join-Path $env:TEMP ('studio10-legacy-migrate-'+[guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $fixture|Out-Null
$env:TWIN_STUDIO_MODE='production';$env:TWIN_ADMIN_TOKEN='fixture-admin-migration-only';$env:TWIN_VIEW_TOKEN='fixture-viewer-migration-only';$env:TWIN_AI_ALLOW_LOOPBACK='0';$env:RENDER=''
$headers=@{'X-Twin-Token'=$env:TWIN_ADMIN_TOKEN}
$base='http://127.0.0.1:'+$Port;$rbase='http://127.0.0.1:'+$RestorePort
$maint=if($MaintExe){(Resolve-Path -LiteralPath $MaintExe).Path}else{Join-Path $project 'studio-maint.exe'}
$oldDb=Join-Path $fixture 'v07.db';$backup=Join-Path $fixture 'v07-snapshot.db';$newDb=Join-Path $fixture 'v10.db';$visitBackup=Join-Path $fixture 'v10-visit.db';$restoredDb=Join-Path $fixture 'restored-visit.db'
$checks=[Collections.Generic.List[string]]::new();$ps=$null;$rs=$null
function Pass($x){$checks.Add($x);Write-Host ('PASS '+$x)}
function Assert($condition,$message){if(!$condition){throw $message}}
function Req($uri,$method='GET',$data=$null,$auth=$true){$params=@{Uri=$uri;Method=$method;TimeoutSec=10};if($auth){$params.Headers=$headers};if($null-ne$data){$params.ContentType='application/json';$params.Body=$data|ConvertTo-Json -Depth 20 -Compress};Invoke-RestMethod @params}
function Status($uri){try{(Invoke-WebRequest -Uri $uri -TimeoutSec 5 -UseBasicParsing).StatusCode}catch{if($_.Exception.Response){[int]$_.Exception.Response.StatusCode}else{throw}}}
function Start-Fixture($root,$port,$db){$exe=if($root-eq$project-and$CurrentExe){(Resolve-Path -LiteralPath $CurrentExe).Path}else{Join-Path $root 'twin-platform.exe'};Start-Process -FilePath $exe -ArgumentList @('--host','127.0.0.1','--port',$port.ToString(),'--db',('"'+$db+'"'),'--root',('"'+$root+'"')) -WorkingDirectory $root -WindowStyle Hidden -PassThru}
function Wait-Health($url,$proc){for($i=0;$i-lt50;$i++){if($proc.HasExited){throw "Fixture process exited: $($proc.ExitCode)"};try{return Req ($url+'/api/health')}catch{Start-Sleep -Milliseconds 200}};throw 'Health timeout'}
function Stop-Owned($proc){if($proc-and!$proc.HasExited){$proc.Kill();[void]$proc.WaitForExit(10000)}}
function Report($cmd,$src,$out=''){if($out){$x=& $maint $cmd --src $src --out $out}else{$x=& $maint $cmd --src $src};if($LASTEXITCODE-ne0){throw ('Maintenance command failed: '+$cmd)};$x|ConvertFrom-Json}
try{
 Assert ((Get-NetTCPConnection -State Listen -LocalPort $Port,$RestorePort -ErrorAction SilentlyContinue|Measure-Object).Count-eq0) 'Fixture ports occupied'
 Assert (Test-Path -LiteralPath (Join-Path $old 'twin-platform.exe')) '0.7 binary backup missing'
 $ps=Start-Fixture $old $Port $oldDb;$h=Wait-Health $base $ps;Assert ($h.studioVersion-eq'0.7.0'-and$h.studioSchemaVersion-eq1) 'Old product/schema mismatch'
 $file=Join-Path $old 'assets/glb/boiler.glb';$r=Invoke-WebRequest -Uri ($base+'/api/studio/assets?kind=model&name=fixture.glb') -Method POST -InFile $file -Headers $headers -ContentType 'application/octet-stream' -TimeoutSec 20 -UseBasicParsing
 $asset=$r.Content|ConvertFrom-Json;$uri=$base+'/api/studio/factories'
 $d=@{ID='boiler';Name='private device fixture';X=0;Z=0;W=4;D=3;Kind='equipment';Color='#a0a0a0';Model=$asset.ID;Rotation=0;ModelScale=1;Points=@()}
 $w=@{ID='energy';Name='private workshop fixture';X=0;Z=0;W=3;D=3;Kind='workshop';Color='#a0a0a0';Model='builtin:energybuilding';Rotation=0;ModelScale=1;Devices=@($d);Points=@()}
 $f=Req $uri POST @{Name='private factory fixture';Description='old schema test';CellSize=10;GroundColor='#8a9a8a';GroundTexture='';Workshops=@($w)}
 $rel='/api/studio/releases/'+$f.ID;$runtime='/api/studio/runtime/'+$f.ID;$conf='/api/studio/visit-config/'+$f.ID;$vis='/api/studio/visit/'+$f.ID
 [void](Req ($base+$rel) POST @{Action='publish';ExpectedRevision=$f.Revision;ExpectedGeneration=0})
 $orig=Req ($base+$runtime);$before=$orig.Factory|ConvertTo-Json -Depth 20 -Compress;$oldBytes=(Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
 Stop-Owned $ps;$ps=$null;$rb=Report backup $oldDb $backup;Assert ($rb.Integrity-eq'ok'-and$rb.StudioSchemaVersion-eq1) 'Old backup verification failed';[void](Report restore $backup $newDb)
 $ps=Start-Fixture $project $Port $newDb;$h=Wait-Health $base $ps;Assert ($h.studioVersion-eq'1.4.0'-and$h.studioSchemaVersion-eq5) 'Migration schema mismatch'
 Assert (((Req ($base+$runtime)).Factory|ConvertTo-Json -Depth 20 -Compress)-ceq$before) 'Published original layout changed'
 Assert ((Status ($base+$vis))-eq404) 'Migration unexpectedly enabled visit'
 $x=(Req ($base+$runtime)).Assets|Where-Object ID -eq $asset.ID|Select-Object -First 1;$receive=Join-Path $fixture 'migrated.glb';Invoke-WebRequest -Uri ($base+$x.URL) -Headers $headers -OutFile $receive -TimeoutSec 20 -UseBasicParsing
 Assert ((Get-FileHash -LiteralPath $receive -Algorithm SHA256).Hash-ceq$oldBytes) 'Migration asset hash changed'
 Pass 'actual 0.7 backup/restore then 1.4 schema5 startup preserves release and GLB; visits disabled by default'
 $state=Req ($base+$conf)
 $cfg=@{Revision=$state.Config.Revision;ReleaseVersion=$state.Head.ActiveVersion;ReleaseGeneration=$state.Head.Generation;Title='approved visit';Intro='fixture only';Photo='';Illustrative=$true;GroundTexture=$false;Stops=@(@{ID='energy';Name='approved energy';Purpose='generic use';Intro='';Photo='';Illustrative=$true},@{ID='boiler';Name='approved boiler';Purpose='generic use';Intro='';Photo='';Illustrative=$true});Route=@('energy')}
 $s=Req ($base+$conf) PUT $cfg
 [void](Req ($base+$conf+'/publish') POST @{Revision=$s.Config.Revision;ReleaseVersion=$s.Config.ReleaseVersion;ReleaseGeneration=$s.Config.ReleaseGeneration;ApproveAssets=$true})
 $public=Req ($base+$vis) GET $null $false;$doc=$public|ConvertTo-Json -Depth 20 -Compress
 $rr=Report backup $newDb $visitBackup;Assert ($rr.StudioSchemaVersion-eq5-and$rr.Counts.studio_visits-eq1-and$rr.Counts.studio_portable_imports-eq0-and$rr.Integrity-eq'ok') 'Visit backup report not verified'
 [void](Report restore $visitBackup $restoredDb);$rs=Start-Fixture $project $RestorePort $restoredDb;[void](Wait-Health $rbase $rs)
 Assert (((Req ($rbase+$vis) GET $null $false)|ConvertTo-Json -Depth 20 -Compress)-ceq$doc) 'Restored approval projection changed'
 $a=$public.Assets|Where-Object ID -eq $asset.ID|Select-Object -First 1;$rfile=Join-Path $fixture 'restored.glb';Invoke-WebRequest -Uri ($rbase+$a.URL) -TimeoutSec 20 -OutFile $rfile -UseBasicParsing
 Assert ((Get-FileHash -LiteralPath $rfile -Algorithm SHA256).Hash-ceq$oldBytes) 'Restored approved GLB hash differs'
 Pass 'online 1.2 backup/restore preserves visitor approval, route projection, private runtime and GLB'
 Stop-Owned $rs;$rs=$null;Stop-Owned $ps;$ps=$null
 $targetHash=(Get-FileHash -LiteralPath $restoredDb -Algorithm SHA256).Hash;$rs=Start-Fixture $old $RestorePort $restoredDb;[void]$rs.WaitForExit(10000)
 Assert ($rs.HasExited-and$rs.ExitCode-ne0) 'Old binary accepted future schema'
 Assert ((Get-FileHash -LiteralPath $restoredDb -Algorithm SHA256).Hash-ceq$targetHash) 'Old binary modified future schema'
 Pass '0.7 executable refuses schema5 with database SHA unchanged'
 [ordered]@{Checks=$checks;Fixture=$fixture;Schema=$rr.StudioSchemaVersion;Visits=$rr.Counts.studio_visits}|ConvertTo-Json -Depth 5
}finally{Stop-Owned $ps;Stop-Owned $rs}
