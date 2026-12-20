#!/bin/sh
set -eu
umask 077
bin=$HOME/.local/bin
state_home=${XDG_STATE_HOME:-$HOME/.local/state}
state=$state_home/comms
case $(uname -s) in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) printf 'Unsupported OS\n' >&2; exit 1 ;;
esac
case $(uname -m) in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) printf 'Unsupported CPU\n' >&2; exit 1 ;;
esac
dws=$(PATH=$PATH:$bin command -v dws) || { printf 'Install and log in to dws first\n' >&2; exit 1; }
base=${COMMS_RELEASE_BASE_URL:-https://download.hiq.earth/cli/comms/latest}
asset=comms_${os}_${arch}.tar.gz
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL "$base/$asset" -o "$tmp/$asset"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
expected=$(awk -v file="$asset" '$2 == file {print $1}' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null; then
  actual=$(sha256sum "$tmp/$asset")
else
  actual=$(shasum -a 256 "$tmp/$asset")
fi
[ -n "$expected" ] && [ "${actual%% *}" = "$expected" ] || { printf 'SHA-256 mismatch\n' >&2; exit 1; }
tar -xzf "$tmp/$asset" -C "$tmp"
mkdir -p "$bin" "$state"
chmod 700 "$state"
install -m 755 "$tmp/comms" "$bin/comms.new"
mv -f "$bin/comms.new" "$bin/comms"
"$bin/comms" skill install
service_path="$(dirname "$dws"):$bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
if [ "$os" = darwin ]; then
  plist=$HOME/Library/LaunchAgents/local.comms.plist
  mkdir -p "$(dirname "$plist")"
  cp "$tmp/launchd/local.comms.plist.in" "$plist"
  plutil -remove ProgramArguments "$plist"
  plutil -insert ProgramArguments -array "$plist"
  plutil -insert ProgramArguments.0 -string "$bin/comms" "$plist"
  plutil -insert ProgramArguments.1 -string "daemon" "$plist"
  plutil -replace EnvironmentVariables.PATH -string "$service_path" "$plist"
  plutil -replace EnvironmentVariables.XDG_STATE_HOME -string "$state_home" "$plist"
  plutil -replace StandardOutPath -string "$state/daemon.log" "$plist"
  plutil -replace StandardErrorPath -string "$state/daemon.log" "$plist"
  touch "$state/daemon.log"
  chmod 600 "$state/daemon.log"
  domain=gui/$(id -u)
  launchctl bootout "$domain/local.comms" 2>/dev/null || true
  for i in $(seq 1 60); do
    launchctl print "$domain/local.comms" >/dev/null 2>&1 || break
    sleep 0.5
  done
  launchctl bootstrap "$domain" "$plist"
else
  units=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
  mkdir -p "$units"
  cp "$tmp/systemd/comms.service" "$units/comms.service"
  mkdir -p "$units/comms.service.d"
  escape() { printf '%s' "$1" | sed 's/\\/\\\\/g;s/"/\\"/g;s/%/%%/g'; }
  printf '[Service]\nEnvironment="PATH=%s" "XDG_STATE_HOME=%s"\n' "$(escape "$service_path")" "$(escape "$state_home")" > "$units/comms.service.d/paths.conf"
  systemctl --user daemon-reload
  systemctl --user enable comms.service
  systemctl --user restart comms.service
fi
case ":$PATH:" in *":$bin:"*) ;; *) printf 'Add %s to PATH\n' "$bin" ;; esac
printf 'Installed. Run comms status\n'
