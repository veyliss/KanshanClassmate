import type { Completion, Home } from './api'
import './reflection.css'

type Props = {
  home: Home
  onContinue?: (goalID: string, stepID: string) => void
}

const number = new Intl.NumberFormat('zh-CN')

function dateLabel(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '日期未知'
  return date.toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric', weekday: 'short' })
}

function timeLabel(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
}

export function Growth({ home, onContinue }: Props) {
  const completedStages = home.goals.reduce((total, goal) => total + goal.steps.filter(step => step.completed).length, 0)
  const currentGoal = home.goals.find(goal => goal.id === home.current_goal_id)
  const nextGoal = currentGoal?.steps.some(step => !step.completed)
    ? currentGoal
    : home.goals.find(goal => goal.steps.some(step => !step.completed))
  const nextStep = nextGoal?.steps.find(step => !step.completed)
  const days = new Map<string, Completion[]>()

  for (const record of home.recent_records) {
    const label = dateLabel(record.completed_at)
    const records = days.get(label)
    if (records) records.push(record)
    else days.set(label, [record])
  }

  return (
    <section className="growth-view" aria-labelledby="growth-view-title">
      <header className="growth-view-summary">
        <div>
          <h2 id="growth-view-title">累计经验</h2>
          <p className="growth-view-xp">{number.format(home.total_xp)}<span>XP</span></p>
        </div>
        <p className="growth-view-completed">已完成 <strong>{number.format(completedStages)}</strong> 个学习阶段<span>每次确认完成，都会记录在这里。</span></p>
      </header>

      {nextGoal && nextStep && (
        <section className="growth-view-next" aria-labelledby="growth-view-next-title">
          <div>
            <p className="growth-view-label">下一阶段 · 第 {nextGoal.steps.indexOf(nextStep) + 1} 阶段</p>
            <h3 id="growth-view-next-title">{nextStep.title}</h3>
            <p className="growth-view-next-goal">{nextGoal.title}</p>
          </div>
          {onContinue && <button type="button" onClick={() => onContinue(nextGoal.id, nextStep.id)}>继续学习 <span aria-hidden="true">↗</span></button>}
        </section>
      )}

      <div className="growth-view-record-heading">
        <h3>阶段完成记录</h3>
        <span>最多 20 条</span>
      </div>
      {home.recent_records.length ? (
        <ol className="growth-view-days">
          {Array.from(days, ([label, records]) => (
            <li className="growth-view-day" key={label}>
              <h4 className="growth-view-date"><time dateTime={records[0].completed_at}>{label}</time></h4>
              <ol className="growth-view-records">
                {records.map(record => {
                  const owner = home.goals.find(goal => goal.id === record.goal_id)
                  const stepIndex = owner?.steps.findIndex(step => step.id === record.step_id) ?? -1
                  const step = stepIndex >= 0 ? owner?.steps[stepIndex] : undefined
                  return (
                    <li key={`${record.goal_id}-${record.step_id}`}>
                      <div className="growth-view-record-content">
                        <p className="growth-view-record-meta"><time dateTime={record.completed_at}>{timeLabel(record.completed_at)}</time>{stepIndex >= 0 && <span>第 {stepIndex + 1} 阶段</span>}</p>
                        <h4>{step?.title || '已完成的学习阶段'}</h4>
                        {owner && <p className="growth-view-record-goal">{owner.title}</p>}
                      </div>
                      <span className="growth-view-award">+{number.format(record.xp_awarded)} <small>XP</small></span>
                    </li>
                  )
                })}
              </ol>
            </li>
          ))}
        </ol>
      ) : (
        <div className="growth-view-empty">
          <h4>还没有完成记录</h4>
          <p>{home.goals.length ? '学懂一个阶段后，在学习空间确认完成，就能在这里回看进步。' : '先在今日学习创建一个目标。完成第一个学习阶段后，经验和足迹会出现在这里。'}</p>
        </div>
      )}
      {home.recent_records.length > 0 && <p className="growth-view-footnote">这里展示最近的阶段完成记录，累计经验包含全部记录。</p>}
    </section>
  )
}
