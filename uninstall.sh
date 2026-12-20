#!/usr/bin/env bash
# Remove what install.sh installed. Keeps ~/.local/state/comms unless --purge.
set -euo pipefail
STATE="${XDG_STATE_HOME:-$HOME/.local/state}/comms"
LABEL="local.comms"
launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/$LABEL.plist" "$HOME/.local/bin/comms"
rm -rf "$HOME/.claude/skills/comms"
if [ "${1:-}" = "--purge" ]; then
  rm -rf "$STATE"
  echo "removed comms and its state (subscriptions, events)"
else
  echo "removed comms; state kept in $STATE (use --purge to delete)"
fi
