#!/bin/sh
# Claude Code's headersHelper for the hub's MCP server (~/git/hub):
# prints the Authorization header from the token lodestar renders out of
# Bitwarden (~/.config/hub/token, 0600), so the token never sits in ~/.claude.json.
# A session the hub's runner started has HUB_JOB set: the job id goes along,
# so its cards and questions find their way back to the job. The host's
# name goes along too: the hub counts tool calls per PC (hub's D26).
token=$(tr -d '\n' < "$HOME/.config/hub/token")
host=$(uname -n)
case $HUB_JOB in
  ''|*[!0-9]*) printf '{"Authorization":"Bearer %s","X-Hub-Host":"%s"}\n' "$token" "$host" ;;
  *) printf '{"Authorization":"Bearer %s","X-Hub-Host":"%s","X-Hub-Job":"%s"}\n' "$token" "$host" "$HUB_JOB" ;;
esac
