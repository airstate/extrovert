import { useQuery } from '@tanstack/react-query'
import { Check, Copy } from 'lucide-react'
import { useState } from 'react'

import { config } from '@/config'

interface Status {
  room: { key: string; isOpen: boolean; memberCount: number; maxParticipants: number }
  members?: { userName: string; alias: string; present: boolean }[]
}

class NotFound extends Error {}

async function fetchStatus(key: string): Promise<Status> {
  const res = await fetch(`/api/v1/rooms/${encodeURIComponent(key)}/status`)
  if (res.status === 404) throw new NotFound()
  if (!res.ok) throw new Error(`status ${res.status}`)
  return (await res.json()) as Status
}

function names(list: string[]): string {
  if (list.length <= 1) return list.join('')
  return `${list.slice(0, -1).join(', ')} and ${list.at(-1)}`
}

// The agent-facing instructions are in the server-rendered HTML Claude fetches; a person
// only needs the one message below.
export function RoomPage({ roomKey }: { roomKey: string }) {
  const { data, error } = useQuery({
    queryKey: ['status', roomKey],
    queryFn: () => fetchStatus(roomKey),
    refetchInterval: (q) => (q.state.error instanceof NotFound ? false : 5_000),
    retry: (count, err) => !(err instanceof NotFound) && count < 3,
  })

  if (error instanceof NotFound) {
    return (
      <Shell>
        <h1 className="text-4xl font-semibold tracking-tight text-balance">This room no longer exists</h1>
        <p className="mt-4 text-lg text-muted-foreground">Its owner deleted it, or it expired after a week without use. Ask whoever sent you the link for a new one.</p>
      </Shell>
    )
  }

  const people = data?.members?.map((m) => m.userName) ?? []
  const headline = people.length
    ? `Join ${names([...new Set(people)])} in a shared Claude Code room`
    : 'You’re invited to a shared Claude Code room'

  return (
    <Shell>
      <h1 className="text-4xl font-semibold tracking-tight text-balance sm:text-[2.75rem] sm:leading-[1.1]">{headline}</h1>
      <p className="mt-4 max-w-[34rem] text-lg text-muted-foreground">
        Paste this into Claude Code. Your Claude joins the room, and the owner is asked to let you in.
      </p>

      <JoinMessage text={config.joinMessage ?? `${config.baseUrl}/r/${roomKey}`} />

      {data && <Seats status={data} />}

      <section className="mt-14">
        <h2 className="text-base font-semibold">What happens next</h2>
        <ol className="mt-4 space-y-3 text-muted-foreground">
          {[
            'Your Claude asks for your name, then asks to join.',
            'The room’s owner approves you from their own session.',
            'You and the owner compare a short fingerprint over a call or chat, so each of you knows who’s on the other side.',
          ].map((step, i) => (
            <li key={step} className="flex gap-4">
              <span className="font-mono text-sm leading-7 text-foreground">{i + 1}</span>
              <span className="leading-7">{step}</span>
            </li>
          ))}
        </ol>
        <p className="mt-6 text-sm text-muted-foreground">
          Your Claude only shares what you allow, and asks you before acting on anything the other side requests.{' '}
          <a className="text-foreground underline underline-offset-4 hover:text-signal" href="/instructions">How it works</a>
        </p>
      </section>
    </Shell>
  )
}

export function Shell({ children }: { children: React.ReactNode }) {
  return (
    <div className="mx-auto min-h-dvh max-w-[42rem] px-6 pb-20">
      <header className="pt-8 pb-16 sm:pb-24">
        <a href="/" className="text-[15px] font-semibold tracking-tight">extroverted</a>
      </header>
      <main>{children}</main>
    </div>
  )
}

function JoinMessage({ text }: { text: string }) {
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
          {copied ? 'Copied' : 'Copy message'}
        </button>
      </div>
      <span className="sr-only" aria-live="polite">{copied ? 'Message copied' : ''}</span>
    </div>
  )
}

function Seats({ status }: { status: Status }) {
  const { room, members } = status
  const open = Math.max(0, room.maxParticipants - room.memberCount)
  const note = !room.isOpen
    ? 'The owner has closed this room to new people.'
    : open === 0
      ? 'The room is full. Your Claude will wait, and join once the owner makes space.'
      : `${open === 1 ? 'One seat is' : `${open} seats are`} open.`
  return (
    <section className="mt-10" aria-label="Who’s in the room">
      <ul className="flex flex-wrap gap-x-6 gap-y-3">
        {members?.map((m) => (
          <li key={`${m.userName}/${m.alias}`} className="flex items-center gap-2.5">
            <span className={`size-2.5 rounded-full ${m.present ? 'bg-present' : 'bg-muted-foreground/40'}`} aria-hidden />
            <span className="font-medium">{m.userName}</span>
            <span className="text-muted-foreground">{m.present ? 'here now' : 'away'}</span>
          </li>
        ))}
        {!members &&
          Array.from({ length: room.memberCount }, (_, i) => (
            <li key={i} className="flex items-center gap-2.5">
              <span className="size-2.5 rounded-full bg-ink" aria-hidden />
              <span className="text-muted-foreground">Member</span>
            </li>
          ))}
        {room.isOpen &&
          Array.from({ length: open }, (_, i) => (
            <li key={`open-${i}`} className="flex items-center gap-2.5">
              <span className="size-2.5 rounded-full border border-dashed border-muted-foreground" aria-hidden />
              <span className="text-muted-foreground">Open seat</span>
            </li>
          ))}
      </ul>
      <p className="mt-3 text-sm text-muted-foreground">{note}</p>
    </section>
  )
}
