// Byte encodings shared by every signed or hashed structure. The layouts are pinned by
// schema/vectors/*.json; changing anything here is a protocol break.
const utf8 = new TextEncoder();

export function bytes(value: Uint8Array | string): Uint8Array {
    return typeof value === 'string' ? utf8.encode(value) : value;
}

export function concat(...parts: (Uint8Array | string)[]): Uint8Array {
    const chunks = parts.map(bytes);
    const out = new Uint8Array(chunks.reduce((sum, chunk) => sum + chunk.length, 0));
    let offset = 0;
    for (const chunk of chunks) {
        out.set(chunk, offset);
        offset += chunk.length;
    }
    return out;
}

/** Length-prefixed field: u16be(len) ‖ bytes. Prevents concatenation ambiguity. */
export function lp(value: Uint8Array | string): Uint8Array {
    const body = bytes(value);
    if (body.length > 0xffff) throw new RangeError('lp: field longer than 65535 bytes');
    return concat(u16be(body.length), body);
}

export function u16be(n: number): Uint8Array {
    return new Uint8Array([(n >>> 8) & 0xff, n & 0xff]);
}

export function u32be(n: number): Uint8Array {
    if (!Number.isInteger(n) || n < 0 || n > 0xffffffff) throw new RangeError(`u32be: ${n}`);
    const out = new Uint8Array(4);
    new DataView(out.buffer).setUint32(0, n);
    return out;
}

export function u64be(n: number | bigint): Uint8Array {
    const value = BigInt(n);
    if (value < 0n || value > 0xffffffffffffffffn) throw new RangeError(`u64be: ${n}`);
    const out = new Uint8Array(8);
    new DataView(out.buffer).setBigUint64(0, value);
    return out;
}

export function b64u(data: Uint8Array): string {
    return Buffer.from(data).toString('base64url');
}

export function fromB64u(text: string): Uint8Array {
    if (!/^[A-Za-z0-9_-]*$/.test(text)) throw new TypeError('fromB64u: not base64url');
    return new Uint8Array(Buffer.from(text, 'base64url'));
}

export function hex(data: Uint8Array): string {
    return Buffer.from(data).toString('hex');
}

const BASE32 = 'abcdefghijklmnopqrstuvwxyz234567';

/** RFC 4648 base32, lowercase, no padding. */
export function base32lower(data: Uint8Array): string {
    let out = '';
    let buffer = 0;
    let bits = 0;
    for (const byte of data) {
        buffer = (buffer << 8) | byte;
        bits += 8;
        while (bits >= 5) {
            out += BASE32[(buffer >>> (bits - 5)) & 31];
            bits -= 5;
        }
        buffer &= (1 << bits) - 1;
    }
    if (bits > 0) out += BASE32[(buffer << (5 - bits)) & 31];
    return out;
}

/** Canonical server origin, the `S` in every signed structure: lowercase scheme://host[:port]. */
export function canonicalOrigin(url: string): string {
    return new URL(url).origin.toLowerCase();
}

export function equalBytes(a: Uint8Array, b: Uint8Array): boolean {
    if (a.length !== b.length) return false;
    let diff = 0;
    for (let i = 0; i < a.length; i++) diff |= a[i]! ^ b[i]!;
    return diff === 0;
}
