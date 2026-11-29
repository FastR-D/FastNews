import { useEffect } from 'react'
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

export function useActivityTelemetry(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return
    let lastTick = performance.now()
    let lastInteraction = lastTick
    let seconds = 0
    let visible = document.visibilityState === 'visible'
    const tick = () => {
      const now = performance.now()
      if (visible && now - lastInteraction < 60_000) {
        // Clamp suspended timers so sleeping devices cannot inflate activity.
        seconds += Math.min((now - lastTick) / 1000, 5)
      }
      lastTick = now
    }
    const flush = () => {
      const value = Math.min(300, Math.floor(seconds))
      if (value > 0) {
        seconds -= value
        reportActivity('active_seconds', value)
      }
    }
    const interact = () => {
      tick()
      lastInteraction = performance.now()
    }
    const visibility = () => {
      tick()
      visible = document.visibilityState === 'visible'
      if (visible) lastInteraction = performance.now()
      else flush()
    }
    const pagehide = () => {
      tick()
      flush()
    }
    const events = ['pointerdown', 'pointermove', 'keydown', 'scroll'] as const
    events.forEach((event) => window.addEventListener(event, interact, { passive: true }))
    document.addEventListener('visibilitychange', visibility)
    window.addEventListener('pagehide', pagehide)
    const timer = window.setInterval(() => {
      tick()
      if (seconds >= 10) flush()
    }, 1000)
    return () => {
      window.clearInterval(timer)
      events.forEach((event) => window.removeEventListener(event, interact))
      document.removeEventListener('visibilitychange', visibility)
      window.removeEventListener('pagehide', pagehide)
    }
  }, [enabled])
}
