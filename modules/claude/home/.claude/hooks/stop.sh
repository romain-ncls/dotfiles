#!/usr/bin/env bash
# Claude Code's Stop hook (settings.json): the hub first, then notify.sh.
# The hub's hook (~/git/hub, its D23, from the hub-runner package) asks a
# session that changed one of the hub's projects since its last handoff for
# one: the session goes on to write it, so no "finished" notification yet.
# Otherwise, or without the hub, notify.sh rings as before.
input=$(cat)
hub=/usr/lib/hub-runner/hub
if [ -x "$hub" ]; then
  out=$("$hub" hook stop <<<"$input" 2>/dev/null)
  if [ -n "$out" ]; then
    printf '%s\n' "$out"
    exit 0
  fi
fi
exec bash "$HOME/.claude/hooks/notify.sh" done <<<"$input"
