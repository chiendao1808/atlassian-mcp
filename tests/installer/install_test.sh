#!/usr/bin/env bash
# Contract tests for the thin installer, run the way users run it: piped into bash.
# Everything external is faked and each run gets its own HOME and an explicit environment.
set -euo pipefail

PATH="/usr/bin:/bin:$PATH"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
INSTALLER="$REPO_ROOT/scripts/install.sh"
TMP_ROOT="$(mktemp -d)"
RUN_TIMEOUT=90
RELEASES="https://github.com/chiendao1808/atlassian-mcp/releases"

trap 'rm -rf "$TMP_ROOT"' EXIT

fail() {
  echo "FAIL: $*" >&2
  if [[ -n "${CASE:-}" && -f "$CASE/output" ]]; then
    echo "--- installer output ($(basename "$CASE"), exit ${STATUS:-?}) ---" >&2
    cat "$CASE/output" >&2
  fi
  exit 1
}

assert_contains() {
  grep -F -- "$2" "$1" >/dev/null 2>&1 || fail "missing '$2' in ${1#"$TMP_ROOT"/}"
}

assert_lines() {
  local file="$1" want="$2" got=""
  [[ ! -f "$file" ]] || got="$(cat "$file")"
  [[ "$got" == "$want" ]] || fail "${file#"$TMP_ROOT"/} is '$got', want '$want'"
}

assert_same_file() {
  cmp -s "$1" "$2" || fail "${2#"$TMP_ROOT"/} changed or is missing"
}

# A candidate records every invocation as "version|arguments|path".
# help mode: ok | none | near | error | hang
write_candidate() {
  local path="$1" version="$2" mode="$3" body
  case "$mode" in
    ok) body="printf 'Usage: atlassian-mcp\nCapabilities: setup\n'" ;;
    none) body="printf 'Usage: atlassian-mcp\n'" ;;
    near) body="printf 'Capabilities: setup-preview\nNo Capabilities: setup here\n'" ;;
    error) body="printf 'Capabilities: setup\n'; exit 1" ;;
    hang) body="exec sleep 600" ;;
  esac
  cat >"$path" <<CANDIDATE
#!/usr/bin/env bash
printf '%s|%s|%s\n' '$version' "\$*" "\$0" >>"\$CANDIDATE_LOG"
if [[ "\${1:-}" == --help ]]; then
  if IFS= read -r -t 5 _; then echo stdin-open >>"\$CANDIDATE_LOG"; fi
  $body
fi
CANDIDATE
  chmod +x "$path"
}

publish() {
  local version="$1" mode="$2"
  local asset="atlassian-mcp_${version}_linux_amd64"
  local dir="$CASE/release/v$version"
  mkdir -p "$dir"
  write_candidate "$dir/$asset" "$version" "$mode"
  printf '%s  %s\n' "$(sha256sum <"$dir/$asset" | awk '{print $1}')" "$asset" \
    >"$dir/atlassian-mcp_${version}_checksums.txt"
}

# The fake fetcher serves curl and wget. "latest" moves from v1.2.3 to v9.9.9 after the first
# lookup, so a second resolution is visible in the downloaded tag.
make_fakes() {
  local dir="$CASE/fake"
  mkdir -p "$dir"
  cat >"$dir/curl" <<'FAKE_FETCH'
#!/usr/bin/env bash
set -euo pipefail
tool="${0##*/}"
out="" url=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --output|--output-document) out="$2"; shift 2 ;;
    --output=*|--output-document=*) out="${1#*=}"; shift ;;
    --connect-timeout|--max-time|--retry|--retry-delay|--max-redirs|--header|--proto|--timeout|--tries) shift 2 ;;
    --*) shift ;;
    -*)
      if [[ "$tool" == curl && "$1" =~ ^-[A-Za-z]*o$ ]] || [[ "$tool" == wget && "$1" =~ ^-[A-Za-z]*O$ ]]; then
        out="$2"; shift 2
      elif [[ "$tool" == wget && "$1" =~ ^-[A-Za-z]*O(.+)$ ]]; then
        out="${BASH_REMATCH[1]}"; shift
      elif [[ "$1" == -m || "$1" == -H || "$1" == -T || "$1" == -t ]]; then
        shift 2
      else
        shift
      fi ;;
    *) url="$1"; shift ;;
  esac
