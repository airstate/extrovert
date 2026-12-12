import { execFileSync } from 'node:child_process';
import { userInfo } from 'node:os';

/** Fits the server's name pattern: letters, digits, space and ._'()- , starting with a letter or digit. */
export function cleanName(raw: string | undefined): string | undefined {
    const cleaned = (raw ?? '').normalize('NFC').replace(/[^\p{L}\p{N} ._'()-]/gu, '').replace(/^[^\p{L}\p{N}]+/u, '').trim().slice(0, 64);
    return cleaned || undefined;
}

// Defaults so nobody is asked for names: the git author name (else the OS user). The alias
// is neutral on purpose: folder names can reveal private projects to peers and the room page.
export function defaultUserName(): string {
    let git: string | undefined;
    try {
        git = execFileSync('git', ['config', 'user.name'], { encoding: 'utf8', timeout: 2000, stdio: ['ignore', 'pipe', 'ignore'] });
    } catch {
        git = undefined;
    }
    let os: string | undefined;
    try {
        os = userInfo().username;
    } catch {
        os = undefined;
    }
    return cleanName(git) ?? cleanName(os) ?? 'Someone';
}

export function defaultAlias(): string {
    return 'Claude Code';
}
