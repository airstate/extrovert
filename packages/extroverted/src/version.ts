declare const __EXTROVERT_VERSION__: string | undefined;

/** Injected from package.json by tsdown (see tsdown.config.ts); "dev" when run unbundled. */
export const VERSION: string = typeof __EXTROVERT_VERSION__ === 'string' ? __EXTROVERT_VERSION__ : 'dev';
