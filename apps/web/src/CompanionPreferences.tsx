import { useEffect, useRef, useState } from 'react'
import type { CompanionSettings } from './useCompanion'
import { Icon } from './Icon'
import './companion-settings.css'

type Props = {
  settings: CompanionSettings | null; loading: boolean; saving: boolean; error: string
  onUpdate: (patch: Partial<CompanionSettings>) => Promise<CompanionSettings | null>
  onRefresh: () => void
}

export function CompanionPreferences({ settings, loading, saving, error, onUpdate, onRefresh }: Props) {
  const [feedback, setFeedback] = useState('')
  const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => { alive.current = false } }, [])

  async function change(patch: Partial<CompanionSettings>) {
    setFeedback('')
    const result = await onUpdate(patch)
    if (alive.current) setFeedback(result ? '陪伴设置已保存。' : '暂未保存，请重试。')
  }

  return (
    <section className="companion-settings" aria-labelledby="companion-settings-title" aria-busy={saving}>
      <header className="companion-settings-heading"><span><Icon name="cup" size={24} /></span>
        <div><h2 id="companion-settings-title" tabIndex={-1}>陪伴设置</h2></div>
      </header>
      {loading && <p className="companion-settings-feedback" role="status">正在读取陪伴设置…</p>}
      {settings && <div className="companion-settings-list">
        <div className="companion-settings-row">
          <label htmlFor="greetings-enabled"><strong>在线问候</strong><span id="greetings-enabled-hint">每 24 小时最多问候一次。</span></label>
          <input type="checkbox" id="greetings-enabled" checked={settings.greetings_enabled} disabled={saving}
            aria-describedby="greetings-enabled-hint" onChange={event => void change({ greetings_enabled: event.target.checked })} />
        </div>
        <div className="companion-settings-row">
          <label htmlFor="do-not-disturb"><strong>免打扰</strong><span id="do-not-disturb-hint">开启后暂停问候和桌宠的自动动作。</span></label>
          <input type="checkbox" id="do-not-disturb" checked={settings.do_not_disturb} disabled={saving}
            aria-describedby="do-not-disturb-hint" onChange={event => void change({ do_not_disturb: event.target.checked })} />
        </div>
        <div className="companion-settings-row">
          <div><strong>{settings.resting ? '正在休息' : '陪伴中'}</strong><p>休息会暂停问候，直到你主动恢复。</p></div>
          <button type="button" className="companion-settings-rest" disabled={saving} onClick={() => void change({ resting: !settings.resting })}>
            {settings.resting ? '恢复陪伴' : '休息一下'}
          </button>
        </div>
      </div>}
      {saving && <p className="companion-settings-feedback" role="status">正在保存陪伴设置…</p>}
      {!saving && !error && feedback && <p className="companion-settings-feedback" role="status">{feedback}</p>}
      {error && <div className="companion-settings-feedback is-error" role="alert"><p>{error}</p><button type="button" disabled={saving || loading} onClick={() => { setFeedback(''); onRefresh() }}>重新读取</button></div>}
    </section>
  )
}
