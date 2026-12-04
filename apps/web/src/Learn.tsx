import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type CSSProperties, type ReactNode } from 'react'
import { createBranch, errorMessage, listBranches, type Branch, type BranchInput, type BranchLocation, type CompanionState, type Goal, type LearningResultKind, type Message, type NoteExcerpt, type NoteOrigin, type StageConclusion, type Step } from './api'
import type { LearningConversation, SendOptions } from './LearningConversation'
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
import { BranchNavigator, BranchTrail } from './LearningBranches'
import { saveRecentBranch, studyStorageKey } from './recentLessons'
import { LearningNotes, type NoteLocation, type NoteQuote } from './LearningNotes'
import { ConclusionDraftDialog, StageConclusionSummary } from './StageConclusions'
import { clearSentEvidence, ConfirmLearningResultDialog, evidenceLabels, LearningEvidenceDialog, resultLabels } from './LearningResults'
import { desktopLearningDraftLimit } from './desktopLearning'
import { readStudyDraft, saveStudyDraft } from './studyDrafts'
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
  branch?: BranchLocation
  focusMessageID?: string
  onOpenBranch: (id: string) => void
  onOpenAncestor: (id: string, sourceID?: string) => void
  onBranchCreated: (branch: BranchLocation) => void
  onOpenNoteOrigin: (origin: NoteOrigin) => void
  selectedConclusionID: string | null
  onSelectConclusion: (id: string) => void
  noteLocation?: NoteLocation
  onOpenNote: (location: NoteLocation) => void
  onNoteLocationHandled: () => void
  onState: (state: CompanionState) => void
  onUnauthorized: (cause: unknown) => Promise<void>
  completing: boolean
  completed: boolean
  onComplete: () => void
  nextStage?: { title: string; label: string; open: () => void }
  promptRequest?: { id: number; text: string; onApplied?: () => void }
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

function readDraft(key: string, storageKey: string) {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || 'null')
    if (saved && typeof saved.text === 'string') {
      return { text: saved.text, replyToID: typeof saved.replyToID === 'string' ? saved.replyToID : null }
    }
  } catch { /* Existing drafts can still be restored from the current tab. */ }
  try {
    const text = sessionStorage.getItem(key) || ''
    return { text, replyToID: text ? sessionStorage.getItem(key + '.reply-to') : null }
  } catch { return { text: '', replyToID: null } }
}

type QuizDraft = { excerptID: string; title: string; preview: string; prompt: string; requestID?: string }
type BranchAttempt = { signature: string; key: string }

