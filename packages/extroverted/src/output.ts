// Everything the CLI prints for Claude: one XML element per event, attributes first, then
// a line of plain prose, then any content. S2 showed the Monitor harness delivers a whole
// multi-line block as one notification but drops blank lines, so nothing relies on them.
// Peer-supplied text is fenced with a backtick run longer than any inside it, so it can
// never close the surrounding tag.

export type Attrs = Record<string, string | number | boolean | undefined>;

function escapeAttr(value: string): string {
    return value.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/\n/g, ' ');
}

export function fence(body: string, lang = 'markdown'): string {
    const longest = Math.max(3, ...[...body.matchAll(/`+/g)].map((m) => m[0].length));
    const ticks = '`'.repeat(longest + 1);
    return `${ticks}${lang}\n${body.replace(/\n+$/, '')}\n${ticks}`;
}

export function tag(name: string, attrs: Attrs, prose: string, content?: string): string {
    const rendered = Object.entries(attrs)
        .filter(([, v]) => v !== undefined)
        .map(([k, v]) => ` ${k}="${escapeAttr(String(v))}"`)
        .join('');
    const lines = [`<${name}${rendered}>`, prose.trim()];
    if (content !== undefined) lines.push(content);
    lines.push(`</${name}>`);
    return lines.join('\n');
}

/** Self-closing child element, for <peer/> inside <init>. */
export function empty(name: string, attrs: Attrs): string {
    const rendered = Object.entries(attrs)
        .filter(([, v]) => v !== undefined)
        .map(([k, v]) => ` ${k}="${escapeAttr(String(v))}"`)
        .join('');
    return `<${name}${rendered}/>`;
}

/** Each event in a single write, so the Monitor sees whole blocks. */
export function emit(text: string): void {
    process.stdout.write(`${text}\n`);
}
