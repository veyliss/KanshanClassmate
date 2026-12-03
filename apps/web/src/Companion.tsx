import { useEffect, useState, useSyncExternalStore } from 'react'
import idle from '../../../assets/liu-kanshan/animations/idle.gif'
import thinking from '../../../assets/liu-kanshan/animations/use-computer.gif'
import encouraging from '../../../assets/liu-kanshan/animations/wave.gif'
import sleepy from '../../../assets/liu-kanshan/animations/sleeping.gif'
import happy from '../../../assets/liu-kanshan/animations/dribble.gif'
import curious from '../../../assets/liu-kanshan/animations/sway.gif'
import idleStill from '../../../assets/liu-kanshan/animations/idle-still.png'
import sleepyStill from '../../../assets/liu-kanshan/animations/sleeping-still.png'
import type { CompanionState } from './api'
import './companion-motion.css'

const images = { idle, thinking, encouraging, sleepy, happy, curious }
export const companionCaptions = { idle: '今天也一起学一点。', thinking: '让我想一想…', encouraging: '慢慢来，我们换个方式。', sleepy: '休息一下，下次接着来。', happy: '又向前走了一步！', curious: '发现了一些值得探索的内容。' }

const motionPreference = '(prefers-reduced-motion: reduce)'
function subscribeToMotion(change: () => void) {
  const query = window.matchMedia(motionPreference)
  query.addEventListener('change', change)
  return () => query.removeEventListener('change', change)
}
const prefersStill = () => window.matchMedia(motionPreference).matches

type Poses = { current: string; previous?: string }

export function CompanionImage({ state }: { state: CompanionState }) {
  const reduced = useSyncExternalStore(subscribeToMotion, prefersStill, () => true)
  const still = state === 'sleepy' ? sleepyStill : idleStill
  const [poses, setPoses] = useState<Poses>({ current: still })

  useEffect(() => {
    if (reduced) {
      setPoses({ current: still })
      return
    }
    let current = true
    let settle: ReturnType<typeof setTimeout>
    async function show(src: string) {
      const image = new Image()
      image.src = src
      try { await image.decode() } catch { src = still }
      if (current) setPoses(previous => previous.current === src ? previous : { previous: previous.current, current: src })
    }
    // Coalesce brief stream state updates before fetching another animation.
    const start = setTimeout(async () => {
      await show(images[state])
      if (current && (state === 'happy' || state === 'encouraging')) {
        // The original dribble and wave each return to the standing pose after 80 frames at 20 fps.
        settle = setTimeout(() => { void show(idle) }, 4000)
      }
    }, 85)
    return () => { current = false; clearTimeout(start); clearTimeout(settle) }
  }, [state, reduced, still])

  useEffect(() => {
    if (!poses.previous) return
    const cleanup = setTimeout(() => setPoses(active => active === poses ? { current: active.current } : active), 180)
    return () => clearTimeout(cleanup)
  }, [poses])

  const frames = reduced ? [still] : poses.previous ? [poses.previous, poses.current] : [poses.current]
  return <span className="companion-motion">
    {frames.map((src, index) => {
      const outgoing = frames.length === 2 && index === 0
      return <picture key={src} aria-hidden={outgoing || undefined}
        className={frames.length === 2 ? outgoing ? 'pose-outgoing' : 'pose-incoming' : undefined}>
        <img src={src} alt={outgoing ? '' : '刘看山'} width="320" height="320" draggable={false} />
      </picture>
    })}
  </span>
}

export function Companion({ state, caption }: { state: CompanionState; caption?: string }) {
  return <div className="companion">
    <CompanionImage state={state} />
    <p role="status">{caption ?? companionCaptions[state]}</p>
  </div>
}
