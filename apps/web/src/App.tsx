import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import {
  api,
  APIError,
  SessionChangedError,
  ensureSession,
  errorMessage,
  getSessionRevision,
  listPathVersions,
  restoreSession,
  subscribeSessionReset,
  type CompanionState,
  type Completion,
  type Goal,
  type Home,
  type PathVersion,
} from './api'
import { GoalForm } from './GoalForm'
import { LearningGoalContext, PathGoalList } from './GoalNavigation'
import { Cover, FootprintSummary, Progress, Roadmap } from './StudyOverview'
import { Icon } from './Icon'
import { navigation, Sidebar, MobilePartnerButton, PartnerDialog, viewFromURL, type View } from './WorkspaceNavigation'
import { Growth } from './Growth'
import { Learn } from './Learn'
import type { ConversationReading } from './conversationReading'
import { Memories } from './Memories'
import { ReviewTasks } from './ReviewTasks'
import { restoredReviewID } from './reviewTask'
import { companionDisplayState, useCompanion, type CompanionSettings } from './useCompanion'
import { CompanionGreeting } from './CompanionGreeting'
import { CompanionPreferences } from './CompanionPreferences'

const pendingKey = 'kanshan.pending-goal'

function readPending(): { title: string; key: string } | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(pendingKey) || 'null')
    return value && typeof value.title === 'string' && typeof value.key === 'string' ? value : null
  } catch {
    return null
  }
}

function savedSelection(key: 'goalID' | 'roadmapGoalID' | 'stepID'): string | null {
  const value = history.state?.kanshan?.[key]
  return typeof value === 'string' ? value : null
}

function savedPathVersion(): number | null {
  const version = history.state?.kanshan?.pathVersion
  return viewFromURL() === 'learn' && Number.isSafeInteger(version) && version > 0 ? version : null
}

function pathSelectionKey(goalID: string, stepID: string, version: number | null) {
  return JSON.stringify([goalID, stepID, version])
}

type HistoricalLesson = { key: string; path?: PathVersion; error?: string }

