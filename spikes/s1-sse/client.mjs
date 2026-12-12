// S1: consume /spike/sse for DURATION_MIN minutes, reconnecting with Last-Event-ID.
// Logs JSON lines: open/event/ping/close, with receive latency vs the server's slot time.
const url = process.argv[2];
const minutes = Number(process.argv[3] ?? 35);
const runtime = typeof Bun !== 'undefined' ? `bun ${Bun.version}` : `node ${process.versions.node}`;
const deadline = Date.now() + minutes * 60_000;
let lastId = '';
let expected = null;
const log = (o) => console.log(JSON.stringify({ t: new Date().toISOString(), runtime, ...o }));
const stats = { events: 0, gaps: 0, dups: 0, maxLagMs: 0, connections: 0, connLifetimesS: [] };

while (Date.now() < deadline) {
  const opened = Date.now();
  stats.connections++;
  try {
    const res = await fetch(url, {
      headers: { Accept: 'text/event-stream', ...(lastId ? { 'Last-Event-ID': lastId } : {}) },
      ...(typeof Bun !== 'undefined' ? { timeout: false } : {}),
      signal: AbortSignal.timeout(deadline - Date.now()),
    });
    log({ kind: 'open', status: res.status, lastId, ttfbMs: Date.now() - opened, proto: res.headers.get('alt-svc') });
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    let buf = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += value;
      let i;
      while ((i = buf.indexOf('\n\n')) >= 0) {
        const block = buf.slice(0, i);
        buf = buf.slice(i + 2);
        if (block.startsWith(':')) {
          if (block.startsWith(': open')) log({ kind: 'comment', block });
          continue;
        }
        const fields = Object.fromEntries(block.split('\n').map((l) => [l.slice(0, l.indexOf(':')), l.slice(l.indexOf(':') + 1).trim()]));
        const data = JSON.parse(fields.data);
        const id = Number(fields.id);
        if (expected !== null && id > expected) stats.gaps += id - expected;
        if (expected !== null && id < expected) stats.dups++;
        expected = id + 1;
        lastId = fields.id;
        const lagMs = Date.now() - data.slotAt;
        stats.events++;
        // Replayed slots after reconnect are expected to lag; only count live ones.
        if (data.streamAgeMs > 2000) stats.maxLagMs = Math.max(stats.maxLagMs, lagMs);
        log({ kind: 'event', id, lagMs, streamAgeMs: data.streamAgeMs });
      }
    }
    log({ kind: 'close', reason: 'eof', aliveS: (Date.now() - opened) / 1000 });
  } catch (e) {
    log({ kind: 'close', reason: String(e?.name ?? e), msg: String(e?.message ?? ''), aliveS: (Date.now() - opened) / 1000 });
  }
  stats.connLifetimesS.push(Math.round((Date.now() - opened) / 1000));
  if (Date.now() < deadline) await new Promise((r) => setTimeout(r, 500));
}
log({ kind: 'summary', ...stats });
