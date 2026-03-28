$repo = "jimmyalcala/termius-backup"
$installDir = "$env:LOCALAPPDATA\Programs\tb"
$binary = "tb-windows-amd64.exe"

$latest = (Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest").tag_name
$url = "https://github.com/$repo/releases/download/$latest/$binary"

Write-Host "Installing tb $latest for Windows..."

New-Item -ItemType Directory -Force -Path $installDir | Out-Null
Invoke-WebRequest -Uri $url -OutFile "$installDir\tb.exe"

# Add to PATH if not already there
$userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
if ($userPath -notlike "*$installDir*") {
    [Environment]::SetEnvironmentVariable("PATH", "$userPath;$installDir", "User")
    Write-Host "Added $installDir to PATH (restart terminal to take effect)"
}

Write-Host "Installed: $installDir\tb.exe"
Write-Host "Run 'tb help' to get started."
