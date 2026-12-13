// A machine's identity is a hybrid key: Ed25519 and ML-DSA-87 (FIPS 204, the CNSA 2.0 level), both derived from one
// 32-byte seed. Every signature carries both and verifies only if both hold, so it stays sound
// while either scheme does. schema/vectors/v2.json pins every byte.
import { ed25519 } from '@noble/curves/ed25519.js';
import { expand, extract } from '@noble/hashes/hkdf.js';
import { sha256 } from '@noble/hashes/sha2.js';
import { ml_dsa87 } from '@noble/post-quantum/ml-dsa.js';

import { base32lower, concat, lp, u64be } from './encode.js';

export const ED25519_PUBLIC = 32;
export const MLDSA87_PUBLIC = 2592;
export const IDENTITY_KEY_BYTES = ED25519_PUBLIC + MLDSA87_PUBLIC;
export const ED25519_SIG = 64;
export const MLDSA87_SIG = 4627;
export const SIGNATURE_BYTES = ED25519_SIG + MLDSA87_SIG;

export interface Identity {
    /** The 32-byte seed both key pairs are derived from; the only secret stored. */
    seed: Uint8Array;
    edSecret: Uint8Array;
    dsaSecret: Uint8Array;
    /** Ed25519 public key ‖ ML-DSA-87 public key. */
    publicKey: Uint8Array;
    machineId: string;
}

function subSeed(seed: Uint8Array, label: string): Uint8Array {
    return expand(sha256, extract(sha256, seed, new Uint8Array()), new TextEncoder().encode(label), 32);
}

export function identityFromSeed(seed: Uint8Array): Identity {
    if (seed.length !== 32) throw new TypeError('identity seed must be 32 bytes');
    const edSecret = subSeed(seed, 'extrovert/v2/ed25519');
    const dsa = ml_dsa87.keygen(subSeed(seed, 'extrovert/v2/ml-dsa-87'));
    const publicKey = concat(ed25519.getPublicKey(edSecret), dsa.publicKey);
    return { seed, edSecret, dsaSecret: dsa.secretKey, publicKey, machineId: deriveMachineId(publicKey) };
}

export function generateIdentity(): Identity {
    return identityFromSeed(crypto.getRandomValues(new Uint8Array(32)));
}

/** 26 base32 chars (130 bits) of sha256 over the hybrid identity key: an id the key proves. */
export function deriveMachineId(identityKey: Uint8Array): string {
    if (identityKey.length !== IDENTITY_KEY_BYTES) throw new TypeError(`identity key must be ${IDENTITY_KEY_BYTES} bytes`);
    return base32lower(sha256(concat('extrovert/v2/id', identityKey))).slice(0, 26);
}

/** 100-bit human-comparable fingerprint, e.g. ABCD-EFGH-2345-6789-WXYZ. */
export function fingerprint(machineId: string): string {
    return machineId.slice(0, 20).toUpperCase().match(/.{4}/g)!.join('-');
}

export interface HttpSigningInput {
    origin: string;
    machineId: string;
    method: string;
    pathAndQuery: string;
    timestampMs: number;
    nonce: Uint8Array;
    body: Uint8Array;
}

export function httpSigningBytes(input: HttpSigningInput): Uint8Array {
    return concat(
        'extrovert/v2/http\0',
        lp(input.origin),
        lp(input.machineId),
        lp(input.method.toUpperCase()),
        lp(input.pathAndQuery),
        u64be(input.timestampMs),
        lp(input.nonce),
        sha256(input.body),
    );
}

/** Ed25519 signature ‖ ML-DSA-87 signature, both over `message`. */
export function sign(identity: Identity, message: Uint8Array): Uint8Array {
    return concat(ed25519.sign(message, identity.edSecret), ml_dsa87.sign(message, identity.dsaSecret));
}

export function verify(identityKey: Uint8Array, message: Uint8Array, signature: Uint8Array): boolean {
    if (identityKey.length !== IDENTITY_KEY_BYTES || signature.length !== SIGNATURE_BYTES) return false;
    try {
        return (
            ed25519.verify(signature.subarray(0, ED25519_SIG), message, identityKey.subarray(0, ED25519_PUBLIC)) &&
            ml_dsa87.verify(signature.subarray(ED25519_SIG), message, identityKey.subarray(ED25519_PUBLIC))
        );
    } catch {
        return false;
    }
}
