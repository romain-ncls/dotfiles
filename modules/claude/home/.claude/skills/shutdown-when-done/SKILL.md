---
name: shutdown-when-done
description: Watch every Claude Code session on this machine and power the PC off once they are all done. Use when the user asks to shut down, power off or turn off the computer when the other sessions / all work / everything is finished.
---

# Shut down when every session is done

`~/.claude/skills/shutdown-when-done/shutdown-watch.sh` does the watching. It finds its own session by walking up its parents and ignores it. It counts everything else as done when, for 3 checks a minute apart, all three hold:

- every live session in `~/.claude/sessions/*.json` reports `idle`, or `shell` (its turn is over but background shells remain)
- no tool shell (`.claude/shell-snapshots/snapshot-*`) of another session is doing work, background tasks included
- no transcript under `~/.claude/projects` (subagents included) was written in the last 5 minutes

A tool shell running nothing but shells and `WAIT_CMDS` (by default `sleep gh timeout tail head cut grep jq sed awk tr tee cat`) only waits on something outside the PC, such as `until gh pr view …; do sleep 600; done` or `gh event listen` on a pull request. It is not work, so it doesn't keep the PC on. The dry run lists these shells under `NOT COUNTED`. Powering off ends those waits along with their sessions.

Then it sends a desktop notification and waits 2 minutes. It checks once more and runs `systemctl poweroff`. If a session wakes up in between, it cancels and goes back to watching.

## Steps

1. Dry run: `~/.claude/skills/shutdown-when-done/shutdown-watch.sh --once`. It exits non-zero if logind would prompt for poweroff; report that and stop. Otherwise, use its output and `ListAgents` to tell the user which sessions are running and what each one is doing.
2. Start the watcher with the Bash tool, `run_in_background: true`, running the same script without `--once`. It has to stay a child of this session, which is also how it gets cancelled.
3. Report the following:
   - what is keeping the PC on right now, and which waits are not counted (say what each waits for, so the user can tell if one should hold the PC)
   - the rule above
   - the log, `$XDG_RUNTIME_DIR/claude-shutdown-watch.log` (one line per state change)
   - how to cancel: ask to stop it, which is `TaskStop` on the task, or close this session
   - a session blocked on a question or a permission prompt probably reports `idle`, so it counts as done
   - this session must stay open

To tune it, set `INTERVAL`, `STABLE`, `QUIET_MIN`, `GRACE` (seconds), `LOG` or `WAIT_CMDS` in the environment. `WAIT_CMDS=""` counts every running tool shell as work.
