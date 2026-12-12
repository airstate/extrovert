import { useQuery } from '@tanstack/react-query'
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'

import { config } from '@/config'

interface Status {
  room: { key: string }
}

class NotFound extends Error {}

async function fetchStatus(key: string): Promise<Status> {
  const res = await fetch(`/api/v1/rooms/${encodeURIComponent(key)}/status`)
  if (res.status === 404) throw new NotFound()
  if (!res.ok) throw new Error(`status ${res.status}`)
  return (await res.json()) as Status
}


// The agent-facing instructions are in the server-rendered HTML Claude fetches; a person
// only needs the one message below.
export function RoomPage({ roomKey }: { roomKey: string }) {
  // Checked once, only to tell people when a link points at a deleted or expired room.
  const { error } = useQuery({ queryKey: ['status', roomKey], queryFn: () => fetchStatus(roomKey), retry: false })

  if (error instanceof NotFound) {
    return (
      <Shell>
        <h1 className="text-4xl font-semibold tracking-tight text-balance">This room no longer exists</h1>
        <p className="mt-4 text-lg text-muted-foreground">Ask whoever sent you the link for a new one.</p>
      </Shell>
    )
  }

  // Only the line to paste into Claude Code; the agent instructions stay in the hidden section.
  return (
    <div className="mx-auto flex min-h-dvh max-w-[42rem] items-center px-6">
      <div className="w-full [&>div]:mt-0">
        <CopyLine text={config.joinMessage ?? `join this room for me ${config.baseUrl}/r/${roomKey}`} />
      </div>
      <AgentText />
    </div>
  )
}

export function Shell({ children, agentText = true }: { children: React.ReactNode; agentText?: boolean }) {
  return (
    <div className="mx-auto min-h-dvh max-w-[42rem] px-6 pb-20">
      <header className="pt-8 pb-16 sm:pb-24">
        <a href="/" className="text-[15px] font-semibold tracking-tight">extroverted</a>
      </header>
      <main>{children}</main>
      {/* Agents that open the page in a browser get the same instructions as those fetching
          its HTML; people don't see them. */}
      {agentText && <AgentText />}
    </div>
  )
}

export function CopyLine({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    await navigator.clipboard.writeText(text)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }
  return (
    <div className="mt-10 overflow-hidden rounded-2xl bg-ink text-paper">
      <p className="px-6 pt-6 pb-5 font-mono text-[15px] leading-7 break-words sm:px-7 sm:pt-7">{text}</p>
      <div className="flex justify-end px-4 pb-4">
        <button
          type="button"
          onClick={copy}
          className="inline-flex h-10 items-center gap-2 rounded-lg bg-signal px-4 text-sm font-medium text-white transition-colors hover:bg-[#2238c4] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-paper"
        >
          {copied ? <Check className="size-4" aria-hidden /> : <Copy className="size-4" aria-hidden />}
          {copied ? 'Copied' : 'Copy'}
        </button>
      </div>
      <span className="sr-only" aria-live="polite">{copied ? 'Message copied' : ''}</span>
    </div>
  )
}


function AgentText() {
  return <section className="sr-only" aria-label="Instructions for Claude Code and other agents" dangerouslySetInnerHTML={{ __html: config.html }} />
}
