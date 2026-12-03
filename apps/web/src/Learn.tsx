import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { api, errorMessage, type CompanionState, type Goal, type Message, type Source, type Step } from './api'
import { readReply } from './stream'
import { Icon } from './Icon'
import { ChatComposer } from './ChatComposer'
import { MascotMark, ReplySignature } from './MascotMark'
import { CopyButton, Markdown } from './Markdown'
import { Sources } from './Sources'
import { KnowledgeCards, useKnowledgeCards } from './KnowledgeCards'
import { LearningReview } from './LearningReview'
import { draftWithReviewQuestion } from './reviewTask'
import { captureReadingPosition, restoreReadingPosition, type ConversationReading } from './conversationReading'
import './learn.css'

type Props = {
  readingPositions: Map<string, ConversationReading>
  onOpenPartner: () => void
  headerLeading?: ReactNode
  goalContext?: ReactNode
  onOpenPath: () => void
  focusVersion: number
  goal: Goal
  step: Step
  onState: (state: CompanionState) => void
  onUnauthorized: (cause: unknown) => Promise<void>
  completing: boolean
  onComplete: () => void
  promptRequest?: { id: number; text: string }
  reviewID?: string | null
  onExitReview: () => void
  onRestCommitted: () => void
  historicalVersion?: number
  retired?: boolean
}
const states = new Set<CompanionState>(['idle', 'happy', 'thinking', 'encouraging', 'sleepy', 'curious'])
// Models sometimes include the ordinal in a generated title. The stage track supplies it here.
function stageTitle(title: string) {
  return title.replace(/^(?:第\s*[零〇一二三四五六七八九十百两\d]+\s*(?:阶段|节|课)|阶段\s*[零〇一二三四五六七八九十百两\d]+)\s*[：:、.．–—\-]\s*/u, '').trim() || title
}

function readDraft(key: string) {
  try { return sessionStorage.getItem(key) || '' } catch { return '' }
}

