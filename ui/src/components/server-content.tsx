import { useState } from 'react'

import { Button } from '@/components/ui/button'
import { config } from '@/config'

// Core renders every agent-facing text from Go templates; the UI only adds interaction.
export function ServerContent({ copyable = false }: { copyable?: boolean }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    const text = document.querySelector('article pre')?.textContent ?? ''
    await navigator.clipboard.writeText(text.trim())
    setCopied(true)
  }
  return (
    <>
      <article className="prose prose-neutral dark:prose-invert max-w-none" dangerouslySetInnerHTML={{ __html: config.html }} />
      {copyable && (
        <Button className="mt-4" onClick={copy}>
          {copied ? 'Copied' : 'Copy message'}
        </Button>
      )}
    </>
  )
}
