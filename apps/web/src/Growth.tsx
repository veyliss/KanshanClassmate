import type { Completion, Home } from './api'
import { Icon } from './Icon'
import './reflection.css'

type Props = {
  home: Home
  onContinue?: (goalID: string, stepID: string) => void
  onCreateGoal?: () => void
}

const number = new Intl.NumberFormat('zh-CN')
const dayFormatter = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long', day: 'numeric', weekday: 'short' })
const timeFormatter = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

function formatDate(value: string, formatter: Intl.DateTimeFormat, fallback = '') {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? fallback : formatter.format(date)
}

export function Growth({ home, onContinue, onCreateGoal }: Props) {
  const completedStages = home.goals.reduce((total, goal) => total + goal.steps.filter(step => step.completed).length, 0)
  const currentGoal = home.goals.find(goal => goal.id === home.current_goal_id)
  const nextGoal = currentGoal?.steps.some(step => !step.completed)
    ? currentGoal
    : home.goals.find(goal => goal.steps.some(step => !step.completed))
  const nextStep = nextGoal?.steps.find(step => !step.completed)
  const days = new Map<string, Completion[]>()

  for (const record of home.recent_records) {
    const day = formatDate(record.completed_at, dayFormatter, '日期未知')
    const records = days.get(day)
    if (records) records.push(record)
    else days.set(day, [record])
  }

  return (
    <section className="growth-view" aria-label="学习成长记录">
      <dl className="growth-summary">
        <div>
          <dt><Icon name="sparkles" size={17} />累计经验</dt>
          <dd>{number.format(home.total_xp)} <small>XP</small></dd>
        </div>
        <div>
          <dt><Icon name="flag" size={17} />已完成阶段</dt>
          <dd>{number.format(completedStages)} <small>个</small></dd>
        </div>
        <div>
          <dt><Icon name="route" size={17} />学习目标</dt>
          <dd>{number.format(home.goals.length)} <small>个</small></dd>
        </div>
      </dl>

      <div className={'growth-columns' + (nextStep ? ' with-next' : '')}>
        <section className="growth-journal" aria-labelledby="growth-journal-title">
          <header className="reflection-heading">
            <h2 id="growth-journal-title">学习足迹</h2>
            {days.size > 0 && <span>最近 {home.recent_records.length} 条</span>}
          </header>
          {days.size ? (
            <ol className="growth-days">
              {Array.from(days, ([label, records]) => (
                <li key={label}>
                  <h3 className="growth-date"><time dateTime={records[0].completed_at}>{label}</time></h3>
                  <ol className="growth-records">
                    {records.map(record => {
                      const owner = home.goals.find(goal => goal.id === record.goal_id)
                      const stageIndex = owner?.steps.findIndex(step => step.id === record.step_id) ?? -1
                      const stage = owner?.steps[stageIndex]
                      return (
                        <li key={`${record.goal_id}-${record.step_id}`}>
                          <span className="growth-timeline-point"><Icon name="check" size={12} /></span>
                          <div className="growth-entry">
                            <p className="growth-entry-meta"><time dateTime={record.completed_at}>{formatDate(record.completed_at, timeFormatter)}</time>{stage && <span>完成第 {stageIndex + 1} 阶段</span>}</p>
                            <h4>{stage?.title || '已完成的学习阶段'}</h4>
                            {owner && <p className="growth-entry-goal">{owner.title}</p>}
                            {owner && stage && onContinue && <button className="reflection-link" type="button" aria-label={`回顾阶段：${stage.title}`} onClick={() => onContinue(owner.id, stage.id)}>回顾阶段<Icon name="arrowRight" size={14} /></button>}
                          </div>
                          <span className="growth-award">+{number.format(record.xp_awarded)} XP</span>
                        </li>
                      )
                    })}
                  </ol>
                </li>
              ))}
            </ol>
          ) : (
            <div className="reflection-empty">
              <span className="reflection-empty-mark"><Icon name="footprints" size={31} /></span>
              <h3>还没有完成记录</h3>
              <p>在学习空间完成第一个阶段，这里就会留下你的第一条足迹。</p>
              {!nextStep && onCreateGoal && <button className="primary" type="button" onClick={onCreateGoal}><Icon name="plus" size={16} />创建学习目标</button>}
            </div>
          )}
        </section>

        {nextGoal && nextStep && (
          <aside className="growth-next" aria-labelledby="growth-next-title">
            <div className="growth-next-head"><Icon name="flag" size={18} /><span>下一阶段</span><span className="growth-next-position">{nextGoal.steps.indexOf(nextStep) + 1} / {nextGoal.steps.length}</span></div>
            <h3 id="growth-next-title">{nextStep.title}</h3>
            <p>{nextGoal.title}</p>
            {onContinue && <button className="primary" type="button" onClick={() => onContinue(nextGoal.id, nextStep.id)}>继续学习<Icon name="arrowRight" size={16} /></button>}
          </aside>
        )}
      </div>
    </section>
  )
}
