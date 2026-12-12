import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Route, Switch } from 'wouter'

import { HomePage } from '@/components/home-page'
import { RoomPage } from '@/components/room-page'
import { ServerContent } from '@/components/server-content'
import { config } from '@/config'

const queryClient = new QueryClient()

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <Switch>
        <Route path="/r/:key">{(params) => <RoomPage roomKey={params.key} />}</Route>
        <Route path="/">
          <HomePage />
        </Route>
        <Route>
          <ServerContent />
        </Route>
      </Switch>
      {config.dev && <p className="fixed right-3 bottom-3 text-xs text-muted-foreground">dev</p>}
    </QueryClientProvider>
  )
}
