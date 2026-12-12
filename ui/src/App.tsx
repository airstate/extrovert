import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Route, Switch } from 'wouter'

import { RoomStatus } from '@/components/room-status'
import { ServerContent } from '@/components/server-content'
import { config } from '@/config'

const queryClient = new QueryClient()

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <main className="mx-auto max-w-2xl p-8">
        <Switch>
          <Route path="/r/:key">
            {(params) => (
              <>
                <RoomStatus roomKey={params.key} />
                <ServerContent copyable />
              </>
            )}
          </Route>
          <Route>
            <ServerContent />
          </Route>
        </Switch>
        {config.dev && <p className="mt-8 text-xs text-muted-foreground">dev mode</p>}
      </main>
    </QueryClientProvider>
  )
}