done
echo "$url" >>"$FAKE_CASE/urls"
[[ "$out" != - ]] || out=""
[[ -n "$out" || "$tool" != wget ]] || out="${url##*/}"
emit() { if [[ -n "$out" ]]; then cat "$1" >"$out"; else cat "$1"; fi; }
if [[ -n "${FAKE_FAIL_URL:-}" && "$url" == *"$FAKE_FAIL_URL"* ]]; then
  echo "$tool: could not fetch" >&2
  exit 22
fi
case "$url" in
  https://api.github.com/repos/chiendao1808/atlassian-mcp/releases/latest)
    tag=v1.2.3
    [[ ! -f "$FAKE_CASE/latest-seen" ]] || tag=v9.9.9
    : >"$FAKE_CASE/latest-seen"
    printf '{"tag_name":"%s"}\n' "$tag" >"$FAKE_CASE/latest.json"
    emit "$FAKE_CASE/latest.json" ;;
  https://github.com/chiendao1808/atlassian-mcp/releases/download/*)
    file="$FAKE_CASE/release/${url#*/releases/download/}"
    [[ -f "$file" ]] || { echo "$tool: 404" >&2; exit 22; }
    emit "$file" ;;
  *)
    echo "unexpected URL: $url" >&2
    exit 22 ;;
esac
FAKE_FETCH
  cp "$dir/curl" "$dir/wget"
  cat >"$dir/uname" <<'FAKE_UNAME'
#!/usr/bin/env bash
case "${1:-}" in
  -m) printf '%s\n' "${FAKE_UNAME_M:-x86_64}" ;;
  -sm) printf 'Linux %s\n' "${FAKE_UNAME_M:-x86_64}" ;;
  *) echo Linux ;;
