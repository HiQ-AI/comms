#!/usr/bin/env bash
# Install comms CLI, Claude Code skill and LaunchAgent for the current user.
set -euo pipefail
cd "$(dirname "$0")"

BIN_DIR="$HOME/.local/bin"
SKILL_DIR="$HOME/.claude/skills/comms"
STATE_HOME="${XDG_STATE_HOME:-$HOME/.local/state}"
STATE="$STATE_HOME/comms"
PLIST="$HOME/Library/LaunchAgents/local.comms.plist"
LABEL="local.comms"

command -v dws >/dev/null || [ -x "$BIN_DIR/dws" ] || { echo "dws not found; install and log in to dws first" >&2; exit 1; }
PYTHON="$(command -v python3)" || { echo "python3 >= 3.8 required" >&2; exit 1; }
"$PYTHON" -c 'import sys; sys.exit(sys.version_info < (3, 8))' || { echo "python3 >= 3.8 required" >&2; exit 1; }
DWS_DIR="$(dirname "$(command -v dws || echo "$BIN_DIR/dws")")"

install -d -m 700 "$STATE"
install -d "$BIN_DIR" "$SKILL_DIR" "$(dirname "$PLIST")"
install -m 755 bin/comms "$BIN_DIR/comms"
install -m 644 skills/comms/SKILL.md "$SKILL_DIR/SKILL.md"

"$PYTHON" - "$PLIST" "$PYTHON" "$BIN_DIR/comms" "$STATE_HOME" "$DWS_DIR:$BIN_DIR:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin" <<'PYTHON'
import plistlib, sys
out, python, cli, state_home, path = sys.argv[1:]
with open("launchd/local.comms.plist.in", "rb") as f:
    job = plistlib.load(f)
job["ProgramArguments"][:2] = [python, cli]
job["EnvironmentVariables"].update(PATH=path, XDG_STATE_HOME=state_home)
job["StandardOutPath"] = job["StandardErrorPath"] = state_home + "/comms/daemon.log"
with open(out, "wb") as f:
    plistlib.dump(job, f)
PYTHON
touch "$STATE/daemon.log"; chmod 600 "$STATE/daemon.log"

# bootout is asynchronous: wait for the old instance to be gone before bootstrapping.
launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
for _ in $(seq 1 60); do
  launchctl print "gui/$(id -u)/$LABEL" >/dev/null 2>&1 || break
  sleep 0.5
done
launchctl bootstrap "gui/$(id -u)" "$PLIST"
echo "installed: $BIN_DIR/comms, $SKILL_DIR/SKILL.md, $PLIST"
case ":$PATH:" in *":$BIN_DIR:"*) ;; *) echo "Add $BIN_DIR to PATH" ;; esac
echo "next: comms subscribe --group <群ID或群名> ; comms status"
