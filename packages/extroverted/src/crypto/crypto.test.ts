import { readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

import { sha256 } from '@noble/hashes/sha2.js';
import { describe, expect, it } from 'vitest';

import { b64u, base32lower, canonicalOrigin, fromB64u, hex, lp } from './encode.js';
import { fingerprint, httpSigningBytes, identityFromSecret, sign, verify } from './identity.js';
import { type Context, createOffer, KxError, newPair, type PairState, receiveOffer, transcriptHash, kxSigningBytes } from './kx.js';
import { type Envelope, messageAad, open, RatchetError, seal, step } from './ratchet.js';

const seed = (label: string) => sha256(new TextEncoder().encode(label));
const alice = identityFromSecret(seed('alice'));
const bob = identityFromSecret(seed('bob'));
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
    it('derives a 26-char machine id and a 4x4 fingerprint', () => {
        expect(alice.machineId).toMatch(/^[a-z2-7]{26}$/);
        expect(fingerprint(alice.machineId)).toMatch(/^[A-Z2-7]{4}(-[A-Z2-7]{4}){3}$/);
    });
    it('signs and verifies, and rejects another key', () => {
        const msg = text('hello');
        const sig = sign(alice, msg);
        expect(verify(alice.publicKey, msg, sig)).toBe(true);
        expect(verify(bob.publicKey, msg, sig)).toBe(false);
    });
});

