import { useEffect, useRef, useState } from 'react'
import { api, errorMessage, sourceURL, type CompanionState, type Goal, type Message, type Source, type Step } from './api'
import { readReply } from './stream'
import { CopyButton, Markdown } from './Markdown'
import './learn.css'

type Props = { focusVersion: number; goal: Goal; step: Step; onState: (state: CompanionState) => void; onUnauthorized: (cause: unknown) => Promise<void>; completing: boolean; onComplete: () => void; promptRequest?: { id: number; text: string } }
const states = new Set<CompanionState>(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])
const quickPrompts = [
  { label: '举个例子', text: '请用一个贴近日常生活的例子，帮我理解刚才的内容。' },
  { label: '考考我', text: '请围绕刚才的内容问我一个问题，先不要公布答案，等我回答。' },
  { label: '换个讲法', text: '这部分我还没弄懂，请换一种更简单的讲法，一步一步解释。' },
  { label: '先休息一下', text: '我有点累，想先休息一下。请帮我简单回顾今天学到的内容。' },
]

function Sources({ sources }: { sources: Source[] }) {
  if (!sources.length) return null
  return (
    <details className="learning-space-sources">
      <summary>参考了 {sources.length} 篇知乎内容</summary>
      <ul>
        {sources.map(source => {
          const href = sourceURL(source.url)
          return (
            <li key={source.id}>
              <div className="learning-space-source-heading">
                <strong>{source.title || '知乎原文'}</strong>
                {href && <a href={href} target="_blank" rel="noopener noreferrer" aria-label={`阅读原文：${source.title || '知乎原文'}`}>阅读原文</a>}
              </div>
              {source.excerpt && <p>{source.excerpt}</p>}
            </li>
          )
        })}
      </ul>
    </details>
  )
}

