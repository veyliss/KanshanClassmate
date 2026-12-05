import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import type { CSSProperties } from 'react'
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
import highFive from '../../../assets/liu-kanshan/animations/high-five.png'
import stretch from '../../../assets/liu-kanshan/animations/stretch.png'
import headTilt from '../../../assets/liu-kanshan/animations/head-tilt.png'
import sitDown from '../../../assets/liu-kanshan/animations/sit-down.png'
import type { CompanionState } from './api'
import type { PetOutfit } from './PetWardrobe'
import './companion-motion.css'

const images = { idle, thinking, encouraging, sleepy, happy, curious }
const gestureClips = {
  wave: { src: greetingWave, duration: 2440 },
  peek: { src: lookAround, duration: 1050 },
  wake: { src: wakeUp, duration: 900 },
  pat: { src: headPat, duration: 1060 },
  highFive: { src: highFive, duration: 1100 },
  stretch: { src: stretch, duration: 1410 },
  tilt: { src: headTilt, duration: 1200 },
  sit: { src: sitDown, duration: 3100 },
}
const poseLoadTimeout = 2500
const gestureBlobs = new Map<string, Promise<Blob>>()

function loadGestureBlob(src: string): Promise<Blob> {
  const cached = gestureBlobs.get(src)
  if (cached) return cached
  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), poseLoadTimeout)
  const pending = fetch(src, { signal: controller.signal }).then(response => {
    if (!response.ok) throw new Error('Unable to read gesture image')
    return response.blob()
  }).catch(cause => {
    gestureBlobs.delete(src)
    throw cause
  }).finally(() => clearTimeout(timeout))
  gestureBlobs.set(src, pending)
  return pending
}

export type CompanionGesture = keyof typeof gestureClips | 'hop' | 'nod'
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

type Poses = { current: string; previous?: string; playback?: GesturePlayback; completed?: GesturePlayback }
const gestureFeedbackDuration = 1200

async function readyPose(src: string, fallback: string) {
  const image = new Image()
  image.src = src
  let timeout: ReturnType<typeof setTimeout> | undefined
  try {
    await Promise.race([
      image.decode(),
      new Promise<never>((_, reject) => {
        timeout = setTimeout(() => reject(new Error('Pose image decoding timed out')), poseLoadTimeout)
      }),
    ])
    return src
  } catch {
    image.removeAttribute('src')
    return fallback
  } finally { clearTimeout(timeout) }
}

