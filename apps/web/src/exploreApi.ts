import { api, checkedFetch, getSessionRevision, SessionChangedError, type Source } from './api'
import { readEventStream } from './stream'

export type HotTopic = { id: string; rank: number; title: string; excerpt: string; url: string }
export const zhidaQuestionLimit = 2000
export const exploreSearchLimit = 200

export async function listHotTopics(signal: AbortSignal) {
  const result = await api<{ topics: HotTopic[] }>('/explore/hot-topics', { signal })
  return result.topics
}

export async function searchExplore(query: string, signal: AbortSignal) {
  const response = await api<{ sources: Source[] }>('/explore/search', { method: 'POST', signal, body: JSON.stringify({ query }) })
  return response.sources
}

export async function readZhida(question: string, signal: AbortSignal, onText: (text: string) => void) {
  const session = getSessionRevision()
  const response = await checkedFetch('/explore/zhida', {
    method: 'POST', signal, headers: { Accept: 'text/event-stream' }, body: JSON.stringify({ question }),
  })
  let hasAnswer = false
  await readEventStream(response, (event, value) => {
    signal.throwIfAborted()
    if (session !== getSessionRevision()) throw new SessionChangedError()
    if (event === 'delta') {
      const delta = value as { text?: unknown } | null
      if (typeof delta?.text !== 'string') throw new Error('知乎直答的回复格式无法识别，请重试。')
      if (delta.text.trim()) hasAnswer = true
      onText(delta.text)
    }
    if (event === 'done') {
      if ((value as { provider?: unknown } | null)?.provider !== 'zhihu_zhida') throw new Error('知乎直答未确认回答来源，请重试。')
      if (!hasAnswer) throw new Error('知乎直答未返回回答，请重试。')
    }
  }, '知乎直答的连接已中断，可以重试。')
}
