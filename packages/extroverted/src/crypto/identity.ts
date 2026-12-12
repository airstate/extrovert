import { ed25519 } from '@noble/curves/ed25519.js';
import { sha256 } from '@noble/hashes/sha2.js';

import { base32lower, concat, lp, u64be } from './encode.js';

export interface Identity {
    secretKey: Uint8Array;
    publicKey: Uint8Array;
    machineId: string;
}

export function identityFromSecret(secretKey: Uint8Array): Identity {
    const publicKey = ed25519.getPublicKey(secretKey);
    return { secretKey, publicKey, machineId: deriveMachineId(publicKey) };
}

export function generateIdentity(): Identity {
    return identityFromSecret(ed25519.utils.randomSecretKey());
}

/** 26 base32 chars (130 bits) of sha256 over the identity key: an id the key proves. */
export function deriveMachineId(identityKey: Uint8Array): string {
    if (identityKey.length !== 32) throw new TypeError('identity key must be 32 bytes');
    return base32lower(sha256(concat('extrovert/v1/id', identityKey))).slice(0, 26);
}

/** 80-bit human-comparable fingerprint, e.g. ABCD-EFGH-2345-6789. */
export function fingerprint(machineId: string): string {
    return machineId.slice(0, 16).toUpperCase().match(/.{4}/g)!.join('-');
}

const COLORS = ['🟥', '🟧', '🟨', '🟩', '🟦', '🟪', '🟫', '⬛'];
const BASE32 = 'abcdefghijklmnopqrstuvwxyz234567';

/**
 * Six coloured squares (18 bits) from the fingerprint, so people can tell fingerprints apart.
 * Grindable in seconds: never a substitute for comparing the full text fingerprint.
 */
export function colorStrip(machineId: string): string {
    let bits = 0n;
    for (const ch of machineId.slice(0, 6)) bits = (bits << 5n) | BigInt(Math.max(0, BASE32.indexOf(ch)));
    let out = '';
    for (let i = 0; i < 6; i++) out += COLORS[Number((bits >> BigInt(27 - i * 3)) & 7n)];
    return out;
}

/** How a fingerprint is shown to people: colour strip, then the code. */
export function shownFingerprint(machineId: string): string {
    return `${colorStrip(machineId)} ${fingerprint(machineId)}`;
}

export interface HttpSigningInput {
    origin: string;
    method: string;
    pathAndQuery: string;
    timestampMs: number;
    nonce: Uint8Array;
    body: Uint8Array;
}

export function httpSigningBytes(input: HttpSigningInput): Uint8Array {
    return concat(
        'extrovert/v1/http\0',
        lp(input.origin),
        lp(input.method.toUpperCase()),
        lp(input.pathAndQuery),
        u64be(input.timestampMs),
        lp(input.nonce),
        sha256(input.body),
    );
}

export function sign(identity: Identity, message: Uint8Array): Uint8Array {
    return ed25519.sign(message, identity.secretKey);
}

export function verify(identityKey: Uint8Array, message: Uint8Array, signature: Uint8Array): boolean {
    try {
        return ed25519.verify(signature, message, identityKey);
    } catch {
        return false;
    }
}
