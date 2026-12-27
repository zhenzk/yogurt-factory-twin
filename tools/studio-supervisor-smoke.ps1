# Isolated integration test: all processes, DB files and backups are disposable fixtures.
[CmdletBinding()]
param([ValidateRange(1,65535)][int]$Port=18991,[ValidateRange(1,65535)][int]$RestorePort=18992)
$ErrorActionPreference='Stop'
if ($Port -eq $RestorePort) { throw 'Ports must differ.' }
$project=(Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$fixture=Join-Path ([IO.Path]::GetTempPath()) ('studio-supervisor-smoke-'+[guid]::NewGuid().ToString('N'))
$bin=Join-Path $fixture 'bin'
$data=Join-Path $fixture 'data'
$backups=Join-Path $fixture 'backups'
foreach($d in @($fixture,$bin,$data,$backups)){[void][IO.Directory]::CreateDirectory($d)}
foreach($name in @('supervise-platform.ps1','twin-platform.exe','studio-maint.exe')){Copy-Item -LiteralPath (Join-Path $project $name) -Destination (Join-Path $bin $name)}
$scriptPath=Join-Path $bin 'supervise-platform.ps1'
$exe=Join-Path $bin 'twin-platform.exe'
$maint=Join-Path $bin 'studio-maint.exe'
$db=Join-Path $data 'fixture.db'
$stop=$db+'.supervisor.stop'
$status=$db+'.supervisor-status.json'
$base='http://127.0.0.1:'+$Port
$restoreBase='http://127.0.0.1:'+$RestorePort
$pwsh=(Get-Process -Id $PID).Path
$admin='fixture-supervisor-'+[guid]::NewGuid().ToString('N')
$headers=@{'X-Twin-Token'=$admin}
$oldAdmin=$env:TWIN_ADMIN_TOKEN
$oldView=$env:TWIN_VIEW_TOKEN
$oldMode=$env:TWIN_STUDIO_MODE
$env:TWIN_ADMIN_TOKEN=$admin
$env:TWIN_VIEW_TOKEN=''
$env:TWIN_STUDIO_MODE='production'
$supervisor=$null;$restored=$null
$checks=[Collections.Generic.List[string]]::new()
function Pass([string]$Message){$checks.Add($Message);Write-Host ('PASS '+$Message)}
function Assert($Condition,[string]$Message){if(!$Condition){throw $Message}}
function Q([string]$p){'"'+$p+'"'}
function Free([int]$p){$l=$null;try{$l=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$p);$l.Server.ExclusiveAddressUse=$true;$l.Start();return $true}catch{return $false}finally{if($l){$l.Stop()}}}
function State { try { Get-Content -LiteralPath $status -Raw -ErrorAction Stop|ConvertFrom-Json -ErrorAction Stop }catch{return $null} }
function Wait-For([scriptblock]$Condition,[int]$Seconds=40){$until=[DateTime]::UtcNow.AddSeconds($Seconds);do{try{$v=&$Condition;if($v){return $v}}catch{};Start-Sleep -Milliseconds 250}while([DateTime]::UtcNow -lt $until);throw 'Timed out waiting for fixture condition.'}
function Health([string]$url){try{$h=Invoke-RestMethod -Uri ($url+'/api/health') -TimeoutSec 2;return ($h.ok -eq $true -and $h.studioMode -eq 'production')}catch{return $false}}
function Start-Supervisor([bool]$Init,[int]$Budget){
    $args='-NoProfile -NonInteractive -File '+(Q $scriptPath)+' -Db '+(Q $db)+' -BackupDir '+(Q $backups)+' -Root '+(Q $project)+' -Port '+$Port+' -HealthEverySeconds 1 -HealthFailures 2 -StartupGraceSeconds 20 -BackoffSeconds 1 -MaxRestarts '+$Budget+' -BackupEverySeconds 3 -BackupInitialDelaySeconds 5 -BackupRetrySeconds 2 -MaintenanceTimeoutSeconds 30'
    if($Init){$args+=' -Initialize'}
    return Start-Process -FilePath $pwsh -ArgumentList $args -WorkingDirectory $bin -WindowStyle Hidden -PassThru
}
function Kill-FixtureChild([int]$ChildPID){
    $p=Get-Process -Id $ChildPID -ErrorAction Stop
    Assert ([string]::Equals([IO.Path]::GetFullPath($p.Path),$exe,[StringComparison]::OrdinalIgnoreCase)) 'Refusing to stop a process that is not the fixture executable.'
    $p.Kill();[void]$p.WaitForExit(10000)
}
function Stop-Supervisor {
    if ($null -eq $script:supervisor) {return}
    if (!$script:supervisor.HasExited) {
        [IO.File]::WriteAllText($stop,'test stop request')
        if (!$script:supervisor.WaitForExit(45000)) { throw 'Supervisor did not stop after explicit marker.' }
    }
}
function Json-Request([string]$Path,[string]$Method='GET',$Body=$null){
    $args=@{Uri=($base+$Path);Method=$Method;Headers=$headers;TimeoutSec=10}
    if($null -ne $Body){$args.ContentType='application/json';$args.Body=($Body|ConvertTo-Json -Depth 15 -Compress)}
    Invoke-RestMethod @args
}
try{
    Assert ((Free $Port) -and (Free $RestorePort)) 'Fixture ports are occupied; refusing to start.'
    $refuse=Start-Supervisor $false 0
    Assert ($refuse.WaitForExit(15000) -and $refuse.ExitCode -ne 0 -and !(Test-Path -LiteralPath $db)) 'Absent DB without Initialize should be refused.'
    Pass 'explicit initialization safeguard'
    $supervisor=Start-Supervisor $true 1
    $initial=Wait-For { $s=State;if($s -and $s.stage -eq 'healthy' -and $s.childPid -and (Health $base)){$s} }
    $firstPID=$initial.childPid
    $duplicate=Start-Supervisor $false 0
    Assert ($duplicate.WaitForExit(15000) -and $duplicate.ExitCode -ne 0) 'Duplicate supervisor succeeded unexpectedly.'
    Assert (Health $base) 'Duplicate attempt disturbed owned healthy instance.'
    Pass 'production loopback startup and exclusive duplicate prevention'
    $sourceGLB=Join-Path $project 'assets\glb\agv.glb'
    $originalHash=(Get-FileHash -LiteralPath $sourceGLB -Algorithm SHA256).Hash
    $asset=Invoke-RestMethod -Uri ($base+'/api/studio/assets?kind=model&name=fixture-supervisor.glb') -Method Post -ContentType 'application/octet-stream' -InFile $sourceGLB -Headers $headers -TimeoutSec 15
    Assert ($asset.ID) 'Fixture asset upload failed.'
    $tile=@{ID='workshop';Name='Fixture workshop';Kind='workshop';X=0;Z=0;W=2;D=2;Color='#82999d';Model=$asset.ID;ModelScale=1;Devices=@();Points=@()}
    $factory=Json-Request '/api/studio/factories' 'POST' @{Name='Supervisor temporary fixture';Description='disposable test';CellSize=10;GroundColor='#6d7b7b';GroundTexture='';Workshops=@($tile)}
    [void](Json-Request ('/api/studio/releases/'+$factory.ID) 'POST' @{Action='publish';ExpectedRevision=$factory.Revision;ExpectedGeneration=0})
    $runtime=Json-Request ('/api/studio/runtime/'+$factory.ID)
    Assert ($runtime.Factory.Name -eq $factory.Name -and $runtime.Assets.ID -contains $asset.ID) 'Published fixture lacks expected asset.'
    $releaseAsset=$runtime.Assets|Where-Object ID -eq $asset.ID|Select-Object -First 1
    $manifest=Wait-For {
        foreach($m in (Get-ChildItem -LiteralPath $backups -Filter '*.verified.json' -File|Sort-Object LastWriteTimeUtc -Descending)){
            $v=Get-Content -LiteralPath $m.FullName -Raw|ConvertFrom-Json
            if($v.Integrity -eq 'ok' -and $v.Counts.studio_assets -ge 1 -and $v.Counts.studio_releases -ge 1){return $m}
        }
    } 45
    $snapshot=$manifest.FullName.Substring(0,$manifest.FullName.Length-'.verified.json'.Length)
    $meta=Get-Content -LiteralPath $manifest.FullName -Raw|ConvertFrom-Json
    Assert ((Get-FileHash -LiteralPath $snapshot -Algorithm SHA256).Hash -eq $meta.SHA256) 'Verified backup hash mismatch.'
    Pass 'periodic online backup with publish + asset, integrity and SHA manifest'
    $capacity=Wait-For { $c=(Json-Request '/api/studio/ops').Capacity; if($c.Backup.State -eq 'verified' -and $c.Backup.VerifiedCount -ge 1 -and $c.Backup.LastVerifiedUTC -and $c.Backup.VerifiedBytes -ge $meta.Bytes){$c} } 20
    Assert ($capacity.Backup.Disk.Known -and $capacity.DatabaseDisk.Known -and $capacity.Backup.BackupError -eq $false) 'Real disk/verified status unavailable'
    Assert (!(($capacity|ConvertTo-Json -Depth 8 -Compress).Contains($backups))) 'private backup path leaked in ops capacity'
    Pass 'real supervisor verified backup status, volume capacity, no private path in admin metrics'
    $fresh=Join-Path $data 'restored.db'
    $restoreReport=& $maint restore --src $snapshot --out $fresh | ConvertFrom-Json
    Assert ($LASTEXITCODE -eq 0 -and $restoreReport.Integrity -eq 'ok') 'Restore validation failed.'
    $restored=Start-Process -FilePath $exe -ArgumentList ('--host 127.0.0.1 --port '+$RestorePort+' --db '+(Q $fresh)+' --root '+(Q $project)) -WorkingDirectory $bin -WindowStyle Hidden -PassThru
    [void](Wait-For { Health $restoreBase })
    $rr=Invoke-RestMethod -Uri ($restoreBase+'/api/studio/runtime/'+$factory.ID) -Headers $headers -TimeoutSec 10
    Assert ($rr.Factory.Name -eq $runtime.Factory.Name -and ($rr.Factory|ConvertTo-Json -Depth 15 -Compress) -eq ($runtime.Factory|ConvertTo-Json -Depth 15 -Compress)) 'Restored release snapshot differs.'
    $received=Join-Path $fixture 'restored-model.glb'
    Invoke-WebRequest -Uri ($restoreBase+$releaseAsset.URL) -Headers $headers -TimeoutSec 15 -OutFile $received
    Assert ((Get-FileHash -LiteralPath $received -Algorithm SHA256).Hash -eq $originalHash) 'Restored published asset bytes differ.'
    $restored.Kill();[void]$restored.WaitForExit(10000);$restored=$null
    Pass 'restore to fresh DB preserves exact published factory and GLB SHA'
    Kill-FixtureChild $firstPID
    $second=Wait-For {$s=State;if($s -and $s.stage -eq 'healthy' -and $s.restarts -eq 1 -and $s.childPid -ne $firstPID -and (Health $base)){$s}}
    Assert ((Json-Request ('/api/studio/runtime/'+$factory.ID)).Factory.Name -eq $factory.Name) 'Published runtime not restored after crash.'
    Pass 'owned child crash triggers bounded restart and retained release'
    $secondPID=$second.childPid
    Stop-Supervisor
    Assert ($supervisor.ExitCode -eq 0 -and (State).stage -eq 'stopped') 'Stop marker did not produce clean supervisor status.'
    Assert ((Free $Port) -and !(Get-Process -Id $secondPID -ErrorAction SilentlyContinue)) 'Child remained after explicit stop.'
    Pass 'explicit stop marker stops owned child and frees port'
    # The marker belongs to this disposable fixture and is removed explicitly before a second test run.
    Remove-Item -LiteralPath $stop -Force
    $supervisor=Start-Supervisor $false 0
    $third=Wait-For {$s=State;if($s -and $s.stage -eq 'healthy' -and $s.supervisorPid -eq $supervisor.Id -and (Health $base)){$s}}
    Kill-FixtureChild $third.childPid
    Assert ($supervisor.WaitForExit(20000) -and $supervisor.ExitCode -eq 4) 'Zero restart budget did not stop on crash.'
    Assert ((State).lastError -eq 'restart_budget_exhausted' -and (Free $Port)) 'Restart exhaustion status or port incorrect.'
    Pass 'restart budget exhaustion stops without orphan'
    [ordered]@{Checks=$checks;Fixture=$fixture;ReleaseID=$factory.ID;FixtureAssetSHA256=$originalHash;VerifiedBackup=$snapshot}|ConvertTo-Json -Depth 6
}finally{
    if($restored -and !$restored.HasExited){$restored.Kill();[void]$restored.WaitForExit(10000)}
    if($supervisor -and !$supervisor.HasExited){try{Stop-Supervisor}catch{Write-Warning 'Fixture stop timed out. Inspect fixture status; no unrelated PIDs will be touched.'}}
    $env:TWIN_ADMIN_TOKEN=$oldAdmin;$env:TWIN_VIEW_TOKEN=$oldView;$env:TWIN_STUDIO_MODE=$oldMode
}
