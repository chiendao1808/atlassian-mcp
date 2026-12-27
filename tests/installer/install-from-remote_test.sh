#!/usr/bin/env bash
set -euo pipefail

PATH="/usr/bin:/bin:$PATH"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
INSTALLER="$REPO_ROOT/scripts/install-from-remote.sh"
TMP_ROOT="$(mktemp -d)"

trap 'rm -rf "$TMP_ROOT"' EXIT

# Resolves a jq binary for the Cursor/Kiro JSON-merge tests. CI (Ubuntu) ships jq on PATH; local
# environments may point JQ_BIN at a static jq. When neither is available, jq-dependent cases are
# skipped (not failed) so the suite still runs on hosts without jq.
JQ_BIN="${JQ_BIN:-$(command -v jq || true)}"

require_jq() {
  if [[ -z "$JQ_BIN" ]]; then
    echo "SKIP (no jq available): $1" >&2
    return 1
  fi
  return 0
}

# Minimal shell harness: run the real installer against fake network/tool boundaries.
fail() {
  echo "FAIL: $*" >&2
  exit 1
}

assert_file() {
  [[ -f "$1" ]] || fail "missing file: $1"
}

assert_contains() {
  local file="$1"
  local text="$2"
  grep -F -- "$text" "$file" >/dev/null || fail "missing '$text' in $file"
}

assert_not_contains() {
  local file="$1"
  local text="$2"
  if grep -F -- "$text" "$file" >/dev/null 2>&1; then
    fail "unexpected '$text' in $file"
  fi
}

assert_count() {
  local file="$1"
  local text="$2"
  local want="$3"
  local got
  got="$(grep -F -c -- "$text" "$file" 2>/dev/null || :)"
  got="${got:-0}"
  [[ "$got" == "$want" ]] || fail "count for '$text' in $file = $got, want $want"
}

make_release_fixture() {
  local dir="$1"
  local version
  mkdir -p "$dir"
  printf '{"tag_name":"v1.2.3"}\n' >"$dir/latest.json"
  for version in 1.2.3 9.9.9; do
    local asset="atlassian-mcp_${version}_linux_amd64"
    printf '#!/usr/bin/env bash\necho atlassian-mcp %s\n' "$version" >"$dir/$asset"
    chmod +x "$dir/$asset"
    (cd "$dir" && sha256sum "$asset" >"atlassian-mcp_${version}_checksums.txt")
  done
}

# Fake external boundaries. git/go fail loudly because release installs must not build source.
make_fakes() {
  local dir="$1"
  mkdir -p "$dir"
  cat >"$dir/curl" <<'FAKE_CURL'
#!/usr/bin/env bash
set -euo pipefail
echo "curl $*" >>"$FAKE_LOG"
out=""
url=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    -o|--output) out="$2"; shift 2 ;;
    --connect-timeout|--max-time) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
name="${url##*/}"
if [[ "$url" == *"/releases/latest" ]]; then
  cat "$FAKE_RELEASE_DIR/latest.json"
  exit 0
fi
if [[ "$name" == *_checksums.txt && "${FAKE_CHECKSUM_MISMATCH:-}" == "1" ]]; then
  printf '0000000000000000000000000000000000000000000000000000000000000000  %s\n' "${name/_checksums.txt/_linux_amd64}" >"$out"
  exit 0
fi
cp "$FAKE_RELEASE_DIR/$name" "$out"
FAKE_CURL
  cat >"$dir/uname" <<'FAKE_UNAME'
#!/usr/bin/env bash
case "${1:-}" in
  -s) printf '%s\n' "${FAKE_UNAME_S:-Linux}" ;;
  -m) printf '%s\n' "${FAKE_UNAME_M:-x86_64}" ;;
  *) printf '%s\n' Linux ;;
esac
FAKE_UNAME
  cat >"$dir/git" <<'FAKE_GIT'
#!/usr/bin/env bash
echo "git $*" >>"$FAKE_LOG"
exit 99
FAKE_GIT
  cat >"$dir/go" <<'FAKE_GO'
#!/usr/bin/env bash
echo "go $*" >>"$FAKE_LOG"
exit 99
FAKE_GO
  cat >"$dir/claude" <<'FAKE_CLAUDE'
#!/usr/bin/env bash
echo "claude $*" >>"$FAKE_LOG"
case "$1 $2" in
  "mcp remove") exit 1 ;;
  *) exit 0 ;;
esac
FAKE_CLAUDE
  chmod +x "$dir/curl" "$dir/uname" "$dir/git" "$dir/go" "$dir/claude"
}

# Builds a bin directory containing the external fakes plus symlinks to the coreutils the
# installer needs, but deliberately WITHOUT jq. Used to prove the jq requirement triggers only
# for Cursor/Kiro. CI ships jq on PATH, so a jq-less PATH must be constructed explicitly.
make_fakes_without_jq() {
  local dir="$1"
  make_fakes "$dir"
  local tool src
  for tool in bash sh cat cp mv rm mkdir chmod mktemp dirname basename grep awk sed sha256sum uname head tr cut sort env printf; do
    src="$(command -v "$tool" 2>/dev/null || true)"
    # command -v returns a bare name for shell builtins (e.g. printf); only real files can be linked.
    if [[ -n "$src" && -f "$src" && "$tool" != "jq" && ! -e "$dir/$tool" ]]; then
      ln -sf "$src" "$dir/$tool"
    fi
  done
  rm -f "$dir/jq"
}

run_installer() {
  local name="$1"
  shift
  local case_dir="$TMP_ROOT/$name"
  local fake_bin="$case_dir/bin"
  local release_dir="$case_dir/release"
  mkdir -p "$case_dir/home" "$case_dir/install" "$case_dir/project"
  make_fakes "$fake_bin"
  make_release_fixture "$release_dir"
  if [[ -n "$JQ_BIN" ]]; then
    cp "$JQ_BIN" "$fake_bin/jq"
    chmod +x "$fake_bin/jq"
  fi
  local -a installer_args=(
    --install-dir "$case_dir/install"
    --project-dir "$case_dir/project"
    --scope project
  )
  [[ "${RUN_INSTALLER_INTERACTIVE:-no}" == yes ]] || installer_args+=(--non-interactive)
  FAKE_LOG="$case_dir/commands.log" \
  FAKE_RELEASE_DIR="$release_dir" \
  HOME="$case_dir/home" \
  PATH="$fake_bin:/usr/bin:/bin" \
    bash "$INSTALLER" "${installer_args[@]}" "$@"
}

run_installer_expect_failure() {
  local name="$1"
  shift
  local case_dir="$TMP_ROOT/$name"
  local fake_bin="$case_dir/bin"
  local release_dir="$case_dir/release"
  mkdir -p "$case_dir/home" "$case_dir/install" "$case_dir/project"
  make_fakes "$fake_bin"
  make_release_fixture "$release_dir"
  if FAKE_LOG="$case_dir/commands.log" \
  FAKE_RELEASE_DIR="$release_dir" \
  HOME="$case_dir/home" \
  PATH="$fake_bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --install-dir "$case_dir/install" \
      --project-dir "$case_dir/project" \
      --scope project \
      --non-interactive \
      "$@" >"$case_dir/output" 2>&1; then
    fail "$name unexpectedly succeeded"
  fi
}

test_default_release_download_verifies_and_installs_without_source_build() {
  run_installer default-release \
    --agents none \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira
  local dir="$TMP_ROOT/default-release"
  assert_file "$dir/install/atlassian-mcp"
  assert_file "$dir/install/atlassian-mcp-run"
  assert_contains "$dir/install/atlassian-mcp" "atlassian-mcp 1.2.3"
  assert_contains "$dir/commands.log" "releases/latest"
  assert_contains "$dir/commands.log" "atlassian-mcp_1.2.3_linux_amd64"
  assert_contains "$dir/commands.log" "atlassian-mcp_1.2.3_checksums.txt"
  assert_not_contains "$dir/commands.log" "git clone"
  assert_not_contains "$dir/commands.log" "go build"
}

test_release_tag_pins_exact_asset() {
  run_installer pinned-release \
    --release-tag v9.9.9 \
    --agents none \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira
  local dir="$TMP_ROOT/pinned-release"
  assert_contains "$dir/install/atlassian-mcp" "atlassian-mcp 9.9.9"
  assert_contains "$dir/commands.log" "download/v9.9.9/atlassian-mcp_9.9.9_linux_amd64"
}

test_checksum_mismatch_fails_without_replacing_destination() {
  local dir="$TMP_ROOT/checksum-mismatch"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  printf 'old binary\n' >"$dir/install/atlassian-mcp"
  make_fakes "$dir/bin"
  make_release_fixture "$dir/release"
  if FAKE_LOG="$dir/commands.log" FAKE_RELEASE_DIR="$dir/release" FAKE_CHECKSUM_MISMATCH=1 HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents none \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-checksum-mismatch.out" 2>&1; then
    fail "checksum mismatch unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-checksum-mismatch.out" "checksum mismatch"
  assert_contains "$dir/install/atlassian-mcp" "old binary"
}

test_unsupported_platform_errors_before_download() {
  local dir="$TMP_ROOT/unsupported-platform"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  make_release_fixture "$dir/release"
  if FAKE_LOG="$dir/commands.log" FAKE_RELEASE_DIR="$dir/release" FAKE_UNAME_M=arm64 HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents none \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-unsupported.out" 2>&1; then
    fail "unsupported platform unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-unsupported.out" "unsupported platform"
  [[ ! -f "$dir/commands.log" ]] || assert_not_contains "$dir/commands.log" "curl"
}

test_binary_override_keeps_config_behavior_and_skips_download() {
  export BITBUCKET_SECRET_ENV='super-secret-token'
  export JIRA_SECRET_ENV='super-secret-password'
  export CONFLUENCE_SECRET_ENV='super-secret-confluence-password'
  run_installer binary-config \
    --binary "$REPO_ROOT/go.mod" \
    --agents both \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    --jira-username jira-svc \
    --jira-password-env JIRA_SECRET_ENV \
    --enable-confluence \
    --confluence-base-url https://confluence.internal.example.com/confluence \
    --confluence-username confluence-svc \
    --confluence-password-env CONFLUENCE_SECRET_ENV \
    --enable-bitbucket \
    --bitbucket-base-url https://bitbucket.internal.example.com/bitbucket \
    --bitbucket-project-key PRJ \
    --bitbucket-token-env BITBUCKET_SECRET_ENV
  local dir="$TMP_ROOT/binary-config"
  assert_not_contains "$dir/commands.log" "curl"
  assert_contains "$dir/project/.codex/config.toml" 'BITBUCKET_BEARER_TOKEN = "super-secret-token"'
  assert_contains "$dir/project/.codex/config.toml" 'JIRA_PASSWORD = "super-secret-password"'
  assert_contains "$dir/project/.codex/config.toml" 'CONFLUENCE_PASSWORD = "super-secret-confluence-password"'
  assert_not_contains "$dir/install/atlassian-mcp-run" "super-secret-token"
  assert_not_contains "$dir/project/.mcp.json" "super-secret-token"
  assert_contains "$dir/install/atlassian-mcp-run" "export JIRA_API_VERSION='legacy'"
  assert_contains "$dir/project/.codex/config.toml" 'JIRA_API_VERSION = "legacy"'
  local line
  for line in \
    'JIRA_BASE_URL = "https://jira.internal.example.com/jira"' \
    'JIRA_USERNAME = "jira-svc"' \
    'CONFLUENCE_BASE_URL = "https://confluence.internal.example.com/confluence"' \
    'CONFLUENCE_USERNAME = "confluence-svc"' \
    'BITBUCKET_BASE_URL = "https://bitbucket.internal.example.com/bitbucket"' \
    'BITBUCKET_PROJECT_KEY = "PRJ"' \
    '# END atlassian-mcp managed block'; do
    assert_contains "$dir/project/.codex/config.toml" "$line"
  done
  # Optional values that were not supplied leave no line behind.
  for line in JIRA_CA_FILE CONFLUENCE_CA_FILE BITBUCKET_USER_SLUG BITBUCKET_CA_FILE; do
    assert_not_contains "$dir/project/.codex/config.toml" "$line"
  done
}

