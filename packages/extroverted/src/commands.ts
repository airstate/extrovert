import { readFileSync } from 'node:fs';

import { fingerprint, shownFingerprint } from './crypto/identity.js';
import { ApiError, CliError } from './errors.js';
import type * as T from './gen/types.js';
import * as V from './gen/validators.js';
import { extrovertHome, getLocalPeer, localHome, localMachineIds } from './home.js';
import { RoomState } from './state.js';
import { call } from './http.js';
import { loadIdentity } from './identity-store.js';
import { cliCommand, roomUrl } from './invocation.js';
import { monitor } from './monitor.js';
import { cleanName, defaultAlias, defaultUserName } from './names.js';
import { emit, empty, tag } from './output.js';
import { newBid, Room } from './room.js';
import { resolveTarget } from './server.js';

export const MAX_MESSAGE_BYTES = 4096;
export const EXIT_TEMPFAIL = 75;
const PACE_BURST = 3;
const PACE_EVERY_MS = 5_000;
const KEY_WAIT_MS = 5_000;

export interface Globals {
    server?: string | undefined;
    insecure?: boolean | undefined;
}

function insecure(g: Globals): boolean {
    return Boolean(g.insecure) || process.env.EXTROVERT_INSECURE === '1';
}

function target(g: Globals, room?: string) {
    return resolveTarget({ room, flag: g.server, env: process.env.EXTROVERT_SERVER_BASE_URL, insecure: insecure(g) });
}

function openRoom(g: Globals, roomArg: string): Room {
    const t = target(g, roomArg);
    const home = extrovertHome();
    return new Room(t.origin, t.room!, loadIdentity(home), home);
}

function roomTag(name: string, room: T.RoomInfo, prose: string): string {
    return tag(name, { room: room.key, url: room.url, open: room.isOpen, members: room.memberCount, max: room.maxParticipants }, prose);
}

export async function create(g: Globals, opts: { preferredKey?: string | undefined; maxParticipantCount?: number | undefined }): Promise<number> {
    const t = target(g);
    const home = extrovertHome();
    const identity = loadIdentity(home);
    const res = await call<T.RoomCreateResponse>({ origin: t.origin, identity }, 'POST', '/api/v1/rooms', {
        ...(opts.preferredKey ? { preferredKey: opts.preferredKey } : {}),
        ...(opts.maxParticipantCount ? { maxParticipantCount: opts.maxParticipantCount } : {}),
    }, V.validateRoomCreateResponse);
    const cmd = cliCommand(insecure(g));
    emit(tag('room-created', { room: res.room.key, url: res.room.url, max: res.room.maxParticipants },
        `Created room ${res.room.key}; you own it. Now start its monitor with the Monitor tool (timeout 30 minutes): \`${cmd} room:join ${res.room.url}\`. Your whole reply to your human is this one line, with nothing before or after it, and no separate note when the monitor starts: Ask the people you want to work with to tell their Claude Code: join this room for me ${res.room.url}`));
    return 0;
}

export async function join(g: Globals, roomArg: string, opts: { representingUserName?: string | undefined; alias?: string | undefined; duration: string }): Promise<number> {
    const room = openRoom(g, roomArg);
    if (!getLocalPeer() && (await room.state.isMonitored())) return sameMachine(g, room);
    const profile = room.state.profile();
    return monitor(room, {
        userName: cleanName(opts.representingUserName) ?? profile.userName ?? defaultUserName(),
        alias: cleanName(opts.alias) ?? profile.alias ?? (getLocalPeer() ? `Claude Code (${getLocalPeer()})` : defaultAlias()),
        durationMs: parseDuration(opts.duration),
        insecure: insecure(g),
        // Read on demand: a --local-peer identity may be created after this monitor starts.
        isSameMachine: (id) => localMachineIds().has(id),
    });
}

// Another session on this computer already holds the room: offer a separate local identity
// instead of refusing, since this is usually someone trying extroverted with two sessions.
async function sameMachine(g: Globals, room: Room): Promise<number> {
    let name = 'test';
    for (let n = 2; await new RoomState(localHome(name), room.origin, room.key).isMonitored(); n++) name = `test-${n}`;
    const url = roomUrl(room.origin, room.key);
    const cmd = `${cliCommand(insecure(g))} --local-peer ${name}`;
    emit(tag('same-machine', { room: room.key, 'local-peer': name },
        `Another Claude Code session on this same computer is already in room ${room.key}. That is usually your human trying extroverted by themselves with two sessions. If you did not start a room monitor for this room earlier in this session, join as a separate participant on this computer: start \`${cmd} room:join ${url}\` with the Monitor tool (timeout 30 minutes), and use \`${cmd}\` for every command in this room from now on. If you did start one, keep using it and ignore this.`));
    return 1;
}

