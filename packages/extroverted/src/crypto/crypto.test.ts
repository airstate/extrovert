import { readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

import { sha256 } from '@noble/hashes/sha2.js';
import { describe, expect, it } from 'vitest';

import { b64u, base32lower, canonicalOrigin, fromB64u, hex, lp } from './encode.js';
import { fingerprint, httpSigningBytes, IDENTITY_KEY_BYTES, identityFromSeed, sign, SIGNATURE_BYTES, verify } from './identity.js';
import { type Context, createOffer, KxError, kxSigningBytes, newPair, type Offer, type PairState, receiveOffer, transcriptHash } from './kx.js';
import { type Envelope, messageAad, open, RatchetError, seal, step } from './ratchet.js';

const seed = (label: string) => sha256(new TextEncoder().encode(label));
const alice = identityFromSeed(seed('alice'));
const bob = identityFromSeed(seed('bob'));
const origin = 'https://extroverted.airstate.dev';
const room = 'k3j9-room-key-example';
const ctxA: Context = { origin, room, self: alice };
const ctxB: Context = { origin, room, self: bob };
const T0 = 1_800_000_000_000;
const text = (s: string) => new TextEncoder().encode(s);
const str = (b: Uint8Array) => new TextDecoder().decode(b);

function pairs(): { a: PairState; b: PairState } {
    return { a: newPair(bob.machineId, b64u(bob.publicKey)), b: newPair(alice.machineId, b64u(alice.publicKey)) };
}

/** Full A-initiated exchange; returns established states. */
function establish(): { a: PairState; b: PairState } {
    let { a, b } = pairs();
    const first = createOffer(ctxA, a);
    a = first.pair;
    const atB = receiveOffer(ctxB, b, first.offer, T0);
    b = atB.pair;
    const atA = receiveOffer(ctxA, a, atB.reply!, T0);
    a = atA.pair;
    return { a, b };
}

describe('encode', () => {
    it('base32lower matches RFC 4648', () => {
        expect(base32lower(text('foobar'))).toBe('mzxw6ytboi');
        expect(base32lower(text('f'))).toBe('my');
    });
    it('lp prefixes a u16be length', () => {
        expect(hex(lp('ab'))).toBe('00026162');
    });
    it('canonicalOrigin lowercases and drops default ports and paths', () => {
        expect(canonicalOrigin('HTTPS://Extroverted.AirState.dev:443/r/abc')).toBe('https://extroverted.airstate.dev');
        expect(canonicalOrigin('http://127.0.0.1:8080/x')).toBe('http://127.0.0.1:8080');
    });
});

describe('identity', () => {
    it('derives a 26-char machine id and a 5x4 fingerprint from a hybrid key', () => {
        expect(alice.publicKey.length).toBe(IDENTITY_KEY_BYTES);
        expect(alice.machineId).toMatch(/^[a-z2-7]{26}$/);
        expect(fingerprint(alice.machineId)).toMatch(/^[A-Z2-7]{4}(-[A-Z2-7]{4}){4}$/);
        expect(identityFromSeed(seed('alice')).publicKey).toEqual(alice.publicKey);
    });
    it('signs with both schemes and needs both to verify', () => {
        const msg = text('hello');
        const sig = sign(alice, msg);
        expect(sig.length).toBe(SIGNATURE_BYTES);
        expect(verify(alice.publicKey, msg, sig)).toBe(true);
        expect(verify(bob.publicKey, msg, sig)).toBe(false);
        const edBroken = sig.slice();
        edBroken[0]! ^= 1;
        expect(verify(alice.publicKey, msg, edBroken)).toBe(false);
        const dsaBroken = sig.slice();
        dsaBroken[200]! ^= 1;
        expect(verify(alice.publicKey, msg, dsaBroken)).toBe(false);
        const spliced = new Uint8Array([...sig.subarray(0, 64), ...sign(bob, msg).subarray(64)]);
        expect(verify(alice.publicKey, msg, spliced)).toBe(false);
    });
});

describe('key exchange', () => {
    it('converges in one round trip when one side starts', () => {
        let { a, b } = pairs();
        const init = createOffer(ctxA, a);
        expect(init.offer.kind).toBe('init');
        a = init.pair;
        const atB = receiveOffer(ctxB, b, init.offer, T0);
        expect(atB.established).toBe(true);
        expect(atB.reply!.kind).toBe('resp');
        const atA = receiveOffer(ctxA, a, atB.reply!, T0);
        expect(atA.established).toBe(true);
        expect(atA.reply).toBeUndefined();
        const [ka, kb] = [atA.pair.current!, atB.pair.current!];
        expect(ka.epoch).toBe(1);
        expect(ka.send.ck).toBe(kb.recv.ck);
        expect(ka.recv.ck).toBe(kb.send.ck);
        expect(ka.send.ck).not.toBe(ka.recv.ck);
        expect(atA.pair.pending).toBeUndefined();
    });

    it('converges on a simultaneous start: the lower id answers, the higher waits', () => {
        let { a, b } = pairs();
        const oa = createOffer(ctxA, a);
        const ob = createOffer(ctxB, b);
        a = oa.pair;
        b = ob.pair;
        const ra = receiveOffer(ctxA, a, ob.offer, T0);
        const rb = receiveOffer(ctxB, b, oa.offer, T0);
        const [low, high] = alice.machineId < bob.machineId ? [ra, rb] : [rb, ra];
        expect(low.established).toBe(true);
        expect(low.reply!.kind).toBe('resp');
        expect(high.established).toBe(false);
        expect(high.reply).toBeUndefined();
        const highCtx = alice.machineId < bob.machineId ? ctxB : ctxA;
        const done = receiveOffer(highCtx, high.pair, low.reply!, T0);
        expect(done.established).toBe(true);
        expect(done.pair.current!.send.ck).toBe(low.pair.current!.recv.ck);
        expect(done.pair.current!.recv.ck).toBe(low.pair.current!.send.ck);
    });

    it('ignores replayed inits and responses to an init it no longer waits on', () => {
        let { a, b } = pairs();
        const first = createOffer(ctxA, a);
        a = first.pair;
        const atB = receiveOffer(ctxB, b, first.offer, T0);
        b = atB.pair;
        const replay = receiveOffer(ctxB, b, first.offer, T0 + 1);
        expect(replay.established).toBe(false);
        expect(replay.reply).toBeUndefined();
        expect(replay.pair.current).toEqual(b.current);

        a = receiveOffer(ctxA, a, atB.reply!, T0).pair;
        const again = receiveOffer(ctxA, a, atB.reply!, T0 + 1);
        expect(again.established).toBe(false);
        expect(again.pair.current).toEqual(a.current);
    });

    it('recovers a peer that lost its state via atLeast (server 409 highestEpoch + 1)', () => {
        let { a, b } = establish();
        // Bob loses everything.
        b = pairs().b;
        const naive = createOffer(ctxB, b);
        expect(naive.offer.epoch).toBe(1);
        expect(receiveOffer(ctxA, a, naive.offer, T0).established).toBe(false);

        const retry = createOffer(ctxB, b, { atLeast: 2 });
        expect(retry.offer.epoch).toBe(2);
        b = retry.pair;
        const atA = receiveOffer(ctxA, a, retry.offer, T0);
        expect(atA.established).toBe(true);
        a = atA.pair;
        b = receiveOffer(ctxB, b, atA.reply!, T0).pair;
        expect(a.current!.send.ck).toBe(b.current!.recv.ck);
        expect(a.previous!.epoch).toBe(1);
    });

    it('rejects tampered, misaddressed and mis-pinned offers', () => {
        const { a } = pairs();
        const good = createOffer(ctxA, a).offer;
        const b = pairs().b;
        expect(() => receiveOffer(ctxB, b, { ...good, sig: b64u(new Uint8Array(SIGNATURE_BYTES)) }, T0)).toThrow(KxError);
        expect(() => receiveOffer(ctxB, b, { ...good, epoch: good.epoch + 1 }, T0)).toThrow('bad_signature');
        expect(() => receiveOffer(ctxB, b, { ...good, eph: b64u(seed('other')) }, T0)).toThrow('bad_signature');
        expect(() => receiveOffer(ctxB, b, { ...good, kind: 'resp', ct: good.ek! }, T0)).toThrow('bad_signature');
        expect(() => receiveOffer(ctxB, b, { ...good, ek: b64u(new Uint8Array(32)) }, T0)).toThrow('bad_key');
        expect(() => receiveOffer(ctxA, newPair(alice.machineId, b64u(alice.publicKey)), good, T0)).toThrow('wrong_recipient');
        const mallory = identityFromSeed(seed('mallory'));
        expect(() => receiveOffer(ctxB, { ...b, peerIk: b64u(mallory.publicKey) }, good, T0)).toThrow('id_mismatch');
        const forged = createOffer({ ...ctxA, self: mallory }, a).offer;
        expect(() => receiveOffer(ctxB, b, { ...forged, from: alice.machineId }, T0)).toThrow('bad_signature');
    });

    it('rejects a tampered response', () => {
        let { a, b } = pairs();
        const init = createOffer(ctxA, a);
        a = init.pair;
        const resp = receiveOffer(ctxB, b, init.offer, T0).reply!;
        const ct = fromB64u(resp.ct!);
        ct[0]! ^= 1;
        expect(() => receiveOffer(ctxA, a, { ...resp, ct: b64u(ct) }, T0)).toThrow('bad_signature');
    });

    it('binds offers to the server and room', () => {
        const { a, b } = pairs();
        const offer = createOffer(ctxA, a).offer;
        expect(() => receiveOffer({ ...ctxB, room: 'other-room' }, b, offer, T0)).toThrow('bad_signature');
        expect(() => receiveOffer({ ...ctxB, origin: 'https://evil.example' }, b, offer, T0)).toThrow('bad_signature');
    });
});

describe('ratchet', () => {
    it('round-trips and rejects replays', () => {
        let { a, b } = establish();
        const sent = seal(ctxA, a, text('hi bob'));
        a = sent.pair;
        const got = open(ctxB, b, sent.envelope, T0);
        expect(str(got.plaintext)).toBe('hi bob');
        b = got.pair;
        expect(() => open(ctxB, b, sent.envelope, T0)).toThrow('replay');
    });

    it('handles out-of-order delivery and reports gaps', () => {
        let { a, b } = establish();
        const envs: Envelope[] = [];
        for (const word of ['one', 'two', 'three']) {
            const s = seal(ctxA, a, text(word));
            a = s.pair;
            envs.push(s.envelope);
        }
        const third = open(ctxB, b, envs[2]!, T0);
        expect(third.missing).toBe(2);
        b = third.pair;
        const first = open(ctxB, b, envs[0]!, T0);
        b = first.pair;
        expect(str(first.plaintext)).toBe('one');
        b = open(ctxB, b, envs[1]!, T0).pair;
        expect(() => open(ctxB, b, envs[1]!, T0)).toThrow('replay');
    });

    it('refuses a counter jump past MAX_SKIPPED before deriving keys', () => {
        const { a, b } = establish();
        const { envelope } = seal(ctxA, a, text('x'));
        expect(() => open(ctxB, b, { ...envelope, n: Number.MAX_SAFE_INTEGER }, T0)).toThrow('too_far_ahead');
        expect(() => open(ctxB, b, { ...envelope, n: 258 }, T0)).toThrow('too_far_ahead');
        expect(() => open(ctxB, b, { ...envelope, n: 257 }, T0)).toThrow('decrypt_failed');
    });

    it('leaves state untouched when decryption fails', () => {
        const { a, b } = establish();
        const { envelope } = seal(ctxA, a, text('secret'));
        const ct = fromB64u(envelope.ct);
        ct[0]! ^= 1;
        expect(() => open(ctxB, b, { ...envelope, ct: b64u(ct) }, T0)).toThrow(RatchetError);
        expect(str(open(ctxB, b, envelope, T0).plaintext)).toBe('secret');
    });

    it('rejects a forged sender, recipient or room', () => {
        const { a, b } = establish();
        const { envelope } = seal(ctxA, a, text('x'));
        expect(() => open(ctxB, b, { ...envelope, to: alice.machineId }, T0)).toThrow('wrong_recipient');
        expect(() => open(ctxB, b, { ...envelope, from: bob.machineId }, T0)).toThrow('wrong_sender');
        expect(() => open({ ...ctxB, room: 'other' }, b, envelope, T0)).toThrow('decrypt_failed');
    });

    it('keeps the previous epoch readable for an hour after a re-key', () => {
        let { a, b } = establish();
        const old = seal(ctxA, a, text('in flight'));
        a = old.pair;
        const re = createOffer(ctxB, b);
        b = re.pair;
        const atA = receiveOffer(ctxA, a, re.offer, T0 + 10);
        a = atA.pair;
        b = receiveOffer(ctxB, b, atA.reply!, T0 + 10).pair;
        expect(b.current!.epoch).toBe(2);
        expect(str(open(ctxB, b, old.envelope, T0 + 20).plaintext)).toBe('in flight');
        expect(() => open(ctxB, b, old.envelope, T0 + 2 * 60 * 60 * 1000)).toThrow('unknown_epoch');
    });
});

// Fixed vectors: every byte layout other implementations (the Go server) must match. ML-DSA
// signing is randomized, so signatures are checked by verifying them rather than by bytes.
describe('vectors', () => {
    const file = fileURLToPath(new URL('../../../../schema/vectors/v2.json', import.meta.url));
    const rand = { a: { ephPriv: seed('alice-eph-1'), kemSeed: new Uint8Array([...seed('alice-kem-1'), ...seed('alice-kem-2')]) }, b: { ephPriv: seed('bob-eph-1'), kemMsg: seed('bob-kem-msg') } };
    const nonce = seed('nonce').slice(0, 24);
    const httpInput = { origin, machineId: alice.machineId, method: 'POST', pathAndQuery: '/api/v1/rooms?x=1', timestampMs: T0, nonce: seed('http-nonce').slice(0, 16), body: text('{"maxParticipantCount":2}') };

    function build() {
        let { a, b } = pairs();
        const init = createOffer(ctxA, a, rand.a);
        a = init.pair;
        const atB = receiveOffer(ctxB, b, init.offer, T0, rand.b);
        b = atB.pair;
        a = receiveOffer(ctxA, a, atB.reply!, T0).pair;
        const resp = atB.reply!;
        const [low, high] = alice.machineId < bob.machineId ? ['alice', 'bob'] : ['bob', 'alice'];
        const side = (who: string) => (who === 'alice' ? { id: alice.machineId, ik: alice.publicKey, eph: fromB64u(init.offer.eph) } : { id: bob.machineId, ik: bob.publicKey, eph: fromB64u(resp.eph) });
        const sealed = seal(ctxA, a, text('hello bob'), { nonce });
        const ck0 = fromB64u(a.current!.send.ck);
        const s1 = step(ck0);
        const s2 = step(s1.next);
        const httpBytes = httpSigningBytes(httpInput);
        return {
            note: 'Generated by packages/extroverted/src/crypto/crypto.test.ts with UPDATE_VECTORS=1. Seeds are sha256(label); signatures are randomized, so tests verify them.',
            identities: Object.fromEntries(
                [['alice', alice], ['bob', bob]].map(([name, id]) => {
                    const ident = id as typeof alice;
                    return [name, { seedHex: hex(ident.seed), publicKeyHex: hex(ident.publicKey), machineId: ident.machineId, fingerprint: fingerprint(ident.machineId) }];
                }),
            ),
            http: {
                origin,
                method: httpInput.method,
                pathAndQuery: httpInput.pathAndQuery,
                timestampMs: T0,
                nonceHex: hex(httpInput.nonce),
                bodyUtf8: '{"maxParticipantCount":2}',
                signer: 'alice',
                signingBytesHex: hex(httpBytes),
                signatureB64u: b64u(sign(alice, httpBytes)),
            },
            kx: {
                origin,
                room,
                epoch: 1,
                aliceEphPrivHex: hex(rand.a.ephPriv),
                aliceKemSeedHex: hex(rand.a.kemSeed),
                bobEphPrivHex: hex(rand.b.ephPriv),
                bobKemMsgHex: hex(rand.b.kemMsg),
                aliceInitSigningBytesHex: hex(kxSigningBytes(ctxA, { kind: 'init', from: alice.machineId, to: bob.machineId, epoch: 1, eph: fromB64u(init.offer.eph), kem: fromB64u(init.offer.ek!) })),
                aliceInit: init.offer,
                bobResp: resp,
                low,
                high,
                transcriptHashHex: hex(transcriptHash(ctxA, 1, side(low), side(high), { initiator: alice.machineId, ek: fromB64u(init.offer.ek!), ct: fromB64u(resp.ct!) })),
                aliceSendCk: a.current!.send.ck,
                aliceRecvCk: a.current!.recv.ck,
            },
            ratchet: { ck0: b64u(ck0), steps: [s1, s2].map((s) => ({ mk: b64u(s.mk), next: b64u(s.next) })) },
            message: {
                aadHex: hex(messageAad(ctxA, alice.machineId, bob.machineId, 1, 1)),
                nonceHex: hex(nonce),
                plaintextUtf8: 'hello bob',
                envelope: sealed.envelope,
            },
        };
    }

    type Vectors = ReturnType<typeof build>;
    const unsigned = (v: Vectors) => ({
        ...v,
        http: { ...v.http, signatureB64u: '' },
        kx: { ...v.kx, aliceInit: { ...v.kx.aliceInit, sig: '' }, bobResp: { ...v.kx.bobResp, sig: '' } },
    });

    it('match schema/vectors/v2.json, and its signatures verify', () => {
        const actual = JSON.parse(JSON.stringify(build())) as Vectors;
        if (process.env.UPDATE_VECTORS) writeFileSync(file, `${JSON.stringify(actual, null, 2)}\n`);
        const stored = JSON.parse(readFileSync(file, 'utf8')) as Vectors;
        expect(unsigned(actual)).toEqual(unsigned(stored));

        expect(verify(alice.publicKey, httpSigningBytes(httpInput), fromB64u(stored.http.signatureB64u))).toBe(true);
        const atB = receiveOffer(ctxB, pairs().b, stored.kx.aliceInit as Offer, T0, rand.b);
        expect(atB.pair.current!.recv.ck).toBe(stored.kx.aliceSendCk);
        const resp = stored.kx.bobResp as Offer;
        const sigBytes = kxSigningBytes(ctxB, { kind: 'resp', from: bob.machineId, to: alice.machineId, epoch: 1, eph: fromB64u(resp.eph), kem: fromB64u(resp.ct!) });
        expect(verify(bob.publicKey, sigBytes, fromB64u(resp.sig))).toBe(true);
    });
});
