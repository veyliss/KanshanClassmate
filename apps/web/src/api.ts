export type CompanionState = 'idle' | 'happy' | 'thinking' | 'encouraging' | 'sleepy' | 'curious'
export type Step = { id: string; title: string; description: string; completed: boolean }
export type Goal = { id: string; title: string; status: string; conversation_id: string; steps: Step[] }
export type Completion = { goal_id: string; step_id: string; xp_awarded: number; completed_at: string }
export type Home = { goals: Goal[]; current_goal_id: string | null; current_step_id: string | null; total_xp: number; recent_records: Completion[] }
export type Source = { id: string; title: string; excerpt: string; url: string; provider: 'zhihu' }
export type Message = { id: string; request_id: string; step_id?: string; role: 'user' | 'assistant'; content: string; status: 'streaming' | 'completed' | 'failed'; companion_state?: CompanionState; sources: Source[]; created_at: string }
export type Memory = { id: string; kind: 'preference' | 'learning'; content: string; updated_at: string }

export class APIError extends Error {
  constructor(public status: number, public code: string, message: string) { super(message) }
}

export async function checkedFetch(path: string, init: RequestInit = {}) {
  const response = await fetch(`/api/v1${path}`, {
    ...init, credentials: 'same-origin', headers: { 'Content-Type': 'application/json', ...init.headers },
  })
  if (!response.ok) {
    const data = await response.json().catch(() => null)
    throw new APIError(response.status, data?.code || 'request_failed', data?.message || `请求未完成（HTTP ${response.status}），请稍后重试。`)
  }
  return response
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await checkedFetch(path, init)
  if (response.status === 204) return undefined as T
  return response.json()
}

export function sourceURL(value: string) {
  try {
    const url = new URL(value)
    if (url.protocol === 'https:' && !url.username && !url.password && !url.port && (url.hostname === 'zhihu.com' || url.hostname.endsWith('.zhihu.com'))) return url.href
  } catch { /* Ignore invalid provider links. */ }
  return undefined
}

export function errorMessage(error: unknown) {
  if (error instanceof TypeError) return '无法连接学习服务，请检查网络后重试。'
  return error instanceof Error ? error.message : '连接失败，请检查网络后重试。'
}

let sessionRequest: Promise<unknown> | undefined
export function ensureSession(refresh = false) {
  if (!sessionRequest || refresh) sessionRequest = api('/session', { method: 'POST' }).catch(error => { sessionRequest = undefined; throw error })
  return sessionRequest
}
