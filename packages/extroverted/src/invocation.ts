import { getLocalPeer } from './home.js';

// How to tell Claude to run this CLI again, matching how it was started this time.
export function cliCommand(insecure: boolean): string {
    const peer = getLocalPeer();
    const flag = (insecure ? ' --insecure' : '') + (peer ? ` --local-peer ${peer}` : '');
    const override = process.env.EXTROVERT_CLI?.trim();
    if (override) return override + flag;
    const script = process.argv[1] ?? '';
    if (script.includes('/_npx/')) return `npx -y extroverted@latest${flag}`;
    if (script.includes('/dlx') || script.includes('/.pnpm/')) return `pnpm dlx extroverted@latest${flag}`;
    if (script.includes('/.bun/') || script.includes('/bunx-')) return `bun x extroverted@latest${flag}`;
    return `node ${script}${flag}`;
}

export function roomUrl(origin: string, key: string): string {
    return `${origin}/r/${key}`;
}
