import { canonicalOrigin } from './crypto/encode.js';
import { CliError } from './errors.js';

export const DEFAULT_SERVER = 'https://extroverted.airstate.dev';
const ROOM_KEY = /^[A-Za-z0-9_-]{12,64}$/;

export interface Target {
    origin: string;
    room?: string;
}

/**
 * Where to talk to: a room URL wins (it names its server), then --server, then
 * EXTROVERT_SERVER_BASE_URL, then the hosted default. Plain http needs --insecure.
 */
export function resolveTarget(input: { room?: string | undefined; flag?: string | undefined; env?: string | undefined; insecure: boolean }): Target {
    const explicit = input.flag?.trim() || input.env?.trim() || undefined;
    let origin: string;
    let room: string | undefined;

    if (input.room && /^https?:\/\//i.test(input.room)) {
        const url = parseUrl(input.room);
        const match = /^\/r\/([^/]+)\/?$/.exec(url.pathname);
        if (!match) throw new CliError('bad_room_url', `${input.room} is not a room URL (expected <server>/r/<room-key>).`);
        origin = canonicalOrigin(url.href);
        room = decodeURIComponent(match[1]!);
        if (explicit && canonicalOrigin(parseUrl(explicit).href) !== origin) {
            throw new CliError('server_conflict', `The room URL points at ${origin} but the server is set to ${explicit}. Drop one of them.`);
        }
    } else {
        origin = canonicalOrigin(parseUrl(explicit ?? DEFAULT_SERVER).href);
        room = input.room;
    }

    if (room !== undefined && !ROOM_KEY.test(room)) throw new CliError('bad_room_key', `${room} is not a valid room key.`);
    const scheme = new URL(origin).protocol;
    if (scheme === 'http:' && !input.insecure) {
        throw new CliError('insecure_server', `Refusing to talk to ${origin} over plain http. Use https, or pass --insecure for local development.`);
    }
    if (scheme !== 'http:' && scheme !== 'https:') throw new CliError('bad_server', `${origin} is not an http(s) server.`);
    return room === undefined ? { origin } : { origin, room };
}

function parseUrl(value: string): URL {
    try {
        return new URL(value);
    } catch {
        throw new CliError('bad_server', `${value} is not a URL.`);
    }
}
