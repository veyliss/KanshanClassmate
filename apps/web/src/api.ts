export type CompanionState = 'idle' | 'happy' | 'thinking' | 'encouraging' | 'sleepy' | 'curious'
export type Step = { id: string; title: string; description: string; completed: boolean; branch_count?: number }
export type StageDraft = { title: string; description: string }
export type Goal = { id: string; title: string; status: string; conversation_id: string; path_version: number; steps: Step[]; pending_milestones?: StageDraft[] }
export type PathVersion = { version: number; reason: string; feedback: string; created_at: string; steps: Step[] }
export type PathAdjustment = {
  id: string; base_version: number; feedback: string; reason: string; kept_steps: Step[]
  replacement_steps: StageDraft[]; mode?: 'adjust' | 'extend'
}
export type Branch = { id: string; parent_id: string; title: string; source_id?: string; branch_count: number }
export type BranchLocation = Branch & { ancestors: { id: string; title: string; source_id?: string }[] }
export type BranchInput = { question: string } | { source_id: string }
export type Completion = { goal_id: string; step_id: string; xp_awarded: number; completed_at: string }
export type Home = { goals: Goal[]; current_goal_id: string | null; current_step_id: string | null; total_xp: number; recent_records: Completion[] }
export type Source = { id: string; title: string; excerpt: string; url: string; provider: 'zhihu'; knowledge_base?: string }
export type ZhihuQuestion = { id: string; title: string; url: string }
export type ZhihuAnswer = { id: string; excerpt: string; url: string }
export type ZhihuAnswerPage = { answers: ZhihuAnswer[]; next_offset: number | null }
export type ReplyInput = { content: string; step_id?: string; reply_to_id?: string; conclusion_id?: string; excerpt_id?: string; evidence_for_id?: string }
export type Message = ReplyInput & { id: string; request_id: string; role: 'user' | 'assistant'; status: 'streaming' | 'completed' | 'failed'; companion_state?: CompanionState; sources: Source[]; source_status?: 'unavailable'; created_at: string; is_branch?: boolean; conclusion_status?: ConclusionDetails['status']; learning_result?: LearningResult }
export type Memory = { id: string; kind: 'preference' | 'learning'; content: string; updated_at: string }
export type KnowledgeCardSummary = { id: string; message_id: string; goal_id: string; step_id?: string; title: string; excerpt: string; created_at: string }
export type KnowledgeCard = KnowledgeCardSummary & { content: string; sources: Source[] }
export type NoteEdit = { content: string; revision: number }
export type NoteOrigin = { kind: 'message' | 'card' | 'branch'; title: string; node_id?: string; root_id?: string; message_id?: string; message_node_id?: string; card_id?: string; excerpt_id?: string }
export type NoteCitation = { number: number; source: Source }
export type ConclusionDetails = { status: 'resolved' | 'pending'; next_step: string }
export type ConclusionDraft = ConclusionDetails & { text: string; sources: Source[] }
export type LearningResultKind = 'conclusion' | 'quiz'
export type LearningResultStatus = 'resolved' | 'needs_practice'
export type LearningResult = { question_id: string; feedback_id: string; status: LearningResultStatus; revision: number; review_id?: string | null; evidence: string; feedback: string }
export type LearningResultDraft = { kind: LearningResultKind; material: NoteExcerpt; question: string; evidence: string; feedback: string; current: LearningResult | null }
export type NoteExcerpt = { id: string; text: string; origin: NoteOrigin; citations: NoteCitation[]; conclusion?: ConclusionDetails; result?: LearningResult }
export type StageConclusion = NoteExcerpt & { conclusion: ConclusionDetails }
export type LearningNote = NoteEdit & { excerpts: NoteExcerpt[] }
export type LearningSummaryRecord = { goal_id: string; goal_title: string; step_id: string; step_title: string; xp_awarded: number; completed_at: string }
export type LearningSummaryTask = { goal_id: string; goal_title: string; step_id: string; step_title: string; step_position: number; step_count: number }
export type LearningSummary = { date: string; timezone: string; total_xp: number; completed_count: number; records: LearningSummaryRecord[]; next_task: LearningSummaryTask | null }
export type ReviewStatus = 'pending' | 'needs_practice' | 'mastered'
export type ReviewTask = { id: string; goal_id: string; goal_title: string; step_id: string; step_title: string; focus: string; status: ReviewStatus; revision: number; reviewed_at: string | null; result_message_id?: string }

export class APIError extends Error {
  constructor(public status: number, public code: string, message: string, public sessionRevision = getSessionRevision()) { super(message) }
}

export class SessionChangedError extends Error {
  constructor() { super('本次访问已更换，旧请求结果已忽略。') }
}

export async function checkedFetch(path: string, init: RequestInit = {}) {
  const revision = getSessionRevision()
  const response = await fetch(`/api/v1${path}`, {
    ...init, credentials: 'same-origin', headers: { 'Content-Type': 'application/json', ...init.headers },
  })
  if (!response.ok) {
    const data = await response.json().catch(() => null)
    throw new APIError(response.status, data?.code || 'request_failed', data?.message || `请求未完成（HTTP ${response.status}），请稍后重试。`, revision)
  }
  if (revision !== getSessionRevision()) throw new SessionChangedError()
  return response
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const revision = getSessionRevision()
  const response = await checkedFetch(path, init)
  if (response.status === 204) return undefined as T
  const data = await response.json()
  if (revision !== getSessionRevision()) throw new SessionChangedError()
  return data
}

