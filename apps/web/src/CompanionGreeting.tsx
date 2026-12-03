import { Icon } from './Icon'
import type { OnlineGreeting } from './useCompanion'
import './companion-settings.css'

type Props = { greeting: OnlineGreeting; onDismiss: () => void; onSettings: () => void; onContinue: (goalID: string, stepID: string) => void }

export function CompanionGreeting({ greeting, onDismiss, onSettings, onContinue }: Props) {
  return (
    <section className="companion-greeting" aria-label="看山的问候">
      <div className="companion-greeting-message"><Icon name="chat" size={18} /><p aria-live="polite">{greeting.message}</p></div>
      <div className="companion-greeting-actions">
        {greeting.goal_id && greeting.step_id && <button type="button" className="companion-greeting-continue" onClick={() => onContinue(greeting.goal_id!, greeting.step_id!)}>接着学<Icon name="arrowRight" size={14} /></button>}
        <button type="button" className="companion-greeting-settings" onClick={onSettings}>陪伴设置</button>
      </div>
      <button type="button" className="companion-greeting-dismiss" aria-label="关闭这条问候" onClick={onDismiss}><Icon name="x" size={15} /></button>
    </section>
  )
}
