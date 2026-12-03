import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api, ensureSession, errorMessage, getSessionRevision, restoreSession, subscribeSessionReset } from './api'
import type { CompanionState, Home } from './api'
import { CompanionImage, companionCaptions, type CompanionGesture, type GesturePlayback } from './Companion'
import { Icon } from './Icon'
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
}

const interactions = ['wave', 'peek', 'hop'] as const
const gestureMessages = { wave: '挥挥手。', peek: '转头看看。', hop: '轻轻跳一下。', wake: '醒来啦。' }

declare global {
  interface Window {
    kanshanDesktop?: {
      expandPet(expanded: boolean): void
      onPetLayoutChanged?(callback: (layout: PetLayout) => void): () => void
      openWorkspace(): void
      openQuestion(): void
      closePet(): void
      setCompanionState(state: CompanionState): void
      onCompanionStateChanged(callback: (state: CompanionState) => void): () => void
      onQuestionRequested(callback: () => void): () => void
    }
  }
}

async function loadHome() {
  await ensureSession()
  let session = getSessionRevision()
  let home: Home
  try {
    home = await api<Home>('/home')
  } catch (error) {
    await restoreSession(error)
    session = getSessionRevision()
    home = await api<Home>('/home')
  }
  return { home, session }
}

export function DesktopPet() {
  const [webExpanded, setWebExpanded] = useState(false)
  const [layout, setLayout] = useState<PetLayout | null>(null)
  const [state, setState] = useState<CompanionState>('idle')
  const [gesture, setGesture] = useState<GesturePlayback>()
  const [home, setHome] = useState<Home | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const toggleButton = useRef<HTMLButtonElement>(null)
  const retryButton = useRef<HTMLButtonElement>(null)
  const openButton = useRef<HTMLButtonElement>(null)
  const nextInteraction = useRef(0)
  const nextPlaybackID = useRef(0)
  const wasResting = useRef(false)
  const desktop = window.kanshanDesktop
  const hasNativeLayout = Boolean(desktop?.onPetLayoutChanged)
  const expanded = layout?.expanded ?? webExpanded
  const recoverSession = useCallback(async (cause: unknown) => { await restoreSession(cause) }, [])
  const companion = useCompanion({ active: true, greetingEligible: true, onUnauthorized: recoverSession })
  const { settings, greeting } = companion
  const displayState = companionDisplayState(state, settings)
  const resting = settings?.resting
  const activeGesture = displayState === 'sleepy' || (displayState === 'thinking' && gesture?.kind !== 'wake') ? undefined : gesture
  const playGesture = useCallback((kind: CompanionGesture) => {
    setGesture({ kind, id: nextPlaybackID.current++ })
  }, [])
  const finishGesture = useCallback((finished: GesturePlayback) => {
    setGesture(current => current?.id === finished.id ? undefined : current)
  }, [])

  useEffect(() => {
    if (gesture && !activeGesture) finishGesture(gesture)
  }, [activeGesture, finishGesture, gesture])

  useEffect(() => {
    if (wasResting.current && resting === false) playGesture('wake')
    wasResting.current = resting === true
  }, [resting, playGesture])

  useLayoutEffect(() => {
    document.documentElement.classList.add('pet-window')
    const unsubscribeLayout = desktop?.onPetLayoutChanged?.(setLayout)
    const unsubscribe = desktop?.onCompanionStateChanged?.(setState)
    const unsubscribeSession = subscribeSessionReset(() => setHome(null))
    // The native window keeps its size when its renderer reloads.
    desktop?.expandPet(false)
    return () => {
      document.documentElement.classList.remove('pet-window')
      unsubscribeLayout?.()
      unsubscribe?.()
      unsubscribeSession()
    }
  }, [desktop])

  useEffect(() => {
    if (!expanded) return
    let revision = 0
    function refresh() {
      const request = ++revision
      setRefreshing(true)
      void loadHome().then(({ home, session }) => {
        if (request !== revision || session !== getSessionRevision()) return
        if (retryButton.current && document.activeElement === retryButton.current) {
          openButton.current?.focus({ preventScroll: true })
        }
        setHome(home)
        setError('')
      }).catch(cause => {
        if (request === revision) setError(errorMessage(cause))
      }).finally(() => {
        if (request === revision) setRefreshing(false)
      })
    }
    refresh()
    window.addEventListener('focus', refresh)
    return () => {
      revision++
      window.removeEventListener('focus', refresh)
    }
  }, [expanded, retry])

  function setPanelOpen(next: boolean) {
    desktop?.expandPet(next)
    if (!hasNativeLayout) setWebExpanded(next)
  }
  function open(question: boolean) {
    if (!desktop) { window.location.assign(question ? '/?tab=learn' : '/'); return }
    if (question) desktop.openQuestion()
    else desktop.openWorkspace()
    setPanelOpen(false)
  }

  function playInteraction() {
    const index = nextInteraction.current
    playGesture(interactions[index])
    nextInteraction.current = (index + 1) % interactions.length
  }

  const goal = home?.goals.find(item => item.id === home.current_goal_id)
  const step = goal?.steps.find(item => item.id === home?.current_step_id)
  const title = error ? '学习进度暂不可用' : goal?.title || (home ? '还没有学习目标' : '正在读取学习进度…')
  const description = error || (goal ? step?.title || '所有阶段已完成' : '打开学习空间，开始今天的学习。')
  const caption = greeting ? (greeting.goal_id ? '回来啦，接着学吧。' : '欢迎回来。') : companionCaptions[displayState]
  const figure = layout?.figure
  const callout = layout?.callout
  const figureStyle = layout && figure ? {
    width: figure.width, height: figure.height,
    left: layout.placement === 'left' ? undefined : figure.x,
    right: layout.placement === 'left' ? layout.width - figure.x - figure.width : undefined,
    top: layout.alignBottom ? undefined : figure.y,
    bottom: layout.alignBottom ? layout.height - figure.y - figure.height : undefined,
  } : undefined

  return (
    <main className="desk-pet" data-state={displayState} data-placement={layout?.placement ?? 'above'}
      data-native-layout={hasNativeLayout || undefined} data-layout-pending={hasNativeLayout && !layout ? true : undefined}
      onKeyDown={event => {
        if (expanded && event.key === 'Escape') {
          event.preventDefault()
          setPanelOpen(false)
          toggleButton.current?.focus({ preventScroll: true })
        }
      }}>
      <div className="pet-figure" style={figureStyle}>
        <button type="button" className="pet-toggle" ref={toggleButton}
          aria-label={expanded ? '收起快捷面板' : '展开快捷面板'} aria-expanded={expanded}
          aria-controls={expanded ? 'pet-panel' : undefined} onClick={() => setPanelOpen(!expanded)}>
          <CompanionImage state={displayState} gesture={activeGesture} onGestureEnd={finishGesture} />
        </button>
        {desktop && <div className="pet-grip" title="拖动这里移动桌宠" aria-hidden="true" />}
      </div>
      <div className="pet-callout" style={callout ? { left: callout.x, top: callout.y, width: callout.width, height: callout.height } : undefined}>
        {expanded ? (
          <section className="pet-panel" id="pet-panel" aria-label="学习快捷面板">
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
                <button className="pet-interact" type="button" onClick={playInteraction}
                  disabled={companion.saving || displayState === 'sleepy' || displayState === 'thinking'}>
                  <Icon name="sparkles" size={13} />互动一下
                </button>
              </>}
              {companion.loading && <p role="status">正在读取陪伴设置…</p>}
              {companion.error && <>
                <p role="status">{companion.error}</p>
                <button type="button" className="pet-retry" onClick={() => companion.refresh()}>重新读取陪伴设置</button>
              </>}
            </div>
            {desktop && <button type="button" className="pet-close" onClick={() => desktop.closePet()}>关闭桌宠</button>}
          </section>
        ) : <p className="pet-caption" role="status">{caption}</p>}
      </div>
      <p className="visually-hidden" role="status">{activeGesture ? gestureMessages[activeGesture.kind] : ''}</p>
    </main>
  )
}
