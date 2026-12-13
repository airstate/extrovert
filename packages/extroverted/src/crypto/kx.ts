// Pairwise key exchange per (server, room, pair, epoch), hybrid post-quantum: an ephemeral X25519
// agreement and an ephemeral ML-KEM-1024 encapsulation, both fed into one HKDF whose salt binds
// every public value. The keys stay secret while either X25519 or ML-KEM holds.
//
// An "init" carries the sender's X25519 key and an ML-KEM encapsulation key. The other side
// answers with a "resp": its own X25519 key and a ciphertext encapsulated to that ML-KEM key.
// When both sides start the same epoch at once, the lower machine id answers the higher's init
// and the higher waits for that answer. schema/vectors/v2.json pins the bytes.
import { x25519 } from '@noble/curves/ed25519.js';
import { expand, extract } from '@noble/hashes/hkdf.js';
import { sha256 } from '@noble/hashes/sha2.js';
import { ml_kem1024 } from '@noble/post-quantum/ml-kem.js';

import { b64u, concat, fromB64u, lp, u32be } from './encode.js';
import { deriveMachineId, type Identity, sign, verify } from './identity.js';

export const PREVIOUS_EPOCH_GRACE_MS = 60 * 60 * 1000;
export const MLKEM1024_EK = 1568;
export const MLKEM1024_CT = 1568;

export interface Context {
    origin: string;
    room: string;
    self: Identity;
}