esac
FAKE_UNAME
  local tool
  for tool in git go claude codex cursor kiro kiro-cli omp; do
    # shellcheck disable=SC2016 # $* and $FAKE_CASE are for the generated script, not for this shell.
    printf '#!/usr/bin/env bash\necho "%s $*" >>"$FAKE_CASE/forbidden"\nexit 99\n' "$tool" >"$dir/$tool"
  done
  chmod +x "$dir"/*
}

new_case() {
  CASE="$TMP_ROOT/$1"
  HOME_DIR="$CASE/home"
  BIN_DIR="$HOME_DIR/.local/bin"
  INSTALLED="$BIN_DIR/atlassian-mcp"
  CREDENTIALS="$HOME_DIR/.atlassian-mcp/credentials.json"
  STATUS=""
  mkdir -p "$HOME_DIR" "$CASE/tmp" "$CASE/profiles"
  : >"$CASE/urls"
  : >"$CASE/candidate.log"
  local profile
  for profile in .bashrc .bash_profile .profile .zshrc; do
    printf '# sentinel %s\n' "$profile" >"$HOME_DIR/$profile"
    cp "$HOME_DIR/$profile" "$CASE/profiles/$profile"
  done
  make_fakes
  publish 1.2.3 ok
  publish 9.9.9 ok
}

install_sentinel() {
  mkdir -p "$BIN_DIR"
  printf 'old binary\n' >"$INSTALLED"
  cp "$INSTALLED" "$CASE/installed.before"
}

# Extra environment assignments may precede "--"; installer arguments follow it.
run_installer() {
  local -a extra=()
  while [[ $# -gt 0 && "$1" != -- ]]; do
    extra+=("$1")
    shift
  done
  [[ $# -eq 0 ]] || shift
  set +e
  cat "$INSTALLER" | (
    cd "$CASE" &&
      env -i \
        HOME="$HOME_DIR" USERPROFILE="$HOME_DIR" TMPDIR="$CASE/tmp" \
        PATH="$CASE/fake:/usr/bin:/bin" \
        http_proxy=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 \
        FAKE_CASE="$CASE" CANDIDATE_LOG="$CASE/candidate.log" \
        ${extra[@]+"${extra[@]}"} \
        timeout -k 5 "$RUN_TIMEOUT" bash -s -- "$@"
  ) >"$CASE/output" 2>&1
  STATUS=$?
  set -e
  [[ "$STATUS" != 124 && "$STATUS" != 137 ]] || fail "installer did not finish within ${RUN_TIMEOUT}s"
}

assert_environment_untouched() {
  local profile
  for profile in .bashrc .bash_profile .profile .zshrc; do
    assert_same_file "$CASE/profiles/$profile" "$HOME_DIR/$profile"
  done
  [[ ! -f "$CASE/forbidden" ]] || fail "installer called: $(cat "$CASE/forbidden")"
}

assert_downloads_from() {
  local tag="$1" version="${1#v}" url
  for url in "atlassian-mcp_${version}_linux_amd64" "atlassian-mcp_${version}_checksums.txt"; do
    grep -Fx -- "$RELEASES/download/$tag/$url" "$CASE/urls" >/dev/null || fail "missing download of $tag/$url: $(cat "$CASE/urls")"
  done
  if grep -F '/releases/download/' "$CASE/urls" | grep -Fv "/releases/download/$tag/" >/dev/null; then
    fail "assets came from more than tag $tag: $(cat "$CASE/urls")"
  fi
}

assert_latest_lookups() {
  local got
  got="$(grep -c '/releases/latest' "$CASE/urls" || :)"
  [[ "$got" == "$1" ]] || fail "latest release was resolved $got times, want $1"
}

assert_refused() {
  [[ "$STATUS" != 0 ]] || fail "installer unexpectedly succeeded"
  assert_same_file "$CASE/installed.before" "$INSTALLED"
  [[ "$(ls -A "$BIN_DIR")" == atlassian-mcp ]] || fail "leftover files in the install directory: $(ls -A "$BIN_DIR")"
  [[ ! -e "$HOME_DIR/.atlassian-mcp" ]] || fail "a refused install created settings"
  assert_environment_untouched
}

assert_installed() {
  local version="$1"
  assert_same_file "$CASE/release/v$version/atlassian-mcp_${version}_linux_amd64" "$INSTALLED"
  [[ -x "$INSTALLED" ]] || fail "installed binary is not executable"
}

# The candidate is checked with top-level --help only, then setup runs from the installed path.
assert_checked_then_setup() {
  local version="$1" first
  [[ "$(wc -l <"$CASE/candidate.log")" -eq 2 ]] || fail "want --help then setup, got: $(cat "$CASE/candidate.log")"
  first="$(head -n 1 "$CASE/candidate.log")"
  [[ "$first" == "$version|--help|"* ]] || fail "first candidate run was not top-level --help: $first"
  [[ "$(tail -n 1 "$CASE/candidate.log")" == "$version|setup|$INSTALLED" ]] ||
    fail "setup did not run from the installed binary: $(cat "$CASE/candidate.log")"
}

test_fresh_install_resolves_latest_once_and_starts_setup() {
  new_case fresh
  run_installer
  [[ "$STATUS" == 0 ]] || fail "fresh install failed"
  assert_latest_lookups 1
  assert_downloads_from v1.2.3
  assert_installed 1.2.3
  assert_checked_then_setup 1.2.3
  assert_contains "$CASE/output" "Installed $INSTALLED"
  assert_environment_untouched
}

test_release_tag_pins_both_assets_without_resolving_latest() {
  new_case pinned
  run_installer -- --release-tag v9.9.9
  [[ "$STATUS" == 0 ]] || fail "pinned install failed"
  assert_latest_lookups 0
  assert_downloads_from v9.9.9
  assert_installed 9.9.9
  assert_checked_then_setup 9.9.9
  assert_environment_untouched
}

test_update_with_existing_settings_skips_setup() {
  new_case update
  install_sentinel
  mkdir -p "${CREDENTIALS%/*}"
  printf '{ not json, fixture-secret-do-not-print' >"$CREDENTIALS"
  cp "$CREDENTIALS" "$CASE/credentials.before"
  run_installer
  [[ "$STATUS" == 0 ]] || fail "update failed"
  assert_installed 1.2.3
  assert_same_file "$CASE/credentials.before" "$CREDENTIALS"
  [[ "$(wc -l <"$CASE/candidate.log")" -eq 1 ]] || fail "update must run only --help: $(cat "$CASE/candidate.log")"
  assert_contains "$CASE/candidate.log" "1.2.3|--help|"
  assert_contains "$CASE/output" "Updated atlassian-mcp to v1.2.3. Your settings were not changed."
  if grep -F fixture-secret-do-not-print "$CASE/output" >/dev/null; then
    fail "saved settings were printed"
  fi
  assert_environment_untouched
}

test_damaged_download_is_never_run_or_installed() {
  local kind sums asset=atlassian-mcp_1.2.3_linux_amd64
  for kind in mismatch missing duplicate; do
    new_case "damaged-$kind"
    install_sentinel
    sums="$CASE/release/v1.2.3/atlassian-mcp_1.2.3_checksums.txt"
    case "$kind" in
      mismatch) printf '%064d  %s\n' 0 "$asset" >"$sums" ;;
      missing) printf '%064d  %s\n' 0 some-other-asset >"$sums" ;;
      duplicate) printf '%064d  %s\n' 0 "$asset" >>"$sums" ;;
    esac
    run_installer
    assert_refused
    assert_lines "$CASE/candidate.log" ""
    [[ "$kind" != mismatch ]] || assert_contains "$CASE/output" "The download is damaged or was changed. Nothing was installed."
  done
}

test_unavailable_download_changes_nothing() {
  local part
  for part in /releases/latest _linux_amd64 _checksums.txt; do
    new_case "unavailable-${part//[^a-z0-9]/-}"
    install_sentinel
    run_installer FAKE_FAIL_URL="$part"
    assert_refused
    assert_lines "$CASE/candidate.log" ""
    assert_contains "$CASE/output" "Cannot download from github.com. Nothing was installed."
  done
}

test_old_release_is_refused_with_the_legacy_link() {
  new_case old-release
  publish 1.1.0 none
  install_sentinel
  run_installer -- --release-tag v1.1.0
  assert_refused
  [[ "$(wc -l <"$CASE/candidate.log")" -eq 1 ]] || fail "old build must only be asked for --help: $(cat "$CASE/candidate.log")"
  assert_contains "$CASE/candidate.log" "1.1.0|--help|"
  assert_contains "$CASE/output" "atlassian-mcp v1.1.0 does not support this installer. Nothing was changed."
  assert_contains "$CASE/output" "https://raw.githubusercontent.com/chiendao1808/atlassian-mcp/v1.1.0/scripts/install-from-remote.sh"
  assert_contains "$CASE/output" "--release-tag"
}

test_candidate_without_working_capability_help_is_refused() {
  local mode
  for mode in near error hang; do
    new_case "help-$mode"
    publish 1.2.3 "$mode"
    install_sentinel
    run_installer
    assert_refused
    [[ "$(wc -l <"$CASE/candidate.log")" -eq 1 ]] || fail "refused build must only be asked for --help: $(cat "$CASE/candidate.log")"
    assert_contains "$CASE/candidate.log" "1.2.3|--help|"
  done
}

test_unsupported_architecture_downloads_nothing() {
  new_case arm64
  install_sentinel
  run_installer FAKE_UNAME_M=aarch64
  assert_refused
  if grep -F '/releases/download/' "$CASE/urls" >/dev/null; then
    fail "unsupported architecture still downloaded assets"
  fi
}

[[ -f "$INSTALLER" ]] || fail "missing approved surface: scripts/install.sh"

for test_name in \
  test_fresh_install_resolves_latest_once_and_starts_setup \
  test_release_tag_pins_both_assets_without_resolving_latest \
  test_update_with_existing_settings_skips_setup \
  test_damaged_download_is_never_run_or_installed \
  test_unavailable_download_changes_nothing \
  test_old_release_is_refused_with_the_legacy_link \
  test_candidate_without_working_capability_help_is_refused \
  test_unsupported_architecture_downloads_nothing
do
  if [[ -n "${TEST_FILTER:-}" && "$test_name" != "$TEST_FILTER" ]]; then
    continue
  fi
  "$test_name"
  echo "ok $test_name"
done

echo "PASS install_test.sh"
