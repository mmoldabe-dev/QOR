import { useSyncExternalStore } from 'react'
import { Bell } from 'lucide-react'
import { eventFeed } from '../lib/ws/feed'
import { describeEvent } from '../lib/ws/events'
import { formatDateTime } from '../lib/dates'
import { Card, CardContent, CardHeader, CardTitle } from '../components/ui/card'

function useAllEvents() {
  return useSyncExternalStore(eventFeed.subscribe, eventFeed.getSnapshot, eventFeed.getSnapshot)
}

/** Уведомления: живая лента WebSocket-событий по всем фондам. */
export function NotificationsPage() {
  const events = useAllEvents()
  return (
    <div className="mx-auto max-w-2xl space-y-4">
      <h1 className="text-xl font-bold">Уведомления</h1>
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Bell className="size-4 text-primary" />
            События фондов
          </CardTitle>
        </CardHeader>
        <CardContent className="divide-y pt-0">
          {events.length === 0 && (
            <p className="py-3 text-sm text-muted-foreground">
              Пока тихо. Голоса, пополнения и статусы транзакций появятся здесь в реальном времени.
            </p>
          )}
          {events.map((event) => (
            <div key={event.id} className="flex gap-3 py-2.5 text-sm">
              <span className="shrink-0 text-xs tabular text-muted-foreground">{formatDateTime(event.occurred_at)}</span>
              <span>{describeEvent(event)}</span>
            </div>
          ))}
        </CardContent>
      </Card>
    </div>
  )
}