export function Learn({ focusVersion, goal, step, onState, onUnauthorized, completing, onComplete, promptRequest }: Props) {
  const [messages, setMessages] = useState<Message[]>([])
  const [draft, setDraft] = useState('')
  const [loading, setLoading] = useState(true)
  const [streaming, setStreaming] = useState(false)
  const [recovering, setRecovering] = useState(false)
  const [error, setError] = useState('')
  const [retried, setRetried] = useState(0)
  const [noSources, setNoSources] = useState(false)
  const [showLatest, setShowLatest] = useState(false)
  const active = useRef(true)
  const stream = useRef<AbortController | null>(null)
  const historyRecovery = useRef<AbortController | null>(null)
  const conversation = useRef<HTMLDivElement>(null)
  const composerInput = useRef<HTMLTextAreaElement>(null)
  const followReply = useRef(true)
  const appliedPrompt = useRef<number | null>(null)
  const path = `/conversations/${encodeURIComponent(goal.conversation_id)}/messages`

  useEffect(() => {
    active.current = true
    const controller = new AbortController()
    followReply.current = true
    setShowLatest(false)
    setLoading(true); setError('')
    api<Message[]>(path, { signal: controller.signal }).then(data => {
      if (active.current && !controller.signal.aborted) setMessages(data)
    }).catch(async cause => {
      if (!controller.signal.aborted && active.current) {
        try { await onUnauthorized(cause) } catch (failure) { if (active.current) setError(errorMessage(failure)) }
      }
    }).finally(() => { if (active.current && !controller.signal.aborted) setLoading(false) })
    return () => { active.current = false; controller.abort(); stream.current?.abort(); historyRecovery.current?.abort() }
  }, [path, retried, onUnauthorized])

  useEffect(() => { if (!loading) composerInput.current?.focus({ preventScroll: true }) }, [focusVersion, loading])

  useEffect(() => {
    if (loading || !promptRequest || appliedPrompt.current === promptRequest.id) return
    appliedPrompt.current = promptRequest.id
    setDraft(promptRequest.text.slice(0, 8000))
    composerInput.current?.focus({ preventScroll: true })
  }, [loading, promptRequest])

  useEffect(() => {
    const container = conversation.current
    if (container && followReply.current) container.scrollTop = container.scrollHeight
  }, [messages, loading])

  function prefill(text: string) {
    setDraft(text)
    composerInput.current?.focus({ preventScroll: true })
  }

  function scrollToLatest() {
    followReply.current = true
    setShowLatest(false)
    const container = conversation.current
    if (container) container.scrollTop = container.scrollHeight
  }

  async function send(content: string, retry?: Message) {
    const text = content.trim()
    if (!text || stream.current || loading) return
    const requestID = retry?.request_id ?? crypto.randomUUID()
    const input = { content: retry?.content ?? text, step_id: retry ? retry.step_id : step.id }
    const controller = new AbortController()
    stream.current = controller
    followReply.current = true
    setShowLatest(false)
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
      if (!active.current || stream.current !== controller) return
      const recovery = new AbortController()
      historyRecovery.current = recovery
      setRecovering(true)
      const timeout = setTimeout(() => recovery.abort(), 4000)
      try {
        const saved = await api<Message[]>(path, { signal: recovery.signal })
        if (active.current && stream.current === controller && historyRecovery.current === recovery && !recovery.signal.aborted) setMessages(previous => {
          const persisted = new Set(saved.map(item => item.request_id))
          return [...saved, ...previous.filter(item => !persisted.has(item.request_id))]
        })
      } catch { /* Keep the visible draft until the next history refresh. */ }
      finally {
        clearTimeout(timeout)
        if (historyRecovery.current === recovery) historyRecovery.current = null
      }
    } finally {
      if (stream.current === controller) {
        stream.current = null
        if (active.current) { setStreaming(false); setRecovering(false) }
      }
    }
  }

  const unfinished = [...messages].reverse().find(item => item.role === 'assistant' && item.status !== 'completed')
  const retryMessage = unfinished && messages.find(item => item.role === 'user' && item.request_id === unfinished.request_id)
  return (
    <section className="learning-space">
      <div className="learning-space-task">
        <details className="learning-space-task-detail">
          <summary>
            <span className="learning-space-task-label">当前阶段</span>
            <h2>{step.title}</h2>
            <span className="learning-space-task-toggle">任务详情</span>
          </summary>
          <div className="learning-space-task-description">
            <p>{step.description}</p>
            <button
              className="learning-space-stage-start"
              disabled={streaming || loading}
              onClick={() => void send(`请带我学习「${step.title}」，先讲解关键概念，再问我一个理解检查问题。`)}
            >
              请看山讲解这一阶段
            </button>
          </div>
        </details>
        <button className="learning-space-complete" onClick={onComplete} disabled={step.completed || completing || streaming}>
          {step.completed ? '已完成' : completing ? '保存中…' : '完成阶段'}
        </button>
      </div>
      <div className="learning-space-reading">
      <div
        ref={conversation}
        className="learning-space-conversation"
        role="log"
        aria-label="与看山的学习对话"
        aria-live="polite"
        aria-relevant="additions text"
        onScroll={() => {
          const container = conversation.current
          if (!container) return
          const nearBottom = container.scrollHeight - container.scrollTop - container.clientHeight < 80
          followReply.current = nearBottom
          setShowLatest(!nearBottom)
        }}
      >
        {loading ? (
          <p className="learning-space-empty" role="status">正在读取学习对话…</p>
        ) : messages.length === 0 ? (
          <div className="learning-space-start">
            <h3>一起弄懂「{step.title}」</h3>
            <p>先听看山讲一讲，也可以直接写下你的疑问。</p>
            <button className="primary" disabled={loading || streaming} onClick={() => void send(`请带我学习「${step.title}」，先讲解关键概念，再问我一个理解检查问题。`)}>开始这一阶段</button>
          </div>
        ) : messages.map(message => (
          <article key={message.id} className={`learning-space-message learning-space-message-${message.role}`} aria-busy={message.status === 'streaming'}>
            <div className="learning-space-message-heading">
              <span className="learning-space-message-author">{message.role === 'user' ? '我' : '看山同学'}</span>
              {message.role === 'assistant' && message.content && message.status !== 'streaming' && (
                <CopyButton label="复制回复" getText={() => message.content} />
              )}
            </div>
            {message.content ? message.role === 'assistant'
              ? <Markdown content={message.content} />
              : <div className="learning-space-user-content">{message.content}</div>
              : <p className="learning-space-pending">{message.status === 'streaming' ? '看山正在想一想…' : '这一轮尚未得到回复。'}</p>}
            {message.role === 'assistant' && <Sources sources={message.sources} />}
            {message.status === 'failed' && <p className="learning-space-message-status">这一轮已中断，可以在下方重试。</p>}
          </article>
        ))}
      </div>
      {showLatest && <button className="learning-space-latest" onClick={scrollToLatest}>回到最新回复 ↓</button>}
      </div>
      {noSources && <p className="learning-space-source-feedback">这次检索暂无可用知乎来源。</p>}
      {recovering && <p className="learning-space-recovery" role="status">正在确认上轮状态，稍后可重试或继续提问。</p>}
      {error && (
        <div className="learning-space-error" role="alert">
          {error}
          {!messages.length && <button onClick={() => setRetried(value => value + 1)}>重新读取</button>}
        </div>
      )}
      {!streaming && retryMessage && (
        <div className="learning-space-retry">
          <span>继续刚才未完成的回复</span>
          <button onClick={() => void send(retryMessage.content, retryMessage)}>重试这一轮</button>
        </div>
      )}
      <form className="learning-space-composer" onSubmit={event => { event.preventDefault(); void send(draft) }}>
        <div className="learning-space-quick-actions" aria-label="学习提问建议">
          {quickPrompts.map(prompt => <button type="button" key={prompt.label} disabled={loading} onClick={() => prefill(prompt.text)}>{prompt.label}</button>)}
        </div>
        <label className="visually-hidden" htmlFor="message">向看山提问</label>
        <textarea
          ref={composerInput}
          autoFocus
          id="message"
          value={draft}
          onChange={event => setDraft(event.target.value)}
          onKeyDown={event => {
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing && event.nativeEvent.keyCode !== 229) {
              event.preventDefault()
              if (!streaming) void send(draft)
            }
          }}
          placeholder="哪里还没弄懂？告诉看山。"
          maxLength={8000}
          rows={2}
          disabled={loading}
        />
        <div className="learning-space-composer-actions">
          <span>Enter 发送 · Shift + Enter 换行</span>
          {recovering ? (
            <button type="button" disabled>确认中…</button>
          ) : streaming ? (
            <button type="button" onClick={() => stream.current?.abort()}>暂停回复</button>
          ) : (
            <button className="primary" disabled={!draft.trim() || loading}>发送</button>
          )}
        </div>
      </form>
    </section>
  )
}
