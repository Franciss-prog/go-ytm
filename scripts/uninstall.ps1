# ytm-go Windows uninstaller for PowerShell 5.1 and 7+.
# Usage: iwr -useb https://raw.githubusercontent.com/Franciss-Prog/go-ytm/master/scripts/uninstall.ps1 | iex
# Optional: $env:YTM_INSTALL_DIR (must match install), $env:YTM_PURGE = "1" to remove config and data.
& {
    $prevErrorAction = $ErrorActionPreference
    $ErrorActionPreference = 'Stop'
    try {
        function Get-YtmInstallDir {
            $dir = $env:YTM_INSTALL_DIR
            if ([string]::IsNullOrWhiteSpace($dir)) {
                if (-not $env:LOCALAPPDATA) {
                    throw 'LOCALAPPDATA is not set; set YTM_INSTALL_DIR to the directory ytm was installed to.'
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

        function Remove-FromPathList {
            param([string]$PathValue, [string]$Target)
            if ($null -eq $PathValue -or $PathValue.Length -eq 0) { return $PathValue }
            $kept = @()
            $changed = $false
            foreach ($part in ($PathValue -split ';')) {
                if ($part.Trim().Length -gt 0 -and (Get-NormPath $part) -ieq $Target) {
                    $changed = $true
                    continue
                }
                $kept += $part
            }
            if (-not $changed) { return $PathValue }
            return ($kept -join ';')
        }

        $installDir = Get-YtmInstallDir
        $target = Get-NormPath $installDir
        $destExe = Join-Path $installDir 'ytm.exe'
        $removed = $false
        if (Test-Path -LiteralPath $destExe -PathType Leaf) {
            try {
                Remove-Item -LiteralPath $destExe -Force -ErrorAction Stop
                $removed = $true
            } catch {
                throw "Could not remove $destExe. Close ytm.exe if it is running and try again. $($_.Exception.Message)"
            }
        }

        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        if ($null -ne $userPath) {
            $newUserPath = Remove-FromPathList -PathValue $userPath -Target $target
            if ($newUserPath -ne $userPath) {
                [Environment]::SetEnvironmentVariable('Path', $newUserPath, 'User')
            }
        }
        if ($env:Path) {
            $newSessionPath = Remove-FromPathList -PathValue $env:Path -Target $target
            if ($newSessionPath -ne $env:Path) {
                $env:Path = $newSessionPath
            }
        }

        if (Test-Path -LiteralPath $installDir) {
            $remaining = @(Get-ChildItem -LiteralPath $installDir -Force -ErrorAction SilentlyContinue)
            if ($remaining.Count -eq 0) {
                Remove-Item -LiteralPath $installDir -Force
            }
        }

        if ($env:YTM_PURGE -eq '1') {
            $dataPaths = @()
            if ($env:APPDATA) { $dataPaths += (Join-Path $env:APPDATA 'ytm-go') }
            if ($env:LOCALAPPDATA) { $dataPaths += (Join-Path $env:LOCALAPPDATA 'ytm-go') }
            if ($env:YTM_GO_CONFIG_DIR) { $dataPaths += $env:YTM_GO_CONFIG_DIR }
            foreach ($p in $dataPaths) {
                if ($p -and (Test-Path -LiteralPath $p)) {
                    Remove-Item -LiteralPath $p -Recurse -Force
                }
            }
            Write-Host 'Removed ytm-go config, cache and data.'
        } else {
            Write-Host 'Kept ytm-go config and data (set YTM_PURGE=1 to remove them).'
        }

        if ($removed) {
            Write-Host "Uninstalled ytm from $installDir"
        } else {
            Write-Host "No ytm.exe found in $installDir"
        }
    } finally {
        $ErrorActionPreference = $prevErrorAction
    }
}
