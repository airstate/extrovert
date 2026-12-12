import { Shell } from '@/components/room-page'
import { config } from '@/config'

// Core renders every agent-facing text from Go templates; the UI only frames it.
export function ServerContent() {
  return (
    <Shell agentText={false}>
      <article
        className="prose prose-neutral max-w-none text-foreground prose-headings:tracking-tight prose-headings:text-foreground prose-a:text-foreground prose-code:font-medium prose-code:before:content-none prose-code:after:content-none prose-pre:rounded-xl prose-pre:bg-ink prose-pre:font-mono prose-pre:text-paper"
        dangerouslySetInnerHTML={{ __html: config.html }}
      />
    </Shell>
  )
}
