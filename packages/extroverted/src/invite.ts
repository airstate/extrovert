/** Claude Code sets this; "cli" is the terminal, where a monospace box lines up. */
export const inTerminal = (env: NodeJS.ProcessEnv = process.env): boolean => (env.CLAUDE_CODE_ENTRYPOINT ?? 'cli') === 'cli';

// No scheme: agents know it is a URL, and people read the bare address more easily.
const joinLine = (url: string) => `ask your claude to "join by curling ${url.replace(/^https?:\/\//, '')}"`;

/**
 * The join line Claude shows its human after room:create: boxed in a terminal, a markdown
 * quote elsewhere (Claude Desktop renders replies in a proportional font, which breaks the box).
 */
export function inviteCard(url: string, terminal = inTerminal()): string {
    return card('extroverted', joinLine(url), terminal);
}

/** This machine's fingerprint, for the joining human to compare with what the owner is shown. */
export function fingerprintCard(fingerprint: string, terminal = inTerminal()): string {
    return card('your fingerprint', fingerprint, terminal, true);
}

function card(title: string, line: string, terminal: boolean, bold = false): string {
    if (!terminal) return `> ${bold ? `**${line}**` : line}`;
    const head = `─ ${title} `;
    const inner = Math.max(line.length, head.length) + 2;
    return [
        `╭${head}${'─'.repeat(inner - head.length)}╮`,
        `│ ${line.padEnd(inner - 2)} │`,
        `╰${'─'.repeat(inner)}╯`,
    ].join('\n');
}
