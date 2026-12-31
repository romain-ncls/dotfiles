#!/bin/sh
# Claude Code's headersHelper for the chapterhouse MCP server: prints the
# Authorization header from the key lodestar renders out of Bitwarden
# (~/.config/chapterhouse/api-key, 0600), so the key never sits in ~/.claude.json.
key=$(tr -d '\n' < "$HOME/.config/chapterhouse/api-key")
printf '{"Authorization":"Bearer %s"}\n' "$key"
