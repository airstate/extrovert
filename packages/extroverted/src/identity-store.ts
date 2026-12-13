import { readFileSync, renameSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

import { b64u, fromB64u } from './crypto/encode.js';
import { generateIdentity, type Identity, identityFromSeed } from './crypto/identity.js';
import { CliError } from './errors.js';

interface IdentityFile {
    v: 2;
    machineId: string;
    seed: string;
}

/** Loads this machine's identity, creating it (mode 0600) on first run. */
export function loadIdentity(home: string): Identity {
    const path = join(home, 'identity.json');
    let raw = read(path);
    if (raw !== undefined && (JSON.parse(raw) as { v?: number }).v === 1) {
        // A pre-quantum identity can't sign v2 requests; keep it aside and start a new machine.
        try {
            renameSync(path, join(home, 'identity.v1.json'));
        } catch {
            // Another process moved it first.
        }
        raw = undefined;
    }
    if (raw === undefined) {
        const identity = generateIdentity();
        const file: IdentityFile = { v: 2, machineId: identity.machineId, seed: b64u(identity.seed) };
        // wx: never overwrite an identity another process created a moment ago.
        try {
            writeFileSync(path, `${JSON.stringify(file, null, 2)}\n`, { mode: 0o600, flag: 'wx' });
            return identity;
        } catch {
            raw = readFileSync(path, 'utf8');
        }
    }
    const file = JSON.parse(raw) as IdentityFile;
    const identity = file.v === 2 ? identityFromSeed(fromB64u(file.seed)) : undefined;
    if (!identity || identity.machineId !== file.machineId) {
        throw new CliError('identity_corrupt', `${path} is corrupt; move it aside to create a new identity (peers will see a new, unverified machine).`);
    }
    return identity;
}

function read(path: string): string | undefined {
    try {
        return readFileSync(path, 'utf8');
    } catch {
        return undefined;
    }
}
