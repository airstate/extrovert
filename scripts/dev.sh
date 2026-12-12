#!/bin/sh
# The dev stack, run inside the mono container (docker compose up). One `rav watch`
# covers core and the UI; ravel holds the checkout's watch lock, so a second refuses.
# Everything is exec'ed so signals reach ravel and nothing outlives a stop.
set -ef
cd "$(dirname "$0")/.."

# node_modules holds linux binaries in here; install once per fresh volume.
[ -d node_modules/.pnpm ] || pnpm install --frozen-lockfile
(cd core && go mod download)

exec rav watch dev --filter=@extrovert/core... --filter=@extrovert/ui...
