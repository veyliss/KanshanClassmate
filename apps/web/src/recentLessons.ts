import type { Branch, Goal } from './api'

export type RecentLesson = { stepID: string; title: string; version: number | null; branchID?: string; stageTitle?: string }
export const recentLessonsKey = 'kanshan.recent-lessons'

export function studyStorageKey(userID: string, name: string) {
  return `kanshan.study.${encodeURIComponent(userID)}.${name}`
}

type RecentBranch = Pick<Branch, 'id' | 'title'>

function recentBranchKey(userID: string, conversationID: string, rootStepID: string) {
  return studyStorageKey(userID, `branch.${conversationID}.${rootStepID}`)
}

export function readRecentBranch(userID: string, conversationID: string, rootStepID: string): RecentBranch | null {
  try {
    const saved = JSON.parse(localStorage.getItem(recentBranchKey(userID, conversationID, rootStepID)) || 'null')
    if (typeof saved?.id === 'string' && saved.id.length > 0 && typeof saved.title === 'string') return saved
  } catch { /* The complete branch list is still available. */ }
  return null
}

export function saveRecentBranch(userID: string, conversationID: string, rootStepID: string, { id, title }: RecentBranch) {
  try {
    localStorage.setItem(recentBranchKey(userID, conversationID, rootStepID), JSON.stringify({ id, title }))
  } catch { /* Browsing branches does not require durable storage. */ }
}

function isRecentLesson(lesson: RecentLesson | null | undefined): lesson is RecentLesson {
  return typeof lesson?.stepID === 'string' && typeof lesson.title === 'string' &&
    (lesson.branchID === undefined || typeof lesson.branchID === 'string') &&
    (lesson.version === null || Number.isSafeInteger(lesson.version) && lesson.version > 0)
}

function readLegacyLessons(): Map<string, RecentLesson> {
  try {
    const entries = JSON.parse(sessionStorage.getItem(recentLessonsKey) || '[]')
    if (Array.isArray(entries)) {
      return new Map(entries.filter(entry => Array.isArray(entry) && typeof entry[0] === 'string' && isRecentLesson(entry[1])))
    }
  } catch { /* Fall back to the default stage when storage is unavailable. */ }
  return new Map()
}

export function readRecentLessons(userID: string, goals: readonly Goal[]): Map<string, RecentLesson> {
  const legacy = readLegacyLessons()
  const lessons = new Map<string, RecentLesson>()
  for (const goal of goals) {
    const key = studyStorageKey(userID, `lesson.${goal.conversation_id}`)
    let saved = legacy.get(goal.conversation_id)
    try {
      const stored = JSON.parse(localStorage.getItem(key) || 'null')
      if (isRecentLesson(stored)) saved = stored
      else if (saved) localStorage.setItem(key, JSON.stringify(saved))
    } catch { /* Use the previous tab data when durable storage is unavailable. */ }
    if (saved) lessons.set(goal.conversation_id, saved)
  }
  return lessons
}

export function readRecentGoal(userID: string, goals: readonly Goal[]) {
  try {
    const saved = localStorage.getItem(studyStorageKey(userID, 'goal'))
    return goals.some(goal => goal.id === saved) ? saved : null
  } catch { return null }
}

export function saveRecentLesson(userID: string, goal: Goal, lesson: RecentLesson) {
  try {
    localStorage.setItem(studyStorageKey(userID, `lesson.${goal.conversation_id}`), JSON.stringify(lesson))
    localStorage.setItem(studyStorageKey(userID, 'goal'), goal.id)
  } catch { /* The workspace can still remember lessons in memory. */ }
}

export function recentLessonFor(goal: Goal, recentLessons: ReadonlyMap<string, RecentLesson>) {
  const lesson = recentLessons.get(goal.conversation_id)
  if (!lesson) return null
  if (lesson.branchID) return lesson
  if (lesson.version !== null) return lesson.version <= goal.path_version ? lesson : null
  const step = goal.steps.find(item => item.id === lesson.stepID)
  return step ? { ...lesson, title: step.title } : null
}