export interface Offer {
    v: 2;
    kind: 'init' | 'resp';
    from: string;
    to: string;
    epoch: number;
    /** Sender's ephemeral X25519 public key. */
    eph: string;
    /** init: the sender's ephemeral ML-KEM-1024 encapsulation key. */
    ek?: string;
    /** resp: the ML-KEM-1024 ciphertext for the init's encapsulation key. */
    ct?: string;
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

export interface Pending {
    epoch: number;
    ephPriv: string;
    ephPub: string;
    /** ML-KEM-1024 64-byte keygen seed; the decapsulation key is re-derived from it. */
    kemSeed: string;
    ek: string;
}

export interface PairState {
    peerId: string;
    /** Pinned identity key of the peer (base64url). */
    peerIk: string;
    highestSeen: number;
    pending?: Pending;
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

/** What an offer's signature covers; the KDF transcript then binds the init and resp together. */
export function kxSigningBytes(
    ctx: { origin: string; room: string },
    offer: { kind: 'init' | 'resp'; from: string; to: string; epoch: number; eph: Uint8Array; kem: Uint8Array },
): Uint8Array {
    return concat('extrovert/v2/kx\0', lp(ctx.origin), lp(ctx.room), lp(offer.kind), lp(offer.from), lp(offer.to), u32be(offer.epoch), lp(offer.eph), lp(offer.kem));
}

function nextEpoch(pair: PairState, atLeast = 0): number {
    return Math.max(pair.current?.epoch ?? 0, pair.pending?.epoch ?? 0, pair.highestSeen, atLeast - 1) + 1;
}

export interface Randomness {
    ephPriv?: Uint8Array;
    kemSeed?: Uint8Array;
    kemMsg?: Uint8Array;
}

function initFor(ctx: Context, pair: PairState, epoch: number, rand: Randomness): { pair: PairState; offer: Offer } {
    const ephPriv = rand.ephPriv ?? x25519.utils.randomSecretKey();
    const ephPub = x25519.getPublicKey(ephPriv);
    const kemSeed = rand.kemSeed ?? crypto.getRandomValues(new Uint8Array(64));
    const { publicKey: ek } = ml_kem1024.keygen(kemSeed);
    const sig = sign(ctx.self, kxSigningBytes(ctx, { kind: 'init', from: ctx.self.machineId, to: pair.peerId, epoch, eph: ephPub, kem: ek }));
    return {
        pair: { ...pair, pending: { epoch, ephPriv: b64u(ephPriv), ephPub: b64u(ephPub), kemSeed: b64u(kemSeed), ek: b64u(ek) } },
        offer: { v: 2, kind: 'init', from: ctx.self.machineId, to: pair.peerId, epoch, eph: b64u(ephPub), ek: b64u(ek), sig: b64u(sig) },
    };
}

/** Start or restart an exchange. `atLeast` comes from the server's 409 {highestEpoch} + 1. */
export function createOffer(ctx: Context, pair: PairState, opts: Randomness & { atLeast?: number } = {}) {
    return initFor(ctx, pair, nextEpoch(pair, opts.atLeast), opts);
}

export interface OfferResult {
    pair: PairState;
    reply?: Offer;
    established: boolean;
}

function checkOffer(ctx: Context, pair: PairState, offer: Offer): { eph: Uint8Array; kem: Uint8Array } {
    if (offer.to !== ctx.self.machineId) throw new KxError('wrong_recipient');
    if (offer.from !== pair.peerId) throw new KxError('wrong_sender');
    const ik = fromB64u(pair.peerIk);
    if (deriveMachineId(ik) !== offer.from) throw new KxError('id_mismatch');
    const eph = fromB64u(offer.eph);
    const kem = fromB64u((offer.kind === 'init' ? offer.ek : offer.ct) ?? '');
    const kemLength = offer.kind === 'init' ? MLKEM1024_EK : MLKEM1024_CT;
    if (eph.length !== 32 || kem.length !== kemLength) throw new KxError('bad_key');
    if (!verify(ik, kxSigningBytes(ctx, { ...offer, eph, kem }), fromB64u(offer.sig))) throw new KxError('bad_signature');
    return { eph, kem };
}

export function receiveOffer(ctx: Context, pair: PairState, offer: Offer, now: number, rand: Randomness = {}): OfferResult {
    const { eph, kem } = checkOffer(ctx, pair, offer);
    const e = offer.epoch;
    const seen: PairState = { ...pair, highestSeen: Math.max(pair.highestSeen, e) };
    if (e <= (pair.current?.epoch ?? 0)) return { pair: seen, established: false };

    if (offer.kind === 'resp') {
        // Only the init we are waiting on can be answered; anything else is stale.
        if (pair.pending?.epoch !== e) return { pair: seen, established: false };
        const p = pair.pending;
        const { secretKey: dk } = ml_kem1024.keygen(fromB64u(p.kemSeed));
        const ss = ml_kem1024.decapsulate(kem, dk);
        const keys = deriveEpoch(ctx, pair, e, now, {
            initiator: ctx.self.machineId,
            myEphPriv: fromB64u(p.ephPriv),
            myEph: fromB64u(p.ephPub),
            theirEph: eph,
            ek: fromB64u(p.ek),
            ct: kem,
            ss,
        });
        return { pair: settle(seen, pair, keys, now), established: true };
    }

    if (pair.pending && pair.pending.epoch > e) return { pair: seen, established: false };
    const crossed = pair.pending?.epoch === e;
    // Both started epoch e: the higher id waits for the lower one's resp.
    if (crossed && ctx.self.machineId > pair.peerId) return { pair: seen, established: false };

    // Answer the init. On a crossed start, reuse the X25519 key our own init already sent.
    const ephPriv = crossed ? fromB64u(pair.pending!.ephPriv) : (rand.ephPriv ?? x25519.utils.randomSecretKey());
    const ephPub = x25519.getPublicKey(ephPriv);
    const { cipherText: ct, sharedSecret: ss } = ml_kem1024.encapsulate(kem, rand.kemMsg);
    const sig = sign(ctx.self, kxSigningBytes(ctx, { kind: 'resp', from: ctx.self.machineId, to: pair.peerId, epoch: e, eph: ephPub, kem: ct }));
    const reply: Offer = { v: 2, kind: 'resp', from: ctx.self.machineId, to: pair.peerId, epoch: e, eph: b64u(ephPub), ct: b64u(ct), sig: b64u(sig) };
    const keys = deriveEpoch(ctx, pair, e, now, { initiator: pair.peerId, myEphPriv: ephPriv, myEph: ephPub, theirEph: eph, ek: kem, ct, ss });
    return { pair: settle(seen, pair, keys, now), reply, established: true };
}

function settle(seen: PairState, before: PairState, keys: EpochKeys, now: number): PairState {
    const { pending: _done, ...rest } = seen;
    const previous = before.current ? { ...before.current, expiresAt: now + PREVIOUS_EPOCH_GRACE_MS } : undefined;
    return { ...rest, current: keys, ...(previous ? { previous } : {}) };
}

interface Side {
    id: string;
    ik: Uint8Array;
    eph: Uint8Array;
}

/** Binds the room, both identities, both X25519 keys, which side initiated, and the ML-KEM exchange. */
export function transcriptHash(
    ctx: { origin: string; room: string },
    epoch: number,
    low: Side,
    high: Side,
    kem: { initiator: string; ek: Uint8Array; ct: Uint8Array },
): Uint8Array {
    return sha256(
        concat(
            'extrovert/v2/kdf',
            lp(ctx.origin),
            lp(ctx.room),
            u32be(epoch),
            lp(low.id),
            lp(low.ik),
            lp(low.eph),
            lp(high.id),
            lp(high.ik),
            lp(high.eph),
            lp(kem.initiator),
            lp(kem.ek),
            lp(kem.ct),
        ),
    );
}

export function deriveEpoch(
    ctx: Context,
    pair: PairState,
    epoch: number,
    now: number,
    x: { initiator: string; myEphPriv: Uint8Array; myEph: Uint8Array; theirEph: Uint8Array; ek: Uint8Array; ct: Uint8Array; ss: Uint8Array },
): EpochKeys {
    const dh = x25519.getSharedSecret(x.myEphPriv, x.theirEph);
    if (dh.every((byte) => byte === 0)) throw new KxError('bad_key');

    const me = { id: ctx.self.machineId, ik: ctx.self.publicKey, eph: x.myEph };
    const them = { id: pair.peerId, ik: fromB64u(pair.peerIk), eph: x.theirEph };
    const iAmLow = me.id < them.id;
    const [low, high] = iAmLow ? [me, them] : [them, me];

    const prk = extract(sha256, concat(dh, x.ss), transcriptHash(ctx, epoch, low, high, x));
    const lowToHigh = expand(sha256, prk, new TextEncoder().encode('extrovert/v2/ck L>H'), 32);
    const highToLow = expand(sha256, prk, new TextEncoder().encode('extrovert/v2/ck H>L'), 32);
    return {
        epoch,
        establishedAt: now,
        send: { ck: b64u(iAmLow ? lowToHigh : highToLow), n: 0 },
        recv: { ck: b64u(iAmLow ? highToLow : lowToHigh), n: 0 },
        skipped: {},
    };
}
