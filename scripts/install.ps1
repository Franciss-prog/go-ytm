# ytm-go Windows installer for PowerShell 5.1 and 7+.
# Usage: iwr -useb https://raw.githubusercontent.com/Franciss-Prog/go-ytm/master/scripts/install.ps1 | iex
# Optional: $env:YTM_VERSION (e.g. "0.2.0"), $env:YTM_INSTALL_DIR.
& {
    $prevErrorAction = $ErrorActionPreference
    $prevProgress = $ProgressPreference
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'

    $prevTls = $null
    $tlsChanged = $false
    if ($PSVersionTable.PSVersion.Major -lt 6) {
        $prevTls = [Net.ServicePointManager]::SecurityProtocol
        [Net.ServicePointManager]::SecurityProtocol = $prevTls -bor [Net.SecurityProtocolType]::Tls12
        $tlsChanged = $true
    }

    $tmpDir = $null
    $staged = $null
    try {
        function Invoke-Web {
            param([string]$Uri, [string]$OutFile)
            $params = @{
                Uri        = $Uri
                Headers    = @{ 'User-Agent' = 'ytm-go-installer' }
                ErrorAction = 'Stop'
            }
            if ($OutFile) { $params.OutFile = $OutFile }
            if ($PSVersionTable.PSVersion.Major -lt 6) { $params.UseBasicParsing = $true }
            return Invoke-WebRequest @params
        }

        function Get-YtmArch {
            if (-not [Environment]::Is64BitOperatingSystem) {
                throw 'ytm-go requires 64-bit Windows; a 32-bit OS is not supported.'
            }
            try {
                $name = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
                if ($name -eq 'X64') { return 'amd64' }
                if ($name -eq 'Arm64') { return 'arm64' }
            } catch {
                # Older .NET Framework: fall back to the process environment.
            }
            $raw = $env:PROCESSOR_ARCHITECTURE
            if (-not [Environment]::Is64BitProcess -and $env:PROCESSOR_ARCHITEW6432) {
                $raw = $env:PROCESSOR_ARCHITEW6432
            }
            if ($raw -eq 'AMD64') { return 'amd64' }
            if ($raw -eq 'ARM64') { return 'arm64' }
            throw "Unsupported Windows architecture '$raw'. Only amd64 and arm64 are supported."
        }

        function Get-YtmInstallDir {
            $dir = $env:YTM_INSTALL_DIR
            if ([string]::IsNullOrWhiteSpace($dir)) {
                if (-not $env:LOCALAPPDATA) {
                    throw 'LOCALAPPDATA is not set; set YTM_INSTALL_DIR to choose an install directory.'
                }
                $base = Join-Path $env:LOCALAPPDATA 'Programs'
                return [IO.Path]::GetFullPath((Join-Path $base 'ytm-go'))
            }
            $expanded = [Environment]::ExpandEnvironmentVariables($dir.Trim())
            if ($expanded -eq '~' -or $expanded.StartsWith('~\') -or $expanded.StartsWith('~/')) {
                $homeDir = [Environment]::GetFolderPath('UserProfile')
                if ($expanded -eq '~') {
                    $expanded = $homeDir
                } else {
                    $expanded = Join-Path $homeDir $expanded.Substring(2)
                }
            }
            return [IO.Path]::GetFullPath($expanded)
        }

        function Get-NormPath {
            param([string]$Value)
            return [Environment]::ExpandEnvironmentVariables($Value.Trim()).TrimEnd([char[]]@('\', '/'))
        }

        function Add-YtmToPath {
            param([string]$Dir)
            $target = Get-NormPath $Dir
            $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
            $found = $false
            if ($userPath) {
                foreach ($part in ($userPath -split ';')) {
                    if ($part.Trim().Length -eq 0) { continue }
                    if ((Get-NormPath $part) -ieq $target) { $found = $true; break }
                }
            }
            if (-not $found) {
                if ($userPath -and $userPath.Trim().Length -gt 0) {
                    $newUserPath = $userPath.TrimEnd(';') + ';' + $target
                } else {
                    $newUserPath = $target
                }
                [Environment]::SetEnvironmentVariable('Path', $newUserPath, 'User')
            }

            $sessionPath = $env:Path
            $foundSession = $false
            if ($sessionPath) {
                foreach ($part in ($sessionPath -split ';')) {
                    if ($part.Trim().Length -eq 0) { continue }
                    if ((Get-NormPath $part) -ieq $target) { $foundSession = $true; break }
                }
            }
            if (-not $foundSession) {
                if ($sessionPath -and $sessionPath.Trim().Length -gt 0) {
                    $env:Path = $sessionPath.TrimEnd(';') + ';' + $target
                } else {
                    $env:Path = $target
                }
            }
        }

        $arch = Get-YtmArch
        $version = $env:YTM_VERSION
        if (-not [string]::IsNullOrWhiteSpace($version)) {
            $version = $version.Trim()
            if ($version -eq 'latest') { $version = '' }
        } else {
            $version = ''
        }
        if (-not $version) {
            $apiParams = @{
                Uri         = 'https://api.github.com/repos/Franciss-Prog/go-ytm/releases/latest'
                Headers     = @{ 'User-Agent' = 'ytm-go-installer' }
                ErrorAction = 'Stop'
            }
            if ($PSVersionTable.PSVersion.Major -lt 6) { $apiParams.UseBasicParsing = $true }
            $release = Invoke-RestMethod @apiParams
            if (-not $release -or -not $release.tag_name) {
                throw 'Could not determine the latest ytm-go release from GitHub.'
            }
            $version = [string]$release.tag_name
        }
        $version = $version -replace '^[vV]', ''
        if ($version -notmatch '^[0-9A-Za-z][0-9A-Za-z._-]*$') {
            throw "Invalid YTM_VERSION '$version'."
        }

        $asset = "ytm_${version}_windows_${arch}.zip"
        $releaseBase = "https://github.com/Franciss-Prog/go-ytm/releases/download/v$version/"
        $installDir = Get-YtmInstallDir
        $destExe = Join-Path $installDir 'ytm.exe'

        $tmpDir = Join-Path ([IO.Path]::GetTempPath()) ('ytm-go-install-' + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
        $checksumsPath = Join-Path $tmpDir 'checksums.txt'
        $zipPath = Join-Path $tmpDir $asset

        Invoke-Web -Uri ($releaseBase + 'checksums.txt') -OutFile $checksumsPath | Out-Null
        Invoke-Web -Uri ($releaseBase + $asset) -OutFile $zipPath | Out-Null

        $expected = $null
        foreach ($line in (Get-Content -LiteralPath $checksumsPath)) {
            $parts = @($line.Trim() -split '\s+', 2)
            if ($parts.Count -eq 2) {
                $name = $parts[1].Trim()
                if ($name.StartsWith('*')) { $name = $name.Substring(1) }
                if ($name -eq $asset) {
                    $expected = $parts[0].Trim().ToLowerInvariant()
                    break
                }
            }
        }
        if (-not $expected) {
            throw "checksums.txt has no entry for $asset."
        }
        $actual = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actual -ne $expected) {
            throw "SHA-256 mismatch for $asset (expected $expected, got $actual). Aborting without installing."
        }

        $extractDir = Join-Path $tmpDir 'extract'
        Expand-Archive -LiteralPath $zipPath -DestinationPath $extractDir -Force
        $srcExe = Join-Path $extractDir 'ytm.exe'
        if (-not (Test-Path -LiteralPath $srcExe -PathType Leaf)) {
            throw "Archive $asset does not contain ytm.exe at its root."
        }

        New-Item -ItemType Directory -Path $installDir -Force | Out-Null
        $staged = Join-Path $installDir ('.ytm.exe.' + [Guid]::NewGuid().ToString('N') + '.new')
        Copy-Item -LiteralPath $srcExe -Destination $staged -Force
        try {
            if (Test-Path -LiteralPath $destExe -PathType Leaf) {
                try {
                    $nullString = [System.Management.Automation.Language.NullString]::Value
                    [IO.File]::Replace($staged, $destExe, $nullString)
                } catch {
                    throw "Could not replace $destExe. Close ytm.exe if it is running and run the installer again; the existing copy was kept. $($_.Exception.Message)"
                }
            } else {
                Move-Item -LiteralPath $staged -Destination $destExe -Force
            }
        } finally {
            if ($staged -and (Test-Path -LiteralPath $staged)) {
                Remove-Item -LiteralPath $staged -Force -ErrorAction SilentlyContinue
            }
        }

        Add-YtmToPath -Dir $installDir

        $deps = @(
            @{ Name = 'mpv'; Hint = 'scoop install mpv' },
            @{ Name = 'yt-dlp'; Hint = 'scoop install yt-dlp' },
            @{ Name = 'deno'; Hint = 'scoop install deno' }
        )
        $missing = @()
        foreach ($dep in $deps) {
            if (-not (Get-Command -Name $dep.Name -CommandType Application -ErrorAction SilentlyContinue)) {
                $missing += $dep
            }
        }

        Write-Host ''
        Write-Host "Installed ytm $version to $installDir"
        if ($missing.Count -gt 0) {
            Write-Host ''
            Write-Host 'Missing dependencies (install these yourself):'
            foreach ($dep in $missing) {
                Write-Host ("  {0} not found - install: {1}" -f $dep.Name, $dep.Hint)
            }
        }
        Write-Host ''
        Write-Host 'Next steps:'
        Write-Host '  ytm doctor    # check mpv, yt-dlp, config and terminal'
        Write-Host '  ytm setup     # sign in to YouTube Music (optional)'
        Write-Host '  ytm           # start the player'
    } finally {
        if ($tmpDir -and (Test-Path -LiteralPath $tmpDir)) {
            Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        }
        $ErrorActionPreference = $prevErrorAction
        $ProgressPreference = $prevProgress
        if ($tlsChanged -and $prevTls -ne $null) {
            [Net.ServicePointManager]::SecurityProtocol = $prevTls
        }
    }
}
