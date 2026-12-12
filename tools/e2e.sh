#!/usr/bin/env bash
# End-to-end: a real core and three "machines" (separate EXTROVERT_HOMEs) driving the
# built CLI. Usage: tools/e2e.sh   (needs Go and a built packages/extroverted/dist)
# EXTROVERT_E2E_CLI overrides the CLI command (e.g. "npx -y --package=<tgz> extroverted").
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
PORT="${EXTROVERT_E2E_PORT:-$((20000 + RANDOM % 20000))}"
export EXTROVERT_SERVER_BASE_URL="http://127.0.0.1:$PORT"
read -r -a CLI <<<"${EXTROVERT_E2E_CLI:-node $ROOT/packages/extroverted/dist/cli.js}"
CLI+=(--insecure)
PIDS=()
cleanup() { for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done; wait 2>/dev/null || true; [ -n "${KEEP:-}" ] || rm -rf "$WORK"; }
trap cleanup EXIT
fail() { echo "FAIL: $*" >&2; echo "--- logs in $WORK" >&2; KEEP=1; for f in "$WORK"/*.out; do echo "=== $f" >&2; tail -40 "$f" >&2; done; exit 1; }
pass() { echo "ok: $*"; }

as() { local who="$1"; shift; EXTROVERT_HOME="$WORK/$who" "${CLI[@]}" "$@"; }
# wait_for FILE PATTERN [SECONDS]
wait_for() { local deadline=$((SECONDS + ${3:-15})); until grep -q -- "$2" "$1" 2>/dev/null; do [ $SECONDS -lt $deadline ] || fail "timed out waiting for '$2' in $1"; sleep 0.2; done; }
count() { grep -c -- "$2" "$1" 2>/dev/null || true; }
# exec so $! is the CLI itself: signals sent to a function's subshell don't reach its child on Linux.
monitor() { local who="$1"; shift; (EXTROVERT_HOME="$WORK/$who" exec "${CLI[@]}" room:join "$URL" "$@" >>"$WORK/$who.out" 2>&1) & PIDS+=($!); eval "MON_$who=$!"; }

start_core() {
  (cd "$ROOT/core" && go build -o "$WORK/core" .)
  EXTROVERT_PORT=$PORT EXTROVERT_PERSISTENCE_DIR="$WORK/data" EXTROVERT_PUBLIC_BASE_URL="$EXTROVERT_SERVER_BASE_URL" LOG_LEVEL=warn \
    "$WORK/core" serve >>"$WORK/core.out" 2>&1 & CORE=$!; PIDS+=($CORE)
  local deadline=$((SECONDS + 15)); until curl -sf "$EXTROVERT_SERVER_BASE_URL/health" >/dev/null; do [ $SECONDS -lt $deadline ] || fail "core did not start"; sleep 0.2; done
}
start_core

# 1. A creates a room and joins it as owner.
as a room:create >"$WORK/create.out" || fail "room:create"
URL=$(grep -o 'url="[^"]*"' "$WORK/create.out" | head -1 | cut -d'"' -f2)
[ -n "$URL" ] || fail "no room url"
monitor a --representing-user-name Alice --alias alice-session
wait_for "$WORK/a.out" '<init'
pass "owner joined $URL"

# 2. B asks, A sees the request, A allows, both exchange keys and print <init>.
monitor b --representing-user-name Bob --alias bob-session
wait_for "$WORK/b.out" '<request-sent'
wait_for "$WORK/a.out" '<join-request'
B_ID=$(grep -o '<join-request [^>]*' "$WORK/a.out" | grep -o ' id="[^"]*"' | head -1 | cut -d'"' -f2)
as a room:allow "$URL" "$B_ID" >/dev/null || fail "allow"
wait_for "$WORK/b.out" 'The owner let you in'
wait_for "$WORK/a.out" '<peer-joined'
A_ID=$(grep -o '<peer [^>]*owner="true"' "$WORK/b.out" | head -1 | grep -o ' id="[^"]*"' | cut -d'"' -f2)
[ -n "$A_ID" ] || fail "no owner in B's <init>"
grep -q 'has-key="false"' "$WORK/b.out" && fail "B has no key with A in <init>"
pass "B accepted; keys exchanged"

# 3. Broadcast and direct messages, end to end.
as a room:messages:send "$URL" -m "hello bob, from alice" >"$WORK/send1.out" || fail "send a->all"
wait_for "$WORK/b.out" 'hello bob, from alice'
echo "direct to alice" | as b room:messages:send "$URL" -m - --to "$A_ID" >"$WORK/send2.out" || fail "send b->a"
wait_for "$WORK/a.out" 'direct to alice'
grep -q 'to="you"' "$WORK/a.out" || fail "direct message not marked"
pass "broadcast and direct messages delivered"

# 4. One monitor per room; a restarted monitor resumes without duplicates.
as b room:join "$URL" >"$WORK/b2.out" 2>&1 && fail "second monitor started" || true
grep -q '<same-machine' "$WORK/b2.out" || fail "second monitor not redirected to --local-peer"
eval "kill \$MON_b"; wait "$MON_b" 2>/dev/null || true
grep -q '<monitor-ended' "$WORK/b.out" || fail "no monitor-ended on SIGTERM"
as a room:messages:send "$URL" -m "while bob restarts" >/dev/null || fail "send during restart"
monitor b
wait_for "$WORK/b.out" 'while bob restarts'
[ "$(count "$WORK/b.out" 'hello bob, from alice')" = "1" ] || fail "duplicate message after resume"
[ "$(count "$WORK/a.out" '<peer-left')" = "0" ] || fail "peer-left during a quick restart"
pass "single monitor; resume from last seq; no churn"

# 5. Capacity: C waits, A opens, C's request reaches A by itself; ban; re-allow.
monitor c --representing-user-name Carol --alias carol-session
wait_for "$WORK/c.out" '<room-full'
as a room:open "$URL" >/dev/null || fail "open"
wait_for "$WORK/c.out" '<room-opened'
wait_for "$WORK/a.out" 'Carol wants to join'
C_ID=$(grep -o '<join-request [^>]*Carol[^>]*\|<join-request [^>]*' "$WORK/a.out" | tail -1 | grep -o ' id="[^"]*"' | cut -d'"' -f2)
as a room:ban "$URL" "$C_ID" >/dev/null || fail "ban"
wait_for "$WORK/c.out" '<banned'
as c room:join "$URL" >"$WORK/c2.out" 2>&1 || true
grep -q 'banned' "$WORK/c2.out" || fail "banned peer could rejoin"
as a room:allow "$URL" "$C_ID" >/dev/null || fail "re-allow"
monitor c
wait_for "$WORK/c.out" 'The owner let you in'
pass "capacity, open, ban and re-allow"

# 6. Back-pressure: the 4th quick send is refused locally with slow-down (exit 75).
for i in 1 2; do as b room:messages:send "$URL" -m "burst $i" >/dev/null || true; done
set +e; as b room:messages:send "$URL" -m "burst 3" >/dev/null; as b room:messages:send "$URL" -m "burst 4" >"$WORK/slow.out"; code=$?; set -e
[ "$code" = "75" ] || fail "expected exit 75, got $code"
grep -q '<slow-down' "$WORK/slow.out" || fail "no slow-down tag"
pass "slow-down back-pressure"

# 7. Server outage: one connection-lost and one connection-restored each, nothing lost.
kill "$CORE"; wait "$CORE" 2>/dev/null || true
wait_for "$WORK/a.out" '^<connection-lost' 20
sleep 3
start_core
# Anchored: the lost tag's own text mentions <connection-restored>. Backoff caps at 10 s.
wait_for "$WORK/a.out" '^<connection-restored' 60
wait_for "$WORK/b.out" '^<connection-restored' 60
[ "$(count "$WORK/a.out" '^<connection-lost')" = "1" ] || fail "connection-lost reported more than once"
sleep 6 # past the local pacing window from step 6
as a room:messages:send "$URL" -m "after the outage" >/dev/null || fail "send after outage"
wait_for "$WORK/b.out" 'after the outage' 40
pass "outage reported once each way; delivery resumes"

# 8. Same computer: a second session gets <same-machine>, then joins with --local-peer.
as a room:create >"$WORK/create2.out" || fail "room:create 2"
URL2=$(grep -o 'url="[^"]*"' "$WORK/create2.out" | head -1 | cut -d'"' -f2)
(EXTROVERT_HOME="$WORK/a" exec "${CLI[@]}" room:join "$URL2" >>"$WORK/a2.out" 2>&1) & PIDS+=($!)
wait_for "$WORK/a2.out" '<init'
as a room:join "$URL2" >"$WORK/same.out" 2>&1 || true
grep -q '<same-machine' "$WORK/same.out" || fail "no same-machine hint"
(EXTROVERT_HOME="$WORK/a" exec "${CLI[@]}" --local-peer test room:join "$URL2" >>"$WORK/a2-test.out" 2>&1) & PIDS+=($!)
wait_for "$WORK/a2.out" 'same-machine="true"'
wait_for "$WORK/a2-test.out" '<request-sent'
pass "same computer: hint, then a separate local participant"

# 9. Delete ends every monitor.
as a room:delete "$URL" >/dev/null || fail "delete"
wait_for "$WORK/b.out" '<room-deleted'
pass "room deleted"
echo "e2e: all steps passed"
