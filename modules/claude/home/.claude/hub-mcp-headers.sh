#!/bin/sh
# Claude Code's headersHelper for the hub's MCP server (~/git/ai-project-management):
# prints the Authorization header from the token lodestar renders out of
# Bitwarden (~/.config/hub/token, 0600), so the token never sits in ~/.claude.json.
# A session the hub's runner started has HUB_JOB set: the job id goes along,
# so its cards and questions find their way back to the job.
token=$(tr -d '\n' < "$HOME/.config/hub/token")
case $HUB_JOB in
  ''|*[!0-9]*) printf '{"Authorization":"Bearer %s"}\n' "$token" ;;
  *) printf '{"Authorization":"Bearer %s","X-Hub-Job":"%s"}\n' "$token" "$HUB_JOB" ;;
esac
