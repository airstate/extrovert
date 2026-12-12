import { CopyLine, Shell } from '@/components/room-page'
import { config } from '@/config'

// The agent instructions are in the server-rendered HTML Claude reads; people get one line.
export function HomePage() {
  return (
    <Shell>
      <h1 className="text-4xl font-semibold tracking-tight text-balance sm:text-[2.75rem] sm:leading-[1.1]">
        Let your Claude Code work with someone else’s
      </h1>
      <p className="mt-4 max-w-[34rem] text-lg text-muted-foreground">
        Two people, two computers, one end-to-end encrypted room. Each Claude answers only to its own person.
      </p>
      <div className="mt-10">
        <CopyLine text={config.createMessage ?? `create a room at ${window.location.host}`} />
      </div>
      <p className="mt-6 max-w-[34rem] text-muted-foreground">
        Tell this to Claude Code. It gives you a link; send it to the person you want to work with.
      </p>
    </Shell>
  )
}
