# localplace installer for Windows.
#
#   irm https://localplace.dev/install-windows.txt | iex
# (served as .txt so PowerShell receives it as text; install.ps1 is the same file)
#
# Installs the localplace app with privvy next to it into
# %LOCALAPPDATA%\Programs\localplace, adds the folder to your PATH (for you
# only, no admin), adds Start menu and desktop shortcuts, then opens it.
# Free until you sign in at the top right. Read it first if you like.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$app  = "https://localplace-pro.localplace.workers.dev/app/localplace-windows-$arch.exe"
$pv   = "https://github.com/localplace-dev/privvy/releases/latest/download/privvy-windows-$arch.exe"
$dir  = Join-Path $env:LOCALAPPDATA 'Programs\localplace'
$exe  = Join-Path $dir 'localplace.exe'

function Get-File($url, $out) {
  $tmp = "$out.download"
  for ($i = 1; $i -le 4; $i++) {
    try { Invoke-WebRequest -Uri $url -OutFile $tmp -UseBasicParsing; break }
    catch { if ($i -eq 4) { throw }; Start-Sleep -Seconds (2 * $i) }
  }
  Move-Item -Force $tmp $out
  Unblock-File -Path $out -ErrorAction SilentlyContinue
}

New-Item -ItemType Directory -Force -Path $dir | Out-Null

# A running localplace app is the old version: stop it (only the app, whose
# PID is in command-center.json; an AI agent's `localplace mcp` keeps running
# until its session restarts). Windows won't overwrite a running .exe but
# lets it be renamed, so the old file moves aside first.
$info = Join-Path $env:APPDATA 'localplace\command-center.json'
$wasRunning = $false
if (Test-Path $info) {
  try {
    $ccPid = (Get-Content $info -Raw | ConvertFrom-Json).pid
    $p = Get-Process -Id $ccPid -ErrorAction SilentlyContinue
    if ($p -and $p.ProcessName -eq 'localplace') { Stop-Process -Id $ccPid -Force; $wasRunning = $true; Start-Sleep -Milliseconds 500 }
  } catch {}
}
foreach ($name in 'localplace.exe', 'privvy.exe') {
  $f = Join-Path $dir $name
  if (Test-Path $f) {
    Remove-Item "$f.old" -Force -ErrorAction SilentlyContinue
    try { Rename-Item $f "$name.old" -Force -ErrorAction Stop } catch {}
  }
}

Write-Host "Downloading localplace ($arch)..."
Get-File $app $exe
Write-Host "Downloading privvy, the clean browser it comes with..."
Get-File $pv (Join-Path $dir 'privvy.exe')

# Add to the user PATH (no admin needed), so `localplace` works in a new terminal.
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not ($userPath -split ';' | Where-Object { $_ -eq $dir })) {
  [Environment]::SetEnvironmentVariable('Path', ($userPath.TrimEnd(';') + ";$dir"), 'User')
  $env:Path += ";$dir"
}

# Start menu and desktop shortcuts open the app window.
$ws = New-Object -ComObject WScript.Shell
$places = @(
  (Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\localplace.lnk'),
  (Join-Path ([Environment]::GetFolderPath('Desktop')) 'localplace.lnk')
)
foreach ($lnk in $places) {
  $s = $ws.CreateShortcut($lnk)
  $s.TargetPath = $exe
  $s.Arguments = 'app'
  $s.IconLocation = "$exe,0"
  $s.WorkingDirectory = $dir
  $s.Description = 'localplace - know it works before you merge'
  $s.Save()
}

Start-Process -FilePath $exe -ArgumentList 'app' -WorkingDirectory $dir
if (Get-CimInstance Win32_Process -Filter "Name='localplace.exe'" -ErrorAction SilentlyContinue | Where-Object { $_.CommandLine -match ' mcp' }) {
  Write-Host "AI agents using localplace right now: restart their sessions to get the new version's tools."
}

Write-Host ""
Write-Host "Installed localplace (with privvy) to $dir"
Write-Host "It's open now: the @ is in your system tray. Sign in at the top right for Pro."
Write-Host "In a new terminal:  localplace 3000"
