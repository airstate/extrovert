// Injected by core into index.html as window.__EXTROVERT__. Opening the Vite dev server
// directly (without core) falls back to VITE_* env so pages still render something useful.
export interface ExtrovertConfig {
  baseUrl: string
  dev: boolean
  room?: string
  joinMessage?: string
  createMessage?: string
  html: string
}

declare global {
  interface Window {
    __EXTROVERT__?: ExtrovertConfig
  }
}

export const config: ExtrovertConfig = window.__EXTROVERT__ ?? {
  baseUrl: import.meta.env.VITE_EXTROVERT_CORE_URL ?? window.location.origin,
  dev: true,
  html: '<p>Open this page through core (EXTROVERT_UI_DEV_URL) to see server-rendered content.</p>',
}
