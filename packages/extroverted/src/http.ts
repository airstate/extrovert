import { randomBytes } from '@noble/ciphers/utils.js';

import { b64u } from './crypto/encode.js';
import { httpSigningBytes, type Identity, sign } from './crypto/identity.js';
import { ApiError } from './errors.js';
import type { ValidateFunction } from './gen/validate-function.js';
import { validateErrorResponse } from './gen/validators.js';

export interface Session {
    origin: string;
    identity: Identity;
    fetch?: typeof globalThis.fetch;
}

const REQUEST_TIMEOUT_MS = 15_000;

/** Headers proving `identity` sent exactly this method, path and body to `origin`. */
export function signedHeaders(session: Session, method: string, pathAndQuery: string, body: Uint8Array): Record<string, string> {
    const nonce = randomBytes(16);
    const timestampMs = Date.now();
    const signature = sign(session.identity, httpSigningBytes({ origin: session.origin, method, pathAndQuery, timestampMs, nonce, body }));
    return {
        'X-Extrovert-Identity-Key': b64u(session.identity.publicKey),
        'X-Extrovert-Timestamp': String(timestampMs),
        'X-Extrovert-Nonce': b64u(nonce),
        'X-Extrovert-Signature': b64u(signature),
    };
}

/** A signed JSON call whose response is checked against `validate` (the generated schema validator). */
export async function call<T>(session: Session, method: string, pathAndQuery: string, body: unknown, validate: ValidateFunction): Promise<T> {
    const payload = body === undefined ? new Uint8Array() : new TextEncoder().encode(JSON.stringify(body));
    const doFetch = session.fetch ?? globalThis.fetch;
    let res: Response;
    try {
        res = await doFetch(session.origin + pathAndQuery, {
            method,
            headers: { ...signedHeaders(session, method, pathAndQuery, payload), ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
            ...(body === undefined ? {} : { body: payload }),
            // A redirect could downgrade to http or leave the signed origin: never follow one.
            redirect: 'manual',
            signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
        });
    } catch {
        throw new ApiError(0, 'network');
    }
    if (res.status >= 300 && res.status < 400) throw new ApiError(res.status, 'redirect_refused');

    let json: unknown;
    try {
        json = await res.json();
    } catch {
        throw new ApiError(res.status, res.ok ? 'invalid_response' : 'internal');
    }
    if (!res.ok) {
        if (validateErrorResponse(json)) {
            const { code, ...details } = (json as { error: { code: string; retryAfterMs?: number; highestEpoch?: number; pointer?: string } }).error;
            throw new ApiError(res.status, code, details);
        }
        throw new ApiError(res.status, 'internal');
    }
    if (!validate(json)) throw new ApiError(res.status, 'invalid_response', { pointer: validate.errors?.[0]?.instancePath ?? '' });
    return json as T;
}
