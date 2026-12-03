import { useCallback, useEffect, useRef, useState } from 'react'
import { api, errorMessage, getSessionRevision, type ReviewTask } from './api'
import { Icon } from './Icon'
import { reviewStatusLabels } from './reviewTask'
import './reviews.css'

type Props = { onUnauthorized: (cause: unknown) => Promise<void>; onOpen: (task: ReviewTask) => void }

export function ReviewTasks({ onUnauthorized, onOpen }: Props) {
  const [tasks, setTasks] = useState<ReviewTask[] | null>(null)
  const [error, setError] = useState('')
  const request = useRef<AbortController | null>(null)
  const active = useRef(false)
  const refresh = useCallback(async () => {
    request.current?.abort()
    const controller = new AbortController(), session = getSessionRevision()
    request.current = controller
    const current = () => active.current && !controller.signal.aborted && session === getSessionRevision()
    setTasks(null); setError('')
    try {
      const data = await api<ReviewTask[]>('/review-tasks', { signal: controller.signal })
      if (current()) setTasks(data)
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setError(errorMessage(failure)) }
      }
    } finally {
      if (request.current === controller) request.current = null
    }
  }, [onUnauthorized])

  useEffect(() => {
    active.current = true
    void refresh()
    const onFocus = () => { void refresh() }
    window.addEventListener('focus', onFocus)
    return () => { active.current = false; request.current?.abort(); window.removeEventListener('focus', onFocus) }
  }, [refresh])

  const pending = tasks?.filter(task => task.status !== 'mastered') || []
  const mastered = tasks?.filter(task => task.status === 'mastered') || []
  function rows(items: ReviewTask[]) {
    return <ul className="review-tasks-list">{items.map(task => <li key={task.id}>
      <div><p className="review-task-focus">{task.focus}</p><p className="review-task-context">{task.goal_title}<span> / </span>{task.step_title}</p>
        <span className={`review-task-status status-${task.status}`}>{reviewStatusLabels[task.status]}</span>
      </div>
      <button type="button" className="review-task-open" data-review-id={task.id} onClick={() => onOpen(task)}>
        {task.status === 'mastered' ? '再次复习' : '开始复习'}<Icon name="arrowRight" size={14} />
      </button>
    </li>)}</ul>
  }

  return (
    <section className="review-tasks" aria-labelledby="review-tasks-title">
      <header className="review-tasks-heading"><div><h2 id="review-tasks-title">薄弱点复习</h2>{tasks && <span>{pending.length} 项待复习</span>}</div>
        <button type="button" className="text-button" aria-label="刷新复习清单" disabled={!tasks && !error} onClick={() => void refresh()}>刷新</button>
      </header>
      {!tasks && !error && <p className="review-tasks-loading" role="status">正在读取复习要点…</p>}
      {error && <div className="review-tasks-error" role="alert"><p>{error}</p><button type="button" onClick={() => void refresh()}>重新读取</button></div>}
      {tasks && <>
        {pending.length ? rows(pending) : <p className="review-tasks-empty">{mastered.length ? '这些要点都已掌握，也可以再次回顾。' : '还没有待复习的要点。学习时可以告诉看山哪里还没弄懂。'}</p>}
        {mastered.length > 0 && <details className="review-tasks-mastered"><summary>已掌握 {mastered.length} 项<Icon name="chevronDown" size={14} /></summary>{rows(mastered)}</details>}
      </>}
    </section>
  )
}
