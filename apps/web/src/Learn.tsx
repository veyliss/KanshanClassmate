import { useEffect, useRef, useState } from 'react'
import { api, errorMessage, sourceURL, type CompanionState, type Goal, type Message, type Source, type Step } from './api'
import { readReply } from './stream'

type Props = { focusVersion: number; goal: Goal; step: Step; onState: (state: CompanionState) => void; onUnauthorized: (cause: unknown) => Promise<void>; completing: boolean; onComplete: () => void }
const states = new Set<CompanionState>(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])

function Sources({ sources }: { sources: Source[] }) {
  if (!sources.length) return null
  return (
    <details className="sources">
      <summary>知乎原文来源 · {sources.length}</summary>
      <ul>
        {sources.map(source => {
          const href = sourceURL(source.url)
          return (
            <li key={source.id}>
              {href ? <a href={href} target="_blank" rel="noopener noreferrer">{source.title}</a> : <span>{source.title}</span>}
              {source.excerpt && <p>{source.excerpt}</p>}
            </li>
          )
        })}
      </ul>
    </details>
  )
}

export function Learn({ focusVersion, goal, step, onState, onUnauthorized, completing, onComplete }: Props) {
  const [messages, setMessages] = useState<Message[]>([])
  const [draft, setDraft] = useState('')
  const [loading, setLoading] = useState(true)
  const [streaming, setStreaming] = useState(false)
  const [error, setError] = useState('')
  const [retried, setRetried] = useState(0)
  const [noSources, setNoSources] = useState(false)
  const active = useRef(true)
  const stream = useRef<AbortController | null>(null)
  const conversation = useRef<HTMLDivElement>(null)
  const composerInput = useRef<HTMLTextAreaElement>(null)
  const path = `/conversations/${encodeURIComponent(goal.conversation_id)}/messages`

  useEffect(() => {
    active.current = true
    const controller = new AbortController()
    setLoading(true); setError('')
    api<Message[]>(path, { signal: controller.signal }).then(data => {
      if (active.current && !controller.signal.aborted) setMessages(data)
    }).catch(async cause => {
      if (!controller.signal.aborted && active.current) {
        try { await onUnauthorized(cause) } catch (failure) { if (active.current) setError(errorMessage(failure)) }
      }
    }).finally(() => { if (active.current && !controller.signal.aborted) setLoading(false) })
    return () => { active.current = false; controller.abort(); stream.current?.abort() }
  }, [path, retried, onUnauthorized])

  useEffect(() => { if (!loading) composerInput.current?.focus({ preventScroll: true }) }, [focusVersion, loading])

  useEffect(() => {
    const container = conversation.current
    if (container) container.scrollTop = container.scrollHeight
  }, [messages])

  async function send(content: string, retry?: Message) {
    const text = content.trim()
    if (!text || stream.current || loading) return
    const requestID = retry?.request_id ?? crypto.randomUUID()
    const input = { content: retry?.content ?? text, step_id: retry ? retry.step_id : step.id }
    const controller = new AbortController()
    stream.current = controller
    setStreaming(true); setError(''); setNoSources(false); onState('thinking')
    if (!retry) setDraft('')
    const now = new Date().toISOString()
    const user: Message = { ...input, id: `${requestID}-user`, request_id: requestID, role: 'user', status: 'completed', sources: [], created_at: now }
    const assistant: Message = { ...user, id: `${requestID}-assistant`, role: 'assistant', content: '', status: 'streaming' }
    setMessages(previous => retry
      ? previous.map(item => item.request_id === requestID && item.role === 'assistant' ? { ...assistant, id: item.id, created_at: item.created_at } : item)
      : [...previous, user, assistant])
    function updateAssistant(update: (message: Message) => Message) {
      if (active.current) setMessages(previous => previous.map(item => item.request_id === requestID && item.role === 'assistant' ? update(item) : item))
    }
    try {
      await readReply(goal.conversation_id, input, requestID, controller.signal, (event, value) => {
        if (!active.current || controller.signal.aborted) return
        if (event === 'meta') {
          const data = value as { user_message_id: string; assistant_message_id: string }
          setMessages(previous => previous.map(item => item.request_id === requestID ? { ...item, id: item.role === 'user' ? data.user_message_id : data.assistant_message_id } : item))
        }
        if (event === 'delta') updateAssistant(item => ({ ...item, content: item.content + (value as { text: string }).text }))
        if (event === 'state') {
          const next = (value as { companion_state: CompanionState }).companion_state
          if (states.has(next)) { onState(next); updateAssistant(item => ({ ...item, companion_state: next })) }
        }
        if (event === 'sources') {
          const sources = (value as { sources: Source[] }).sources
          updateAssistant(item => ({ ...item, sources })); setNoSources(sources.length === 0)
        }
        if (event === 'done') {
          const final = (value as { message: Message }).message
          updateAssistant(() => final)
          if (final.companion_state && states.has(final.companion_state)) onState(final.companion_state)
          else onState('idle')
        }
      })
    } catch (cause) {
      if (!active.current) return
      onState('encouraging')
      updateAssistant(item => ({ ...item, status: 'failed' }))
      if (!controller.signal.aborted) {
        try { await onUnauthorized(cause) } catch (failure) { if (active.current) setError(errorMessage(failure)) }
      } else setError('这一轮已暂停，可以继续提问或重试。')
      // Reconcile with persisted history before offering an idempotent retry.
      try {
        const saved = await api<Message[]>(path)
        if (active.current) setMessages(previous => {
          const persisted = new Set(saved.map(item => item.request_id))
          return [...saved, ...previous.filter(item => !persisted.has(item.request_id))]
        })
      } catch { /* Keep the visible draft until the next history refresh. */ }
    } finally {
      if (stream.current === controller) stream.current = null
      if (active.current) setStreaming(false)
    }
  }

  const unfinished = [...messages].reverse().find(item => item.role === 'assistant' && item.status !== 'completed')
  const retryMessage = unfinished && messages.find(item => item.role === 'user' && item.request_id === unfinished.request_id)
  return (
    <section className="learning-space">
      <div className="learning-task">
        <div>
          <h2>{step.title}</h2>
          <p>{step.description}</p>
          <button
            className="stage-question"
            disabled={streaming || loading}
            onClick={() => void send(`请带我学习「${step.title}」，先讲解关键概念，再问我一个理解检查问题。`)}
          >
            开始学习这一阶段
          </button>
        </div>
        <button className="complete-button" onClick={onComplete} disabled={step.completed || completing || streaming}>
          {step.completed ? '这一阶段已完成' : completing ? '正在保存…' : '我已学会，完成阶段'}
        </button>
      </div>
      <div ref={conversation} className="conversation" role="log" aria-label="与看山的学习对话" aria-live="polite" aria-relevant="additions text">
        {loading ? (
          <p className="empty">正在读取学习对话…</p>
        ) : messages.length === 0 ? (
          <div className="conversation-start">
            <h3>我们从哪里开始？</h3>
            <p>看山会结合真实的知乎内容，陪你讲解、提问，再一起检验理解。</p>
          </div>
        ) : messages.map(message => (
          <article key={message.id} className={`message ${message.role}`}>
            <div className="message-author">{message.role === 'user' ? '我' : '看山同学'}</div>
            <div className="message-content">
              {message.content || (message.status === 'streaming' ? '正在思考…' : '这一轮尚未得到回复。')}
            </div>
            {message.role === 'assistant' && <Sources sources={message.sources} />}
            {message.status === 'failed' && <p className="message-status">这一轮已中断</p>}
          </article>
        ))}
      </div>
      {noSources && <p className="subtle source-feedback">这次检索暂无可用知乎来源。</p>}
      {error && (
        <div className="error" role="alert">
          {error}
          {!messages.length && <button onClick={() => setRetried(value => value + 1)}>重新读取</button>}
        </div>
      )}
      {!streaming && retryMessage && (
        <div className="retry-row">
          <span>可以从未完成的这一轮继续。</span>
          <button onClick={() => void send(retryMessage.content, retryMessage)}>重试这一轮</button>
        </div>
      )}
      <form className="composer" onSubmit={event => { event.preventDefault(); void send(draft) }}>
        <label className="visually-hidden" htmlFor="message">向看山提问</label>
        <textarea
          ref={composerInput}
          autoFocus
          id="message"
          value={draft}
          onChange={event => setDraft(event.target.value)}
          placeholder="哪里还没弄懂？告诉看山。"
          maxLength={8000}
          rows={3}
          disabled={loading}
        />
        <div className="composer-actions">
          <span>按自己的节奏学习</span>
          {streaming ? (
            <button type="button" onClick={() => stream.current?.abort()}>暂停回复</button>
          ) : (
            <button className="primary" disabled={!draft.trim() || loading}>发送</button>
          )}
        </div>
      </form>
    </section>
  )
}
