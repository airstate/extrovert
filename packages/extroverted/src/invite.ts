/** Claude Code sets this; "cli" is the terminal, where a monospace box lines up. */
export const inTerminal = (env: NodeJS.ProcessEnv = process.env): boolean => (env.CLAUDE_CODE_ENTRYPOINT ?? 'cli') === 'cli';

const joinLine = (url: string) => `ask your claude to "join by curling ${url}"`;

/**
 * The join line Claude shows its human after room:create: boxed in a terminal, a markdown
 * quote elsewhere (Claude Desktop renders replies in a proportional font, which breaks the box).
 */
export function inviteCard(url: string, terminal = inTerminal()): string {
    const join = joinLine(url);
    if (!terminal) return `> ${join}`;
    const inner = join.length + 2;
    const title = '─ extroverted ';
    return [
        `╭${title}${'─'.repeat(inner - title.length)}╮`,
        `│ ${join} │`,
        `╰${'─'.repeat(inner)}╯`,
    ].join('\n');
}