describe('key exchange', () => {
    it('converges when one side starts', () => {
        const { a, b } = establish();
        expect(a.current!.epoch).toBe(1);
        expect(a.current!.send.ck).toBe(b.current!.recv.ck);
        expect(a.current!.recv.ck).toBe(b.current!.send.ck);
        expect(a.current!.send.ck).not.toBe(a.current!.recv.ck);
        expect(a.pending).toBeUndefined();
    });

    it('converges on a simultaneous start without extra offers', () => {
        let { a, b } = pairs();
        const oa = createOffer(ctxA, a);
        const ob = createOffer(ctxB, b);
        a = oa.pair;
        b = ob.pair;
        const ra = receiveOffer(ctxA, a, ob.offer, T0);
        const rb = receiveOffer(ctxB, b, oa.offer, T0);
        expect(ra.reply).toBeUndefined();
        expect(rb.reply).toBeUndefined();
        expect(ra.pair.current!.send.ck).toBe(rb.pair.current!.recv.ck);
    });

    it('ignores a replayed old offer', () => {
        let { a, b } = pairs();
        const first = createOffer(ctxA, a);
        a = first.pair;
        const atB = receiveOffer(ctxB, b, first.offer, T0);
        b = atB.pair;
        const replay = receiveOffer(ctxB, b, first.offer, T0 + 1);
        expect(replay.established).toBe(false);
        expect(replay.reply).toBeUndefined();
        expect(replay.pair.current).toEqual(b.current);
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

    it('rejects tampered, misaddressed and re-keyed identities', () => {
        const { a } = pairs();
        const good = createOffer(ctxA, a).offer;
        const b = pairs().b;
        expect(() => receiveOffer(ctxB, b, { ...good, sig: b64u(new Uint8Array(64)) }, T0)).toThrow(KxError);
        expect(() => receiveOffer(ctxB, b, { ...good, epoch: good.epoch + 1 }, T0)).toThrow('bad_signature');
        expect(() => receiveOffer(ctxA, newPair(alice.machineId, b64u(alice.publicKey)), good, T0)).toThrow('wrong_recipient');
        expect(() => receiveOffer(ctxB, b, { ...good, ik: b64u(bob.publicKey) }, T0)).toThrow('id_mismatch');
        const mallory = identityFromSecret(seed('mallory'));
        const pinnedWrong = { ...b, peerIk: b64u(mallory.publicKey) };
        expect(() => receiveOffer(ctxB, pinnedWrong, good, T0)).toThrow('identity_changed');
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
        b = receiveOffer(ctxB, b, re.offer.epoch === atA.reply?.epoch ? atA.reply! : re.offer, T0 + 10).pair;
        expect(b.current!.epoch).toBe(2);
        expect(str(open(ctxB, b, old.envelope, T0 + 20).plaintext)).toBe('in flight');
        expect(() => open(ctxB, b, old.envelope, T0 + 2 * 60 * 60 * 1000)).toThrow('unknown_epoch');
    });
});

// Fixed vectors: every byte layout other implementations (the Go server) must match.
describe('vectors', () => {
    const file = fileURLToPath(new URL('../../../../schema/vectors/v1.json', import.meta.url));
    const ephA = seed('alice-eph-1');
    const ephB = seed('bob-eph-1');
    const nonce = seed('nonce').slice(0, 24);

    function build() {
        let { a, b } = pairs();
        const offerA = createOffer(ctxA, a, { ephPriv: ephA });
        a = offerA.pair;
        const atB = receiveOffer(ctxB, b, offerA.offer, T0, { ephPriv: ephB });
        b = atB.pair;
        a = receiveOffer(ctxA, a, atB.reply!, T0).pair;
        const [low, high] = alice.machineId < bob.machineId ? ['alice', 'bob'] : ['bob', 'alice'];
        const sealed = seal(ctxA, a, text('hello bob'), { nonce });
        const ck0 = fromB64u(a.current!.send.ck);
        const s1 = step(ck0);
        const s2 = step(s1.next);
        const httpInput = { origin, method: 'POST', pathAndQuery: '/api/v1/rooms?x=1', timestampMs: T0, nonce: seed('http-nonce').slice(0, 16), body: text('{"maxParticipantCount":2}') };
        const httpBytes = httpSigningBytes(httpInput);
        return {
            note: 'Generated by packages/extroverted/src/crypto/crypto.test.ts with UPDATE_VECTORS=1. Secrets are sha256(label).',
            identities: Object.fromEntries(
                [['alice', alice], ['bob', bob]].map(([name, id]) => {
                    const ident = id as typeof alice;
                    return [name, { secretKeyHex: hex(ident.secretKey), publicKeyHex: hex(ident.publicKey), machineId: ident.machineId, fingerprint: fingerprint(ident.machineId) }];
                }),
            ),
            http: {
                ...httpInput,
                nonceHex: hex(httpInput.nonce),
                nonce: undefined,
                bodyUtf8: '{"maxParticipantCount":2}',
                body: undefined,
                signer: 'alice',
                signingBytesHex: hex(httpBytes),
                signatureB64u: b64u(sign(alice, httpBytes)),
            },
            kx: {
                origin,
                room,
                epoch: 1,
                aliceEphPrivHex: hex(ephA),
                bobEphPrivHex: hex(ephB),
                aliceOfferSigningBytesHex: hex(kxSigningBytes(ctxA, alice.machineId, bob.machineId, 1, fromB64u(offerA.offer.eph))),
                aliceOffer: offerA.offer,
                bobOffer: atB.reply,
                low,
                high,
                transcriptHashHex: hex(
                    transcriptHash(
                        ctxA,
                        1,
                        ...((low === 'alice'
                            ? [
                                  { id: alice.machineId, ik: alice.publicKey, eph: fromB64u(offerA.offer.eph) },
                                  { id: bob.machineId, ik: bob.publicKey, eph: fromB64u(atB.reply!.eph) },
                              ]
                            : [
                                  { id: bob.machineId, ik: bob.publicKey, eph: fromB64u(atB.reply!.eph) },
                                  { id: alice.machineId, ik: alice.publicKey, eph: fromB64u(offerA.offer.eph) },
                              ]) as [never, never]),
                    ),
                ),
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

    it('match schema/vectors/v1.json', () => {
        const actual = JSON.parse(JSON.stringify(build()));
        if (process.env.UPDATE_VECTORS) writeFileSync(file, `${JSON.stringify(actual, null, 2)}\n`);
        expect(actual).toEqual(JSON.parse(readFileSync(file, 'utf8')));
    });
});

import { colorStrip } from './identity.js';

describe('colour strip', () => {
    it('is six squares, stable, and differs between ids', () => {
        const a = colorStrip('kxbswgldfew64piktta2qe5d3p');
        expect([...a]).toHaveLength(6);
        expect(colorStrip('kxbswgldfew64piktta2qe5d3p')).toBe(a);
        expect(colorStrip('hk7djrttv32ypk3fvhvmo2jhe7')).not.toBe(a);
    });
});
