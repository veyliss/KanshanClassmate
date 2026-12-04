import { useCallback, useEffect, useRef, useState } from 'react'
import { api, APIError, errorMessage, getSessionRevision, type ReviewStatus, type ReviewTask } from './api'
import { Icon } from './Icon'
import { reviewMatchesStage, reviewStatusLabels } from './reviewTask'
import './reviews.css'

type Props = {
  taskID: string; goalID: string; stepID: string
  onUnauthorized: (cause: unknown) => Promise<void>
  onQuestion: (feedbackID?: string) => boolean; onExit: () => void
  onResultOrigin: (id: string) => void
}

export function LearningReview({ taskID, goalID, stepID, onUnauthorized, onQuestion, onExit, onResultOrigin }: Props) {
  const [task, setTask] = useState<ReviewTask | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [feedback, setFeedback] = useState('')
  const active = useRef(false)
  const read = useRef<AbortController | null>(null)
  const write = useRef<AbortController | null>(null)
  const resultMessageID = task?.result_message_id

  const refresh = useCallback(async () => {
    read.current?.abort()
    const controller = new AbortController(), session = getSessionRevision()
    read.current = controller
    const current = () => active.current && !controller.signal.aborted && session === getSessionRevision()
    setTask(null); setLoading(true); setError('')
    try {
      const value = await api<ReviewTask>(`/review-tasks/${encodeURIComponent(taskID)}`, { signal: controller.signal })
      if (current()) {
        if (value.id === taskID && reviewMatchesStage(value, goalID, stepID)) setTask(value)
        else setError('这条复习任务与当前阶段不一致，请从首页重新打开。')
      }
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setError(errorMessage(failure)) }
      }
    } finally {
      if (current()) setLoading(false)
      if (read.current === controller) read.current = null
    }
  }, [taskID, goalID, stepID, onUnauthorized])

  useEffect(() => {
    active.current = true
    void refresh()
    return () => { active.current = false; read.current?.abort(); write.current?.abort() }
  }, [refresh])

  async function record(status: Exclude<ReviewStatus, 'pending'>) {
    if (!task || write.current || loading) return
    const controller = new AbortController(), session = getSessionRevision()
    write.current = controller
    const current = () => active.current && !controller.signal.aborted && session === getSessionRevision()
    setSaving(true); setFeedback(''); setError('')
    try {
      const value = await api<ReviewTask>(`/review-tasks/${encodeURIComponent(taskID)}/result`, {
        method: 'PUT', signal: controller.signal, body: JSON.stringify({ status, revision: task.revision }),
      })
      if (current()) {
        if (value.id !== taskID || !reviewMatchesStage(value, goalID, stepID)) {
          setTask(null); setError('返回的复习任务与当前阶段不一致，请重新读取。')
        } else {
          setTask(value)
          setFeedback(`已记为${reviewStatusLabels[value.status]}。`)
        }
      }
    } catch (cause) {
      if (current()) {
        if (cause instanceof APIError && cause.status === 409) {
          setFeedback('复习要点已更新，请以最新内容重新确认自评。')
          await refresh()
        } else {
          try { await onUnauthorized(cause) } catch (failure) { if (current()) setError(`自评保存失败。${errorMessage(failure)}`) }
        }
      }
    } finally {
      if (write.current === controller) write.current = null
      if (current()) setSaving(false)
    }
  }

  return (
    <section className="learning-review" aria-labelledby="learning-review-title" tabIndex={0}>
      <div className="learning-review-heading"><h2 id="learning-review-title">本次复习</h2>
        {task && <span className={`review-task-status status-${task.status}`}>{reviewStatusLabels[task.status]}</span>}
        <button type="button" className="learning-review-exit" aria-label="退出复习" title="退出复习" onClick={onExit}><Icon name="x" size={15} /></button>
      </div>
      {loading && <p className="learning-review-loading" role="status">正在读取复习要点…</p>}
      {task && <>
        <p className="learning-review-focus">{task.focus}</p>
        <div className="learning-review-actions">
          <button type="button" className="learning-review-question" onClick={() => setFeedback(onQuestion(task.result_message_id)
            ? '问题已填入输入框，可以修改后发送。' : '输入框内容较长，请先整理草稿后再添加问题。')}>请看山出题</button>
          {resultMessageID && <button type="button" className="learning-note-link" onClick={() => onResultOrigin(resultMessageID)}>
            回看结果对话
          </button>}
          <div role="group" aria-label="记录复习自评">
            <button type="button" className="learning-review-practice" disabled={saving || loading} aria-pressed={task.status === 'needs_practice'} onClick={() => void record('needs_practice')}>还需练习</button>
            <button type="button" className="learning-review-mastered" disabled={saving || loading} aria-pressed={task.status === 'mastered'} onClick={() => void record('mastered')}>已掌握</button>
          </div>
          <span className="learning-review-hint">单独记录复习结果</span>
        </div>
      </>}
      {saving && <p className="learning-review-feedback" role="status">正在保存自评…</p>}
      {error && <div className="learning-review-error" role="alert"><p>{error}</p>{!task && !loading && <button type="button" onClick={() => void refresh()}>重新读取</button>}</div>}
      {feedback && <p className="learning-review-feedback" role="status">{feedback}</p>}
    </section>
  )
}
