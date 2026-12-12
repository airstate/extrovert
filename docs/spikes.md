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
