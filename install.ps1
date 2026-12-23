# Installs fopanel on Windows. Run in an administrator PowerShell.
$ErrorActionPreference = 'Stop'
$repo = if ($env:FOPANEL_REPO) { $env:FOPANEL_REPO } else { 'maitrithanh/fopanel' }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$file = "fopanel-windows-$arch.exe"
$url = "https://github.com/$repo/releases/latest/download"
$dir = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))
try {
  Invoke-WebRequest "$url/$file" -OutFile "$dir\$file" -UseBasicParsing
  Invoke-WebRequest "$url/SHA256SUMS" -OutFile "$dir\SHA256SUMS" -UseBasicParsing
  $line = Get-Content "$dir\SHA256SUMS" | Where-Object { $_.EndsWith("  $file") }
  if (-not $line -or $line.Split(' ')[0] -ne (Get-FileHash "$dir\$file" -Algorithm SHA256).Hash.ToLower()) { throw 'Checksum mismatch, nothing installed' }
  & "$dir\$file" install @args
  if ($LASTEXITCODE) { throw 'Install failed' }
} finally { Remove-Item -Recurse -Force $dir }
