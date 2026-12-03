import { useEffect, useRef } from 'react'
import portrait from '../../../assets/liu-kanshan/animations/idle-still.png'
import { Companion, CompanionImage } from './Companion'
import { MascotMark } from './MascotMark'
import { Icon, type IconName } from './Icon'
import type { CompanionState } from './api'

export type View = 'home' | 'roadmap' | 'learn' | 'explore' | 'zhida' | 'growth' | 'settings' | 'companion'

export const navigation: { id: View; name: string; short: string; icon: IconName }[] = [
  { id: 'home', name: '今日学习', short: '今日', icon: 'home' },
  { id: 'roadmap', name: '学习路径', short: '路径', icon: 'route' },
  { id: 'learn', name: '学习空间', short: '学习', icon: 'book' },
  { id: 'explore', name: '探索', short: '探索', icon: 'compass' },
  { id: 'growth', name: '成长记录', short: '成长', icon: 'growth' },
  { id: 'settings', name: '记忆管理', short: '记忆', icon: 'memory' },
]

export function viewFromURL(): View {
  const tab = new URLSearchParams(location.search).get('tab')
  return tab === 'companion' || tab === 'zhida' ? tab : navigation.find(item => item.id === tab)?.id || 'home'
}

type NavProps = { view: View; onSelect: (next: View) => void }

function NavigationLinks({ view, onSelect }: NavProps) {
  const active = view === 'zhida' ? 'explore' : view
  return <nav aria-label="学习导航">
      {[navigation.slice(0, 4), navigation.slice(4)].map((group, index) => (
        <div className="nav-group" key={group[0].id}>
          <span className="nav-label">{index === 0 ? '学习工作区' : '我的记录'}</span>
          {group.map(item => <button type="button" key={item.id} aria-label={item.name} title={item.name}
            aria-current={active === item.id ? 'page' : undefined} onClick={() => onSelect(item.id)}>
            <Icon name={item.icon} size={19} />
            <span className="nav-name">{item.name}</span><span className="nav-short">{item.short}</span>
          </button>)}
        </div>
      ))}
    </nav>
}

export function Sidebar({ view, navigate, state, openPartner }: {
  view: View
  navigate: (view: View) => void
  state: CompanionState
  openPartner: () => void
}) {
  const stateLabel = state === 'thinking' ? '正在思考' : state === 'sleepy' ? '休息中' : '陪你学习中'
  return <aside className="sidebar">
    <a className="brand" aria-label="看山同学，返回今日学习" title="返回今日学习" href="?tab=home" onClick={event => { event.preventDefault(); navigate('home') }}>
      <MascotMark /><span className="brand-copy">看山同学<small>个人学习手记</small></span>
    </a>
    <NavigationLinks view={view} onSelect={next => { if (next !== view) navigate(next) }} />
    <button type="button" className="partner-card" aria-label="打开刘看山陪伴面板" aria-haspopup="dialog" onClick={openPartner}>
      <span className="partner-label"><i />学习伙伴</span>
      <CompanionImage state={state} />
      <span className="partner-card-base"><span><strong>刘看山</strong><small>{stateLabel}</small></span><Icon name="chevronRight" size={16} /></span>
    </button>
  </aside>
}

export function MobilePartnerButton({ openPartner }: { openPartner: () => void }) {
  return <button type="button" className="mobile-partner" aria-label="打开刘看山陪伴面板"
    aria-haspopup="dialog" onClick={openPartner}><img src={portrait} alt="" /></button>
}

export function PartnerDialog({ state, hasGoal, busy, restBusy = false, onClose, onHelp, onRest, onSettings }: {
  state: CompanionState
  hasGoal: boolean
  busy: boolean
  restBusy?: boolean
  onClose: () => void
  onHelp: () => void
  onRest: () => void
  onSettings: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const element = dialog.current
    element?.showModal()
    return () => element?.close()
  }, [])
  function dismiss(afterClose?: () => void) {
    const element = dialog.current
    if (!element || element.dataset.leaving) return
    element.dataset.leaving = 'true'
    const transitions = element.getAnimations().map(animation => animation.finished)
    void Promise.allSettled(transitions).then(() => {
      if (!element.isConnected) return
      // Closing while mounted lets the browser return focus to the original control.
      element.close()
      onClose()
      afterClose?.()
    })
  }

  return <dialog className="partner-dialog" ref={dialog} aria-labelledby="partner-title"
    onCancel={event => { event.preventDefault(); dismiss() }}
    onClick={event => { if (event.target === dialog.current) dismiss() }}>
    <section>
      <header><div><h2 id="partner-title">刘看山</h2><p>看山同学的吉祥物</p></div>
        <button autoFocus onClick={() => dismiss()} aria-label="关闭陪伴面板"><Icon name="x" size={18} /></button>
      </header>
      <Companion state={state} />
      {hasGoal ? <div className="partner-actions">
        <button className="primary" disabled={busy} onClick={() => dismiss(onHelp)}><Icon name="chat" size={17} />我有点卡住了</button>
        <button disabled={busy || restBusy} onClick={() => dismiss(onRest)}><Icon name="cup" size={17} />{state === 'sleepy' ? '我休息好了' : '先歇一会儿'}</button>
      </div> : <p className="partner-instruction">先在「今日学习」写下目标，我就能陪你从第一步学起。</p>}
      <button type="button" className="partner-settings" onClick={() => dismiss(onSettings)}>陪伴设置</button>
    </section>
  </dialog>
}
