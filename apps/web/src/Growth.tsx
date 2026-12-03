import { useEffect, useState } from 'react'
import { api, errorMessage, getSessionRevision, type Completion, type Home, type LearningSummary } from './api'
import { browserTimezone, dateInTimezone, isSummaryDate, shiftSummaryDate, summaryDateFromURL, summaryDateURL } from './summaryDate'
import { Icon } from './Icon'
import './reflection.css'

type Props = {
  home: Home
  onContinue?: (goalID: string, stepID: string) => void
  onCreateGoal?: () => void
  onUnauthorized: (cause: unknown) => Promise<void>
}

const number = new Intl.NumberFormat('zh-CN')
const dayFormatter = new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long', day: 'numeric', weekday: 'short' })
const calendarFormatter = new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric', weekday: 'long', timeZone: 'UTC' })
const timeFormatter = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

function formatDate(value: string, formatter: Intl.DateTimeFormat, fallback = '') {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? fallback : formatter.format(date)
}

function currentDay() {
  const timezone = browserTimezone()
  return { timezone, today: dateInTimezone(new Date(), timezone) }
}

function timezoneName(timezone: string) {
  try {
    return new Intl.DateTimeFormat('zh-CN', { timeZone: timezone, timeZoneName: 'longGeneric' }).formatToParts(new Date())
      .find(part => part.type === 'timeZoneName')?.value || timezone
  } catch { return timezone }
}