export async function listPathVersions(goalID: string, signal?: AbortSignal) {
  const result = await api<{ versions: PathVersion[] }>(`/goals/${encodeURIComponent(goalID)}/path-versions`, { signal })
  return result.versions
}

function branchesPath(goalID: string, parentID: string) {
  return `/goals/${encodeURIComponent(goalID)}/steps/${encodeURIComponent(parentID)}/branches`
}

export async function listBranches(goalID: string, parentID: string, signal?: AbortSignal) {
  const result = await api<{ branches: Branch[] }>(branchesPath(goalID, parentID), { signal })
  return result.branches
}

export function getBranch(goalID: string, id: string, signal?: AbortSignal) {
  return api<BranchLocation>(`/goals/${encodeURIComponent(goalID)}/branches/${encodeURIComponent(id)}`, { signal })
}

export function createBranch(goalID: string, parentID: string, input: BranchInput, key: string, signal: AbortSignal) {
  return api<BranchLocation>(branchesPath(goalID, parentID), {
    method: 'POST', body: JSON.stringify(input), signal, headers: { 'Idempotency-Key': key },
  })
}

export async function listZhihuQuestions(goalID: string, stepID: string, signal: AbortSignal) {
  const query = new URLSearchParams({ step_id: stepID })
  const result = await api<{ questions: ZhihuQuestion[] }>(`/goals/${encodeURIComponent(goalID)}/zhihu-questions?${query}`, { signal })
  return result.questions
}

export function listZhihuAnswers(goalID: string, stepID: string, questionID: string, offset: number, signal: AbortSignal) {
  const query = new URLSearchParams({ step_id: stepID })
  if (offset > 0) query.set('offset', String(offset))
  return api<ZhihuAnswerPage>(`/goals/${encodeURIComponent(goalID)}/zhihu-questions/${encodeURIComponent(questionID)}/answers?${query}`, { signal })
}

export function sourceURL(value: string) {
  if (typeof value !== 'string' || /[\u0000-\u0020\u007f\\]/.test(value)) return undefined
  const authority = /^https:\/\/([^/?#]+)/i.exec(value)?.[1]
  if (!authority || /[:@]/.test(authority)) return undefined
  try {
    const host = new URL(value).hostname.replace(/\.$/, '')
    const labels = host.split('.')
    const suffix = labels[labels.length - 1]
    if (host.length > 253 || labels.length < 2 || !/[a-z]/.test(suffix) ||
      /^(?:local|localhost|internal|test|invalid)$/.test(suffix) ||
      labels.some(label => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) return undefined
    return value
  } catch { /* Ignore invalid provider links. */ }
  return undefined
}

export function errorMessage(error: unknown) {
  if (error instanceof TypeError) return '无法连接学习服务，请检查网络后重试。'
  return error instanceof Error ? error.message : '连接失败，请检查网络后重试。'
}

type Session = { user_id: string }
let sessionRevision = 0
let sessionRequest: Promise<Session> | undefined
let restoration: { request: Promise<Session>; pending: boolean } | undefined
const sessionListeners = new Set<(revision: number) => void>()

export function getSessionRevision() { return sessionRevision }

// Invalidate cached UI before waiting for the replacement identity or its Home data.
export function subscribeSessionReset(listener: (revision: number) => void) {
  sessionListeners.add(listener)
  return () => { sessionListeners.delete(listener) }
}

function requestSession() {
  const revision = getSessionRevision()
  const establish = () => {
    if (revision !== getSessionRevision()) throw new SessionChangedError()
    return api<Session>('/session', { method: 'POST' })
  }
  // Let the first window set the shared cookie before another window establishes a session.
  const locks = typeof navigator === 'undefined' ? undefined : navigator.locks
  const request = locks ? Promise.resolve(locks.request('kanshan-session', establish)) : establish()
  sessionRequest = request
  void request.catch(() => { if (sessionRequest === request) sessionRequest = undefined })
  return request
}

export function ensureSession() {
  return sessionRequest || requestSession()
}

export async function readSessionResource<T>(path: string, signal: AbortSignal) {
  const initialSession = getSessionRevision()
  async function read() {
    signal.throwIfAborted()
    const session = getSessionRevision()
    const account = await ensureSession()
    signal.throwIfAborted()
    if (session !== getSessionRevision()) throw new SessionChangedError()
    const data = await api<T>(path, { signal })
    return { data, session, userID: account.user_id }
  }

  try {
    return await read()
  } catch (cause) {
    signal.throwIfAborted()
    if (initialSession === getSessionRevision() && !(cause instanceof SessionChangedError)) await restoreSession(cause)
    return read()
  }
}

// Requests from an older revision join its replacement instead of creating another identity.
// Callers may reread Home once; resource writes must never be replayed for the new identity.
export function restoreSession(cause: unknown): Promise<Session> {
  if (!(cause instanceof APIError) || cause.status !== 401) return Promise.reject(cause)
  if (cause.sessionRevision !== sessionRevision || restoration?.pending) {
    return sessionRequest || restoration?.request || ensureSession()
  }
  sessionRevision += 1
  sessionRequest = undefined
  const request = requestSession()
  const current = { request, pending: true }
  restoration = current
  void request.then(
    () => { current.pending = false },
    () => { current.pending = false },
  )
  for (const listener of sessionListeners) listener(sessionRevision)
  return request
}
