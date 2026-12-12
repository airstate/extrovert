import { accessSync, constants, mkdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';

import { CliError } from './errors.js';

/** $EXTROVERT_HOME, default ~/.extrovert. A second directory simulates a second machine. */
export function extrovertHome(env: NodeJS.ProcessEnv = process.env): string {
    const dir = env.EXTROVERT_HOME?.trim() || join(homedir(), '.extrovert');
    try {
        mkdirSync(dir, { recursive: true, mode: 0o700 });
        accessSync(dir, constants.W_OK);
    } catch {
        throw new CliError('home_not_writable', `Cannot write to ${dir}. Set EXTROVERT_HOME to a writable directory.`);
    }
    return dir;
}
