# Installs or updates atlassian-mcp on Windows amd64, then starts "atlassian-mcp setup".
#   irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1 | iex
param([string]$ReleaseTag = '')

# iex runs this text in the user's own session. The block keeps variables and preferences out of
# that session. Only a script file may call exit, because exit would close the user's window.
& {
    param([string]$ReleaseTag, [bool]$IsFile)

    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $tagPattern = '^v[0-9]+[.][0-9]+[.][0-9]+([-+][A-Za-z0-9.+-]+)?\z'
    $binDir = Join-Path $env:USERPROFILE '.local\bin'
    $installed = Join-Path $binDir 'atlassian-mcp.exe'
    # The new program is prepared next to the old one, so that replacing it is only a rename.
    $stage = Join-Path $binDir ('.atlassian-mcp-' + [guid]::NewGuid().ToString('N'))
    $candidate = Join-Path $stage 'atlassian-mcp.exe'
    $previous = Join-Path $stage 'previous.exe'
    $protocols = [Net.ServicePointManager]::SecurityProtocol
    $unreachable = "Cannot download from github.com. Nothing was installed.`n" +
        'Check your internet connection or proxy, then run the install command again.'
    $lineOpen = $false
    $exitCode = 1
    try {
        try {
            if ($ReleaseTag -and $ReleaseTag -cnotmatch $tagPattern) {
                throw '-ReleaseTag must look like v1.2.3. Nothing was installed.'
            }
            # A 32-bit PowerShell reports the real processor in the first variable.
            if ("$env:PROCESSOR_ARCHITEW6432$env:PROCESSOR_ARCHITECTURE" -notmatch '^AMD64') {
                throw 'This installer supports only Windows amd64. Nothing was installed.'
            }
            [Net.ServicePointManager]::SecurityProtocol = $protocols -bor [Net.SecurityProtocolType]::Tls12

            $tag = $ReleaseTag
            if (-not $tag) {
                try {
                    $tag = [string](Invoke-RestMethod -UseBasicParsing -TimeoutSec 120 -Uri 'https://api.github.com/repos/chiendao1808/atlassian-mcp/releases/latest').tag_name
                } catch {
                    throw $unreachable
                }
                if ($tag -cnotmatch $tagPattern) { throw $unreachable }
            }
            $version = $tag.Substring(1)
            $asset = "atlassian-mcp_${version}_windows_amd64.exe"
            $baseUrl = "https://github.com/chiendao1808/atlassian-mcp/releases/download/$tag"
            $checksums = Join-Path $stage 'checksums.txt'
            [void][IO.Directory]::CreateDirectory($stage)

            Write-Host -NoNewline "Downloading atlassian-mcp $tag ..."
            $lineOpen = $true
            try {
                Invoke-WebRequest -UseBasicParsing -TimeoutSec 120 -Uri "$baseUrl/$asset" -OutFile $candidate
                Invoke-WebRequest -UseBasicParsing -TimeoutSec 120 -Uri "$baseUrl/atlassian-mcp_${version}_checksums.txt" -OutFile $checksums
            } catch {
                throw $unreachable
            }
            Write-Host ' done'

            Write-Host -NoNewline 'Checking the download ...'
            $entry = '^\S+\s+\*?' + [regex]::Escape($asset) + '\s*$'
            $entries = @(Get-Content -LiteralPath $checksums | Where-Object { $_ -cmatch $entry })
            $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $candidate).Hash
            if ($entries.Count -ne 1 -or ($entries[0] -split '\s+')[0] -ne $hash) {
                throw "The download is damaged or was changed. Nothing was installed.`n" +
                    'Run the install command again. If this repeats, tell the maintainer.'
            }
            Write-Host ' done'
            $lineOpen = $false

            # Older programs do not know "setup" and would start a server. Only --help is safe to ask.
            $supported = $false
            $start = New-Object System.Diagnostics.ProcessStartInfo($candidate, '--help')
            $start.UseShellExecute = $false
            $start.CreateNoWindow = $true
            $start.RedirectStandardInput = $true
            $start.RedirectStandardOutput = $true
            $start.RedirectStandardError = $true
            try {
                $process = [System.Diagnostics.Process]::Start($start)
                $process.StandardInput.BaseStream.Close()
                $output = $process.StandardOutput.ReadToEndAsync()
                $null = $process.StandardError.ReadToEndAsync()
                if ($process.WaitForExit(20000)) {
                    $supported = $process.ExitCode -eq 0 -and $output.Wait(5000) -and
                        ($output.Result -split '\r?\n') -ccontains 'Capabilities: setup'
                } else {
                    $process.Kill()
                    [void]$process.WaitForExit(5000)
                }
            } catch {
                $supported = $false
            }
            if (-not $supported) {
                $refusal = "atlassian-mcp $tag does not support this installer. Nothing was changed.`n"
                if ($ReleaseTag) {
                    $refusal += "To get the latest release, run the install command without -ReleaseTag.`n"
                }
                throw $refusal + "To install $tag, use the old installer with -ReleaseTag ${tag}:`n" +
                    '  https://raw.githubusercontent.com/chiendao1808/atlassian-mcp/v1.1.0/scripts/install-from-remote.ps1'
            }

            try {
                if (Test-Path -LiteralPath $installed) {
                    # Windows can rename a running program, so only write access shows that it is in use.
                    [IO.File]::Open($installed, 'Open', 'ReadWrite', 'None').Dispose()
                    [IO.File]::Replace($candidate, $installed, $previous, $true)
                } else {
                    [IO.File]::Move($candidate, $installed)
                }
            } catch {
                $reason = $_.Exception.GetBaseException()
                # A replacement that stops halfway leaves the old program only under its backup name.
                if ((Test-Path -LiteralPath $previous) -and -not (Test-Path -LiteralPath $installed)) {
                    try {
                        [IO.File]::Move($previous, $installed)
                    } catch {
                        throw "Cannot replace atlassian-mcp.exe. Your old program is now here:`n  $previous"
                    }
                }
                if ($reason.HResult -eq 0x80070020) { # ERROR_SHARING_VIOLATION
                    throw "Cannot replace atlassian-mcp.exe because it is in use. Nothing was changed.`n" +
                        "  1. Close all your coding agents (Claude Code, Codex, Cursor, Kiro, OMP).`n" +
                        '  2. Run the install command again.'
                }
                throw "Cannot replace atlassian-mcp.exe. Nothing was changed.`n  $($reason.Message)"
            }
        } finally {
            [Net.ServicePointManager]::SecurityProtocol = $protocols
            # Never delete the only copy of the old program. A virus scanner can hold a new file for a moment.
            if ((Test-Path -LiteralPath $installed) -or -not (Test-Path -LiteralPath $previous)) {
                for ($try = 0; $try -lt 10 -and (Test-Path -LiteralPath $stage); $try++) {
                    if ($try -gt 0) { Start-Sleep -Milliseconds 200 }
                    Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
                }
            }
        }

        if (Test-Path -LiteralPath (Join-Path $env:USERPROFILE '.atlassian-mcp\credentials.json')) {
            $command = 'atlassian-mcp setup'
            $onPath = Get-Command atlassian-mcp -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
            if ($null -eq $onPath -or $onPath.Path -ne $installed) {
                $command = '& "' + ($installed -replace '([$`])', '`$1') + '" setup'
            }
            Write-Host "Updated atlassian-mcp to $tag. Your settings were not changed."
            Write-Host 'Close and reopen your agents to use the new version.'
            Write-Host "To change settings or add an agent, run: $command"
            $exitCode = 0
        } else {
            Write-Host "Installed $installed"
            Write-Host ''
            $ErrorActionPreference = 'Continue'
            & $installed setup
            $exitCode = $LASTEXITCODE
        }
    } catch {
        if ($lineOpen) { Write-Host '' }
        Write-Host $_.Exception.Message
    }
    if ($IsFile) { exit $exitCode }
} $ReleaseTag ([bool]({}).File)
