Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = Split-Path -Parent (Split-Path -Parent $ScriptDir)
$Installer = Join-Path $RepoRoot 'scripts\install-from-remote.ps1'
$PowerShellExe = (Get-Command powershell.exe).Source
$TmpRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("atlassian-mcp-ps-installer-tests-{0}" -f ([guid]::NewGuid().ToString('N')))

# Local opt-in for machines with real credentials: persisted User variables are never read,
# written or restored, and every installer launch uses a Process-scope copy of the installer.
$IsolateUserEnv = $env:INSTALLER_TEST_ISOLATE_USER_ENV -eq '1'
$TestFilter = [string]$env:INSTALLER_TEST_FILTER
# These cases seed or assert real User variables themselves, so they run only without isolation.
# Safe local runs and CI both use isolation, which runs their isolated equivalents instead.
$UserEnvTests = @(
    'Test-JiraVersionAndAccessTokenPersistedConfig',
    'Test-JiraVersionAndAccessTokenValidation',
    'Test-ConfluencePersistedEnvClearsWhenDisabledOrCredentialsOmitted'
)

# Parses installer source and returns its [Environment]::*EnvironmentVariable* calls (comments excluded).
function Get-EnvironmentCalls($Source) {
    $tokens = $null
    $errors = $null
    $ast = [System.Management.Automation.Language.Parser]::ParseInput($Source, [ref]$tokens, [ref]$errors)
    if (@($errors).Count -ne 0) { Fail 'isolation: installer does not parse' }
    $code = @($tokens | Where-Object { $_.Kind -ne 'Comment' } | ForEach-Object { $_.Text }) -join ' '
    if ($code -match 'EnvironmentVariableTarget|GetEnvironmentVariables|HKCU:|HKLM:|HKEY_|Registry|\bsetx\b') {
        Fail "isolation: installer uses an unsupported persistent environment access: $($Matches[0])"
    }
    $invocations = $ast.FindAll({ param($node) $node -is [System.Management.Automation.Language.InvokeMemberExpressionAst] }, $true)
    foreach ($call in $invocations) {
        if ($call.Expression -isnot [System.Management.Automation.Language.TypeExpressionAst]) { continue }
        if ($call.Expression.TypeName.FullName -notin @('Environment', 'System.Environment')) { continue }
        if ($call.Member -isnot [System.Management.Automation.Language.StringConstantExpressionAst]) {
            Fail "isolation: dynamic Environment member call: $($call.Extent.Text)"
        }
        if ($call.Member.Value -notmatch 'EnvironmentVariable') { continue }
        $arguments = @($call.Arguments)
        $target = $null
        $isGet = $call.Member.Value -eq 'GetEnvironmentVariable'
        $targetIndex = if ($isGet) { 1 } else { 2 }
        if ($arguments.Count -gt $targetIndex) { $target = $arguments[$targetIndex] }
        $targetName = $null
        if ($target -is [System.Management.Automation.Language.StringConstantExpressionAst]) { $targetName = $target.Value }
        if ($null -ne $target -and $targetName -notin @('User', 'Process')) {
            Fail "isolation: unsupported environment target: $($call.Extent.Text)"
        }
        [pscustomobject]@{ IsGet = $isGet; Target = $target; TargetName = $targetName }
    }
}

# Writes an installer copy whose User-scope lookup, two clears and one set target the child
# process. Fails without writing a copy when those calls are not found exactly.
function New-IsolatedInstaller($Path, $Destination) {
    $source = [System.IO.File]::ReadAllText($Path)
    $userCalls = @(Get-EnvironmentCalls $source | Where-Object { $_.TargetName -eq 'User' })
    $gets = @($userCalls | Where-Object { $_.IsGet }).Count
    $sets = @($userCalls | Where-Object { -not $_.IsGet }).Count
    if ($gets -ne 1 -or $sets -ne 3) {
        Fail "isolation: expected 1 User lookup and 3 User writes in the installer, found $gets and $sets"
    }
    foreach ($call in ($userCalls | Sort-Object { $_.Target.Extent.StartOffset } -Descending)) {
        $start = $call.Target.Extent.StartOffset
        $source = $source.Remove($start, $call.Target.Extent.EndOffset - $start).Insert($start, "'Process'")
    }
    if (@(Get-EnvironmentCalls $source | Where-Object { $_.TargetName -eq 'User' }).Count -ne 0) {
        Fail 'isolation: persistent User access remains after redirect'
    }
    # The child sets PSModulePath itself, since 5.1 re-adds hosted images' many modules at startup (20+ s to analyze).
    $paramEnd = [System.Management.Automation.Language.Parser]::ParseInput($source, [ref]$null, [ref]$null).ParamBlock.Extent.EndOffset
    $source = $source.Insert($paramEnd, "`r`n`$env:PSModulePath = `$PSHOME + '\Modules'")
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Destination) | Out-Null
    [System.IO.File]::WriteAllText($Destination, $source, (New-Object System.Text.UTF8Encoding($false)))
}

# The installer writes Windows User env vars, so snapshot and restore the managed keys.
$PersistedEnvKeys = @(
    'ATLASSIAN_TLS_VERIFY', 'JIRA_BASE_URL', 'JIRA_CA_FILE', 'JIRA_API_VERSION', 'JIRA_ACCESS_TOKEN', 'JIRA_PAT',
    'JIRA_USERNAME', 'JIRA_PASSWORD',
    'CONFLUENCE_BASE_URL', 'CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD',
    'BITBUCKET_BASE_URL', 'BITBUCKET_PROJECT_KEY', 'BITBUCKET_USER_SLUG',
    'BITBUCKET_CA_FILE', 'BITBUCKET_BEARER_TOKEN'
)

function Save-PersistedEnv {
    $snapshot = @{}
    foreach ($key in $PersistedEnvKeys) {
        $snapshot[$key] = [Environment]::GetEnvironmentVariable($key, 'User')
    }
    $snapshot
}

function Restore-PersistedEnv($Snapshot) {
    foreach ($key in $PersistedEnvKeys) {
        [Environment]::SetEnvironmentVariable($key, $Snapshot[$key], 'User')
    }
}

function Fail($Message) {
    throw "FAIL: $Message"
}

function Assert-File($Path) {
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        Fail "missing file: $Path"
    }
}

function Assert-Contains($Path, $Text) {
    $content = Get-Content -LiteralPath $Path -Raw
    if ($content.IndexOf($Text, [System.StringComparison]::Ordinal) -lt 0) {
        Fail "missing '$Text' in $Path"
    }
}

function Assert-NotContains($Path, $Text) {
    if (-not (Test-Path -LiteralPath $Path)) {
        return
    }
    $content = "$(Get-Content -LiteralPath $Path -Raw)"
    if ($content.IndexOf($Text, [System.StringComparison]::Ordinal) -ge 0) {
        Fail "unexpected '$Text' in $Path"
    }
}

function Assert-Count($Path, $Text, $Want) {
    $content = "$(Get-Content -LiteralPath $Path -Raw)"
    $got = 0
    $index = 0
    while ($true) {
        $index = $content.IndexOf($Text, $index, [System.StringComparison]::Ordinal)
        if ($index -lt 0) { break }
        $got++
        $index += $Text.Length
    }
    if ($got -ne $Want) {
        Fail "count for '$Text' in $Path = $got, want $Want"
    }
}

function Remove-RepoRootModuleAnalysisCache {
    $rootCache = Join-Path $RepoRoot 'Microsoft'
    if (-not (Test-Path -LiteralPath $rootCache)) {
        return
    }
    $allowed = @(
        $rootCache,
        (Join-Path $rootCache 'Windows'),
        (Join-Path $rootCache 'Windows\PowerShell'),
        (Join-Path $rootCache 'Windows\PowerShell\ModuleAnalysisCache')
    )
    $actual = @(Get-ChildItem -LiteralPath $rootCache -Force -Recurse | ForEach-Object { $_.FullName })
    foreach ($path in $actual) {
        if ($path -notin $allowed) {
            Fail "unexpected file under generated PowerShell cache tree: $path"
        }
    }
    Remove-Item -LiteralPath $rootCache -Recurse -Force -ErrorAction Stop
}

function New-FakeRelease($Dir) {
    New-Item -ItemType Directory -Force -Path $Dir | Out-Null
    Set-Content -LiteralPath (Join-Path $Dir 'latest.json') -Value '{"tag_name":"v1.2.3"}' -Encoding ASCII
    foreach ($version in @('1.2.3', '9.9.9')) {
        $asset = "atlassian-mcp_${version}_windows_amd64.exe"
        $assetPath = Join-Path $Dir $asset
        Set-Content -LiteralPath $assetPath -Value "atlassian-mcp $version" -Encoding ASCII
        $hash = (Get-FileHash -Algorithm SHA256 -Path $assetPath).Hash.ToLowerInvariant()
        Set-Content -LiteralPath (Join-Path $Dir "atlassian-mcp_${version}_checksums.txt") -Value "$hash  $asset" -Encoding ASCII
    }
}

# Fake git/go fail if called because release installs must not build source.
function New-Fakes($Dir) {
    New-Item -ItemType Directory -Force -Path $Dir | Out-Null
    @'
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Args)
Add-Content -LiteralPath $env:FAKE_LOG -Value ("git {0}" -f ($Args -join ' '))
exit 99
'@ | Set-Content -LiteralPath (Join-Path $Dir 'git.ps1') -Encoding ASCII
    @'
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Args)
Add-Content -LiteralPath $env:FAKE_LOG -Value ("go {0}" -f ($Args -join ' '))
exit 99
'@ | Set-Content -LiteralPath (Join-Path $Dir 'go.ps1') -Encoding ASCII
    @'
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Args)
Add-Content -LiteralPath $env:FAKE_LOG -Value ("icacls {0}" -f ($Args -join ' '))
exit 0
'@ | Set-Content -LiteralPath (Join-Path $Dir 'icacls.ps1') -Encoding ASCII
    @'
param([Parameter(ValueFromRemainingArguments = $true)][string[]]$Args)
Add-Content -LiteralPath $env:FAKE_LOG -Value ("claude {0}" -f ($Args -join ' '))
if ($Args[0] -eq 'mcp' -and $Args[1] -eq 'remove') { exit 1 }
exit 0
'@ | Set-Content -LiteralPath (Join-Path $Dir 'claude.ps1') -Encoding ASCII
}

