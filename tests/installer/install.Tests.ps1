# Contract tests for the thin installer, run the way users run it: irm | iex.
# Everything external is faked. Each case runs in a child host with its own home and an explicit
# environment; the developer's User environment, agents and network are never reached.
Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = Split-Path -Parent (Split-Path -Parent $ScriptDir)
$Installer = Join-Path $RepoRoot 'scripts\install.ps1'
$SystemRoot = $env:SystemRoot
$PowerShellExe = Join-Path $SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
$Csc = Join-Path $SystemRoot 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
$TmpRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("atlassian-mcp-thin-installer-tests-{0}" -f ([guid]::NewGuid().ToString('N')))
$RunTimeoutSec = 90
$Releases = 'https://github.com/chiendao1808/atlassian-mcp/releases'
$TestFilter = [string]$env:INSTALLER_TEST_FILTER

function Fail($Message) {
    throw "FAIL: $Message"
}

# Refuses to launch an installer that could reach past the private fixtures.
function Assert-SafeToRun {
    if (-not (Test-Path -LiteralPath $Installer -PathType Leaf)) {
        Fail 'missing approved surface: scripts/install.ps1'
    }
    $tokens = $null
    $errors = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile($Installer, [ref]$tokens, [ref]$errors)
    if (@($errors).Count -ne 0) { Fail 'scripts/install.ps1 does not parse' }
    $code = @($tokens | Where-Object { $_.Kind -ne 'Comment' } | ForEach-Object { $_.Text }) -join ' '
    $unsafe = 'EnvironmentVariableTarget|EnvironmentVariable[^)]*[''"](User|Machine)[''"]|HKCU:|HKLM:|HKEY_|Registry|\bsetx\b|GetFolderPath|taskkill|\bGet-Process\b|GetProcesses|Win32_Process|Stop-Process\s+-Name'
    if ($code -match $unsafe) {
        Fail "refusing to run scripts/install.ps1, it cannot be isolated: $($Matches[0])"
    }
}

# A candidate records every invocation as "version|arguments|path". "--hold" keeps it running.
# Help mode: ok | none | near | error | hang
function Get-Candidate($Version, $Mode) {
    $exe = Join-Path $TmpRoot "candidates\$Version-$Mode.exe"
    if (Test-Path -LiteralPath $exe) { return $exe }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $exe) | Out-Null
    $body = switch ($Mode) {
        'ok' { 'Console.WriteLine("Usage: atlassian-mcp"); Console.WriteLine("Capabilities: setup");' }
        'none' { 'Console.WriteLine("Usage: atlassian-mcp");' }
        'near' { 'Console.WriteLine("Capabilities: setup-preview"); Console.WriteLine("No Capabilities: setup here");' }
        'error' { 'Console.WriteLine("Capabilities: setup"); return 1;' }
        'hang' { 'System.Threading.Thread.Sleep(600000);' }
    }
    $source = @"
using System;
class Candidate {
    static int Main(string[] args) {
        if (args.Length == 1 && args[0] == "--hold") { System.Threading.Thread.Sleep(600000); return 0; }
        System.IO.File.AppendAllText(Environment.GetEnvironmentVariable("CANDIDATE_LOG"),
            "$Version|" + string.Join(" ", args) + "|" + System.Reflection.Assembly.GetExecutingAssembly().Location + "\n");
        if (args.Length == 1 && args[0] == "--help") { $body }
        return 0;
    }
}
"@
    $sourcePath = "$exe.cs"
    [System.IO.File]::WriteAllText($sourcePath, $source)
    $output = & $Csc /nologo "/out:$exe" $sourcePath
    if ($LASTEXITCODE -ne 0) { Fail "harness: candidate did not compile: $output" }
    $exe
}

function Get-Sha256($Path) {
    (Get-FileHash -Algorithm SHA256 -LiteralPath $Path).Hash.ToLowerInvariant()
}

