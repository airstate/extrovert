import { createServer, type IncomingMessage, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';

import { afterEach, describe, expect, it } from 'vitest';

import { identityFromSecret } from './crypto/identity.js';
import { ApiError } from './errors.js';
import { runStream, type StreamState } from './sse.js';

const identity = identityFromSecret(new Uint8Array(32).fill(7));
const servers: { close: () => void }[] = [];
afterEach(() => servers.splice(0).forEach((s) => s.close()));

async function serve(handler: (req: IncomingMessage, res: ServerResponse, n: number) => void) {
    let n = 0;
    const server = createServer((req, res) => handler(req, res, n++));
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    servers.push({
        close: () => {
            server.closeAllConnections();
            server.close();
        },
    });
    return `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
}

function sse(res: ServerResponse) {
    res.writeHead(200, { 'Content-Type': 'text/event-stream' });
    res.flushHeaders();
}

function run(origin: string, extra: Partial<Parameters<typeof runStream>[0]> = {}) {
    const ctl = new AbortController();
    const events: string[] = [];
    const states: StreamState[] = [];
    let opens = 0;
    const done = runStream({
        session: { origin, identity },
        path: '/events',
        signal: ctl.signal,
        onEvent: (e) => events.push(`${e.id}:${e.data}`),
        onState: (s) => states.push(s),
        onOpen: () => opens++,
        watchdogMs: 300,
        lostAfterMs: 150,
        backoffBaseMs: 10,
        backoffMaxMs: 40,
        ...extra,
    });
    return { ctl, events, states, opens: () => opens, done };
}

const until = async (check: () => boolean, ms = 3000) => {
    const end = Date.now() + ms;
    while (!check()) {
        if (Date.now() > end) throw new Error('timed out');
        await new Promise((r) => setTimeout(r, 10));
    }
};

describe('runStream', () => {
    it('signs the request and resumes from the last event id after a drop', async () => {
        const seen: (string | undefined)[] = [];
        const origin = await serve((req, res, n) => {
            seen.push(req.headers['last-event-id'] as string | undefined);
            expect(req.headers['x-extrovert-signature']).toBeTruthy();
            sse(res);
            res.write(`id: ${n * 2 + 1}\ndata: a\n\nid: ${n * 2 + 2}\ndata: b\n\n`);
            res.end(); // the edge dropping the stream
        });
        const r = run(origin);
        await until(() => r.events.length >= 4);
        r.ctl.abort();
        await r.done;
        expect(seen.slice(0, 2)).toEqual([undefined, '2']);
        expect(r.events.slice(0, 4)).toEqual(['1:a', '2:b', '3:a', '4:b']);
    });

    it('aborts a silent (half-open) stream via the watchdog and reconnects', async () => {
        const origin = await serve((_req, res) => sse(res)); // headers, then nothing ever again
        const r = run(origin);
        await until(() => r.opens() >= 2, 2000);
        r.ctl.abort();
        await r.done;
    });

    it('reports lost once and restored once across an outage', async () => {
        let down = true;
        const origin = await serve((_req, res) => {
            if (down) {
                res.writeHead(503).end();
                return;
            }
            sse(res);
            res.write(': ping\n\n');
        });
        const r = run(origin);
        await until(() => r.states.length >= 1);
        down = false;
        await until(() => r.states.length >= 2);
        r.ctl.abort();
        await r.done;
        expect(r.states.map((s) => s.kind)).toEqual(['lost', 'restored']);
        expect(r.states[0]).toMatchObject({ reason: 'server' });
    });

    it('stays quiet across a short blip and a planned reconnect', async () => {
        const origin = await serve((_req, res, n) => {
            sse(res);
            if (n === 0) res.write('event: reconnect\ndata: {}\n\n');
            else if (n === 1) res.end();
            else res.write(': ping\n\n');
        });
        const r = run(origin, { lostAfterMs: 1000 });
        await until(() => r.opens() >= 3);
        r.ctl.abort();
        await r.done;
        expect(r.states).toEqual([]);
    });

    it('stops with the server error on a 4xx', async () => {
        const origin = await serve((_req, res) => {
            res.writeHead(403, { 'Content-Type': 'application/json' }).end('{"ok":false,"error":{"code":"banned"}}');
        });
        const r = run(origin);
        await expect(r.done).rejects.toEqual(expect.objectContaining({ status: 403, code: 'banned' }));
        await expect(r.done).rejects.toBeInstanceOf(ApiError);
    });
});
