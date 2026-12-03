import type { ReviewTask } from './api'

export const reviewStatusLabels = { pending: '待复习', needs_practice: '还需练习', mastered: '已掌握' } as const

// Keep the preset neutral: copying a difficulty statement here could create another learning memory.
export const reviewQuestion = '请围绕当前阶段的复习要点，问我一道理解检查题，先不要公布答案，等我回答。'

export function draftWithReviewQuestion(draft: string): string | undefined {
  if (draft.endsWith(reviewQuestion)) return draft
  const value = draft ? `${draft}\n${reviewQuestion}` : reviewQuestion
  return value.length <= 8000 ? value : undefined
}

export function reviewMatchesStage(task: ReviewTask, goalID: string, stepID: string) {
  return task.goal_id === goalID && task.step_id === stepID
}

export function restoredReviewID(state: unknown, view: string): string | null {
  if (view !== 'learn' || !state || typeof state !== 'object' || !('kanshan' in state)) return null
  const selection = state.kanshan as Record<string, unknown>
  if (!selection || typeof selection !== 'object') return null
  for (const key of ['goalID', 'stepID', 'reviewID']) {
    if (typeof selection[key] !== 'string' || !selection[key]) return null
  }
  return (selection as { reviewID: string }).reviewID
}
