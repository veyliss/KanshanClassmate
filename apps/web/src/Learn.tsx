import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import type { CompanionState, Goal, Message, Step } from './api'
import type { LearningConversation } from './LearningConversation'
import { Icon } from './Icon'
import { ChatComposer, learningPrompts } from './ChatComposer'
import { MascotMark, ReplySignature } from './MascotMark'
import { CopyButton, Markdown } from './Markdown'
import { Sources } from './Sources'
import { TopicQuestions } from './TopicQuestions'
import { KnowledgeCards, useKnowledgeCards } from './KnowledgeCards'
import { LearningReview } from './LearningReview'
import { draftWithReviewQuestion } from './reviewTask'
import { captureReadingPosition, conversationScrollState, restoreReadingPosition, type ConversationReading, type ConversationReadingStore } from './conversationReading'
import { parseArrowFlow } from './lessonFlow'
import './learn.css'

type Props = {
  conversationSession: LearningConversation
  readingPositions: ConversationReadingStore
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
  completed: boolean
  onComplete: () => void
  nextStage?: { title: string; label: string; open: () => void }
  promptRequest?: { id: number; text: string }
  reviewID?: string | null
  onExitReview: () => void
  onRestCommitted: () => void
  historicalVersion?: number
  retired?: boolean
}
// Models sometimes include the ordinal in a generated title. The stage track supplies it here.
function stageTitle(title: string) {
  return title.replace(/^(?:第\s*[零〇一二三四五六七八九十百两\d]+\s*(?:阶段|节|课)|阶段\s*[零〇一二三四五六七八九十百两\d]+)\s*[：:、.．–—\-]\s*/u, '').trim() || title
}

function readDraft(key: string) {
  try {
    const text = sessionStorage.getItem(key) || ''
    return { text, replyToID: text ? sessionStorage.getItem(key + '.reply-to') : null }
  } catch { return { text: '', replyToID: null } }
}

