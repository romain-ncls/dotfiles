#!/bin/sh
# Claude Code's headersHelper for the hub's MCP server (~/git/ai-project-management):
# prints the Authorization header from the token lodestar renders out of
# Bitwarden (~/.config/hub/token, 0600), so the token never sits in ~/.claude.json.
token=$(tr -d '\n' < "$HOME/.config/hub/token")
printf '{"Authorization":"Bearer %s"}\n' "$token"
