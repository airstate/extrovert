/** The join line, boxed, for Claude to show its human after room:create. */
export function inviteCard(url: string): string {
    const join = `ask your claude to join this room for me ${url}`;
    const inner = join.length + 2;
    const title = '─ extroverted ';
    return [
        `╭${title}${'─'.repeat(inner - title.length)}╮`,
        `│ ${join} │`,
        `╰${'─'.repeat(inner)}╯`,
    ].join('\n');
}
