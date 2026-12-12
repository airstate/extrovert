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
