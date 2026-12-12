# Phase 0 spike results

## S2 — Claude Code Monitor delivery (2026-12-12, Claude Code with Opus 5.5, driven via cmux)

Setup: `spikes/s2-monitor/emit.mjs` writes three multi-line XML blocks (each in one `write()`), then a
`<monitor-ended>` block and exits after 120 s. A fresh Claude Code session ran it under the Monitor tool.

- **Each block arrived as one notification**, intact and in order. They aren't split per line, so the CLI can print
  multi-line XML events.
- **The harness drops blank lines** (`hello.\n\n```` ` arrived as `hello.\n```` `). Nothing in the format may depend
  on a blank line. The prose and the fence stay on their own lines instead.
- The harness wraps the text in `<event>` and entity-escapes it (`&lt;message&gt;`). The model still reads it fine.
- **When the process exits, there's no separate exit notification.** The last output is delivered inside the
  completion notification (`status: completed`, "stream ended") without an exit code. So `<monitor-ended>` has to be
  printed by the CLI itself, and it reaches Claude.

## S3 — contract codegen (pass)

- `schema/**/*.json` (2020-12, no `oneOf`) is the source. `tools/schema-gen/gen.mjs` emits:
  - Go structs via `github.com/atombender/go-jsonschema@v0.24.1 --only-models`. The module path is `atombender`;
    `omissis` fails `go run` with a module-path mismatch. A `$ref` across files works.
  - An embedded copy in `core/api/schema/`, validated by `santhosh-tekuri/jsonschema/v6` with `AssertFormat()`.
  - TS types via `json-schema-to-typescript` 16, from one synthetic root so shared types are declared once. A custom
    `$ref` resolver maps `https://extroverted.airstate.dev/schema/*` to local files, so nothing is fetched.
  - Ajv 8.20 standalone ESM validators. Ajv still emits `require()` for `ucs2length` and `ajv-formats` (ajv#2598).
    The generator rewrites those into `import`s so tsdown can inline them.
- **Same errors on both sides:** Go and the bundled CLI report identical `(pointer, keyword)` pairs for the 6 parity
  cases (`core/api/schema_test.go`, `spikes/s3-contract/probe.ts`).
- **One self-contained file:** the bundle is 31 KB, has no runtime `require` and no `node_modules`, and runs on node
  22.24, node 24.12 and bun 1.3.8.
- **Deterministic:** a second run of the generator produces no diff.

## S4 — crypto (pass)

- `packages/extroverted/src/crypto/{encode,identity,kx,ratchet}.ts` implement the reviewed spec on noble v2.5.
- 18 vitest cases cover:
  - a one-sided start
  - a simultaneous start (it converges without extra offers)
  - a replayed offer, which is ignored
  - recovery from lost state through `atLeast`
  - a tampered, misaddressed or re-keyed identity
  - room and server binding
  - message replay, reordering with gap reporting, and unchanged state when decryption fails
  - a forged sender, recipient or room
  - the 1-hour grace period for the previous epoch
  - a counter jump past `MAX_SKIPPED`, refused before any key is derived (flagged by the automated security review)
- `schema/vectors/v1.json` pins every byte layout. Go (`core/auth`) reproduces the machine ids, fingerprints and
  HTTP signing bytes, and verifies the signature, using only the standard library.

## S5 — runners (pass)

Times are for `--help` on macOS against `extroverted@0.1.4` from the registry, cold then warm:

| Runner | Cold | Warm |
|---|---|---|
| `npx -y` | 2.1 s | 0.77 s |
| `pnpm dlx` | 0.5 s | 0.29 s |
| `bun x` | 0.56 s | 0.06 s |

- A local tarball works with `npx --package=<tgz> extroverted` and with `pnpm dlx <tgz>`. `bun x` can't run a
  tarball, so release candidates get tested from the registry under the `next` dist-tag.
- With a read-only `$HOME`, npx fails inside npm itself (EACCES on its cache) before our code runs. The CLI only needs
  a clear error when `EXTROVERT_HOME` isn't writable.

## S6 — UI embed, server-rendered content, dev proxy (pass)

- Go renders page markdown with goldmark and injects it into `index.html`, at `<!--extrovert:ssr-->` and as
  `window.__EXTROVERT__`. React (Vite 8, Tailwind 4, wouter, shadcn/ui) mounts over it.
- **Production** (`Dockerfile-core` has a node stage that builds the UI into `core/web/dist`, which gets embedded):
  - `curl` on `/r/<key>` with no JS shows the heading, the command and the copyable join message.
  - A Claude Code WebFetch of `https://extroverted.airstate.dev/r/webfetch-probe` read the heading, the command and
    the full join message with production URLs, and reported "plain server HTML, not an unrendered JavaScript shell".
  - The fetching agent treated the join message as something to suggest, not to act on. That's the correct
    behavior; the skill and `/instructions` act only when the human pastes the message.
- **Dev:** one `mono` container runs a single `rav watch dev` over core and the UI. Core fetches Vite's transformed
  `index.html` and injects into it, and proxies modules and the HMR websocket.
  - Vite's `hmr.path=/__vite_hmr` and `clientPort` point to core's published port.
  - In Chrome, the console showed `[vite] connected` through core, and an edit hot-updated the page with no reload.
- **Pitfalls found and fixed:**
  - Goldmark drops raw HTML, so the copy box is a fenced block.
  - Vite's `emptyOutDir` deletes `.gitkeep`; a plugin recreates it.
  - Ravel rejects outputs outside a package, so `ui#build` uses `cache:false`.
  - The container's pnpm install leaked its store into the repo and rewrote the host's per-package `node_modules`
    symlinks. The fix gives the store and every workspace `node_modules` its own volume.
- **CI's deploy smoke test passed against the old instance.** `railway up --ci` returned before the new build was
  live. Phase 6 fix: `/health` reports the commit SHA, and CI waits for it.

## S1 — SSE through Railway's edge (2026-12-12, 35-minute run; pass with required mitigations)

Setup: `/spike/sse` on production (behind `EXTROVERT_SPIKES`) sends headers at once, a `:ping` every 15 s, and an
event every 30 s, with `Cache-Control: no-cache, no-transform` and `X-Accel-Buffering: no`. Clients
(`spikes/s1-sse/client.mjs`) ran under node 24.12 and bun 1.3.8 with a hand-written parser. Logs are in
`spikes/s1-sse/*.log`.

- **No buffering.** Every live event arrived 0.45–0.6 s after its slot (that's the server's 1 s tick), with a 1 s
  worst case. TTFB was about 1.1 s. The edge talks HTTP/1.1 to the origin and sets `X-Real-IP` (the client IP) and
  `X-Forwarded-For`.
- **The edge drops streams without warning, earlier than the documented 15 minutes.** Node's first stream ended after
  11.2 min with `TypeError: terminated`. It reconnected with `Last-Event-ID` in 1.9 s, and the replay arrived with no
  gap.
- **Bun never noticed the same drop.** Its stream went silent at 16:14:30 (about 10 min in) and stayed silent with no
  error for 20+ minutes: a half-open connection. With `timeout:false`, Bun's fetch waits forever.
  - **Required:** a client-side liveness watchdog. Abort and reconnect when nothing arrives (pings included) for
    45 s. The same signal drives `<connection-lost>`.
- **Deploys.** The deploy at 16:30 cut Node's stream. The first reconnect got **502 after 16 s** while Railway
  swapped instances. The retry 1 s later succeeded with no gap.
  - **Required:** treat 502/503/504 and network errors as retryable, with backoff. Only 4xx is final.
- **Conclusion:** SSE over Railway works, provided the client has a watchdog, resumes with `Last-Event-ID`, and
  retries 5xx. The server's own 10-minute rollover stays, because it bounds the damage from half-open connections the
  server can't see. A WebSocket fallback isn't needed.

## S7: does Claude keep restarting the Monitor?

**Pass, local half.** A Claude Code session (Opus 5.5) was given the skill's restart wording
and a stub `room:join` that exits every 5 minutes with `<monitor-ended>`. The stub started 11
times between 16:24:47 and 17:15:16 UTC, about every 5 minutes 3 seconds: 10 automatic
restarts in a row, none prompted by a person, with no gaps. The real CLI showed the same
behavior in the agent run (`docs/e2e-agent-run.md`, scenario 4).

**Cloud half: not run.** I can't start a Claude Code cloud session from here. To check it,
allowlist `extroverted.airstate.dev` in a cloud environment and ask the session to join a room
created locally. Pass: `<init>` and messages arrive within a second or two.
