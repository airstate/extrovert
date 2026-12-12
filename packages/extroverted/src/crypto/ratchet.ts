// Per-direction symmetric ratchet and message sealing. Every key is used once.
import { xchacha20poly1305 } from '@noble/ciphers/chacha.js';
import { randomBytes } from '@noble/ciphers/utils.js';
import { hmac } from '@noble/hashes/hmac.js';
import { sha256 } from '@noble/hashes/sha2.js';

import { b64u, concat, fromB64u, lp, u32be, u64be } from './encode.js';
import type { Context, EpochKeys, PairState } from './kx.js';

export const MAX_SKIPPED = 256;
export const SKIPPED_TTL_MS = 60 * 60 * 1000;
export const REKEY_AFTER_MS = 24 * 60 * 60 * 1000;
export const REKEY_AFTER_MESSAGES = 10_000;

export interface Envelope {
    v: 1;
    from: string;
    to: string;
    epoch: number;
    n: number;
    nonce: string;
    ct: string;
}

export class RatchetError extends Error {
    constructor(readonly code: 'no_key' | 'wrong_recipient' | 'wrong_sender' | 'unknown_epoch' | 'replay' | 'too_far_ahead' | 'decrypt_failed') {
        super(code);
    }
}

export function messageAad(ctx: { origin: string; room: string }, from: string, to: string, epoch: number, n: number): Uint8Array {
    return concat('extrovert/v1/msg', lp(ctx.origin), lp(ctx.room), lp(from), lp(to), u32be(epoch), u64be(n));
}

const ONE = new Uint8Array([1]);
const TWO = new Uint8Array([2]);

/** Returns this step's message key and the next chain key. */
export function step(ck: Uint8Array): { mk: Uint8Array; next: Uint8Array } {
    return { mk: hmac(sha256, ck, ONE), next: hmac(sha256, ck, TWO) };
}

export function needsRekey(pair: PairState, now: number): boolean {
    const cur = pair.current;
    return !cur || now - cur.establishedAt >= REKEY_AFTER_MS || cur.send.n >= REKEY_AFTER_MESSAGES;
}

/** Reserve the next send counter. Persist the returned pair before posting the envelope. */
export function seal(ctx: Context, pair: PairState, plaintext: Uint8Array, opts: { nonce?: Uint8Array } = {}): { pair: PairState; envelope: Envelope } {
    const cur = pair.current;
    if (!cur) throw new RatchetError('no_key');
    const { mk, next } = step(fromB64u(cur.send.ck));
    const n = cur.send.n + 1;
    const nonce = opts.nonce ?? randomBytes(24);
    const aad = messageAad(ctx, ctx.self.machineId, pair.peerId, cur.epoch, n);
    const ct = xchacha20poly1305(mk, nonce, aad).encrypt(plaintext);
    return {
        pair: { ...pair, current: { ...cur, send: { ck: b64u(next), n } } },
        envelope: { v: 1, from: ctx.self.machineId, to: pair.peerId, epoch: cur.epoch, n, nonce: b64u(nonce), ct: b64u(ct) },
    };
}

export interface Opened {
    pair: PairState;
    plaintext: Uint8Array;
    /** Counters skipped by this message (messages the server dropped or has not delivered yet). */
    missing: number;
}

/** Decrypts and returns the advanced state. Callers persist `pair` only on success; on throw nothing changed. */
export function open(ctx: Context, pair: PairState, envelope: Envelope, now: number): Opened {
    if (envelope.to !== ctx.self.machineId) throw new RatchetError('wrong_recipient');
    if (envelope.from !== pair.peerId) throw new RatchetError('wrong_sender');

    const slot = pair.current?.epoch === envelope.epoch ? 'current' : pair.previous?.epoch === envelope.epoch && pair.previous.expiresAt > now ? 'previous' : undefined;
    if (!slot) throw new RatchetError('unknown_epoch');
    const keys: EpochKeys = pruneSkipped(pair[slot]!, now);

    let mk: Uint8Array;
    let updated: EpochKeys;
    let missing = 0;
    const n = envelope.n;
    if (!Number.isSafeInteger(n) || n < 1) throw new RatchetError('replay');
    if (n <= keys.recv.n) {
        const saved = keys.skipped[String(n)];
        if (!saved) throw new RatchetError('replay');
        mk = fromB64u(saved.mk);
        const { [String(n)]: _used, ...rest } = keys.skipped;
        updated = { ...keys, skipped: rest };
    } else {
        // n is only authenticated after decryption, so bound the work before deriving anything.
        if (n - keys.recv.n - 1 > MAX_SKIPPED) throw new RatchetError('too_far_ahead');
        let ck = fromB64u(keys.recv.ck);
        const skipped = { ...keys.skipped };
        for (let i = keys.recv.n + 1; i < n; i++) {
            const s = step(ck);
            skipped[String(i)] = { mk: b64u(s.mk), exp: now + SKIPPED_TTL_MS };
            ck = s.next;
            missing++;
        }
        const s = step(ck);
        mk = s.mk;
        updated = { ...keys, recv: { ck: b64u(s.next), n }, skipped: capSkipped(skipped) };
    }

    let plaintext: Uint8Array;
    try {
        const aad = messageAad(ctx, envelope.from, envelope.to, envelope.epoch, n);
        plaintext = xchacha20poly1305(mk, fromB64u(envelope.nonce), aad).decrypt(fromB64u(envelope.ct));
    } catch {
        throw new RatchetError('decrypt_failed');
    }
    const next: PairState = slot === 'current' ? { ...pair, current: updated } : { ...pair, previous: { ...pair.previous!, ...updated } };
    return { pair: next, plaintext, missing };
}

function pruneSkipped(keys: EpochKeys, now: number): EpochKeys {
    const skipped = Object.fromEntries(Object.entries(keys.skipped).filter(([, v]) => v.exp > now));
    return { ...keys, skipped };
}

function capSkipped(skipped: EpochKeys['skipped']): EpochKeys['skipped'] {
    const entries = Object.entries(skipped);
    if (entries.length <= MAX_SKIPPED) return skipped;
    entries.sort(([a], [b]) => Number(a) - Number(b));
    return Object.fromEntries(entries.slice(entries.length - MAX_SKIPPED));
}
