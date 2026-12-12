import { accessSync, constants, mkdirSync, readdirSync, readFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';

import { CliError } from './errors.js';

let localPeer: string | undefined;

export const LOCAL_PEER_PATTERN = /^[a-z0-9][a-z0-9-]{0,31}$/;

/**
 * --local-peer: a separate identity on this same computer (base/local/<name>), so two Claude
 * sessions on one machine can be two peers, e.g. someone trying extroverted by themselves.
 */
export function setLocalPeer(name: string | undefined): void {
    if (name !== undefined && !LOCAL_PEER_PATTERN.test(name)) {
        throw new CliError('bad_local_peer', '--local-peer takes a short name of a-z, 0-9 and -, like "test".');
    }
    localPeer = name;
}

export function getLocalPeer(): string | undefined {
    return localPeer;
}

/** $EXTROVERT_HOME, default ~/.extrovert; the --local-peer subdirectory when one is set. */
export function extrovertHome(env: NodeJS.ProcessEnv = process.env): string {
    return ensureDir(localPeer ? join(baseHome(env), 'local', localPeer) : baseHome(env));
}

export function localHome(name: string, env: NodeJS.ProcessEnv = process.env): string {
    return join(baseHome(env), 'local', name);
}

function baseHome(env: NodeJS.ProcessEnv): string {
    return ensureDir(env.EXTROVERT_HOME?.trim() || join(homedir(), '.extrovert'));
}

/** Machine ids of every identity on this computer: the main one and each --local-peer. */
export function localMachineIds(env: NodeJS.ProcessEnv = process.env): Set<string> {
    const base = baseHome(env);
    const homes = [base];
    try {
        for (const name of readdirSync(join(base, 'local'))) homes.push(join(base, 'local', name));
    } catch {
        // no local peers yet
    }
    const ids = new Set<string>();
    for (const home of homes) {
        try {
            const id = (JSON.parse(readFileSync(join(home, 'identity.json'), 'utf8')) as { machineId?: unknown }).machineId;
            if (typeof id === 'string') ids.add(id);
        } catch {
            // no identity there yet
        }
    }
    return ids;
}

function ensureDir(dir: string): string {
    try {
        mkdirSync(dir, { recursive: true, mode: 0o700 });
        accessSync(dir, constants.W_OK);
    } catch {
        throw new CliError('home_not_writable', `Cannot write to ${dir}. Set EXTROVERT_HOME to a writable directory.`);
    }
    return dir;
}
