import { getLocalPeer } from './home.js';
import { VERSION } from './version.js';

// How to tell Claude to run this CLI again, matching how it was started this time.
// Pinned to the running version, so a session keeps running the release its agent vetted.
export function cliCommand(insecure: boolean): string {
    const peer = getLocalPeer();
    const flag = (insecure ? ' --insecure' : '') + (peer ? ` --local-peer ${peer}` : '');
    const override = process.env.EXTROVERT_CLI?.trim();
    if (override) return override + flag;
    const script = process.argv[1] ?? '';
    if (script.includes('/_npx/')) return `npx -y extroverted@${VERSION}${flag}`;
    if (script.includes('/dlx') || script.includes('/.pnpm/')) return `pnpm dlx extroverted@${VERSION}${flag}`;
    if (script.includes('/.bun/') || script.includes('/bunx-')) return `bun x extroverted@${VERSION}${flag}`;
    return `node ${script}${flag}`;
}

export function roomUrl(origin: string, key: string): string {
    return `${origin}/r/${key}`;
}