test_jira_version_and_access_token_config() {
  local old_default_access_token="${JIRA_ACCESS_TOKEN-}"
  export JIRA_ACCESS_TOKEN='fixture-jira-access-token'
  export JIRA_ACCESS_TOKEN_FIXTURE='fixture-jira-access-token'

  run_installer jira-10-7-claude \
    --binary "$REPO_ROOT/go.mod" \
    --agents claude \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    --jira-api-version 10.7
  local claude_dir="$TMP_ROOT/jira-10-7-claude"
  assert_contains "$claude_dir/install/atlassian-mcp-run" "export JIRA_API_VERSION='10.7'"
  assert_contains "$claude_dir/install/atlassian-mcp-run" 'unset JIRA_BASE_URL JIRA_CA_FILE JIRA_API_VERSION JIRA_ACCESS_TOKEN JIRA_PAT JIRA_USERNAME JIRA_PASSWORD'
  assert_contains "$claude_dir/install/atlassian-mcp-run" "jira_access_token_value=\"\${JIRA_ACCESS_TOKEN:-}\""
  assert_contains "$claude_dir/install/atlassian-mcp-run" "export JIRA_ACCESS_TOKEN=\"\$jira_access_token_value\""
  assert_not_contains "$claude_dir/install/atlassian-mcp-run" 'export JIRA_USERNAME='
  assert_not_contains "$claude_dir/install/atlassian-mcp-run" 'export JIRA_PASSWORD='
  assert_contains "$claude_dir/project/.mcp.json" 'atlassian-mcp-run'

  run_installer jira-10-7-codex \
    --binary "$REPO_ROOT/go.mod" \
    --agents codex \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    --jira-api-version 10.7 \
    --jira-access-token-env JIRA_ACCESS_TOKEN_FIXTURE
  local codex_config="$TMP_ROOT/jira-10-7-codex/project/.codex/config.toml"
  assert_contains "$codex_config" 'JIRA_API_VERSION = "10.7"'
  assert_contains "$codex_config" 'JIRA_ACCESS_TOKEN = "fixture-jira-access-token"'
  assert_not_contains "$codex_config" 'JIRA_USERNAME'
  assert_not_contains "$codex_config" 'JIRA_PASSWORD'

  if [[ -n "$old_default_access_token" ]]; then
    export JIRA_ACCESS_TOKEN="$old_default_access_token"
  else
    unset JIRA_ACCESS_TOKEN
  fi
  unset JIRA_ACCESS_TOKEN_FIXTURE
}

test_jira_version_and_access_token_validation() {
  run_installer_expect_failure jira-invalid-version \
    --binary "$REPO_ROOT/go.mod" \
    --agents none \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    --jira-api-version 10.8
  assert_contains "$TMP_ROOT/jira-invalid-version/output" '--jira-api-version must be legacy or 10.7'

  unset JIRA_ACCESS_TOKEN_MISSING || true
  run_installer_expect_failure jira-missing-access-token \
    --binary "$REPO_ROOT/go.mod" \
    --agents none \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    --jira-api-version 10.7 \
    --jira-access-token-env JIRA_ACCESS_TOKEN_MISSING
  assert_contains "$TMP_ROOT/jira-missing-access-token/output" 'JIRA_ACCESS_TOKEN_MISSING'

  export JIRA_ACCESS_TOKEN_FIXTURE='fixture-jira-access-token'
  export JIRA_PASSWORD_FIXTURE='fixture-jira-password'
  run_installer_expect_failure jira-10-7-legacy-username \
    --binary "$REPO_ROOT/go.mod" \
    --agents none \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    --jira-api-version 10.7 \
    --jira-access-token-env JIRA_ACCESS_TOKEN_FIXTURE \
    --jira-username jira-svc \
    --jira-password-env JIRA_PASSWORD_FIXTURE
  assert_contains "$TMP_ROOT/jira-10-7-legacy-username/output" '--jira-username'
  unset JIRA_ACCESS_TOKEN_FIXTURE JIRA_PASSWORD_FIXTURE
}

test_jira_access_token_rejects_whitespace_in_install_and_dry_run() {
  local token_env=JIRA_ACCESS_TOKEN_WHITESPACE
  local failures=0
  export "$token_env=   "

  for case_name in jira-whitespace-token jira-whitespace-token-dry-run; do
    local -a args=(
      --binary "$REPO_ROOT/go.mod"
      --agents none
      --enable-jira
      --jira-base-url https://jira.internal.example.com/jira
      --jira-api-version 10.7
      --jira-access-token-env "$token_env"
    )
    [[ "$case_name" == *dry-run ]] && args+=(--dry-run)
    mkdir -p "$TMP_ROOT/$case_name"
    if RUN_INSTALLER_INTERACTIVE=no run_installer "$case_name" "${args[@]}" >"$TMP_ROOT/$case_name/output" 2>&1; then
      echo "expected whitespace-only Jira access token to be rejected: $case_name" >&2
      failures=$((failures + 1))
    else
      assert_contains "$TMP_ROOT/$case_name/output" "$token_env is required"
    fi
  done

  unset "$token_env"
  (( failures == 0 )) || fail "whitespace-only Jira access token was accepted in $failures case(s)"
}

test_jira_interactive_10_7_defers_access_token_resolution_for_claude() {
  local token_env=JIRA_ACCESS_TOKEN_INTERACTIVE
  local failures=0
  unset "$token_env" || true

  local codex_case=jira-noninteractive-codex-no-token
  local -a codex_args=(
    --binary "$REPO_ROOT/go.mod"
    --agents codex
    --enable-jira
    --jira-base-url https://jira.internal.example.com/jira
    --jira-api-version 10.7
    --jira-access-token-env "$token_env"
  )
  mkdir -p "$TMP_ROOT/$codex_case"
  if RUN_INSTALLER_INTERACTIVE=no run_installer "$codex_case" "${codex_args[@]}" >"$TMP_ROOT/$codex_case/output" 2>&1; then
    echo "non-interactive Codex install unexpectedly accepted a missing access token" >&2
    failures=$((failures + 1))
  else
    assert_contains "$TMP_ROOT/$codex_case/output" "$token_env is required"
  fi

  for case_name in jira-interactive-no-token jira-interactive-no-token-dry-run; do
    local -a args=(
      --binary "$REPO_ROOT/go.mod"
      --agents claude
      --enable-jira
      --jira-base-url https://jira.internal.example.com/jira
      --jira-api-version 10.7
      --jira-access-token-env "$token_env"
    )
    [[ "$case_name" == *dry-run ]] && args+=(--dry-run)
    mkdir -p "$TMP_ROOT/$case_name"
    if RUN_INSTALLER_INTERACTIVE=yes run_installer "$case_name" "${args[@]}" >"$TMP_ROOT/$case_name/output" 2>&1; then
      if [[ "$case_name" != *dry-run ]]; then
        local wrapper="$TMP_ROOT/$case_name/install/atlassian-mcp-run"
        assert_contains "$wrapper" "jira_access_token_value=\"\${${token_env}:-}\""
        assert_contains "$wrapper" "JIRA access token environment variable $token_env is not set"
      else
        [[ ! -e "$TMP_ROOT/$case_name/install/atlassian-mcp" ]] || fail "interactive dry-run installed a binary"
      fi
    else
      echo "interactive non-Codex 10.7 install unexpectedly required an access token: $case_name" >&2
      failures=$((failures + 1))
    fi
  done

  (( failures == 0 )) || fail "interactive non-Codex Jira 10.7 validation failed in $failures case(s)"
}

test_service_base_urls_reject_embedded_credentials() {
  local jira="$TMP_ROOT/jira-credential-url"
  mkdir -p "$jira/home" "$jira/install" "$jira/project"
  make_fakes "$jira/bin"
  if FAKE_LOG="$jira/commands.log" HOME="$jira/home" PATH="$jira/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$jira/install" \
      --project-dir "$jira/project" \
      --scope project \
      --agents none \
      --enable-jira \
      --jira-base-url https://user:pass@jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-jira-credential.out" 2>&1; then
    fail "credential Jira URL unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-jira-credential.out" "must not include embedded credentials"

  local bitbucket="$TMP_ROOT/bitbucket-credential-url"
  mkdir -p "$bitbucket/home" "$bitbucket/install" "$bitbucket/project"
  make_fakes "$bitbucket/bin"
  export BITBUCKET_TOKEN_FOR_URL_TEST='token-value'
  if FAKE_LOG="$bitbucket/commands.log" HOME="$bitbucket/home" PATH="$bitbucket/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$bitbucket/install" \
      --project-dir "$bitbucket/project" \
      --scope project \
      --agents none \
      --enable-bitbucket \
      --bitbucket-base-url https://user:pass@bitbucket.internal.example.com/bitbucket \
      --bitbucket-project-key PRJ \
      --bitbucket-token-env BITBUCKET_TOKEN_FOR_URL_TEST \
      --non-interactive >"$TMP_ROOT/installer-bitbucket-credential.out" 2>&1; then
    fail "credential Bitbucket URL unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-bitbucket-credential.out" "must not include embedded credentials"
}

test_non_interactive_bitbucket_requires_token_env_value() {
  local dir="$TMP_ROOT/missing-token"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  unset UNSET_BITBUCKET_TOKEN
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents none \
      --enable-bitbucket \
      --bitbucket-base-url https://bitbucket.internal.example.com/bitbucket \
      --bitbucket-project-key PRJ \
      --bitbucket-token-env UNSET_BITBUCKET_TOKEN \
      --non-interactive >"$TMP_ROOT/installer-missing-token.out" 2>&1; then
    fail "missing non-interactive Bitbucket token env unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-missing-token.out" "UNSET_BITBUCKET_TOKEN is required"
}

test_jira_and_confluence_username_require_module_and_password_env() {
  local no_jira="$TMP_ROOT/jira-username-without-enable"
  mkdir -p "$no_jira/home" "$no_jira/install" "$no_jira/project"
  make_fakes "$no_jira/bin"
  export BITBUCKET_SECRET_ENV='token'
  if FAKE_LOG="$no_jira/commands.log" HOME="$no_jira/home" PATH="$no_jira/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$no_jira/install" \
      --project-dir "$no_jira/project" \
      --scope project \
      --agents none \
      --enable-bitbucket \
      --bitbucket-base-url https://bitbucket.internal.example.com/bitbucket \
      --bitbucket-project-key PRJ \
      --bitbucket-token-env BITBUCKET_SECRET_ENV \
      --jira-username jira-svc \
      --non-interactive >"$TMP_ROOT/installer-jira-username-no-enable.out" 2>&1; then
    fail "--jira-username without --enable-jira unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-jira-username-no-enable.out" "--jira-username requires --enable-jira"

  local missing_jira="$TMP_ROOT/jira-username-missing-password"
  mkdir -p "$missing_jira/home" "$missing_jira/install" "$missing_jira/project"
  make_fakes "$missing_jira/bin"
  unset UNSET_JIRA_PASSWORD
  if FAKE_LOG="$missing_jira/commands.log" HOME="$missing_jira/home" PATH="$missing_jira/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$missing_jira/install" \
      --project-dir "$missing_jira/project" \
      --scope project \
      --agents none \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --jira-username jira-svc \
      --jira-password-env UNSET_JIRA_PASSWORD \
      --non-interactive >"$TMP_ROOT/installer-jira-missing-password.out" 2>&1; then
    fail "missing Jira password env was not rejected"
  fi
  assert_contains "$TMP_ROOT/installer-jira-missing-password.out" "UNSET_JIRA_PASSWORD is required"

  local no_confluence="$TMP_ROOT/confluence-username-without-enable"
  mkdir -p "$no_confluence/home" "$no_confluence/install" "$no_confluence/project"
  make_fakes "$no_confluence/bin"
  if FAKE_LOG="$no_confluence/commands.log" HOME="$no_confluence/home" PATH="$no_confluence/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$no_confluence/install" \
      --project-dir "$no_confluence/project" \
      --scope project \
      --agents none \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --confluence-username confluence-svc \
      --non-interactive >"$TMP_ROOT/installer-confluence-username-no-enable.out" 2>&1; then
    fail "--confluence-username without --enable-confluence unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-confluence-username-no-enable.out" "--confluence-username requires --enable-confluence"

  local missing_confluence="$TMP_ROOT/confluence-username-missing-password"
  mkdir -p "$missing_confluence/home" "$missing_confluence/install" "$missing_confluence/project"
  make_fakes "$missing_confluence/bin"
  unset UNSET_CONFLUENCE_PASSWORD
  if FAKE_LOG="$missing_confluence/commands.log" HOME="$missing_confluence/home" PATH="$missing_confluence/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$missing_confluence/install" \
      --project-dir "$missing_confluence/project" \
      --scope project \
      --agents none \
      --enable-confluence \
      --confluence-base-url https://confluence.internal.example.com/confluence \
      --confluence-username confluence-svc \
      --confluence-password-env UNSET_CONFLUENCE_PASSWORD \
      --non-interactive >"$TMP_ROOT/installer-confluence-missing-password.out" 2>&1; then
    fail "missing Confluence password env was not rejected"
  fi
  assert_contains "$TMP_ROOT/installer-confluence-missing-password.out" "UNSET_CONFLUENCE_PASSWORD is required"
}

