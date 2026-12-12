import { readFileSync } from 'node:fs';

import { defineConfig } from 'tsdown';

const { version } = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')) as { version: string };

// One self-contained ESM file per entry: every dependency is bundled so `npx extroverted`
// installs nothing at runtime.
export default defineConfig({
    entry: ['src/cli.ts', 'src/index.ts'],
    format: 'esm',
    platform: 'node',
    target: 'node22',
    dts: { entry: 'src/index.ts' },
    clean: true,
    fixedExtension: false,
    minify: true,
    noExternal: [/.*/],
    define: { __EXTROVERT_VERSION__: JSON.stringify(version) },
});
