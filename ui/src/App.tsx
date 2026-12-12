import { Route, Switch } from 'wouter'

import { ServerContent } from '@/components/server-content'
import { config } from '@/config'

export default function App() {
  return (
    <main className="mx-auto max-w-2xl p-8">
      <Switch>
        <Route path="/r/:key">{(params) => <ServerContent key={params.key} copyable />}</Route>
        <Route>
          <ServerContent />
        </Route>
      </Switch>
      {config.dev && <p className="mt-8 text-xs text-muted-foreground">dev mode</p>}
    </main>
  )
}
