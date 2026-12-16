# privvy installer for Windows.
#
#   irm https://localplace.dev/privvy/install-windows.txt | iex
# (served as .txt so PowerShell receives it as text; install.ps1 is the same file)
#
# Downloads the latest privvy.exe from GitHub into
# %LOCALAPPDATA%\Programs\privvy, adds it to your PATH (for you only, no admin)
# and adds Start menu and desktop shortcuts. Read it first if you like.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$repo = 'localplace-dev/privvy'
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$url  = "https://github.com/$repo/releases/latest/download/privvy-windows-$arch.exe"
$dir  = Join-Path $env:LOCALAPPDATA 'Programs\privvy'
$exe  = Join-Path $dir 'privvy.exe'

Write-Host "Downloading privvy ($arch)..."
New-Item -ItemType Directory -Force -Path $dir | Out-Null
for ($i = 1; $i -le 4; $i++) {
  try { Invoke-WebRequest -Uri $url -OutFile $exe -UseBasicParsing; break }
  catch { if ($i -eq 4) { throw }; Start-Sleep -Seconds (2 * $i) }
}
# Files fetched this way aren't marked as downloaded from the internet; clear it anyway.
Unblock-File -Path $exe -ErrorAction SilentlyContinue

# Add to the user PATH (no admin needed)
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not ($userPath -split ';' | Where-Object { $_ -eq $dir })) {
  [Environment]::SetEnvironmentVariable('Path', ($userPath.TrimEnd(';') + ";$dir"), 'User')
  $env:Path += ";$dir"
}

# Start menu and desktop shortcuts (they show the icon built into privvy.exe)
$ws = New-Object -ComObject WScript.Shell
$places = @(
  (Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\privvy.lnk'),
  (Join-Path ([Environment]::GetFolderPath('Desktop')) 'privvy.lnk')
)
foreach ($lnk in $places) {
  $s = $ws.CreateShortcut($lnk)
  $s.TargetPath = $exe
  $s.IconLocation = "$exe,0"
  $s.Description = 'privvy - private browser'
  $s.Save()
}

Write-Host "Installed privvy to $exe"
Write-Host "Open a new terminal and try:  privvy example.com"
Write-Host "Or open privvy from your desktop or the Start menu."
