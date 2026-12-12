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
  // Drawn like Claude Code's own prompt box, so it's obvious where the line goes.
  return (
    <div className="mt-10 bg-ink px-5 pt-5 pb-4 font-mono text-[15px] text-paper sm:px-6">
      <div className="flex items-center gap-3 text-sm text-paper/55" aria-hidden>
        <span className="h-px flex-1 bg-paper/30" />
        <span className="truncate">a-session-you-want-collaboration-on</span>
        <span className="h-px w-3 bg-paper/30" />
      </div>
      <p className="flex gap-3 py-3 leading-7">
        <span className="font-semibold" aria-hidden>❯</span>
        <span className="min-w-0 break-words">{text}</span>
      </p>
      <div className="h-px bg-paper/30" aria-hidden />
      <div className="mt-4 flex justify-end">
        <button
          type="button"
          onClick={copy}
          className="inline-flex h-10 items-center gap-2 bg-signal px-4 font-sans text-sm font-medium text-white transition-colors hover:bg-[#8a3a17] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-paper"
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
