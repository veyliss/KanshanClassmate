import { useEffect, useState } from 'react'
import { getSessionRevision, readSessionResource, subscribeSessionReset, type ReviewTask } from './api'
import type { DesktopLearningRequest } from './desktopLearning'
import { Icon } from './Icon'

export function PetStudyTools({ focusLabel, onFocus, onLearn }: {
  focusLabel: string
  onFocus: () => void
  onLearn?: (request: DesktopLearningRequest) => void
}) {
  const [reviews, setReviews] = useState<{ tasks: ReviewTask[]; userID: string; session: number }>()
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  const canOpenReview = !!onLearn

  useEffect(() => {
    if (!canOpenReview) return
    const request = new AbortController()
    let settled = false
    const unsubscribe = subscribeSessionReset(() => {
      setReviews(undefined)
      if (settled) setRetry(value => value + 1)
    })
    setFailed(false)
    setReviews(undefined)
    void readSessionResource<ReviewTask[]>('/review-tasks', request.signal).then(({ data, userID, session }) => {
      if (!request.signal.aborted && session === getSessionRevision()) {
        setReviews({ tasks: data.filter(task => task.status !== 'mastered'), userID, session })
      }
    }).catch(() => { if (!request.signal.aborted) setFailed(true) }).finally(() => { settled = true })
    return () => { unsubscribe(); request.abort() }
  }, [canOpenReview, retry])

  const next = reviews?.tasks[0]

  return <div className="pet-study-tools" role="group" aria-label="学习快捷入口">
    <button type="button" onClick={onFocus}>
      <Icon name="clock" size={15} /><span>陪学计时</span><small>{focusLabel}</small>
    </button>
    {canOpenReview && (failed ? <button type="button" onClick={() => setRetry(value => value + 1)}>
      <Icon name="layers" size={15} /><span>重试读取待复习</span>
    </button> : <button type="button" disabled={!next} title={next?.focus} onClick={() => {
      if (next && reviews?.session === getSessionRevision()) {
        onLearn?.({ kind: 'review', userID: reviews.userID, goalID: next.goal_id, stepID: next.step_id, reviewID: next.id })
      }
    }}>
      <Icon name="layers" size={15} /><span>待复习</span><small>{reviews ? `${reviews.tasks.length} 项` : '读取中…'}</small>
    </button>)}
  </div>
}
