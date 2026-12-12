import { describe, expect, it } from 'vitest';

import { DEFAULT_SERVER, resolveTarget } from './server.js';

const KEY = 'abcdefghijkl-room';

describe('resolveTarget', () => {
    it('defaults to the hosted server', () => {
        expect(resolveTarget({ room: KEY, insecure: false })).toEqual({ origin: DEFAULT_SERVER, room: KEY });
    });
    it('takes the server from a room URL, port included', () => {
        expect(resolveTarget({ room: `https://Example.dev:8443/r/${KEY}/`, insecure: false })).toEqual({ origin: 'https://example.dev:8443', room: KEY });
    });
    it('prefers --server over the env var', () => {
        expect(resolveTarget({ flag: 'https://a.dev', env: 'https://b.dev', insecure: false }).origin).toBe('https://a.dev');
    });
    it('rejects a room URL that conflicts with --server or the env var', () => {
        expect(() => resolveTarget({ room: `https://a.dev/r/${KEY}`, env: 'https://b.dev', insecure: false })).toThrow(/server_conflict|points at/);
        expect(resolveTarget({ room: `https://a.dev/r/${KEY}`, flag: 'https://A.dev/', insecure: false }).origin).toBe('https://a.dev');
    });
    it('refuses plain http without --insecure', () => {
        expect(() => resolveTarget({ room: `http://localhost:8080/r/${KEY}`, insecure: false })).toThrow(/plain http/);
        expect(resolveTarget({ room: `http://localhost:8080/r/${KEY}`, insecure: true }).origin).toBe('http://localhost:8080');
    });
    it('rejects malformed room keys and URLs', () => {
        expect(() => resolveTarget({ room: 'short', insecure: false })).toThrow(/not a valid room key/);
        expect(() => resolveTarget({ room: 'https://a.dev/rooms/x', insecure: false })).toThrow(/not a room URL/);
    });
});