function Publish-Release($Case, $Version, $Mode) {
    $dir = Join-Path $Case.Release "v$Version"
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $asset = "atlassian-mcp_${Version}_windows_amd64.exe"
    Copy-Item -LiteralPath (Get-Candidate $Version $Mode) -Destination (Join-Path $dir $asset) -Force
    Set-Content -LiteralPath (Join-Path $dir "atlassian-mcp_${Version}_checksums.txt") -Encoding ASCII -Value ("{0}  {1}" -f (Get-Sha256 (Join-Path $dir $asset)), $asset)
}

function New-Case($Name) {
    $dir = Join-Path $TmpRoot $Name
    $userHome = Join-Path $dir 'user home'
    $case = [pscustomobject]@{
        Dir = $dir
        Home = $userHome
        BinDir = Join-Path $userHome '.local\bin'
        Installed = Join-Path $userHome '.local\bin\atlassian-mcp.exe'
        Settings = Join-Path $userHome '.atlassian-mcp'
        Release = Join-Path $dir 'release'
        Urls = Join-Path $dir 'urls.log'
        Log = Join-Path $dir 'candidate.log'
        Forbidden = Join-Path $dir 'forbidden.log'
        Output = ''
    }
    New-Item -ItemType Directory -Force -Path $userHome, (Join-Path $dir 'appdata'), (Join-Path $dir 'localappdata'), (Join-Path $dir 'temp'), (Join-Path $dir 'fake'), (Join-Path $dir 'work') | Out-Null
    foreach ($tool in @('git', 'go', 'claude', 'codex', 'cursor', 'kiro', 'kiro-cli', 'omp')) {
        Set-Content -LiteralPath (Join-Path $dir "fake\$tool.cmd") -Encoding ASCII -Value "@echo $tool %*>>`"%FAKE_CASE%\forbidden.log`"`r`n@exit /b 99"
    }
    Publish-Release $case '1.2.3' 'ok'
    Publish-Release $case '9.9.9' 'ok'
    $case
}

function Install-Sentinel($Case) {
    New-Item -ItemType Directory -Force -Path $Case.BinDir | Out-Null
    Copy-Item -LiteralPath (Get-Candidate '1.0.0' 'ok') -Destination $Case.Installed
}

# The child host fakes the downloaders, pipes the script into Invoke-Expression as "irm | iex"
# does (or calls it with arguments), then runs one more command to prove the host survived.
# "latest" moves from v1.2.3 to v9.9.9 after the first lookup, so a second resolution shows.
# The child sets PSModulePath itself, since 5.1 re-adds hosted images' many modules at startup (20+ s to analyze).
$HostScript = @'
$env:PSModulePath = $PSHOME + '\Modules'
$ErrorActionPreference = 'Continue'
if ($HOME -ne $env:USERPROFILE) { Write-Output "harness: HOME was not isolated: $HOME"; exit 97 }
[System.Net.WebRequest]::DefaultWebProxy = New-Object System.Net.WebProxy('http://127.0.0.1:9')
function Get-FakeRelease([string]$Uri, [string]$OutFile) {
    Add-Content -LiteralPath (Join-Path $env:FAKE_CASE 'urls.log') -Value $Uri
    if ($env:FAKE_FAIL_URL -and $Uri.Contains($env:FAKE_FAIL_URL)) { throw 'fake network failure' }
    if ($Uri -ceq 'https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1') {
        return [System.IO.File]::ReadAllText($env:FAKE_INSTALLER)
    }
    if ($Uri -ceq 'https://api.github.com/repos/chiendao1808/atlassian-mcp/releases/latest') {
        $seen = Join-Path $env:FAKE_CASE 'latest-seen'
        $tag = 'v1.2.3'
        if (Test-Path -LiteralPath $seen) { $tag = 'v9.9.9' }
        Set-Content -LiteralPath $seen -Value $tag
        $json = '{"tag_name":"' + $tag + '"}'
        if ($OutFile) { Set-Content -LiteralPath $OutFile -Value $json -Encoding ASCII; return }
        return $json
    }
    $prefix = 'https://github.com/chiendao1808/atlassian-mcp/releases/download/'
    if (-not $Uri.StartsWith($prefix)) { throw "unexpected URL: $Uri" }
    $file = Join-Path (Join-Path $env:FAKE_CASE 'release') $Uri.Substring($prefix.Length).Replace('/', '\')
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { throw "404: $Uri" }
    if ($OutFile) { Copy-Item -LiteralPath $file -Destination $OutFile -Force; return }
    return [System.IO.File]::ReadAllText($file)
}
function Invoke-WebRequest {
    param([Parameter(Position = 0)][string]$Uri, [string]$OutFile, [switch]$UseBasicParsing, [int]$TimeoutSec, $Headers)
    $content = Get-FakeRelease $Uri $OutFile
    if (-not $OutFile) { [pscustomobject]@{ Content = $content; StatusCode = 200 } }
}
function Invoke-RestMethod {
    param([Parameter(Position = 0)][string]$Uri, [string]$OutFile, [switch]$UseBasicParsing, [int]$TimeoutSec, $Headers)
    $content = Get-FakeRelease $Uri $OutFile
    if (-not $OutFile) {
        if ($Uri -like 'https://api.github.com/*') { ConvertFrom-Json $content } else { $content }
    }
}
Set-Alias -Name irm -Value Invoke-RestMethod -Force
Set-Alias -Name iwr -Value Invoke-WebRequest -Force
try {
    if ($env:FAKE_RELEASE_TAG) {
        & $env:FAKE_INSTALLER -ReleaseTag $env:FAKE_RELEASE_TAG
    } else {
        irm https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.ps1 | iex
    }
} catch {
    Write-Output "$_"
}
Write-Output 'HOST-SURVIVED'
'@

# Runs one install in a child host and fails when the host did not reach its next command.
function Invoke-Installer($Case, [hashtable]$ExtraEnv = @{}) {
    $runner = Join-Path $Case.Dir 'host.ps1'
    Set-Content -LiteralPath $runner -Value $HostScript -Encoding ASCII
    $start = New-Object System.Diagnostics.ProcessStartInfo
    $start.FileName = $PowerShellExe
    $start.Arguments = "-NoProfile -ExecutionPolicy Bypass -File `"$runner`""
    $start.WorkingDirectory = Join-Path $Case.Dir 'work'
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardInput = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.EnvironmentVariables.Clear()
    $temp = Join-Path $Case.Dir 'temp'
    $environment = @{
        SystemRoot = $SystemRoot; windir = $SystemRoot; SystemDrive = $env:SystemDrive
        ComSpec = Join-Path $SystemRoot 'System32\cmd.exe'
        PATH = "$(Join-Path $Case.Dir 'fake');$SystemRoot\System32;$SystemRoot;$(Split-Path -Parent $PowerShellExe)"
        PATHEXT = '.COM;.EXE;.BAT;.CMD'
        PROCESSOR_ARCHITECTURE = 'AMD64'
        USERPROFILE = $Case.Home; HOME = $Case.Home
        HOMEDRIVE = $Case.Home.Substring(0, 2); HOMEPATH = $Case.Home.Substring(2)
        APPDATA = Join-Path $Case.Dir 'appdata'; LOCALAPPDATA = Join-Path $Case.Dir 'localappdata'
        TEMP = $temp; TMP = $temp
        PSModuleAnalysisCachePath = Join-Path $Case.Dir 'module-cache\ModuleAnalysisCache'
        HTTP_PROXY = 'http://127.0.0.1:9'; HTTPS_PROXY = 'http://127.0.0.1:9'
        FAKE_CASE = $Case.Dir; FAKE_INSTALLER = $Installer; CANDIDATE_LOG = $Case.Log
    }
    foreach ($key in $environment.Keys) { $start.EnvironmentVariables[$key] = [string]$environment[$key] }
    foreach ($key in $ExtraEnv.Keys) { $start.EnvironmentVariables[$key] = [string]$ExtraEnv[$key] }

    $process = [System.Diagnostics.Process]::Start($start)
    $process.StandardInput.Close()
    $stdout = $process.StandardOutput.ReadToEndAsync()
    $stderr = $process.StandardError.ReadToEndAsync()
    if (-not $process.WaitForExit($RunTimeoutSec * 1000)) {
        & (Join-Path $SystemRoot 'System32\taskkill.exe') /T /F /PID $process.Id | Out-Null
        Fail "installer did not finish within ${RunTimeoutSec}s"
    }
    $Case.Output = $stdout.Result + $stderr.Result
    if ($Case.Output -cnotmatch '(?m)^HOST-SURVIVED\r?$') {
        Fail "the PowerShell host did not survive the installer (exit $($process.ExitCode)): $($Case.Output)"
    }
}

# Ignores whitespace so a message wrapped by the host still matches.
function Assert-Says($Case, $Text) {
    if (($Case.Output -replace '\s', '').IndexOf(($Text -replace '\s', ''), [System.StringComparison]::Ordinal) -lt 0) {
        Fail "output does not say '$Text': $($Case.Output)"
    }
}

function Get-LogLines($Path) {
    if (Test-Path -LiteralPath $Path) { @(Get-Content -LiteralPath $Path) } else { @() }
}

function Assert-EnvironmentUntouched($Case) {
    if (Test-Path -LiteralPath $Case.Forbidden) { Fail "installer called: $(Get-LogLines $Case.Forbidden)" }
}

function Assert-Refused($Case) {
    if ((Get-Sha256 $Case.Installed) -ne (Get-Sha256 (Get-Candidate '1.0.0' 'ok'))) { Fail "installed binary changed: $($Case.Output)" }
    $names = @(Get-ChildItem -LiteralPath $Case.BinDir -Force | ForEach-Object { $_.Name })
    if ($names.Count -ne 1) { Fail "leftover files in the install directory: $names" }
    if (Test-Path -LiteralPath $Case.Settings) { Fail 'a refused install created settings' }
    Assert-EnvironmentUntouched $Case
}

function Assert-Installed($Case, $Version) {
    if (-not (Test-Path -LiteralPath $Case.Installed)) { Fail "nothing installed: $($Case.Output)" }
    $asset = Join-Path $Case.Release "v$Version\atlassian-mcp_${Version}_windows_amd64.exe"
    if ((Get-Sha256 $Case.Installed) -ne (Get-Sha256 $asset)) { Fail "installed binary is not the v$Version asset: $($Case.Output)" }
}

function Assert-DownloadsFrom($Case, $Tag) {
    $urls = @(Get-LogLines $Case.Urls)
    $version = $Tag.TrimStart('v')
    foreach ($name in @("atlassian-mcp_${version}_windows_amd64.exe", "atlassian-mcp_${version}_checksums.txt")) {
        if ($urls -cnotcontains "$Releases/download/$Tag/$name") { Fail "missing download of $Tag/$name in: $urls" }
    }
    if (@($urls | Where-Object { $_ -like '*/releases/download/*' -and $_ -notlike "*/releases/download/$Tag/*" }).Count -ne 0) {
        Fail "assets came from more than tag ${Tag}: $urls"
    }
}

function Assert-LatestLookups($Case, $Want) {
    $got = @(Get-LogLines $Case.Urls | Where-Object { $_ -like 'https://api.github.com/*/releases/latest' }).Count
    if ($got -ne $Want) { Fail "latest release was resolved $got times, want $Want" }
}

# The candidate is checked with top-level --help only, then setup runs from the installed path.
function Assert-CheckedThenSetup($Case, $Version) {
    $lines = @(Get-LogLines $Case.Log)
    if ($lines.Count -ne 2) { Fail "want --help then setup, got: $lines ; $($Case.Output)" }
    if (-not $lines[0].StartsWith("$Version|--help|")) { Fail "first candidate run was not top-level --help: $($lines[0])" }
    if ($lines[1] -ne "$Version|setup|$($Case.Installed)") { Fail "setup did not run from the installed binary: $($lines[1])" }
}

# A refused build is only ever asked for --help.
function Assert-OnlyHelp($Case, $Version) {
    $lines = @(Get-LogLines $Case.Log)
    if ($lines.Count -ne 1 -or -not $lines[0].StartsWith("$Version|--help|")) { Fail "want only --help, got: $lines ; $($Case.Output)" }
}

function Test-FreshInstallResolvesLatestOnceAndStartsSetup {
    $case = New-Case 'fresh'
    Invoke-Installer $case
    Assert-Installed $case '1.2.3'
    Assert-LatestLookups $case 1
    Assert-DownloadsFrom $case 'v1.2.3'
    Assert-CheckedThenSetup $case '1.2.3'
    Assert-Says $case "Installed $($case.Installed)"
    Assert-EnvironmentUntouched $case
}

function Test-ReleaseTagPinsBothAssetsWithoutResolvingLatest {
    $case = New-Case 'pinned'
    Invoke-Installer $case @{ FAKE_RELEASE_TAG = 'v9.9.9' }
    Assert-Installed $case '9.9.9'
    Assert-LatestLookups $case 0
    Assert-DownloadsFrom $case 'v9.9.9'
    Assert-CheckedThenSetup $case '9.9.9'
    Assert-EnvironmentUntouched $case
}

function Test-UpdateWithExistingSettingsSkipsSetup {
    $case = New-Case 'update'
    Install-Sentinel $case
    New-Item -ItemType Directory -Force -Path $case.Settings | Out-Null
    $credentials = Join-Path $case.Settings 'credentials.json'
    Set-Content -LiteralPath $credentials -Value '{ not json, fixture-secret-do-not-print' -Encoding ASCII
    $before = Get-Sha256 $credentials
    Invoke-Installer $case
    Assert-Installed $case '1.2.3'
    Assert-OnlyHelp $case '1.2.3'
    if ((Get-Sha256 $credentials) -ne $before) { Fail 'saved settings changed' }
    if ($case.Output.Contains('fixture-secret-do-not-print')) { Fail 'saved settings were printed' }
    Assert-Says $case 'Updated atlassian-mcp to v1.2.3. Your settings were not changed.'
    Assert-EnvironmentUntouched $case
}

function Test-DamagedDownloadIsNeverRunOrInstalled {
    $asset = 'atlassian-mcp_1.2.3_windows_amd64.exe'
    foreach ($kind in @('mismatch', 'missing', 'duplicate')) {
        $case = New-Case "damaged-$kind"
        Install-Sentinel $case
        $sums = Join-Path $case.Release 'v1.2.3\atlassian-mcp_1.2.3_checksums.txt'
        $zero = '0' * 64
        switch ($kind) {
            'mismatch' { Set-Content -LiteralPath $sums -Value "$zero  $asset" -Encoding ASCII }
            'missing' { Set-Content -LiteralPath $sums -Value "$zero  some-other-asset" -Encoding ASCII }
            'duplicate' { Add-Content -LiteralPath $sums -Value "$zero  $asset" -Encoding ASCII }
        }
        Invoke-Installer $case
        Assert-Refused $case
        if (@(Get-LogLines $case.Log).Count -ne 0) { Fail "$kind download was executed" }
        if ($kind -eq 'mismatch') { Assert-Says $case 'The download is damaged or was changed. Nothing was installed.' }
    }
}

# REQ-029: the processor is checked before anything is looked up or downloaded.
function Test-UnsupportedArchitectureChangesNothing {
    foreach ($architecture in @('ARM64', 'x86')) {
        $case = New-Case "arch-$architecture"
        Install-Sentinel $case
        Invoke-Installer $case @{ PROCESSOR_ARCHITECTURE = $architecture }
        Assert-Refused $case
        Assert-Says $case 'This installer supports only Windows amd64. Nothing was installed.'
        if (@(Get-LogLines $case.Urls | Where-Object { $_ -notlike '*/latest/download/install.ps1' }).Count -ne 0) { Fail "downloaded on $architecture" }
        if (@(Get-LogLines $case.Log).Count -ne 0) { Fail 'a candidate ran' }
    }
}

function Test-UnavailableDownloadChangesNothing {
    $index = 0
    foreach ($part in @('/releases/latest', '_windows_amd64.exe', '_checksums.txt')) {
        $index++
        $case = New-Case "unavailable-$index"
        Install-Sentinel $case
        # "latest/download/install.ps1" is the pipeline itself and must stay reachable.
        if ($part -eq '/releases/latest') { $part = 'api.github.com' }
        Invoke-Installer $case @{ FAKE_FAIL_URL = $part }
        Assert-Refused $case
        if (@(Get-LogLines $case.Log).Count -ne 0) { Fail 'a candidate ran without a complete download' }
        Assert-Says $case 'Cannot download from github.com. Nothing was installed.'
    }
}

function Test-OldReleaseIsRefusedWithTheLegacyLink {
    $case = New-Case 'old-release'
    Publish-Release $case '1.1.0' 'none'
    Install-Sentinel $case
    Invoke-Installer $case @{ FAKE_RELEASE_TAG = 'v1.1.0' }
    Assert-Refused $case
    Assert-OnlyHelp $case '1.1.0'
    Assert-Says $case 'atlassian-mcp v1.1.0 does not support this installer. Nothing was changed.'
    Assert-Says $case 'https://raw.githubusercontent.com/chiendao1808/atlassian-mcp/v1.1.0/scripts/install-from-remote.ps1'
    Assert-Says $case '-ReleaseTag v1.1.0'
}

function Test-CandidateWithoutWorkingCapabilityHelpIsRefused {
    foreach ($mode in @('near', 'error', 'hang')) {
        $case = New-Case "help-$mode"
        Publish-Release $case '1.2.3' $mode
        Install-Sentinel $case
        Invoke-Installer $case
        Assert-Refused $case
        Assert-OnlyHelp $case '1.2.3'
    }
}

# An agent keeps the installed binary running and locked against replacement.
function Test-LockedBinaryIsKeptAndTheAgentIsNotKilled {
    $case = New-Case 'locked'
    Install-Sentinel $case
    $agent = Start-Process -FilePath $case.Installed -ArgumentList '--hold' -PassThru -WindowStyle Hidden
    $lock = $null
    try {
        $lock = [System.IO.File]::Open($case.Installed, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::Read)
        Invoke-Installer $case
        if ($agent.HasExited) { Fail 'the process holding the binary was killed' }
        Assert-Refused $case
        Assert-Says $case 'Cannot replace atlassian-mcp.exe because it is in use. Nothing was changed.'
        Assert-Says $case 'Close all your coding agents (Claude Code, Codex, Cursor, Kiro, OMP).'
        Assert-Says $case 'Run the install command again.'
        if (@(Get-LogLines $case.Log | Where-Object { $_ -like '*|setup|*' }).Count -ne 0) { Fail 'setup ran after a failed replacement' }
    } finally {
        if ($null -ne $lock) { $lock.Dispose() }
        if (-not $agent.HasExited) { $agent.Kill(); [void]$agent.WaitForExit(10000) }
    }
}

try {
    Assert-SafeToRun
    New-Item -ItemType Directory -Force -Path $TmpRoot | Out-Null
    $tests = @(
        'Test-FreshInstallResolvesLatestOnceAndStartsSetup',
        'Test-ReleaseTagPinsBothAssetsWithoutResolvingLatest',
        'Test-UpdateWithExistingSettingsSkipsSetup',
        'Test-DamagedDownloadIsNeverRunOrInstalled',
        'Test-UnsupportedArchitectureChangesNothing',
        'Test-UnavailableDownloadChangesNothing',
        'Test-OldReleaseIsRefusedWithTheLegacyLink',
        'Test-CandidateWithoutWorkingCapabilityHelpIsRefused',
        'Test-LockedBinaryIsKeptAndTheAgentIsNotKilled'
    )
    if (-not [string]::IsNullOrEmpty($TestFilter)) {
        if ($tests -cnotcontains $TestFilter) { Fail "unknown INSTALLER_TEST_FILTER: $TestFilter" }
        $tests = @($TestFilter)
    }
    $failed = 0
    foreach ($test in $tests) {
        try {
            & $test
            Write-Host "ok $test"
        } catch {
            $failed++
            Write-Host "not ok $test : $_"
        }
    }
    if ($failed -ne 0) { Fail "$failed of $($tests.Count) install.ps1 tests failed" }
    Write-Host 'PASS install.Tests.ps1'
} finally {
    # A refused candidate that hangs must not outlive the suite; only fixture paths are matched.
    Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith($TmpRoot, [System.StringComparison]::OrdinalIgnoreCase) } |
        Stop-Process -Force -ErrorAction SilentlyContinue
    Remove-Item -LiteralPath $TmpRoot -Recurse -Force -ErrorAction SilentlyContinue
}
