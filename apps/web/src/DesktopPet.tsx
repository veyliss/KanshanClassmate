import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from 'react'
import type { MouseEvent, PointerEvent, ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { errorMessage, getSessionRevision, readSessionResource, restoreSession, subscribeSessionReset } from './api'
import type { CompanionState, Home } from './api'
import { CompanionImage, companionCaptions, useReducedMotion, type CompanionGesture, type GesturePlayback } from './Companion'
import type { DesktopLearningRequest } from './desktopLearning'
import { Icon } from './Icon'
import { PetBreathing, PetCheckIn, petMoods, usePetBreathing, type PetMood } from './PetCompany'
import { PetFocus, clockText, useCountdown, usePetFocus } from './PetFocus'
import { PetQuickReview, type PetReviewRound } from './PetQuickReview'
import { PetSearch, usePetSearch } from './PetSearch'
import { PetStudyTools } from './PetStudyTools'
import {
  autoWalkFrequencies, idleDelayMin, idleDelayMax, PetWalkSettings, readAutoWalkPreferences, saveAutoWalkPreferences, type AutoWalkPreferences,
} from './PetWalkSettings'
import { paintWalkPose, PetWalkSprite, type WalkPose } from './PetWalkSprite'
import { isOutfitUnlocked, PetWardrobe, readPetOutfit, savePetOutfit, type PetOutfit } from './PetWardrobe'
import { companionDisplayState, useCompanion } from './useCompanion'
import './pet.css'

type PetRect = { x: number; y: number; width: number; height: number }
type PetLayout = {
  expanded: boolean
  placement: 'left' | 'right' | 'above'
  alignBottom: boolean
  figure: PetRect
  callout: PetRect
  width: number
  height: number
  detachedCallout?: boolean
  panelRevision?: number
}
type PanelHost = { popup: Window; body: HTMLElement; stylesReady: Promise<void[]> }
type PetGesture = GesturePlayback & { automatic: boolean }
type PanelView = 'study' | 'play' | 'search' | 'focus' | 'wardrobe' | 'review' | 'breathing' | 'walk-settings'
type WalkPhase = 'stopped' | 'walking' | 'looking' | 'returning'
type SearchReading = { id: number; top: number; block?: { index: number; offset: number } }
type PetDrag = { phase: 'start' | 'move' | 'end'; x: number; y: number } | { phase: 'cancel' }

const dragThreshold = 5
const interactions = ['stretch', 'tilt', 'sit', 'wave', 'peek', 'hop', 'nod'] as const
const gestureMessages = {
  stretch: '伸个懒腰。', tilt: '歪头看看。', sit: '坐一会儿。', wave: '挥挥手。', peek: '转头看看。',
  hop: '轻轻跳一下。', nod: '点点头。', wake: '醒来啦。', pat: '被摸摸头啦。', highFive: '击掌！',
}
const idleCaptions = [
  companionCaptions.idle,
  '有好奇的问题？可以问我。',
  '遇到有意思的，记一笔。',
  '读完一小段，也算向前走。',
  '刚学的内容，能用一句话讲出来吗？',
  '累了就歇一会儿，我在这儿。',
  '想查资料，可以点我。',
  '有个地方没懂？我们换个讲法。',
  '今天最想弄明白什么？',
  '先从一个小问题开始吧。',
]
const casualCaptionDuration = 4000
const checkInCaptionDuration = 4000

function useCaptionWindow(key: string | undefined, duration = casualCaptionDuration, ready = true) {
  const [notice, setNotice] = useState<{ key: string; visible: boolean }>()
  useEffect(() => {
    if (!key) setNotice(undefined)
    else if (ready) setNotice(current => current?.key === key ? current : { key, visible: true })
  }, [key, ready])

  useEffect(() => {
    if (!notice?.visible) return
    const timer = setTimeout(() => {
      setNotice(current => current === notice ? { ...notice, visible: false } : current)
    }, duration)
    return () => clearTimeout(timer)
  }, [notice, duration])
  return ready && notice?.key === key && notice?.visible === true
}

declare global {
  interface Window {
    kanshanDesktop?: {
      expandPet(expanded: boolean): void
      dragPet?(request: PetDrag): void
      detachedPetCallout?: boolean
      showPetPanel?(revision: number): void
      startPetWalk?(automatic?: boolean, range?: AutoWalkPreferences['range']): void
      returnFromWalk?(immediately?: boolean): void
      onPetWalkingChanged?(callback: (phase: WalkPhase) => void): () => void
      onPetWalkFrame?(callback: (pose: WalkPose) => void): () => void
      onPetLayoutChanged?(callback: (layout: PetLayout) => void): () => void
      openWorkspace(): void
      openQuestion(): void
      openLearning?(request: DesktopLearningRequest): void
      onLearningRequested?(callback: (request: DesktopLearningRequest) => void): () => void
      closePet(): void
      hidePet?(): void
      setCompanionState(state: CompanionState): void
      onCompanionStateChanged(callback: (state: CompanionState) => void): () => void
      onQuestionRequested(callback: () => void): () => void
    }
  }
}

function openPanelHost(detachedCallout: boolean): PanelHost | null {
  const popup = window.open('about:blank', detachedCallout ? 'kanshan-pet-callout' : 'kanshan-pet-panel')
  if (!popup?.document.body) return null
  const target = popup.document
  target.head.replaceChildren()
  target.title = '桌宠快捷面板'
  target.documentElement.lang = document.documentElement.lang
  target.documentElement.classList.add('pet-window')

  const links = Array.from(document.head.querySelectorAll<HTMLLinkElement>('link[rel="stylesheet"]'))
  const stylesReady = Promise.all(links.map(source => new Promise<void>(resolve => {
    const link = target.importNode(source, true)
    link.href = source.href
    link.addEventListener('load', () => resolve(), { once: true })
    link.addEventListener('error', () => resolve(), { once: true })
    target.head.append(link)
  })))
  return { popup, body: target.body, stylesReady }
}

export function DesktopPet() {
  const [webExpanded, setWebExpanded] = useState(false)
  const [layout, setLayout] = useState<PetLayout | null>(null)
  const [panelHost, setPanelHost] = useState<PanelHost | null>(null)
  const [panelView, setPanelView] = useState<PanelView>('study')
  const [walkPreferences, setWalkPreferences] = useState(readAutoWalkPreferences)
  const [walkSaveFailed, setWalkSaveFailed] = useState(false)
  const [walkPhase, setWalkPhase] = useState<WalkPhase>('stopped')
  const [dragging, setDragging] = useState(false)
  const [hoverNotice, setHoverNotice] = useState<string>()
  const walking = walkPhase !== 'stopped'
  const canGrab = !walking || walkPreferences.range === 'roam'
  const [state, setState] = useState<CompanionState>('idle')
  const [idleCaptionIndex, setIdleCaptionIndex] = useState(0)
  const [gesture, setGesture] = useState<PetGesture>()
  const [gestureFallbackID, setGestureFallbackID] = useState<number>()
  const [checkIn, setCheckIn] = useState<{ reply: string; captionUntil: number }>()
  const [home, setHome] = useState<Home | null>(null)
  const [reviewRound, setReviewRound] = useState<PetReviewRound | null>(null)
  const [wardrobe, setWardrobe] = useState<{ userID: string; session: number; outfit: PetOutfit } | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const toggleButton = useRef<HTMLButtonElement>(null)
  const petPointer = useRef<{ id: number; x: number; y: number } | undefined>(undefined)
  const suppressDragClick = useRef(false)
  const panelElement = useRef<HTMLElement>(null)
  const panelBody = useRef<HTMLDivElement>(null)
  const walkSprite = useRef<HTMLSpanElement | null>(null)
  const walkPose = useRef<WalkPose | null>(null)
  const searchReading = useRef<SearchReading | null>(null)
  const retryButton = useRef<HTMLButtonElement>(null)
  const openButton = useRef<HTMLButtonElement>(null)
  const homeRequest = useRef<AbortController | null>(null)
  const panelHostRef = useRef<PanelHost | null>(null)
  const nextInteraction = useRef(0)
  const idleGestureCount = useRef(0)
  const automaticWalk = useRef(false)
  const nextPlaybackID = useRef(0)
  const nextReply = useRef({ tired: 0, stuck: 0, good: 0 })
  const wasResting = useRef(false)
  const patTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const hoverGesture = useRef<'pat' | 'tilt' | undefined>(undefined)
  const desktop = window.kanshanDesktop
  const hasNativeLayout = Boolean(desktop?.onPetLayoutChanged)
  const hasWalkFrames = Boolean(desktop?.onPetWalkFrame)
  const expanded = layout?.expanded ?? webExpanded
  const recoverSession = useCallback(async (cause: unknown) => { await restoreSession(cause) }, [])
  const companion = useCompanion({ active: true, greetingEligible: true, onUnauthorized: recoverSession })
  const search = usePetSearch()
  const searchResultID = search.result?.id
  const reviewRemaining = useCountdown(reviewRound && !reviewRound.flipped ? reviewRound.deadline : null)
  const { settings, greeting } = companion
  const displayState = companionDisplayState(state, settings)
  const resting = settings?.resting
  const focus = usePetFocus(displayState === 'sleepy')
  const breathing = usePetBreathing(settings?.do_not_disturb === false)
  const stopBreathing = breathing.stop
  const breathingActive = displayState !== 'sleepy' && breathing.phase === 'running'
  const checkInRemaining = useCountdown(checkIn?.captionUntil ?? null)
  const focusRunning = focus.phase === 'running'
  const focusCaption = displayState === 'sleepy' || focus.phase === 'ready' ? undefined
    : focus.phase === 'done' ? '专注完成' : `${focusRunning ? '专注中' : '专注暂停'} ${clockText(focus.remaining)}`
  const previousFocus = useRef(focus.phase)
  const reducedMotion = useReducedMotion()
  const canCheckIn = resting === false && !companion.saving && !walking && !breathingActive
  const canInteract = canCheckIn && displayState !== 'thinking' && !focusRunning
  const receipt = search.result?.unread
    ? { key: `answer:${search.result.id}`, text: '回答好了', view: 'search' as const, label: '查看回答' }
    : reviewRound && !reviewRound.flipped && !reviewRound.deadlineSeen && reviewRemaining === 0
      ? { key: `review:${reviewRound.deadline}`, text: '可以翻面了', view: 'review' as const, label: '查看复习卡片' } : undefined
  const canAutoplay = displayState === 'idle' && canInteract && settings?.do_not_disturb === false
  const walkingGesture = !hasWalkFrames && walkPhase === 'looking' && gesture?.kind === 'peek'
  const gestureBlocked = breathingActive || displayState === 'sleepy' || (displayState === 'thinking' && gesture?.kind !== 'wake') ||
    (gesture?.kind !== 'wake' && ((walking && !walkingGesture) || focusRunning)) || (gesture?.automatic && !canAutoplay)
  const activeGesture = gestureBlocked ? undefined : gesture
  const highFiving = activeGesture?.kind === 'highFive'
  const highFiveFeedback = highFiving && (reducedMotion || gestureFallbackID === activeGesture.id)
  const quiet = settings?.do_not_disturb !== false
  const receiptVisible = useCaptionWindow(receipt?.key, 8500,
    !quiet && !expanded && !walking && !dragging && displayState !== 'sleepy' && !highFiveFeedback)
  const canChat = canAutoplay && !expanded && !dragging && !receiptVisible && search.result?.status !== 'loading'
  const welcomeVisible = useCaptionWindow(greeting ? 'greeting' : undefined)
  const idleCaptionVisible = useCaptionWindow(idleCaptionIndex ? String(idleCaptionIndex) : undefined)
  const restingCaptionVisible = useCaptionWindow(displayState === 'sleepy' ? 'sleepy' : undefined)
  const walkingCaptionVisible = useCaptionWindow(walkPhase === 'returning' ? 'returning' : walking ? 'walking' : undefined)
  const focusCaptionVisible = useCaptionWindow(focusCaption ? focus.phase : undefined)
  const breathingCaptionVisible = useCaptionWindow(breathingActive ? 'breathing' : breathing.recentlyFinished ? 'finished' : undefined)
  const hoverNoticeVisible = useCaptionWindow(hoverNotice)
  const idleMotionReady = canAutoplay && !expanded && !gesture && !reducedMotion
  const canAct = canInteract && !highFiving
  const playGesture = useCallback((kind: CompanionGesture, automatic = false) => {
    const next = { kind, automatic, id: nextPlaybackID.current++ }
    setGesture(current => current?.kind === 'highFive' && kind !== 'wake' ? current : next)
  }, [])
  const showGestureFallback = useCallback((failed: GesturePlayback) => setGestureFallbackID(failed.id), [])
  const finishGesture = useCallback((finished: GesturePlayback) => {
    setGesture(current => current?.id === finished.id ? undefined : current)
  }, [])
  const returnToIdle = useCallback((finished: CompanionState) => {
    setState(current => current === finished ? 'idle' : current)
  }, [])
  const playInteraction = useCallback((automatic: boolean) => {
    const index = nextInteraction.current
    playGesture(interactions[index], automatic)
    nextInteraction.current = (index + 1) % interactions.length
  }, [playGesture])

  const playIdleInteraction = useEffectEvent(() => {
    if (!idleMotionReady || document.hidden || petPointer.current) return
    const gesturesBeforeWalk = autoWalkFrequencies[walkPreferences.frequency].gestures
    const canWalk = companion.settingsCurrent && !receipt && search.result?.status !== 'loading' &&
      reviewRemaining === 0 && !toggleButton.current?.matches(':hover')
    if (walkPreferences.enabled && desktop?.startPetWalk) {
      if (idleGestureCount.current >= gesturesBeforeWalk && canWalk) {
        idleGestureCount.current = 0
        automaticWalk.current = true
        desktop.startPetWalk(true, walkPreferences.range)
        return
      }
      idleGestureCount.current = Math.min(idleGestureCount.current + 1, gesturesBeforeWalk)
    }
    playInteraction(true)
  })

  useEffect(() => {
    if (gesture && !activeGesture) finishGesture(gesture)
  }, [activeGesture, finishGesture, gesture])

  useEffect(() => {
    if (wasResting.current && resting === false) playGesture('wake')
    wasResting.current = resting === true
  }, [resting, playGesture])

  useEffect(() => {
    if (resting || settings?.do_not_disturb) idleGestureCount.current = 0
  }, [resting, settings?.do_not_disturb])

  useEffect(() => {
    if (displayState === 'sleepy') {
      stopBreathing()
      setCheckIn(undefined)
    }
  }, [displayState, stopBreathing])

  useEffect(() => {
    if (previousFocus.current === 'running' && focus.phase === 'done' && canAutoplay) playGesture('stretch', true)
    previousFocus.current = focus.phase
  }, [focus.phase, canAutoplay, playGesture])

  useEffect(() => {
    const pauseAutomaticWalk = automaticWalk.current && (!walkPreferences.enabled || settings?.do_not_disturb === true)
    if (walking && (displayState === 'sleepy' || displayState === 'thinking' || reducedMotion || pauseAutomaticWalk)) {
      desktop?.returnFromWalk?.(displayState === 'sleepy' || reducedMotion)
    }
  }, [desktop, displayState, reducedMotion, settings?.do_not_disturb, walkPreferences.enabled, walking])

  useEffect(() => {
    if (!hasWalkFrames && walkPhase === 'looking') playGesture('peek')
  }, [hasWalkFrames, playGesture, walkPhase])

  const rememberSearchReading = useCallback(() => {
    const body = panelBody.current
    const resultID = body?.dataset.searchResult
    if (!body || !resultID) return

    const reading: SearchReading = { id: Number(resultID), top: body.scrollTop }
    const answer = body.querySelector('.zhida-response')
    const viewportTop = body.getBoundingClientRect().top
    // Keep the first visible answer block so rewrapping the text preserves the reading spot.
    if (answer && answer.getBoundingClientRect().top <= viewportTop) {
      for (const [index, block] of Array.from(answer.children).entries()) {
        const bounds = block.getBoundingClientRect()
        if (bounds.bottom <= viewportTop) continue
        reading.block = { index, offset: viewportTop - bounds.top }
        break
      }
    }
    searchReading.current = reading
  }, [])

  useEffect(() => {
    if (!canChat) return
    let timer: ReturnType<typeof setTimeout> | undefined

    function schedule() {
      clearTimeout(timer)
      if (!document.hidden) timer = setTimeout(() => {
        if (!petPointer.current) setIdleCaptionIndex(index => index + 1)
        schedule()
      }, 120_000 + Math.random() * 120_000)
    }

    schedule()
    document.addEventListener('visibilitychange', schedule)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', schedule)
    }
  }, [canChat])

  useEffect(() => {
    if (hasNativeLayout || !expanded) return
    const close = () => {
      rememberSearchReading()
      setWebExpanded(false)
    }
    window.addEventListener('blur', close)
    return () => window.removeEventListener('blur', close)
  }, [expanded, hasNativeLayout, rememberSearchReading])

  useEffect(() => {
    if (!idleMotionReady) return
    let timer: ReturnType<typeof setTimeout> | undefined

    function schedule() {
      clearTimeout(timer)
      if (document.hidden) return
      const delay = idleDelayMin + Math.random() * (idleDelayMax - idleDelayMin)
      timer = setTimeout(() => {
        playIdleInteraction()
        schedule()
      }, delay)
    }

    schedule()
    document.addEventListener('visibilitychange', schedule)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', schedule)
    }
  }, [idleMotionReady])

  const canPat = canAutoplay && !gesture && !expanded && !reducedMotion
  useEffect(() => () => clearTimeout(patTimer.current), [canPat])

  const ensurePanelHost = useCallback((replace = false) => {
    if (!replace && panelHostRef.current && !panelHostRef.current.popup.closed) return true
    const host = openPanelHost(desktop?.detachedPetCallout === true)
    panelHostRef.current = host
    setPanelHost(host)
    return !!host
  }, [desktop])

  const attachWalkSprite = useCallback((sprite: HTMLSpanElement | null) => {
    walkSprite.current = sprite
    if (sprite && walkPose.current) paintWalkPose(sprite, walkPose.current)
  }, [])

  useLayoutEffect(() => {
    document.documentElement.classList.add('pet-window')
    let recoverFrame = 0
    const unsubscribeLayout = desktop?.onPetLayoutChanged?.(next => {
      cancelAnimationFrame(recoverFrame)
      if (!next.expanded) rememberSearchReading()
      setLayout(next)
      if (next.detachedCallout && next.panelRevision === undefined) {
        recoverFrame = requestAnimationFrame(() => {
          if (ensurePanelHost(true)) desktop?.expandPet(false)
        })
      }
    })
    const unsubscribe = desktop?.onCompanionStateChanged?.(setState)
    const unsubscribeWalk = desktop?.onPetWalkingChanged?.(phase => {
      if (phase === 'stopped') {
        automaticWalk.current = false
        idleGestureCount.current = 0
      }
      setWalkPhase(phase)
    })
    const unsubscribeWalkFrame = desktop?.onPetWalkFrame?.(pose => {
      walkPose.current = pose
      if (walkSprite.current) paintWalkPose(walkSprite.current, pose)
    })
    const unsubscribeSession = subscribeSessionReset(() => {
      setHome(null)
      setReviewRound(null)
      stopBreathing()
      setCheckIn(undefined)
      idleGestureCount.current = 0
      nextReply.current = { tired: 0, stuck: 0, good: 0 }
      searchReading.current = null
      setWardrobe(null)
      if (!homeRequest.current) setRetry(previous => previous + 1)
    })
    if (desktop?.detachedPetCallout) ensurePanelHost()
    // The native window keeps its size when its renderer reloads.
    desktop?.expandPet(false)
    return () => {
      cancelAnimationFrame(recoverFrame)
      document.documentElement.classList.remove('pet-window')
      unsubscribeLayout?.()
      unsubscribe?.()
      unsubscribeWalk?.()
      unsubscribeWalkFrame?.()
      unsubscribeSession()
    }
  }, [desktop, ensurePanelHost, rememberSearchReading, stopBreathing])

  useLayoutEffect(() => {
    if (!panelHost) return
    const { popup, body } = panelHost
    const target = body.ownerDocument
    function copyInlineStyles() {
      if (popup.closed) return
      for (const style of target.head.querySelectorAll('style[data-pet-panel]')) style.remove()
      for (const source of document.head.querySelectorAll('style')) {
        const style = target.importNode(source, true)
        style.dataset.petPanel = ''
        target.head.append(style)
      }
    }
    copyInlineStyles()
    const observer = new MutationObserver(copyInlineStyles)
    observer.observe(document.head, { childList: true, subtree: true, characterData: true })
    return () => observer.disconnect()
  }, [panelHost])

  const restoreSearchReading = useEffectEvent(() => {
    const body = panelBody.current
    if (!body) return
    const saved = searchReading.current
    if (saved && saved.id === searchResultID && (saved.top > 0 || !search.result?.unread)) {
      const block = saved.block && body.querySelector('.zhida-response')?.children[saved.block.index]
      if (saved.block && block) {
        const bounds = block.getBoundingClientRect()
        const offset = Math.min(saved.block.offset, Math.max(0, bounds.height - 1))
        body.scrollTop += bounds.top - body.getBoundingClientRect().top + offset
      } else {
        body.scrollTop = saved.top
      }
    } else if (search.result?.unread) {
      const result = body.querySelector<HTMLElement>('.pet-search-result')
      if (result) {
        body.scrollTop = result.offsetTop
        result.focus({ preventScroll: true })
      }
    } else {
      body.scrollTop = 0
    }
  })
  useLayoutEffect(() => {
    if (expanded && panelView === 'search') restoreSearchReading()
  }, [expanded, panelView, panelHost, searchResultID])

  const panelRevision = layout?.panelRevision
  useLayoutEffect(() => {
    if (!panelHost || panelRevision === undefined) return
    let cancelled = false
    let frame = 0
    void panelHost.stylesReady.then(() => {
      if (cancelled || panelHost.popup.closed) return
      // The portal has committed. Let its styles and layout settle before revealing the native window.
      frame = requestAnimationFrame(() => {
        frame = requestAnimationFrame(() => desktop?.showPetPanel?.(panelRevision))
      })
    })
    return () => {
      cancelled = true
      cancelAnimationFrame(frame)
    }
  }, [desktop, panelHost, panelRevision])

  const needsHome = expanded || !home
  useEffect(() => {
    if (!needsHome) return
    async function refresh() {
      homeRequest.current?.abort()
      const request = new AbortController()
      homeRequest.current = request
      setRefreshing(true)
      try {
        const { data: home, session, userID } = await readSessionResource<Home>('/home', request.signal)
        if (request.signal.aborted) return
        if (session !== getSessionRevision()) {
          setRetry(previous => previous + 1)
          return
        }
        if (retryButton.current && retryButton.current.ownerDocument.activeElement === retryButton.current) {
          openButton.current?.focus({ preventScroll: true })
        }
        setHome(home)
        setWardrobe(current => current?.session === session && current.userID === userID
          ? current : { userID, session, outfit: readPetOutfit(userID) })
        setError('')
      } catch (cause) {
        if (!request.signal.aborted) setError(errorMessage(cause))
      } finally {
        if (homeRequest.current === request) {
          homeRequest.current = null
          setRefreshing(false)
        }
      }
    }
    void refresh()
    if (expanded) {
      window.addEventListener('focus', refresh)
      panelHost?.popup.addEventListener('focus', refresh)
    }
    return () => {
      homeRequest.current?.abort()
      homeRequest.current = null
      window.removeEventListener('focus', refresh)
      panelHost?.popup.removeEventListener('focus', refresh)
    }
  }, [expanded, needsHome, panelHost, retry])

  function setPanelOpen(next: boolean) {
    if (!next) rememberSearchReading()
    if (next && desktop?.showPetPanel) ensurePanelHost()
    desktop?.expandPet(next)
    if (!hasNativeLayout) setWebExpanded(next)
  }

  function collapsePanel() {
    setPanelOpen(false)
    toggleButton.current?.focus({ preventScroll: true })
  }

  function selectPanelView(view: PanelView) {
    if (view === panelView) return
    rememberSearchReading()
    setPanelView(view)
  }

  function leaveHead() {
    clearTimeout(patTimer.current)
    hoverGesture.current = undefined
  }

  const releasePetPointer = useCallback((position?: { x: number; y: number }) => {
    const pointer = petPointer.current
    if (!pointer) return
    petPointer.current = undefined
    desktop?.dragPet?.(position ? { phase: 'end', ...position } : { phase: 'cancel' })
    setDragging(false)
    const button = toggleButton.current
    if (button?.hasPointerCapture(pointer.id)) button.releasePointerCapture(pointer.id)
  }, [desktop])

  useEffect(() => {
    const cancel = () => releasePetPointer()
    window.addEventListener('blur', cancel)
    return () => window.removeEventListener('blur', cancel)
  }, [releasePetPointer])

  function beginPetPointer(event: PointerEvent<HTMLButtonElement>) {
    leaveHead()
    if (!event.isPrimary || event.button !== 0) return
    suppressDragClick.current = false
    if (!desktop?.dragPet || !canGrab || event.pointerType !== 'mouse' || event.ctrlKey) return

    const button = event.currentTarget
    const bounds = button.getBoundingClientRect()
    button.setPointerCapture(event.pointerId)
    petPointer.current = { id: event.pointerId, x: event.screenX, y: event.screenY }
    desktop.dragPet({ phase: 'start', x: (event.clientX - bounds.left) / bounds.width, y: (event.clientY - bounds.top) / bounds.height })
  }

  function isPetDrag(event: PointerEvent<HTMLButtonElement>) {
    const pointer = petPointer.current
    return pointer?.id === event.pointerId &&
      (suppressDragClick.current || Math.hypot(event.screenX - pointer.x, event.screenY - pointer.y) >= dragThreshold)
  }

  function movePetPointer(event: PointerEvent<HTMLButtonElement>) {
    if (!petPointer.current) {
      trackHead(event)
      return
    }
    if (!isPetDrag(event)) return
    if (!suppressDragClick.current) {
      suppressDragClick.current = true
      setDragging(true)
    }
    desktop?.dragPet?.({ phase: 'move', x: event.screenX, y: event.screenY })
  }

  function finishPetPointer(event: PointerEvent<HTMLButtonElement>) {
    if (event.pointerId !== petPointer.current?.id) return
    if (event.type === 'pointerup' && isPetDrag(event)) {
      suppressDragClick.current = true
      releasePetPointer({ x: event.screenX, y: event.screenY })
    } else {
      releasePetPointer()
    }
  }

  function trackHead(event: PointerEvent<HTMLButtonElement>) {
    const bounds = event.currentTarget.getBoundingClientRect()
    const x = (event.clientX - bounds.left) / bounds.width
    const y = (event.clientY - bounds.top) / bounds.height
    if (event.pointerType !== 'mouse' || x < 0.31 || x > 0.8 || y < 0.13 || y > 0.78) {
      leaveHead()
      return
    }
    const kind = y <= 0.5 ? 'pat' : 'tilt'
    if (!canPat || hoverGesture.current === kind) return
    clearTimeout(patTimer.current)
    hoverGesture.current = kind
    patTimer.current = setTimeout(() => playGesture(kind, true), kind === 'pat' ? 650 : 1000)
  }

  function togglePanel(event: MouseEvent<HTMLButtonElement>) {
    leaveHead()
    if (event.detail !== 0 && suppressDragClick.current) return
    if (walking) { desktop?.returnFromWalk?.(); return }
    if (!expanded) {
      if (displayState === 'sleepy') setPanelView('study')
      else if (receipt) setPanelView(receipt.view)
      else if (breathingActive || breathing.recentlyFinished) setPanelView('breathing')
      else if (panelView !== 'search' && !(panelView === 'review' && reviewRound)) {
        setPanelView(focus.phase === 'ready' ? 'study' : 'focus')
      }
    }
    setPanelOpen(!expanded)
  }

  function respondToMood(mood: PetMood) {
    if (!canCheckIn) return
    const { gesture, replies } = petMoods[mood]
    const reply = replies[nextReply.current[mood] % replies.length]
    nextReply.current[mood] += 1
    setCheckIn({ reply, captionUntil: Date.now() + checkInCaptionDuration })
    if (canAct) playGesture(gesture)
  }

  function startWalk() {
    if (!canAct || reducedMotion) return
    leaveHead()
    setGesture(undefined)
    automaticWalk.current = false
    desktop?.startPetWalk?.(false, walkPreferences.range)
  }

  function persistWalkPreferences(preferences: AutoWalkPreferences) {
    setWalkSaveFailed(!saveAutoWalkPreferences(preferences))
  }

  function changeWalkPreferences(preferences: AutoWalkPreferences) {
    idleGestureCount.current = 0
    setWalkPreferences(preferences)
    persistWalkPreferences(preferences)
  }

  function equipOutfit(outfit: PetOutfit) {
    if (!wardrobe || wardrobe.session !== getSessionRevision() || !isOutfitUnlocked(outfit, home?.total_xp ?? null)) return
    savePetOutfit(wardrobe.userID, outfit)
    setWardrobe({ ...wardrobe, outfit })
  }

  function open(question: boolean) {
    if (!desktop) { window.location.assign(question ? '/?tab=learn' : '/'); return }
    if (question) desktop.openQuestion()
    else desktop.openWorkspace()
    setPanelOpen(false)
  }

  function openLearning(request: DesktopLearningRequest) {
    desktop?.openLearning?.(request)
    setPanelOpen(false)
  }

  function renderCallout(content: ReactNode) {
    const callout = layout?.callout
    const inline = <div className="pet-callout" style={callout ? {
      left: callout.x, top: callout.y, width: callout.width, height: callout.height,
    } : undefined}>{content}</div>
    if (panelHost && panelRevision !== undefined && !panelHost.popup.closed) {
      return createPortal(
        <div className="desk-pet pet-panel-window" data-native-layout data-placement={layout?.placement}>
          {layout?.detachedCallout ? inline : content}
        </div>,
        panelHost.body,
      )
    }
    return layout?.detachedCallout ? null : inline
  }

  const goal = home?.goals.find(item => item.id === home.current_goal_id)
  const step = goal?.steps.find(item => item.id === home?.current_step_id)
  const title = error ? '学习进度暂不可用' : goal?.title || (home ? '还没有学习目标' : '正在读取学习进度…')
  const description = error || (goal ? step?.title || '所有阶段已完成' : '打开学习空间，开始今天的学习。')
  const walkCaption = walking && (walkingCaptionVisible || hoverNoticeVisible)
    ? (walkPhase === 'returning' ? '正在返回…' : '散步中 · 点我返回') : undefined
  const idleCaption = canChat && (welcomeVisible && greeting
    ? (greeting.goal_id ? '回来啦，接着学吧。' : '欢迎回来。')
    : idleCaptionVisible && idleCaptions[(idleCaptionIndex - 1) % idleCaptions.length])
  const gestureCaption = activeGesture && gestureMessages[activeGesture.kind]
  const waveFeedback = activeGesture?.kind === 'wave' && !activeGesture.automatic && (reducedMotion || gestureFallbackID === activeGesture.id)
  const breathingCaption = breathingActive ? `一起放松 ${clockText(breathing.remaining)}`
    : breathing.recentlyFinished ? '好了，按你的节奏回来。' : undefined
  const moodCaption = checkInRemaining > 0 ? checkIn?.reply : undefined
  const receiptCaption = receiptVisible ? receipt?.text : undefined
  const focusMessage = !quiet && (focusCaptionVisible || hoverNoticeVisible) ? focusCaption : undefined
  const breathingMessage = breathingCaptionVisible || hoverNoticeVisible ? breathingCaption : undefined
  const gestureMessage = activeGesture?.automatic && activeGesture.kind !== 'wake' ? undefined : gestureCaption
  const statusCaption = walkCaption || receiptCaption || breathingMessage || focusMessage || moodCaption || gestureMessage
  const caption = displayState === 'sleepy' ? restingCaptionVisible && companionCaptions.sleepy
    : highFiveFeedback ? gestureMessages.highFive : statusCaption || idleCaption
  const showingFocusCaption = focusCaption && caption === focusCaption
  const showingBreathingCaption = breathingCaption && caption === breathingCaption
  const panelPrompt = receipt?.label || (showingBreathingCaption ? '查看放松' : '展开快捷面板')
  const newGestureFallback = activeGesture && !activeGesture.automatic &&
    (activeGesture.kind === 'stretch' || activeGesture.kind === 'tilt' || activeGesture.kind === 'sit') &&
    (reducedMotion || gestureFallbackID === activeGesture.id)
  const visibleGestureFeedback = highFiveFeedback || newGestureFallback || (waveFeedback && expanded && panelView === 'play')
  const announceGesture = gestureCaption && !activeGesture?.automatic && !walking && !visibleGestureFeedback && (expanded || caption !== gestureCaption)
  const pose = displayState === 'sleepy' ? 'sleepy' : walking ? (walkPhase === 'looking' ? 'idle' : 'curious')
    : focusRunning && resting === false && displayState === 'idle' ? 'thinking' : displayState
  const outfit = wardrobe && isOutfitUnlocked(wardrobe.outfit, home?.total_xp ?? null) ? wardrobe.outfit : 'none'
  const figure = layout?.figure
  const figureStyle = layout && figure ? {
    width: figure.width, height: figure.height,
    left: layout.placement === 'left' ? undefined : figure.x,
    right: layout.placement === 'left' ? layout.width - figure.x - figure.width : undefined,
    top: layout.alignBottom ? undefined : figure.y,
    bottom: layout.alignBottom ? layout.height - figure.y - figure.height : undefined,
  } : undefined

  return (
    <main className="desk-pet" data-state={displayState} data-walking={walking || undefined} data-placement={layout?.placement ?? 'above'}
      data-breathing={breathingActive ? breathing.breath : undefined}
      data-native-layout={hasNativeLayout || undefined} data-layout-pending={hasNativeLayout && !layout ? true : undefined}
      onPointerDown={event => {
        const target = event.target as Node
        if (expanded && !panelElement.current?.contains(target) && !toggleButton.current?.contains(target)) setPanelOpen(false)
      }}
      onKeyDown={event => {
        if (expanded && event.key === 'Escape' && !event.nativeEvent.isComposing && event.nativeEvent.keyCode !== 229) {
          event.preventDefault()
          collapsePanel()
        }
      }}>
      <div className="pet-figure" style={figureStyle}>
        <button type="button" className="pet-toggle" ref={toggleButton}
          data-draggable={desktop?.dragPet && canGrab ? true : undefined} data-dragging={dragging || undefined}
          aria-label={walkPhase === 'returning' ? '正在返回' : walking ? '结束散步并返回' : expanded ? '收起快捷面板' : panelPrompt} aria-expanded={expanded}
          aria-controls={expanded && panelRevision === undefined ? 'pet-panel' : undefined} onClick={togglePanel}
          onPointerDown={beginPetPointer} onPointerMove={movePetPointer}
          onPointerEnter={() => {
            if (!expanded && (walking || focusCaption || breathingCaption)) setHoverNotice(String(performance.now()))
          }}
          onPointerLeave={() => { setHoverNotice(undefined); leaveHead() }}
          onPointerUp={finishPetPointer} onPointerCancel={finishPetPointer} onLostPointerCapture={finishPetPointer}
          onContextMenu={event => {
            event.preventDefault()
            leaveHead()
            if (walking || petPointer.current) return
            selectPanelView('play')
            if (!expanded) setPanelOpen(true)
          }}>
          {walking && hasWalkFrames && displayState !== 'sleepy' && !reducedMotion ? (
            <PetWalkSprite outfit={outfit} ref={attachWalkSprite} />
          ) : (
            <CompanionImage state={pose} outfit={outfit} gesture={activeGesture} holdStill={breathingActive} onGestureEnd={finishGesture}
              onGestureFallback={showGestureFallback} onReturnToIdle={returnToIdle} />
          )}
        </button>
      </div>
      {renderCallout(expanded ? (
          <section className="pet-panel" id="pet-panel" ref={panelElement} aria-label="桌宠快捷面板"
            data-view={panelView}>
            <header className="pet-panel-header">
              {panelView === 'study' || panelView === 'play' || panelView === 'search' ? (
                <nav className="pet-panel-nav" aria-label="快捷面板">
                  <button type="button" aria-pressed={panelView === 'study'} onClick={() => selectPanelView('study')}>
                    <Icon name="book" size={15} />学习
                  </button>
                  <button type="button" aria-pressed={panelView === 'play'} onClick={() => selectPanelView('play')}>
                    <Icon name="sparkles" size={15} />互动
                  </button>
                  <button type="button" aria-pressed={panelView === 'search'} onClick={() => selectPanelView('search')}>
                    <Icon name="search" size={15} />搜索
                  </button>
                </nav>
              ) : <button type="button" className="pet-panel-back" onClick={() => setPanelView(panelView === 'focus' ? 'study' : 'play')}>
                <Icon name="chevronRight" size={13} />{panelView === 'focus' ? '返回学习' : '返回互动'}
              </button>}
              <div className="pet-panel-controls">
                {desktop && <button type="button" className="pet-close" onClick={() => desktop.hidePet ? desktop.hidePet() : desktop.closePet()}>
                  {desktop.hidePet ? '隐藏桌宠' : '关闭桌宠'}
                </button>}
                <button type="button" className="pet-collapse" aria-label="收起面板" title="收起面板" onClick={collapsePanel}>
                  <Icon name="x" size={16} />
                </button>
              </div>
            </header>
            <div className="pet-panel-body" key={panelView} ref={panelBody} role="region" aria-label="面板内容" tabIndex={0}
              data-search-result={panelView === 'search' ? searchResultID : undefined}>
              {(highFiveFeedback || newGestureFallback) && <p className="pet-gesture-feedback" role="status">{gestureCaption}</p>}
              {panelView === 'study' ? <>
                <div className="pet-task" role="status">
                  <span className="pet-context"><Icon name="flag" size={13} />当前目标</span>
                  <strong title={title}>{title}</strong>
                  <span className="pet-description" title={description}>{description}</span>
                </div>
                {greeting && <div className="pet-greeting" role="region" aria-label="在线问候">
                  <p role="status">{greeting.message}</p>
                  <button type="button" aria-label="关闭这条问候" onClick={() => {
                    companion.dismiss()
                    openButton.current?.focus({ preventScroll: true })
                  }}>×</button>
                </div>}
                {error && (
                  <button className="pet-retry" type="button" ref={retryButton} aria-disabled={refreshing}
                    onClick={() => { if (!refreshing) setRetry(previous => previous + 1) }}>
                    {refreshing ? '正在重试…' : '重试'}
                  </button>
                )}
                <div className="pet-actions">
                  <button type="button" className="pet-open" ref={openButton} onClick={() => open(false)}>
                    <Icon name="book" size={16} />打开学习空间
                  </button>
                  {goal && <button type="button" onClick={() => open(true)}><Icon name="chat" size={15} />快速提问</button>}
                </div>
                <PetStudyTools focusLabel={focus.phase === 'ready' ? '25 分钟' : clockText(focus.remaining)}
                  onFocus={() => setPanelView('focus')} onLearn={desktop?.openLearning ? openLearning : undefined} />
                <div className="pet-settings" role="group" aria-label="陪伴设置" aria-busy={companion.loading || companion.saving}>
                  {settings && <>
                    <div className="pet-toggles">
                      <label><input type="checkbox" checked={settings.greetings_enabled} disabled={companion.saving}
                        onChange={event => void companion.update({ greetings_enabled: event.target.checked })} />在线问候</label>
                      <label><input type="checkbox" checked={settings.do_not_disturb} disabled={companion.saving}
                        onChange={event => void companion.update({ do_not_disturb: event.target.checked })} />免打扰</label>
                    </div>
                    <button className="pet-rest" type="button" disabled={companion.saving || displayState === 'thinking'}
                      onClick={() => void companion.update({ resting: !settings.resting })}>
                      {settings.resting ? '我休息好了' : '歇一会儿'}
                    </button>
                    <button className="pet-interact" type="button" onClick={() => playInteraction(false)}
                      disabled={!canAct}>
                      <Icon name="sparkles" size={13} />互动一下
                    </button>
                  </>}
                  {companion.loading && <p role="status">正在读取陪伴设置…</p>}
                  {companion.error && <>
                    <p role="status">{companion.error}</p>
                    <button type="button" className="pet-retry" onClick={() => companion.refresh()}>重新读取陪伴设置</button>
                  </>}
                </div>
              </> : panelView === 'play' ? <div className="pet-play">
                <PetCheckIn reply={waveFeedback ? gestureCaption : checkIn?.reply} enabled={canCheckIn} onMood={respondToMood} />
                <div className="pet-play-actions" role="group" aria-label="和桌宠互动">
                  <button type="button" disabled={!canAct} onClick={() => playGesture('wave')}><Icon name="chat" size={16} />挥挥手</button>
                  <button type="button" disabled={!canAct} onClick={() => playGesture('pat')}><Icon name="sparkles" size={16} />摸摸头</button>
                  <button type="button" disabled={!canAct} onClick={() => playGesture('highFive')}><Icon name="hand" size={16} />击掌</button>
                  {desktop?.startPetWalk && <button type="button" disabled={!canAct || reducedMotion} onClick={startWalk}
                    title={reducedMotion ? '系统已开启减少动态效果' : undefined}><Icon name="footprints" size={16} />出去走走</button>}
                  <button type="button" disabled={!canAct} onClick={() => playGesture('stretch')}><Icon name="arrowUp" size={16} />伸懒腰</button>
                  <button type="button" disabled={!canAct} onClick={() => playGesture('tilt')}><Icon name="compass" size={16} />歪头</button>
                  <button type="button" disabled={!canAct} onClick={() => playGesture('sit')}><Icon name="chevronDown" size={16} />坐下</button>
                </div>
                <div className="pet-play-tools">
                  {desktop?.startPetWalk && <button type="button" onClick={() => setPanelView('walk-settings')}>
                    <Icon name="sliders" size={15} /><span>自动散步</span>
                    <small>{walkSaveFailed ? '未保存' : walkPreferences.enabled ? autoWalkFrequencies[walkPreferences.frequency].label : '已关闭'}</small><Icon name="chevronRight" size={14} />
                  </button>}
                  <button type="button" onClick={() => setPanelView('breathing')}>
                    <Icon name="cup" size={15} /><span>一起缓缓</span><small>{breathingActive ? clockText(breathing.remaining) : '30 秒'}</small><Icon name="chevronRight" size={14} />
                  </button>
                  <button type="button" onClick={() => setPanelView('focus')}>
                    <Icon name="clock" size={15} /><span>陪学计时</span><small>{focus.phase === 'ready' ? '25 分钟' : clockText(focus.remaining)}</small><Icon name="chevronRight" size={14} />
                  </button>
                  <button type="button" onClick={() => setPanelView('review')}>
                    <Icon name="layers" size={15} /><span>30 秒复习</span><Icon name="chevronRight" size={14} />
                  </button>
                  <button type="button" onClick={() => setPanelView('wardrobe')}>
                    <Icon name="outfit" size={15} /><span>桌宠装扮</span>{home && <small>{home.total_xp} XP</small>}<Icon name="chevronRight" size={14} />
                  </button>
                </div>
              </div> : panelView === 'search' ? (
                <PetSearch search={search} onLearn={desktop?.openLearning ? openLearning : undefined} />
              ) : panelView === 'walk-settings' ? (
                <PetWalkSettings preferences={walkPreferences} onChange={changeWalkPreferences}
                  saveFailed={walkSaveFailed} onRetrySave={() => persistWalkPreferences(walkPreferences)} />
              ) : panelView === 'focus' ? (
                <PetFocus focus={focus} resting={displayState === 'sleepy'} canStart={resting === false && !walking && !highFiving && !breathingActive}
                  startBlockedNote={breathingActive ? '结束放松后，可以开始专注。' : undefined} />
              ) : panelView === 'breathing' ? (
                <PetBreathing breathing={breathing} canStart={canAct}
                  blockedNote={displayState === 'sleepy' ? '看山正在休息。' : focusRunning ? '暂停陪学计时后，可以开始放松。' : undefined} />
              ) : panelView === 'wardrobe' ? (
                <PetWardrobe equipped={outfit} xp={home?.total_xp ?? null} error={error} onEquip={equipOutfit}
                  onRetry={() => setRetry(previous => previous + 1)} />
              ) : (
                <PetQuickReview round={reviewRound} setRound={setReviewRound} remaining={reviewRemaining} openWorkspace={() => open(false)} />
              )}
            </div>
          </section>
        ) : caption && <p className="pet-caption" data-focus={showingFocusCaption ? focus.phase : undefined}
          data-breathing-caption={showingBreathingCaption || undefined}
          data-receipt={receiptCaption && caption === receiptCaption || undefined}
          role={showingFocusCaption && focusRunning || showingBreathingCaption && breathingActive ? 'timer'
            : receiptCaption || statusCaption && !activeGesture?.automatic ? 'status' : undefined}>
          {showingFocusCaption && <Icon name={focus.phase === 'done' ? 'flag' : 'clock'} size={13} />}
          {showingBreathingCaption && <Icon name="cup" size={13} />}
          {caption}
        </p>)}
      <p className="visually-hidden" role="status">{announceGesture ? gestureCaption : ''}</p>
    </main>
  )
}
