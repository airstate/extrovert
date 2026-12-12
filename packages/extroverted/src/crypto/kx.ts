// Pairwise key exchange: signed ephemeral X25519 per (server, room, pair, epoch).
// See the plan's "End-to-end encryption" section; schema/vectors/kx.json pins the bytes.
import { x25519 } from '@noble/curves/ed25519.js';
import { expand, extract } from '@noble/hashes/hkdf.js';
import { sha256 } from '@noble/hashes/sha2.js';

import { b64u, concat, equalBytes, fromB64u, lp, u32be } from './encode.js';
import { deriveMachineId, type Identity, sign, verify } from './identity.js';

export const PREVIOUS_EPOCH_GRACE_MS = 60 * 60 * 1000;

export interface Context {
    origin: string;
    room: string;
    self: Identity;
}

export interface Offer {
    v: 1;
    from: string;
    to: string;
    epoch: number;
    eph: string;
    ik: string;
    sig: string;
}

export interface Chain {
    ck: string;
    /** Send: last counter used. Receive: highest counter accepted. Counters start at 1. */
    n: number;
}

export interface EpochKeys {
    epoch: number;
    establishedAt: number;
    send: Chain;
    recv: Chain;
    /** Message keys for skipped receive counters, keyed by counter. */
    skipped: Record<string, { mk: string; exp: number }>;
}

export interface PairState {
    peerId: string;
    /** Pinned identity key of the peer (base64url). */
    peerIk: string;
    highestSeen: number;
    pending?: { epoch: number; ephPriv: string; ephPub: string };
    current?: EpochKeys;
    previous?: EpochKeys & { expiresAt: number };
}

export class KxError extends Error {
    constructor(readonly code: 'wrong_recipient' | 'wrong_sender' | 'id_mismatch' | 'identity_changed' | 'bad_signature' | 'bad_key') {
        super(code);
    }
}

export function newPair(peerId: string, peerIk: string): PairState {
    return { peerId, peerIk, highestSeen: 0 };
}

export function kxSigningBytes(ctx: { origin: string; room: string }, from: string, to: string, epoch: number, eph: Uint8Array): Uint8Array {
    return concat('extrovert/v1/kx\0', lp(ctx.origin), lp(ctx.room), lp(from), lp(to), u32be(epoch), eph);
}

function nextEpoch(pair: PairState, atLeast = 0): number {
    return Math.max(pair.current?.epoch ?? 0, pair.pending?.epoch ?? 0, pair.highestSeen, atLeast - 1) + 1;
}

function offerFor(ctx: Context, pair: PairState, epoch: number, ephPriv: Uint8Array): { pair: PairState; offer: Offer } {
    const ephPub = x25519.getPublicKey(ephPriv);
    const sig = sign(ctx.self, kxSigningBytes(ctx, ctx.self.machineId, pair.peerId, epoch, ephPub));
    return {
        pair: { ...pair, pending: { epoch, ephPriv: b64u(ephPriv), ephPub: b64u(ephPub) } },
        offer: { v: 1, from: ctx.self.machineId, to: pair.peerId, epoch, eph: b64u(ephPub), ik: b64u(ctx.self.publicKey), sig: b64u(sig) },
    };
}

/** Start or restart an exchange. `atLeast` comes from the server's 409 {highestEpoch} + 1. */
export function createOffer(ctx: Context, pair: PairState, opts: { atLeast?: number; ephPriv?: Uint8Array } = {}) {
    return offerFor(ctx, pair, nextEpoch(pair, opts.atLeast), opts.ephPriv ?? x25519.utils.randomSecretKey());
}

export interface OfferResult {
    pair: PairState;
    reply?: Offer;
    established: boolean;
}

export function receiveOffer(ctx: Context, pair: PairState, offer: Offer, now: number, opts: { ephPriv?: Uint8Array } = {}): OfferResult {
    if (offer.to !== ctx.self.machineId) throw new KxError('wrong_recipient');
    if (offer.from !== pair.peerId) throw new KxError('wrong_sender');
    const ik = fromB64u(offer.ik);
    if (ik.length !== 32 || deriveMachineId(ik) !== offer.from) throw new KxError('id_mismatch');
    if (!equalBytes(ik, fromB64u(pair.peerIk))) throw new KxError('identity_changed');
    const eph = fromB64u(offer.eph);
    if (eph.length !== 32) throw new KxError('bad_key');
    if (!verify(ik, kxSigningBytes(ctx, offer.from, offer.to, offer.epoch, eph), fromB64u(offer.sig))) {
        throw new KxError('bad_signature');
    }

    const e = offer.epoch;
    let next: PairState = { ...pair, highestSeen: Math.max(pair.highestSeen, e) };
    const cur = pair.current?.epoch ?? 0;
    if (e <= cur) return { pair: next, established: false };

    if (pair.pending && pair.pending.epoch > e) return { pair: next, established: false };

    let reply: Offer | undefined;
    if (!pair.pending || pair.pending.epoch < e) {
        const made = offerFor(ctx, next, e, opts.ephPriv ?? x25519.utils.randomSecretKey());
        next = made.pair;
        reply = made.offer;
    }
    const pending = next.pending!;
    const keys = deriveEpoch(ctx, pair.peerId, ik, e, fromB64u(pending.ephPriv), fromB64u(pending.ephPub), eph, now);
    const { pending: _dropped, ...rest } = next;
    const previous = pair.current ? { ...pair.current, expiresAt: now + PREVIOUS_EPOCH_GRACE_MS } : undefined;
    return {
        pair: { ...rest, current: keys, ...(previous ? { previous } : {}) },
        ...(reply ? { reply } : {}),
        established: true,
    };
}

export function transcriptHash(
    ctx: { origin: string; room: string },
    epoch: number,
    low: { id: string; ik: Uint8Array; eph: Uint8Array },
    high: { id: string; ik: Uint8Array; eph: Uint8Array },
): Uint8Array {
    return sha256(concat('extrovert/v1/kdf', lp(ctx.origin), lp(ctx.room), u32be(epoch), lp(low.id), low.ik, low.eph, lp(high.id), high.ik, high.eph));
}

export function deriveEpoch(
    ctx: Context,
    peerId: string,
    peerIk: Uint8Array,
    epoch: number,
    myEphPriv: Uint8Array,
    myEphPub: Uint8Array,
    theirEph: Uint8Array,
    now: number,
): EpochKeys {
    const dh = x25519.getSharedSecret(myEphPriv, theirEph);
    if (dh.every((byte) => byte === 0)) throw new KxError('bad_key');

    const me = { id: ctx.self.machineId, ik: ctx.self.publicKey, eph: myEphPub };
    const them = { id: peerId, ik: peerIk, eph: theirEph };
    const iAmLow = me.id < them.id;
    const [low, high] = iAmLow ? [me, them] : [them, me];

    const prk = extract(sha256, dh, transcriptHash(ctx, epoch, low, high));
    const lowToHigh = expand(sha256, prk, new TextEncoder().encode('extrovert/v1/ck L>H'), 32);
    const highToLow = expand(sha256, prk, new TextEncoder().encode('extrovert/v1/ck H>L'), 32);
    return {
        epoch,
        establishedAt: now,
        send: { ck: b64u(iAmLow ? lowToHigh : highToLow), n: 0 },
        recv: { ck: b64u(iAmLow ? highToLow : lowToHigh), n: 0 },
        skipped: {},
    };
}
