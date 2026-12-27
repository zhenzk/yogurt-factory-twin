param([switch]$Lan,[switch]$Demo,[switch]$AI,[switch]$Visit,[ValidateRange(1,65535)][int]$Port=8080,[string]$Db='')
$ErrorActionPreference='Stop'
Set-Location -LiteralPath $PSScriptRoot
$listen='127.0.0.1'
$env:TWIN_STUDIO_MODE=if($Demo){'demo'}else{'production'}
Write-Host ('Studio instance mode: '+$env:TWIN_STUDIO_MODE)
if($Demo){Write-Warning 'DEMO MODE: synthetic readings and legacy example; do not use for factory operation.'}
if($Demo -and $env:TWIN_STUDIO_MOCK_HTTP_PORT){
  if($env:TWIN_STUDIO_MOCK_HTTP_PORT.Trim() -notmatch '^[1-9][0-9]{3,4}$' -or [int]$env:TWIN_STUDIO_MOCK_HTTP_PORT -lt 1024 -or [int]$env:TWIN_STUDIO_MOCK_HTTP_PORT -gt 65535){throw 'Mock HTTP port must be a numeric loopback port 1024–65535'}
  Write-Warning 'DEMO: optional loopback-only HTTP synthetic source; no real factory acquisition or writes.'
}
if(!$Demo -and $env:TWIN_STUDIO_MOCK_HTTP_PORT){Write-Host 'Production ignores mock HTTP configuration; no synthetic source requests.'}
if($Lan){$listen='0.0.0.0'}
if($Lan -or $AI -or $Visit){
  if([string]::IsNullOrWhiteSpace($env:TWIN_ADMIN_TOKEN)){
    $secret=Read-Host 'Enter a strong administrator token for factory administration' -AsSecureString
    $ptr=[Runtime.InteropServices.Marshal]::SecureStringToBSTR($secret)
    try{$env:TWIN_ADMIN_TOKEN=[Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr)}finally{[Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr)}
    if($env:TWIN_ADMIN_TOKEN.Length -lt 12){throw 'Admin token must be at least 12 characters'}
  }
}
if($Visit){
  if($env:TWIN_ADMIN_TOKEN.Trim().Length -lt 12){throw 'Visit requires an administrator token of at least 12 characters'}
  if([string]::IsNullOrWhiteSpace($env:TWIN_VIEW_TOKEN)){
    $viewSecret=Read-Host 'Enter a different strong token for private factory runtime viewing' -AsSecureString
    $viewPtr=[Runtime.InteropServices.Marshal]::SecureStringToBSTR($viewSecret)
    try{$env:TWIN_VIEW_TOKEN=[Runtime.InteropServices.Marshal]::PtrToStringBSTR($viewPtr)}finally{[Runtime.InteropServices.Marshal]::ZeroFreeBSTR($viewPtr)}
  }
  if($env:TWIN_VIEW_TOKEN.Trim().Length -lt 12 -or $env:TWIN_VIEW_TOKEN.Trim() -ceq $env:TWIN_ADMIN_TOKEN.Trim()){throw 'Visit requires a distinct private viewer token of at least 12 characters'}
  Write-Host 'Visit enabled for approved publication only. Existing private runtime requires the viewer or admin token.'
}
if($Lan){
  Write-Host 'LAN candidate addresses (verify network/firewall with factory IT):'
  Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object {$_.IPAddress -match '^(10\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.)'} | ForEach-Object {Write-Host ('http://'+$_.IPAddress+':'+$Port+'/platform.html')}
}
if(-not (Test-Path -LiteralPath '.\twin-platform.exe')){throw 'Build first: go build -trimpath -o twin-platform.exe ./cmd/twin'}
Write-Host ('Open locally: http://127.0.0.1:'+$Port+'/platform.html')
if($Db){& '.\twin-platform.exe' --host $listen --port $Port --db $Db}else{& '.\twin-platform.exe' --host $listen --port $Port}
exit $LASTEXITCODE