test_confluence_wrapper_clears_stale_fixed_env_and_preserves_password_alias() {
  local disabled="$TMP_ROOT/confluence-disabled-wrapper"
  mkdir -p "$disabled/home" "$disabled/install" "$disabled/project" "$disabled/bin"
  make_fakes "$disabled/bin"
  local disabled_binary="$disabled/fake-atlassian-mcp"
  cat >"$disabled_binary" <<'FAKE_BINARY'
#!/usr/bin/env bash
for name in CONFLUENCE_BASE_URL CONFLUENCE_CA_FILE CONFLUENCE_USERNAME CONFLUENCE_PASSWORD; do
  if [[ -n "${!name:-}" ]]; then
    printf '%s=%s\n' "$name" "${!name}"
  fi
done
FAKE_BINARY
  chmod +x "$disabled_binary"
  FAKE_LOG="$disabled/commands.log" HOME="$disabled/home" PATH="$disabled/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$disabled_binary" \
      --install-dir "$disabled/install" \
      --project-dir "$disabled/project" \
      --scope project \
      --agents none \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive
  local disabled_output
  disabled_output="$(CONFLUENCE_BASE_URL=stale CONFLUENCE_CA_FILE=stale-ca CONFLUENCE_USERNAME=stale-user CONFLUENCE_PASSWORD=stale-password "$disabled/install/atlassian-mcp-run")"
  [[ -z "$disabled_output" ]] || fail "disabled Confluence wrapper leaked stale env: $disabled_output"

  local alias_case="$TMP_ROOT/confluence-password-alias-wrapper"
  mkdir -p "$alias_case/home" "$alias_case/install" "$alias_case/project" "$alias_case/bin"
  make_fakes "$alias_case/bin"
  local alias_binary="$alias_case/fake-atlassian-mcp"
  cp "$disabled_binary" "$alias_binary"
  FAKE_LOG="$alias_case/commands.log" HOME="$alias_case/home" PATH="$alias_case/bin:/usr/bin:/bin" CONFLUENCE_PASSWORD=alias-secret \
    bash "$INSTALLER" \
      --binary "$alias_binary" \
      --install-dir "$alias_case/install" \
      --project-dir "$alias_case/project" \
      --scope project \
      --agents none \
      --enable-confluence \
      --confluence-base-url https://confluence.internal.example.com/confluence \
      --confluence-username confluence-svc \
      --confluence-password-env CONFLUENCE_PASSWORD \
      --non-interactive
  local alias_output
  alias_output="$(CONFLUENCE_PASSWORD=alias-secret "$alias_case/install/atlassian-mcp-run")"
  [[ "$alias_output" == *"CONFLUENCE_USERNAME=confluence-svc"* ]] || fail "Confluence username missing with password alias: $alias_output"
  [[ "$alias_output" == *"CONFLUENCE_PASSWORD=alias-secret"* ]] || fail "Confluence password alias was unset before use: $alias_output"
}

test_agent_config_escapes_wrapper_path_for_toml_and_json() {
  local dir="$TMP_ROOT/config-escaping"
  local install_dir="$dir/install \"quote\" \\slash"
  mkdir -p "$dir/home" "$install_dir" "$dir/project"
  make_fakes "$dir/bin"
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$install_dir" \
      --project-dir "$dir/project" \
      --scope project \
      --agents both \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-config-escaping.out" 2>&1
  assert_contains "$dir/project/.codex/config.toml" 'install \"quote\" \\slash/atlassian-mcp"'
  assert_contains "$dir/project/.mcp.json" 'install \"quote\" \\slash/atlassian-mcp-run'
}

test_piped_installer_without_agents_fails_without_terminal() {
  local dir="$TMP_ROOT/piped-installer"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  if { cat "$INSTALLER"; printf '\ncodex\n'; } | FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash -s -- \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira >"$TMP_ROOT/installer-piped.out" 2>&1; then
    fail "piped installer unexpectedly consumed stdin as the agent choice"
  fi
  assert_contains "$TMP_ROOT/installer-piped.out" "--agents requires a terminal"
  [[ ! -e "$dir/project/.codex/config.toml" ]] || fail "piped installer wrote codex config without terminal agent choice"
}

test_claude_cli_registers_scope_local_and_user() {
  local scope
  for scope in user local; do
    local dir="$TMP_ROOT/claude-cli-$scope"
    mkdir -p "$dir/home" "$dir/install" "$dir/project"
    make_fakes "$dir/bin"
    FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
      bash "$INSTALLER" \
        --binary "$REPO_ROOT/go.mod" \
        --install-dir "$dir/install" \
        --project-dir "$dir/project" \
        --scope "$scope" \
        --agents claude \
        --enable-jira \
        --jira-base-url https://jira.internal.example.com/jira \
        --non-interactive
    assert_contains "$dir/commands.log" "claude mcp add atlassian --scope $scope --"
    assert_contains "$dir/commands.log" "claude mcp get atlassian --scope $scope"
    [[ ! -e "$dir/home/.claude/settings.json" ]] || fail "installer wrote a Claude settings file for --scope $scope instead of using claude mcp add"
    [[ ! -e "$dir/project/.mcp.json" ]] || fail "installer wrote .mcp.json for --scope $scope instead of using claude mcp add"
  done
}

test_claude_cli_missing_binary_errors_clearly() {
  local dir="$TMP_ROOT/claude-cli-missing"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  rm -f "$dir/bin/claude"
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope user \
      --agents claude \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-claude-missing.out" 2>&1; then
    fail "installer unexpectedly succeeded without claude CLI"
  fi
  assert_contains "$TMP_ROOT/installer-claude-missing.out" "claude CLI is required"
}

test_rerun_is_idempotent_and_config_failure_rolls_back() {
  run_installer idem \
    --binary "$REPO_ROOT/go.mod" \
    --agents codex \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira
  run_installer idem \
    --binary "$REPO_ROOT/go.mod" \
    --agents codex \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira
  assert_count "$TMP_ROOT/idem/project/.codex/config.toml" "atlassian-mcp managed block" 2
  assert_count "$TMP_ROOT/idem/project/.codex/config.toml" "command =" 1

  local dir="$TMP_ROOT/rollback"
  mkdir -p "$dir/home" "$dir/install" "$dir/project/.codex"
  make_fakes "$dir/bin"
  printf 'original config\n' >"$dir/project/.codex/config.toml"
  mkdir -p "$dir/project/.mcp.json"
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents both \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-rollback.out" 2>&1; then
    fail "config failure unexpectedly succeeded"
  fi
  assert_contains "$dir/project/.codex/config.toml" "original config"
}

test_dry_run_validates_without_side_effects() {
  run_installer dry-run \
    --agents both \
    --dry-run \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira
  [[ ! -e "$TMP_ROOT/dry-run/install/atlassian-mcp" ]] || fail "dry-run installed binary"
  [[ ! -e "$TMP_ROOT/dry-run/project/.codex/config.toml" ]] || fail "dry-run wrote codex config"
}