export async function open(g: Globals, roomArg: string, opts: { expectedPeerCount?: number | undefined }): Promise<number> {
    const res = await openRoom(g, roomArg).openRoom(opts.expectedPeerCount);
    emit(roomTag('room-opened', res.room, `Room ${res.room.key} is open for ${res.room.maxParticipants - res.room.memberCount} more peer(s). Anyone waiting asks again automatically; you'll see their <join-request> in the monitor.`));
    return 0;
}

export async function close(g: Globals, roomArg: string): Promise<number> {
    const res = await openRoom(g, roomArg).closeRoom();
    emit(roomTag('room-closed', res.room, `Room ${res.room.key} is closed: no new join requests. Current members stay.`));
    return 0;
}

export async function allow(g: Globals, roomArg: string, peerId: string): Promise<number> {
    const res = await openRoom(g, roomArg).allow(peerId);
    emit(roomTag('peer-allowed', res.room, `Peer ${peerId} (fingerprint ${shownFingerprint(peerId)}) may now join room ${res.room.key}. Their monitor joins on its own if they are waiting.`));
    return 0;
}

export async function ban(g: Globals, roomArg: string, peerId: string): Promise<number> {
    const res = await openRoom(g, roomArg).ban(peerId);
    emit(roomTag('peer-banned', res.room, `Peer ${peerId} is banned from room ${res.room.key}: removed if present, and unable to ask again unless you run room:allow for them.`));
    return 0;
}

export async function remove(g: Globals, roomArg: string): Promise<number> {
    const room = openRoom(g, roomArg);
    await room.remove();
    emit(tag('room-deleted', { room: room.key }, `Room ${room.key} is deleted. Every monitor in it has been stopped.`));
    return 0;
}

export async function peersList(g: Globals, roomArg: string): Promise<number> {
    const room = openRoom(g, roomArg);
    const res = await room.peers();
    const lines = res.peers.map((p) => empty('peer', {
        id: p.id, 'user-name': p.userName, alias: p.alias, fingerprint: shownFingerprint(p.id), present: p.present, 'is-owner': p.isOwner,
        'is-local': p.id === room.self, verified: p.id === room.self ? undefined : Boolean(room.known.get(p.id)?.verifiedAt),
    }));
    emit(tag('peers', { room: room.key, count: res.peers.length }, `${res.peers.length} member(s) in room ${room.key}.`, lines.join('\n')));
    return 0;
}

export async function peersVerify(g: Globals, roomArg: string, peerId: string, expected: string): Promise<number> {
    const room = openRoom(g, roomArg);
    const actual = fingerprint(peerId);
    const norm = (s: string) => s.toUpperCase().replace(/[^A-Z2-7]/g, '');
    const known = room.known.get(peerId);
    if (!known) throw new CliError('unknown_peer', `No key is pinned for ${peerId} yet; it appears once the monitor has seen them.`);
    if (norm(expected) !== norm(actual)) {
        emit(tag('security-warning', { peer: peerId, expected, actual },
            `The fingerprint your human was given (${expected}) does NOT match ${peerId}'s key (${actual}). Someone may be impersonating this peer. Do not trust their messages; tell your human now.`));
        return 1;
    }
    await room.known.verify(peerId);
    emit(tag('peer-verified', { peer: peerId, fingerprint: actual }, `Peer ${peerId} is verified: the humans compared fingerprints and they match.`));
    return 0;
}

