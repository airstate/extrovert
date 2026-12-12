// Local state under $EXTROVERT_HOME. Every change is lock → re-read → change → atomic
// write → unlock, and no lock is held across network I/O: `room:join` (the monitor) and
// `room:messages:send` run as separate processes and both advance the ratchets.
import { mkdirSync, readdirSync, readFileSync, renameSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

import lockfile from 'proper-lockfile';

import type { PairState } from './crypto/kx.js';
import { CliError } from './errors.js';

export interface Profile {
    userName?: string;
    alias?: string;
    /** Local mirror of the server's send pacing (burst 3, one per 5 s). */
    bucket?: { tokens: number; at: number };
    /** Set by room:create; the monitor's first <init> shows the invite, then clears it. */
    pendingInvite?: boolean;
}

export interface KnownPeer {
    identityKey: string;
    firstSeen: string;
    verifiedAt?: string;
}

export function readJson<T>(path: string, fallback: T): T {
    try {
        return JSON.parse(readFileSync(path, 'utf8')) as T;
    } catch {
        return fallback;
    }
}

export function writeJson(path: string, value: unknown): void {
    const tmp = `${path}.${process.pid}.tmp`;
    writeFileSync(tmp, `${JSON.stringify(value, null, 2)}\n`, { mode: 0o600 });
    renameSync(tmp, path);
}

const LOCK_OPTIONS = { stale: 10_000, update: 2_000, realpath: false, retries: { retries: 100, minTimeout: 10, maxTimeout: 100 } };

/**
 * Lock for the short read-modify-write sections. proper-lockfile keys its locks by target
 * path, so every lock (state, monitor, known-peers) gets its own target name.
 */
async function withLock<T>(dir: string, fn: () => T, name = 'state'): Promise<T> {
    const release = await lockfile.lock(join(dir, name), LOCK_OPTIONS);
    try {
        return fn();
    } finally {
        await release();
    }
}

export class RoomState {
    readonly dir: string;
    private readonly peersDir: string;

    constructor(
        readonly home: string,
        readonly origin: string,
        readonly room: string,
    ) {
        const host = new URL(origin).host.replace(/[^A-Za-z0-9.-]/g, '_');
        this.dir = join(home, 'servers', host, 'rooms', room);
        this.peersDir = join(this.dir, 'peers');
        mkdirSync(this.peersDir, { recursive: true, mode: 0o700 });
    }

    lastSeq(): number {
        return readJson<{ lastSeq: number }>(join(this.dir, 'cursor.json'), { lastSeq: 0 }).lastSeq;
    }

    saveLastSeq(seq: number): Promise<void> {
        return withLock(this.dir, () => {
            if (seq > this.lastSeq()) writeJson(join(this.dir, 'cursor.json'), { lastSeq: seq });
        });
    }

    profile(): Profile {
        return readJson<Profile>(join(this.dir, 'profile.json'), {});
    }

    updateProfile<T>(fn: (profile: Profile) => T): Promise<T> {
        return withLock(this.dir, () => {
            const profile = this.profile();
            const out = fn(profile);
            writeJson(join(this.dir, 'profile.json'), profile);
            return out;
        });
    }

    pair(peerId: string): PairState | undefined {
        return readJson<PairState | undefined>(join(this.peersDir, `${peerId}.json`), undefined);
    }

    pairIds(): string[] {
        return readdirSync(this.peersDir).filter((f) => f.endsWith('.json')).map((f) => f.slice(0, -5));
    }

    /** Re-reads the pair under the lock and persists what fn returns (undefined: no change). */
    updatePair<T>(peerId: string, fn: (pair: PairState | undefined) => { pair?: PairState; result: T }): Promise<T> {
        return withLock(this.dir, () => {
            const { pair, result } = fn(this.pair(peerId));
            if (pair) writeJson(join(this.peersDir, `${peerId}.json`), pair);
            return result;
        });
    }

    /** One monitor per machine per room, held (and kept fresh) for the monitor's lifetime. */
    isMonitored(): Promise<boolean> {
        return lockfile.check(join(this.dir, 'monitor'), { stale: 15_000, realpath: false }).catch(() => false);
    }

    async holdMonitor(): Promise<() => Promise<void>> {
        try {
            const release = await lockfile.lock(join(this.dir, 'monitor'), { stale: 15_000, update: 5_000, realpath: false, retries: 0 });
            // proper-lockfile (via signal-exit) already frees locks on SIGINT/SIGTERM.
            return () => release().catch((error: { code?: string }) => {
                if (error.code !== 'ERELEASED' && error.code !== 'ENOTACQUIRED') throw error;
            });
        } catch {
            throw new CliError('already-monitoring', `Another room:join is already running for room ${this.room} on this machine. Use that monitor; don't start a second one.`);
        }
    }
}

export class KnownPeers {
    private readonly path: string;

    constructor(home: string) {
        this.path = join(home, 'known-peers.json');
    }

    get(id: string): KnownPeer | undefined {
        return readJson<Record<string, KnownPeer>>(this.path, {})[id];
    }

    /** First sight pins the key; a different key later is refused by the caller. */
    pin(id: string, identityKey: string): Promise<'pinned' | 'known' | 'changed'> {
        return withLock(this.dirOf(), () => {
            const all = readJson<Record<string, KnownPeer>>(this.path, {});
            const existing = all[id];
            if (existing) return existing.identityKey === identityKey ? 'known' : 'changed';
            all[id] = { identityKey, firstSeen: new Date().toISOString() };
            writeJson(this.path, all);
            return 'pinned';
        }, 'known-peers');
    }

    verify(id: string): Promise<boolean> {
        return withLock(this.dirOf(), () => {
            const all = readJson<Record<string, KnownPeer>>(this.path, {});
            const peer = all[id];
            if (!peer) return false;
            peer.verifiedAt = new Date().toISOString();
            writeJson(this.path, all);
            return true;
        }, 'known-peers');
    }

    private dirOf(): string {
        return join(this.path, '..');
    }
}
