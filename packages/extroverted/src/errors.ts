/** A failure the CLI reports as an <error code> tag and a non-zero exit. */
export class CliError extends Error {
    constructor(
        readonly code: string,
        message: string,
        readonly exitCode = 1,
    ) {
        super(message);
        this.name = 'CliError';
    }
}

/** A non-2xx answer (or no answer) from the server, with its stable error code. */
export class ApiError extends Error {
    constructor(
        readonly status: number,
        readonly code: string,
        readonly details: { retryAfterMs?: number; highestEpoch?: number; pointer?: string } = {},
    ) {
        super(`server answered ${status || 'nothing'} (${code})`);
        this.name = 'ApiError';
    }

    /** 5xx, 429-style throttles are handled by callers; network failures and 5xx are worth retrying. */
    get retryable(): boolean {
        return this.status === 0 || this.status >= 500;
    }
}
