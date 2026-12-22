#!/usr/bin/env bash
# Runs lodestar as a user would, on a terminal and with a real sudo password,
# in a throwaway Arch container, and checks its prompts: how often it asks
# for the password, and that a question comes after what it asks about. Needs
# Docker and network access. LODESTAR=path tests that binary instead.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [[ -n ${LODESTAR:-} ]]; then
	cp "$LODESTAR" "$tmp/lodestar"
else
	(cd "$here/../pkg" && CGO_ENABLED=0 go build -o "$tmp/lodestar" .)
fi
docker run --rm --memory 2g \
	-v "$tmp/lodestar:/usr/local/bin/lodestar:ro" \
	-v "$here/container/prompts:/prompts:ro" \
	archlinux:base-devel bash /prompts/inside.sh
