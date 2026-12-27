# Optional Windows supervisor. Never registers services, opens LAN, or alters credentials.

param(
    [string]$Db,
    [string]$BackupDir,
    [ValidateRange(1,65535)][int]$Port=8080,
    [switch]$Initialize,
    [ValidateRange(1,86400)][int]$HealthEverySeconds=5,
    [ValidateRange(1,30)][int]$HealthFailures=3,
    [ValidateRange(1,120)][int]$StartupGraceSeconds=30,
    [ValidateRange(0,20)][int]$MaxRestarts=5,
    [ValidateRange(1,60)][int]$BackoffSeconds=3,
    [ValidateRange(1,604800)][int]$BackupEverySeconds=86400,
    [ValidateRange(0,86400)][int]$BackupInitialDelaySeconds=300,
    [ValidateRange(1,3600)][int]$BackupRetrySeconds=60,
    [ValidateRange(10,1800)][int]$MaintenanceTimeoutSeconds=300,
    [string]$Root=$PSScriptRoot
)
$ErrorActionPreference='Stop'
if ([string]::IsNullOrWhiteSpace($Db) -or [string]::IsNullOrWhiteSpace($BackupDir)) { throw 'Specify both -Db and -BackupDir.' }
$Db=[IO.Path]::GetFullPath($Db)
$BackupDir=[IO.Path]::GetFullPath($BackupDir)
$Root=[IO.Path]::GetFullPath($Root)
$platform=Join-Path $PSScriptRoot 'twin-platform.exe'
$maint=Join-Path $PSScriptRoot 'studio-maint.exe'
$lockPath=$Db+'.supervisor.lock'
$stopPath=$Db+'.supervisor.stop'
$statusPath=$Db+'.supervisor-status.json'
$dbParent=[IO.Path]::GetDirectoryName($Db)
if ([string]::Equals($BackupDir.TrimEnd('\','/'),$dbParent.TrimEnd('\','/'),[StringComparison]::OrdinalIgnoreCase) -or [string]::Equals($BackupDir,$Db,[StringComparison]::OrdinalIgnoreCase)) {
    throw 'BackupDir must be a separate directory, not the live database directory or file.'
}
if (!(Test-Path -LiteralPath $platform -PathType Leaf) -or !(Test-Path -LiteralPath $maint -PathType Leaf)) { throw 'Build twin-platform.exe and studio-maint.exe first.' }
if (!(Test-Path -LiteralPath $Root -PathType Container) -or !(Test-Path -LiteralPath (Join-Path $Root 'platform.html') -PathType Leaf)) { throw 'Root must contain platform.html.' }
if (Test-Path -LiteralPath $stopPath) { throw 'A stop request already exists. After checking the previous instance is stopped, remove the stop marker explicitly before running again.' }
if (!(Test-Path -LiteralPath $Db -PathType Leaf)) {
    if ((Test-Path -LiteralPath $Db) -or !$Initialize) { throw 'Live database does not exist or is not a regular file. Use -Initialize only for a deliberately new database.' }
    if (!(Test-Path -LiteralPath $dbParent -PathType Container)) { throw 'Create the explicitly selected database parent directory first.' }
}
if (Test-Path -LiteralPath $Db -PathType Leaf) {
    $dbItem=Get-Item -LiteralPath $Db
    if (($dbItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $dbItem.Length -eq 0) { throw 'Live database is a link/reparse point or empty; refusing automatic launch.' }
}
if (!(Test-Path -LiteralPath $BackupDir -PathType Container)) {
    if (Test-Path -LiteralPath $BackupDir) { throw 'BackupDir is not a directory.' }
    [void][IO.Directory]::CreateDirectory($BackupDir)
}
# Keep a lock exclusively open while running. Leave the harmless lock file in place
# on exit; deleting/recreating it would introduce a race with another supervisor.
$lock=$null
$child=$null
$maintenance=$null
$restartCount=0
$lastBackup=''
$lastVerifiedUtc=''
$backupError=$false
$verifiedCount=0
$verifiedBytes=[uint64]0
$countTruncated=$false
$backupSpaceKnown=$false
$backupFreeBytes=[uint64]0
$backupTotalBytes=[uint64]0
$lastStatusWrite=[DateTime]::MinValue
$stage='starting'
$lastError=''
$exitCode=0
$runId=(Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ')+'-'+[guid]::NewGuid().ToString('N').Substring(0,12)
$logSlot=0
$logBase=Join-Path $BackupDir ('studio-supervisor-'+$runId)
$logLimit=1048576
$logSlots=3
$ownedLogs=[Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)
$env:TWIN_STUDIO_MODE='production'
function Write-Event([string]$Message) {
    $line=(Get-Date).ToUniversalTime().ToString('o')+' '+$Message
    Write-Host $line
    try {
        $log=$logBase+'.'+$logSlot+'.log'
        if ((Test-Path -LiteralPath $log) -and (Get-Item -LiteralPath $log).Length -ge $logLimit) {
            $logSlot=($logSlot+1)%$logSlots
            Set-Variable -Name logSlot -Scope Script -Value $logSlot
            $log=$logBase+'.'+$logSlot+'.log'
            if (Test-Path -LiteralPath $log) {
                if (!$ownedLogs.Contains($log)) { throw 'Non-owned log path' }
                [IO.File]::WriteAllText($log,'')
            }
        }
        if ((Test-Path -LiteralPath $log) -and !$ownedLogs.Contains($log)) { throw 'Non-owned log path' }
        [IO.File]::AppendAllText($log, $line+[Environment]::NewLine, [Text.UTF8Encoding]::new($false))
        [void]$ownedLogs.Add($log)
    } catch { Write-Warning 'Supervisor event log unavailable; see console/status.' }
}
function Refresh-BackupSpace {
    $script:backupSpaceKnown=$false
    $script:backupFreeBytes=[uint64]0
    $script:backupTotalBytes=[uint64]0
    try {
        $vr=[IO.Path]::GetPathRoot($BackupDir)
        if ($vr -notmatch '^[A-Za-z]:\\$') {return}
        $drive=[IO.DriveInfo]::new($vr)
        if ($drive.IsReady -and $drive.DriveType -in @([IO.DriveType]::Fixed,[IO.DriveType]::Removable)) {
            $script:backupFreeBytes=[uint64]$drive.AvailableFreeSpace
            $script:backupTotalBytes=[uint64]$drive.TotalSize
            $script:backupSpaceKnown=($script:backupTotalBytes -gt 0 -and $script:backupFreeBytes -le $script:backupTotalBytes)
        }
    } catch { }
}
function Read-BackupCatalog {
    $script:verifiedCount=0
    $script:verifiedBytes=[uint64]0
    $script:countTruncated=$false
    $script:lastVerifiedUtc=''
    $namesSeen=0
    $latest=[DateTimeOffset]::MinValue
    try {
        foreach($p in [IO.Directory]::EnumerateFiles($BackupDir,'studio-*.db.verified.json',[IO.SearchOption]::TopDirectoryOnly)){
            $namesSeen++
            if($namesSeen -gt 2000){$script:countTruncated=$true;break}
            $name=[IO.Path]::GetFileName($p)
            if($name -notmatch '^studio-\d{8}T\d{9}Z-[a-f0-9]{10}\.db\.verified\.json$'){continue}
            $mf=Get-Item -LiteralPath $p -ErrorAction SilentlyContinue
            $dataPath=$p.Substring(0,$p.Length-'.verified.json'.Length)
            $dbItem=Get-Item -LiteralPath $dataPath -ErrorAction SilentlyContinue
            if(!$mf -or !$dbItem -or $mf.PSIsContainer -or $dbItem.PSIsContainer -or ($mf.Attributes -band [IO.FileAttributes]::ReparsePoint) -or ($dbItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $mf.Length -gt 65536){continue}
            try {
                $m=Get-Content -LiteralPath $p -Raw -Encoding utf8|ConvertFrom-Json
                if($m.Integrity -ne 'ok' -or $m.SHA256 -notmatch '^[a-fA-F0-9]{64}$' -or [uint64]$m.Bytes -ne [uint64]$dbItem.Length -or $dbItem.Length -le 0){continue}
                $stamp=if($m.CreatedUtc -is [DateTimeOffset]){$m.CreatedUtc}elseif($m.CreatedUtc -is [DateTime]){[DateTimeOffset]::new($m.CreatedUtc)}else{[DateTimeOffset]::Parse([string]$m.CreatedUtc,[Globalization.CultureInfo]::InvariantCulture)}
                if($stamp -gt [DateTimeOffset]::UtcNow.AddMinutes(1)){continue}
                $script:verifiedCount++
                $script:verifiedBytes += [uint64]$dbItem.Length
                if($stamp -gt $latest){$latest=$stamp;$script:lastVerifiedUtc=$stamp.UtcDateTime.ToString('o')}
            } catch {continue}
        }
    } catch {$script:countTruncated=$true}
    Refresh-BackupSpace
}

function Set-Status([string]$State,[string]$ErrorCode='') {
    $script:stage=$State
    $script:lastError=$ErrorCode
    $pidValue=$null
    if ($null -ne $script:child -and !$script:child.HasExited) { $pidValue=$script:child.Id }
    $obj=[ordered]@{supervisorPid=$PID;childPid=$pidValue;port=$Port;mode='production';stage=$State;restarts=$restartCount;lastBackup=$lastBackup;lastError=$ErrorCode;lastVerifiedUtc=$lastVerifiedUtc;backupError=$backupError;verifiedCount=$verifiedCount;verifiedBytes=$verifiedBytes;countTruncated=$countTruncated;backupSpaceKnown=$backupSpaceKnown;backupFreeBytes=$backupFreeBytes;backupTotalBytes=$backupTotalBytes;backupEverySec=$BackupEverySeconds;updatedUtc=(Get-Date).ToUniversalTime().ToString('o')}
    $tmp=$statusPath+'.'+[guid]::NewGuid().ToString('N')+'.tmp'
    $previous=$statusPath+'.'+[guid]::NewGuid().ToString('N')+'.previous'
    try {
        if((Test-Path -LiteralPath $statusPath) -and ((Get-Item -LiteralPath $statusPath).Attributes -band [IO.FileAttributes]::ReparsePoint)){throw 'Status reparse point'}
        [IO.File]::WriteAllText($tmp,($obj|ConvertTo-Json -Compress),[Text.UTF8Encoding]::new($false))
        if(Test-Path -LiteralPath $statusPath -PathType Leaf){[IO.File]::Replace($tmp,$statusPath,$previous)}
        else{[IO.File]::Move($tmp,$statusPath)}
        $script:lastStatusWrite=[DateTime]::UtcNow
    } catch {Write-Warning 'Supervisor status file unavailable.'}
    finally{foreach($ownStatusScratch in @($tmp,$previous)){if(Test-Path -LiteralPath $ownStatusScratch -PathType Leaf){Remove-Item -LiteralPath $ownStatusScratch -Force -ErrorAction SilentlyContinue}}}
}
function Stop-Requested { Test-Path -LiteralPath $stopPath -PathType Leaf }
function Wait-Interruptible([int]$Seconds) {
    $until=[DateTime]::UtcNow.AddSeconds($Seconds)
    while ([DateTime]::UtcNow -lt $until) {
        if (Stop-Requested) { return $false }
        Start-Sleep -Milliseconds 250
    }
    return !(Stop-Requested)
}
function Stop-Owned([Diagnostics.Process]$Proc) {
    if ($null -eq $Proc) { return }
    try {
        # Use the retained process handle, not process name enumeration or a PID search.
        if (!$Proc.HasExited) { $Proc.Kill(); [void]$Proc.WaitForExit(10000) }
    } catch { if (!$Proc.HasExited) { throw } }
}
function Test-PortFree {
    $listener=$null
    try {
        $listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$Port)
        $listener.Server.ExclusiveAddressUse=$true
        $listener.Start()
        return $true
    } catch { return $false }
    finally { if ($null -ne $listener) { $listener.Stop() } }
}
function Get-Health {
    if ($null -eq $script:child -or $script:child.HasExited) { return $false }
    try {
        # Local health endpoint requires no secret. Never log response bodies.
        $h=Invoke-RestMethod -Uri ('http://127.0.0.1:'+$Port+'/api/health') -Method Get -TimeoutSec 3
        return ($h.ok -eq $true -and $h.studioMode -eq 'production' -and $h.studioVersion -and !$script:child.HasExited)
    } catch { return $false }
}
function Quote([string]$Path) {
    # Paths cannot contain a Windows quote; quoted file paths preserve spaces.
    if ($Path.Contains('"')) { throw 'Invalid path' }
    return '"'+$Path+'"'
}
function Invoke-Maintenance([string]$Action,[string]$Source,[string]$Out='') {
    $report=Join-Path $BackupDir ('.maint-'+[guid]::NewGuid().ToString('N')+'.json')
    $err=$report+'.err'
    $args=$Action+' --src '+(Quote $Source)
    if ($Out) { $args+=' --out '+(Quote $Out) }
    $script:maintenance=Start-Process -FilePath $maint -ArgumentList $args -WorkingDirectory $PSScriptRoot -RedirectStandardOutput $report -RedirectStandardError $err -WindowStyle Hidden -PassThru
    try {
        $until=[DateTime]::UtcNow.AddSeconds($MaintenanceTimeoutSeconds)
        while (!$script:maintenance.HasExited) {
            if ((Stop-Requested) -or [DateTime]::UtcNow -ge $until) {
                Stop-Owned $script:maintenance
                throw 'maintenance_interrupted'
            }
            Start-Sleep -Milliseconds 250
        }
        if ($script:maintenance.ExitCode -ne 0) { throw 'maintenance_failed' }
        if ((Get-Item -LiteralPath $report).Length -gt 65536) { throw 'maintenance_report_exceeded_limit' }
        $r=Get-Content -LiteralPath $report -Raw | ConvertFrom-Json
        if ($r.Integrity -ne 'ok' -or $r.SHA256 -notmatch '^[a-f0-9]{64}$' -or $r.Bytes -le 0) { throw 'maintenance_verification_failed' }
        return $r
    } finally {
        Stop-Owned $script:maintenance
        $script:maintenance=$null
        # These are exactly the newly created transient report paths, not backups.
        foreach ($p in @($report,$err)) { if (Test-Path -LiteralPath $p -PathType Leaf) { Remove-Item -LiteralPath $p -Force -ErrorAction SilentlyContinue } }
    }
}
function Backup-Online {
    # Unique names; no retention deletion. A backup is valid only with a verified manifest.
    $name='studio-'+(Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssfffZ')+'-'+[guid]::NewGuid().ToString('N').Substring(0,10)+'.db'
    $out=Join-Path $BackupDir $name
    try {
        Refresh-BackupSpace
        if($backupSpaceKnown){
            $liveBytes=[uint64](Get-Item -LiteralPath $Db).Length
            if(Test-Path -LiteralPath ($Db+'-wal') -PathType Leaf){$liveBytes+=[uint64](Get-Item -LiteralPath ($Db+'-wal')).Length}
            if($backupFreeBytes -lt ($liveBytes+64MB)){throw 'backup_capacity_insufficient'}
        }
        $result=Invoke-Maintenance 'backup' $Db $out
        $check=Invoke-Maintenance 'verify' $out
        $sha=(Get-FileHash -LiteralPath $out -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($result.SHA256 -ne $check.SHA256 -or $sha -ne $check.SHA256) { throw 'snapshot_hash_mismatch' }
        $manifest=[ordered]@{Integrity='ok';SHA256=$sha;Bytes=$check.Bytes;Counts=$check.Counts;CreatedUtc=(Get-Date).ToUniversalTime().ToString('o')}
        $file=[IO.File]::Open($out+'.verified.json',[IO.FileMode]::CreateNew,[IO.FileAccess]::Write,[IO.FileShare]::None)
        try { $b=[Text.Encoding]::UTF8.GetBytes(($manifest|ConvertTo-Json -Depth 6));$file.Write($b,0,$b.Length);$file.Flush() } finally { $file.Dispose() }
        $script:lastBackup=$name
        $script:backupError=$false
        Read-BackupCatalog
        Write-Event ('backup verified '+$name)
        Set-Status 'healthy'
        return $true
    } catch {
        # No deletion/overwrite: an unverified partial file is never reported as valid.
        Write-Event 'backup failed or interrupted; unverified outputs must not be restored'
        $script:backupError=$true
        Refresh-BackupSpace
        Set-Status 'healthy' 'backup_failed'
        return $false
    }
}
try {
    try { $lock=[IO.File]::Open($lockPath,[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None) }
    catch { throw 'Another supervisor holds the selected database lock (or lock inaccessible).' }
    if (!(Test-PortFree)) { throw 'Loopback port is in use. The supervisor will not stop an existing service.' }
    Read-BackupCatalog
    Set-Status 'starting'
    Write-Event 'supervisor started; production / loopback only'
    $nextBackup=[DateTime]::UtcNow.AddSeconds($BackupInitialDelaySeconds)
    while (!(Stop-Requested)) {
        if (!(Test-PortFree)) { $exitCode=2;Set-Status 'failed' 'port_occupied';Write-Event 'port occupied; stopping without touching foreign processes';break }
        if (Test-Path -LiteralPath $Db -PathType Leaf) {
            try { [void](Invoke-Maintenance 'verify' $Db) } catch {
                if (Stop-Requested) { break }
                $exitCode=3; Set-Status 'failed' 'database_verify_failed'; Write-Event 'database verification failed; operator recovery required';break
            }
        } elseif (!$Initialize -or $restartCount -gt 0) {
            $exitCode=3;Set-Status 'failed' 'database_missing';Write-Event 'live database missing; refusing recreation';break
        }
        $args='--host 127.0.0.1 --port '+$Port+' --db '+(Quote $Db)+' --root '+(Quote $Root)
        $script:child=Start-Process -FilePath $platform -ArgumentList $args -WorkingDirectory $PSScriptRoot -WindowStyle Hidden -PassThru
        Set-Status 'starting'
        Write-Event ('launched owned child PID '+$child.Id)
        $startDeadline=[DateTime]::UtcNow.AddSeconds($StartupGraceSeconds)
        $healthy=$false
        while (!(Stop-Requested) -and !$child.HasExited -and [DateTime]::UtcNow -lt $startDeadline) {
            if (Get-Health) { $healthy=$true;break }
            Start-Sleep -Milliseconds 500
        }
        $reason='startup_failed'
        if ($healthy) {
            Set-Status 'healthy'
            Write-Event 'child healthy'
            $failures=0
            while (!(Stop-Requested)) {
                if ($child.HasExited) { $reason='child_exit';break }
                if (Get-Health) { $failures=0 } else { $failures++ }
                if ($failures -ge $HealthFailures) { $reason='health_failed';break }
                if($failures -eq 0 -and [DateTime]::UtcNow.Subtract($lastStatusWrite).TotalSeconds -ge 60){
                    Refresh-BackupSpace
                    Set-Status 'healthy'
                }
                if ($failures -eq 0 -and [DateTime]::UtcNow -ge $nextBackup) {
                    $good=Backup-Online
                    $nextBackup=[DateTime]::UtcNow.AddSeconds($(if($good){$BackupEverySeconds}else{$BackupRetrySeconds}))
                }
                if (!(Wait-Interruptible $HealthEverySeconds)) { break }
            }
        }
        Stop-Owned $script:child
        $script:child=$null
        if (Stop-Requested) { break }
        if ($restartCount -ge $MaxRestarts) {
            $exitCode=4;Set-Status 'failed' 'restart_budget_exhausted';Write-Event 'restart budget exhausted; operator inspection required';break
        }
        $restartCount++
        Set-Status 'backoff' $reason
        Write-Event ('restart '+$restartCount+' scheduled: '+$reason)
        $delay=[int][Math]::Min(60,$BackoffSeconds*[Math]::Pow(2,$restartCount-1))
        if (!(Wait-Interruptible $delay)) { break }
    }
} catch {
    $exitCode=5
    if ($null -ne $lock) { Set-Status 'failed' 'supervisor_error'; Write-Event 'supervisor error; verify lock, paths and permissions' }
    else { Write-Error 'Supervisor could not acquire the selected database lock.' -ErrorAction Continue }
} finally {
    # The operator's stop marker or Ctrl+C reaches here. Never touch an unrelated process.
    if ($null -ne $lock) {
        try { Stop-Owned $script:maintenance } catch { Write-Warning 'Owned maintenance process could not be stopped.' }
        try { Stop-Owned $script:child } catch { Write-Warning 'Owned platform process could not be stopped.' }
        $script:child=$null
        if ($exitCode -eq 0) { Set-Status 'stopped';Write-Event 'supervisor stopped by operator' }
        $lock.Dispose()
    }
}
exit $exitCode