function Invoke-InstallerCase($Name, [string[]]$Arguments, [hashtable]$ExtraEnv = @{}) {
    $caseDir = Join-Path $TmpRoot $Name
    $fakeBin = Join-Path $caseDir 'bin'
    $releaseDir = Join-Path $caseDir 'release'
    $moduleCache = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project') | Out-Null
    New-Fakes $fakeBin
    New-FakeRelease $releaseDir
    if ($ExtraEnv.ContainsKey('PRECREATE_INSTALLED_BINARY')) {
        Set-Content -LiteralPath (Join-Path $caseDir 'install\atlassian-mcp.exe') -Value $ExtraEnv['PRECREATE_INSTALLED_BINARY'] -Encoding ASCII
    }
    if ($ExtraEnv.ContainsKey('REMOVE_FAKE_CLAUDE')) {
        Remove-Item -LiteralPath (Join-Path $fakeBin 'claude.ps1') -Force
    }

    $oldPath = $env:PATH
    $oldHome = $env:HOME
    $oldUserProfile = $env:USERPROFILE
    $oldFakeLog = $env:FAKE_LOG
    $oldFakeReleaseDir = $env:FAKE_RELEASE_DIR
    $oldBadChecksum = $env:FAKE_CHECKSUM_MISMATCH
    $oldExecutionPolicy = $env:PSExecutionPolicyPreference
    $oldPathext = $env:PATHEXT
    $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        if ($ExtraEnv.ContainsKey('PATH_VALUE')) {
            $env:PATH = $ExtraEnv['PATH_VALUE']
        } else {
            $env:PATH = "$fakeBin;$oldPath"
        }
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
        $env:FAKE_RELEASE_DIR = $releaseDir
        $env:PSExecutionPolicyPreference = 'Bypass'
        # Scope Windows PowerShell's module-analysis cache to the case temp tree so tests never dirty the repo root.
        $env:PSModuleAnalysisCachePath = $moduleCache
        foreach ($key in $ExtraEnv.Keys) {
            if ($key -in @('PRECREATE_INSTALLED_BINARY', 'REMOVE_FAKE_CLAUDE', 'PATH_VALUE', 'SHELL_LOCATION')) {
                continue
            }
            Set-Item -LiteralPath "Env:$key" -Value $ExtraEnv[$key]
        }

        $baseArgs = @()
        if ($Arguments -notcontains '-InstallDir') {
            $baseArgs += @('-InstallDir', (Join-Path $caseDir 'install'))
        }
        if ($Arguments -notcontains '-ProjectDir') {
            $baseArgs += @('-ProjectDir', (Join-Path $caseDir 'project'))
        }
        if ($Arguments -notcontains '-Scope') {
            $baseArgs += @('-Scope', 'Project')
        }
        $baseArgs += '-NonInteractive'
        $runner = Join-Path $caseDir 'runner.ps1'
        $installerLiteral = $Installer.Replace("'", "''")
        $allArgs = @($baseArgs) + @($Arguments)
        $commandParts = foreach ($arg in $allArgs) {
            if ($arg.StartsWith('-')) {
                $arg
            } else {
                "'{0}'" -f ($arg.Replace("'", "''"))
            }
        }
        # The child sets PSModulePath itself, since 5.1 re-adds hosted images' many modules at startup (20+ s to analyze).
        $runnerPreamble = @"
`$env:PSModulePath = `$PSHOME + '\Modules'
`$InstallerPath = '$installerLiteral'
`$InstallerCommand = "& '`$InstallerPath' $($commandParts -join ' ')"
"@
        # Set-Location moves the shell location only; the process directory stays as launched.
        if ($ExtraEnv.ContainsKey('SHELL_LOCATION')) {
            $runnerPreamble += [Environment]::NewLine + "Set-Location -LiteralPath '$($ExtraEnv['SHELL_LOCATION'].Replace("'", "''"))'"
        }
        $runnerBody = @'
Add-Type -TypeDefinition @"
using System;
namespace AtlassianMcpInstaller {
    public static class NativeMethods {
        public static IntPtr SendMessageTimeout(IntPtr hWnd, uint msg, UIntPtr wParam, string lParam, uint flags, uint timeout, out UIntPtr result) {
            result = UIntPtr.Zero;
            return IntPtr.Zero;
        }
    }
}
"@
function Invoke-WebRequest {
    param([string]$Uri, [string]$OutFile, [switch]$UseBasicParsing, [int]$TimeoutSec)
    Add-Content -LiteralPath $env:FAKE_LOG -Value "web timeout=$TimeoutSec $Uri"
    if ($Uri -like '*/releases/latest') {
        return [pscustomobject]@{ Content = (Get-Content -LiteralPath (Join-Path $env:FAKE_RELEASE_DIR 'latest.json') -Raw) }
    }
    $name = Split-Path -Leaf $Uri
    if ($name -like '*_checksums.txt' -and $env:FAKE_CHECKSUM_MISMATCH -eq '1') {
        $asset = $name.Replace('_checksums.txt', '_windows_amd64.exe')
        Set-Content -LiteralPath $OutFile -Value "0000000000000000000000000000000000000000000000000000000000000000  $asset" -Encoding ASCII
        return
    }
    Copy-Item -LiteralPath (Join-Path $env:FAKE_RELEASE_DIR $name) -Destination $OutFile -Force
}
try {
    Invoke-Expression $InstallerCommand
    if (-not $?) { exit 1 }
    # Under isolation the installer "persists" into this process; dump it for the parent to assert.
    if ($env:FAKE_ENV_DUMP) {
        [Environment]::GetEnvironmentVariables('Process').GetEnumerator() |
            Where-Object { $_.Key -match '^(ATLASSIAN|JIRA|CONFLUENCE|BITBUCKET)_' } |
            ForEach-Object { '{0}={1}' -f $_.Key, $_.Value } |
            Set-Content -LiteralPath $env:FAKE_ENV_DUMP -Encoding ASCII
    }
    exit 0
} catch {
    Write-Error $_
    exit 1
}
'@
        Set-Content -LiteralPath $runner -Value ($runnerPreamble + [Environment]::NewLine + $runnerBody) -Encoding ASCII
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $runner *>&1
        $exitCode = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        [pscustomobject]@{
            ExitCode = $exitCode
            Output = ($output | Out-String)
            CaseDir = $caseDir
            Log = Join-Path $caseDir 'commands.log'
        }
    } finally {
        $env:PATH = $oldPath
        $env:HOME = $oldHome
        $env:USERPROFILE = $oldUserProfile
        $env:FAKE_LOG = $oldFakeLog
        $env:FAKE_RELEASE_DIR = $oldFakeReleaseDir
        $env:FAKE_CHECKSUM_MISMATCH = $oldBadChecksum
        $env:PSExecutionPolicyPreference = $oldExecutionPolicy
        $env:PATHEXT = $oldPathext
        $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }
}

function Invoke-InstallerSuccess($Name, [string[]]$Arguments, [hashtable]$ExtraEnv = @{}) {
    $result = Invoke-InstallerCase $Name $Arguments $ExtraEnv
    if ($result.ExitCode -ne 0) {
        Fail "$Name failed with $($result.ExitCode): $($result.Output)"
    }
    $result
}

function Test-DefaultReleaseDownloadVerifiesAndInstallsWithoutSourceBuild {
    $result = Invoke-InstallerSuccess 'default-release' @(
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    Assert-File (Join-Path $result.CaseDir 'install\atlassian-mcp.exe')
    Assert-Contains (Join-Path $result.CaseDir 'install\atlassian-mcp.exe') 'atlassian-mcp 1.2.3'
    Assert-Contains $result.Log 'releases/latest'
    Assert-Contains $result.Log 'web timeout=120'
    Assert-Contains $result.Log 'atlassian-mcp_1.2.3_windows_amd64.exe'
    Assert-Contains $result.Log 'atlassian-mcp_1.2.3_checksums.txt'
    Assert-NotContains $result.Log 'git clone'
    Assert-NotContains $result.Log 'go build'
}

function Test-ReleaseTagPinsExactAsset {
    $result = Invoke-InstallerSuccess 'pinned-release' @(
        '-ReleaseTag', 'v9.9.9',
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    Assert-Contains (Join-Path $result.CaseDir 'install\atlassian-mcp.exe') 'atlassian-mcp 9.9.9'
    Assert-Contains $result.Log 'download/v9.9.9/atlassian-mcp_9.9.9_windows_amd64.exe'
}

function Test-ChecksumMismatchFailsWithoutReplacingDestination {
    $result = Invoke-InstallerCase 'checksum-mismatch' @(
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    ) @{ FAKE_CHECKSUM_MISMATCH = '1'; PRECREATE_INSTALLED_BINARY = 'old binary' }
    if ($result.ExitCode -eq 0 -or $result.Output -notmatch 'checksum mismatch') {
        Fail "checksum mismatch was not rejected: $($result.Output)"
    }
    Assert-Contains (Join-Path $result.CaseDir 'install\atlassian-mcp.exe') 'old binary'
}

function Test-BinaryOverrideKeepsConfigBehaviorAndSkipsDownload {
    $result = Invoke-InstallerSuccess 'binary-config' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Both',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraUsername', 'jira-svc',
        '-JiraPasswordEnv', 'JIRA_SECRET_ENV',
        '-EnableConfluence',
        '-ConfluenceBaseUrl', 'https://confluence.internal.example.com/confluence',
        '-ConfluenceUsername', 'confluence-svc',
        '-ConfluencePasswordEnv', 'CONFLUENCE_SECRET_ENV',
        '-EnableBitbucket',
        '-BitbucketBaseUrl', 'https://bitbucket.internal.example.com/bitbucket',
        '-BitbucketProjectKey', 'PRJ',
        '-BitbucketTokenEnv', 'BITBUCKET_SECRET_ENV'
    ) @{ BITBUCKET_SECRET_ENV = 'super-secret-token'; JIRA_SECRET_ENV = 'super-secret-password'; CONFLUENCE_SECRET_ENV = 'super-secret-confluence-password' }

    Assert-NotContains $result.Log 'web '
    $codex = Join-Path $result.CaseDir 'project\.codex\config.toml'
    $claude = Join-Path $result.CaseDir 'project\.mcp.json'
    Assert-Contains $codex 'BITBUCKET_BEARER_TOKEN = "super-secret-token"'
    Assert-Contains $codex 'JIRA_PASSWORD = "super-secret-password"'
    Assert-Contains $codex 'CONFLUENCE_PASSWORD = "super-secret-confluence-password"'
    Assert-Contains $codex 'JIRA_API_VERSION = "legacy"'
    Assert-NotContains $claude 'super-secret-token'
}

function Test-JiraVersionAndAccessTokenPersistedConfig {
    [Environment]::SetEnvironmentVariable('JIRA_USERNAME', $null, 'User')
    [Environment]::SetEnvironmentVariable('JIRA_PASSWORD', $null, 'User')
    [Environment]::SetEnvironmentVariable('JIRA_PAT', 'fixture-stale-jira-pat', 'User')
    $result = Invoke-InstallerSuccess 'jira-10-7-persisted' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Codex',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraApiVersion', '10.7',
        '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_FIXTURE'
    ) @{ JIRA_ACCESS_TOKEN_FIXTURE = 'fixture-jira-access-token' }

    if ([Environment]::GetEnvironmentVariable('JIRA_API_VERSION', 'User') -ne '10.7') {
        Fail 'JIRA_API_VERSION was not persisted as 10.7'
    }
    if ([Environment]::GetEnvironmentVariable('JIRA_ACCESS_TOKEN', 'User') -ne 'fixture-jira-access-token') {
        Fail 'selected Jira access token was not persisted as JIRA_ACCESS_TOKEN'
    }
    foreach ($key in @('JIRA_USERNAME', 'JIRA_PASSWORD')) {
        if (-not [string]::IsNullOrEmpty([Environment]::GetEnvironmentVariable($key, 'User'))) {
            Fail "$key was persisted for Jira 10.7"
        }
    }
    if (-not [string]::IsNullOrEmpty([Environment]::GetEnvironmentVariable('JIRA_PAT', 'User'))) {
        Fail 'JIRA_PAT was not cleared for Jira 10.7'
    }

    $codex = Join-Path $result.CaseDir 'project\.codex\config.toml'
    Assert-Contains $codex 'JIRA_API_VERSION = "10.7"'
    Assert-Contains $codex 'JIRA_ACCESS_TOKEN = "fixture-jira-access-token"'
    Assert-NotContains $codex 'JIRA_USERNAME'
    Assert-NotContains $codex 'JIRA_PASSWORD'
    Assert-NotContains $codex 'JIRA_PAT'
}

function Test-JiraVersionAndAccessTokenValidation {
    $invalid = Invoke-InstallerCase 'jira-invalid-version' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraApiVersion', '10.8'
    )
    if ($invalid.ExitCode -eq 0 -or $invalid.Output -notmatch 'JiraApiVersion|legacy.*10\.7') {
        Fail "invalid Jira API version was not rejected: $($invalid.Output)"
    }

    [Environment]::SetEnvironmentVariable('JIRA_ACCESS_TOKEN_MISSING', $null, 'User')
    $missing = Invoke-InstallerCase 'jira-missing-access-token' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraApiVersion', '10.7',
        '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_MISSING'
    )
    if ($missing.ExitCode -eq 0 -or $missing.Output -notmatch 'JIRA_ACCESS_TOKEN_MISSING') {
        Fail "missing Jira access token was not rejected: $($missing.Output)"
    }

    $legacyUsername = Invoke-InstallerCase 'jira-10-7-legacy-username' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraApiVersion', '10.7',
        '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_FIXTURE',
        '-JiraUsername', 'jira-svc',
        '-JiraPasswordEnv', 'JIRA_PASSWORD_FIXTURE'
    ) @{ JIRA_ACCESS_TOKEN_FIXTURE = 'fixture-jira-access-token'; JIRA_PASSWORD_FIXTURE = 'fixture-jira-password' }
    if ($legacyUsername.ExitCode -eq 0 -or $legacyUsername.Output -notmatch 'JiraUsername') {
        Fail "legacy Jira username was accepted for 10.7: $($legacyUsername.Output)"
    }
}

function Test-JiraAccessTokenWhitespaceIsRejected {
    $cases = @(
        @{ Name = 'jira-whitespace-token'; DryRun = $false },
        @{ Name = 'jira-whitespace-token-dry-run'; DryRun = $true }
    )
    if ($env:TEST_DRY_RUN_ONLY -eq '1') {
        $cases = @($cases | Where-Object { $_.DryRun })
    }
    $failures = @()
    foreach ($case in $cases) {
        $arguments = @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', 'None',
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
            '-JiraApiVersion', '10.7',
            '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_WHITESPACE'
        )
        if ($case.DryRun) { $arguments += '-DryRun' }
        $result = Invoke-InstallerCase $case.Name $arguments @{ JIRA_ACCESS_TOKEN_WHITESPACE = '   ' }
        if ($result.ExitCode -eq 0) {
            $failures += "$($case.Name) accepted a whitespace-only token"
        } elseif ($result.Output -notmatch 'JIRA_ACCESS_TOKEN_WHITESPACE') {
            $failures += "$($case.Name) failed without naming the selected token environment variable"
        }
    }
    if ($failures.Count -gt 0) {
        Fail ($failures -join '; ')
    }
}

function Test-ServiceBaseUrlsRejectEmbeddedCredentials {
    $jira = Invoke-InstallerCase 'jira-credential-url' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://user:pass@jira.internal.example.com/jira'
    )
    if ($jira.ExitCode -eq 0 -or $jira.Output -notmatch 'embedded credentials') {
        Fail "credential Jira URL was not rejected: $($jira.Output)"
    }

    $bitbucket = Invoke-InstallerCase 'bitbucket-credential-url' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableBitbucket',
        '-BitbucketBaseUrl', 'https://user:pass@bitbucket.internal.example.com/bitbucket',
        '-BitbucketProjectKey', 'PRJ',
        '-BitbucketTokenEnv', 'BITBUCKET_TOKEN_FOR_URL_TEST'
    ) @{ BITBUCKET_TOKEN_FOR_URL_TEST = 'token-value' }
    if ($bitbucket.ExitCode -eq 0 -or $bitbucket.Output -notmatch 'embedded credentials') {
        Fail "credential Bitbucket URL was not rejected: $($bitbucket.Output)"
    }
}

