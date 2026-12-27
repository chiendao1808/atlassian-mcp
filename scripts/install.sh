#!/usr/bin/env bash
# Installs or updates atlassian-mcp on Linux amd64, then starts "atlassian-mcp setup".
#   curl -fsSL https://github.com/chiendao1808/atlassian-mcp/releases/latest/download/install.sh | bash
# Bash runs a piped script while it still arrives. Only the last line starts the work, so an
# incomplete download changes nothing.
set -euo pipefail

stage=""
line_open=""

cleanup() {
  [[ -z "$stage" ]] || rm -rf "$stage"
  stage=""
}

# Prints each argument on its own line and stops.
die() {
  [[ -z "$line_open" ]] || echo
  printf '%s\n' "$@" >&2
  exit 1
}

fetch() {
  curl -fsL --proto '=https' --connect-timeout 15 --max-time 600 -o "$2" "$1" ||
    die "Cannot download from github.com. Nothing was installed." \
      "Check your internet connection or proxy, then run the install command again."
}

main() {
  local release_tag="" tag_pattern='^v[0-9]+[.][0-9]+[.][0-9]+([-+][A-Za-z0-9.+-]+)?$'
  while [[ $# -gt 0 ]]; do
    [[ "$1" == --release-tag ]] || die "Unknown option: $1. The only option is --release-tag v1.2.3."
    [[ "${2:-}" =~ $tag_pattern ]] || die "--release-tag must look like v1.2.3. Nothing was installed."
    release_tag="$2"
    shift 2
  done
  case "$(uname -s) $(uname -m)" in
    "Linux x86_64" | "Linux amd64") ;;
    *) die "This installer supports only Linux amd64. Nothing was installed." ;;
  esac

  local bin_dir="$HOME/.local/bin"
  local installed="$bin_dir/atlassian-mcp"
  mkdir -p "$bin_dir"
  trap cleanup EXIT
  # The new program is prepared next to the old one, so that replacing it is only a rename.
  stage="$(mktemp -d "$bin_dir/.atlassian-mcp.XXXXXX")"

  local tag="$release_tag"
  if [[ -z "$tag" ]]; then
    fetch "https://api.github.com/repos/chiendao1808/atlassian-mcp/releases/latest" "$stage/latest.json"
    tag="$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$stage/latest.json")"
    [[ "$tag" =~ $tag_pattern ]] || die "Cannot download from github.com. Nothing was installed." \
      "Check your internet connection or proxy, then run the install command again."
  fi
  local version="${tag#v}"
  local asset="atlassian-mcp_${version}_linux_amd64"
  local base_url="https://github.com/chiendao1808/atlassian-mcp/releases/download/$tag"
  local candidate="$stage/atlassian-mcp"

  printf 'Downloading atlassian-mcp %s ...' "$tag"
  line_open=yes
  fetch "$base_url/$asset" "$candidate"
  fetch "$base_url/atlassian-mcp_${version}_checksums.txt" "$stage/checksums.txt"
  echo " done"

  printf 'Checking the download ...'
  local expected actual
  # A missing or repeated entry never equals one checksum.
  expected="$(awk -v name="$asset" '$2 == name || $2 == "*" name { print $1 }' "$stage/checksums.txt")"
  actual="$(sha256sum <"$candidate")"
  [[ "$expected" == "${actual%% *}" ]] || die "The download is damaged or was changed. Nothing was installed." \
    "Run the install command again. If this repeats, tell the maintainer."
  echo " done"
  line_open=""

  # Older programs do not know "setup" and would start a server. Only --help is safe to ask.
  local help newline=$'\n'
  local -a refusal=("atlassian-mcp $tag does not support this installer. Nothing was changed.")
  chmod 755 "$candidate"
  if ! help="$(timeout -k 2 20 "$candidate" --help </dev/null 2>/dev/null)" ||
    [[ "$newline$help$newline" != *"${newline}Capabilities: setup$newline"* ]]; then
    [[ -z "$release_tag" ]] || refusal+=("To get the latest release, run the install command without --release-tag.")
    die "${refusal[@]}" "To install $tag, use the old installer with --release-tag $tag:" \
      "  https://raw.githubusercontent.com/chiendao1808/atlassian-mcp/v1.1.0/scripts/install-from-remote.sh"
  fi

  mv -fT "$candidate" "$installed"
  cleanup

  if [[ -e "$HOME/.atlassian-mcp/credentials.json" ]]; then
    echo "Updated atlassian-mcp to $tag. Your settings were not changed."
    echo "Close and reopen your agents to use the new version."
    if [[ "$(command -v atlassian-mcp || :)" == "$installed" ]]; then
      echo "To change settings or add an agent, run: atlassian-mcp setup"
    else
      echo "To change settings or add an agent, run: ~/.local/bin/atlassian-mcp setup"
    fi
    return
  fi
  echo "Installed $installed"
  echo
  "$installed" setup
}

main "$@"
