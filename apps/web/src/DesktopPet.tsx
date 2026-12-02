import { useEffect, useState } from 'react'
import { api, APIError, ensureSession, errorMessage } from './api'
import type { CompanionState, Home } from './api'
import { Companion } from './Companion'
import './pet.css'

declare global {
  interface Window {
    kanshanDesktop?: {
      expandPet(expanded: boolean): void
      openWorkspace(): void
      openQuestion(): void
      closePet(): void
      onQuestionRequested(callback: () => void): () => void
    }
  }
}

const states = new Set<CompanionState>(['idle', 'thinking', 'happy', 'curious', 'encouraging', 'sleepy'])

async function loadHome() {
  await ensureSession()
  try { return await api<Home>('/home') } catch (error) {
    if (!(error instanceof APIError && error.status === 401)) throw error
    await ensureSession(true)
    return api<Home>('/home')
  }
}

export function DesktopPet() {
  const [expanded, setExpanded] = useState(false)
  const [state, setState] = useState<CompanionState>('idle')
  const [home, setHome] = useState<Home | null>(null)
  const [error, setError] = useState('')
  const desktop = window.kanshanDesktop

  useEffect(() => {
    document.documentElement.classList.add('pet-window')
    const channel = new BroadcastChannel('kanshan-companion')
    channel.onmessage = event => {
      if (states.has(event.data)) setState(event.data)
    }
    // The native window keeps its size when its renderer reloads.
    desktop?.expandPet(false)
    return () => {
      document.documentElement.classList.remove('pet-window')
      channel.close()
    }
  }, [desktop])

  useEffect(() => {
    if (!expanded) return
    let current = true
    function refresh() {
      void loadHome().then(value => {
        if (current) { setHome(value); setError('') }
      }).catch(cause => { if (current) setError(errorMessage(cause)) })
    }
    refresh()
    window.addEventListener('focus', refresh)
    return () => { current = false; window.removeEventListener('focus', refresh) }
  }, [expanded])

  function toggle() {
    desktop?.expandPet(!expanded)
    setExpanded(!expanded)
  }
  function open(question: boolean) {
    if (!desktop) { window.location.assign(question ? '/?tab=learn' : '/'); return }
    if (question) desktop.openQuestion()
    else desktop.openWorkspace()
    desktop.expandPet(false)
    setExpanded(false)
  }

  const goal = home?.goals.find(item => item.id === home.current_goal_id)
  const step = goal?.steps.find(item => item.id === home?.current_step_id)

  return <main className={expanded ? 'desk-pet is-open' : 'desk-pet'}>
    <div className="pet-figure">
      <Companion state={state} />
      <button className="pet-toggle" type="button" aria-label={expanded ? '收起快捷面板' : '展开快捷面板'}
        aria-expanded={expanded} aria-controls="pet-panel" onClick={toggle} />
    </div>
    <div className="pet-grip" title="拖动这里可以移动刘看山">刘看山</div>
    {expanded && <section className="pet-panel" id="pet-panel" aria-label="学习快捷面板">
      <div className="pet-task" role="status">
        <strong>{error ? '学习进度暂不可用' : goal?.title ?? (home ? '还没有学习目标' : '正在读取学习进度…')}</strong>
        <span>{error || (goal ? step?.title ?? '所有阶段已完成' : '打开学习空间，开始今天的学习。')}</span>
      </div>
      <button type="button" className="pet-open" onClick={() => open(false)}>打开学习空间</button>
      {goal && <button type="button" onClick={() => open(true)}>快速提问</button>}
      {desktop && <button type="button" className="pet-close" onClick={() => desktop.closePet()}>关闭桌宠</button>}
    </section>}
  </main>
}