function Test-ModuleAndCredentialValidation {
    Remove-Item Env:UNSET_BITBUCKET_TOKEN -ErrorAction SilentlyContinue
    $missingToken = Invoke-InstallerCase 'missing-token' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableBitbucket',
        '-BitbucketBaseUrl', 'https://bitbucket.internal.example.com/bitbucket',
        '-BitbucketProjectKey', 'PRJ',
        '-BitbucketTokenEnv', 'UNSET_BITBUCKET_TOKEN'
    )
    if ($missingToken.ExitCode -eq 0 -or $missingToken.Output -notmatch 'UNSET_BITBUCKET_TOKEN') {
        Fail "missing Bitbucket token env was not rejected: $($missingToken.Output)"
    }

    $missingProject = Invoke-InstallerCase 'missing-project-key' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableBitbucket',
        '-BitbucketBaseUrl', 'https://bitbucket.internal.example.com/bitbucket',
        '-BitbucketTokenEnv', 'BITBUCKET_SECRET_ENV'
    ) @{ BITBUCKET_SECRET_ENV = 'token' }
    if ($missingProject.ExitCode -eq 0 -or $missingProject.Output -notmatch 'BitbucketProjectKey') {
        Fail "missing Bitbucket project key was not rejected: $($missingProject.Output)"
    }

    $noJira = Invoke-InstallerCase 'jira-username-without-enable' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableBitbucket',
        '-BitbucketBaseUrl', 'https://bitbucket.internal.example.com/bitbucket',
        '-BitbucketProjectKey', 'PRJ',
        '-BitbucketTokenEnv', 'BITBUCKET_SECRET_ENV',
        '-JiraUsername', 'jira-svc'
    ) @{ BITBUCKET_SECRET_ENV = 'token' }
    if ($noJira.ExitCode -eq 0 -or $noJira.Output -notmatch '-JiraUsername requires -EnableJira') {
        Fail "-JiraUsername without -EnableJira was not rejected: $($noJira.Output)"
    }

    Remove-Item Env:UNSET_JIRA_PASSWORD -ErrorAction SilentlyContinue
    $missingJiraPassword = Invoke-InstallerCase 'jira-username-missing-password' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraUsername', 'jira-svc',
        '-JiraPasswordEnv', 'UNSET_JIRA_PASSWORD'
    )
    if ($missingJiraPassword.ExitCode -eq 0 -or $missingJiraPassword.Output -notmatch 'UNSET_JIRA_PASSWORD') {
        Fail "missing Jira password env was not rejected: $($missingJiraPassword.Output)"
    }

    $noConfluence = Invoke-InstallerCase 'confluence-username-without-enable' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-ConfluenceUsername', 'confluence-svc'
    )
    if ($noConfluence.ExitCode -eq 0 -or $noConfluence.Output -notmatch '-ConfluenceUsername requires -EnableConfluence') {
        Fail "-ConfluenceUsername without -EnableConfluence was not rejected: $($noConfluence.Output)"
    }

    Remove-Item Env:UNSET_CONFLUENCE_PASSWORD -ErrorAction SilentlyContinue
    $missingConfluencePassword = Invoke-InstallerCase 'confluence-username-missing-password' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableConfluence',
        '-ConfluenceBaseUrl', 'https://confluence.internal.example.com/confluence',
        '-ConfluenceUsername', 'confluence-svc',
        '-ConfluencePasswordEnv', 'UNSET_CONFLUENCE_PASSWORD'
    )
    if ($missingConfluencePassword.ExitCode -eq 0 -or $missingConfluencePassword.Output -notmatch 'UNSET_CONFLUENCE_PASSWORD') {
        Fail "missing Confluence password env was not rejected: $($missingConfluencePassword.Output)"
    }
}

function Test-ConfluencePersistedEnvClearsWhenDisabledOrCredentialsOmitted {
    foreach ($key in @('CONFLUENCE_BASE_URL', 'CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD')) {
        [Environment]::SetEnvironmentVariable($key, "stale-$key", 'User')
    }
    Invoke-InstallerSuccess 'confluence-disabled-clears' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    ) | Out-Null
    foreach ($key in @('CONFLUENCE_BASE_URL', 'CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD')) {
        if (-not [string]::IsNullOrEmpty([Environment]::GetEnvironmentVariable($key, 'User'))) {
            Fail "$key was not cleared when Confluence was disabled"
        }
    }

    foreach ($key in @('CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD')) {
        [Environment]::SetEnvironmentVariable($key, "stale-$key", 'User')
    }
    Invoke-InstallerSuccess 'confluence-username-omitted-clears-credentials' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableConfluence',
        '-ConfluenceBaseUrl', 'https://confluence.internal.example.com/confluence'
    ) | Out-Null
    if ([Environment]::GetEnvironmentVariable('CONFLUENCE_BASE_URL', 'User') -ne 'https://confluence.internal.example.com/confluence') {
        Fail 'CONFLUENCE_BASE_URL was not refreshed when Confluence stayed enabled'
    }
    foreach ($key in @('CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD')) {
        if (-not [string]::IsNullOrEmpty([Environment]::GetEnvironmentVariable($key, 'User'))) {
            Fail "$key was not cleared when omitted from Confluence reinstall"
        }
    }
}

function Test-AgentConfigEscapesBinaryPathForTomlAndJson {
    $caseDir = Join-Path $TmpRoot 'config-escaping'
    $installDir = Join-Path $caseDir 'install space\slash'
    $result = Invoke-InstallerSuccess 'config-escaping' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-InstallDir', $installDir,
        '-Agents', 'Both',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    Assert-Contains (Join-Path $result.CaseDir 'project\.codex\config.toml') 'args = []'
    Assert-Contains (Join-Path $result.CaseDir 'project\.codex\config.toml') 'install space\\slash\\atlassian-mcp.exe'
    Assert-Contains (Join-Path $result.CaseDir 'project\.mcp.json') 'install space\\slash\\atlassian-mcp.exe'
}

function Test-ClaudeCliRegistersScopeLocalAndUser {
    foreach ($scope in @('User', 'Local')) {
        $result = Invoke-InstallerSuccess "claude-cli-$scope" @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Scope', $scope,
            '-Agents', 'Claude',
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        Assert-Contains $result.Log ("claude mcp add atlassian --scope {0} --" -f $scope.ToLowerInvariant())
        Assert-Contains $result.Log ("claude mcp get atlassian --scope {0}" -f $scope.ToLowerInvariant())
        if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'home\.claude\settings.json')) {
            Fail "installer wrote a Claude settings file for scope $scope instead of using claude mcp add"
        }
        if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.mcp.json')) {
            Fail "installer wrote .mcp.json for scope $scope instead of using claude mcp add"
        }
    }
}

function Test-ClaudeCliMissingBinaryErrorsClearly {
    $fakeCaseDir = Join-Path $TmpRoot 'claude-cli-missing'
    $pathOnly = "$(Join-Path $fakeCaseDir 'bin');$env:SystemRoot\System32;$env:SystemRoot"
    $result = Invoke-InstallerCase 'claude-cli-missing' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Scope', 'User',
        '-Agents', 'Claude',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    ) @{ REMOVE_FAKE_CLAUDE = '1'; PATH_VALUE = $pathOnly }
    if ($result.ExitCode -eq 0 -or (($result.Output -replace '\s+', ' ') -notmatch 'claude\s*CLI is required')) {
        Fail "missing claude CLI error did not mention requirement: $($result.Output)"
    }
}

function Test-RerunIsIdempotentConfigFailureRollsBackAndRestrictsAcls {
    $result = Invoke-InstallerSuccess 'idem' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Codex',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    $result = Invoke-InstallerSuccess 'idem' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Codex',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    $codex = Join-Path $result.CaseDir 'project\.codex\config.toml'
    Assert-Count $codex 'atlassian-mcp managed block' 2
    Assert-Count $codex 'command =' 1
    Assert-Contains $result.Log 'icacls'

    $rollbackDir = Join-Path $TmpRoot 'rollback'
    New-Item -ItemType Directory -Force -Path (Join-Path $rollbackDir 'home'), (Join-Path $rollbackDir 'install'), (Join-Path $rollbackDir 'project\.codex'), (Join-Path $rollbackDir 'project\.mcp.json') | Out-Null
    Set-Content -LiteralPath (Join-Path $rollbackDir 'project\.codex\config.toml') -Value 'original config' -Encoding ASCII
    New-Fakes (Join-Path $rollbackDir 'bin')

    $oldPath = $env:PATH
    $oldHome = $env:HOME
    $oldUserProfile = $env:USERPROFILE
    $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT
    $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $rollbackDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $rollbackDir 'home'
        $env:USERPROFILE = Join-Path $rollbackDir 'home'
        $env:FAKE_LOG = Join-Path $rollbackDir 'commands.log'
        # Match Invoke-InstallerCase: any PowerShell cache from this subprocess belongs in the test temp tree.
        $env:PSModuleAnalysisCachePath = Join-Path $rollbackDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $rollbackDir 'install') `
            -ProjectDir (Join-Path $rollbackDir 'project') `
            -Scope Project `
            -Agents Both `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $exitCode = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($exitCode -eq 0) {
            Fail 'config failure unexpectedly succeeded'
        }
        if (($output | Out-String) -notmatch 'refusing to replace directory\s+Claude config') {
            Fail "config failure did not include root cause: $($output | Out-String)"
        }
    } finally {
        $env:PATH = $oldPath
        $env:HOME = $oldHome
        $env:USERPROFILE = $oldUserProfile
        $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext
        $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }
    Assert-Contains (Join-Path $rollbackDir 'project\.codex\config.toml') 'original config'
}

# Runs the installer over a project Codex file that it must refuse, and checks that nothing changed.
function Assert-CodexFileRefused($Name, $Content, $Reason) {
    $config = Join-Path $TmpRoot "$Name\project\.codex\config.toml"
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $config) | Out-Null
    [System.IO.File]::WriteAllText($config, $Content)
    $result = Invoke-InstallerCase $Name @('-Agents', 'Both', '-EnableJira', '-JiraBaseUrl', 'https://jira.internal.example.com/jira')
    if ($result.ExitCode -eq 0) { Fail "$Name unexpectedly succeeded" }
    # The error record wraps at the console width.
    $message = $result.Output -replace '\s', ''
    foreach ($want in @($Reason, 'run: atlassian-mcp setup')) {
        if (-not $message.Contains(($want -replace '\s', ''))) { Fail "$Name lacks '$want': $($result.Output)" }
    }
    # The fakes log every download and every claude call.
    if (Test-Path -LiteralPath $result.Log) { Fail "${Name}: downloaded or called claude: $(Get-Content -LiteralPath $result.Log -Raw)" }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'install\atlassian-mcp.exe')) { Fail "${Name}: installed the program" }
    if ([System.IO.File]::ReadAllText($config) -cne $Content) { Fail "${Name}: changed the Codex file" }
}

# A table next to an inline mcp_servers value makes the whole Codex file invalid, so the installer
# stops before the download and any write. Every table form stays accepted.
function Test-CodexInlineMcpServersValue {
    $inline = @(
        "mcp_servers = { atlassian = { command = `"docker`" } }`n",
        "mcp_servers = { other = { command = `"x`" } }`n",
        "  `"mcp_servers`"={}`n",
        "'mcp_servers' = { other = { command = `"x`" } }`r`n",
        "model = `"m`"`r`nmcp_servers = { other = { command = `"x`" } }`r`n",
        "mcp_servers = { other = { command = `"x`" } }`n# BEGIN atlassian-mcp managed block`n[mcp_servers.atlassian]`ncommand = `"old`"`n# END atlassian-mcp managed block`n",
        # A quoted key in brackets is not a table header.
        "`"[x]`" = true`nmcp_servers = {}`n"
    )
    $entries = @(
        "  [`"mcp_servers`".`"atlassian`"]`ncommand = `"docker`"`n",
        "`"[x]`" = true`nmcp_servers.atlassian = {}`n",
        "[mcp_servers]`n`"[x]`" = 1`natlassian = {}`n"
    )
    $tables = @(
        "[mcp_servers]`n",
        "[mcp_servers]`nother = { command = `"x`" }`n",
        "[mcp_servers.other]`ncommand = `"x`"`n",
        "mcp_servers.other = { command = `"x`" }`n",
        "# mcp_servers = { other = {} }`n",
        "[profiles.p]`nmcp_servers = { other = {} }`n",
        "`"[mcp_servers.atlassian]`" = true`n"
    )
    $arguments = @('-EnableJira', '-JiraBaseUrl', 'https://jira.internal.example.com/jira')
    for ($i = 0; $i -lt $inline.Count; $i++) {
        Assert-CodexFileRefused "codex-inline-$i" $inline[$i] 'gives mcp_servers an inline value'
    }
    for ($i = 0; $i -lt $entries.Count; $i++) {
        Assert-CodexFileRefused "codex-entry-$i" $entries[$i] 'already has an atlassian entry that this installer did not create'
    }
    for ($i = 0; $i -lt $tables.Count; $i++) {
        $name = "codex-tables-$i"
        $config = Join-Path $TmpRoot "$name\project\.codex\config.toml"
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $config) | Out-Null
        [System.IO.File]::WriteAllText($config, $tables[$i])
        Invoke-InstallerSuccess $name (@('-Agents', 'Codex') + $arguments) | Out-Null
        $written = [System.IO.File]::ReadAllText($config) -replace "`r", ''
        $headers = [regex]::Matches($written, '(?m)^\[mcp_servers\.atlassian\]$').Count
        if ($headers -ne 1) { Fail "${name}: $headers atlassian table headers, want 1" }
        if (-not $written.StartsWith($tables[$i].TrimEnd("`n"), [System.StringComparison]::Ordinal)) {
            Fail "${name}: other content changed: $written"
        }
    }
}

function Test-DryRunValidatesWithoutSideEffects {
    $result = Invoke-InstallerSuccess 'dry-run' @(
        '-Agents', 'Both',
        '-DryRun',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'install\atlassian-mcp.exe')) {
        Fail 'dry-run installed binary'
    }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.codex\config.toml')) {
        Fail 'dry-run wrote codex config'
    }
}

