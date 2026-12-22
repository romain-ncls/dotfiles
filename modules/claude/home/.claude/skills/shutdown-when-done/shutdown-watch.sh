#!/usr/bin/env bash
# Powers the PC off once every other Claude Code session on it is done.
# Done = every live peer session's turn is over (status "idle", or "shell":
# over, with background shells left), none of their tool shells (foreground or
# background) is doing work, and no transcript (subagents included) was written
# for QUIET_MIN minutes. A tool shell that only waits on something outside this
# PC, such as a pull request or CI, is not work: see WAIT_CMDS. Held for STABLE
# checks, then a warning, GRACE seconds, one last check, and poweroff.
# Usage: shutdown-watch.sh [--once]   (--once: print the verdict, never power off)

CLAUDE_DIR=${CLAUDE_CONFIG_DIR:-$HOME/.claude}
INTERVAL=${INTERVAL:-60}
STABLE=${STABLE:-3}
QUIET_MIN=${QUIET_MIN:-5}
GRACE=${GRACE:-120}
LOG=${LOG:-${XDG_RUNTIME_DIR:-/tmp}/claude-shutdown-watch.log}
# A tool shell running nothing but shells and these commands only waits, e.g.
# `until gh pr view …; do sleep 600; done` or `gh event listen …`: it would keep
# the PC on until someone reviews the PR. WAIT_CMDS="" counts every shell as work.
WAIT_CMDS=${WAIT_CMDS-"sleep gh timeout tail head cut grep jq sed awk tr tee cat"}

# The Claude session running this script: the nearest ancestor with a session file.
SELF_PID=""
p=$$
while [ "${p:-0}" -gt 1 ]; do
  [ -e "$CLAUDE_DIR/sessions/$p.json" ] && { SELF_PID=$p; break; }
  p=$(ps -o ppid= -p "$p" | tr -d ' ')
done
SELF_SESSION=$([ -n "$SELF_PID" ] && jq -r .sessionId "$CLAUDE_DIR/sessions/$SELF_PID.json")

descendants() {
  ps -eo pid=,ppid= | awk -v root="$1" '{ parent[$1] = $2 } END {
    for (p in parent) { q = p; while (q in parent && q != root && q > 1) q = parent[q]; if (q == root) print p }
  }'
}

# The tool shells of the other sessions (this session's own are left out).
other_shells() {
  local mine
  mine=$([ -n "$SELF_PID" ] && descendants "$SELF_PID" | sort)
  pgrep -f '\.claude/shell-snapshots/snapshot-' | sort | comm -23 - <(echo "$mine")
}

shell_cmd() { ps -o args= -p "$1" | grep -o "eval '[^']*" | cut -c7-120; }

# True when everything running under tool shell $1 is a shell or in WAIT_CMDS.
only_waits() {
  [ -n "$WAIT_CMDS" ] || return 1
  local c
  for c in $(ps -o comm= -p "$(descendants "$1" | paste -sd,)" 2>/dev/null); do
    case " bash sh dash zsh fish $WAIT_CMDS " in *" $c "*) ;; *) return 1 ;; esac
  done
}

# Prints the reasons the machine is still busy; prints nothing when all is over.
busy_reasons() {
  local f pid name status
  for f in "$CLAUDE_DIR"/sessions/*.json; do
    [ -e "$f" ] || continue
    pid=$(jq -r .pid "$f" 2>/dev/null) || continue
    [ "$pid" = "$SELF_PID" ] && continue
    kill -0 "$pid" 2>/dev/null || continue
    name=$(jq -r '.name // .sessionId' "$f")
    status=$(jq -r '.status // "unknown"' "$f")
    # "shell": the turn is over but background shells remain; they are judged below.
    case $status in idle | shell) ;; *) echo "session $name ($pid) is $status" ;; esac
  done

  for pid in $(other_shells); do
    only_waits "$pid" || echo "tool shell $pid still running: $(shell_cmd "$pid")"
  done

  find "$CLAUDE_DIR/projects" -type f -mmin -"$QUIET_MIN" 2>/dev/null | grep -v "${SELF_SESSION:-^$}" |
    sed "s|^$CLAUDE_DIR/projects/|transcript written <${QUIET_MIN}m ago: |"
}

# The tool shells left out because they only wait.
waiting_shells() {
  local pid
  for pid in $(other_shells); do
    only_waits "$pid" && echo "tool shell $pid only waits: $(shell_cmd "$pid")"
  done
}

log() { echo "$(date '+%F %T') $*" | tee -a "$LOG"; }

can=$(busctl call org.freedesktop.login1 /org/freedesktop/login1 org.freedesktop.login1.Manager CanPowerOff 2>&1)
if [ "$can" != 's "yes"' ]; then
  echo "this user cannot power off without a prompt (logind CanPowerOff: $can)" >&2
  exit 1
fi
[ -n "$SELF_PID" ] || echo "warning: not run from a Claude session, every session counts" >&2

if [ "$1" = --once ]; then
  echo "self: ${SELF_PID:-none} ${SELF_SESSION}"
  reasons=$(busy_reasons)
  if [ -n "$reasons" ]; then echo "BUSY:"; echo "$reasons"; else echo "ALL OVER"; fi
  waits=$(waiting_shells)
  [ -z "$waits" ] || { echo "NOT COUNTED:"; echo "$waits"; }
  exit 0
fi

log "watcher started (self ${SELF_PID:-none}), log at $LOG"
calm=0
last=""
while :; do
  reasons=$(busy_reasons)
  waits=$(waiting_shells)
  if [ -n "$reasons" ]; then
    calm=0
    summary=$(echo "$reasons" | grep -v '^transcript' ; echo "$reasons" | grep -c '^transcript' | sed 's/^/transcripts recently written: /'; [ -z "$waits" ] || echo "not counted: $waits")
    [ "$summary" != "$last" ] && log "busy: $(echo "$summary" | paste -sd ';')"
    last=$summary
  else
    calm=$((calm + 1))
    log "all quiet ($calm/$STABLE)${waits:+, not counted: $(echo "$waits" | paste -sd ';')}"
    last=""
    if [ "$calm" -ge "$STABLE" ]; then
      log "everything is over, powering off in ${GRACE}s"
      notify-send -u critical "Claude sessions are done" "Powering off in $((GRACE / 60)) minutes. Stop the watcher to cancel." 2>/dev/null
      sleep "$GRACE"
      reasons=$(busy_reasons)
      if [ -n "$reasons" ]; then
        log "a session woke up during the grace period, not powering off: $(echo "$reasons" | head -1)"
        notify-send "Poweroff cancelled" "A Claude session became busy again." 2>/dev/null
        calm=0
      else
        log "powering off"
        systemctl poweroff
        exit 0
      fi
    fi
  fi
  sleep "$INTERVAL"
done
