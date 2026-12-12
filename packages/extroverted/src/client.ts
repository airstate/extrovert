export const DEFAULT_BASE_URL = 'https://extrovert-cloud.airstate.dev';

export interface ClientOptions {
    /** extrovert-core's origin. Defaults to the hosted service. */
    baseUrl?: string;
    /** Injected for tests and non-global runtimes. */
    fetch?: typeof globalThis.fetch;
    /** Per-request timeout in milliseconds. */
    timeoutMs?: number;
}

/** A non-2xx answer from extrovert-core, carrying its stable error code when it sent one. */
export class ExtrovertError extends Error {
    constructor(
        readonly status: number,
        readonly code: string | undefined,
    ) {
        super(`extrovert-core answered ${status}${code ? ` (${code})` : ''}`);
        this.name = 'ExtrovertError';
    }
}

export interface Client {
    /** True when extrovert-core and its database answer. Never throws for an unhealthy server. */
    health(): Promise<boolean>;
    /** The server's greeting, which records a visit. */
    hello(): Promise<string>;
}

export function createClient(options: ClientOptions = {}): Client {
    const baseUrl = (options.baseUrl ?? DEFAULT_BASE_URL).replace(/\/+$/, '');
    const fetchImpl = options.fetch ?? globalThis.fetch;
    const timeoutMs = options.timeoutMs ?? 10_000;

    const request = (path: string) =>
        fetchImpl(`${baseUrl}${path}`, { signal: AbortSignal.timeout(timeoutMs) });

    return {
        async health() {
            try {
                const response = await request('/health');
                if (!response.ok) return false;
                const body = (await response.json()) as { ok?: unknown };
                return body.ok === true;
            } catch {
                return false;
            }
        },

        async hello() {
            const response = await request('/');
            if (!response.ok) throw new ExtrovertError(response.status, await errorCode(response));
            return (await response.text()).trim();
        },
    };
}

async function errorCode(response: Response): Promise<string | undefined> {
    try {
        const body = (await response.json()) as { error?: { code?: unknown } };
        return typeof body.error?.code === 'string' ? body.error.code : undefined;
    } catch {
        return undefined;
    }
}
