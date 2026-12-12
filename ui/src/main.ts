// Pages arrive as finished HTML styled by CSS alone. This only adds copy-to-clipboard:
// clicking the line (already select-all in CSS) or "click to copy" copies it.
document.addEventListener('click', async (event) => {
    const target = event.target as Element | null;
    const box = target?.closest<HTMLElement>('[data-copy-box]');
    if (!box || !target?.closest('[data-copy], [data-copy-button]')) return;
    const line = box.querySelector<HTMLElement>('[data-copy]');
    const label = box.querySelector<HTMLElement>('[data-copy-button]');
    if (!line) return;
    const range = document.createRange();
    range.selectNodeContents(line);
    getSelection()?.removeAllRanges();
    getSelection()?.addRange(range);
    try {
        await navigator.clipboard.writeText(line.textContent?.trim() ?? '');
    } catch {
        return; // the line stays selected, so Cmd/Ctrl+C still works
    }
    if (label) {
        label.textContent = 'copied';
        setTimeout(() => (label.textContent = 'click to copy'), 2000);
    }
});
