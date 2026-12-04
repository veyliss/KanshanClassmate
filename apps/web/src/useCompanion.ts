import { useCallback, useEffect, useRef, useState } from 'react'
import { APIError, api, ensureSession, errorMessage, subscribeSessionReset } from './api'
import type { CompanionState } from './api'

export type CompanionSettings = { greetings_enabled: boolean; do_not_disturb: boolean; resting: boolean }
export type OnlineGreeting = { message: string; goal_id: string | null; step_id: string | null }
type GreetingClaim = { settings: CompanionSettings; greeting: OnlineGreeting | null }

function allowsGreeting(settings: CompanionSettings) {
  return settings.greetings_enabled && !settings.do_not_disturb && !settings.resting
}

export function companionDisplayState(state: CompanionState, settings: CompanionSettings | null): CompanionState {
  if (!settings) return state
  if (settings.resting) return 'sleepy'
  return state === 'sleepy' ? 'idle' : state
}

type Options = {
  active: boolean
  greetingEligible: boolean
  onUnauthorized: (cause: unknown) => Promise<void>
}

export function useCompanion({ active, greetingEligible, onUnauthorized }: Options) {
  const [snapshot, setSnapshot] = useState<{ settings: CompanionSettings; refreshVersion: number } | null>(null)
  const settings = snapshot?.settings ?? null
  const [greeting, setGreeting] = useState<OnlineGreeting | null>(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [reading, setReading] = useState(false)
  const [refreshVersion, setRefreshVersion] = useState(0)
  const lastRead = useRef<{ version: number; eligible: boolean } | null>(null)
  const read = useRef<AbortController | null>(null)
  const write = useRef<AbortController | null>(null)
  const channel = useRef<BroadcastChannel | null>(null)
  const attemptedRecovery = useRef(false)

  const refresh = useCallback((broadcast = false) => {
    if (broadcast) channel.current?.postMessage('settings-changed')
    setRefreshVersion(version => version + 1)
  }, [])

  const apply = useCallback((next: CompanionSettings, version: number, claimed: OnlineGreeting | null = null) => {
    attemptedRecovery.current = false
    setSnapshot({ settings: next, refreshVersion: version })
    setGreeting(current => allowsGreeting(next) ? claimed ?? current : null)
    setError('')
  }, [])

  const reportError = useCallback(async (cause: unknown, signal: AbortSignal) => {
    if (signal.aborted) return
    if (cause instanceof APIError && cause.status === 401 && !attemptedRecovery.current) {
      attemptedRecovery.current = true
      try { await onUnauthorized(cause); return } catch (failure) { cause = failure }
    }
    if (!signal.aborted) setError(errorMessage(cause))
  }, [onUnauthorized])

  useEffect(() => {
    function cancelRequests() {
      read.current?.abort()
      write.current?.abort()
      read.current = write.current = lastRead.current = null
    }
    function reset() {
      cancelRequests()
      setSnapshot(null)
      setGreeting(null)
      setError('')
      setReading(false)
      setSaving(false)
    }
    if (!active) { reset(); return }

    function onVisible() {
      if (document.visibilityState === 'visible') refresh()
    }
    const unsubscribe = subscribeSessionReset(() => { reset(); refresh() })
    const connection = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('kanshan-companion') : null
    channel.current = connection
    connection?.addEventListener('message', event => { if (event.data === 'settings-changed') refresh() })
    window.addEventListener('focus', onVisible)
    window.addEventListener('online', onVisible)
    document.addEventListener('visibilitychange', onVisible)
    const timer = window.setInterval(onVisible, 60_000)
    return () => {
      cancelRequests()
      unsubscribe()
      connection?.close()
      channel.current = null
      window.removeEventListener('focus', onVisible)
      window.removeEventListener('online', onVisible)
      document.removeEventListener('visibilitychange', onVisible)
      window.clearInterval(timer)
    }
  }, [active, refresh])

  useEffect(() => {
    if (!active || read.current || write.current || reading || saving) return
    if (lastRead.current?.version === refreshVersion && lastRead.current.eligible === greetingEligible) return
    lastRead.current = { version: refreshVersion, eligible: greetingEligible }
    const request = new AbortController()
    const { signal } = request
    read.current = request
    setReading(true)

    async function sync() {
      try {
        await ensureSession()
        if (signal.aborted) return
        if (greetingEligible && document.visibilityState === 'visible' && navigator.onLine) {
          const claim = await api<GreetingClaim>('/companion/greeting', { method: 'POST', signal })
          if (!signal.aborted) apply(claim.settings, refreshVersion, claim.greeting)
        } else {
          const next = await api<CompanionSettings>('/companion/settings', { signal })
          if (!signal.aborted) apply(next, refreshVersion)
        }
      } catch (cause) {
        await reportError(cause, signal)
      } finally {
        if (read.current === request) {
          read.current = null
          setReading(false)
        }
      }
    }
    void sync()
  }, [active, apply, greetingEligible, reading, refreshVersion, reportError, saving])

  async function update(patch: Partial<CompanionSettings>) {
    if (!active || write.current) return null
    read.current?.abort()
    read.current = null
    setReading(false)
    const request = new AbortController()
    const { signal } = request
    write.current = request
    setSaving(true)
    setError('')
    try {
      const next = await api<CompanionSettings>('/companion/settings', { method: 'PATCH', body: JSON.stringify(patch), signal })
      if (signal.aborted) return null
      apply(next, refreshVersion)
      refresh(true)
      return next
    } catch (cause) {
      await reportError(cause, signal)
      return null
    } finally {
      if (write.current === request) {
        write.current = null
        setSaving(false)
      }
    }
  }

  return {
    settings, settingsCurrent: snapshot?.refreshVersion === refreshVersion && !saving,
    greeting, loading: active && !settings && !error, saving, error, update, refresh, dismiss: () => setGreeting(null),
  }
}