function Test-AgentSelectionContract {
    foreach ($valid in @('Cursor', 'Kiro', 'Cursor,Kiro', 'Claude,Cursor', 'Claude,Codex,Cursor,Kiro', 'All', 'Both', 'None', 'Cursor,Cursor', 'cursor,kiro')) {
        $caseName = 'sel-valid-' + ($valid -replace ',', '_')
        $result = Invoke-InstallerSuccess $caseName @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', $valid,
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        if ($result.ExitCode -ne 0) {
            Fail "-Agents '$valid' unexpectedly failed: $($result.Output)"
        }
    }

    # Both remains Claude + Codex only and never selects Cursor or Kiro.
    $bothDir = Join-Path $TmpRoot 'sel-valid-Both'
    Assert-File (Join-Path $bothDir 'project\.codex\config.toml')
    Assert-File (Join-Path $bothDir 'project\.mcp.json')
    if (Test-Path -LiteralPath (Join-Path $bothDir 'project\.cursor')) { Fail 'Both created Cursor config' }
    if (Test-Path -LiteralPath (Join-Path $bothDir 'project\.kiro')) { Fail 'Both created Kiro config' }

    # All selects every agent.
    $allDir = Join-Path $TmpRoot 'sel-valid-All'
    Assert-File (Join-Path $allDir 'project\.codex\config.toml')
    Assert-File (Join-Path $allDir 'project\.mcp.json')
    Assert-File (Join-Path $allDir 'project\.cursor\mcp.json')
    Assert-File (Join-Path $allDir 'project\.kiro\settings\mcp.json')

    # Claude,Cursor selects Claude but not Codex.
    $mixedDir = Join-Path $TmpRoot 'sel-valid-Claude_Cursor'
    Assert-File (Join-Path $mixedDir 'project\.mcp.json')
    if (Test-Path -LiteralPath (Join-Path $mixedDir 'project\.codex\config.toml')) { Fail 'Claude,Cursor created Codex config' }

    # None registers no agent config.
    $noneDir = Join-Path $TmpRoot 'sel-valid-None'
    if (Test-Path -LiteralPath (Join-Path $noneDir 'project\.codex\config.toml')) { Fail 'None created Codex config' }
    if (Test-Path -LiteralPath (Join-Path $noneDir 'project\.mcp.json')) { Fail 'None created Claude config' }

    foreach ($invalid in @('Invalid', 'None,Cursor', 'All,Cursor', 'Both,Kiro', 'Cursor,', '')) {
        $caseName = 'sel-invalid-' + ($invalid -replace ',', '_')
        $result = Invoke-InstallerCase $caseName @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', $invalid,
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        if ($result.ExitCode -eq 0) {
            Fail "-Agents '$invalid' unexpectedly succeeded"
        }
        if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'install\atlassian-mcp.exe')) {
            Fail "-Agents '$invalid' installed before validation"
        }
        if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.codex\config.toml')) {
            Fail "-Agents '$invalid' wrote config before validation"
        }
    }
    $invalidResult = Invoke-InstallerCase 'sel-invalid-message' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Invalid',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    if (($invalidResult.Output | Out-String) -notmatch 'must be one of: Claude, Codex, Cursor, Kiro') {
        Fail "invalid -Agents error message missing contract: $($invalidResult.Output | Out-String)"
    }

    $index = 0
    foreach ($valid in @('omp', 'OMP', 'Omp', 'omp,cursor,omp')) {
        # Case directories are numbered because Windows paths ignore letter case.
        $index++
        $result = Invoke-InstallerSuccess "sel-omp-$index" @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', $valid,
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        $project = Join-Path $result.CaseDir 'project'
        Assert-File (Join-Path $project '.omp\mcp.json')
        Assert-Count (Join-Path $project '.omp\mcp.json') '"atlassian"' 1
        foreach ($other in @('.codex', '.mcp.json', '.kiro')) {
            if (Test-Path -LiteralPath (Join-Path $project $other)) { Fail "-Agents '$valid' created $other" }
        }
        if ($valid -ne 'omp,cursor,omp' -and (Test-Path -LiteralPath (Join-Path $project '.cursor'))) { Fail "-Agents '$valid' created .cursor" }
    }
    Assert-File (Join-Path $TmpRoot 'sel-omp-4\project\.cursor\mcp.json')
    Assert-File (Join-Path $allDir 'project\.omp\mcp.json')
    foreach ($dir in @($bothDir, $noneDir)) {
        if (Test-Path -LiteralPath (Join-Path $dir 'project\.omp')) { Fail "OMP config created in $dir" }
    }
    foreach ($invalid in @('omp,all', 'all,omp', 'omp,both', 'omp,none')) {
        $result = Invoke-InstallerCase ('sel-omp-invalid-' + ($invalid -replace ',', '_')) @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', $invalid,
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        if ($result.ExitCode -eq 0) { Fail "-Agents '$invalid' unexpectedly succeeded" }
        if (($result.Output -replace '\s+', '') -notmatch 'cannotbecombined') { Fail "-Agents '$invalid' was not rejected as a mixed alias: $($result.Output)" }
        if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'install\atlassian-mcp.exe')) { Fail "-Agents '$invalid' installed before validation" }
    }
    if (($invalidResult.Output -replace '\s+', '') -notmatch 'mustbeoneof:Claude,Codex,Cursor,Kiro,Omp') {
        Fail "invalid -Agents error message does not offer Omp: $($invalidResult.Output)"
    }
}

# Runs one OMP-capable install in the named case directory with the shared module arguments.
function Invoke-OmpInstall($Name, [string[]]$Arguments, [hashtable]$ExtraEnv = @{}) {
    Invoke-InstallerCase $Name (@(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    ) + $Arguments) $ExtraEnv
}

function Write-Utf8NoBom($Path, $Text) {
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Path) | Out-Null
    [System.IO.File]::WriteAllText($Path, $Text, (New-Object System.Text.UTF8Encoding($false)))
}

# Writes each character below U+0100 as one byte, as a legacy Windows-1252 editor would.
function Write-Latin1($Path, $Text) {
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Path) | Out-Null
    [System.IO.File]::WriteAllBytes($Path, [System.Text.Encoding]::GetEncoding(28591).GetBytes($Text))
}

function Assert-NoBom($Path) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
        Fail "UTF-8 BOM in $Path"
    }
}

function Get-Bytes($Path) {
    [System.Convert]::ToBase64String([System.IO.File]::ReadAllBytes($Path))
}

# Order-independent form of parsed JSON; string values and array order stay significant.
function Get-CanonicalJson($Value) {
    if ($null -eq $Value) { return 'null' }
    if ($Value -is [array]) {
        return '[' + (@(foreach ($item in $Value) { Get-CanonicalJson $item }) -join ',') + ']'
    }
    if ($Value -is [System.Management.Automation.PSCustomObject]) {
        return '{' + (@($Value.PSObject.Properties | Sort-Object Name | ForEach-Object { '"' + $_.Name + '":' + (Get-CanonicalJson $_.Value) }) -join ',') + '}'
    }
    ConvertTo-Json -InputObject $Value -Compress
}

# pwsh turns ISO timestamp strings into DateTime, which would hide a changed literal. Prefix them
# so both hosts compare the text. For parent-side comparison only; never write the result back.
function ConvertFrom-TestJson($Text) {
    ConvertFrom-Json ($Text -replace '"(?=\d{4}-\d\d-\d\dT)', '"literal:')
}

# Non-ASCII fixture text built from code points so this script stays ASCII.
$NonAsciiText = -join [char[]]@(0x0110, 0x1EB7, 0x006E, 0x0067, 0x0020, 0x0063, 0x0061, 0x0066, 0x00E9, 0x0020, 0x2713)

