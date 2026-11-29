import { startActivityTracking } from './activity-tracker'
import { useEffect, useRef } from 'react'
import { api } from './api'

export function reportActivity(metric: 'active_seconds' | 'articles_read', value: number) {
  void api('api/telemetry/activity', {
    method: 'POST',
    body: JSON.stringify({ metric_type: metric, value }),
    keepalive: true,
  }).catch(() => {
    // Activity reporting is best effort and never interrupts reading.
  })
}

export function useActivityTelemetry(identity: string | null) {
  const currentIdentity = useRef(identity)
  currentIdentity.current = identity
  useEffect(
    () =>
      startActivityTracking({
        context: () =>
          currentIdentity.current ? { identity: currentIdentity.current, module: 'reader' } : null,
        report: (delta) => reportActivity('active_seconds', delta.value),
      }),
    [],
  )
}
