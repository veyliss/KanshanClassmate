import { useCallback, useEffect, useState } from 'react'
import { Icon } from './Icon'

const focusLength = 25 * 60_000
const focusKey = 'kanshan.pet.focus'
type FocusTimer = { phase: 'ready' | 'done' } | { phase: 'running'; deadline: number } | { phase: 'paused'; remaining: number }

export function useCountdown(deadline: number | null) {
  const [, setNow] = useState(Date.now)

  useEffect(() => {
    if (deadline === null) return
    const end = deadline
    let timeout: ReturnType<typeof setTimeout>
    function tick() {
      clearTimeout(timeout)
      const now = Date.now()
      setNow(now)
      const remaining = end - now
      if (remaining > 0) timeout = setTimeout(tick, remaining % 1000 || 1000)
    }
    tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      clearTimeout(timeout)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [deadline])

  return deadline === null ? 0 : Math.max(0, deadline - Date.now())
}

export function clockText(remaining: number) {
  const seconds = Math.ceil(remaining / 1000)
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

function readFocus(): FocusTimer {
  try {
    const saved = JSON.parse(localStorage.getItem(focusKey) || 'null')
    if (saved?.phase === 'running' && Number.isFinite(saved.deadline)) {
      const remaining = saved.deadline - Date.now()
      if (remaining <= 0) return { phase: 'done' }
      if (remaining <= focusLength) return { phase: 'running', deadline: saved.deadline }
    }
    if (saved?.phase === 'paused' && Number.isFinite(saved.remaining) && saved.remaining > 0 && saved.remaining <= focusLength) {
      return { phase: 'paused', remaining: saved.remaining }
    }
    if (saved?.phase === 'done') return { phase: 'done' }
  } catch { /* The timer can run without local storage. */ }
  return { phase: 'ready' }
}

export function usePetFocus(resting: boolean) {
  const [timer, setTimer] = useState<FocusTimer>(readFocus)
  const countdown = useCountdown(timer.phase === 'running' ? timer.deadline : null)
  const remaining = timer.phase === 'running' ? countdown
    : timer.phase === 'paused' ? timer.remaining : timer.phase === 'ready' ? focusLength : 0
  const pause = useCallback(() => {
    setTimer(current => {
      if (current.phase !== 'running') return current
      const remaining = current.deadline - Date.now()
      return remaining > 0 ? { phase: 'paused', remaining } : { phase: 'done' }
    })
  }, [])

  useEffect(() => {
    if (resting) pause()
    else if (timer.phase === 'running' && remaining === 0) {
      setTimer(current => current === timer ? { phase: 'done' } : current)
    }
  }, [pause, remaining, resting, timer])

  useEffect(() => {
    try { localStorage.setItem(focusKey, JSON.stringify(timer)) } catch { /* Keep the current session usable. */ }
  }, [timer])

  function start() {
    if (resting) return
    setTimer(current => current.phase === 'running' ? current : {
      phase: 'running', deadline: Date.now() + (current.phase === 'paused' ? current.remaining : focusLength),
    })
  }

  return { phase: timer.phase, remaining, start, pause, reset: () => setTimer({ phase: 'ready' }) }
}

export function PetFocus({ focus, resting, canStart, startBlockedNote }: {
  focus: ReturnType<typeof usePetFocus>
  resting: boolean
  canStart: boolean
  startBlockedNote?: string
}) {
  return <div className="pet-feature">
    <h2>陪学计时</h2>
    <div className="pet-focus">
      <span className="pet-focus-status" role="status">
        <Icon name={focus.phase === 'done' ? 'flag' : 'clock'} size={15} />
        {focus.phase === 'running' ? '专注中' : focus.phase === 'paused' ? '已暂停' : focus.phase === 'done' ? '专注完成' : '一轮专注'}
      </span>
      <strong className="pet-clock" role="timer" aria-label="专注剩余时间">{clockText(focus.remaining)}</strong>
      <progress max={focusLength} value={focusLength - focus.remaining} aria-label="专注进度" />
    </div>
    <div className="pet-feature-actions">
      {focus.phase === 'running'
        ? <button type="button" className="pet-feature-primary" onClick={focus.pause}>暂停</button>
        : <button type="button" className="pet-feature-primary" disabled={!canStart} onClick={focus.start}>
          {focus.phase === 'paused' ? '继续专注' : '开始 25 分钟'}
        </button>}
      {focus.phase !== 'ready' && <button type="button" onClick={focus.reset}>重置</button>}
    </div>
    {resting && <p className="pet-feature-note">看山正在休息。醒来后可以继续专注。</p>}
    {startBlockedNote && <p className="pet-feature-note">{startBlockedNote}</p>}
  </div>
}