function Test-OmpScopeAndEntry {
    $overrides = @('OMP_PROFILE', 'PI_PROFILE', 'PI_CODING_AGENT_DIR', 'PI_CONFIG_DIR')
    foreach ($scope in @('User', 'Local', 'Project')) {
        $name = "omp-scope-$scope"
        $caseDir = Join-Path $TmpRoot $name
        try {
            $result = Invoke-OmpInstall $name @(
                '-Scope', $scope,
                '-Agents', 'Omp',
                '-JiraUsername', 'jira-svc',
                '-JiraPasswordEnv', 'JIRA_SECRET_ENV',
                '-EnableBitbucket',
                '-BitbucketBaseUrl', 'https://bitbucket.internal.example.com/bitbucket',
                '-BitbucketProjectKey', 'PRJ',
                '-BitbucketTokenEnv', 'BITBUCKET_SECRET_ENV'
            ) @{
                OMP_PROFILE = 'work'; PI_PROFILE = 'other'
                PI_CODING_AGENT_DIR = (Join-Path $caseDir 'alt-agent'); PI_CONFIG_DIR = (Join-Path $caseDir 'alt-config')
                JIRA_SECRET_ENV = 'super-secret-password'; BITBUCKET_SECRET_ENV = 'super-secret-token'
            }
        } finally {
            foreach ($key in $overrides) { Remove-Item -LiteralPath "Env:$key" -ErrorAction SilentlyContinue }
        }
        if ($result.ExitCode -ne 0) { Fail "omp -Scope $scope unexpectedly failed: $($result.Output)" }

        if ($scope -eq 'User') {
            $config = Join-Path $caseDir 'home\.omp\agent\mcp.json'
            $otherRoot = Join-Path $caseDir 'project\.omp'
        } else {
            $config = Join-Path $caseDir 'project\.omp\mcp.json'
            $otherRoot = Join-Path $caseDir 'home\.omp'
        }
        Assert-File $config
        if (Test-Path -LiteralPath $otherRoot) { Fail "omp -Scope $scope also wrote $otherRoot" }
        $written = @(Get-ChildItem -LiteralPath (Join-Path $caseDir 'home'), (Join-Path $caseDir 'project') -Recurse -Force -File | Where-Object { $_.FullName -like '*\.omp\*' })
        if ($written.Count -ne 1) { Fail "omp -Scope $scope wrote more than ${config}: $($written.FullName -join ', ')" }
        foreach ($alternative in @('alt-agent', 'alt-config')) {
            if (Test-Path -LiteralPath (Join-Path $caseDir $alternative)) { Fail "omp -Scope $scope followed a directory override" }
        }
        $entry = (ConvertFrom-Json ([System.IO.File]::ReadAllText($config))).mcpServers.atlassian
        $keys = (@($entry.PSObject.Properties.Name) | Sort-Object) -join ','
        if ($keys -cne 'args,command,type') { Fail "omp entry keys = $keys" }
        if ($entry.type -cne 'stdio') { Fail 'omp type is not stdio' }
        if ($entry.command -cne (Join-Path $caseDir 'install\atlassian-mcp.exe')) { Fail "omp command is not the installed exe: $($entry.command)" }
        if ($entry.args -isnot [array] -or $entry.args.Count -ne 0) { Fail 'omp args is not an empty array' }
        Assert-NotContains $config 'super-secret-password'
        Assert-NotContains $config 'super-secret-token'
    }

    # Relative directories belong to the shell location, here different from the process directory.
    # Cursor shares the path resolution and JSON writer, so both are collected before failing.
    $problems = @()
    foreach ($agent in @('Omp', 'Cursor')) {
        $name = "relative-$agent"
        $shellDir = Join-Path $TmpRoot "$name\shell"
        $processDir = Join-Path $TmpRoot "$name\process"
        New-Item -ItemType Directory -Force -Path $shellDir, $processDir | Out-Null
        Push-Location -LiteralPath $processDir
        try {
            $result = Invoke-OmpInstall $name @('-Agents', $agent, '-InstallDir', 'rel-install', '-ProjectDir', '.') @{ SHELL_LOCATION = $shellDir }
        } finally {
            Pop-Location
        }
        if ($result.ExitCode -ne 0) { $problems += "$agent exit $($result.ExitCode): $($result.Output.Trim())" }
        foreach ($stray in @('rel-install', ".$($agent.ToLowerInvariant())")) {
            $strayRoot = Join-Path $processDir $stray
            if (Test-Path -LiteralPath $strayRoot) {
                $files = @(Get-ChildItem -LiteralPath $strayRoot -Recurse -Force -File | ForEach-Object { $_.FullName.Substring($processDir.Length + 1) })
                $problems += "$agent wrote under the process directory: $stray [$($files -join ', ')]"
            }
        }
        $exe = Join-Path $shellDir 'rel-install\atlassian-mcp.exe'
        if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) { $problems += "$agent exe is not under the shell location" }
        $config = Join-Path $shellDir ".$($agent.ToLowerInvariant())\mcp.json"
        if (-not (Test-Path -LiteralPath $config -PathType Leaf)) {
            $problems += "$agent config is not under the shell location"
        } else {
            $command = (ConvertFrom-Json ([System.IO.File]::ReadAllText($config))).mcpServers.atlassian.command
            if ($command -cne $exe) { $problems += "$agent command is not the installed exe: $command" }
        }
    }
    if ($problems.Count -ne 0) { Fail "relative -InstallDir/-ProjectDir:`n$($problems -join "`n")" }
}

function Test-OmpMergeAndReplace {
    $name = 'omp-merge'
    $config = Join-Path $TmpRoot "$name\project\.omp\mcp.json"
    # A date-shaped string in another server must keep its literal text (offset and fraction).
    $stamp = '"2025-01-02T03:04:05.000+07:00"'
    $original = '{"$schema":"https://example.invalid/mcp-schema.json","enabledServers":["other"],"disabledServers":["muted"],"note":"' + $NonAsciiText +
        '","mcpServers":{"other":{"command":"other-server","args":["--label","' + $NonAsciiText + '","second",' + $stamp + ']}}}'
    Write-Utf8NoBom $config $original
    $originalCanonical = Get-CanonicalJson (ConvertFrom-TestJson $original)

    # Returns the parsed config after checking encoding and that only atlassian differs from the seed.
    function Read-Merged($Step) {
        Assert-NoBom $config
        $doc = ConvertFrom-TestJson ([System.IO.File]::ReadAllText($config))
        $entry = $doc.mcpServers.atlassian
        $doc.mcpServers.PSObject.Properties.Remove('atlassian')
        if ((Get-CanonicalJson $doc) -cne $originalCanonical) { Fail "omp $Step changed unrelated values" }
        $entry
    }

    $result = Invoke-OmpInstall $name @('-Agents', 'Omp')
    if ($result.ExitCode -ne 0) { Fail "omp insert unexpectedly failed: $($result.Output)" }
    $inserted = Read-Merged 'insert'
    Assert-Contains $config $stamp
    $insertedText = [System.IO.File]::ReadAllText($config)

    # Later fixtures edit the inserted text itself: a parse and rewrite in this process would
    # change unrelated values under pwsh.
    $commandMatch = [regex]::Match($insertedText, '"command":\s*(?<value>"(?:[^"\\]|\\.)*atlassian-mcp\.exe")')
    if (-not $commandMatch.Success) { Fail "inserted text has no installed command: $insertedText" }

    # A command that differs only by letter case is a conflict.
    $conflictText = $insertedText.Replace('atlassian-mcp.exe"', 'ATLASSIAN-MCP.EXE"')
    if ($conflictText -ceq $insertedText) { Fail 'fixture did not change the command' }
    Write-Utf8NoBom $config $conflictText
    Assert-Contains $config $stamp
    $before = Get-Bytes $config
    $result = Invoke-OmpInstall $name @('-Agents', 'Omp')
    if ($result.ExitCode -eq 0) { Fail 'omp conflict without -Replace unexpectedly succeeded' }
    if (($result.Output -replace '\s+', '') -notmatch 'use-Replace') { Fail "omp conflict message missing -Replace hint: $($result.Output)" }
    if ((Get-Bytes $config) -cne $before) { Fail 'refused omp conflict changed the file' }

    $result = Invoke-OmpInstall $name @('-Agents', 'Omp', '-Replace')
    if ($result.ExitCode -ne 0) { Fail "omp replace unexpectedly failed: $($result.Output)" }
    if ((Get-CanonicalJson (Read-Merged 'replace')) -cne (Get-CanonicalJson $inserted)) { Fail 'omp replace did not restore the exe entry' }
    Assert-Contains $config $stamp

    # The same entry with another key order and layout is a no-op. JSON strings hold no raw line
    # breaks, so joining the lines changes layout only.
    $entryMatch = [regex]::Match($insertedText, '"atlassian":\s*\{[^{}]*\}')
    if (-not $entryMatch.Success) { Fail "inserted text has no atlassian entry: $insertedText" }
    $reordered = '"atlassian":{"args":[],"command":' + $commandMatch.Groups['value'].Value + ',"type":"stdio"}'
    Write-Utf8NoBom $config ($insertedText.Replace($entryMatch.Value, $reordered) -replace '\r?\n\s*', '')
    Assert-Contains $config $stamp
    $before = Get-Bytes $config
    $result = Invoke-OmpInstall $name @('-Agents', 'Omp')
    if ($result.ExitCode -ne 0) { Fail "omp identical reinstall unexpectedly failed: $($result.Output)" }
    if ((Get-Bytes $config) -cne $before) { Fail 'identical omp entry was rewritten' }

    # A differently cased name holding the identical entry is not the managed one: refuse, with or
    # without -Replace, instead of reporting a no-op or overwriting it.
    $problems = @()
    foreach ($key in @('atlassian', 'mcpServers')) {
        $variantKey = $key.Substring(0, 1).ToUpperInvariant() + $key.Substring(1)
        $variantText = $insertedText.Replace("""${key}"":", """${variantKey}"":")
        if ($variantText -ceq $insertedText) { Fail "fixture did not rename $key" }
        foreach ($switches in @(@(), @('-Replace'))) {
            Write-Utf8NoBom $config $variantText
            $before = Get-Bytes $config
            $result = Invoke-OmpInstall $name (@('-Agents', 'Omp') + $switches)
            if ($result.ExitCode -eq 0) { $problems += "$variantKey $switches succeeded" }
            if ((Get-Bytes $config) -cne $before) { $problems += "$variantKey $switches changed the file" }
        }
    }
    if ($problems.Count -ne 0) { Fail "case-variant names: $($problems -join '; ')" }
}

function Test-OmpDisabledWarning {
    # Child warnings wrap at the console width, so compare without whitespace.
    $hint = '/mcpenableatlassian'
    foreach ($scope in @('User', 'Local', 'Project')) {
        $name = "omp-warn-$scope"
        $userConfig = Join-Path $TmpRoot "$name\home\.omp\agent\mcp.json"
        Write-Utf8NoBom $userConfig '{"disabledServers":["other","atlassian"]}'
        $seed = Get-Bytes $userConfig
        foreach ($attempt in @('first', 'repeat')) {
            $result = Invoke-OmpInstall $name @('-Scope', $scope, '-Agents', 'Omp')
            if ($result.ExitCode -ne 0) { Fail "omp -Scope $scope $attempt install unexpectedly failed: $($result.Output)" }
            if (($result.Output -replace '\s+', '') -notmatch $hint) { Fail "omp -Scope $scope $attempt install did not warn: $($result.Output)" }
            $list = @((ConvertFrom-Json ([System.IO.File]::ReadAllText($userConfig))).disabledServers) -join ','
            if ($list -cne 'other,atlassian') { Fail "omp -Scope $scope changed disabledServers: $list" }
            if ($scope -ne 'User' -and (Get-Bytes $userConfig) -cne $seed) { Fail "omp -Scope $scope changed the user OMP file" }
        }
    }

    $variants = [ordered]@{
        'missing' = $null
        'omitted' = '{}'
        'other-only' = '{"disabledServers":["other"]}'
        'scalar' = '{"disabledServers":"atlassian"}'
        'boolean' = '{"disabledServers":[true]}'
        'malformed' = '{not json "atlassian"'
        'multi-document' = '{}{"disabledServers":["atlassian"]}'
        'project-only' = $null
        # Both list atlassian but are refused as configuration, so the advisory read stays silent.
        'not-a-number' = '{"disabledServers":["atlassian"],"note":NaN}'
        'invalid-utf8' = '{"disabledServers":["atlassian"],"note":"caf' + [char]0xE9 + '"}'
    }
    foreach ($variant in $variants.Keys) {
        $name = "omp-warn-silent-$variant"
        $userConfig = Join-Path $TmpRoot "$name\home\.omp\agent\mcp.json"
        $seed = $null
        if ($variant -eq 'invalid-utf8') {
            Write-Latin1 $userConfig $variants[$variant]
        } elseif ($null -ne $variants[$variant]) {
            Write-Utf8NoBom $userConfig $variants[$variant]
        }
        if ($null -ne $variants[$variant]) { $seed = Get-Bytes $userConfig }
        if ($variant -eq 'project-only') { Write-Utf8NoBom (Join-Path $TmpRoot "$name\project\.omp\mcp.json") '{"disabledServers":["atlassian"]}' }
        $result = Invoke-OmpInstall $name @('-Agents', 'Omp')
        if ($result.ExitCode -ne 0) { Fail "omp with $variant user list unexpectedly failed: $($result.Output)" }
        if (($result.Output -replace '\s+', '') -match '/mcpenable') { Fail "omp with $variant user list warned: $($result.Output)" }
        if ($null -ne $seed) {
            if ((Get-Bytes $userConfig) -cne $seed) { Fail "omp with $variant user list changed the user file" }
        } elseif (Test-Path -LiteralPath $userConfig) {
            Fail 'omp project scope created the user OMP file'
        }
    }

    # Only string elements name a server; a non-string neighbour does not hide the real one.
    $name = 'omp-warn-mixed'
    $userConfig = Join-Path $TmpRoot "$name\home\.omp\agent\mcp.json"
    Write-Utf8NoBom $userConfig '{"disabledServers":[true,"atlassian"]}'
    $seed = Get-Bytes $userConfig
    $result = Invoke-OmpInstall $name @('-Agents', 'Omp')
    if ($result.ExitCode -ne 0) { Fail "omp with mixed user list unexpectedly failed: $($result.Output)" }
    if (($result.Output -replace '\s+', '') -notmatch $hint) { Fail "omp with mixed user list did not warn: $($result.Output)" }
    if ((Get-Bytes $userConfig) -cne $seed) { Fail 'omp with mixed user list changed the user file' }

    $name = 'omp-warn-bad-target'
    Write-Utf8NoBom (Join-Path $TmpRoot "$name\home\.omp\agent\mcp.json") '{not json "atlassian"'
    $result = Invoke-OmpInstall $name @('-Scope', 'User', '-Agents', 'Omp')
    if ($result.ExitCode -eq 0) { Fail 'malformed user OMP target unexpectedly succeeded' }
    if (($result.Output -replace '\s+', '') -match '/mcpenable') { Fail "failed omp registration warned: $($result.Output)" }
}

# Lists agent config paths under home and project with file hashes so writes, removals and residue
# all show. Other home entries are left out: a child PowerShell creates its own AppData there.
function Get-AgentConfigSnapshot($CaseDir) {
    @(Get-ChildItem -LiteralPath (Join-Path $CaseDir 'home'), (Join-Path $CaseDir 'project') -Recurse -Force |
        Where-Object { $_.FullName.Substring($CaseDir.Length) -match '^\\(home|project)\\\.(codex|claude|cursor|kiro|omp|mcp\.json)' } |
        ForEach-Object {
            $hash = if ($_.PSIsContainer) { 'dir' } else { (Get-FileHash -Algorithm SHA256 -LiteralPath $_.FullName).Hash }
            '{0} {1}' -f $_.FullName, $hash
        } | Sort-Object) -join "`n"
}