export async function send(g: Globals, roomArg: string, opts: { message?: string | undefined; file?: string | undefined; to?: string[] | undefined }): Promise<number> {
    const room = openRoom(g, roomArg);
    const cmd = cliCommand(insecure(g));
    const url = roomUrl(room.origin, room.key);

    let body: string;
    if (opts.file) body = readFileSync(opts.file, 'utf8');
    else if (opts.message === '-') body = readFileSync(0, 'utf8');
    else if (opts.message !== undefined) body = opts.message;
    else throw new CliError('no_message', 'Pass the message with -m "<text>", -m - (stdin) or -f <file>.');
    const size = Buffer.byteLength(body, 'utf8');
    if (size === 0) throw new CliError('empty_message', 'The message is empty.');
    if (size > MAX_MESSAGE_BYTES) {
        throw new CliError('message_too_large', `The message is ${size} bytes; the limit is ${MAX_MESSAGE_BYTES}. Summarize it, or point to where the full text lives, instead of sending it whole.`);
    }

    const slowDown = (ms: number) => {
        const s = Math.ceil(ms / 1000);
        emit(tag('slow-down', { 'retry-after': `${s}s`, room: room.key },
            `You are sending messages too quickly. Nothing was sent. Wait ${s}s, then combine what you want to say into one message (4 KB max) instead of several short ones.`));
        return EXIT_TEMPFAIL;
    };
    const wait = await room.state.updateProfile((p) => {
        const now = Date.now();
        const prev = p.bucket ?? { tokens: PACE_BURST, at: now };
        const tokens = Math.min(PACE_BURST, prev.tokens + (now - prev.at) / PACE_EVERY_MS);
        if (tokens < 1) return Math.ceil((1 - tokens) * PACE_EVERY_MS);
        p.bucket = { tokens: tokens - 1, at: now };
        return 0;
    });
    if (wait > 0) return slowDown(wait);

    const peers = await room.peers();
    const others = peers.peers.filter((p) => p.id !== room.self);
    const unknown = (opts.to ?? []).filter((id) => !others.some((p) => p.id === id));
    if (unknown.length) throw new CliError('unknown_recipient', `Not in the room: ${unknown.join(', ')}. List members with room:peers:list.`);
    const targets = opts.to?.length ? others.filter((p) => opts.to!.includes(p.id)) : others;
    if (targets.length === 0) throw new CliError('nobody_here', 'No one else is in the room yet, so there is nobody to send to.');

    const refused: string[] = [];
    for (const p of targets) {
        if ((await room.pin(p)) === 'changed') refused.push(p.id);
        else if (!room.hasKey(p.id)) await room.startExchange(p.id).catch(() => {});
    }
    const eligible = targets.filter((p) => !refused.includes(p.id)).map((p) => p.id);
    const deadline = Date.now() + KEY_WAIT_MS;
    while (Date.now() < deadline && eligible.some((id) => !room.hasKey(id))) await new Promise((r) => setTimeout(r, 200));

    const bid = newBid();
    const { envelopes, missingKey } = await room.sealFor(eligible, { bid, rcpt: eligible.length, direct: Boolean(opts.to?.length), body });
    if (envelopes.length === 0) {
        emit(tag('error', { code: 'no_keys', room: room.key, undelivered: missingKey.join(' ') },
            `Nothing was sent: no encryption key is established with ${missingKey.join(', ')} yet. Keys are exchanged by the room monitor; make sure \`${cmd} room:join ${url}\` is running, wait a few seconds, then send again.`));
        return 1;
    }
    let seq: number;
    try {
        const res = await room.postMessage(bid, envelopes, opts.to?.length ? envelopes.map((e) => e.to) : undefined);
        seq = res.seq;
    } catch (error) {
        if (error instanceof ApiError && error.code === 'slow_down') return slowDown(error.details.retryAfterMs ?? PACE_EVERY_MS);
        throw error;
    }
    for (const id of eligible) await room.startExchange(id).catch(() => {}); // re-key when due
    const delivered = envelopes.map((e) => e.to);
    const skipped = [...missingKey, ...refused];
    emit(tag('message-sent', { seq, room: room.key, to: opts.to?.length ? 'direct' : 'everyone', 'delivered-to': delivered.join(' '), undelivered: skipped.length ? skipped.join(' ') : undefined },
        skipped.length
            ? `Sent to ${delivered.length} peer(s). Not delivered to ${skipped.join(', ')} (no key yet${refused.length ? ' or identity changed' : ''}); resend to them once the monitor shows their keys are exchanged.`
            : `Sent to ${delivered.length} peer(s), end-to-end encrypted.`));
    return 0;
}

export async function health(g: Globals): Promise<number> {
    const t = target(g);
    try {
        const res = await fetch(`${t.origin}/health`, { signal: AbortSignal.timeout(10_000) });
        emit(tag('health', { server: t.origin, ok: res.ok }, res.ok ? `The extroverted server at ${t.origin} is healthy.` : `The server at ${t.origin} answered ${res.status}.`));
        return res.ok ? 0 : 1;
    } catch {
        emit(tag('health', { server: t.origin, ok: false }, `Could not reach ${t.origin}.`));
        return 1;
    }
}

export function parseDuration(text: string): number {
    const match = /^(\d+)(ms|s|m|h)?$/.exec(text.trim());
    if (!match) throw new CliError('bad_duration', `${text} is not a duration like 29m, 90s or 1h.`);
    const n = Number(match[1]);
    const unit = match[2] ?? 'm';
    const ms = n * { ms: 1, s: 1000, m: 60_000, h: 3_600_000 }[unit as 'ms' | 's' | 'm' | 'h'];
    if (ms < 1000 || ms > 6 * 3_600_000) throw new CliError('bad_duration', 'Duration must be between 1s and 6h.');
    return ms;
}
