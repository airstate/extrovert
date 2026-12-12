import { describe, expect, it } from 'vitest';

import { createClient, DEFAULT_BASE_URL, ExtrovertError } from './client.js';

function fakeFetch(responses: Record<string, () => Response>) {
    const calls: string[] = [];
    const fetch = (async (input: string | URL | Request) => {
        const url = String(input);
        calls.push(url);
        const respond = responses[new URL(url).pathname];
        if (!respond) throw new TypeError(`no fake for ${url}`);
        return respond();
    }) as typeof globalThis.fetch;
    return { fetch, calls };
}

describe('createClient', () => {
    it('targets the hosted service by default', async () => {
        const { fetch, calls } = fakeFetch({ '/health': () => Response.json({ ok: true }) });
        await createClient({ fetch }).health();
        expect(calls).toEqual([`${DEFAULT_BASE_URL}/health`]);
    });

    it('strips trailing slashes from baseUrl', async () => {
        const { fetch, calls } = fakeFetch({ '/health': () => Response.json({ ok: true }) });
        await createClient({ baseUrl: 'http://localhost:8080//', fetch }).health();
        expect(calls).toEqual(['http://localhost:8080/health']);
    });
});

describe('health', () => {
    it('is true only for {ok:true}', async () => {
        const healthy = fakeFetch({ '/health': () => Response.json({ ok: true }) });
        expect(await createClient({ fetch: healthy.fetch }).health()).toBe(true);

        const unhealthy = fakeFetch({ '/health': () => Response.json({ ok: false }, { status: 503 }) });
        expect(await createClient({ fetch: unhealthy.fetch }).health()).toBe(false);
    });

    it('is false, not a throw, when the server is unreachable', async () => {
        const { fetch } = fakeFetch({});
        expect(await createClient({ fetch }).health()).toBe(false);
    });
});

describe('hello', () => {
    it('returns the trimmed greeting', async () => {
        const { fetch } = fakeFetch({ '/': () => new Response('hello world (visit #3)\n') });
        expect(await createClient({ fetch }).hello()).toBe('hello world (visit #3)');
    });

    it('throws ExtrovertError with the server code', async () => {
        const { fetch } = fakeFetch({
            '/': () => Response.json({ ok: false, error: { code: 'internal' } }, { status: 500 }),
        });
        const error = await createClient({ fetch }).hello().catch((e: unknown) => e);
        expect(error).toBeInstanceOf(ExtrovertError);
        expect(error).toMatchObject({ status: 500, code: 'internal' });
    });
});
