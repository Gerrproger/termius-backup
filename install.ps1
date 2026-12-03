$ErrorActionPreference = "Stop"

$repo = "Gerrproger/termius-backup"
$installDir = "$env:LOCALAPPDATA\Programs\tb"
$apiUrl = "https://api.github.com/repos/$repo/releases/latest"

function Test-UpdateUri {
    param(
        [Uri] $Uri,
        [ValidateSet("api", "asset")] [string] $Kind,
        [string] $Tag,
        [string] $Asset
    )

    if ($Uri.Scheme -ne "https" -or -not [string]::IsNullOrEmpty($Uri.UserInfo) -or $Uri.IsDefaultPort -eq $false) {
        return $false
    }
    if ($Kind -eq "api") {
        return $Uri.Host -eq "api.github.com" -and $Uri.AbsolutePath -eq "/repos/$repo/releases/latest" -and
            [string]::IsNullOrEmpty($Uri.Query) -and [string]::IsNullOrEmpty($Uri.Fragment)
    }
    $expectedPath = "/$repo/releases/download/$Tag/$Asset"
    if ($Uri.Host -eq "github.com") {
        return $Uri.AbsolutePath -eq $expectedPath -and [string]::IsNullOrEmpty($Uri.Query) -and
            [string]::IsNullOrEmpty($Uri.Fragment)
    }
    return $Uri.Host -in @("release-assets.githubusercontent.com", "objects.githubusercontent.com")
}

function Get-ReleaseBytes {
    param(
        [Uri] $Uri,
        [ValidateSet("api", "asset")] [string] $Kind,
        [string] $Tag,
        [string] $Asset
    )

    $handler = [System.Net.Http.HttpClientHandler]::new()
    $handler.AllowAutoRedirect = $false
    $client = [System.Net.Http.HttpClient]::new($handler)
    try {
        $current = $Uri
        for ($redirects = 0; $redirects -le 10; $redirects++) {
            if (-not (Test-UpdateUri $current $Kind $Tag $Asset)) {
                throw "Unsafe update URL or redirect: $current"
            }
            $response = $client.GetAsync($current).GetAwaiter().GetResult()
            try {
                $status = [int] $response.StatusCode
                if ($status -eq 200) {
                    return $response.Content.ReadAsByteArrayAsync().GetAwaiter().GetResult()
                }
                if ($status -notin @(301, 302, 303, 307, 308) -or $null -eq $response.Headers.Location) {
                    throw "Download failed with HTTP status $status: $current"
                }
                if ($response.Headers.Location.IsAbsoluteUri) {
                    $current = $response.Headers.Location
                } else {
                    $current = [Uri]::new($current, $response.Headers.Location)
                }
            } finally {
                $response.Dispose()
            }
        }
        throw "Too many update redirects"
    } finally {
        $client.Dispose()
    }
}

$arch = switch ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
    "X64" { "amd64" }
    "Arm64" { "arm64" }
    default { throw "Unsupported Windows architecture: $_" }
}
$binary = "tb-windows-$arch.exe"

$releaseJson = [Text.Encoding]::UTF8.GetString((Get-ReleaseBytes ([Uri] $apiUrl) "api"))
$latest = (ConvertFrom-Json $releaseJson).tag_name
if ($latest -notmatch '^v\d+\.\d+\.\d+$') {
    throw "Invalid release tag: $latest"
}

Write-Host "Installing tb $latest for Windows/$arch..."

$tempDir = Join-Path ([IO.Path]::GetTempPath()) ("tb-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tempDir | Out-Null
try {
    $baseUrl = "https://github.com/$repo/releases/download/$latest"
    $manifestPath = Join-Path $tempDir "checksums.txt"
    $binaryPath = Join-Path $tempDir $binary
    [IO.File]::WriteAllBytes($manifestPath, (Get-ReleaseBytes ([Uri] "$baseUrl/checksums.txt") "asset" $latest "checksums.txt"))
    [IO.File]::WriteAllBytes($binaryPath, (Get-ReleaseBytes ([Uri] "$baseUrl/$binary") "asset" $latest $binary))

    $escapedBinary = [Regex]::Escape($binary)
    $matches = @(Get-Content $manifestPath | Where-Object {
        $_ -match "^(?<hash>[0-9a-fA-F]{64})\s+\*?$escapedBinary$"
    })
    if ($matches.Count -ne 1) {
        throw "Missing or invalid checksum for $binary"
    }
    $expected = $matches[0].Substring(0, 64).ToLowerInvariant()
    $actual = (Get-FileHash -Algorithm SHA256 $binaryPath).Hash.ToLowerInvariant()
    if ($expected -ne $actual) {
        throw "Checksum mismatch for $binary"
    }

    New-Item -ItemType Directory -Force -Path $installDir | Out-Null
    $stagedPath = Join-Path $installDir "tb.exe.new"
    Copy-Item -Path $binaryPath -Destination $stagedPath -Force
    Move-Item -Path $stagedPath -Destination (Join-Path $installDir "tb.exe") -Force
} finally {
    Remove-Item -Recurse -Force $tempDir -ErrorAction SilentlyContinue
}

# Add to PATH if not already there
$userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
if ($userPath -notlike "*$installDir*") {
    [Environment]::SetEnvironmentVariable("PATH", "$userPath;$installDir", "User")
    Write-Host "Added $installDir to PATH (restart terminal to take effect)"
}

Write-Host "Installed: $installDir\tb.exe"
Write-Host "Run 'tb help' to get started."
