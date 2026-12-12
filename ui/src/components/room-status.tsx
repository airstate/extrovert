import { useQuery } from '@tanstack/react-query'

import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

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

// Public status only: the server shows names just for long (unguessable) room keys.
export function RoomStatus({ roomKey }: { roomKey: string }) {
  const { data, error, isPending } = useQuery({
    queryKey: ['status', roomKey],
    queryFn: () => fetchStatus(roomKey),
    refetchInterval: (q) => (q.state.error instanceof NotFound ? false : 5_000),
    retry: (count, err) => !(err instanceof NotFound) && count < 3,
  })

  if (error instanceof NotFound) {
    return (
      <Card className="mb-8">
        <CardHeader>
          <CardTitle>Room not found</CardTitle>
          <CardDescription>This room doesn't exist, or its owner deleted it.</CardDescription>
        </CardHeader>
      </Card>
    )
  }
  if (isPending || !data) return null

  const { room, members } = data
  const full = room.memberCount >= room.maxParticipants
  return (
    <Card className="mb-8">
      <CardHeader>
        <div className="flex items-center justify-between gap-4">
          <CardTitle>Live status</CardTitle>
          <Badge variant={!room.isOpen || full ? 'secondary' : 'default'}>
            {!room.isOpen ? 'Closed' : full ? 'Full' : 'Open'}
          </Badge>
        </div>
        <CardDescription>
          {room.memberCount} of {room.maxParticipants} seats taken
          {full && room.isOpen && ' · the owner can make room with room:open'}
        </CardDescription>
      </CardHeader>
      {members && members.length > 0 && (
        <CardContent>
          <ul className="space-y-1 text-sm">
            {members.map((m) => (
              <li key={`${m.userName}/${m.alias}`} className="flex items-center gap-2">
                <span
                  className={`size-2 rounded-full ${m.present ? 'bg-emerald-500' : 'bg-muted-foreground/40'}`}
                  aria-label={m.present ? 'online' : 'away'}
                />
                {m.userName} <span className="text-muted-foreground">· {m.alias}</span>
              </li>
            ))}
          </ul>
        </CardContent>
      )}
    </Card>
  )
}