export function Learn({
  readingPositions, onOpenPartner, headerLeading, goalContext, onOpenPath, focusVersion, goal, step, onState,
  onUnauthorized, completing, onComplete, promptRequest, reviewID, onExitReview, onRestCommitted,
  historicalVersion, retired,
}: Props) {
  const knowledge = useKnowledgeCards(goal.id, onUnauthorized)
  const [messages, setMessages] = useState<Message[]>([])
  const readingScope = `${goal.conversation_id}.${step.id}`
  const draftKey = `kanshan.draft.${readingScope}`
  const [draft, setDraft] = useState(() => readDraft(draftKey))
  const [filter, setFilter] = useState<{ scope: string; allSteps: boolean }>()
  const allSteps = filter?.scope === readingScope ? filter.allSteps : readingPositions.get(readingScope)?.allSteps ?? false
  const [stageOpen, setStageOpen] = useState(false)
  const [titleClipped, setTitleClipped] = useState(false)
  const [loading, setLoading] = useState(true)
  const [activeRequest, setActiveRequest] = useState<string | null>(null)
  const streaming = activeRequest !== null
  const [recovering, setRecovering] = useState(false)
  const [error, setError] = useState('')
  const [retried, setRetried] = useState(0)
  const [emptySourcesFor, setEmptySourcesFor] = useState<string | null>(null)
  const [showLatest, setShowLatest] = useState(false)
  const active = useRef(true)
  const stream = useRef<AbortController | null>(null)
  const historyRecovery = useRef<AbortController | null>(null)
  const conversation = useRef<HTMLDivElement>(null)
  const transcript = useRef<HTMLDivElement>(null)
  const restoredReading = useRef<string | null>(null)
  const composerInput = useRef<HTMLTextAreaElement>(null)
  const headingText = useRef<HTMLSpanElement>(null)
  const followReply = useRef(true)
  const entrance = useRef<{ request: string; scope: string; question: boolean } | null>(null)
  const appliedPrompt = useRef<number | null>(null)
  const lastSuggestion = useRef('')
  const focusHandled = useRef(window.kanshanDesktop ? -1 : 0)
  const path = `/conversations/${encodeURIComponent(goal.conversation_id)}/messages`

  useEffect(() => {
    active.current = true
    const controller = new AbortController()
    entrance.current = null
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

  useEffect(() => {
    lastSuggestion.current = ''
    entrance.current = null
    setDraft(readDraft(draftKey))
    setStageOpen(false)
  }, [draftKey])

  useEffect(() => {
    if (loading || focusVersion === focusHandled.current) return
    focusHandled.current = focusVersion
    if (knowledge.open) {
      knowledge.close()
      const frame = requestAnimationFrame(() => composerInput.current?.focus({ preventScroll: true }))
      return () => cancelAnimationFrame(frame)
    }
    composerInput.current?.focus({ preventScroll: true })
  }, [focusVersion, loading])

  function updateDraft(text: string) {
    setDraft(text)
    try {
      if (text) sessionStorage.setItem(draftKey, text)
      else sessionStorage.removeItem(draftKey)
    } catch { /* Typing still works when storage is unavailable. */ }
  }

  useEffect(() => {
    if (loading || !promptRequest || appliedPrompt.current === promptRequest.id) return
    appliedPrompt.current = promptRequest.id
    prefill(promptRequest.text)
  }, [loading, promptRequest])

  useLayoutEffect(() => {
    const container = conversation.current
    if (!container || !transcript.current) {
      restoredReading.current = null
      setShowLatest(false)
      return
    }
    if (restoredReading.current !== readingScope) {
      restoredReading.current = readingScope
      const position = readingPositions.get(readingScope)?.position
      if (position) restoreReadingPosition(container, position)
      else container.scrollTop = container.scrollHeight
      updateScrollMode(container)
    } else if (followReply.current) {
      container.scrollTop = container.scrollHeight
    }
  }, [messages, loading, allSteps, readingScope, readingPositions])

  // Only the locally submitted turn gets an entrance. Its DOM identity survives SSE metadata and retries.
  useLayoutEffect(() => {
    const cue = entrance.current
    const log = conversation.current
    if (!cue || !log) return
    if (cue.scope !== draftKey || !followReply.current || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      entrance.current = null
      return
    }
    const turn = (role: Message['role']) => `[data-message-key="${CSS.escape(`${cue.request}:${role}`)}"]`
    if (cue.question) {
      const bubble = log.querySelector(`${turn('user')} .learning-space-user-content`)
      bubble?.animate([{ opacity: .5, transform: 'translateY(6px)' }, { opacity: 1, transform: 'none' }], {
        id: 'chat-question-in', duration: 170, easing: 'cubic-bezier(.18,.72,.28,1)',
      })
      cue.question = false
    }
    const reply = log.querySelector(`${turn('assistant')} .learning-space-markdown`)
    if (reply?.hasChildNodes()) {
      reply.animate([{ opacity: .45 }, { opacity: 1 }], { id: 'chat-reply-in', duration: 180, easing: 'ease-out' })
      entrance.current = null
    }
  }, [messages, draftKey])

  function prefill(text: string) {
    let nextDraft = text
    if (draft.trim() && draft !== lastSuggestion.current) {
      nextDraft = draft.endsWith(text) ? draft : `${draft.trimEnd()}\n${text}`
    }
    updateDraft(nextDraft.slice(0, 8000))
    lastSuggestion.current = text
    composerInput.current?.focus({ preventScroll: true })
  }

  function updateScrollMode(container: HTMLElement) {
    const distance = container.scrollHeight - container.scrollTop - container.clientHeight
    followReply.current = distance < 80
    setShowLatest(!followReply.current)
    return distance
  }

  function rememberReading(container: HTMLElement) {
    const content = transcript.current
    if (!content || restoredReading.current !== readingScope) return
    const distance = updateScrollMode(container)
    readingPositions.set(readingScope, {
      allSteps,
      position: distance <= 1 ? null : captureReadingPosition(container, content),
    })
  }

  function followLatest(showAll = allSteps) {
    readingPositions.set(readingScope, { allSteps: showAll, position: null })
    followReply.current = true
    setShowLatest(false)
  }

  function scrollToLatest() {
    followLatest()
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
    entrance.current = { request: requestID, scope: draftKey, question: !retry }
    followLatest()
    setActiveRequest(requestID); setError(''); onState('thinking')
    if (!retry && text === draft.trim()) updateDraft('')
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
          updateAssistant(item => ({ ...item, sources }))
          setEmptySourcesFor(sources.length ? null : requestID)
        }
        if (event === 'done') {
          const final = (value as { message: Message }).message
          updateAssistant(() => final)
          if (final.companion_state && states.has(final.companion_state)) onState(final.companion_state)
          else onState('idle')
          if (final.companion_state === 'sleepy') onRestCommitted()
        }
      })
    } catch (cause) {
      if (!active.current) return
      entrance.current = null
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
        if (active.current && stream.current === controller && historyRecovery.current === recovery && !recovery.signal.aborted) {
          setMessages(previous => {
            const persisted = new Set(saved.map(item => item.request_id))
            return [...saved, ...previous.filter(item => !persisted.has(item.request_id))]
          })
          if (saved.some(item => item.request_id === requestID && item.role === 'assistant' && item.status === 'completed' && item.companion_state === 'sleepy')) {
            onState('sleepy')
            onRestCommitted()
          }
        }
      } catch { /* Keep the visible draft until the next history refresh. */ }
      finally {
        clearTimeout(timeout)
        if (historyRecovery.current === recovery) historyRecovery.current = null
      }
    } finally {
      if (stream.current === controller) {
        stream.current = null
        if (active.current) { setActiveRequest(null); setRecovering(false) }
      }
    }
  }

  const stage = stageTitle(step.title)
  const stageNumber = goal.steps.findIndex(item => item.id === step.id) + 1
  const hasOtherSteps = messages.some(item => item.step_id !== step.id)
  const displayedMessages = allSteps ? messages : messages.filter(item => item.step_id === step.id)
  const unfinished = [...displayedMessages].reverse().find(item => item.role === 'assistant' && item.status !== 'completed')
  const retryMessage = unfinished && messages.find(item => item.role === 'user' && item.request_id === unfinished.request_id)

  function startLesson() {
    void send(`请带我学习「${step.title}」，先讲解关键概念，再问我一个理解检查问题。`)
  }

  function filterConversation(showAll: boolean) {
    if (showAll === allSteps) return
    entrance.current = null
    followLatest(showAll)
    setFilter({ scope: readingScope, allSteps: showAll })
  }

  function addReviewQuestion() {
    const value = draftWithReviewQuestion(draft)
    if (value === undefined) return false
    updateDraft(value)
    composerInput.current?.focus({ preventScroll: true })
    return true
  }

  return (
    <section className="learning-space" aria-label="阶段学习对话">
      <header className="learning-space-task">
        <div className="learning-space-task-row">
          {headerLeading}
          <div className="learning-space-position" aria-label={`第 ${stageNumber} 节，共 ${goal.steps.length} 节`}>
            <span>阶段 {stageNumber} / {goal.steps.length}</span>
            <span className="learning-space-track" aria-hidden="true">
              {goal.steps.map(item => <i key={item.id} data-current={item.id === step.id} data-done={item.completed} />)}
            </span>
          </div>
          <div className="learning-space-heading">
            {goalContext}
            <h1 className="learning-space-stage-heading">
              <button type="button" aria-expanded={stageOpen} aria-controls="learning-stage-details"
                title={`阶段详情 · ${stage}`} onClick={() => {
                  const label = headingText.current
                  setTitleClipped(!!label && (label.scrollWidth > label.clientWidth || label.scrollHeight > label.clientHeight))
                  setStageOpen(!stageOpen)
                }}>
                <span ref={headingText}>{stage}</span><Icon name="chevronDown" size={15} />
              </button>
            </h1>
          </div>
          <div className="learning-space-header-tools">
            <button type="button" className="knowledge-cards-entry" onClick={() => knowledge.showIndex()} aria-haspopup="dialog">
              <Icon name="book" size={15} /><span>知识卡片</span>
            </button>
            <button type="button" className="learning-space-goal-path" aria-label={`查看学习路径：${goal.title}`} onClick={onOpenPath}>
              <Icon name="route" size={15} /><span>路径</span>
            </button>
            {!retired && <button type="button" className="learning-space-complete" onClick={onComplete}
              disabled={step.completed || completing || streaming}
              title={step.completed ? '已完成' : completing ? '保存中…' : '完成阶段'}>
              <Icon name="check" size={15} /><span>{step.completed ? '已完成' : completing ? '保存中…' : '完成阶段'}</span>
            </button>}
          </div>
        </div>
        {historicalVersion !== undefined && <p className="learning-space-history-note">历史路径 · 第 {historicalVersion} 版</p>}
        <div className="learning-space-task-detail" id="learning-stage-details" hidden={!stageOpen}>
          {titleClipped && <strong>{stage}</strong>}
          <p>{step.description}</p>
          <div className="learning-space-detail-actions">
            {displayedMessages.length > 0 && <button type="button" disabled={streaming || loading} onClick={startLesson}>请看山讲解这一阶段</button>}
            {hasOtherSteps && (
              <div className="learning-space-filter" role="group" aria-label="对话范围">
                <button type="button" aria-pressed={!allSteps} onClick={() => filterConversation(false)}>本阶段</button>
                <button type="button" aria-pressed={allSteps} onClick={() => filterConversation(true)}>全部阶段</button>
              </div>
            )}
          </div>
        </div>
      </header>
      {reviewID && <LearningReview key={`${reviewID}:${goal.id}:${step.id}`} taskID={reviewID} goalID={goal.id} stepID={step.id}
        onUnauthorized={onUnauthorized} onQuestion={addReviewQuestion} onExit={() => {
          onExitReview()
          requestAnimationFrame(() => composerInput.current?.focus({ preventScroll: true }))
        }} />}
      <div className="learning-space-reading">
        <div
          ref={conversation}
          className="learning-space-conversation"
          role="log"
          aria-label="与看山的学习对话"
          aria-live="polite"
          aria-relevant="additions"
          tabIndex={0}
          onScroll={event => rememberReading(event.currentTarget)}
        >
          {loading ? (
            <p className="learning-space-empty" role="status">正在读取学习对话…</p>
          ) : displayedMessages.length === 0 ? (
            <div className="learning-space-start">
              <button type="button" className="welcome-signature" title="查看刘看山" aria-haspopup="dialog" onClick={onOpenPartner}>
                <MascotMark /><span>刘看山</span>
              </button>
              <p>{step.description}</p>
              <button type="button" className="primary" disabled={streaming} onClick={startLesson}>开始这一阶段<Icon name="arrowRight" size={15} /></button>
              {hasOtherSteps && !allSteps && <button type="button" className="text-button" onClick={() => filterConversation(true)}>查看全部阶段的对话</button>}
            </div>
          ) : (
            <div className="learning-space-transcript" ref={transcript}>
              {displayedMessages.map((message, index) => {
                const assistant = message.role === 'assistant'
                const card = assistant && knowledge.cards.find(item => item.message_id === message.id)
                const receiving = assistant && message.request_id === activeRequest && message.status === 'streaming' && !recovering
                const messageKey = `${message.request_id}:${message.role}`
                const stageChanged = allSteps && (index === 0 || displayedMessages[index - 1].step_id !== message.step_id)
                const messageStage = stageChanged && goal.steps.find(item => item.id === message.step_id)
                return (
                  <div key={messageKey} data-message-key={messageKey}>
                    {stageChanged && <p className="learning-space-message-stage">{messageStage ? messageStage.title : '早期对话'}</p>}
                    <article className={`learning-space-message learning-space-message-${message.role}`} aria-label={assistant ? '刘看山的回复' : '我的提问'} aria-busy={receiving}>
                      {message.content.trimStart() ? assistant
                        ? <Markdown content={message.content} complete={message.status === 'completed'} />
                        : <div className="learning-space-user-content">{message.content}</div>
                        : <p className={receiving ? 'learning-space-pending learning-space-thinking' : 'learning-space-pending'}>
                          {receiving ? '正在思考…' : '这一轮尚未得到回复。'}
                        </p>}
                      {assistant && (
                        <div className="learning-space-message-tools">
                          <ReplySignature onOpen={onOpenPartner} />
                          <Sources sources={message.sources} />
                          {message.request_id === emptySourcesFor && !message.sources.length && <span>这次检索暂无可用知乎来源</span>}
                          {message.content && message.status !== 'streaming' && <CopyButton label="复制回复" getText={() => message.content} />}
                          {message.status === 'completed' && message.content.trim() && <button type="button" className="knowledge-cards-save" disabled={!card && !!knowledge.mutation}
                              onClick={() => card ? knowledge.showCard(card.id) : void knowledge.save(message.id)}>
                              <Icon name={card ? 'check' : 'plus'} size={14} />
                              {card ? '查看卡片' : knowledge.mutation?.kind === 'save' && knowledge.mutation.messageID === message.id ? '正在保存…' : '保存为知识卡片'}
                            </button>}
                        </div>
                      )}
                      {message.status === 'failed' && <p className="learning-space-message-status">这一轮已中断，可以在下方重试。</p>}
                    </article>
                  </div>
                )
              })}
            </div>
          )}
        </div>
        {showLatest && <button className="learning-space-latest" onClick={scrollToLatest}>回到最新回复 <Icon name="chevronDown" size={14} /></button>}
      </div>
      {!knowledge.open && knowledge.feedback && <p className={`knowledge-cards-feedback${knowledge.feedback.error ? ' is-error' : ''}`} role={knowledge.feedback.error ? 'alert' : 'status'}>{knowledge.feedback.text}</p>}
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
      <ChatComposer key={draftKey} inputRef={composerInput} draft={draft} loading={loading} streaming={streaming} recovering={recovering}
        onChange={updateDraft} onPrefill={prefill} onSend={() => void send(draft)} onPause={() => stream.current?.abort()} />
      <KnowledgeCards goal={goal} state={knowledge} onUnauthorized={onUnauthorized} />
    </section>
  )
}
