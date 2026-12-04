import { useCallback, useEffect, useState } from 'react'
import type { CompanionGesture } from './Companion'
import { Icon } from './Icon'
import { clockText, useCountdown } from './PetFocus'

export const petMoods = {
  tired: {
    label: '有点累', gesture: 'nod',
    replies: ['先松松肩，我陪你歇一会儿。', '累了就慢一点，也可以先喝口水。', '歇够了，再从刚才那儿接着来。'],
  },
  stuck: {
    label: '卡住了', gesture: 'peek',
    replies: ['我们先挑最卡的那一步。', '换个小例子，也许就看清了。', '先记下卡在哪儿，小问题也能问。'],
  },
  good: {
    label: '今天不错', gesture: 'hop',
    replies: ['这一步值得一起开心！', '今天这点进展，记下来吧。', '这回我跟你一起蹦一下！'],
  },
} as const satisfies Record<string, { label: string; gesture: CompanionGesture; replies: readonly string[] }>

export type PetMood = keyof typeof petMoods
const moods: PetMood[] = ['tired', 'stuck', 'good']
const duration = 30_000
const cycle = 10_000
const inhaleDuration = 4_000
const completionDuration = 6_000
type BreathingRound = { deadline: number; allowCompletionNotice: boolean }

export function PetCheckIn({ reply, enabled, onMood }: {
  reply?: string
  enabled: boolean
  onMood: (mood: PetMood) => void
}) {
  return <section className="pet-check-in" aria-label="说说现在的状态">
    <p role="status">{reply ?? '今天感觉怎么样？'}</p>
    <div className="pet-moods" role="group" aria-label="选择现在的状态">
      {moods.map(mood => <button key={mood} type="button" disabled={!enabled} onClick={() => onMood(mood)}>{petMoods[mood].label}</button>)}
    </div>
  </section>
}

export function usePetBreathing(allowCompletionNotice: boolean) {
  const [round, setRound] = useState<BreathingRound | null>(null)
  const deadline = round?.deadline ?? null
  const noticeRemaining = useCountdown(deadline === null ? null : deadline + completionDuration)
  const remaining = Math.min(duration, Math.max(0, noticeRemaining - completionDuration))
  const phase = deadline === null ? 'ready' : remaining > 0 ? 'running' : 'done'
  const breath = phase !== 'running' ? undefined : (duration - remaining) % cycle < inhaleDuration ? 'in' : 'out'
  const recentlyFinished = phase === 'done' && noticeRemaining > 0 && allowCompletionNotice && round?.allowCompletionNotice === true
  const stop = useCallback(() => setRound(null), [])

  useEffect(() => {
    const now = Date.now()
    setRound(current => {
      if (!current || current.allowCompletionNotice === allowCompletionNotice) return current
      // An expired round keeps its silent completion when quiet mode is turned off.
      if (allowCompletionNotice && now >= current.deadline) return current
      return { ...current, allowCompletionNotice }
    })
  }, [allowCompletionNotice])

  function start() {
    const now = Date.now()
    setRound(current => current && current.deadline > now ? current : { deadline: now + duration, allowCompletionNotice })
  }

  return { phase, breath, remaining, recentlyFinished, start, stop }
}

export function PetBreathing({ breathing, canStart, blockedNote }: {
  breathing: ReturnType<typeof usePetBreathing>
  canStart: boolean
  blockedNote?: string
}) {
  const { phase, breath, remaining, start, stop } = breathing
  const running = phase === 'running'
  return <div className="pet-feature pet-breathing" data-phase={phase}>
    <h2>一起缓缓</h2>
    <div className="pet-breathing-guide">
      <Icon name="cup" size={20} />
      {running ? <>
        <strong role="status">{breath === 'in' ? '慢慢吸气' : '轻轻呼气'}</strong>
        <span role="timer" aria-label="放松剩余时间">{clockText(remaining)}</span>
      </> : <p role="status">{phase === 'done' ? '好了，按你的节奏回来。' : '松松肩，和我慢慢呼吸 30 秒。'}</p>}
      {running && <progress max={duration} value={duration - remaining} aria-label="放松进度" />}
    </div>
    <div className="pet-feature-actions">
      <button type="button" className={running ? undefined : 'pet-feature-primary'} disabled={!running && !canStart} onClick={running ? stop : start}>
        {running ? '结束放松' : phase === 'done' ? '再来 30 秒' : '开始 30 秒'}
      </button>
    </div>
    {!running && blockedNote && <p className="pet-feature-note">{blockedNote}</p>}
  </div>
}
