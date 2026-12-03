import { useCallback, useEffect, useRef, useState } from 'react'
import { api, ensureSession, errorMessage, getSessionRevision, restoreSession, subscribeSessionReset } from './api'
import type { CompanionState, Home } from './api'
import { Companion } from './Companion'
import { Icon } from './Icon'
import { companionDisplayState, useCompanion } from './useCompanion'
import './pet.css'

declare global {
  interface Window {
    kanshanDesktop?: {
      expandPet(expanded: boolean): void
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
  const [expanded, setExpanded] = useState(false)
  const [state, setState] = useState<CompanionState>('idle')
  const [home, setHome] = useState<Home | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const [refreshing, setRefreshing] = useState(false)
  const toggleButton = useRef<HTMLButtonElement>(null)
  const retryButton = useRef<HTMLButtonElement>(null)
  const openButton = useRef<HTMLButtonElement>(null)
  const desktop = window.kanshanDesktop
  const recoverSession = useCallback(async (cause: unknown) => { await restoreSession(cause) }, [])
  const companion = useCompanion({ active: true, greetingEligible: true, onUnauthorized: recoverSession })
  const { settings, greeting } = companion
  const displayState = companionDisplayState(state, settings)

  useEffect(() => {
    document.documentElement.classList.add('pet-window')
    const unsubscribe = desktop?.onCompanionStateChanged?.(setState)
    const unsubscribeSession = subscribeSessionReset(() => setHome(null))
    // The native window keeps its size when its renderer reloads.
    desktop?.expandPet(false)
    return () => {
      document.documentElement.classList.remove('pet-window')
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

  function resizePanel(next: boolean) {
    desktop?.expandPet(next)
    setExpanded(next)
  }
  function open(question: boolean) {
    if (!desktop) { window.location.assign(question ? '/?tab=learn' : '/'); return }
    if (question) desktop.openQuestion()
    else desktop.openWorkspace()
    resizePanel(false)
  }

  const goal = home?.goals.find(item => item.id === home.current_goal_id)
  const step = goal?.steps.find(item => item.id === home?.current_step_id)
  const title = error ? '学习进度暂不可用' : goal?.title || (home ? '还没有学习目标' : '正在读取学习进度…')
  const description = error || (goal ? step?.title || '所有阶段已完成' : '打开学习空间，开始今天的学习。')

  return (
    <main className={expanded ? 'desk-pet is-open' : 'desk-pet'} data-state={displayState} onKeyDown={event => {
      if (expanded && event.key === 'Escape') {
        event.preventDefault()
        resizePanel(false)
        toggleButton.current?.focus({ preventScroll: true })
      }
    }}>
      <div className="pet-figure">
        <Companion state={displayState} caption={greeting && !expanded ? greeting.goal_id ? '回来啦，接着学吧。' : '欢迎回来。' : undefined} />
        <button type="button" className="pet-toggle" ref={toggleButton}
          aria-label={expanded ? '收起快捷面板' : '展开快捷面板'} aria-expanded={expanded}
          aria-controls={expanded ? 'pet-panel' : undefined} onClick={() => resizePanel(!expanded)} />
      </div>
      <div className="pet-grip" title="拖动这里可以移动刘看山">刘看山</div>
      {expanded && (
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
              <button className="pet-rest" type="button" disabled={companion.saving || state === 'thinking'}
                onClick={() => void companion.update({ resting: !settings.resting })}>
                {settings.resting ? '我休息好了' : '歇一会儿'}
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
      )}
    </main>
  )
}
