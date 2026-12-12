import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

import { b64u, fromB64u } from './crypto/encode.js';
import { generateIdentity, type Identity, identityFromSecret } from './crypto/identity.js';
import { CliError } from './errors.js';

interface IdentityFile {
    v: 1;
    machineId: string;
    secretKey: string;
}

/** Loads this machine's identity, creating it (mode 0600) on first run. */
export function loadIdentity(home: string): Identity {
    const path = join(home, 'identity.json');
    let raw: string;
    try {
        raw = readFileSync(path, 'utf8');
    } catch {
        const identity = generateIdentity();
        const file: IdentityFile = { v: 1, machineId: identity.machineId, secretKey: b64u(identity.secretKey) };
        // wx: never overwrite an identity another process created a moment ago.
        try {
            writeFileSync(path, `${JSON.stringify(file, null, 2)}\n`, { mode: 0o600, flag: 'wx' });
            return identity;
        } catch {
            raw = readFileSync(path, 'utf8');
        }
    }
    const file = JSON.parse(raw) as IdentityFile;
    const identity = identityFromSecret(fromB64u(file.secretKey));
    if (file.v !== 1 || identity.machineId !== file.machineId) {
        throw new CliError('identity_corrupt', `${path} is corrupt; move it aside to create a new identity (peers will see a new, unverified machine).`);
    }
    return identity;
}