test_agent_selection_contract() {
  local valid
  # Selections that do not require jq run on every host.
  for valid in both none claude codex claude,codex; do
    local dir="$TMP_ROOT/sel-valid-$valid"
    mkdir -p "$dir/home" "$dir/install" "$dir/project"
    make_fakes "$dir/bin"
    FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
      bash "$INSTALLER" \
        --binary "$REPO_ROOT/go.mod" \
        --install-dir "$dir/install" \
        --project-dir "$dir/project" \
        --scope project \
        --agents "$valid" \
        --enable-jira \
        --jira-base-url https://jira.internal.example.com/jira \
        --non-interactive >"$TMP_ROOT/installer-sel-valid.out" 2>&1 ||
      fail "--agents $valid unexpectedly failed: $(cat "$TMP_ROOT/installer-sel-valid.out")"
  done

  # both remains Claude + Codex only and never selects Cursor or Kiro.
  local both_dir="$TMP_ROOT/sel-valid-both"
  assert_file "$both_dir/project/.codex/config.toml"
  assert_file "$both_dir/project/.mcp.json"
  [[ ! -e "$both_dir/project/.cursor" ]] || fail "both created Cursor config"
  [[ ! -e "$both_dir/project/.kiro" ]] || fail "both created Kiro config"

  # claude,codex selects Claude and Codex but not Cursor or Kiro.
  local cc_dir="$TMP_ROOT/sel-valid-claude,codex"
  assert_file "$cc_dir/project/.codex/config.toml"
  assert_file "$cc_dir/project/.mcp.json"
  [[ ! -e "$cc_dir/project/.cursor" ]] || fail "claude,codex created Cursor config"

  # none registers no agent config.
  local none_dir="$TMP_ROOT/sel-valid-none"
  [[ ! -e "$none_dir/project/.codex/config.toml" ]] || fail "none created Codex config"
  [[ ! -e "$none_dir/project/.mcp.json" ]] || fail "none created Claude config"

  # Selections that include Cursor/Kiro require jq; skip them when jq is unavailable.
  if require_jq "cursor/kiro selection cases"; then
    for valid in cursor kiro cursor,kiro claude,cursor claude,codex,cursor,kiro all cursor,cursor; do
      local dir="$TMP_ROOT/sel-valid-$valid"
      mkdir -p "$dir/home" "$dir/install" "$dir/project"
      make_fakes "$dir/bin"
      cp "$JQ_BIN" "$dir/bin/jq"
      chmod +x "$dir/bin/jq"
      FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
        bash "$INSTALLER" \
          --binary "$REPO_ROOT/go.mod" \
          --install-dir "$dir/install" \
          --project-dir "$dir/project" \
          --scope project \
          --agents "$valid" \
          --enable-jira \
          --jira-base-url https://jira.internal.example.com/jira \
          --non-interactive >"$TMP_ROOT/installer-sel-valid.out" 2>&1 ||
        fail "--agents $valid unexpectedly failed: $(cat "$TMP_ROOT/installer-sel-valid.out")"
    done
    # all selects all four agents.
    local all_dir="$TMP_ROOT/sel-valid-all"
    assert_file "$all_dir/project/.codex/config.toml"
    assert_file "$all_dir/project/.mcp.json"
    assert_file "$all_dir/project/.cursor/mcp.json"
    assert_file "$all_dir/project/.kiro/settings/mcp.json"

    # claude,cursor selects Claude and Cursor but not Codex.
    local mixed_dir="$TMP_ROOT/sel-valid-claude,cursor"
    assert_file "$mixed_dir/project/.mcp.json"
    assert_file "$mixed_dir/project/.cursor/mcp.json"
    [[ ! -e "$mixed_dir/project/.codex/config.toml" ]] || fail "claude,cursor created Codex config"

    # cursor,cursor deduplicates to a single Cursor registration.
    local dup_dir="$TMP_ROOT/sel-valid-cursor,cursor"
    assert_file "$dup_dir/project/.cursor/mcp.json"
    assert_count "$dup_dir/project/.cursor/mcp.json" '"atlassian":' 1
  fi

  local invalid
  for invalid in "invalid none" "cursor all" "cursor both" "kiro cursor" ""; do
    local dir="$TMP_ROOT/sel-invalid-${invalid:-empty}"
    mkdir -p "$dir/home" "$dir/install" "$dir/project"
    make_fakes "$dir/bin"
    if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
      bash "$INSTALLER" \
        --binary "$REPO_ROOT/go.mod" \
        --install-dir "$dir/install" \
        --project-dir "$dir/project" \
        --scope project \
        --agents "$invalid" \
        --enable-jira \
        --jira-base-url https://jira.internal.example.com/jira \
        --non-interactive >"$TMP_ROOT/installer-sel-invalid.out" 2>&1; then
      fail "--agents '$invalid' unexpectedly succeeded"
    fi
    [[ ! -e "$dir/install/atlassian-mcp" ]] || fail "--agents '$invalid' installed before validation"
    [[ ! -e "$dir/project/.codex/config.toml" ]] || fail "--agents '$invalid' wrote config before validation"
  done
  if FAKE_LOG="$TMP_ROOT/sel-msg/commands.log" HOME="$TMP_ROOT" PATH="/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$TMP_ROOT/sel-msg" \
      --project-dir "$TMP_ROOT/sel-msg" \
      --scope project \
      --agents invalid \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-sel-msg.out" 2>&1; then
    fail "--agents invalid unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-sel-msg.out" "must be one of: claude, codex, cursor, kiro"

  require_jq "omp selection cases" || return 0
  for valid in omp omp,cursor,omp; do
    run_installer "sel-omp-$valid" \
      --binary "$REPO_ROOT/go.mod" \
      --agents "$valid" \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira >"$TMP_ROOT/installer-sel-omp.out" 2>&1 ||
      fail "--agents $valid unexpectedly failed: $(cat "$TMP_ROOT/installer-sel-omp.out")"
  done

  local omp_dir="$TMP_ROOT/sel-omp-omp/project"
  assert_file "$omp_dir/.omp/mcp.json"
  local other
  for other in .codex .mcp.json .cursor .kiro; do
    [[ ! -e "$omp_dir/$other" ]] || fail "omp alone created $other"
  done
  local omp_list_dir="$TMP_ROOT/sel-omp-omp,cursor,omp/project"
  assert_count "$omp_list_dir/.omp/mcp.json" '"atlassian":' 1
  assert_file "$omp_list_dir/.cursor/mcp.json"
  assert_file "$TMP_ROOT/sel-valid-all/project/.omp/mcp.json"
  [[ ! -e "$both_dir/project/.omp" ]] || fail "both created OMP config"
  [[ ! -e "$none_dir/project/.omp" ]] || fail "none created OMP config"

  for invalid in omp,all all,omp omp,both omp,none; do
    if run_installer "sel-omp-invalid-$invalid" \
      --binary "$REPO_ROOT/go.mod" \
      --agents "$invalid" \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira >"$TMP_ROOT/installer-sel-omp.out" 2>&1; then
      fail "--agents '$invalid' unexpectedly succeeded"
    fi
    assert_contains "$TMP_ROOT/installer-sel-omp.out" "cannot be combined"
    [[ ! -e "$TMP_ROOT/sel-omp-invalid-$invalid/install/atlassian-mcp" ]] || fail "--agents '$invalid' installed before validation"
  done

  grep -E 'must be one of: .*omp' "$TMP_ROOT/installer-sel-msg.out" >/dev/null || fail "invalid agent message does not offer omp"
  bash "$INSTALLER" --help | grep -E -- '--agents .*omp' >/dev/null || fail "--help does not offer omp for --agents"
}

# Runs one OMP-capable install in the named case directory; later arguments override defaults.
run_omp_install() {
  local name="$1"
  shift
  run_installer "$name" \
    --binary "$REPO_ROOT/go.mod" \
    --enable-jira \
    --jira-base-url https://jira.internal.example.com/jira \
    "$@" >"$TMP_ROOT/$name.out" 2>&1
}

test_omp_scope_and_entry() {
  require_jq "omp scope and entry" || return 0
  local scope
  for scope in user local project; do
    local name="omp-scope-$scope"
    local dir="$TMP_ROOT/$name"
    OMP_PROFILE=work PI_PROFILE=other \
    PI_CODING_AGENT_DIR="$dir/alt-agent" PI_CONFIG_DIR="$dir/alt-config" \
    JIRA_SECRET_ENV=super-secret-password BITBUCKET_SECRET_ENV=super-secret-token \
      run_omp_install "$name" \
      --scope "$scope" \
      --agents omp \
      --jira-username jira-svc \
      --jira-password-env JIRA_SECRET_ENV \
      --enable-bitbucket \
      --bitbucket-base-url https://bitbucket.internal.example.com/bitbucket \
      --bitbucket-project-key PRJ \
      --bitbucket-token-env BITBUCKET_SECRET_ENV ||
      fail "omp --scope $scope unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"

    local cfg other_root
    if [[ "$scope" == user ]]; then
      cfg="$dir/home/.omp/agent/mcp.json"
      other_root="$dir/project/.omp"
    else
      cfg="$dir/project/.omp/mcp.json"
      other_root="$dir/home/.omp"
    fi
    assert_file "$cfg"
    [[ ! -e "$other_root" ]] || fail "omp --scope $scope also wrote $other_root"
    [[ "$(find "$dir/home" "$dir/project" -type f -path '*/.omp/*')" == "$cfg" ]] || fail "omp --scope $scope wrote more than $cfg"
    [[ ! -e "$dir/alt-agent" && ! -e "$dir/alt-config" ]] || fail "omp --scope $scope followed a directory override"
    # shellcheck disable=SC2016 # $command is a jq variable, not a shell expansion.
    "$JQ_BIN" -e --arg command "$dir/install/atlassian-mcp-run" \
      '.mcpServers.atlassian == {type: "stdio", command: $command, args: []}' "$cfg" >/dev/null ||
      fail "omp --scope $scope entry is not the stdio wrapper entry: $(cat "$cfg")"
    assert_not_contains "$cfg" "super-secret-password"
    assert_not_contains "$cfg" "super-secret-token"
  done

  # Relative directories resolve against the shell directory, for Cursor too.
  local agent
  for agent in omp cursor; do
    local rel_name="relative-$agent"
    local shell_dir="$TMP_ROOT/$rel_name/shell"
    mkdir -p "$shell_dir"
    ( cd "$shell_dir" && run_omp_install "$rel_name" --agents "$agent" --install-dir rel-install --project-dir . ) ||
      fail "relative $agent install failed: $(cat "$TMP_ROOT/$rel_name.out")"
    assert_file "$shell_dir/rel-install/atlassian-mcp"
    assert_file "$shell_dir/rel-install/atlassian-mcp-run"
    # shellcheck disable=SC2016 # $command is a jq variable, not a shell expansion.
    "$JQ_BIN" -e --arg command "$shell_dir/rel-install/atlassian-mcp-run" \
      '.mcpServers.atlassian == {type: "stdio", command: $command, args: []}' "$shell_dir/.$agent/mcp.json" >/dev/null ||
      fail "relative $agent entry does not name the installed wrapper: $(cat "$shell_dir/.$agent/mcp.json")"
  done
}

test_omp_merge_and_replace() {
  require_jq "omp merge and replace" || return 0
  local name="omp-merge"
  local dir="$TMP_ROOT/$name"
  local cfg="$dir/project/.omp/mcp.json"
  mkdir -p "$dir/project/.omp"
  cat >"$cfg" <<'JSON'
{
  "$schema": "https://example.invalid/mcp-schema.json",
  "enabledServers": ["other"],
  "disabledServers": ["muted"],
  "note": "Đặng Văn – café ✓",
  "mcpServers": {
    "other": { "command": "other-server", "args": ["--label", "tiếng Việt", "second", "2025-01-02T03:04:05.000+07:00"] }
  }
}
JSON
  cp "$cfg" "$dir/original.json"
  # Everything except the atlassian entry must stay equal to the seeded document.
  assert_unrelated_preserved() {
    # shellcheck disable=SC2016 # $original is a jq variable, not a shell expansion.
    "$JQ_BIN" -e --slurpfile original "$dir/original.json" 'del(.mcpServers.atlassian) == $original[0]' "$cfg" >/dev/null ||
      fail "omp $1 changed unrelated values: $(cat "$cfg")"
  }

  run_omp_install "$name" --agents omp || fail "omp insert unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
  assert_unrelated_preserved insert
  assert_contains "$cfg" '"2025-01-02T03:04:05.000+07:00"'
  cp "$cfg" "$dir/inserted.json"

  # A command that differs only by letter case is a conflict.
  "$JQ_BIN" '.mcpServers.atlassian.command |= ascii_upcase' "$dir/inserted.json" >"$cfg"
  cp "$cfg" "$dir/conflict.json"
  if run_omp_install "$name" --agents omp; then
    fail "omp conflict without --replace unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/$name.out" "use --replace"
  cmp -s "$cfg" "$dir/conflict.json" || fail "refused omp conflict changed the file"

  run_omp_install "$name" --agents omp --replace || fail "omp replace unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
  assert_unrelated_preserved replace
  assert_contains "$cfg" '"2025-01-02T03:04:05.000+07:00"'
  # shellcheck disable=SC2016 # $inserted is a jq variable, not a shell expansion.
  "$JQ_BIN" -e --slurpfile inserted "$dir/inserted.json" '.mcpServers.atlassian == $inserted[0].mcpServers.atlassian' "$cfg" >/dev/null ||
    fail "omp replace did not restore the wrapper entry"

  # The same entry with another key order and layout is a no-op.
  "$JQ_BIN" -c '.mcpServers.atlassian |= {args, command, type}' "$dir/inserted.json" >"$cfg"
  cp "$cfg" "$dir/reordered.json"
  run_omp_install "$name" --agents omp || fail "omp identical reinstall unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
  cmp -s "$cfg" "$dir/reordered.json" || fail "identical omp entry was rewritten"

  # JSON keys are case-sensitive here: differently cased names are other data and survive.
  name="omp-merge-case"
  cfg="$TMP_ROOT/$name/project/.omp/mcp.json"
  mkdir -p "${cfg%/*}"
  printf '%s\n' '{"McpServers": {"keep": {}}, "mcpServers": {"Atlassian": {"command": "mine", "args": []}}}' >"$cfg"
  run_omp_install "$name" --agents omp || fail "omp with case-variant keys unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
  "$JQ_BIN" -e '.McpServers == {keep: {}} and .mcpServers.Atlassian == {command: "mine", args: []}
    and .mcpServers.atlassian.type == "stdio" and (.mcpServers | keys | length) == 2' "$cfg" >/dev/null ||
    fail "omp did not keep the case-variant keys: $(cat "$cfg")"
}