function Test-JsonPreflightBeforeClaude {
    $failures = @()
    $rows = @()
    foreach ($target in @('cursor', 'kiro', 'omp')) {
        foreach ($scope in @('User', 'Local')) {
            $rows += "$target malformed $scope", "$target conflict $scope"
        }
        $rows += "$target root-array User", "$target servers-array Local", "$target directory User"
        $rows += "$target multi-document Local"
        # Extensions that permissive readers accept but JSON does not.
        $rows += "$target unquoted-key User", "$target single-quotes Local", "$target trailing-comma User", "$target comment Local"
        $rows += "$target nan User", "$target infinity Local", "$target leading-zero User"
        $rows += "$target plus-sign Local", "$target bare-fraction User", "$target trailing-dot Local"
        # A Windows-1252 byte in an unrelated value.
        $rows += "$target invalid-utf8 User"
        # Encodings above U+10FFFF: a four-byte value and a five-byte form.
        $rows += "$target above-unicode User", "$target five-byte User"
        # A raw NUL byte after an otherwise valid document.
        $rows += "$target nul User"
    }
    $rows += 'omp server-case User', 'omp root-case Local', 'omp server-case-replace Local', 'omp root-case-replace User'
    $agentsByTarget = @{ cursor = 'Claude,Codex,Cursor'; kiro = 'Claude,Codex,Cursor,Kiro'; omp = 'All' }
    $bodies = @{
        'malformed' = '{not json'
        'conflict' = '{"mcpServers":{"atlassian":{"command":"somewhere-else","args":[]}}}'
        'root-array' = '[]'
        'servers-array' = '{"mcpServers":[]}'
        # The conflict sits in the first document, hidden behind an empty second one.
        'multi-document' = '{"mcpServers":{"atlassian":{"command":"somewhere-else","args":[]}}}{}'
        'server-case' = '{"mcpServers":{"Atlassian":{"command":"somewhere-else","args":[]}}}'
        'root-case' = '{"McpServers":{"keep":{"command":"keep-me"}}}'
        'unquoted-key' = '{mcpServers:{},"note":"keep"}'
        'single-quotes' = '{''mcpServers'':{},''note'':''keep''}'
        'trailing-comma' = '{"mcpServers":{},"note":"keep",}'
        'comment' = '{"mcpServers":{} /* keep */}'
        'nan' = '{"mcpServers":{},"note":NaN}'
        'infinity' = '{"mcpServers":{},"note":Infinity}'
        'leading-zero' = '{"mcpServers":{},"note":01}'
        'plus-sign' = '{"mcpServers":{},"note":+1}'
        'bare-fraction' = '{"mcpServers":{},"note":.5}'
        'trailing-dot' = '{"mcpServers":{},"note":1.}'
        'nul' = '{}' + [char]0
        'invalid-utf8' = '{"mcpServers":{"keep":{"command":"keep-me","args":["caf' + [char]0xE9 + '"]}}}'
        'above-unicode' = '{"mcpServers":{},"note":"' + (-join [char[]](0xF4, 0x90, 0x80, 0x80)) + '"}'
        'five-byte' = '{"mcpServers":{},"note":"' + (-join [char[]](0xF8, 0x88, 0x80, 0x80, 0x80)) + '"}'
    }
    # These bodies hold one character per byte of a file that is not UTF-8.
    $rawByteVariants = @('invalid-utf8', 'above-unicode', 'five-byte')
    # Whitespace-free reasons: child errors wrap at the console width.
    $reasons = @{}
    foreach ($variant in $rawByteVariants) { $reasons[$variant] = 'isnotvalidUTF-8' }
    foreach ($variant in @('nan', 'infinity', 'leading-zero', 'plus-sign', 'bare-fraction', 'trailing-dot', 'nul')) { $reasons[$variant] = 'isnotvalidJSON' }
    foreach ($variant in @('server-case', 'root-case')) { $bodies["$variant-replace"] = $bodies[$variant] }
    foreach ($row in $rows) {
        $target, $variant, $scope = $row -split ' '
        $name = "preflight-$target-$variant-$scope"
        $caseDir = Join-Path $TmpRoot $name
        $root = Join-Path $caseDir $(if ($scope -eq 'User') { 'home' } else { 'project' })
        $relative = @{
            cursor = '.cursor\mcp.json'
            kiro = '.kiro\settings\mcp.json'
            omp = $(if ($scope -eq 'User') { '.omp\agent\mcp.json' } else { '.omp\mcp.json' })
        }
        $config = Join-Path $root $relative[$target]
        New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'project') | Out-Null
        Write-Utf8NoBom (Join-Path $root '.codex\config.toml') 'original codex config'
        if ($target -ne 'cursor') { Write-Utf8NoBom (Join-Path $root '.cursor\mcp.json') '{"mcpServers":{"keep":{"command":"keep-me"}}}' }
        if ($variant -eq 'directory') {
            New-Item -ItemType Directory -Force -Path $config | Out-Null
        } elseif ($variant -in $rawByteVariants) {
            Write-Latin1 $config $bodies[$variant]
        } else {
            Write-Utf8NoBom $config $bodies[$variant]
        }
        $before = Get-AgentConfigSnapshot $caseDir

        $switches = @(if ($variant -like '*-replace') { '-Replace' })
        $result = Invoke-OmpInstall $name (@('-Scope', $scope, '-Agents', $agentsByTarget[$target]) + $switches)
        if ($result.ExitCode -eq 0) {
            $failures += "${row}: succeeded"
            if ((Get-AgentConfigSnapshot $caseDir) -cne $before) { $failures += "${row}: agent configs changed" }
            continue
        }
        if (($result.Output -replace '\s+', '') -notmatch [regex]::Escape(".$target")) { $failures += "${row}: error does not name the $target target" }
        if ($reasons.ContainsKey($variant) -and ($result.Output -replace '\s+', '') -notmatch $reasons[$variant]) {
            $failures += "${row}: error does not say $($reasons[$variant])"
        }
        if ((Test-Path -LiteralPath $result.Log) -and @(Get-Content -LiteralPath $result.Log | Where-Object { $_ -match '^claude ' }).Count -ne 0) {
            $failures += "${row}: claude was called"
        }
        $after = Get-AgentConfigSnapshot $caseDir
        if ($after -cne $before) {
            $changed = @(Compare-Object ($before -split "`n") ($after -split "`n") -CaseSensitive |
                ForEach-Object { '{0} {1}' -f $_.SideIndicator, ($_.InputObject.Substring($caseDir.Length + 1) -split ' ')[0] })
            $failures += "${row}: agent configs changed ($($changed -join ', '))"
        }
    }

    # The syntax check must still accept every valid JSON construct, saved with a BOM and CRLF.
    # Numbers must be written alike by every serializer: pwsh reads 100 and 100.0 as different types
    # and has no portable form beyond Int64.
    $accepted = @(
        '{', '"emptyObject": {}, "emptyArray": [],',
        '"nested": {"a": [{}, [], [[]], {"b": {"c": [1, {"d": null}]}}]},',
        '"escapes": "q\" b\\ s\/ \b\f\n\r\t \u0000 \u00e9 \u2713 \ud83d\ude00",',
        '"numbers": [0, -1, 10.5, 1e-2, 1.5e+300, 2E-3, -1.25E-7, 9223372036854775807],',
        '"flags": [true, false, null],',
        # Text that would be refused outside a string.
        '"lookalikes": {"NaN": ["NaN", "Infinity", "01", "+1", ".5", "1."], "+1": "a \" NaN , 01 \\", "after": "[.5] {1.} : Infinity"},',
        ('"text": "{0}",' -f $NonAsciiText),
        ('"replacement": "a{0}b",' -f [char]0xFFFD),
        ('"highest": "a{0}b",' -f [char]::ConvertFromUtf32(0x10FFFF)),
        '"mcpServers": {"other": {"command": "other-server"}}', '}'
    ) -join "`r`n`t"
    $acceptedCanonical = Get-CanonicalJson (ConvertFrom-TestJson $accepted)
    $project = Join-Path $TmpRoot 'preflight-accepted\project'
    $configs = @('.cursor\mcp.json', '.kiro\settings\mcp.json', '.omp\mcp.json' | ForEach-Object { Join-Path $project $_ })
    foreach ($config in $configs) {
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $config) | Out-Null
        [System.IO.File]::WriteAllText($config, $accepted, (New-Object System.Text.UTF8Encoding($true)))
    }
    $result = Invoke-OmpInstall 'preflight-accepted' @('-Scope', 'Local', '-Agents', 'All')
    if ($result.ExitCode -ne 0) {
        $failures += "accepted document: exit $($result.ExitCode): $($result.Output.Trim())"
    } else {
        foreach ($config in $configs) {
            Assert-NoBom $config
            $doc = ConvertFrom-TestJson ([System.IO.File]::ReadAllText($config, [System.Text.Encoding]::UTF8))
            if ($null -eq $doc.mcpServers.PSObject.Properties['atlassian']) { $failures += "accepted document: no entry in $config" }
            $doc.mcpServers.PSObject.Properties.Remove('atlassian')
            if ((Get-CanonicalJson $doc) -cne $acceptedCanonical) { $failures += "accepted document: unrelated values changed in $config" }
        }
    }
    if ($failures.Count -gt 0) {
        Fail ("json preflight: {0} violations across {1} rows: {2}" -f $failures.Count, $rows.Count, ($failures -join '; '))
    }
}

function Test-CursorConfigPathsAndScopeMapping {
    foreach ($scope in @('User', 'Local', 'Project')) {
        $caseName = 'cursor-scope-' + $scope
        $result = Invoke-InstallerSuccess $caseName @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', 'Cursor',
            '-Scope', $scope,
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        if ($scope -eq 'User') {
            Assert-File (Join-Path $result.CaseDir 'home\.cursor\mcp.json')
            if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.cursor')) { Fail 'cursor user scope wrote project config' }
        } else {
            Assert-File (Join-Path $result.CaseDir 'project\.cursor\mcp.json')
            if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'home\.cursor')) { Fail "cursor $scope scope wrote home config" }
        }
    }
}

function Test-CursorMergePreservesExistingJson {
    $caseDir = Join-Path $TmpRoot 'cursor-merge'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project\.cursor') | Out-Null
    New-Fakes (Join-Path $caseDir 'bin')
    @'
{
  "mcpServers": {
    "existing": {
      "command": "existing-server"
    }
  },
  "customSetting": true
}
'@ | Set-Content -LiteralPath (Join-Path $caseDir 'project\.cursor\mcp.json') -Encoding ASCII
    $seeded = [System.IO.File]::ReadAllText((Join-Path $caseDir 'project\.cursor\mcp.json'))
    Write-Utf8NoBom (Join-Path $caseDir 'project\.cursor\mcp.json') $seeded.Replace('"customSetting": true', ('"customSetting": true, "note": "{0}"' -f $NonAsciiText))

    $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $caseDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
        $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents Cursor `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $exitCode = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($exitCode -ne 0) { Fail "cursor merge unexpectedly failed: $($output | Out-String)" }
    } finally {
        $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }

    $cfg = Join-Path $caseDir 'project\.cursor\mcp.json'
    $doc = ConvertFrom-Json (Get-Content -LiteralPath $cfg -Raw)
    if ($doc.mcpServers.existing.command -ne 'existing-server') { Fail 'existing server entry changed' }
    if ($doc.customSetting -ne $true) { Fail 'unrelated root key changed' }
    if ($doc.mcpServers.atlassian.type -ne 'stdio') { Fail 'cursor type is not stdio' }
    if (@($doc.mcpServers.atlassian.args).Count -ne 0) { Fail 'cursor args is not an empty array' }
    if ($doc.mcpServers.atlassian.command -notmatch 'atlassian-mcp\.exe$') { Fail 'cursor command does not point at the exe' }
    if ((ConvertFrom-Json ([System.IO.File]::ReadAllText($cfg))).note -cne $NonAsciiText) { Fail 'cursor merge corrupted non-ASCII text' }
    Assert-NoBom $cfg
}

function Test-CursorConflictReplaceAndIdempotency {
    $caseDir = Join-Path $TmpRoot 'cursor-conflict'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project\.cursor') | Out-Null
    New-Fakes (Join-Path $caseDir 'bin')
    @'
{
  "mcpServers": {
    "atlassian": {
      "type": "stdio",
      "command": "C:\\somewhere\\else.exe",
      "args": []
    }
  },
  "customSetting": true
}
'@ | Set-Content -LiteralPath (Join-Path $caseDir 'project\.cursor\mcp.json') -Encoding ASCII

    $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $caseDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
        $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $conflictOutput = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents Cursor `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $conflictExit = $LASTEXITCODE
        if ($conflictExit -eq 0) { Fail 'cursor conflict without -Replace unexpectedly succeeded' }
        if (($conflictOutput | Out-String) -notmatch 'use -Replace') { Fail "cursor conflict message missing -Replace hint: $($conflictOutput | Out-String)" }
        Assert-Contains (Join-Path $caseDir 'project\.cursor\mcp.json') 'somewhere'

        $replaceOutput = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents Cursor `
            -Replace `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $replaceExit = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($replaceExit -ne 0) { Fail "cursor replace unexpectedly failed: $($replaceOutput | Out-String)" }
    } finally {
        $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }

    $cfg = Join-Path $caseDir 'project\.cursor\mcp.json'
    Assert-NotContains $cfg 'somewhere'
    $doc = ConvertFrom-Json (Get-Content -LiteralPath $cfg -Raw)
    if ($doc.customSetting -ne $true) { Fail 'replace dropped unrelated root key' }
    if ($doc.mcpServers.atlassian.command -notmatch 'atlassian-mcp\.exe$') { Fail 'replace did not install the exe command' }
}

