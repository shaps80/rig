#!/bin/sh
# Install only Rig. RIG_BIN_DIR selects an isolated destination without PATH edits.
set -eu
case $(uname -s) in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "Unsupported OS" >&2; exit 1 ;;
esac
case $(uname -m) in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) echo "Unsupported CPU" >&2; exit 1 ;;
esac
base=https://github.com/shaps80/rig/releases
asset=rig-${os}-${arch}
dir=${RIG_BIN_DIR:-"$HOME/.local/bin"}
mkdir -p "$dir"
if [ -e "$dir/rig" ] || [ -L "$dir/rig" ]; then
  echo "$dir/rig already exists. Use 'rig update self' for an existing Rig installation." >&2
  exit 1
fi
tmp=$(mktemp -d "$dir/.rig.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
fetch() { curl -fsSL --retry 2 --connect-timeout 10 --max-time 120 "$1" -o "$2"; }
fetch "$base/latest/download/checksums.txt?check=$(date +%s)" "$tmp/sums"
version=$(sed -n '1s/^# \(v[0-9]*\.[0-9]*\.[0-9]*\)$/\1/p' "$tmp/sums")
[ -n "$version" ] || { echo "Invalid release" >&2; exit 1; }
fetch "$base/download/$version/$asset" "$tmp/rig"
expected=$(awk -v file="$asset" '$2==file {print $1}' "$tmp/sums")
if command -v sha256sum >/dev/null; then
  actual=$(sha256sum "$tmp/rig")
else
  actual=$(shasum -a 256 "$tmp/rig")
fi
[ "${actual%% *}" = "$expected" ] || { echo "Checksum mismatch" >&2; exit 1; }
chmod 755 "$tmp/rig"
[ "$("$tmp/rig" --version)" = "rig $version" ]
ln "$tmp/rig" "$dir/rig"
echo "Installed Rig $version to $dir/rig"
run="\"$dir/rig\""
if [ -z "${RIG_BIN_DIR:-}" ]; then
  case ":${PATH:-}:" in
    *:"$dir":*) if [ "$(command -v rig)" = "$dir/rig" ]; then run=rig; fi ;;
    *)
      case "${SHELL:-}" in
        */zsh) file=${ZDOTDIR:-$HOME}/.zshrc ;;
        */bash) file=$HOME/.bashrc; if [ "$os" = darwin ]; then file=$HOME/.bash_profile; fi ;;
        */fish) file= ;;
        *) file=$HOME/.profile ;;
      esac
      line='export PATH="$HOME/.local/bin:$PATH"'
      if [ -n "$file" ]; then
        if ! grep -Fqx "$line" "$file" 2>/dev/null; then
          printf '\n%s\n' "$line" >> "$file"
          echo "Added ~/.local/bin to PATH in $file"
        fi
      else
        echo 'Run fish_add_path ~/.local/bin to enable Rig in fish.'
      fi ;;
  esac
fi
if [ "$run" = rig ]; then
  echo "Run 'rig install' to get started."
else
  printf 'To get started, run\n  %s install\n' "$run"
fi