test_omp_disabled_warning() {
  require_jq "omp disabled warning" || return 0
  local scope name dir user_cfg
  for scope in user local project; do
    name="omp-warn-$scope"
    dir="$TMP_ROOT/$name"
    user_cfg="$dir/home/.omp/agent/mcp.json"
    mkdir -p "$dir/home/.omp/agent"
    printf '{"disabledServers": ["other", "atlassian"]}\n' >"$user_cfg"
    cp "$user_cfg" "$dir/seed.json"
    local attempt
    for attempt in first repeat; do
      run_omp_install "$name" --scope "$scope" --agents omp ||
        fail "omp --scope $scope $attempt install unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
      assert_contains "$TMP_ROOT/$name.out" "/mcp enable atlassian"
      "$JQ_BIN" -e '.disabledServers == ["other", "atlassian"]' "$user_cfg" >/dev/null || fail "omp --scope $scope changed disabledServers"
      [[ "$scope" == user ]] || cmp -s "$user_cfg" "$dir/seed.json" || fail "omp --scope $scope changed the user OMP file"
    done
  done

  local variant
  for variant in missing omitted other-only scalar boolean malformed multi-document project-only not-a-number invalid-utf8; do
    name="omp-warn-silent-$variant"
    dir="$TMP_ROOT/$name"
    user_cfg="$dir/home/.omp/agent/mcp.json"
    mkdir -p "$dir/home/.omp/agent" "$dir/project/.omp"
    case "$variant" in
      omitted) printf '{}' >"$user_cfg" ;;
      other-only) printf '{"disabledServers": ["other"]}' >"$user_cfg" ;;
      scalar) printf '{"disabledServers": "atlassian"}' >"$user_cfg" ;;
      boolean) printf '{"disabledServers": [true]}' >"$user_cfg" ;;
      malformed) printf '{not json "atlassian"' >"$user_cfg" ;;
      multi-document) printf '{}{"disabledServers": ["atlassian"]}' >"$user_cfg" ;;
      project-only) printf '{"disabledServers": ["atlassian"]}' >"$dir/project/.omp/mcp.json" ;;
      # Both list atlassian but are refused as configuration, so the advisory read stays silent.
      not-a-number) printf '{"disabledServers": ["atlassian"], "note": NaN}' >"$user_cfg" ;;
      invalid-utf8) printf '{"disabledServers": ["atlassian"], "note": "caf\xe9"}' >"$user_cfg" ;;
    esac
    if [[ -e "$user_cfg" ]]; then cp "$user_cfg" "$dir/seed.json"; fi
    run_omp_install "$name" --agents omp || fail "omp with $variant user list unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
    assert_not_contains "$TMP_ROOT/$name.out" "/mcp enable"
    if [[ -e "$dir/seed.json" ]]; then
      cmp -s "$user_cfg" "$dir/seed.json" || fail "omp with $variant user list changed the user file"
    else
      [[ ! -e "$user_cfg" ]] || fail "omp project scope created the user OMP file"
    fi
  done

  # Only string elements name a server; a non-string neighbour does not hide the real one.
  name="omp-warn-mixed"
  dir="$TMP_ROOT/$name"
  user_cfg="$dir/home/.omp/agent/mcp.json"
  mkdir -p "$dir/home/.omp/agent"
  printf '{"disabledServers": [true, "atlassian"]}' >"$user_cfg"
  cp "$user_cfg" "$dir/seed.json"
  run_omp_install "$name" --agents omp || fail "omp with mixed user list unexpectedly failed: $(cat "$TMP_ROOT/$name.out")"
  assert_contains "$TMP_ROOT/$name.out" "/mcp enable atlassian"
  cmp -s "$user_cfg" "$dir/seed.json" || fail "omp with mixed user list changed the user file"

  name="omp-warn-bad-target"
  dir="$TMP_ROOT/$name"
  mkdir -p "$dir/home/.omp/agent"
  printf '{not json "atlassian"' >"$dir/home/.omp/agent/mcp.json"
  if run_omp_install "$name" --scope user --agents omp; then
    fail "malformed user OMP target unexpectedly succeeded"
  fi
  assert_not_contains "$TMP_ROOT/$name.out" "/mcp enable"
}

# Puts a `cat` or `cp` on the case PATH that fails only for the file named in the given variable.
# Permission bits cannot do this under Git Bash or for root.
fake_read_failure() {
  mkdir -p "$1"
  cat >"$1/cat" <<'FAKE_CAT'
#!/usr/bin/env bash
for arg in "$@"; do
  if [[ "$arg" == "${FAKE_READ_FAIL:-}" ]]; then
    echo "cat: $arg: Permission denied" >&2
    exit 1
  fi
done
exec /bin/cat "$@"
FAKE_CAT
  chmod +x "$1/cat"
}

fake_copy_failure() {
  mkdir -p "$1"
  # The failing copy leaves a truncated destination behind, as a full disk would.
  cat >"$1/cp" <<'FAKE_CP'
#!/usr/bin/env bash
if [[ "${1:-}" == "${FAKE_COPY_FAIL:-}" ]]; then
  printf 'partial' >"$2"
  echo "cp: $1: simulated copy failure" >&2
  exit 1
fi
exec /bin/cp "$@"
FAKE_CP
  chmod +x "$1/cp"
}

# Lists every home and project path with file checksums so writes, removals and residue all show.
snapshot_agent_configs() {
  (cd "$1" && find home project | LC_ALL=C sort && find home project -type f -exec sha256sum {} + | LC_ALL=C sort)
}

test_json_preflight_before_claude() {
  require_jq "json preflight before claude" || return 0
  local -a failures=()
  local row agents target variant scope
  local -a rows=()
  for target in cursor kiro omp; do
    for scope in user local; do
      rows+=("$target malformed $scope" "$target conflict $scope")
    done
    rows+=("$target root-array user" "$target servers-array local" "$target directory user")
    rows+=("$target multi-document local" "$target unreadable local" "$target unreadable user")
    # Extensions that permissive readers accept but JSON does not.
    rows+=("$target unquoted-key user" "$target single-quotes local" "$target trailing-comma user" "$target comment local")
    rows+=("$target nan user" "$target infinity local" "$target leading-zero user")
    rows+=("$target plus-sign local" "$target bare-fraction user" "$target trailing-dot local")
    # A Windows-1252 byte in an unrelated value.
    rows+=("$target invalid-utf8 user")
    # Encodings above U+10FFFF: a four-byte value and a five-byte form.
    rows+=("$target above-unicode user" "$target five-byte user")
    # A raw NUL byte after an otherwise valid document.
    rows+=("$target nul user")
  done

  for row in "${rows[@]}"; do
    read -r target variant scope <<<"$row"
    case "$target" in
      cursor) agents="claude,codex,cursor" ;;
      kiro) agents="claude,codex,cursor,kiro" ;;
      omp) agents="all" ;;
    esac
    local name="preflight-$target-$variant-$scope"
    local dir="$TMP_ROOT/$name"
    local root="$dir/project"
    [[ "$scope" != user ]] || root="$dir/home"
    local cfg
    case "$target" in
      cursor) cfg="$root/.cursor/mcp.json" ;;
      kiro) cfg="$root/.kiro/settings/mcp.json" ;;
      omp)
        cfg="$root/.omp/mcp.json"
        [[ "$scope" != user ]] || cfg="$root/.omp/agent/mcp.json"
        ;;
    esac
    mkdir -p "$dir/home" "$dir/project" "$root/.codex" "${cfg%/*}"
    printf 'original codex config\n' >"$root/.codex/config.toml"
    if [[ "$target" != cursor ]]; then
      mkdir -p "$root/.cursor"
      printf '{"mcpServers": {"keep": {"command": "keep-me"}}}\n' >"$root/.cursor/mcp.json"
    fi
    case "$variant" in
      malformed) printf '{not json' >"$cfg" ;;
      conflict) printf '{"mcpServers": {"atlassian": {"command": "somewhere-else", "args": []}}}\n' >"$cfg" ;;
      root-array) printf '[]' >"$cfg" ;;
      servers-array) printf '{"mcpServers": []}' >"$cfg" ;;
      directory) mkdir -p "$cfg" ;;
      unquoted-key) printf '{mcpServers: {}, "note": "keep"}' >"$cfg" ;;
      single-quotes) printf "{'mcpServers': {}, 'note': 'keep'}" >"$cfg" ;;
      trailing-comma) printf '{"mcpServers": {}, "note": "keep",}' >"$cfg" ;;
      comment) printf '{"mcpServers": {} /* keep */}' >"$cfg" ;;
      nan) printf '{"mcpServers": {}, "note": NaN}' >"$cfg" ;;
      infinity) printf '{"mcpServers": {}, "note": Infinity}' >"$cfg" ;;
      leading-zero) printf '{"mcpServers": {}, "note": 01}' >"$cfg" ;;
      plus-sign) printf '{"mcpServers": {}, "note": +1}' >"$cfg" ;;
      bare-fraction) printf '{"mcpServers": {}, "note": .5}' >"$cfg" ;;
      trailing-dot) printf '{"mcpServers": {}, "note": 1.}' >"$cfg" ;;
      nul) printf '{}\0' >"$cfg" ;;
      invalid-utf8) printf '{"mcpServers": {"keep": {"command": "keep-me", "args": ["caf\xe9"]}}}' >"$cfg" ;;
      above-unicode) printf '{"mcpServers": {}, "note": "\xf4\x90\x80\x80"}' >"$cfg" ;;
      five-byte) printf '{"mcpServers": {}, "note": "\xf8\x88\x80\x80\x80"}' >"$cfg" ;;
      # The conflict sits in the first document, hidden behind an empty second one.
      multi-document) printf '{"mcpServers": {"atlassian": {"command": "somewhere-else", "args": []}}}\n{}\n' >"$cfg" ;;
      unreadable)
        printf '{"mcpServers": {"keep": {"command": "keep-me"}}}\n' >"$cfg"
        fake_read_failure "$dir/bin"
        ;;
    esac
    local before unreadable=""
    before="$(snapshot_agent_configs "$dir")"
    [[ "$variant" != unreadable ]] || unreadable="$cfg"

    if FAKE_READ_FAIL="$unreadable" run_omp_install "$name" --scope "$scope" --agents "$agents"; then
      failures+=("$row: succeeded")
      grep -q '^claude ' "$dir/commands.log" 2>/dev/null && failures+=("$row: claude was called")
      [[ "$(snapshot_agent_configs "$dir")" == "$before" ]] || failures+=("$row: agent configs changed")
      continue
    fi
    grep -F -- ".$target" "$TMP_ROOT/$name.out" >/dev/null || failures+=("$row: error does not name the $target target")
    local reason=""
    case "$variant" in
      nan | infinity | leading-zero | plus-sign | bare-fraction | trailing-dot | nul) reason="is not valid JSON" ;;
      invalid-utf8 | above-unicode | five-byte) reason="is not valid UTF-8" ;;
    esac
    [[ -z "$reason" ]] || grep -F -- "$reason" "$TMP_ROOT/$name.out" >/dev/null || failures+=("$row: error does not say $reason")
    if grep -q '^claude ' "$dir/commands.log" 2>/dev/null; then
      failures+=("$row: claude was called")
    fi
    [[ "$(snapshot_agent_configs "$dir")" == "$before" ]] || failures+=("$row: agent configs changed")
  done

  # The preflight must still accept every valid JSON construct, saved with a BOM and CRLF.
  local accepted="$TMP_ROOT/preflight-accepted"
  local -a configs=("$accepted/project/.cursor/mcp.json" "$accepted/project/.kiro/settings/mcp.json" "$accepted/project/.omp/mcp.json")
  mkdir -p "$accepted/project/.cursor" "$accepted/project/.kiro/settings" "$accepted/project/.omp"
  cat >"$accepted/original.json" <<'JSON'
{
	"emptyObject": {}, "emptyArray": [],
	"nested": {"a": [{}, [], [[]], {"b": {"c": [1, {"d": null}]}}]},
	"escapes": "q\" b\\ s\/ \b\f\n\r\t \u0000 \u00e9 \u2713 \ud83d\ude00",
	"numbers": [0, -1, 10.5, 1e2, 1.5e+300, 2E-3, -1.25E-7, 12345678901234567890],
	"flags": [true, false, null],
	"lookalikes": {"NaN": ["NaN", "Infinity", "01", "+1", ".5", "1."], "+1": "a \" NaN , 01 \\", "after": "[.5] {1.} : Infinity"},
	"text": "Đặng café ✓",
	"replacement": "a�b",
	"mcpServers": {"other": {"command": "other-server"}}
}
JSON
  local config
  for config in "${configs[@]}"; do
    { printf '\xef\xbb\xbf'; sed 's/\r*$/\r/' "$accepted/original.json"; } >"$config"
  done
  if run_omp_install preflight-accepted --scope local --agents all; then
    for config in "${configs[@]}"; do
      # shellcheck disable=SC2016 # $original is a jq variable, not a shell expansion.
      "$JQ_BIN" -e --slurpfile original "$accepted/original.json" \
        '(.mcpServers | has("atlassian")) and del(.mcpServers.atlassian) == $original[0]' "$config" >/dev/null ||
        failures+=("accepted document: entry missing or unrelated values changed in $config")
    done
  else
    failures+=("accepted document: $(cat "$accepted.out")")
  fi

  # A two-byte character split across byte 4095, a read-buffer edge, is still valid UTF-8,
  # and so is U+10FFFF, the highest code point.
  local filler boundary="$TMP_ROOT/preflight-boundary/project/.omp/mcp.json"
  printf -v filler '%4088s' ''
  filler="${filler// /a}"
  mkdir -p "${boundary%/*}"
  printf '{"x":"%s\xc3\xa9","max":"\xf4\x8f\xbf\xbf"}' "$filler" >"$boundary"
  if run_omp_install preflight-boundary --scope local --agents omp; then
    LC_ALL=C grep -F -- "\"x\": \"$filler"$'\xc3\xa9"' "$boundary" >/dev/null ||
      failures+=("buffer-boundary character: text did not survive the merge")
    LC_ALL=C grep -F -- $'"max": "\xf4\x8f\xbf\xbf"' "$boundary" >/dev/null ||
      failures+=("highest code point: text did not survive the merge")
    grep -F '"atlassian"' "$boundary" >/dev/null || failures+=("buffer-boundary character: entry missing")
  else
    failures+=("buffer-boundary character: $(cat "$TMP_ROOT/preflight-boundary.out")")
  fi

  if [[ "${#failures[@]}" -gt 0 ]]; then
    printf '  %s\n' "${failures[@]}" >&2
    fail "json preflight: ${#failures[@]} violations across ${#rows[@]} rows"
  fi
}

