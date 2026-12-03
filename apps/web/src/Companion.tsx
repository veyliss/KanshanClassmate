import { useEffect, useState, useSyncExternalStore } from 'react'
import idle from '../../../assets/liu-kanshan/animations/idle.gif'
import thinking from '../../../assets/liu-kanshan/animations/use-computer.gif'
import encouraging from '../../../assets/liu-kanshan/animations/wave.gif'
import sleepy from '../../../assets/liu-kanshan/animations/sleeping.gif'
import happy from '../../../assets/liu-kanshan/animations/dribble.gif'
import curious from '../../../assets/liu-kanshan/animations/sway.gif'
import idleStill from '../../../assets/liu-kanshan/animations/idle-still.png'
import sleepyStill from '../../../assets/liu-kanshan/animations/sleeping-still.png'
import greetingWave from '../../../assets/liu-kanshan/animations/greeting-wave.gif'
import lookAround from '../../../assets/liu-kanshan/animations/look-around.gif'
import wakeUp from '../../../assets/liu-kanshan/animations/wake-up.gif'
import headPat from '../../../assets/liu-kanshan/animations/head-pat.gif'
import highFive from '../../../assets/liu-kanshan/animations/high-five.gif'
import type { CompanionState } from './api'
import type { PetOutfit } from './PetWardrobe'
import './companion-motion.css'

const images = { idle, thinking, encouraging, sleepy, happy, curious }
const gestureClips = {
  wave: { src: greetingWave, duration: 2440 },
  peek: { src: lookAround, duration: 1050 },
  wake: { src: wakeUp, duration: 900 },
  pat: { src: headPat, duration: 1060 },
  highFive: { src: highFive, duration: 1630 },
}
const gestureBlobs = new Map<string, Promise<Blob>>()

function loadGestureBlob(src: string): Promise<Blob> {
  const cached = gestureBlobs.get(src)
  if (cached) return cached
  const pending = fetch(src).then(response => {
    if (!response.ok) throw new Error('Unable to read gesture image')
    return response.blob()
  }).catch(cause => {
    gestureBlobs.delete(src)
    throw cause
  })
  gestureBlobs.set(src, pending)
  return pending
}

export type CompanionGesture = keyof typeof gestureClips | 'hop'
export type GesturePlayback = { kind: CompanionGesture; id: number }
export const companionCaptions = { idle: '今天也一起学一点。', thinking: '让我想一想…', encouraging: '慢慢来，我们换个方式。', sleepy: '休息一下，下次接着来。', happy: '又向前走了一步！', curious: '发现了一些值得探索的内容。' }

export const reducedMotionQuery = '(prefers-reduced-motion: reduce)'
function subscribeToMotion(change: () => void) {
  const query = window.matchMedia(reducedMotionQuery)
  query.addEventListener('change', change)
  return () => query.removeEventListener('change', change)
}
const prefersStill = () => window.matchMedia(reducedMotionQuery).matches
export const useReducedMotion = () => useSyncExternalStore(subscribeToMotion, prefersStill, () => true)

type Poses = { current: string; previous?: string }

export function CompanionImage({ state, outfit, gesture, onGestureEnd, onReturnToIdle }: {
  state: CompanionState
  outfit?: PetOutfit
  gesture?: GesturePlayback
  onGestureEnd?: (gesture: GesturePlayback) => void
  onReturnToIdle?: (state: CompanionState) => void
}) {
  const reduced = useReducedMotion()
  const still = state === 'sleepy' ? sleepyStill : idleStill
  const [poses, setPoses] = useState<Poses>({ current: still })
  const clip = gesture && gesture.kind !== 'hop' ? gestureClips[gesture.kind] : undefined
  const source = clip?.src ?? images[state]
  const idleAfter = !gesture && (state === 'happy' || state === 'encouraging') ? state : undefined

  useEffect(() => {
    if (reduced || gesture?.kind === 'hop') {
      setPoses({ current: still })
      if (reduced && gesture && onGestureEnd) {
        const settle = setTimeout(() => onGestureEnd(gesture), 1200)
        return () => clearTimeout(settle)
      }
      return
    }
    let current = true
    let settle: ReturnType<typeof setTimeout>
    let playbackURL: string | undefined
    async function show(src: string) {
      if (clip) {
        try {
          const blob = await loadGestureBlob(src)
          if (!current) return
          // Give the cached GIF bytes a fresh image resource for each playback.
          playbackURL = URL.createObjectURL(blob)
          src = playbackURL
        } catch { src = still }
      }
      if (!current) return
      const image = new Image()
      image.src = src
      try { await image.decode() } catch { src = still }
      if (current) setPoses(previous => previous.current === src ? previous : { previous: previous.current, current: src })
    }
    // Coalesce brief stream state updates before fetching another animation.
    const start = setTimeout(async () => {
      await show(source)
      if (!current) return
      if (clip && gesture && onGestureEnd) {
        settle = setTimeout(() => onGestureEnd(gesture), clip.duration)
      } else if (idleAfter) {
        // The original dribble and wave each return to the standing pose after 80 frames at 20 fps.
        settle = setTimeout(() => {
          if (onReturnToIdle) onReturnToIdle(idleAfter)
          else void show(idle)
        }, 4000)
      }
    }, clip ? 0 : 85)
    return () => {
      current = false
      clearTimeout(start)
      clearTimeout(settle)
      if (playbackURL) URL.revokeObjectURL(playbackURL)
    }
  }, [clip, gesture, idleAfter, onGestureEnd, onReturnToIdle, reduced, source, still])

  useEffect(() => {
    if (!poses.previous) return
    const cleanup = setTimeout(() => setPoses(active => active === poses ? { current: active.current } : active), 180)
    return () => clearTimeout(cleanup)
  }, [poses])

  const hopping = !reduced && gesture?.kind === 'hop'
  const frames = reduced || hopping ? [still] : poses.previous ? [poses.previous, poses.current] : [poses.current]
  return <span key={hopping ? gesture.id : undefined} className="companion-motion" data-hopping={hopping || undefined}
    data-pose={state} data-gesture={gesture?.kind} onAnimationEnd={event => {
    if (hopping && event.target === event.currentTarget) onGestureEnd?.(gesture)
  }}>
    {frames.map((src, index) => {
      const outgoing = frames.length === 2 && index === 0
      return <picture key={src} aria-hidden={outgoing || undefined}
        className={frames.length === 2 ? outgoing ? 'pose-outgoing' : 'pose-incoming' : undefined}>
        <img src={src} alt={outgoing ? '' : '刘看山'} width="320" height="320" draggable={false} />
      </picture>
    })}
    {outfit && outfit !== 'none' && <span className="pet-accessory" data-outfit={outfit} aria-hidden="true" />}
  </span>
}

export function Companion({ state, caption }: { state: CompanionState; caption?: string }) {
  return <div className="companion">
    <CompanionImage state={state} />
    <p role="status">{caption ?? companionCaptions[state]}</p>
  </div>
}
