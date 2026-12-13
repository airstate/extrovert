// The room stream: a signed SSE GET that reconnects on its own. S1 showed the edge drops
// streams silently and Bun never notices a half-open one, so a watchdog aborts any stream
// that has been quiet (pings included) for watchdogMs. 5xx and network errors are retried
// with full-jitter backoff; 4xx is final. Downtime longer than lostAfterMs is reported once
// as `lost`, and the next open as `restored`.
import { createParser, type EventSourceMessage } from 'eventsource-parser';

import { ApiError } from './errors.js';
import { register, type Session, signedHeaders } from './http.js';

export type StreamState =
    | { kind: 'lost'; since: number; reason: 'network' | 'server'; attempts: number }
    | { kind: 'restored'; downForMs: number };

export interface StreamOptions {
    session: Session;
    path: string;
    lastEventId?: string;
    signal: AbortSignal;
    onEvent: (event: EventSourceMessage) => void;
    onState?: (state: StreamState) => void;
    /** Called when a stream opens; returns nothing. Useful for tests and logging. */
    onOpen?: () => void;
    watchdogMs?: number;
    lostAfterMs?: number;
    backoffBaseMs?: number;
    backoffMaxMs?: number;
}

const isBun = typeof (globalThis as { Bun?: unknown }).Bun !== 'undefined';

/** Runs until `signal` aborts (resolves) or the server gives a final 4xx (rejects with ApiError). */
export async function runStream(opts: StreamOptions): Promise<void> {
    const watchdogMs = opts.watchdogMs ?? 45_000;
    const lostAfterMs = opts.lostAfterMs ?? 5_000;
    const base = opts.backoffBaseMs ?? 500;
    const max = opts.backoffMaxMs ?? 10_000;
    const doFetch = opts.session.fetch ?? globalThis.fetch;

    let lastEventId = opts.lastEventId;
    let attempt = 0;
    let registered = false;
    let downSince: number | undefined;
    let lostReported = false;
    let lastReason: 'network' | 'server' = 'network';
    let lostTimer: ReturnType<typeof setTimeout> | undefined;

    const markDown = (reason: 'network' | 'server') => {
        lastReason = reason;
        if (downSince !== undefined) return;
        downSince = Date.now();
        lostTimer = setTimeout(() => {
            if (downSince !== undefined && !lostReported && !opts.signal.aborted) {
                lostReported = true;
                opts.onState?.({ kind: 'lost', since: downSince, reason: lastReason, attempts: attempt });
            }
        }, lostAfterMs);
    };
    const markUp = () => {
        if (lostTimer) clearTimeout(lostTimer);
        if (lostReported && downSince !== undefined) opts.onState?.({ kind: 'restored', downForMs: Date.now() - downSince });
        downSince = undefined;
        lostReported = false;
        attempt = 0;
    };

    try {
        while (!opts.signal.aborted) {
            const attemptCtl = new AbortController();
            const abortAttempt = () => attemptCtl.abort();
            opts.signal.addEventListener('abort', abortAttempt, { once: true });
            let watchdog: ReturnType<typeof setTimeout> | undefined;
            const feed = () => {
                if (watchdog) clearTimeout(watchdog);
                watchdog = setTimeout(() => attemptCtl.abort(new Error('watchdog')), watchdogMs);
            };
            let planned = false;

            try {
                feed();
                const res = await doFetch(opts.session.origin + opts.path, {
                    headers: {
                        Accept: 'text/event-stream',
                        ...signedHeaders(opts.session, 'GET', opts.path, new Uint8Array()),
                        ...(lastEventId ? { 'Last-Event-ID': lastEventId } : {}),
                    },
                    redirect: 'manual',
                    signal: attemptCtl.signal,
                    ...(isBun ? { timeout: false } : {}),
                } as RequestInit);

                if (res.status >= 400 && res.status < 500) {
                    let code = 'http_' + res.status;
                    try {
                        code = ((await res.json()) as { error?: { code?: string } }).error?.code ?? code;
                    } catch {}
                    if (code !== 'unknown_identity' || registered) throw new ApiError(res.status, code);
                    registered = true;
                    await register(opts.session);
                    continue;
                }
                if (res.status !== 200 || !res.body) {
                    markDown('server');
                    throw new Error(`stream status ${res.status}`);
                }

                markUp();
                opts.onOpen?.();
                const parser = createParser({
                    onEvent: (event) => {
                        if (event.event === 'reconnect') {
                            planned = true;
                            attemptCtl.abort(new Error('planned'));
                            return;
                        }
                        if (event.id) lastEventId = event.id;
                        opts.onEvent(event);
                    },
                });
                const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
                for (;;) {
                    const { value, done } = await reader.read();
                    if (done) break;
                    feed();
                    parser.feed(value);
                }
                if (!planned) markDown('server');
            } catch (error) {
                if (error instanceof ApiError) throw error;
                if (opts.signal.aborted) break;
                if (!planned) markDown(downSince === undefined ? 'network' : lastReason);
            } finally {
                if (watchdog) clearTimeout(watchdog);
                opts.signal.removeEventListener('abort', abortAttempt);
            }

            if (planned) continue;
            attempt++;
            const delay = Math.random() * Math.min(max, base * 2 ** attempt);
            await sleep(delay, opts.signal);
        }
    } finally {
        if (lostTimer) clearTimeout(lostTimer);
    }
}

function sleep(ms: number, signal: AbortSignal): Promise<void> {
    return new Promise((resolve) => {
        const timer = setTimeout(resolve, ms);
        signal.addEventListener('abort', () => {
            clearTimeout(timer);
            resolve();
        }, { once: true });
    });
}
