import { defineConfig } from 'tsdown';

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
});
