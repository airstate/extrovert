#!/bin/sh
# The dev stack, run inside the mono container (docker compose up). One `rav watch`
# covers core and the UI; ravel holds the checkout's watch lock, so a second refuses.
# Everything is exec'ed so signals reach ravel and nothing outlives a stop.
set -ef
cd "$(dirname "$0")/.."

# node_modules (a volume) holds linux binaries, separate from the host's. Install on every
# start, then again whenever the lockfile changes, so deps added from the host never go missing.
pnpm install --frozen-lockfile --prefer-offline
(
    last=$(cksum pnpm-lock.yaml)
    while sleep 2; do
        now=$(cksum pnpm-lock.yaml)
        [ "$now" = "$last" ] && continue
        last=$now
        pnpm install --frozen-lockfile --prefer-offline >/dev/null 2>&1 && echo "dev.sh: installed dependencies from the updated lockfile"
    done
) &
(cd core && go mod download)

exec rav watch dev --filter=@extrovert/core... --filter=@extrovert/ui...