function contextualPrompts(content: string) {
  const lines = content.split(/\r?\n/).map(line => line.trim())
  const hasDiagram = lines.some(line => /^(?:`{3,}|~{3,})\s*flow$/.test(line) || parseArrowFlow(line))
  const hasCheck = lines.some(line => /^(?:#{1,6}\s+|\*\*)?理解检查(?:\*\*|[：:]|$)/.test(line))
  return [
    ...(hasDiagram ? [] : [learningPrompts.diagram]),
    ...(hasCheck ? [] : [learningPrompts.quiz]),
  ]
}

export function Learn({
  conversationSession, readingPositions, onOpenPartner, headerLeading, goalContext, onOpenPath, focusVersion, goal, step, onState,
  onUnauthorized, completing, completed, onComplete, nextStage, promptRequest, reviewID, onExitReview, onRestCommitted,
  historicalVersion, retired,
}: Props) {
  const knowledge = useKnowledgeCards(goal.id, onUnauthorized)
  const { messages, loading, activeRequest, recovering, error, emptySourcesFor, companionState } =
    useSyncExternalStore(conversationSession.subscribe, conversationSession.getSnapshot)
  const streaming = activeRequest !== null
  const readingScope = `${goal.conversation_id}.${step.id}`
  const draftKey = `kanshan.draft.${readingScope}`
  const [{ text: draft, replyToID }, setDraft] = useState(() => readDraft(draftKey))
  const [filter, setFilter] = useState<{ scope: string; allSteps: boolean }>()
  const allSteps = filter?.scope === readingScope ? filter.allSteps : readingPositions.get(readingScope)?.allSteps ?? false
  const positionKey = allSteps ? 'allPosition' : 'stagePosition'
  const readingMode = `${readingScope}:${positionKey}`
  const [stageOpen, setStageOpen] = useState(false)
  const [titleClipped, setTitleClipped] = useState(false)
  const [showLatest, setShowLatest] = useState(false)
  const [prefillError, setPrefillError] = useState('')
  const conversation = useRef<HTMLDivElement>(null)
  const transcript = useRef<HTMLDivElement>(null)
  const restoredReading = useRef<string | null>(null)
  const composerInput = useRef<HTMLTextAreaElement>(null)
  const stageButton = useRef<HTMLButtonElement>(null)
  const headingText = useRef<HTMLSpanElement>(null)
  const followReply = useRef(true)
  const entrance = useRef<{ request: string; scope: string; question: boolean } | null>(null)
  const appliedPrompt = useRef<number | null>(null)
  const lastSuggestion = useRef('')
  const focusHandled = useRef(window.kanshanDesktop ? -1 : 0)

  useEffect(() => { void conversationSession.load() }, [conversationSession])

  useEffect(() => {
    if (companionState) onState(companionState)
  }, [companionState, onState])

  useEffect(() => {
    lastSuggestion.current = ''
    entrance.current = null
    setDraft(readDraft(draftKey))
    setStageOpen(false)
    setPrefillError('')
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

  function updateDraft(text: string, reference = replyToID) {
    const replyToID = text ? reference : null
    setDraft({ text, replyToID })
    setPrefillError('')
    try {
      if (text) sessionStorage.setItem(draftKey, text)
      else sessionStorage.removeItem(draftKey)
      if (replyToID) sessionStorage.setItem(draftKey + '.reply-to', replyToID)
      else sessionStorage.removeItem(draftKey + '.reply-to')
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
    if (restoredReading.current !== readingMode) {
      restoredReading.current = readingMode
      const position = readingPositions.get(readingScope)?.[positionKey]
      if (position) restoreReadingPosition(container, position)
      else container.scrollTop = container.scrollHeight
      updateScrollMode(container)
    } else if (followReply.current) {
      container.scrollTop = container.scrollHeight
    } else {
      setShowLatest(conversationScrollState(container).showLatest)
    }
  }, [messages, loading, readingMode, readingScope, positionKey, readingPositions])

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

  function prefill(text: string, reference: string | null = null) {
    let nextDraft = text
    if (draft.trim() && draft !== lastSuggestion.current) {
      nextDraft = draft.endsWith(text) ? draft : `${draft.trimEnd()}\n${text}`
    }
    if (nextDraft.length > 8000) {
      setPrefillError('提问字数已满，精简后可以加入快捷提问。')
    } else {
      updateDraft(nextDraft, reference)
      lastSuggestion.current = text
    }
    composerInput.current?.focus({ preventScroll: true })
  }

  function updateScrollMode(container: HTMLElement) {
    const { atBottom, showLatest } = conversationScrollState(container)
    followReply.current = atBottom
    setShowLatest(showLatest)
    return atBottom
  }

  function rememberReading(container: HTMLElement) {
    const content = transcript.current
    if (!content || restoredReading.current !== readingMode) return
    const atBottom = updateScrollMode(container)
    saveReading({ [positionKey]: atBottom ? null : captureReadingPosition(container, content) })
  }

  function saveReading(change: Partial<ConversationReading>) {
    const previous = readingPositions.get(readingScope)
    readingPositions.set(readingScope, { stagePosition: null, allPosition: null, ...previous, allSteps, ...change })
  }

  function followLatest() {
    saveReading({ [positionKey]: null })
    followReply.current = true
    setShowLatest(false)
  }

  function scrollToLatest() {
    followLatest()
    const container = conversation.current
    if (container) container.scrollTop = container.scrollHeight
  }

  function send(content: string, retry?: Message, reference?: string) {
    const request = conversationSession.send(content, step.id, onRestCommitted, retry, reference)
    if (!request) return
    entrance.current = { request, scope: draftKey, question: !retry }
    followLatest()
    if (!retry && content.trim() === draft.trim()) updateDraft('')
  }

  const stage = stageTitle(step.title)
  const stageNumber = goal.steps.findIndex(item => item.id === step.id) + 1
  const hasOtherSteps = messages.some(item => item.step_id !== step.id)
  const displayedMessages = allSteps ? messages : messages.filter(item => item.step_id === step.id)
  const lastReply = displayedMessages.at(-1)
  const followUps = !streaming && lastReply?.role === 'assistant' && lastReply.step_id === step.id &&
    lastReply.status === 'completed' && lastReply.content.trim() ? contextualPrompts(lastReply.content) : []
  const referenceContent = replyToID && messages.find(item => item.id === replyToID)?.content.trim().replace(/\s+/g, ' ')
  const replyReference = replyToID ? (referenceContent ? `引用回复 · ${referenceContent.slice(0, 80)}` : '引用看山的回复') : undefined
  const replyingInAnotherStage = streaming && !displayedMessages.some(item => item.request_id === activeRequest)
  const unfinished = [...displayedMessages].reverse().find(item => item.role === 'assistant' && item.status !== 'completed')
  const retryMessage = unfinished && messages.find(item => item.role === 'user' && item.request_id === unfinished.request_id)

  function startLesson() {
    send(`请带我学习「${step.title}」，先讲解关键概念，再问我一个理解检查问题。`)
  }

  function filterConversation(showAll: boolean) {
    if (showAll === allSteps) return
    entrance.current = null
    if (conversation.current) rememberReading(conversation.current)
    saveReading({ allSteps: showAll })
    setFilter({ scope: readingScope, allSteps: showAll })
  }

  function addReviewQuestion() {
    const value = draftWithReviewQuestion(draft)
    if (value === undefined) return false
    updateDraft(value, null)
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
            <div className="learning-space-context">
              {goalContext}
              {hasOtherSteps && <button type="button" className="learning-space-history-toggle"
                aria-controls="learning-space-conversation" onClick={() => filterConversation(!allSteps)}>
                <Icon name="clock" size={14} />{allSteps ? '返回本阶段' : '对话记录'}
              </button>}
            </div>
            <h1 className="learning-space-stage-heading">
              <button type="button" ref={stageButton} aria-expanded={stageOpen} aria-controls="learning-stage-details"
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
            <TopicQuestions key={readingScope} goalID={goal.id} stepID={step.id} stageTitle={stage} onUnauthorized={onUnauthorized} />
            <button type="button" className="knowledge-cards-entry" onClick={() => knowledge.showIndex()} aria-haspopup="dialog">
              <Icon name="book" size={15} /><span>知识卡片</span>
            </button>
            <button type="button" className="learning-space-goal-path" aria-label={`查看学习路径：${goal.title}`} onClick={onOpenPath}>
              <Icon name="route" size={15} /><span>路径</span>
            </button>
            {nextStage ? (
              <button type="button" className="learning-space-next" title={nextStage.title}
                aria-label={`${nextStage.label}：${nextStage.title}`} onClick={() => {
                  nextStage.open()
                  stageButton.current?.focus({ preventScroll: true })
                }}>
                <span>{nextStage.label}</span><Icon name="arrowRight" size={15} />
              </button>
            ) : !retired && (completed ? (
              <span className="learning-space-completed"><Icon name="check" size={15} />已完成</span>
            ) : (
              <button type="button" className="learning-space-complete" onClick={onComplete} disabled={completing || streaming}>
                <Icon name="check" size={15} /><span>{completing ? '保存中…' : '完成阶段'}</span>
              </button>
            ))}
          </div>
        </div>
        {historicalVersion !== undefined && <p className="learning-space-history-note">历史路径 · 第 {historicalVersion} 版</p>}
        <div className="learning-space-task-detail" id="learning-stage-details" hidden={!stageOpen}>
          {titleClipped && <strong>{stage}</strong>}
          <p>{step.description}</p>
          {displayedMessages.length > 0 && <div className="learning-space-detail-actions">
            <button type="button" disabled={streaming || loading} onClick={startLesson}>请看山讲解这一阶段</button>
          </div>}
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
          id="learning-space-conversation"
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
                          {message.request_id === emptySourcesFor && !message.sources.length && <span>这次检索暂无可用参考资料</span>}
                          {message.content && message.status !== 'streaming' && <CopyButton label="复制回复" getText={() => message.content} />}
                          {message.status === 'completed' && message.content.trim() && <button type="button" className="knowledge-cards-save" disabled={!card && !!knowledge.mutation}
                              onClick={() => card ? knowledge.showCard(card.id) : void knowledge.save(message.id)}>
                              <Icon name={card ? 'check' : 'plus'} size={14} />
                              {card ? '查看卡片' : knowledge.mutation?.kind === 'save' && knowledge.mutation.messageID === message.id ? '正在保存…' : '保存为知识卡片'}
                            </button>}
                        </div>
                      )}
                      {message.status === 'failed' && <p className="learning-space-message-status">这一轮已中断，可以在下方重试。</p>}
                      {message === lastReply && followUps.length > 0 && <div className="learning-space-follow-ups" aria-label="跟进这条回复" role="group">
                        {followUps.map(prompt => <button key={prompt.label} type="button" onClick={() => prefill(prompt.replyText, message.id)}>
                          <Icon name={prompt.icon} size={14} />{prompt.label}
                        </button>)}
                      </div>}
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
      {!recovering && replyingInAnotherStage && <p className="learning-space-recovery" role="status">看山正在回复另一阶段，可在对话记录里查看。</p>}
      {error && (
        <div className="learning-space-error" role="alert">
          {error}
          {!messages.length && <button type="button" onClick={() => void conversationSession.load()}>重新读取</button>}
        </div>
      )}
      {prefillError && <p className="learning-space-error" role="status">{prefillError}</p>}
      {!streaming && retryMessage && (
        <div className="learning-space-retry">
          <span>继续刚才未完成的回复</span>
          <button type="button" onClick={() => send(retryMessage.content, retryMessage)}>重试这一轮</button>
        </div>
      )}
      <ChatComposer key={draftKey} inputRef={composerInput} draft={draft} loading={loading} streaming={streaming} recovering={recovering}
        replyReference={replyReference} onRemoveReference={() => updateDraft(draft, null)}
        onChange={updateDraft} onPrefill={prefill} onSend={() => send(draft, undefined, replyToID ?? undefined)} onPause={() => conversationSession.pause()} />
      <KnowledgeCards goal={goal} state={knowledge} onUnauthorized={onUnauthorized} />
    </section>
  )
}