export function Growth({ home, onContinue, onCreateGoal, onUnauthorized }: Props) {
  const [clock, setClock] = useState(currentDay)
  const [selectedDate, setSelectedDate] = useState(() => summaryDateFromURL(location.search))
  const [result, setResult] = useState<LearningSummary | null>(null)
  const [failure, setFailure] = useState<{ date: string; timezone: string; text: string } | null>(null)
  const [attempt, setAttempt] = useState(0)
  const date = selectedDate || clock.today
  const today = date === clock.today
  const summary = result?.date === date && result.timezone === clock.timezone ? result : null
  const error = failure?.date === date && failure.timezone === clock.timezone ? failure.text : ''
  const completedStages = home.goals.reduce((total, goal) => total + goal.steps.filter(step => step.completed).length, 0)
  const localTime = new Intl.DateTimeFormat('zh-CN', { timeZone: clock.timezone, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

  useEffect(() => {
    function restoreDate() {
      setSelectedDate(summaryDateFromURL(location.search))
      const url = new URL(location.href)
      if (url.searchParams.has('date') && !summaryDateFromURL(url.search)) {
        url.searchParams.delete('date')
        history.replaceState(history.state, '', url)
      }
    }
    function refreshClock() {
      const next = currentDay()
      setClock(previous => previous.today === next.today && previous.timezone === next.timezone ? previous : next)
    }
    restoreDate()
    window.addEventListener('popstate', restoreDate)
    window.addEventListener('focus', refreshClock)
    const timer = setInterval(refreshClock, 60000)
    return () => {
      window.removeEventListener('popstate', restoreDate)
      window.removeEventListener('focus', refreshClock)
      clearInterval(timer)
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController(), session = getSessionRevision()
    const current = () => !controller.signal.aborted && session === getSessionRevision()
    setResult(null); setFailure(null)
    const query = new URLSearchParams({ date, timezone: clock.timezone })
    api<LearningSummary>(`/learning-summary?${query}`, { signal: controller.signal })
      .then(data => { if (current()) setResult(data) })
      .catch(async cause => {
        if (current()) {
          try { await onUnauthorized(cause) } catch (cause) {
            if (current()) setFailure({ date, timezone: clock.timezone, text: errorMessage(cause) })
          }
        }
      })
    return () => controller.abort()
  }, [date, clock.timezone, home, attempt, onUnauthorized])

  function selectDate(value: string) {
    if (!isSummaryDate(value)) return
    const url = summaryDateURL(location.href, value, clock.today)
    if (url.href !== location.href) history.pushState(history.state, '', url)
    setSelectedDate(value === clock.today ? null : value)
  }

  return (
    <section className="growth-view" aria-label="学习成长记录">
      <dl className="growth-summary">
        <div><dt><Icon name="sparkles" size={17} />累计经验</dt><dd>{number.format(home.total_xp)} <small>XP</small></dd></div>
        <div><dt><Icon name="flag" size={17} />已完成阶段</dt><dd>{number.format(completedStages)} <small>个</small></dd></div>
        <div><dt><Icon name="route" size={17} />学习目标</dt><dd>{number.format(home.goals.length)} <small>个</small></dd></div>
      </dl>

      <section className="daily-summary" aria-labelledby="daily-summary-title">
        <header className="reflection-heading daily-summary-heading">
          <h2 id="daily-summary-title">每日学习</h2>
          <div className="daily-summary-date-controls">
            <button type="button" aria-label="前一天" title="前一天" disabled={date === '0001-01-01'} onClick={() => selectDate(shiftSummaryDate(date, -1))}><Icon name="chevronRight" size={17} /></button>
            <label htmlFor="learning-summary-date" className="visually-hidden">查看学习日期</label>
            <input id="learning-summary-date" type="date" min="0001-01-01" value={date} onChange={event => selectDate(event.target.value)} />
            {!today && <button type="button" className="daily-summary-today" onClick={() => selectDate(clock.today)}>回到今天</button>}
          </div>
        </header>
        <p className="daily-summary-date-label"><time dateTime={date}>{formatDate(`${date}T12:00:00Z`, calendarFormatter)}</time><span>{today ? '今天' : '当日记录'}</span></p>
        <p className="daily-summary-timezone" title={clock.timezone}>按{timezoneName(clock.timezone)}统计</p>
        {!summary && !error && <p className="daily-summary-status" role="status">正在读取这一天的学习记录…</p>}
        {error && <div className="daily-summary-error" role="alert"><p>{error}</p><button type="button" className="daily-summary-retry" onClick={() => setAttempt(value => value + 1)}>重新读取</button></div>}
        {summary && <>
          <dl className="daily-summary-metrics">
            <div><dt>当日经验</dt><dd>+{number.format(summary.total_xp)} <small>XP</small></dd></div>
            <div><dt>完成阶段</dt><dd>{number.format(summary.completed_count)} <small>个</small></dd></div>
          </dl>
          <div className={'growth-columns' + (summary.next_task ? ' with-next' : '')}>
            <div>
              {summary.records.length ? <ol className="growth-records daily-summary-records">
                {summary.records.map(record => <li key={`${record.goal_id}-${record.step_id}`}>
                  <span className="growth-timeline-point"><Icon name="check" size={12} /></span>
                  <div className="growth-entry">
                    <p className="growth-entry-meta"><time dateTime={record.completed_at}>{formatDate(record.completed_at, localTime)}</time><span>完成阶段</span></p>
                    <h4>{record.step_title}</h4><p className="growth-entry-goal">{record.goal_title}</p>
                    {onContinue && <button className="reflection-link" type="button" aria-label={`回顾阶段：${record.step_title}`} onClick={() => onContinue(record.goal_id, record.step_id)}>回顾阶段<Icon name="arrowRight" size={14} /></button>}
                  </div>
                  <span className="growth-award">+{number.format(record.xp_awarded)} XP</span>
                </li>)}
              </ol> : <div className="daily-summary-empty">
                <h3>{today ? '今天还没有完成阶段' : '这一天没有完成记录'}</h3>
                <p>{today ? '完成一个阶段后，当天的学习记录会出现在这里。' : '可以选择其他日期，或回到今天继续学习。'}</p>
              </div>}
            </div>
            {summary.next_task && <aside className="growth-next" aria-labelledby="growth-next-title">
              <div className="growth-next-head"><Icon name="flag" size={18} /><span>接着当前进度</span><span className="growth-next-position">{summary.next_task.step_position} / {summary.next_task.step_count}</span></div>
              <h3 id="growth-next-title">{summary.next_task.step_title}</h3><p>{summary.next_task.goal_title}</p>
              {onContinue && <button className="primary daily-summary-continue" type="button" onClick={() => onContinue(summary.next_task!.goal_id, summary.next_task!.step_id)}>继续学习<Icon name="arrowRight" size={16} /></button>}
            </aside>}
          </div>
          {!home.goals.length && !summary.next_task && onCreateGoal && <button className="reflection-link daily-summary-create" type="button" onClick={onCreateGoal}>创建学习目标<Icon name="arrowRight" size={15} /></button>}
        </>}
      </section>
      {!!home.recent_records.length && <RecentFootprints home={home} onContinue={onContinue} />}
    </section>
  )
}

function RecentFootprints({ home, onContinue }: Pick<Props, 'home' | 'onContinue'>) {
  const days = new Map<string, Completion[]>()

  for (const record of home.recent_records) {
    const day = formatDate(record.completed_at, dayFormatter, '日期未知')
    const records = days.get(day)
    if (records) records.push(record)
    else days.set(day, [record])
  }

  return (
    <details className="growth-recent">
      <summary><h2>最近学习足迹</h2><span>最近 {home.recent_records.length} 条<Icon name="chevronDown" size={15} /></span></summary>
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
      ) : null}
    </details>
  )
}