test_cursor_config_paths_and_scope_mapping() {
  require_jq "cursor scope mapping" || return 0
  local scope
  for scope in user local project; do
    local dir="$TMP_ROOT/cursor-scope-$scope"
    mkdir -p "$dir/home" "$dir/install" "$dir/project"
    make_fakes "$dir/bin"
    cp "$JQ_BIN" "$dir/bin/jq"
    chmod +x "$dir/bin/jq"
    FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
      bash "$INSTALLER" \
        --binary "$REPO_ROOT/go.mod" \
        --install-dir "$dir/install" \
        --project-dir "$dir/project" \
        --scope "$scope" \
        --agents cursor \
        --enable-jira \
        --jira-base-url https://jira.internal.example.com/jira \
        --non-interactive >"$TMP_ROOT/installer-cursor-scope.out" 2>&1 ||
      fail "cursor --scope $scope unexpectedly failed: $(cat "$TMP_ROOT/installer-cursor-scope.out")"
    case "$scope" in
      user)
        assert_file "$dir/home/.cursor/mcp.json"
        [[ ! -e "$dir/project/.cursor" ]] || fail "cursor user scope wrote project config"
        ;;
      *)
        assert_file "$dir/project/.cursor/mcp.json"
        [[ ! -e "$dir/home/.cursor" ]] || fail "cursor --scope $scope wrote home config"
        ;;
    esac
  done
}

test_cursor_merge_preserves_existing_json() {
  require_jq "cursor merge preservation" || return 0
  local dir="$TMP_ROOT/cursor-merge"
  mkdir -p "$dir/home" "$dir/install" "$dir/project/.cursor"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  cat >"$dir/project/.cursor/mcp.json" <<'JSON'
{
  "mcpServers": {
    "existing": {
      "command": "existing-server"
    }
  },
  "customSetting": true
}
JSON
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-cursor-merge.out" 2>&1 ||
    fail "cursor merge unexpectedly failed: $(cat "$TMP_ROOT/installer-cursor-merge.out")"
  local cfg="$dir/project/.cursor/mcp.json"
  assert_contains "$cfg" '"existing"'
  assert_contains "$cfg" '"customSetting"'
  assert_contains "$cfg" '"atlassian"'
  assert_contains "$cfg" '"type": "stdio"'
  assert_contains "$cfg" 'atlassian-mcp-run'
  "$JQ_BIN" -e '.mcpServers.atlassian.args == []' "$cfg" >/dev/null || fail "cursor args is not an empty array"
  "$JQ_BIN" -e '.mcpServers.existing.command == "existing-server"' "$cfg" >/dev/null || fail "existing server entry changed"
  "$JQ_BIN" -e '.customSetting == true' "$cfg" >/dev/null || fail "unrelated root key changed"
}

test_cursor_conflict_replace_and_idempotency() {
  require_jq "cursor conflict and idempotency" || return 0
  local dir="$TMP_ROOT/cursor-conflict"
  mkdir -p "$dir/home" "$dir/install" "$dir/project/.cursor"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  cat >"$dir/project/.cursor/mcp.json" <<'JSON'
{
  "mcpServers": {
    "atlassian": {
      "type": "stdio",
      "command": "/somewhere/else",
      "args": []
    }
  },
  "customSetting": true
}
JSON
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-cursor-conflict.out" 2>&1; then
    fail "cursor conflict without --replace unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-cursor-conflict.out" "use --replace"
  assert_contains "$dir/project/.cursor/mcp.json" "/somewhere/else"

  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --replace \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-cursor-replace.out" 2>&1 ||
    fail "cursor replace unexpectedly failed: $(cat "$TMP_ROOT/installer-cursor-replace.out")"
  assert_not_contains "$dir/project/.cursor/mcp.json" "/somewhere/else"
  assert_contains "$dir/project/.cursor/mcp.json" '"customSetting"'
  "$JQ_BIN" -e '.customSetting == true' "$dir/project/.cursor/mcp.json" >/dev/null || fail "replace dropped unrelated root key"

  # Re-running the identical install is idempotent and does not duplicate the entry.
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-cursor-idem.out" 2>&1 ||
    fail "cursor reinstall unexpectedly failed: $(cat "$TMP_ROOT/installer-cursor-idem.out")"
  assert_count "$dir/project/.cursor/mcp.json" '"atlassian"' 1
}

test_cursor_rejects_malformed_existing_config() {
  require_jq "cursor malformed config" || return 0
  local case_name cfg
  for case_name in malformed root-array servers-array directory; do
    local dir="$TMP_ROOT/cursor-bad-$case_name"
    mkdir -p "$dir/home" "$dir/install" "$dir/project/.cursor"
    make_fakes "$dir/bin"
    cp "$JQ_BIN" "$dir/bin/jq"
    chmod +x "$dir/bin/jq"
    cfg="$dir/project/.cursor/mcp.json"
    case "$case_name" in
      malformed) printf '{not json' >"$cfg" ;;
      root-array) printf '[]' >"$cfg" ;;
      servers-array) printf '{"mcpServers": []}' >"$cfg" ;;
      directory) mkdir -p "$cfg" ;;
    esac
    if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
      bash "$INSTALLER" \
        --binary "$REPO_ROOT/go.mod" \
        --install-dir "$dir/install" \
        --project-dir "$dir/project" \
        --scope project \
        --agents cursor \
        --enable-jira \
        --jira-base-url https://jira.internal.example.com/jira \
        --non-interactive >"$TMP_ROOT/installer-cursor-bad.out" 2>&1; then
      fail "cursor with $case_name config unexpectedly succeeded"
    fi
  done
}

test_cursor_command_escaping() {
  require_jq "cursor command escaping" || return 0
  local dir="$TMP_ROOT/cursor-escaping"
  local install_dir="$dir/install \"quote\" \\slash with space"
  mkdir -p "$dir/home" "$install_dir" "$dir/project"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  # Git Bash rewrites POSIX paths passed to a native jq.exe, turning this backslash into a slash;
  # exclude the install directory from that conversion (ignored elsewhere).
  MSYS2_ARG_CONV_EXCL="$install_dir" \
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$install_dir" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-cursor-escaping.out" 2>&1 ||
    fail "cursor escaping install unexpectedly failed: $(cat "$TMP_ROOT/installer-cursor-escaping.out")"
  local cfg="$dir/project/.cursor/mcp.json"
  "$JQ_BIN" -e '.mcpServers.atlassian.command | endswith("atlassian-mcp-run")' "$cfg" >/dev/null ||
    fail "cursor command does not point at the wrapper"
  "$JQ_BIN" -r '.mcpServers.atlassian.command' "$cfg" >"$dir/command.txt"
  assert_contains "$dir/command.txt" "$install_dir/atlassian-mcp-run"
}

test_kiro_config_paths_and_scope_mapping() {
  require_jq "kiro scope mapping" || return 0
  local scope
  for scope in user local project; do
    local dir="$TMP_ROOT/kiro-scope-$scope"
    mkdir -p "$dir/home" "$dir/install" "$dir/project"
    make_fakes "$dir/bin"
    cp "$JQ_BIN" "$dir/bin/jq"
    chmod +x "$dir/bin/jq"
    FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
      bash "$INSTALLER" \
        --binary "$REPO_ROOT/go.mod" \
        --install-dir "$dir/install" \
        --project-dir "$dir/project" \
        --scope "$scope" \
        --agents kiro \
        --enable-jira \
        --jira-base-url https://jira.internal.example.com/jira \
        --non-interactive >"$TMP_ROOT/installer-kiro-scope.out" 2>&1 ||
      fail "kiro --scope $scope unexpectedly failed: $(cat "$TMP_ROOT/installer-kiro-scope.out")"
    case "$scope" in
      user)
        assert_file "$dir/home/.kiro/settings/mcp.json"
        [[ ! -e "$dir/project/.kiro" ]] || fail "kiro user scope wrote project config"
        ;;
      *)
        assert_file "$dir/project/.kiro/settings/mcp.json"
        [[ ! -e "$dir/home/.kiro" ]] || fail "kiro --scope $scope wrote home config"
        ;;
    esac
  done
}

test_kiro_merge_preserves_existing_json() {
  require_jq "kiro merge preservation" || return 0
  local dir="$TMP_ROOT/kiro-merge"
  mkdir -p "$dir/home" "$dir/install" "$dir/project/.kiro/settings"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  cat >"$dir/project/.kiro/settings/mcp.json" <<'JSON'
{
  "mcpServers": {
    "another-server": {
      "command": "existing"
    }
  },
  "customSetting": true
}
JSON
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents kiro \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-kiro-merge.out" 2>&1 ||
    fail "kiro merge unexpectedly failed: $(cat "$TMP_ROOT/installer-kiro-merge.out")"
  local cfg="$dir/project/.kiro/settings/mcp.json"
  "$JQ_BIN" -e '.mcpServers["another-server"].command == "existing"' "$cfg" >/dev/null || fail "another-server entry changed"
  "$JQ_BIN" -e '.customSetting == true' "$cfg" >/dev/null || fail "unrelated root key changed"
  "$JQ_BIN" -e '.mcpServers.atlassian.disabled == false' "$cfg" >/dev/null || fail "kiro disabled is not false"
  "$JQ_BIN" -e '.mcpServers.atlassian.args == []' "$cfg" >/dev/null || fail "kiro args is not an empty array"
  "$JQ_BIN" -e '.mcpServers.atlassian.command | endswith("atlassian-mcp-run")' "$cfg" >/dev/null || fail "kiro command does not point at the wrapper"
  "$JQ_BIN" -e '.mcpServers.atlassian | has("autoApprove") | not' "$cfg" >/dev/null || fail "kiro entry must not set autoApprove"
  "$JQ_BIN" -e '.mcpServers.atlassian | has("type") | not' "$cfg" >/dev/null || fail "kiro entry must not set type"
}