export function App() {
  const [view, setView] = useState<View>(viewFromURL)
  const [home, setHome] = useState<Home | null>(null)
  const [goalID, setGoalID] = useState(() => savedSelection('goalID'))
  const [roadmapGoalID, setRoadmapGoalID] = useState(() => savedSelection('roadmapGoalID'))
  const [stepID, setStepID] = useState(() => savedSelection('stepID'))
  const [selectedVersion, setSelectedVersion] = useState(savedPathVersion)
  const [historicalLesson, setHistoricalLesson] = useState<HistoricalLesson | null>(null)
  const [reviewID, setReviewID] = useState(() => restoredReviewID(history.state, viewFromURL()))
  const [title, setTitle] = useState(() => readPending()?.title || '')
  const [newGoalOpen, setNewGoalOpen] = useState(() => !!readPending())
  const [goalFocus, setGoalFocus] = useState(0)
  const [partnerOpen, setPartnerOpen] = useState(false)
  const [creating, setCreating] = useState(false)
  const [completing, setCompleting] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [goalError, setGoalError] = useState('')
  const [syncError, setSyncError] = useState('')
  const [notice, setNotice] = useState('')
  const [nextStage, setNextStage] = useState<{ goalID: string; stepID: string } | null>(null)
  const [state, setState] = useState<CompanionState>('idle')
  const [focusVersion, setFocusVersion] = useState(() => window.kanshanDesktop && viewFromURL() === 'learn' ? 1 : 0)
  const [promptRequest, setPromptRequest] = useState<{ id: number; text: string }>()
  const pending = useRef(readPending())
  const promptID = useRef(0)
  const goalInput = useRef<HTMLTextAreaElement>(null)
  const workspace = useRef<HTMLElement>(null)
  const learningGoalTrigger = useRef<HTMLButtonElement>(null)
  const restoreGoalFocus = useRef(false)
  const conversationReading = useRef(new Map<string, ConversationReading>())
  const previousView = useRef(view)
  const focusSettings = useRef(false)
  const handledGoalFocus = useRef(0)
  const initialization = useRef(0)
  const homeRequest = useRef(0)
  const mounted = useRef(true)
  const navigationVersion = useRef(0)
  const sessionRecovery = useRef<Promise<void> | null>(null)
  const continuationRequest = useRef(0)
  const renderedSession = getSessionRevision()
  const goal = home?.goals.find(item => item.id === goalID) || home?.goals.find(item => item.id === home.current_goal_id) || null
  const roadmapGoal = home?.goals.find(item => item.id === roadmapGoalID) || goal
  const nextStep = goal?.steps.find(item => !item.completed)
  const selectedStep = goal?.steps.find(item => item.id === stepID)
  const historyGoalID = view === 'learn' && goal && goal.id === goalID && stepID && (selectedVersion !== null || !selectedStep) ? goal.id : null
  const historyKey = historyGoalID && stepID ? pathSelectionKey(historyGoalID, stepID, selectedVersion) : null
  const historyResult = historyKey && historicalLesson?.key === historyKey ? historicalLesson : null
  const historicalPath = historyResult?.path
  const lessonGoal = goal && historicalPath ? { ...goal, path_version: historicalPath.version, steps: historicalPath.steps } : goal
  const step = historyKey ? historicalPath?.steps.find(item => item.id === stepID) : selectedStep || nextStep || goal?.steps[0]
  const today = new Date()

  const showView = useCallback((next: View) => {
    navigationVersion.current += 1
    setView(next)
    setPartnerOpen(false)
    setError('')
    setNotice('')
    setNextStage(null)
    setPromptRequest(undefined)
    setReviewID(null)
    setState('idle')
  }, [])

  const navigate = useCallback((next: View) => {
    if (viewFromURL() !== next) {
      const url = new URL(location.href)
      url.searchParams.delete('date')
      if (next === 'home') url.searchParams.delete('tab')
      else url.searchParams.set('tab', next)
      history.pushState(null, '', url)
    }
    showView(next)
  }, [showView])

  const resetSessionUI = useCallback(() => {
    initialization.current += 1
    homeRequest.current += 1
    setHome(null)
    setGoalID(null)
    setRoadmapGoalID(null)
    setStepID(null)
    setSelectedVersion(null)
    setHistoricalLesson(null)
    setTitle('')
    setNewGoalOpen(false)
    setGoalError('')
    setSyncError('')
    setCreating(false)
    setCompleting(false)
    pending.current = null
    restoreGoalFocus.current = false
    conversationReading.current = new Map()
    try {
      sessionStorage.removeItem(pendingKey)
      for (const key of Object.keys(sessionStorage)) {
        if (key.startsWith('kanshan.draft.')) sessionStorage.removeItem(key)
      }
    } catch { /* Recovery also works when draft storage is unavailable. */ }
    history.replaceState({ ...history.state, kanshan: { goalID: null, roadmapGoalID: null, stepID: null, reviewID: null, pathVersion: null } }, '')
    navigate('home')
    setNotice('正在重新建立本次访问…')
    setLoading(true)
  }, [navigate])

  useEffect(() => subscribeSessionReset(resetSessionUI), [resetSessionUI])

  useEffect(() => {
    const restore = () => {
      const review = restoredReviewID(history.state, viewFromURL())
      setGoalID(savedSelection('goalID'))
      setRoadmapGoalID(savedSelection('roadmapGoalID'))
      setStepID(savedSelection('stepID'))
      setSelectedVersion(savedPathVersion())
      setHistoricalLesson(null)
      showView(viewFromURL())
      setReviewID(review)
    }
    window.addEventListener('popstate', restore)
    return () => window.removeEventListener('popstate', restore)
  }, [showView])

  useEffect(() => {
    if (previousView.current !== view) {
      const heading = view === 'settings' && focusSettings.current ? document.getElementById('companion-settings-title') : null
      const destination = heading ?? workspace.current
      focusSettings.current = false
      destination?.focus({ preventScroll: true })
      previousView.current = view
    }
    window.scrollTo(0, 0)
  }, [view])

  useEffect(() => {
    if (!home) return
    history.replaceState({ ...history.state, kanshan: {
      goalID: goal?.id ?? null, roadmapGoalID, stepID, reviewID: view === 'learn' ? reviewID : null,
      pathVersion: view === 'learn' ? selectedVersion : null,
    } }, '')
  }, [home, goal?.id, roadmapGoalID, stepID, reviewID, selectedVersion, view])

  useEffect(() => {
    if (!restoreGoalFocus.current) return
    restoreGoalFocus.current = false
    const destination = learningGoalTrigger.current ?? workspace.current
    if (view === 'learn') destination?.focus({ preventScroll: true })
  }, [goal?.id, view])

  useEffect(() => {
    if (goalInput.current && goalFocus !== handledGoalFocus.current) {
      handledGoalFocus.current = goalFocus
      goalInput.current.focus()
    }
  }, [goalFocus, newGoalOpen, view, loading])

  function newGoal() {
    navigate('home')
    setNewGoalOpen(true)
    setGoalFocus(value => value + 1)
  }

  const loadHome = useCallback(async (preferred?: string, version = navigationVersion.current) => {
    const request = ++homeRequest.current
    const revision = getSessionRevision()
    const data = await api<Home>('/home')
    if (!mounted.current || request !== homeRequest.current || revision !== getSessionRevision()) return
    const preferredGoalID = version === navigationVersion.current ? preferred : undefined
    setHome(data)
    setSyncError('')
    setGoalID(previous => (
      preferredGoalID ||
      (data.goals.some(item => item.id === previous) ? previous : data.current_goal_id)
    ))
    return data
  }, [])

  const recoverSession = useCallback(async (cause: unknown): Promise<void> => {
    if (cause instanceof SessionChangedError) return
    if (!(cause instanceof APIError) || cause.status !== 401) throw cause
    if (cause.sessionRevision !== getSessionRevision() || sessionRecovery.current) {
      if (sessionRecovery.current) await sessionRecovery.current
      return
    }
    const restoring = restoreSession(cause)
    const revision = getSessionRevision()
    const recovery = (async () => {
      try {
        await restoring
        if (!mounted.current || revision !== getSessionRevision()) return
        // One Home reread only. Another 401 is a reconnect error, not another identity refresh.
        await loadHome()
        if (mounted.current && revision === getSessionRevision()) setNotice('本次访问已重新建立，请选择学习目标。')
      } catch (failure) {
        if (mounted.current && revision === getSessionRevision()) {
          setError(errorMessage(failure))
          setNotice('')
        }
        throw failure
      } finally {
        if (mounted.current && revision === getSessionRevision()) setLoading(false)
      }
    })()
    sessionRecovery.current = recovery
    try { await recovery } finally { if (sessionRecovery.current === recovery) sessionRecovery.current = null }
  }, [loadHome])

  useEffect(() => {
    if (!historyGoalID || !stepID || !historyKey || historyResult) return
    const request = new AbortController()
    void listPathVersions(historyGoalID, request.signal).then(versions => {
      if (request.signal.aborted) return
      const path = versions.find(item => (selectedVersion === null || item.version === selectedVersion) && item.steps.some(stage => stage.id === stepID))
      setHistoricalLesson(path ? { key: historyKey, path } : { key: historyKey, error: '找不到这段学习记录。' })
    }).catch(async cause => {
      if (request.signal.aborted) return
      try { await recoverSession(cause) } catch (failure) {
        if (!request.signal.aborted) setHistoricalLesson({ key: historyKey, error: errorMessage(failure) })
      }
    })
    return () => request.abort()
  }, [historyGoalID, stepID, historyKey, historyResult, selectedVersion, recoverSession])

  const companion = useCompanion({
    active: !!home,
    greetingEligible: view === 'home' && !loading && !!home && !error && !syncError && !creating && !completing && !partnerOpen,
    onUnauthorized: recoverSession,
  })
  const displayState = companionDisplayState(state, companion.settings)

  useEffect(() => {
    if (companion.settings && !companion.settings.resting) setState(previous => previous === 'sleepy' ? 'idle' : previous)
  }, [companion.settings?.resting])

  async function updateCompanion(patch: Partial<CompanionSettings>) {
    const session = getSessionRevision()
    const result = await companion.update(patch)
    if (!mounted.current || session !== getSessionRevision()) return null
    if (result && patch.resting === false && !result.resting) setState(previous => previous === 'sleepy' ? 'idle' : previous)
    return result
  }

  const initialize = useCallback(async () => {
    const request = ++initialization.current
    setLoading(true)
    setError('')
    setSyncError('')
    setPromptRequest(undefined)
    try {
      await ensureSession()
      if (request !== initialization.current || !mounted.current) return
      await loadHome()
    } catch (cause) {
      try { await recoverSession(cause) } catch (failure) {
        if (mounted.current && request === initialization.current) setError(errorMessage(failure))
      }
    } finally {
      if (mounted.current && request === initialization.current) setLoading(false)
    }
  }, [loadHome, recoverSession])

  useEffect(() => {
    mounted.current = true
    void initialize()
    return () => { mounted.current = false }
  }, [initialize])

  useEffect(() => (
    window.kanshanDesktop?.onQuestionRequested(() => {
      navigate('learn')
      setFocusVersion(previous => previous + 1)
    })
  ), [navigate])

  useEffect(() => {
    window.kanshanDesktop?.setCompanionState?.(state)
  }, [state])

  function selectGoal(id: string) {
    navigationVersion.current += 1
    setState('idle')
    setGoalID(id)
    setStepID(null)
    setSelectedVersion(null)
    setHistoricalLesson(null)
    setReviewID(null)
    setPromptRequest(undefined)
    setError('')
    setNotice('')
    setNextStage(null)
  }

  function beginLearning(selected?: string) {
    setStepID(selected || step?.id || null)
    setSelectedVersion(null)
    navigate('learn')
  }

  function openLesson(selectedGoal: string, selectedStep: string, selectedReview?: string, path?: PathVersion) {
    selectGoal(selectedGoal)
    setStepID(selectedStep)
    navigate('learn')
    setReviewID(selectedReview || null)
    if (path) {
      setSelectedVersion(path.version)
      setHistoricalLesson({ key: pathSelectionKey(selectedGoal, selectedStep, path.version), path })
    }
  }

  async function continueTo(selectedGoal: string, selectedStep: string, selectedReview?: string, minimumVersion = 1) {
    const request = ++continuationRequest.current
    const containsStage = (data: Home | null | undefined) => data?.goals.some(item =>
      item.id === selectedGoal && item.path_version >= minimumVersion && item.steps.some(stage => stage.id === selectedStep))
    let path: PathVersion | undefined
    if (!containsStage(home)) {
      const version = navigationVersion.current, session = getSessionRevision()
      const current = () => mounted.current && request === continuationRequest.current && version === navigationVersion.current && session === getSessionRevision()
      setError('')
      setNotice('正在确认学习阶段…')
      try {
        const data = await loadHome(undefined, version)
        if (!current()) return
        if (!data) {
          setNotice('')
          setError('学习进度已更新，请再次打开这个阶段。')
          return
        }
        if (!containsStage(data)) {
          const versions = data.goals.some(item => item.id === selectedGoal) ? await listPathVersions(selectedGoal) : []
          if (!current()) return
          path = versions.find(item => item.steps.some(stage => stage.id === selectedStep))
          if (!path) { setNotice(''); setError('找不到这段学习记录。'); return }
        }
      } catch (cause) {
        if (!current()) return
        try { await recoverSession(cause) } catch (failure) {
          if (current()) { setNotice(''); setError(errorMessage(failure)) }
        }
        return
      }
    }
    openLesson(selectedGoal, selectedStep, selectedReview, path)
  }

  function openPathVersion(selectedGoal: Goal, selectedStep: string, path: PathVersion) {
    if (path.version > selectedGoal.path_version) {
      void continueTo(selectedGoal.id, selectedStep, undefined, path.version)
      return
    }
    openLesson(selectedGoal.id, selectedStep, undefined, path)
  }

  function askForHelp() {
    if (!goal || !step) return
    navigate('learn')
    promptID.current += 1
    setPromptRequest({
      id: promptID.current,
      text: '我有点卡住了，请用更简单的方式讲解当前阶段，再给我一个容易理解的例子。',
    })
  }

  async function takeBreak() {
    if (!companion.settings || companion.saving) return
    navigationVersion.current += 1
    const version = navigationVersion.current, session = getSessionRevision()
    const resting = displayState !== 'sleepy'
    setNotice('正在保存陪伴设置…')
    setNextStage(null)
    const result = await updateCompanion({ resting })
    if (!mounted.current || version !== navigationVersion.current || session !== getSessionRevision()) return
    setNotice(result ? result.resting ? '歇一会儿吧，准备好时再恢复陪伴。' : '休息结束，可以继续学习。' : '休息设置未保存，请重试。')
    if (result && !result.resting) setFocusVersion(previous => previous + 1)
  }

  function openCompanionSettings() {
    if (view === 'settings') {
      document.getElementById('companion-settings-title')?.focus()
      return
    }
    focusSettings.current = true
    navigate('settings')
  }

  function dismissNotice() {
    navigationVersion.current += 1
    setNotice('')
    setNextStage(null)
  }

  function openRoadmap(id: string) {
    setRoadmapGoalID(id)
    navigate('roadmap')
  }

  async function refreshPath(id: string) {
    const navigation = navigationVersion.current
    const data = await loadHome()
    if (!data) throw new Error('学习进度正在更新，请再读取一次。')
    if (navigation !== navigationVersion.current || id !== goal?.id) return
    const updated = data.goals.find(item => item.id === id)
    setStepID(updated?.steps.find(item => !item.completed)?.id ?? null)
    setSelectedVersion(null)
    setHistoricalLesson(null)
  }

  async function createGoal(event: FormEvent) {
    event.preventDefault()
    const input = title.trim()
    if (!input || creating) return
    if (!pending.current || pending.current.title !== input) {
      pending.current = { title: input, key: crypto.randomUUID() }
    }
    try {
      sessionStorage.setItem(pendingKey, JSON.stringify(pending.current))
    } catch {
      // The in-memory request still preserves retries.
    }
    const requestVersion = navigationVersion.current
    const requestSession = getSessionRevision()
    setCreating(true)
    setGoalError('')
    setError('')
    setState('thinking')
    try {
      const created = await api<Goal>('/goals', {
        method: 'POST',
        headers: { 'Idempotency-Key': pending.current.key },
        body: JSON.stringify({ title: input }),
      })
      if (!mounted.current || requestSession !== getSessionRevision()) return
      const data = await loadHome(created.id, requestVersion)
      if (!mounted.current || requestSession !== getSessionRevision()) return
      pending.current = null
      try {
        sessionStorage.removeItem(pendingKey)
      } catch {
        // Optional request recovery storage.
      }
      setTitle('')
      setNewGoalOpen(false)
      if (requestVersion === navigationVersion.current) {
        if (data) {
          setStepID(null)
          setSelectedVersion(null)
          setHistoricalLesson(null)
          openRoadmap(created.id)
        }
        setState('curious')
      }
    } catch (cause) {
      if (requestSession !== getSessionRevision()) return
      try {
        await recoverSession(cause)
      } catch (failure) {
        if (!mounted.current || requestSession !== getSessionRevision()) return
        setGoalError(errorMessage(failure))
        if (requestVersion === navigationVersion.current) setState('encouraging')
      }
    } finally {
      if (mounted.current && requestSession === getSessionRevision()) setCreating(false)
    }
  }

  async function completeStep() {
    const activeStage = goal?.steps.find(item => item.id === step?.id)
    if (!goal || !activeStage || activeStage.completed || completing) return
    const completedGoal = goal
    const completedStep = activeStage
    const requestVersion = navigationVersion.current
    const requestSession = getSessionRevision()
    let saved = false
    setStepID(activeStage.id)
    setCompleting(true)
    setError('')
    setNotice('')
    setNextStage(null)

    function showCompletion(xp: number, following?: Goal['steps'][number]) {
      if (!mounted.current || requestVersion !== navigationVersion.current || requestSession !== getSessionRevision()) return
      setNextStage(following ? { goalID: completedGoal.id, stepID: following.id } : null)
      setState('happy')
      setNotice(`「${completedStep.title}」已完成，记录 ${xp} XP。${following ? '准备好就继续下一步。' : '这条学习路径已经走完了！'}`)
    }

    try {
      const path = `/goals/${encodeURIComponent(completedGoal.id)}/steps/${encodeURIComponent(completedStep.id)}/completion`
      const completion = await api<Completion>(path, { method: 'PUT' })
      if (!mounted.current || requestSession !== getSessionRevision()) return
      saved = true

      // Keep the confirmed stage complete even if refreshing the cumulative XP fails.
      setHome(previous => previous && ({
        ...previous,
        goals: previous.goals.map(item => item.id === completedGoal.id ? {
          ...item,
          steps: item.steps.map(stage => stage.id === completedStep.id ? { ...stage, completed: true } : stage),
        } : item),
      }))
      showCompletion(
        completion.xp_awarded,
        completedGoal.steps.find(item => !item.completed && item.id !== completedStep.id),
      )

      const data = await loadHome()
      const refreshedGoal = data?.goals.find(item => item.id === completedGoal.id)
      if (refreshedGoal) {
        showCompletion(completion.xp_awarded, refreshedGoal.steps.find(item => !item.completed))
      }
    } catch (cause) {
      if (requestSession !== getSessionRevision()) return
      try {
        if (cause instanceof APIError && cause.code === 'path_changed') await loadHome()
        await recoverSession(cause)
      } catch (failure) {
        if (!mounted.current || requestSession !== getSessionRevision()) return
        if (saved) setSyncError(errorMessage(failure))
        else if (requestVersion === navigationVersion.current) setError(errorMessage(failure))
      }
    } finally {
      if (mounted.current && requestSession === getSessionRevision()) setCompleting(false)
    }
  }

  const goalForm = <GoalForm title={title} onTitle={value => { setTitle(value); setGoalError('') }} onSubmit={createGoal} creating={creating}
    inputRef={goalInput} error={goalError} />
  const isLearning = view === 'learn' && !loading && !!step
  const learningGoalContext = view === 'learn' && home && goal && (
    <LearningGoalContext goal={goal} goals={home.goals} triggerRef={learningGoalTrigger} onSelect={id => {
      restoreGoalFocus.current = true
      selectGoal(id)
    }} />
  )
  const date = new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric', weekday: 'long' }).format(today)

  return (
    <div className={'app-shell' + (isLearning ? ' is-learning' : '')} data-view={view}>
      <a className="skip-link" href="#workspace">跳到学习内容</a>
      <Sidebar view={view} navigate={navigate} state={displayState} openPartner={() => setPartnerOpen(true)} />
      <main ref={workspace} className="main-content" id="workspace" tabIndex={-1}>
        {!isLearning && <header className="page-heading">
          <h1>{navigation.find(item => item.id === view)?.name}</h1>
          <div className="page-tools">
            {learningGoalContext || (<time dateTime={today.toLocaleDateString('en-CA')}><Icon name="calendar" size={16} />{date}</time>)}
            <MobilePartnerButton openPartner={() => setPartnerOpen(true)} />
          </div>
        </header>}

        {error && <div className="error" role="alert"><span>{error}</span>
          <button type="button" onClick={() => void initialize()}>{home ? '刷新进度' : '重新连接'}</button>
        </div>}
        {syncError && <div className="error" role="alert"><span>阶段已保存，累计经验暂未同步。{syncError}</span>
          <button type="button" disabled={loading} onClick={() => void initialize()}>重新同步</button>
        </div>}
        {notice && <div className="notice" role="status">
          <span>{notice}</span>
          {nextStage && <button onClick={() => continueTo(nextStage.goalID, nextStage.stepID)}>下一阶段<Icon name="arrowRight" size={14} /></button>}
          <button aria-label="关闭提示" onClick={dismissNotice}><Icon name="x" size={15} /></button>
        </div>}

        {loading ? <div className="workspace-loading" role="status"><span className="loading-mark" />正在读取学习进度…</div>
          : !home ? <section className="empty"><Icon name="book" size={30} /><h2>暂时没有连上学习空间</h2><p>重新连接后，可以继续上次的学习。</p></section>
          : <div className="view-content" key={view}>
            {view === 'home' && <div className="home-view">
              {companion.greeting && <CompanionGreeting greeting={companion.greeting} onDismiss={() => {
                companion.dismiss()
                requestAnimationFrame(() => workspace.current?.focus({ preventScroll: true }))
              }} onSettings={openCompanionSettings} onContinue={continueTo} />}
              <Cover goal={goal} onLearn={beginLearning} />
              {goal && <section className="home-path">
                <div className="section-heading">
                  <div className="section-label"><Icon name="route" /><h2>当前学习路径</h2></div>
                  <button type="button" className="text-button" onClick={() => openRoadmap(goal.id)}>完整路径<Icon name="arrowRight" size={15} /></button>
                </div>
                <h3>{goal.title}</h3><Progress goal={goal} />
              </section>}
              {home.goals.length > 0 && <ReviewTasks onUnauthorized={recoverSession} onOpen={task => void continueTo(task.goal_id, task.step_id, task.id)} />}
              {goal && <div className="section-heading new-goal-heading">
                <button type="button" className="disclosure" aria-expanded={newGoalOpen} aria-controls="create-goal-area"
                  onClick={() => { setNewGoalOpen(!newGoalOpen); if (!newGoalOpen) setGoalFocus(value => value + 1) }}>
                  <Icon name={newGoalOpen ? 'x' : 'plus'} size={17} />{newGoalOpen ? '收起新目标' : '新建学习目标'}
                </button>
              </div>}
              <div id="create-goal-area" hidden={!!goal && !newGoalOpen}>
                {(!goal || newGoalOpen) && goalForm}
              </div>
              {home.goals.length > 1 && <section className="other-goals">
                <div className="section-label"><Icon name="flag" /><h2>其他学习目标</h2></div>
                {home.goals.filter(item => item.id !== goal?.id).map(item =>
                  <button type="button" key={item.id} onClick={() => openRoadmap(item.id)}>
                    <strong>{item.title}</strong><span>{item.steps.filter(stage => stage.completed).length} / {item.steps.length} 个阶段</span><Icon name="chevronRight" size={15} />
                  </button>)}
              </section>}
              <FootprintSummary home={home} onOpen={() => navigate('growth')} />
            </div>}
            {view === 'roadmap' && (roadmapGoal
              ? <>
                {home.goals.length > 1 && <PathGoalList goals={home.goals} selectedID={roadmapGoal.id} onSelect={openRoadmap} />}
                <Roadmap key={roadmapGoal.id} goal={roadmapGoal} initialStepID={roadmapGoal.id === goal?.id ? stepID : null}
                  onLearn={id => openLesson(roadmapGoal.id, id)} onNew={newGoal}
                  onLearnHistory={(id, path) => openPathVersion(roadmapGoal, id, path)}
                  onPathChanged={() => refreshPath(roadmapGoal.id)} onUnauthorized={recoverSession} />
              </>
              : <><div className="empty-intro"><Icon name="route" size={26} /><div><h2>第一条路径，从目标开始</h2><p>生成后，你可以在这里选择阶段、查看进度。</p></div></div>{goalForm}</>)}
            {view === 'learn' && (lessonGoal && step
              ? <Learn key={lessonGoal.conversation_id} readingPositions={conversationReading.current}
                onOpenPartner={() => setPartnerOpen(true)} focusVersion={focusVersion} promptRequest={promptRequest}
                reviewID={reviewID} onExitReview={() => { navigationVersion.current += 1; setReviewID(null) }}
                headerLeading={<MobilePartnerButton openPartner={() => setPartnerOpen(true)} />}
                goalContext={learningGoalContext} onOpenPath={() => openRoadmap(lessonGoal.id)}
                goal={lessonGoal} step={step} onState={next => { if (renderedSession === getSessionRevision()) setState(next) }} onUnauthorized={recoverSession}
                historicalVersion={historicalPath?.version} retired={!!historicalPath && !selectedStep}
                completing={completing} onComplete={() => void completeStep()}
                onRestCommitted={() => { if (renderedSession === getSessionRevision()) companion.refresh(true) }} />
              : historyGoalID ? <section className="empty" aria-label="历史阶段">
                {historyResult?.error ? <><p role="alert">{historyResult.error}</p>
                  <button className="secondary" onClick={() => setHistoricalLesson(null)}>重新读取历史阶段</button>
                  <button className="text-button" onClick={() => openRoadmap(historyGoalID)}>返回学习路径</button></>
                  : <p role="status">正在读取历史阶段…</p>}
              </section>
              : <section className="empty"><Icon name="book" size={31} /><h2>开启第一段学习对话</h2>
                <p>先定一个目标，再跟看山一起开始第一阶段。</p>
                <button className="primary" onClick={newGoal}>创建学习目标<Icon name="arrowRight" size={16} /></button></section>)}
            {view === 'growth' && <Growth home={home} onContinue={continueTo} onCreateGoal={newGoal} onUnauthorized={recoverSession} />}
            {view === 'settings' && <>
              <CompanionPreferences settings={companion.settings} loading={companion.loading} saving={companion.saving} error={companion.error}
                onUpdate={updateCompanion} onRefresh={() => companion.refresh()} />
              <Memories onUnauthorized={recoverSession} hasGoals={home.goals.length > 0} onOpenLearning={goal ? () => beginLearning() : newGoal} />
            </>}
          </div>}
      </main>
      {partnerOpen && <PartnerDialog state={displayState} hasGoal={!!goal && !!step} busy={creating || state === 'thinking'} restBusy={companion.saving || !companion.settings}
        onClose={() => setPartnerOpen(false)} onHelp={askForHelp} onRest={() => void takeBreak()} onSettings={openCompanionSettings} />}
    </div>
  )
}