function branchFirstRequestID(branchID: string) {
  return `branch-first:${branchID}`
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
  historicalVersion, retired, branch, focusMessageID, onOpenBranch, onOpenAncestor, onBranchCreated, onOpenNoteOrigin,
  selectedConclusionID, onSelectConclusion, noteLocation, onOpenNote, onNoteLocationHandled,
}: Props) {
  const knowledge = useKnowledgeCards(goal.id, onUnauthorized)
  const { messages, loading, historyLoaded, activeRequest, recovering, error, errorStepID, emptySourcesFor, companionState } =
    useSyncExternalStore(conversationSession.subscribe, conversationSession.getSnapshot)
  const streaming = activeRequest !== null
  const nodeID = branch?.id ?? step.id
  const readingScope = `${goal.conversation_id}.${nodeID}`
  const draftKey = `kanshan.draft.${readingScope}`
  const durableDraftKey = studyStorageKey(readingPositions.userID, `draft.${readingScope}`)
  const quizKey = studyStorageKey(readingPositions.userID, `quiz.${readingScope}`)
  const branchAttemptKey = studyStorageKey(readingPositions.userID, `branch-attempt.${readingScope}`)
  const [draftState, setDraft] = useState(() => ({ key: durableDraftKey, ...readDraft(draftKey, durableDraftKey) }))
  const { text: draft, replyToID } = draftState.key === durableDraftKey ? draftState : readDraft(draftKey, durableDraftKey)
  const [quiz, setQuiz] = useState(() => ({ key: quizKey, draft: readStudyDraft<QuizDraft>(quizKey) }))
  const quizDraft = quiz.key === quizKey ? quiz.draft : undefined
  const quizRequestID = quizDraft?.requestID
  const quizAdmitted = !!quizRequestID && messages.some(message => message.request_id === quizRequestID &&
    message.role === 'user' && message.id !== `${quizRequestID}-user`)
  const editingQuiz = !quizAdmitted && (!quizRequestID || activeRequest !== quizRequestID) ? quizDraft : undefined
  const [filter, setFilter] = useState<{ scope: string; allSteps: boolean }>()
  const allSteps = !branch && (filter?.scope === readingScope ? filter.allSteps : readingPositions.get(readingScope)?.allSteps ?? false)
  const positionKey = allSteps ? 'allPosition' : 'stagePosition'
  const readingMode = `${readingScope}:${positionKey}`
  const [stageOpen, setStageOpen] = useState(false)
  const [titleClipped, setTitleClipped] = useState(false)
  const [showLatest, setShowLatest] = useState(false)
  const [prefillError, setPrefillError] = useState('')
  const [children, setChildren] = useState<{ parent: string; items: Branch[] }>()
  const [branchError, setBranchError] = useState('')
  const [openingBranch, setOpeningBranch] = useState(false)
  const [notePanel, setNotePanel] = useState<{ scope: string; request: true | NoteQuote; excerptID?: string }>()
  const [conclusionDraftScope, setConclusionDraftScope] = useState<string>()
  const [evidenceDialog, setEvidenceDialog] = useState<{ scope: string; kind: LearningResultKind; question: Message }>()
  const [resultDialog, setResultDialog] = useState<{ scope: string; feedbackID: string }>()
  const [resultNotice, setResultNotice] = useState('')
  const [conclusionsRevision, setConclusionsRevision] = useState(0)
  const [reviewRevision, setReviewRevision] = useState(0)
  const activeNotePanel = notePanel?.scope === readingScope ? notePanel : undefined
  const branchRequest = useRef<AbortController | null>(null)
  const branchAttempt = useRef<{ scope: string; value: BranchAttempt } | undefined>(undefined)
  const lastFocus = useRef<string | undefined>(undefined)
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
  const focusHandled = useRef(focusMessageID ? focusVersion : window.kanshanDesktop ? -1 : 0)

  useEffect(() => { void conversationSession.load() }, [conversationSession])

  useEffect(() => {
    if (noteLocation?.nodeID !== nodeID) return
    setNotePanel({ scope: readingScope, request: true, excerptID: noteLocation.excerptID })
    onNoteLocationHandled()
  }, [noteLocation, nodeID, readingScope, onNoteLocationHandled])

  useEffect(() => {
    if (companionState) onState(companionState)
  }, [companionState, onState])

  useEffect(() => {
    lastSuggestion.current = ''
    entrance.current = null
    setDraft({ key: durableDraftKey, ...readDraft(draftKey, durableDraftKey) })
    setStageOpen(false)
    setPrefillError('')
    setBranchError('')
    setOpeningBranch(false)
    setConclusionDraftScope(undefined)
    setEvidenceDialog(undefined)
    setResultDialog(undefined)
    setResultNotice('')
    return () => {
      branchRequest.current?.abort()
      branchRequest.current = null
    }
  }, [draftKey, durableDraftKey])

  useEffect(() => {
    setQuiz({ key: quizKey, draft: readStudyDraft<QuizDraft>(quizKey) })
  }, [quizKey])

  useEffect(() => {
    if (quizAdmitted) {
      saveStudyDraft(quizKey)
      setQuiz({ key: quizKey, draft: undefined })
    }
  }, [quizAdmitted, quizKey])

  useEffect(() => {
    for (const message of messages) clearSentEvidence(readingPositions.userID, message)
  }, [messages, readingPositions.userID])

  const branchCount = branch?.branch_count ?? step.branch_count ?? 0
  useEffect(() => {
    if (branch) saveRecentBranch(readingPositions.userID, goal.conversation_id, step.id, branch)
  }, [branch, goal.conversation_id, step.id, readingPositions.userID])

  useEffect(() => {
    if (!branchCount) return
    const request = new AbortController()
    void listBranches(goal.id, nodeID, request.signal).then(items => {
      if (!request.signal.aborted) setChildren({ parent: nodeID, items })
    }).catch(async cause => {
      if (!request.signal.aborted) {
        try { await onUnauthorized(cause) } catch { /* Opening the branch list can retry the read. */ }
      }
    })
    return () => request.abort()
  }, [goal.id, nodeID, branchCount, onUnauthorized])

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
    setDraft({ key: durableDraftKey, text, replyToID })
    setPrefillError('')
    try {
      if (text) localStorage.setItem(durableDraftKey, JSON.stringify({ text, replyToID }))
      else localStorage.removeItem(durableDraftKey)
    } catch { /* Local storage may be unavailable. */ }
    try {
      if (text) sessionStorage.setItem(draftKey, text)
      else sessionStorage.removeItem(draftKey)
      if (replyToID) sessionStorage.setItem(draftKey + '.reply-to', replyToID)
      else sessionStorage.removeItem(draftKey + '.reply-to')
    } catch { /* Typing still works when storage is unavailable. */ }
  }

  useEffect(() => {
    if (loading || !promptRequest || appliedPrompt.current === promptRequest.id) return
    if (promptRequest.onApplied) {
      if (editingQuiz || !prefill(promptRequest.text, replyToID, true)) return
      promptRequest.onApplied()
    } else {
      prefill(promptRequest.text)
    }
    appliedPrompt.current = promptRequest.id
  }, [draft, editingQuiz, loading, promptRequest])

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

  useLayoutEffect(() => {
    if (!focusMessageID) { lastFocus.current = undefined; return }
    if (!loading && lastFocus.current !== focusMessageID && focusOriginalMessage(focusMessageID)) lastFocus.current = focusMessageID
  }, [focusMessageID, messages, readingScope, loading])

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

  function prefill(text: string, reference: string | null = null, append = false) {
    let nextDraft = text
    if (draft.trim() && (append || draft !== lastSuggestion.current)) {
      nextDraft = draft.endsWith(text) ? draft : `${draft.trimEnd()}\n${text}`
    }
    if (nextDraft.length > desktopLearningDraftLimit) {
      setPrefillError(append ? '精简现有草稿后，可以加入桌宠带来的问题。' : '提问字数已满，精简后可以加入快捷提问。')
      return false
    }
    updateDraft(nextDraft, reference)
    if (!append) lastSuggestion.current = text
    composerInput.current?.focus({ preventScroll: true })
    return true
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

  function focusOriginalMessage(messageID: string) {
    const container = conversation.current
    const target = container?.querySelector<HTMLElement>(`[data-message-id="${CSS.escape(messageID)}"]`)
    if (!container || !target) return false
    container.scrollTop += target.getBoundingClientRect().top - container.getBoundingClientRect().top - 12
    target.focus({ preventScroll: true })
    rememberReading(container)
    return true
  }

  function visitBranch(id: string) {
    if (conversation.current) rememberReading(conversation.current)
    onOpenBranch(id)
  }

  function visitAncestor(id: string, sourceID?: string) {
    if (conversation.current) rememberReading(conversation.current)
    onOpenAncestor(id, sourceID)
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

  function send(content: string, options: SendOptions = {}) {
    if (branchRequest.current) return
    const request = conversationSession.send(content, nodeID, onRestCommitted, { ...options, isBranch: !!branch })
    if (!request) return
    entrance.current = { request, scope: draftKey, question: !options.retry }
    followLatest()
    return request
  }

  function sendQuestion() {
    if (send(draft, { replyToID: replyToID ?? undefined })) updateDraft('')
  }

  function continueFromConclusion(item: StageConclusion) {
    const prompt = item.conclusion.status === 'pending' ? '从阶段结论继续验证这个问题。' : '沿着这条阶段结论继续学习。'
    if (send(prompt, { conclusionID: item.id, conclusionStatus: item.conclusion.status })) onSelectConclusion(item.id)
  }

  async function openQuestionBranch(input: BranchInput) {
    if (branchRequest.current) return
    const question = 'question' in input ? input.question.trim() : undefined
    if (question !== undefined && (!question || streaming || loading)) return
    if (conversation.current) rememberReading(conversation.current)
    const branchInput = question !== undefined ? { question } : input
    const signature = JSON.stringify(branchInput)
    const saved = branchAttempt.current?.scope === branchAttemptKey ? branchAttempt.current.value : readStudyDraft<BranchAttempt>(branchAttemptKey)
    const attempt = saved?.signature === signature && typeof saved.key === 'string' ? saved : { signature, key: crypto.randomUUID() }
    branchAttempt.current = { scope: branchAttemptKey, value: attempt }
    saveStudyDraft(branchAttemptKey, attempt)
    const controller = new AbortController()
    branchRequest.current = controller
    setOpeningBranch(true)
    setBranchError('')
    try {
      const location = await createBranch(goal.id, nodeID, branchInput, attempt.key, controller.signal)
      if (controller.signal.aborted) return
      if (question) {
        conversationSession.send(location.title, location.id, onRestCommitted, {
          isBranch: true, requestID: branchFirstRequestID(location.id),
        })
        if ('question' in input && composerInput.current?.value === input.question) updateDraft('')
      }
      onBranchCreated(location)
      branchAttempt.current = undefined
      saveStudyDraft(branchAttemptKey)
    } catch (cause) {
      if (!controller.signal.aborted) {
        try { await onUnauthorized(cause) } catch (failure) {
          if (!controller.signal.aborted) setBranchError(`未能打开分支。${errorMessage(failure)}`)
        }
      }
    } finally {
      if (branchRequest.current === controller) {
        branchRequest.current = null
        setOpeningBranch(false)
      }
    }
  }

  const stage = stageTitle(step.title)
  const stageNumber = goal.steps.findIndex(item => item.id === step.id) + 1
  const hasOtherSteps = !branch && messages.some(item => !item.is_branch && item.step_id !== nodeID)
  const displayedMessages = allSteps ? messages.filter(item => !item.is_branch) : messages.filter(item => item.step_id === nodeID)
  const questionsByRequest = new Map(displayedMessages.filter(item => item.role === 'user').map(item => [item.request_id, item]))
  const lastReply = displayedMessages.at(-1)
  const followUps = !streaming && lastReply?.role === 'assistant' && lastReply.step_id === nodeID &&
    lastReply.status === 'completed' && lastReply.content.trim() ? contextualPrompts(lastReply.content) : []
  const referenceContent = replyToID && messages.find(item => item.id === replyToID)?.content.trim().replace(/\s+/g, ' ')
  const replyReference = replyToID ? (referenceContent ? `引用回复 · ${referenceContent.slice(0, 80)}` : '引用看山的回复') : undefined
  const replyingInAnotherStage = streaming && !displayedMessages.some(item => item.request_id === activeRequest)
  const unfinished = [...displayedMessages].reverse().find(item => item.role === 'assistant' && item.status !== 'completed')
  const retryMessage = unfinished && messages.find(item => item.role === 'user' && item.request_id === unfinished.request_id)
  const firstBranchQuestion = branch && !branch.source_id && historyLoaded && !displayedMessages.length ? branch : undefined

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

  function openNotes(request: true | NoteQuote = true) {
    setNotePanel({ scope: readingScope, request })
  }

  function excerptMessage(message: Message) {
    openNotes({ kind: 'message', id: message.id, title: message.role === 'user' ? '我的提问' : '看山的回复',
      text: message.content, citations: message.sources.map((source, index) => ({ number: index + 1, source })) })
  }

  function updateQuiz(next?: QuizDraft) {
    saveStudyDraft(quizKey, next)
    setQuiz({ key: quizKey, draft: next })
  }

  function prepareExcerptQuestion(item: NoteExcerpt) {
    if (quizDraft?.requestID && !quizAdmitted && quizDraft.excerptID !== item.id) return false
    if (quizDraft?.excerptID !== item.id || quizAdmitted) {
      updateQuiz({ excerptID: item.id, title: item.origin.title, preview: item.text.replace(/\s+/g, ' ').slice(0, 120),
        prompt: '请根据这段笔记出一道理解题，等我回答后再给反馈。' })
    }
    requestAnimationFrame(() => composerInput.current?.focus({ preventScroll: true }))
    return true
  }

  function sendQuiz() {
    if (!editingQuiz) return
    const requestID = editingQuiz.requestID ?? crypto.randomUUID()
    if (send(editingQuiz.prompt, { requestID, excerptID: editingQuiz.excerptID })) updateQuiz({ ...editingQuiz, requestID })
  }

  function visitNoteOrigin(origin: NoteOrigin, card?: boolean) {
    if (card && origin.card_id) {
      knowledge.showCard(origin.card_id)
      return
    }
    knowledge.close()
    if (origin.kind === 'branch' && origin.root_id && origin.node_id) {
      onOpenNote({ rootID: origin.root_id, nodeID: origin.node_id, excerptID: origin.excerpt_id })
      return
    }
    const messageNodeID = origin.message_node_id ?? origin.node_id
    if (!messageNodeID || messageNodeID === nodeID) {
      if (!messageNodeID && !branch) filterConversation(true)
      const messageID = origin.message_id
      if (messageID) requestAnimationFrame(() => focusOriginalMessage(messageID))
      return
    }
    onOpenNoteOrigin(origin)
  }

  function addReviewQuestion(feedbackID?: string) {
    const value = draftWithReviewQuestion(draft, !!feedbackID)
    if (value === undefined) return false
    updateDraft(value, feedbackID ?? null)
    composerInput.current?.focus({ preventScroll: true })
    return true
  }

  return (
    <section className={`learning-space${branch ? ' is-branch' : ''}`} aria-label={branch ? '问题分支对话' : '阶段学习对话'}>
      <header className="learning-space-task">
        <div className="learning-space-task-row">
          {headerLeading}
          {!branch && <div className="learning-space-position" aria-label={`第 ${stageNumber} 节，共 ${goal.steps.length} 节`}>
            <span>阶段 {stageNumber} / {goal.steps.length}</span>
            {goal.steps.length > 12 ? <progress className="learning-space-long-track" value={stageNumber} max={goal.steps.length} aria-label="当前阶段位置" />
              : <span className="learning-space-track" aria-hidden="true"
              style={{ '--stage-count': goal.steps.length } as CSSProperties}>
              {goal.steps.map(item => <i key={item.id} data-current={item.id === step.id} data-done={item.completed} />)}
            </span>}
          </div>}
          <div className="learning-space-heading">
            {branch ? <>
              <BranchTrail branch={branch} onOpen={visitAncestor} />
              <div className="branch-heading">
                <h1 className="learning-space-stage-heading" title={branch.title}>{branch.title}</h1>
                <button type="button" className="learning-space-goal-path branch-return" onClick={() => visitAncestor(step.id)}>
                  <Icon name="arrowRight" size={15} />返回主线
                </button>
              </div>
            </> : <>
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
            </>}
          </div>
          <div className="learning-space-header-tools">
            {!branch && <TopicQuestions key={`questions.${readingScope}`} goalID={goal.id} stepID={step.id} stageTitle={stage} onUnauthorized={onUnauthorized} />}
            <button type="button" className="learning-space-goal-path" aria-label="学习笔记" aria-haspopup="dialog" onClick={() => openNotes()}>
              <Icon name="pencil" size={15} /><span>笔记</span>
            </button>
            {branch && <button type="button" className="learning-space-goal-path" aria-label="整理分支结论" aria-haspopup="dialog"
              onClick={() => setConclusionDraftScope(readingScope)}>整理结论</button>}
            <button type="button" className="knowledge-cards-entry" onClick={() => knowledge.showIndex()} aria-haspopup="dialog">
              <Icon name="book" size={15} /><span>知识卡片</span>
            </button>
            <BranchNavigator key={`branches.${readingScope}`} goalID={goal.id} stepID={step.id} stageTitle={stage}
              userID={readingPositions.userID} conversationID={goal.conversation_id} current={branch}
              onOpen={visitBranch} onUnauthorized={onUnauthorized} />
            <button type="button" className="learning-space-goal-path" aria-label={`查看学习路径：${goal.title}`} onClick={onOpenPath}>
              <Icon name="route" size={15} /><span>路径</span>
            </button>
            {!branch && (nextStage ? (
              <button type="button" className="learning-space-next" title={nextStage.title}
                aria-label={`${nextStage.label}：${nextStage.title}`} onClick={() => {
                  nextStage.open()
                  stageButton.current?.focus({ preventScroll: true })
                }}>
                <span>{nextStage.label}</span><Icon name="arrowRight" size={15} />
              </button>
            ) : !retired && (completed ? (
              goal.pending_milestones?.length && goal.steps.every(item => item.completed)
                ? <button type="button" className="learning-space-next" onClick={onOpenPath}>规划下一段<Icon name="arrowRight" size={15} /></button>
                : <span className="learning-space-completed"><Icon name="check" size={15} />已完成</span>
            ) : (
              <button type="button" className="learning-space-complete" onClick={onComplete} disabled={completing || streaming}>
                <Icon name="check" size={15} /><span>{completing ? '保存中…' : '完成阶段'}</span>
              </button>
            )))}
          </div>
        </div>
        {historicalVersion !== undefined && <p className="learning-space-history-note">历史路径 · 第 {historicalVersion} 版</p>}
        {!branch && <StageConclusionSummary key={readingScope} goalID={goal.id} stepID={step.id} revision={conclusionsRevision}
          selectedID={selectedConclusionID} disabled={streaming || loading || recovering}
          onContinue={continueFromConclusion} onUnauthorized={onUnauthorized}
          onOrigin={item => onOpenNoteOrigin(item.origin)} onResultOrigin={focusOriginalMessage} />}
        {!branch && <div className="learning-space-task-detail" id="learning-stage-details" hidden={!stageOpen}>
          {titleClipped && <strong>{stage}</strong>}
          <p>{step.description}</p>
          {displayedMessages.length > 0 && <div className="learning-space-detail-actions">
            <button type="button" disabled={streaming || loading} onClick={startLesson}>请看山讲解这一阶段</button>
          </div>}
        </div>}
      </header>
      {reviewID && <LearningReview key={`${reviewID}:${goal.id}:${nodeID}:${reviewRevision}`} taskID={reviewID} goalID={goal.id} stepID={nodeID}
        onUnauthorized={onUnauthorized} onQuestion={addReviewQuestion} onResultOrigin={focusOriginalMessage} onExit={() => {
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
              {branch ? firstBranchQuestion ? <>
                <p className="branch-start-question">分支首问等待发送。</p>
                <button type="button" className="primary" disabled={streaming || openingBranch} onClick={() =>
                  send(firstBranchQuestion.title, { requestID: branchFirstRequestID(firstBranchQuestion.id) })}>
                  发送分支首问<Icon name="arrowRight" size={15} />
                </button>
              </> : <p className="branch-start-question">从这个问题接着问，或先回顾原提问。</p> : <>
                <p>{step.description}</p>
                <button type="button" className="primary" disabled={streaming} onClick={startLesson}>开始这一阶段<Icon name="arrowRight" size={15} /></button>
              </>}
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
                const linkedBranch = children?.parent === nodeID && children.items.find(item => item.source_id === message.id)
                const question = questionsByRequest.get(message.request_id)
                const evidenceForID = question?.evidence_for_id
                const evidenceKind = question?.excerpt_id ? 'quiz' : question?.conclusion_status === 'pending' ? 'conclusion' : undefined
                const result = message.learning_result
                const canRecord = assistant && message.status === 'completed' && message.step_id === nodeID
                return (
                  <div key={messageKey} data-message-key={messageKey} data-message-id={message.id} tabIndex={-1}>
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
                          {message.source_status === 'unavailable' && <span className="learning-space-source-status">本轮知乎参考资料暂不可用</span>}
                          {message.request_id === emptySourcesFor && !message.sources.length && <span>这次检索暂无可用参考资料</span>}
                          {message.content && message.status !== 'streaming' && <CopyButton label="复制回复" getText={() => message.content} />}
                          {message.status === 'completed' && message.content.trim() &&
                            <button type="button" className="learning-note-link" onClick={() => excerptMessage(message)}>摘到笔记</button>}
                          {message.status === 'completed' && message.content.trim() && <button type="button" className="knowledge-cards-save" disabled={!card && !!knowledge.mutation}
                              onClick={() => card ? knowledge.showCard(card.id) : void knowledge.save(message.id)}>
                              <Icon name={card ? 'check' : 'plus'} size={14} />
                              {card ? '查看卡片' : knowledge.mutation?.kind === 'save' && knowledge.mutation.messageID === message.id ? '正在保存…' : '保存为知识卡片'}
                            </button>}
                        </div>
                      )}
                      {canRecord && (evidenceKind || evidenceForID || result) && <div className="learning-result-action">
                        {evidenceKind && <button type="button" className="learning-note-link" disabled={streaming || loading || recovering}
                          onClick={() => setEvidenceDialog({ scope: readingScope, kind: evidenceKind, question: message })}>
                          {evidenceLabels[evidenceKind]}
                        </button>}
                        {evidenceForID && <>
                          <button type="button" className="learning-note-link" onClick={() => focusOriginalMessage(evidenceForID)}>
                            回看题目
                          </button>
                          <button type="button" className="learning-note-link" disabled={streaming || loading || recovering}
                            onClick={() => setResultDialog({ scope: readingScope, feedbackID: message.id })}>确认学习结果</button>
                        </>}
                        {result && <button type="button" className="learning-note-link" onClick={() => focusOriginalMessage(result.feedback_id)}>
                          {resultLabels[result.status]} · 回看结果对话
                        </button>}
                      </div>}
                      {!assistant && message.step_id === nodeID && message.id !== `${message.request_id}-user` && (
                        <button type="button" className="text-button branch-message-action" disabled={openingBranch} onClick={() => {
                          if (linkedBranch) visitBranch(linkedBranch.id)
                          else void openQuestionBranch({ source_id: message.id })
                        }}><Icon name="route" size={14} />{linkedBranch ? '继续分支' : '开个分支'}</button>
                      )}
                      {!assistant && message.status === 'completed' && message.content.trim() && message.id !== `${message.request_id}-user` &&
                        <button type="button" className="learning-note-link branch-message-action" onClick={() => excerptMessage(message)}>摘到笔记</button>}
                      {!assistant && message.excerpt_id && message.step_id && message.id !== `${message.request_id}-user` &&
                        <button type="button" className="learning-note-link branch-message-action" onClick={() => {
                          const stepID = message.step_id ?? nodeID
                          onOpenNote({ rootID: message.is_branch ? step.id : stepID, nodeID: stepID, excerptID: message.excerpt_id })
                        }}>回看自测摘录</button>}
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
      {!recovering && replyingInAnotherStage && <p className="learning-space-recovery" role="status">看山正在另一处回复。回复结束后可以继续提问。</p>}
      {error && (!errorStepID || errorStepID === nodeID) && (
        <div className="learning-space-error" role="alert">
          {error}
          {!historyLoaded && <button type="button" onClick={() => void conversationSession.load()}>重新读取</button>}
        </div>
      )}
      {prefillError && <p className="learning-space-error" role="status">{prefillError}</p>}
      {resultNotice && <p className="learning-space-recovery" role="status">{resultNotice}</p>}
      {branchError && <p className="learning-space-error" role="alert">{branchError}</p>}
      {openingBranch && <p className="learning-space-recovery" role="status">正在开分支…</p>}
      {!streaming && retryMessage && retryMessage.request_id !== editingQuiz?.requestID && (
        <div className="learning-space-retry">
          <span>继续刚才未完成的回复</span>
          <button type="button" onClick={() => send(retryMessage.content, { retry: retryMessage })}>重试这一轮</button>
        </div>
      )}
      <ChatComposer key={`${draftKey}:${editingQuiz ? 'quiz' : 'chat'}`} inputRef={composerInput}
        draft={editingQuiz?.prompt ?? draft} loading={loading} streaming={streaming} recovering={recovering}
        replyReference={replyReference} onRemoveReference={() => updateDraft(draft, null)}
        quiz={editingQuiz && { title: editingQuiz.title, preview: editingQuiz.preview, retrying: !!editingQuiz.requestID,
          onExit: () => { updateQuiz(); requestAnimationFrame(() => composerInput.current?.focus({ preventScroll: true })) } }}
        onChange={editingQuiz ? prompt => updateQuiz({ ...editingQuiz, prompt }) : updateDraft}
        onPrefill={prefill} onSend={editingQuiz ? sendQuiz : sendQuestion} onPause={() => conversationSession.pause()}
        onOpenBranch={() => void openQuestionBranch({ question: draft })} openingBranch={openingBranch} />
      <KnowledgeCards goal={goal} branch={branch} state={knowledge} onUnauthorized={onUnauthorized} onExcerpt={card =>
        openNotes({ kind: 'card', id: card.id, title: card.title, text: card.content,
          citations: card.sources.map((source, index) => ({ number: index + 1, source })) })} />
      <LearningNotes key={`note.${readingScope}`} userID={readingPositions.userID} goalID={goal.id} nodeID={nodeID}
        title={branch?.title ?? stage} branch={!!branch} request={activeNotePanel?.request} focusExcerptID={activeNotePanel?.excerptID}
        onEdit={() => openNotes()} onDismiss={() => setNotePanel(undefined)} onUnauthorized={onUnauthorized}
        onOrigin={visitNoteOrigin} onOpenNote={onOpenNote}
        onResultOrigin={id => requestAnimationFrame(() => focusOriginalMessage(id))}
        onConclusionsChanged={() => setConclusionsRevision(revision => revision + 1)}
        onExcerptQuestion={prepareExcerptQuestion}
        onContinueConclusion={streaming || loading || recovering ? undefined : continueFromConclusion} />
      {evidenceDialog?.scope === readingScope && <LearningEvidenceDialog key={evidenceDialog.question.id}
        userID={readingPositions.userID} question={evidenceDialog.question} kind={evidenceDialog.kind}
        onClose={() => setEvidenceDialog(undefined)} onSend={(content, requestID) =>
          !!send(content, { requestID, evidenceForID: evidenceDialog.question.id })} />}
      {resultDialog?.scope === readingScope && <ConfirmLearningResultDialog key={resultDialog.feedbackID}
        conversationID={goal.conversation_id} feedbackID={resultDialog.feedbackID} onUnauthorized={onUnauthorized}
        onClose={() => setResultDialog(undefined)} onSaved={(saved, conclusionID) => {
          setResultDialog(undefined)
          if (conclusionID) onSelectConclusion(conclusionID)
          setConclusionsRevision(value => value + 1)
          if (reviewID && saved.review_id === reviewID) setReviewRevision(value => value + 1)
          setResultNotice(saved.review_id && saved.status === 'needs_practice' ? '结果已记回，已加入薄弱点复习。' : `结果已记回，标为${resultLabels[saved.status]}。`)
          void conversationSession.load()
        }} />}
      {branch && conclusionDraftScope === readingScope && <ConclusionDraftDialog key={readingScope} goalID={goal.id} userID={readingPositions.userID}
        branchID={branch.id} branchTitle={branch.title} onUnauthorized={onUnauthorized}
        onClose={() => setConclusionDraftScope(undefined)} onSaved={saved => {
          setConclusionDraftScope(undefined)
          if (conversation.current) rememberReading(conversation.current)
          onSelectConclusion(saved.id)
        }} />}
    </section>
  )
}