test_kiro_conflict_replace_and_idempotency() {
  require_jq "kiro conflict and idempotency" || return 0
  local dir="$TMP_ROOT/kiro-conflict"
  mkdir -p "$dir/home" "$dir/install" "$dir/project/.kiro/settings"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  cat >"$dir/project/.kiro/settings/mcp.json" <<'JSON'
{
  "mcpServers": {
    "atlassian": {
      "command": "/somewhere/else",
      "args": [],
      "disabled": true
    }
  },
  "customSetting": true
}
JSON
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents kiro \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-kiro-conflict.out" 2>&1; then
    fail "kiro conflict without --replace unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-kiro-conflict.out" "use --replace"
  assert_contains "$dir/project/.kiro/settings/mcp.json" "/somewhere/else"

  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents kiro \
      --replace \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-kiro-replace.out" 2>&1 ||
    fail "kiro replace unexpectedly failed: $(cat "$TMP_ROOT/installer-kiro-replace.out")"
  assert_not_contains "$dir/project/.kiro/settings/mcp.json" "/somewhere/else"
  "$JQ_BIN" -e '.customSetting == true' "$dir/project/.kiro/settings/mcp.json" >/dev/null || fail "replace dropped unrelated root key"

  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents kiro \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-kiro-idem.out" 2>&1 ||
    fail "kiro reinstall unexpectedly failed: $(cat "$TMP_ROOT/installer-kiro-idem.out")"
  assert_count "$dir/project/.kiro/settings/mcp.json" '"atlassian":' 1
}

test_kiro_only_install_does_not_touch_other_agents() {
  require_jq "kiro isolation" || return 0
  local dir="$TMP_ROOT/kiro-only"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents kiro \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-kiro-only.out" 2>&1 ||
    fail "kiro-only install unexpectedly failed: $(cat "$TMP_ROOT/installer-kiro-only.out")"
  assert_file "$dir/project/.kiro/settings/mcp.json"
  [[ ! -e "$dir/project/.cursor" ]] || fail "kiro-only install created Cursor config"
  [[ ! -e "$dir/project/.codex" ]] || fail "kiro-only install created Codex config"
  [[ ! -e "$dir/project/.mcp.json" ]] || fail "kiro-only install created Claude config"
  assert_not_contains "$dir/commands.log" "claude mcp"
}

test_multi_agent_failure_rolls_back_prior_writes() {
  require_jq "multi-agent rollback" || return 0
  # Cursor config is a valid existing file; Kiro target is a directory. The installer must fail,
  # restore the Cursor file byte-for-byte, and leave no partial Kiro config or temp/backup files.
  local dir="$TMP_ROOT/rollback-cursor-kiro"
  mkdir -p "$dir/home" "$dir/install" "$dir/project/.cursor" "$dir/project/.kiro/settings/mcp.json"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  printf '{"mcpServers": {"keep": {"command": "keep-me"}}}\n' >"$dir/project/.cursor/mcp.json"
  local original
  original="$(cat "$dir/project/.cursor/mcp.json")"
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor,kiro \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-rollback-ck.out" 2>&1; then
    fail "cursor,kiro with directory Kiro target unexpectedly succeeded"
  fi
  [[ "$(cat "$dir/project/.cursor/mcp.json")" == "$original" ]] || fail "Cursor config was not restored to its original content"
  local leftover
  leftover="$(find "$dir/project" -name '*.bak.*' -o -name '*.tmp.*' 2>/dev/null)"
  [[ -z "$leftover" ]] || fail "leftover backup/tmp files after rollback: $leftover"

  # all: a Kiro failure must roll back the preceding Codex, Claude, and Cursor writes.
  local all_dir="$TMP_ROOT/rollback-all"
  mkdir -p "$all_dir/home" "$all_dir/install" "$all_dir/project/.cursor" "$all_dir/project/.kiro/settings/mcp.json"
  make_fakes "$all_dir/bin"
  cp "$JQ_BIN" "$all_dir/bin/jq"
  chmod +x "$all_dir/bin/jq"
  printf '{"mcpServers": {"keep": {"command": "keep-me"}}}\n' >"$all_dir/project/.cursor/mcp.json"
  mkdir -p "$all_dir/project/.codex"
  printf 'original codex config\n' >"$all_dir/project/.codex/config.toml"
  if FAKE_LOG="$all_dir/commands.log" HOME="$all_dir/home" PATH="$all_dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$all_dir/install" \
      --project-dir "$all_dir/project" \
      --scope project \
      --agents all \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-rollback-all.out" 2>&1; then
    fail "all with directory Kiro target unexpectedly succeeded"
  fi
  assert_contains "$all_dir/project/.codex/config.toml" "original codex config"
  [[ ! -e "$all_dir/project/.mcp.json" ]] || fail "Claude config was not removed after rollback"
  [[ "$(cat "$all_dir/project/.cursor/mcp.json")" == '{"mcpServers": {"keep": {"command": "keep-me"}}}' ]] || fail "Cursor config was not restored after all rollback"
  leftover="$(find "$all_dir/project" -name '*.bak.*' -o -name '*.tmp.*' 2>/dev/null)"
  [[ -z "$leftover" ]] || fail "leftover backup/tmp files after all rollback: $leftover"

  # A backup copy that fails must stop the install: the original survives, the partial backup is
  # never restored over it, and the earlier Cursor write is rolled back.
  local copy_name="rollback-backup-copy"
  local copy_dir="$TMP_ROOT/$copy_name"
  mkdir -p "$copy_dir/project/.cursor" "$copy_dir/project/.omp"
  printf '{"mcpServers": {"keep": {"command": "keep-me"}}}\n' >"$copy_dir/project/.cursor/mcp.json"
  printf '{"note": "only copy", "mcpServers": {}}\n' >"$copy_dir/project/.omp/mcp.json"
  cp "$copy_dir/project/.cursor/mcp.json" "$copy_dir/cursor.seed"
  cp "$copy_dir/project/.omp/mcp.json" "$copy_dir/omp.seed"
  fake_copy_failure "$copy_dir/bin"
  if FAKE_COPY_FAIL="$copy_dir/project/.omp/mcp.json" run_omp_install "$copy_name" --agents cursor,omp; then
    fail "failed backup copy unexpectedly succeeded; OMP config is now: $(cat "$copy_dir/project/.omp/mcp.json")"
  fi
  cmp -s "$copy_dir/project/.omp/mcp.json" "$copy_dir/omp.seed" || fail "failed backup copy lost the original OMP config"
  cmp -s "$copy_dir/project/.cursor/mcp.json" "$copy_dir/cursor.seed" || fail "Cursor config was not restored after the failed backup copy"
  leftover="$(find "$copy_dir/project" -name '*.bak.*' -o -name '*.tmp.*' 2>/dev/null)"
  [[ -z "$leftover" ]] || fail "leftover backup/tmp files after failed backup copy: $leftover"
}

test_dry_run_all_creates_no_cursor_or_kiro_config() {
  require_jq "dry-run all" || return 0
  local dir="$TMP_ROOT/dry-run-all"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents all \
      --dry-run \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-dry-run-all.out" 2>&1 ||
    fail "dry-run all unexpectedly failed: $(cat "$TMP_ROOT/installer-dry-run-all.out")"
  [[ ! -e "$dir/project/.cursor" ]] || fail "dry-run created Cursor config"
  [[ ! -e "$dir/project/.kiro" ]] || fail "dry-run created Kiro config"
  [[ ! -e "$dir/project/.codex" ]] || fail "dry-run created Codex config"
  [[ ! -e "$dir/project/.omp" ]] || fail "dry-run created OMP config"
  [[ ! -e "$dir/install/atlassian-mcp" ]] || fail "dry-run installed binary"
}

test_cursor_and_kiro_configs_contain_no_secrets() {
  require_jq "secret leakage" || return 0
  export BITBUCKET_SECRET_ENV='super-secret-token'
  export JIRA_SECRET_ENV='super-secret-password'
  export CONFLUENCE_SECRET_ENV='super-secret-confluence-password'
  local dir="$TMP_ROOT/secrets-json"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents all \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --jira-username jira-svc \
      --jira-password-env JIRA_SECRET_ENV \
      --enable-confluence \
      --confluence-base-url https://confluence.internal.example.com/confluence \
      --confluence-username confluence-svc \
      --confluence-password-env CONFLUENCE_SECRET_ENV \
      --enable-bitbucket \
      --bitbucket-base-url https://bitbucket.internal.example.com/bitbucket \
      --bitbucket-project-key PRJ \
      --bitbucket-token-env BITBUCKET_SECRET_ENV \
      --non-interactive >"$TMP_ROOT/installer-secrets-json.out" 2>&1 ||
    fail "all-agents install with secrets unexpectedly failed: $(cat "$TMP_ROOT/installer-secrets-json.out")"
  local cfg
  for cfg in "$dir/project/.cursor/mcp.json" "$dir/project/.kiro/settings/mcp.json" "$dir/install/atlassian-mcp-run"; do
    assert_not_contains "$cfg" "super-secret-token"
    assert_not_contains "$cfg" "super-secret-password"
    assert_not_contains "$cfg" "super-secret-confluence-password"
  done
  # Codex remains the deliberate exception that carries resolved secrets.
  assert_contains "$dir/project/.codex/config.toml" 'BITBUCKET_BEARER_TOKEN = "super-secret-token"'
}

test_cursor_only_install_skips_claude_and_codex() {
  require_jq "cursor isolation" || return 0
  local dir="$TMP_ROOT/cursor-only"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  cp "$JQ_BIN" "$dir/bin/jq"
  chmod +x "$dir/bin/jq"
  FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-cursor-only.out" 2>&1 ||
    fail "cursor-only install unexpectedly failed: $(cat "$TMP_ROOT/installer-cursor-only.out")"
  assert_file "$dir/project/.cursor/mcp.json"
  [[ ! -e "$dir/project/.codex" ]] || fail "cursor-only install created Codex config"
  [[ ! -e "$dir/project/.mcp.json" ]] || fail "cursor-only install created Claude config"
  [[ ! -e "$dir/project/.kiro" ]] || fail "cursor-only install created Kiro config"
  assert_not_contains "$dir/commands.log" "claude mcp"
}

