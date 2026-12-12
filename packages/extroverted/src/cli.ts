#!/usr/bin/env node
import { parseArgs } from 'node:util';

import { createClient, DEFAULT_BASE_URL } from './client.js';

const usage = `Usage: extroverted <command> [--url <base-url>]

Commands:
  hello    Greet extrovert-core
  health   Exit 0 when extrovert-core is healthy, 1 otherwise

Options:
  --url    extrovert-core origin (default ${DEFAULT_BASE_URL}, or $EXTROVERT_URL)
  --help   Show this help`;

export async function main(argv: string[]): Promise<number> {
    const { values, positionals } = parseArgs({
        args: argv,
        allowPositionals: true,
        options: { url: { type: 'string' }, help: { type: 'boolean', short: 'h' } },
    });

    const command = positionals[0];
    if (values.help || !command) {
        console.log(usage);
        return command || values.help ? 0 : 2;
    }

    const baseUrl = values.url ?? process.env.EXTROVERT_URL;
    const client = createClient(baseUrl ? { baseUrl } : {});

    switch (command) {
        case 'hello':
            console.log(await client.hello());
            return 0;
        case 'health': {
            const healthy = await client.health();
            console.log(healthy ? 'ok' : 'unhealthy');
            return healthy ? 0 : 1;
        }
        default:
            console.error(`unknown command: ${command}\n\n${usage}`);
            return 2;
    }
}

main(process.argv.slice(2)).then(
    (code) => process.exit(code),
    (error: unknown) => {
        console.error(error instanceof Error ? error.message : error);
        process.exit(1);
    },
);
