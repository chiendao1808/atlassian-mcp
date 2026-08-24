Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = Split-Path -Parent $ScriptDir
$Installer = Join-Path $RepoRoot 'scripts\install-from-remote.ps1'
$PowerShellExe = (Get-Command powershell.exe).Source
$TmpRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("atlassian-mcp-ps-installer-tests-{0}" -f ([guid]::NewGuid().ToString('N')))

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
    $content = Get-Content -LiteralPath $Path -Raw
    if ($content.IndexOf($Text, [System.StringComparison]::Ordinal) -ge 0) {
        Fail "unexpected '$Text' in $Path"
    }
}

function Assert-Count($Path, $Text, $Want) {
    $content = Get-Content -LiteralPath $Path -Raw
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
            if ($key -in @('PRECREATE_INSTALLED_BINARY', 'REMOVE_FAKE_CLAUDE', 'PATH_VALUE')) {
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
        $runnerPreamble = @"
`$InstallerPath = '$installerLiteral'
`$InstallerCommand = "& '`$InstallerPath' $($commandParts -join ' ')"
"@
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

    # All selects Claude + Codex today; Cursor/Kiro config assertions are added with their adapters.
    $allDir = Join-Path $TmpRoot 'sel-valid-All'
    Assert-File (Join-Path $allDir 'project\.codex\config.toml')
    Assert-File (Join-Path $allDir 'project\.mcp.json')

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
    Assert-Contains (Join-Path $RepoRoot 'README.md') 'https://raw.githubusercontent.com/chiendao1808/atlassian-mcp/${INSTALLER_REF}/scripts/install-from-remote.ps1'
    Assert-Contains (Join-Path $RepoRoot 'README.md') '$INSTALLER_REF = ''main'''
    Assert-Contains (Join-Path $RepoRoot 'README.md') '-ReleaseTag v1.0.4'
    Assert-NotContains (Join-Path $RepoRoot 'README.md') '-SourceRepoUrl'
}

$PersistedEnvSnapshot = Save-PersistedEnv
try {
    New-Item -ItemType Directory -Force -Path $TmpRoot | Out-Null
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
        'Test-FinalPathsAndReadmeBootstrapContract'
    )
    foreach ($test in $tests) {
        & $test
        Write-Host "ok $test"
    }
    Write-Host 'PASS install-from-remote.Tests.ps1'
} finally {
    Restore-PersistedEnv $PersistedEnvSnapshot
    Remove-Item -LiteralPath $TmpRoot -Recurse -Force -ErrorAction SilentlyContinue
    Remove-RepoRootModuleAnalysisCache
}