test_jq_required_for_json_agents() {
  # When jq is already absent from the host PATH (JQ_BIN empty), the normal fake PATH
  # ($dir/bin:/usr/bin:/bin) is naturally jq-less, so no restricted PATH is needed. The
  # restricted-PATH construction (make_fakes_without_jq + PATH="$dir/bin") is only required on
  # hosts where jq exists and must be hidden (e.g. CI Ubuntu). On Git Bash for Windows that
  # restricted PATH cannot work because relocated bash/coreutils cannot load their DLLs, so it
  # is used only when jq is actually present to hide.
  local use_restricted="no"
  [[ -n "$JQ_BIN" ]] && use_restricted="yes"

  # Missing jq with cursor selected fails with a clear error before any install side effect.
  local dir="$TMP_ROOT/jq-missing-cursor"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  local missing_path
  if [[ "$use_restricted" == "yes" ]]; then
    make_fakes_without_jq "$dir/bin"
    missing_path="$dir/bin"
  else
    make_fakes "$dir/bin"
    missing_path="$dir/bin:/usr/bin:/bin"
  fi
  if FAKE_LOG="$dir/commands.log" HOME="$dir/home" PATH="$missing_path" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents cursor \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-jq-missing.out" 2>&1; then
    fail "cursor without jq unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-jq-missing.out" "jq is required"
  [[ ! -e "$dir/install/atlassian-mcp" ]] || fail "missing jq still installed the binary"

  # Claude/Codex-only selections must not require jq even when it is absent.
  local ok_dir="$TMP_ROOT/jq-missing-claude-codex"
  mkdir -p "$ok_dir/home" "$ok_dir/install" "$ok_dir/project"
  local ok_path
  if [[ "$use_restricted" == "yes" ]]; then
    make_fakes_without_jq "$ok_dir/bin"
    ok_path="$ok_dir/bin"
  else
    make_fakes "$ok_dir/bin"
    ok_path="$ok_dir/bin:/usr/bin:/bin"
  fi
  FAKE_LOG="$ok_dir/commands.log" HOME="$ok_dir/home" PATH="$ok_path" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$ok_dir/install" \
      --project-dir "$ok_dir/project" \
      --scope project \
      --agents both \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-jq-ok.out" 2>&1 ||
    fail "both without jq unexpectedly failed: $(cat "$TMP_ROOT/installer-jq-ok.out")"
  assert_file "$ok_dir/project/.codex/config.toml"
  assert_file "$ok_dir/project/.mcp.json"

  # OMP merges JSON too, so it fails the same way before any install side effect.
  local omp_dir="$TMP_ROOT/jq-missing-omp"
  mkdir -p "$omp_dir/home" "$omp_dir/install" "$omp_dir/project"
  local omp_path
  if [[ "$use_restricted" == "yes" ]]; then
    make_fakes_without_jq "$omp_dir/bin"
    omp_path="$omp_dir/bin"
  else
    make_fakes "$omp_dir/bin"
    omp_path="$omp_dir/bin:/usr/bin:/bin"
  fi
  if FAKE_LOG="$omp_dir/commands.log" HOME="$omp_dir/home" PATH="$omp_path" \
    bash "$INSTALLER" \
      --binary "$REPO_ROOT/go.mod" \
      --install-dir "$omp_dir/install" \
      --project-dir "$omp_dir/project" \
      --scope project \
      --agents omp \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$TMP_ROOT/installer-jq-omp.out" 2>&1; then
    fail "omp without jq unexpectedly succeeded"
  fi
  assert_contains "$TMP_ROOT/installer-jq-omp.out" "jq is required"
  grep -i -- 'omp' "$TMP_ROOT/installer-jq-omp.out" >/dev/null || fail "missing jq message does not name omp: $(cat "$TMP_ROOT/installer-jq-omp.out")"
  [[ ! -e "$omp_dir/install/atlassian-mcp" && ! -e "$omp_dir/install/atlassian-mcp-run" ]] || fail "missing jq still installed the binary or wrapper"
  [[ ! -e "$omp_dir/project/.omp" ]] || fail "missing jq still wrote OMP config"
}

# The old URL is piped into bash: old arguments must still install, with the notice on stderr only.
test_piped_legacy_install_warns_deprecation_on_stderr() {
  local dir="$TMP_ROOT/legacy-deprecation"
  mkdir -p "$dir/home" "$dir/install" "$dir/project"
  make_fakes "$dir/bin"
  make_release_fixture "$dir/release"
  cat "$INSTALLER" | FAKE_LOG="$dir/commands.log" FAKE_RELEASE_DIR="$dir/release" \
    HOME="$dir/home" USERPROFILE="$dir/home" PATH="$dir/bin:/usr/bin:/bin" \
    bash -s -- \
      --install-dir "$dir/install" \
      --project-dir "$dir/project" \
      --scope project \
      --agents claude \
      --enable-jira \
      --jira-base-url https://jira.internal.example.com/jira \
      --non-interactive >"$dir/stdout" 2>"$dir/stderr" ||
    fail "legacy install failed: $(cat "$dir/stderr")"
  assert_contains "$dir/install/atlassian-mcp" "atlassian-mcp 1.2.3"
  assert_contains "$dir/project/.mcp.json" "atlassian-mcp-run"
  assert_count "$dir/stderr" "This installer is deprecated and will be removed in a later release." 1
  assert_count "$dir/stderr" "Use the new one: https://github.com/chiendao1808/atlassian-mcp/releases/latest" 1
  assert_not_contains "$dir/stdout" "deprecated"
  assert_not_contains "$dir/project/.mcp.json" "deprecated"
  assert_not_contains "$dir/install/atlassian-mcp-run" "deprecated"
}

test_final_paths_and_readme_bootstrap_contract() {
  assert_file "$REPO_ROOT/scripts/install-from-remote.sh"
  [[ ! -e "$REPO_ROOT/install-from-remote.sh" ]] || fail "root bash installer should not exist"
  assert_contains "$REPO_ROOT/README.md" "https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.sh"
  readme_says_redirects_are_blocked "$REPO_ROOT/README.md" ||
    fail "README.md does not say that redirects changing scheme, host or port are blocked"
  printf 'Redirects that change the scheme, host or\nport are not blocked.\n' >"$TMP_ROOT/negated-readme.md"
  ! readme_says_redirects_are_blocked "$TMP_ROOT/negated-readme.md" ||
    fail "the README check accepts a sentence that says redirects are not blocked"
  printf 'Setup and the server do not block every redirect that changes the scheme, host or\nport.\n' >"$TMP_ROOT/negated-readme.md"
  ! readme_says_redirects_are_blocked "$TMP_ROOT/negated-readme.md" ||
    fail "the README check accepts a sentence that says setup and the server do not block redirects"
  assert_not_contains "$REPO_ROOT/README.md" "--source-repo-url"
}

# One paragraph must hold the claim itself. Line breaks and letter case do not matter.
readme_says_redirects_are_blocked() {
  awk 'BEGIN { RS = "" } { gsub(/[[:space:]]+/, " "); if (index(tolower($0), "setup and the server block every redirect that changes the scheme, host or port")) found = 1 } END { exit !found }' \
    <(tr -d '\r' <"$1")
}

# Runs the installer over a project Codex file that it must refuse, and checks that nothing changed.
assert_codex_file_refused() {
  local name="$1" content="$2" reason="$3"
  local dir="$TMP_ROOT/$name"
  local config="$dir/project/.codex/config.toml"
  mkdir -p "${config%/*}"
  printf '%b' "$content" >"$config"
  cp "$config" "$dir/before.toml"
  run_installer_expect_failure "$name" --agents both --enable-jira --jira-base-url https://jira.internal.example.com/jira
  assert_contains "$dir/output" "$reason"
  assert_contains "$dir/output" "run: atlassian-mcp setup"
  # The fakes log every download and every claude call.
  [[ ! -s "$dir/commands.log" ]] || fail "$name: downloaded or called claude: $(cat "$dir/commands.log")"
  [[ ! -e "$dir/install/atlassian-mcp" ]] || fail "$name: installed the program"
  cmp -s "$dir/before.toml" "$config" || fail "$name: changed the Codex file"
}

# A table next to an inline mcp_servers value makes the whole Codex file invalid, so the installer
# stops before the download and any write. Every table form stays accepted.
test_codex_inline_mcp_servers_value() {
  local -a inline=(
    'mcp_servers = { atlassian = { command = "docker" } }\n'
    'mcp_servers = { other = { command = "x" } }\n'
    '  "mcp_servers"={}\n'
    "'mcp_servers' = { other = { command = \"x\" } }\r\n"
    'model = "m"\r\nmcp_servers = { other = { command = "x" } }\r\n'
    'mcp_servers = { other = { command = "x" } }\n# BEGIN atlassian-mcp managed block\n[mcp_servers.atlassian]\ncommand = "old"\n# END atlassian-mcp managed block\n'
    # A quoted key in brackets is not a table header.
    '"[x]" = true\nmcp_servers = {}\n'
  )
  local -a entries=(
    '  ["mcp_servers"."atlassian"]\ncommand = "docker"\n'
    '"[x]" = true\nmcp_servers.atlassian = {}\n'
    '[mcp_servers]\n"[x]" = 1\natlassian = {}\n'
  )
  local -a tables=(
    '[mcp_servers]\n'
    '[mcp_servers]\nother = { command = "x" }\n'
    '[mcp_servers.other]\ncommand = "x"\n'
    'mcp_servers.other = { command = "x" }\n'
    '# mcp_servers = { other = {} }\n'
    '[profiles.p]\nmcp_servers = { other = {} }\n'
    '"[mcp_servers.atlassian]" = true\n'
  )
  local index name config headers
  for index in "${!inline[@]}"; do
    assert_codex_file_refused "codex-inline-$index" "${inline[$index]}" "gives mcp_servers an inline value"
  done
  for index in "${!entries[@]}"; do
    assert_codex_file_refused "codex-entry-$index" "${entries[$index]}" "already has an atlassian entry that this installer did not create"
  done
  for index in "${!tables[@]}"; do
    name="codex-tables-$index"
    config="$TMP_ROOT/$name/project/.codex/config.toml"
    mkdir -p "${config%/*}"
    printf '%b' "${tables[$index]}" >"$config"
    cp "$config" "$TMP_ROOT/$name/before.toml"
    run_installer "$name" --agents codex --enable-jira --jira-base-url https://jira.internal.example.com/jira
    headers="$(grep -c -x -F '[mcp_servers.atlassian]' "$config" || :)"
    [[ "$headers" == 1 ]] || fail "$name: $headers atlassian table headers, want 1"
    cmp -s "$TMP_ROOT/$name/before.toml" <(head -c "$(wc -c <"$TMP_ROOT/$name/before.toml")" "$config") ||
      fail "$name: other content changed"
  done
}

for test_name in \
  test_default_release_download_verifies_and_installs_without_source_build \
  test_release_tag_pins_exact_asset \
  test_checksum_mismatch_fails_without_replacing_destination \
  test_unsupported_platform_errors_before_download \
  test_binary_override_keeps_config_behavior_and_skips_download \
  test_jira_version_and_access_token_config \
  test_jira_version_and_access_token_validation \
  test_jira_access_token_rejects_whitespace_in_install_and_dry_run \
  test_jira_interactive_10_7_defers_access_token_resolution_for_claude \
  test_service_base_urls_reject_embedded_credentials \
  test_non_interactive_bitbucket_requires_token_env_value \
  test_jira_and_confluence_username_require_module_and_password_env \
  test_confluence_wrapper_clears_stale_fixed_env_and_preserves_password_alias \
  test_agent_config_escapes_wrapper_path_for_toml_and_json \
  test_piped_installer_without_agents_fails_without_terminal \
  test_claude_cli_registers_scope_local_and_user \
  test_claude_cli_missing_binary_errors_clearly \
  test_rerun_is_idempotent_and_config_failure_rolls_back \
  test_dry_run_validates_without_side_effects \
  test_codex_inline_mcp_servers_value \
  test_agent_selection_contract \
  test_cursor_config_paths_and_scope_mapping \
  test_cursor_merge_preserves_existing_json \
  test_cursor_conflict_replace_and_idempotency \
  test_cursor_rejects_malformed_existing_config \
  test_cursor_command_escaping \
  test_kiro_config_paths_and_scope_mapping \
  test_kiro_merge_preserves_existing_json \
  test_kiro_conflict_replace_and_idempotency \
  test_kiro_only_install_does_not_touch_other_agents \
  test_multi_agent_failure_rolls_back_prior_writes \
  test_dry_run_all_creates_no_cursor_or_kiro_config \
  test_cursor_and_kiro_configs_contain_no_secrets \
  test_cursor_only_install_skips_claude_and_codex \
  test_jq_required_for_json_agents \
  test_omp_scope_and_entry \
  test_omp_merge_and_replace \
  test_omp_disabled_warning \
  test_json_preflight_before_claude \
  test_piped_legacy_install_warns_deprecation_on_stderr \
  test_final_paths_and_readme_bootstrap_contract
do
  if [[ -n "${TEST_FILTER:-}" && "$test_name" != "$TEST_FILTER" ]]; then
    continue
  fi
  "$test_name"
  echo "ok $test_name"
done

echo "PASS install-from-remote_test.sh"