export function CompanionImage({ state, outfit, gesture, holdStill, onGestureEnd, onGestureFallback, onReturnToIdle }: {
  state: CompanionState
  outfit?: PetOutfit
  gesture?: GesturePlayback
  holdStill?: boolean
  onGestureEnd?: (gesture: GesturePlayback) => void
  onGestureFallback?: (gesture: GesturePlayback) => void
  onReturnToIdle?: (state: CompanionState) => void
}) {
  const reduced = useReducedMotion()
  const still = state === 'sleepy' ? sleepyStill : idleStill
  const [poses, setPoses] = useState<Poses>({ current: still })
  const playbackURLs = useRef(new Set<string>())
  const basePose = useRef(images[state])
  useLayoutEffect(() => { basePose.current = images[state] }, [state])
  const cssGesture = gesture?.kind === 'hop' || gesture?.kind === 'nod' ? gesture : undefined
  const clip = gesture && gesture.kind !== 'hop' && gesture.kind !== 'nod' ? gestureClips[gesture.kind] : undefined
  const useStill = reduced || holdStill || Boolean(cssGesture)
  const source = clip?.src ?? images[state]
  const idleAfter = !gesture && (state === 'happy' || state === 'encouraging') ? state : undefined

  useEffect(() => {
    if (useStill) {
      setPoses({ current: still })
      if (reduced && gesture && onGestureEnd) {
        const settle = setTimeout(() => onGestureEnd(gesture), gestureFeedbackDuration)
        return () => clearTimeout(settle)
      }
      return
    }
    let current = true
    let settle: ReturnType<typeof setTimeout>
    let playbackURL: string | undefined
    function show(src: string, playback?: GesturePlayback) {
      setPoses(previous => previous.current === src && previous.playback === playback ? previous : {
        current: src, previous: previous.current === src ? previous.previous : previous.current, playback,
      })
    }
    // Coalesce brief stream state updates before fetching another animation.
    const start = setTimeout(async () => {
      if (clip && gesture) {
        let src = still
        try {
          const blob = await loadGestureBlob(source)
          if (!current) return
          // Give the cached animation bytes a fresh image resource for each playback.
          playbackURL = URL.createObjectURL(blob)
          src = await readyPose(playbackURL, still)
        } catch { /* Use the still pose when the gesture asset is unavailable. */ }
        if (!current) return
        if (src === playbackURL) {
          playbackURLs.current.add(playbackURL)
        } else {
          if (playbackURL) URL.revokeObjectURL(playbackURL)
          onGestureFallback?.(gesture)
        }
        playbackURL = undefined
        show(src, gesture)
        return
      }
      const src = await readyPose(source, still)
      if (!current) return
      show(src)
      if (idleAfter) {
        // The original dribble and wave each return to the standing pose after 80 frames at 20 fps.
        settle = setTimeout(() => {
          if (onReturnToIdle) onReturnToIdle(idleAfter)
          else void readyPose(idle, still).then(src => { if (current) show(src) })
        }, 4000)
      }
    }, clip ? 0 : 85)
    return () => {
      current = false
      clearTimeout(start)
      clearTimeout(settle)
      if (playbackURL) URL.revokeObjectURL(playbackURL)
    }
  }, [clip, gesture, idleAfter, onGestureEnd, onGestureFallback, onReturnToIdle, reduced, source, still, useStill])

  const playback = !useStill && poses.playback === gesture ? poses.playback : undefined
  const playbackSource = playback ? poses.current : undefined
  useEffect(() => {
    if (!clip || !playback || !onGestureEnd) return
    const animateHighFive = playback.kind === 'highFive'
    if (animateHighFive && playbackSource === still) {
      const settle = setTimeout(() => onGestureEnd(playback), gestureFeedbackDuration)
      return () => clearTimeout(settle)
    }
    let current = true
    let settle: ReturnType<typeof setTimeout>
    // Start timing after the decoded animation has been painted into the current pose.
    let frame = requestAnimationFrame(() => {
      frame = requestAnimationFrame(() => {
        settle = setTimeout(async () => {
          if (!animateHighFive) {
            onGestureEnd(playback)
            return
          }
          const src = await readyPose(basePose.current, still)
          if (current) setPoses(active => ({ current: src, previous: active.current, completed: playback }))
        }, clip.duration)
      })
    })
    return () => {
      current = false
      cancelAnimationFrame(frame)
      clearTimeout(settle)
    }
  }, [clip, onGestureEnd, playback, playbackSource, still])

  useLayoutEffect(() => {
    // An outgoing picture keeps using its URL until the crossfade removes it from the DOM.
    for (const url of playbackURLs.current) {
      if (url === poses.current || url === poses.previous) continue
      URL.revokeObjectURL(url)
      playbackURLs.current.delete(url)
    }
  }, [poses])

  useEffect(() => {
    const urls = playbackURLs.current
    return () => {
      for (const url of urls) URL.revokeObjectURL(url)
      urls.clear()
    }
  }, [])

  useEffect(() => {
    if (!poses.previous) {
      if (poses.completed && poses.completed === gesture) onGestureEnd?.(poses.completed)
      return
    }
    const cleanup = setTimeout(() => setPoses(active => active === poses ? { ...active, previous: undefined } : active), 180)
    return () => clearTimeout(cleanup)
  }, [gesture, onGestureEnd, poses])

  const motion = !reduced && !holdStill ? cssGesture : undefined
  // The sleeping still covers the decode time when an awake pose was on screen.
  const frames = useStill ? [still]
    : state === 'sleepy' ? [poses.current === sleepy ? sleepy : still]
      : poses.previous ? [poses.previous, poses.current] : [poses.current]
  return <span key={motion?.id} className="companion-motion" data-hopping={motion?.kind === 'hop' || undefined}
    data-nodding={motion?.kind === 'nod' || undefined}
    data-playing={playbackSource && playbackSource !== still ? playback?.kind : undefined}
    style={clip && playback ? { '--gesture-length': `${clip.duration}ms` } as CSSProperties : undefined}
    data-pose={state} data-gesture={gesture?.kind} onAnimationEnd={event => {
    if (motion && event.target === event.currentTarget) onGestureEnd?.(motion)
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