function Test-CursorRejectsMalformedExistingConfig {
    foreach ($case in @(@{ Name = 'malformed'; Body = '{not json' }, @{ Name = 'root-array'; Body = '[]' }, @{ Name = 'servers-array'; Body = '{"mcpServers": []}' })) {
        $caseDir = Join-Path $TmpRoot ('cursor-bad-' + $case.Name)
        New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project\.cursor') | Out-Null
        New-Fakes (Join-Path $caseDir 'bin')
        Set-Content -LiteralPath (Join-Path $caseDir 'project\.cursor\mcp.json') -Value $case.Body -Encoding ASCII

        $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
        $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
        try {
            $env:PATH = "$(Join-Path $caseDir 'bin');$oldPath"
            $env:PATHEXT = ".PS1;$oldPathext"
            $env:HOME = Join-Path $caseDir 'home'
            $env:USERPROFILE = Join-Path $caseDir 'home'
            $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
            $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
            $oldErrorActionPreference = $ErrorActionPreference
            $ErrorActionPreference = 'Continue'
            $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
                -Binary (Join-Path $RepoRoot 'go.mod') `
                -InstallDir (Join-Path $caseDir 'install') `
                -ProjectDir (Join-Path $caseDir 'project') `
                -Scope Project `
                -Agents Cursor `
                -EnableJira `
                -JiraBaseUrl 'https://jira.internal.example.com/jira' `
                -NonInteractive *>&1
            $exitCode = $LASTEXITCODE
            $ErrorActionPreference = $oldErrorActionPreference
            if ($exitCode -eq 0) { Fail "cursor with $($case.Name) config unexpectedly succeeded" }
        } finally {
            $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
            $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
        }
    }
}

function Test-KiroConfigPathsAndScopeMapping {
    foreach ($scope in @('User', 'Local', 'Project')) {
        $caseName = 'kiro-scope-' + $scope
        $result = Invoke-InstallerSuccess $caseName @(
            '-Binary', (Join-Path $RepoRoot 'go.mod'),
            '-Agents', 'Kiro',
            '-Scope', $scope,
            '-EnableJira',
            '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
        )
        if ($scope -eq 'User') {
            Assert-File (Join-Path $result.CaseDir 'home\.kiro\settings\mcp.json')
            if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.kiro')) { Fail 'kiro user scope wrote project config' }
        } else {
            Assert-File (Join-Path $result.CaseDir 'project\.kiro\settings\mcp.json')
            if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'home\.kiro')) { Fail "kiro $scope scope wrote home config" }
        }
    }
}

function Test-KiroMergePreservesExistingJson {
    $caseDir = Join-Path $TmpRoot 'kiro-merge'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project\.kiro\settings') | Out-Null
    New-Fakes (Join-Path $caseDir 'bin')
    @'
{
  "mcpServers": {
    "another-server": {
      "command": "existing"
    }
  },
  "customSetting": true
}
'@ | Set-Content -LiteralPath (Join-Path $caseDir 'project\.kiro\settings\mcp.json') -Encoding ASCII
    $seeded = [System.IO.File]::ReadAllText((Join-Path $caseDir 'project\.kiro\settings\mcp.json'))
    Write-Utf8NoBom (Join-Path $caseDir 'project\.kiro\settings\mcp.json') $seeded.Replace('"customSetting": true', ('"customSetting": true, "note": "{0}"' -f $NonAsciiText))

    $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $caseDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
        $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents Kiro `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $exitCode = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($exitCode -ne 0) { Fail "kiro merge unexpectedly failed: $($output | Out-String)" }
    } finally {
        $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }

    $cfg = Join-Path $caseDir 'project\.kiro\settings\mcp.json'
    $doc = ConvertFrom-Json (Get-Content -LiteralPath $cfg -Raw)
    if ($doc.mcpServers.'another-server'.command -ne 'existing') { Fail 'another-server entry changed' }
    if ($doc.customSetting -ne $true) { Fail 'unrelated root key changed' }
    if ($doc.mcpServers.atlassian.disabled -ne $false) { Fail 'kiro disabled is not false' }
    if (@($doc.mcpServers.atlassian.args).Count -ne 0) { Fail 'kiro args is not an empty array' }
    if ($doc.mcpServers.atlassian.command -notmatch 'atlassian-mcp\.exe$') { Fail 'kiro command does not point at the exe' }
    if ($null -ne $doc.mcpServers.atlassian.PSObject.Properties['autoApprove']) { Fail 'kiro entry must not set autoApprove' }
    if ((ConvertFrom-Json ([System.IO.File]::ReadAllText($cfg))).note -cne $NonAsciiText) { Fail 'kiro merge corrupted non-ASCII text' }
    Assert-NoBom $cfg
}

function Test-KiroConflictReplaceAndIdempotency {
    $caseDir = Join-Path $TmpRoot 'kiro-conflict'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project\.kiro\settings') | Out-Null
    New-Fakes (Join-Path $caseDir 'bin')
    @'
{
  "mcpServers": {
    "atlassian": {
      "command": "C:\\somewhere\\else.exe",
      "args": [],
      "disabled": true
    }
  },
  "customSetting": true
}
'@ | Set-Content -LiteralPath (Join-Path $caseDir 'project\.kiro\settings\mcp.json') -Encoding ASCII

    $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $caseDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
        $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $conflictOutput = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents Kiro `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $conflictExit = $LASTEXITCODE
        if ($conflictExit -eq 0) { Fail 'kiro conflict without -Replace unexpectedly succeeded' }
        if (($conflictOutput | Out-String) -notmatch 'use -Replace') { Fail "kiro conflict message missing -Replace hint: $($conflictOutput | Out-String)" }
        Assert-Contains (Join-Path $caseDir 'project\.kiro\settings\mcp.json') 'somewhere'

        $replaceOutput = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents Kiro `
            -Replace `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $replaceExit = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($replaceExit -ne 0) { Fail "kiro replace unexpectedly failed: $($replaceOutput | Out-String)" }
    } finally {
        $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }

    $cfg = Join-Path $caseDir 'project\.kiro\settings\mcp.json'
    Assert-NotContains $cfg 'somewhere'
    $doc = ConvertFrom-Json (Get-Content -LiteralPath $cfg -Raw)
    if ($doc.customSetting -ne $true) { Fail 'replace dropped unrelated root key' }
    if ($doc.mcpServers.atlassian.disabled -ne $false) { Fail 'replace did not reset disabled to false' }
}

function Test-KiroOnlyInstallDoesNotTouchOtherAgents {
    $result = Invoke-InstallerSuccess 'kiro-only' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Kiro',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    Assert-File (Join-Path $result.CaseDir 'project\.kiro\settings\mcp.json')
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.cursor')) { Fail 'kiro-only install created Cursor config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.codex')) { Fail 'kiro-only install created Codex config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.mcp.json')) { Fail 'kiro-only install created Claude config' }
    Assert-NotContains $result.Log 'claude mcp'
}

function Test-MultiAgentFailureRollsBackPriorWrites {
    # Cursor config is a valid existing file; Kiro target is a directory. The installer must fail,
    # restore the Cursor file, and leave no partial Kiro config or temp/backup files.
    $caseDir = Join-Path $TmpRoot 'rollback-cursor-kiro'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project\.cursor'), (Join-Path $caseDir 'project\.kiro\settings\mcp.json') | Out-Null
    New-Fakes (Join-Path $caseDir 'bin')
    $cursorCfg = Join-Path $caseDir 'project\.cursor\mcp.json'
    Set-Content -LiteralPath $cursorCfg -Value '{"mcpServers": {"keep": {"command": "keep-me"}}}' -Encoding ASCII
    $original = Get-Content -LiteralPath $cursorCfg -Raw

    $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $caseDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:FAKE_LOG = Join-Path $caseDir 'commands.log'
        $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $caseDir 'install') `
            -ProjectDir (Join-Path $caseDir 'project') `
            -Scope Project `
            -Agents 'Cursor,Kiro' `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $exitCode = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($exitCode -eq 0) { Fail 'cursor,kiro with directory Kiro target unexpectedly succeeded' }
    } finally {
        $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }
    if ((Get-Content -LiteralPath $cursorCfg -Raw) -ne $original) { Fail 'Cursor config was not restored to its original content' }
    $leftover = Get-ChildItem -LiteralPath (Join-Path $caseDir 'project') -Recurse -File | Where-Object { $_.Name -match '\.(bak|tmp)\.\d+$' }
    if ($leftover) { Fail "leftover backup/tmp files after rollback: $($leftover.FullName -join ', ')" }

    # All: a Kiro failure must roll back the preceding Codex, Claude, and Cursor writes.
    $allDir = Join-Path $TmpRoot 'rollback-all'
    New-Item -ItemType Directory -Force -Path (Join-Path $allDir 'home'), (Join-Path $allDir 'install'), (Join-Path $allDir 'project\.cursor'), (Join-Path $allDir 'project\.codex'), (Join-Path $allDir 'project\.kiro\settings\mcp.json') | Out-Null
    New-Fakes (Join-Path $allDir 'bin')
    $allCursorCfg = Join-Path $allDir 'project\.cursor\mcp.json'
    Set-Content -LiteralPath $allCursorCfg -Value '{"mcpServers": {"keep": {"command": "keep-me"}}}' -Encoding ASCII
    $allOriginal = Get-Content -LiteralPath $allCursorCfg -Raw
    Set-Content -LiteralPath (Join-Path $allDir 'project\.codex\config.toml') -Value 'original codex config' -Encoding ASCII

    $oldPath = $env:PATH; $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldFakeLog = $env:FAKE_LOG
    $oldPathext = $env:PATHEXT; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:PATH = "$(Join-Path $allDir 'bin');$oldPath"
        $env:PATHEXT = ".PS1;$oldPathext"
        $env:HOME = Join-Path $allDir 'home'
        $env:USERPROFILE = Join-Path $allDir 'home'
        $env:FAKE_LOG = Join-Path $allDir 'commands.log'
        $env:PSModuleAnalysisCachePath = Join-Path $allDir 'ps-module-cache\ModuleAnalysisCache'
        $oldErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = 'Continue'
        $output = & $PowerShellExe -NoProfile -ExecutionPolicy Bypass -File $Installer `
            -Binary (Join-Path $RepoRoot 'go.mod') `
            -InstallDir (Join-Path $allDir 'install') `
            -ProjectDir (Join-Path $allDir 'project') `
            -Scope Project `
            -Agents All `
            -EnableJira `
            -JiraBaseUrl 'https://jira.internal.example.com/jira' `
            -NonInteractive *>&1
        $exitCode = $LASTEXITCODE
        $ErrorActionPreference = $oldErrorActionPreference
        if ($exitCode -eq 0) { Fail 'all with directory Kiro target unexpectedly succeeded' }
    } finally {
        $env:PATH = $oldPath; $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:FAKE_LOG = $oldFakeLog
        $env:PATHEXT = $oldPathext; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }
    Assert-Contains (Join-Path $allDir 'project\.codex\config.toml') 'original codex config'
    if (Test-Path -LiteralPath (Join-Path $allDir 'project\.mcp.json')) { Fail 'Claude config was not removed after rollback' }
    if ((Get-Content -LiteralPath $allCursorCfg -Raw) -ne $allOriginal) { Fail 'Cursor config was not restored after all rollback' }
    $leftover = Get-ChildItem -LiteralPath (Join-Path $allDir 'project') -Recurse -File | Where-Object { $_.Name -match '\.(bak|tmp|replace)\.\d+$' }
    if ($leftover) { Fail "leftover backup/tmp files after all rollback: $($leftover.FullName -join ', ')" }
}

function Test-DryRunAllCreatesNoCursorOrKiroConfig {
    $result = Invoke-InstallerSuccess 'dry-run-all' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'All',
        '-DryRun',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.cursor')) { Fail 'dry-run created Cursor config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.kiro')) { Fail 'dry-run created Kiro config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.codex')) { Fail 'dry-run created Codex config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.omp')) { Fail 'dry-run created OMP config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'install\atlassian-mcp.exe')) { Fail 'dry-run installed binary' }
}

function Test-CursorAndKiroConfigsContainNoSecrets {
    $result = Invoke-InstallerSuccess 'secrets-json' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'All',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraUsername', 'jira-svc',
        '-JiraPasswordEnv', 'JIRA_SECRET_ENV',
        '-EnableConfluence',
        '-ConfluenceBaseUrl', 'https://confluence.internal.example.com/confluence',
        '-ConfluenceUsername', 'confluence-svc',
        '-ConfluencePasswordEnv', 'CONFLUENCE_SECRET_ENV',
        '-EnableBitbucket',
        '-BitbucketBaseUrl', 'https://bitbucket.internal.example.com/bitbucket',
        '-BitbucketProjectKey', 'PRJ',
        '-BitbucketTokenEnv', 'BITBUCKET_SECRET_ENV'
    ) @{ BITBUCKET_SECRET_ENV = 'super-secret-token'; JIRA_SECRET_ENV = 'super-secret-password'; CONFLUENCE_SECRET_ENV = 'super-secret-confluence-password' }

    foreach ($cfg in @(
        (Join-Path $result.CaseDir 'project\.cursor\mcp.json'),
        (Join-Path $result.CaseDir 'project\.kiro\settings\mcp.json')
    )) {
        Assert-NotContains $cfg 'super-secret-token'
        Assert-NotContains $cfg 'super-secret-password'
        Assert-NotContains $cfg 'super-secret-confluence-password'
    }
    # Codex remains the deliberate exception that carries resolved secrets.
    Assert-Contains (Join-Path $result.CaseDir 'project\.codex\config.toml') 'BITBUCKET_BEARER_TOKEN = "super-secret-token"'
}

function Test-CursorOnlyInstallSkipsClaudeAndCodex {
    $result = Invoke-InstallerSuccess 'cursor-only' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Cursor',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    Assert-File (Join-Path $result.CaseDir 'project\.cursor\mcp.json')
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.codex')) { Fail 'cursor-only install created Codex config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.mcp.json')) { Fail 'cursor-only install created Claude config' }
    if (Test-Path -LiteralPath (Join-Path $result.CaseDir 'project\.kiro')) { Fail 'cursor-only install created Kiro config' }
    Assert-NotContains $result.Log 'claude mcp'
}

function Test-FinalPathsAndReadmeBootstrapContract {
    Assert-File $Installer
    if (Test-Path -LiteralPath (Join-Path $RepoRoot 'install-from-remote.ps1')) {
        Fail 'root PowerShell installer should not exist'
    }
    $readme = Get-Content -LiteralPath (Join-Path $RepoRoot 'README.md') -Raw
    if ($readme -notmatch 'irm\s+[''"]?https://github\.com/chiendao1808/atlassian-mcp/releases/latest/download/install\.ps1[''"]?\s*\|\s*iex') {
        Fail 'README.md does not install with irm .../releases/latest/download/install.ps1 | iex'
    }
    if (-not (Test-RedirectsAreBlockedClaim $readme)) {
        Fail 'README.md does not say that redirects changing scheme, host or port are blocked'
    }
    if (Test-RedirectsAreBlockedClaim "Redirects that change the scheme, host or`nport are not blocked.`n") {
        Fail 'the README check accepts a sentence that says redirects are not blocked'
    }
    if (Test-RedirectsAreBlockedClaim "Setup and the server do not block every redirect that changes the scheme, host or`nport.`n") {
        Fail 'the README check accepts a sentence that says setup and the server do not block redirects'
    }
    Assert-NotContains (Join-Path $RepoRoot 'README.md') '-SourceRepoUrl'
}

# One paragraph must hold the claim itself. Line breaks and letter case do not matter.
function Test-RedirectsAreBlockedClaim($Text) {
    $claims = @($Text -split '\r?\n\s*\r?\n' | Where-Object {
        ($_ -replace '\s+', ' ') -match 'setup and the server block every redirect that changes the scheme, host or port'
    })
    return $claims.Count -gt 0
}

# Runs the old installer with old arguments and separate streams. Always an isolated copy, so it
# is safe with and without INSTALLER_TEST_ISOLATE_USER_ENV.
function Test-LegacyInstallWarnsDeprecationOnStderr {
    $caseDir = Join-Path $TmpRoot 'legacy-deprecation'
    New-Item -ItemType Directory -Force -Path (Join-Path $caseDir 'home'), (Join-Path $caseDir 'install'), (Join-Path $caseDir 'project') | Out-Null
    $copy = Join-Path $caseDir 'install-from-remote.ps1'
    New-IsolatedInstaller $SourceInstaller $copy
    $runner = Join-Path $caseDir 'runner.ps1'
    @"
Add-Type -TypeDefinition 'using System; namespace AtlassianMcpInstaller { public static class NativeMethods { public static IntPtr SendMessageTimeout(IntPtr h, uint m, UIntPtr w, string l, uint f, uint t, out UIntPtr r) { r = UIntPtr.Zero; return IntPtr.Zero; } } }'
try {
    & '$($copy.Replace("'", "''"))' -InstallDir '$((Join-Path $caseDir 'install').Replace("'", "''"))' -ProjectDir '$((Join-Path $caseDir 'project').Replace("'", "''"))' -Scope Project -Agents Claude -Binary '$((Join-Path $RepoRoot 'go.mod').Replace("'", "''"))' -EnableJira -JiraBaseUrl 'https://jira.internal.example.com/jira' -NonInteractive
    exit 0
} catch {
    [Console]::Error.WriteLine(`$_)
    exit 1
}
"@ | Set-Content -LiteralPath $runner -Encoding ASCII

    $stdoutPath = Join-Path $caseDir 'stdout.txt'
    $stderrPath = Join-Path $caseDir 'stderr.txt'
    $oldHome = $env:HOME; $oldUserProfile = $env:USERPROFILE; $oldModuleAnalysisCache = $env:PSModuleAnalysisCachePath
    try {
        $env:HOME = Join-Path $caseDir 'home'
        $env:USERPROFILE = Join-Path $caseDir 'home'
        $env:PSModuleAnalysisCachePath = Join-Path $caseDir 'ps-module-cache\ModuleAnalysisCache'
        $process = Start-Process -FilePath $PowerShellExe -ArgumentList "-NoProfile -ExecutionPolicy Bypass -File `"$runner`"" `
            -RedirectStandardOutput $stdoutPath -RedirectStandardError $stderrPath -PassThru -WindowStyle Hidden
        $null = $process.Handle
        if (-not $process.WaitForExit(90000)) {
            $process.Kill()
            Fail 'legacy installer did not finish within 90s'
        }
    } finally {
        $env:HOME = $oldHome; $env:USERPROFILE = $oldUserProfile; $env:PSModuleAnalysisCachePath = $oldModuleAnalysisCache
    }
    if ($process.ExitCode -ne 0) { Fail "legacy install failed: $(Get-Content -LiteralPath $stderrPath -Raw)" }
    Assert-File (Join-Path $caseDir 'install\atlassian-mcp.exe')
    Assert-File (Join-Path $caseDir 'project\.mcp.json')
    Assert-Count $stderrPath 'This installer is deprecated and will be removed in a later release.' 1
    Assert-Count $stderrPath 'Use the new one: https://github.com/chiendao1808/atlassian-mcp/releases/latest' 1
    Assert-NotContains $stdoutPath 'deprecated'
    Assert-NotContains (Join-Path $caseDir 'project\.mcp.json') 'deprecated'
}

