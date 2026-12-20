#!/usr/bin/env bash
# Remove what install.sh installed. Keeps ~/.local/state/comms unless --purge.
set -euo pipefail
STATE="${XDG_STATE_HOME:-$HOME/.local/state}/comms"
LABEL="local.comms"
if [ "$(uname -s)" = Linux ]; then
  units=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
  systemctl --user disable --now comms.service
  rm -f "$units/comms.service" "$units/comms.service.d/paths.conf"
  systemctl --user daemon-reload
else
  launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
  rm -f "$HOME/Library/LaunchAgents/$LABEL.plist"
fi
rm -f "$HOME/.local/bin/comms" "$HOME/.claude/skills/comms/SKILL.md"
if [ "${1:-}" = "--purge" ]; then
  rm -rf "$STATE"
  echo "removed comms and its state (subscriptions, events)"
else
  echo "removed comms; state kept in $STATE (use --purge to delete)"
fi