# Runs one successful install with seeded "persisted" values and returns what it persisted.
# Only valid under isolation, where persisted User values are the child's process environment.
function Invoke-IsolatedPersistCase($Name, [string[]]$Arguments, [hashtable]$Seed) {
    $dump = Join-Path $TmpRoot "$Name.env"
    try {
        $result = Invoke-InstallerSuccess $Name $Arguments ($Seed + @{ FAKE_ENV_DUMP = $dump })
    } finally {
        foreach ($key in @($Seed.Keys) + 'FAKE_ENV_DUMP') {
            Remove-Item -LiteralPath "Env:$key" -ErrorAction SilentlyContinue
        }
    }
    Assert-File $dump
    $persisted = @{}
    foreach ($line in Get-Content -LiteralPath $dump) {
        $key, $value = $line -split '=', 2
        $persisted[$key] = $value
    }
    [pscustomobject]@{ CaseDir = $result.CaseDir; Env = $persisted }
}

function Test-IsolatedJiraVersionAndAccessTokenPersistedConfig {
    $result = Invoke-IsolatedPersistCase 'isolated-jira-10-7-persisted' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'Codex',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira',
        '-JiraApiVersion', '10.7',
        '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_FIXTURE'
    ) @{ JIRA_ACCESS_TOKEN_FIXTURE = 'fixture-jira-access-token'; JIRA_USERNAME = 'stale-user'; JIRA_PASSWORD = 'stale-password'; JIRA_PAT = 'fixture-stale-jira-pat' }

    if ($result.Env['JIRA_API_VERSION'] -ne '10.7') { Fail 'JIRA_API_VERSION was not persisted as 10.7' }
    if ($result.Env['JIRA_ACCESS_TOKEN'] -ne 'fixture-jira-access-token') { Fail 'selected Jira access token was not persisted as JIRA_ACCESS_TOKEN' }
    foreach ($key in @('JIRA_USERNAME', 'JIRA_PASSWORD', 'JIRA_PAT')) {
        if ($result.Env.ContainsKey($key)) { Fail "$key was not cleared for Jira 10.7" }
    }
    $codex = Join-Path $result.CaseDir 'project\.codex\config.toml'
    Assert-Contains $codex 'JIRA_API_VERSION = "10.7"'
    Assert-Contains $codex 'JIRA_ACCESS_TOKEN = "fixture-jira-access-token"'
    Assert-NotContains $codex 'JIRA_USERNAME'
    Assert-NotContains $codex 'JIRA_PASSWORD'
    Assert-NotContains $codex 'JIRA_PAT'
}

function Test-IsolatedJiraVersionAndAccessTokenValidation {
    $base = @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    )
    $invalid = Invoke-InstallerCase 'isolated-jira-invalid-version' ($base + @('-JiraApiVersion', '10.8'))
    if ($invalid.ExitCode -eq 0 -or $invalid.Output -notmatch 'JiraApiVersion|legacy.*10\.7') {
        Fail "invalid Jira API version was not rejected: $($invalid.Output)"
    }
    $missing = Invoke-InstallerCase 'isolated-jira-missing-access-token' ($base + @('-JiraApiVersion', '10.7', '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_MISSING'))
    if ($missing.ExitCode -eq 0 -or $missing.Output -notmatch 'JIRA_ACCESS_TOKEN_MISSING') {
        Fail "missing Jira access token was not rejected: $($missing.Output)"
    }
    try {
        $legacyUsername = Invoke-InstallerCase 'isolated-jira-10-7-legacy-username' ($base + @(
            '-JiraApiVersion', '10.7',
            '-JiraAccessTokenEnv', 'JIRA_ACCESS_TOKEN_FIXTURE',
            '-JiraUsername', 'jira-svc',
            '-JiraPasswordEnv', 'JIRA_PASSWORD_FIXTURE'
        )) @{ JIRA_ACCESS_TOKEN_FIXTURE = 'fixture-jira-access-token'; JIRA_PASSWORD_FIXTURE = 'fixture-jira-password' }
    } finally {
        Remove-Item -LiteralPath Env:JIRA_ACCESS_TOKEN_FIXTURE, Env:JIRA_PASSWORD_FIXTURE -ErrorAction SilentlyContinue
    }
    if ($legacyUsername.ExitCode -eq 0 -or $legacyUsername.Output -notmatch 'JiraUsername') {
        Fail "legacy Jira username was accepted for 10.7: $($legacyUsername.Output)"
    }
}

function Test-IsolatedConfluencePersistedEnvClearsWhenDisabledOrCredentialsOmitted {
    $stale = @{}
    foreach ($key in @('CONFLUENCE_BASE_URL', 'CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD')) {
        $stale[$key] = "stale-$key"
    }
    $disabled = Invoke-IsolatedPersistCase 'isolated-confluence-disabled-clears' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableJira',
        '-JiraBaseUrl', 'https://jira.internal.example.com/jira'
    ) $stale.Clone()
    foreach ($key in $stale.Keys) {
        if ($disabled.Env.ContainsKey($key)) { Fail "$key was not cleared when Confluence was disabled" }
    }

    $omitted = Invoke-IsolatedPersistCase 'isolated-confluence-username-omitted-clears' @(
        '-Binary', (Join-Path $RepoRoot 'go.mod'),
        '-Agents', 'None',
        '-EnableConfluence',
        '-ConfluenceBaseUrl', 'https://confluence.internal.example.com/confluence'
    ) $stale.Clone()
    if ($omitted.Env['CONFLUENCE_BASE_URL'] -ne 'https://confluence.internal.example.com/confluence') {
        Fail 'CONFLUENCE_BASE_URL was not refreshed when Confluence stayed enabled'
    }
    foreach ($key in @('CONFLUENCE_CA_FILE', 'CONFLUENCE_USERNAME', 'CONFLUENCE_PASSWORD')) {
        if ($omitted.Env.ContainsKey($key)) { Fail "$key was not cleared when omitted from Confluence reinstall" }
    }
}

$PersistedEnvSnapshot = $null
$ProcessEnvSnapshot = @{}
if (-not $IsolateUserEnv) {
    $PersistedEnvSnapshot = Save-PersistedEnv
}
$SourceInstaller = $Installer
try {
    New-Item -ItemType Directory -Force -Path $TmpRoot | Out-Null
    if ($IsolateUserEnv) {
        $isolatedInstaller = Join-Path $TmpRoot 'isolated\install-from-remote.ps1'
        New-IsolatedInstaller $Installer $isolatedInstaller
        $Installer = $isolatedInstaller
        # Inherited real values must not reach fixtures; this changes only the process environment.
        foreach ($key in $PersistedEnvKeys) {
            $ProcessEnvSnapshot[$key] = [Environment]::GetEnvironmentVariable($key)
            Remove-Item -LiteralPath "Env:$key" -ErrorAction SilentlyContinue
        }
    }
    $tests = @(
        'Test-DefaultReleaseDownloadVerifiesAndInstallsWithoutSourceBuild',
        'Test-ReleaseTagPinsExactAsset',
        'Test-ChecksumMismatchFailsWithoutReplacingDestination',
        'Test-BinaryOverrideKeepsConfigBehaviorAndSkipsDownload',
        'Test-JiraVersionAndAccessTokenPersistedConfig',
        'Test-JiraVersionAndAccessTokenValidation',
        'Test-JiraAccessTokenWhitespaceIsRejected',
        'Test-ServiceBaseUrlsRejectEmbeddedCredentials',
        'Test-ModuleAndCredentialValidation',
        'Test-ConfluencePersistedEnvClearsWhenDisabledOrCredentialsOmitted',
        'Test-AgentConfigEscapesBinaryPathForTomlAndJson',
        'Test-ClaudeCliRegistersScopeLocalAndUser',
        'Test-ClaudeCliMissingBinaryErrorsClearly',
        'Test-RerunIsIdempotentConfigFailureRollsBackAndRestrictsAcls',
        'Test-CodexInlineMcpServersValue',
        'Test-AgentSelectionContract',
        'Test-CursorConfigPathsAndScopeMapping',
        'Test-CursorMergePreservesExistingJson',
        'Test-CursorConflictReplaceAndIdempotency',
        'Test-CursorRejectsMalformedExistingConfig',
        'Test-KiroConfigPathsAndScopeMapping',
        'Test-KiroMergePreservesExistingJson',
        'Test-KiroConflictReplaceAndIdempotency',
        'Test-KiroOnlyInstallDoesNotTouchOtherAgents',
        'Test-MultiAgentFailureRollsBackPriorWrites',
        'Test-DryRunAllCreatesNoCursorOrKiroConfig',
        'Test-CursorAndKiroConfigsContainNoSecrets',
        'Test-CursorOnlyInstallSkipsClaudeAndCodex',
        'Test-FinalPathsAndReadmeBootstrapContract',
        'Test-OmpScopeAndEntry',
        'Test-OmpMergeAndReplace',
        'Test-OmpDisabledWarning',
        'Test-JsonPreflightBeforeClaude',
        'Test-LegacyInstallWarnsDeprecationOnStderr'
    )
    if ($IsolateUserEnv) {
        $tests = @($tests | Where-Object { $_ -notin $UserEnvTests })
        $tests += @($UserEnvTests | ForEach-Object { $_ -replace '^Test-', 'Test-Isolated' })
    }
    if (-not [string]::IsNullOrEmpty($TestFilter)) {
        if ($tests -cnotcontains $TestFilter) {
            Fail "unknown or excluded INSTALLER_TEST_FILTER: $TestFilter"
        }
        $tests = @($TestFilter)
    }
    foreach ($test in $tests) {
        & $test
        Write-Host "ok $test"
    }
    Write-Host 'PASS install-from-remote.Tests.ps1'
} finally {
    if (-not $IsolateUserEnv) {
        Restore-PersistedEnv $PersistedEnvSnapshot
    }
    foreach ($key in $ProcessEnvSnapshot.Keys) {
        [Environment]::SetEnvironmentVariable($key, $ProcessEnvSnapshot[$key])
    }
    Remove-Item -LiteralPath $TmpRoot -Recurse -Force -ErrorAction SilentlyContinue
    Remove-RepoRootModuleAnalysisCache
}
