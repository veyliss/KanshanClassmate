import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import {
  api,
  APIError,
  ensureSession,
  errorMessage,
  type CompanionState,
  type Completion,
  type Goal,
  type Home,
} from './api'
import { Companion } from './Companion'
import { Growth } from './Growth'
import { Learn } from './Learn'
import { Memories } from './Memories'

type View = 'home' | 'roadmap' | 'learn' | 'growth' | 'settings'

const navigation: { id: View; name: string; short: string; path: string }[] = [
  {
    id: 'home',
    name: '今日学习',
    short: '今日',
    path: 'M3 10 12 3l9 7v10a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1Z',
  },
  {
    id: 'roadmap',
    name: '学习路径',
    short: '路径',
    path: 'M8 4h12M8 12h9M8 20h12M3 4h.01M3 12h.01M3 20h.01',
  },
  {
    id: 'learn',
    name: '学习空间',
    short: '学习',
    path: 'M12 5v16M12 5C9 3 5 3 2 4v15c3-1 7-1 10 2 3-3 7-3 10-2V4c-3-1-7-1-10 1Z',
  },
  {
    id: 'growth',
    name: '成长记录',
    short: '成长',
    path: 'M4 20h16M6 15v-3M12 15V8M18 15V4',
  },
  {
    id: 'settings',
    name: '记忆管理',
    short: '记忆',
    path: 'M5 3h14v18H5ZM9 7h6M9 11h6M9 15h3',
  },
]
const pendingKey = 'kanshan.pending-goal'
const suggestions = ['从零理解 RAG', '学会 Go 并发编程', '入门机器学习']

function readPending(): { title: string; key: string } | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(pendingKey) || 'null')
    return value && typeof value.title === 'string' && typeof value.key === 'string' ? value : null
  } catch {
    return null
  }
}

function Progress({ goal }: { goal: Goal }) {
  const completed = goal.steps.filter(item => item.completed).length

  return (
    <div className="goal-progress">
      <div>
        <span>学习进度</span>
        <span>
          {completed}
          <span className="progress-divider"> / {goal.steps.length} 个阶段</span>
        </span>
      </div>
      <progress value={completed} max={goal.steps.length} aria-label={`${goal.title}的学习进度`} />
    </div>
  )
}

export function App() {
  const [view, setView] = useState<View>(() => (
    new URLSearchParams(location.search).get('tab') === 'learn' ? 'learn' : 'home'
  ))
  const [home, setHome] = useState<Home | null>(null)
  const [goalID, setGoalID] = useState<string | null>(null)
  const [stepID, setStepID] = useState<string | null>(null)
  const [title, setTitle] = useState(() => readPending()?.title || '')
  const [newGoalOpen, setNewGoalOpen] = useState(() => !!readPending())
  const [creating, setCreating] = useState(false)
  const [completing, setCompleting] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [syncError, setSyncError] = useState('')
  const [notice, setNotice] = useState('')
  const [nextStage, setNextStage] = useState<{ goalID: string; stepID: string } | null>(null)
  const [state, setState] = useState<CompanionState>('idle')
  const [focusVersion, setFocusVersion] = useState(0)
  const [promptRequest, setPromptRequest] = useState<{ id: number; text: string }>()
  const pending = useRef(readPending())
  const promptID = useRef(0)
  const goalInput = useRef<HTMLTextAreaElement>(null)
  const mounted = useRef(true)
  const navigationVersion = useRef(0)
  const goal = home?.goals.find(item => item.id === goalID) || null
  const nextStep = goal?.steps.find(item => !item.completed)
  const step = goal?.steps.find(item => item.id === stepID) || nextStep || goal?.steps[0]
  const today = new Date()

  const navigate = useCallback((next: View) => {
    navigationVersion.current += 1
    setView(next)
    setError('')
    setNotice('')
    setNextStage(null)
    setPromptRequest(undefined)
    setState('idle')
  }, [])

  const loadHome = useCallback(async (preferred?: string) => {
    const data = await api<Home>('/home')
    if (!mounted.current) return
    setHome(data)
    setSyncError('')
    setGoalID(previous => (
      preferred || (data.goals.some(item => item.id === previous) ? previous : data.current_goal_id)
    ))
    return data
  }, [])

  const recoverSession = useCallback(async (cause: unknown) => {
    if (cause instanceof APIError && cause.status === 401) {
      await ensureSession(true)
      setGoalID(null)
      setStepID(null)
      navigate('home')
      await loadHome()
      if (mounted.current) setNotice('本次访问已重新建立，请选择学习目标。')
    } else {
      throw cause
    }
  }, [loadHome, navigate])

  const initialize = useCallback(async () => {
    setLoading(true)
    setError('')
    setSyncError('')
    setPromptRequest(undefined)
    try {
      await ensureSession()
      await loadHome()
    } catch (cause) {
      if (mounted.current) setError(errorMessage(cause))
    } finally {
      if (mounted.current) setLoading(false)
    }
  }, [loadHome])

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
    if (!window.kanshanDesktop) return
    const channel = new BroadcastChannel('kanshan-companion')
    channel.postMessage(state)
    return () => channel.close()
  }, [state])

  function selectGoal(id: string) {
    navigationVersion.current += 1
    setGoalID(id)
    setStepID(null)
    setPromptRequest(undefined)
    setError('')
    setNotice('')
    setNextStage(null)
  }

  function beginLearning(selected?: string) {
    setStepID(selected || step?.id || null)
    navigate('learn')
  }

  function continueTo(selectedGoal: string, selectedStep: string) {
    selectGoal(selectedGoal)
    setStepID(selectedStep)
    navigate('learn')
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

  function takeBreak() {
    navigationVersion.current += 1
    if (state === 'sleepy') {
      setState('idle')
      setNotice('')
      setFocusVersion(previous => previous + 1)
      return
    }
    setState('sleepy')
    setNotice('歇一会儿吧。已经保存的对话和学习进度，回来都在。')
    setNextStage(null)
  }

  function dismissNotice() {
    navigationVersion.current += 1
    setNotice('')
    setNextStage(null)
  }

  function chooseSuggestion(suggestion: string) {
    setTitle(suggestion)
    goalInput.current?.focus()
  }

  function openRoadmap(id: string) {
    selectGoal(id)
    navigate('roadmap')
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
    setCreating(true)
    setError('')
    setState('thinking')
    try {
      const created = await api<Goal>('/goals', {
        method: 'POST',
        headers: { 'Idempotency-Key': pending.current.key },
        body: JSON.stringify({ title: input }),
      })
      const data = await loadHome(created.id)
      if (data) {
        pending.current = null
        try {
          sessionStorage.removeItem(pendingKey)
        } catch {
          // Optional request recovery storage.
        }
        setTitle('')
        setStepID(null)
        setNewGoalOpen(false)
        navigate('roadmap')
        setState('curious')
      }
    } catch (cause) {
      try {
        await recoverSession(cause)
      } catch (failure) {
        setError(errorMessage(failure))
        setState('encouraging')
      }
    } finally {
      if (mounted.current) setCreating(false)
    }
  }

  async function completeStep() {
    if (!goal || !step || step.completed || completing) return
    const completedGoal = goal
    const completedStep = step
    const requestVersion = navigationVersion.current
    let saved = false
    setStepID(step.id)
    setCompleting(true)
    setError('')
    setNotice('')
    setNextStage(null)

    function showCompletion(xp: number, following?: Goal['steps'][number]) {
      if (!mounted.current || requestVersion !== navigationVersion.current) return
      setNextStage(following ? { goalID: completedGoal.id, stepID: following.id } : null)
      setState('happy')
      setNotice(`「${completedStep.title}」已完成，记录 ${xp} XP。${following ? '准备好就继续下一步。' : '这条学习路径已经走完了！'}`)
    }

    try {
      const path = `/goals/${encodeURIComponent(completedGoal.id)}/steps/${encodeURIComponent(completedStep.id)}/completion`
      const completion = await api<Completion>(path, { method: 'PUT' })
      if (!mounted.current) return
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
      try {
        await recoverSession(cause)
      } catch (failure) {
        if (!mounted.current) return
        if (saved) setSyncError(errorMessage(failure))
        else if (requestVersion === navigationVersion.current) setError(errorMessage(failure))
      }
    } finally {
      if (mounted.current) setCompleting(false)
    }
  }

  const goalForm = (
    <form className="goal-form" onSubmit={createGoal} aria-busy={creating}>
      <label htmlFor="goal">你想学会什么？</label>
      <textarea
        ref={goalInput}
        id="goal"
        value={title}
        onChange={event => setTitle(event.target.value)}
        maxLength={500}
        rows={3}
        disabled={creating}
        placeholder="比如，学会 Go 并发，做出自己的服务。"
        required
        aria-describedby="goal-hint"
      />
      <div className="goal-suggestions" aria-label="试试这些目标">
        {suggestions.map(suggestion => (
          <button
            type="button"
            key={suggestion}
            disabled={creating}
            onClick={() => chooseSuggestion(suggestion)}
          >
            {suggestion}
            <span aria-hidden="true">↗</span>
          </button>
        ))}
      </div>
      <div className="form-actions">
        <span id="goal-hint">拆成 3～5 个阶段，一次学懂一点。</span>
        <button type="submit" className="primary" disabled={creating || !title.trim()}>
          {creating ? '看山正在安排…' : '生成学习路径'}
          <span aria-hidden="true">{creating ? '…' : '→'}</span>
        </button>
      </div>
    </form>
  )

  const isLearning = view === 'learn' && goal && step

  return (
    <div className={'app-shell' + (isLearning ? ' is-learning' : '')} data-view={view}>
      <a className="skip-link" href="#workspace">跳到学习内容</a>
      <aside className="sidebar">
        <a
          className="brand"
          href="#home"
          onClick={event => {
            event.preventDefault()
            navigate('home')
          }}
        >
          看山同学
          <span>你的学习伙伴</span>
        </a>
        <nav aria-label="学习导航">
          {navigation.map(item => (
            <button
              type="button"
              key={item.id}
              aria-label={item.name}
              aria-current={view === item.id ? 'page' : undefined}
              onClick={() => navigate(item.id)}
            >
              <svg
                width="19"
                height="19"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.6"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
              >
                <path d={item.path} />
              </svg>
              <span className="nav-name">{item.name}</span>
              <span className="nav-short" aria-hidden="true">{item.short}</span>
            </button>
          ))}
        </nav>
        <div className="sidebar-footer">
          <span className="presence-dot" aria-hidden="true" />
          学习空间
          {home && <span className="sidebar-xp">{home.total_xp} XP</span>}
        </div>
      </aside>

      <main className="main-content" id="workspace" tabIndex={-1}>
        <header className="page-heading">
          <h1>{navigation.find(item => item.id === view)?.name}</h1>
          <time dateTime={today.toLocaleDateString('en-CA')}>
            {new Intl.DateTimeFormat('zh-CN', {
              month: 'long',
              day: 'numeric',
              weekday: 'short',
            }).format(today)}
          </time>
        </header>

        {error && (
          <div className="error" role="alert">
            {error}
            <button type="button" onClick={() => void initialize()}>
              {home ? '刷新进度' : '重新连接'}
            </button>
          </div>
        )}
        {syncError && (
          <div className="error" role="alert">
            阶段已保存，累计经验暂未同步。{syncError}
            <button type="button" disabled={loading} onClick={() => void initialize()}>
              重新同步
            </button>
          </div>
        )}
        {notice && (
          <div className="notice" role="status">
            <span>{notice}</span>
            {nextStage && (
              <button
                type="button"
                onClick={() => continueTo(nextStage.goalID, nextStage.stepID)}
              >
                下一阶段 →
              </button>
            )}
            <button
              className="dismiss-notice"
              type="button"
              aria-label="关闭提示"
              onClick={dismissNotice}
            >
              ×
            </button>
          </div>
        )}

        {loading && (
          <div className="workspace-loading" role="status">
            <span className="loading-mark" />
            正在找回你的学习进度…
          </div>
        )}
        {!loading && !home && (
          <section className="empty">
            <h2>暂时没有连上学习空间</h2>
            <p>重新连接后，就能继续查看你的学习记录。</p>
          </section>
        )}
        {!loading && home && (
          <div className="view-content" key={view}>
            {(view === 'roadmap' || view === 'learn') && home.goals.length > 0 && (
              <label className="goal-picker">
                当前目标
                <select value={goalID || ''} onChange={event => selectGoal(event.target.value)}>
                  {home.goals.map(item => (
                    <option key={item.id} value={item.id}>{item.title}</option>
                  ))}
                </select>
              </label>
            )}

            {view === 'home' && (
              <div className="home-view">
                <section className="intro">
                  <h2>{goal ? '接着上次，学一点。' : '今天，想学会什么？'}</h2>
                  <p>
                    {goal
                      ? '看山记得你的进度，下一步已经在这里。'
                      : '把想探索的知识告诉看山，一起找到第一步。'}
                  </p>
                </section>

                {goal && (
                  <section className="resume-learning" aria-labelledby="resume-title">
                    <div className="resume-context">
                      <span>{nextStep ? '下一阶段' : '已经走完的路径'}</span>
                      <span>{goal.title}</span>
                    </div>
                    <h2 id="resume-title">{nextStep?.title || '学过的知识，值得再看看。'}</h2>
                    <p className="resume-description">
                      {nextStep?.description || '所有阶段都已完成。回到学习空间，整理思路或继续追问。'}
                    </p>
                    <div className="resume-actions">
                      <button
                        type="button"
                        className="primary"
                        onClick={() => beginLearning(nextStep?.id || goal.steps[0]?.id)}
                      >
                        {nextStep ? '继续这一阶段' : '回顾学习'}
                        <span aria-hidden="true">→</span>
                      </button>
                      <button type="button" className="text-button" onClick={() => navigate('roadmap')}>
                        查看完整路径
                      </button>
                    </div>
                    <Progress goal={goal} />
                  </section>
                )}

                {goal ? (
                  <details
                    className="new-goal"
                    open={newGoalOpen}
                    onToggle={event => setNewGoalOpen(event.currentTarget.open)}
                  >
                    <summary>
                      <span>
                        <strong>开始一个新的探索</strong>
                        <span>有了新的好奇，随时出发。</span>
                      </span>
                      <span className="details-plus" aria-hidden="true">+</span>
                    </summary>
                    {goalForm}
                  </details>
                ) : (
                  <>
                    {goalForm}
                    <div className="learning-promises">
                      <div>
                        <span>小步向前</span>
                        <p>一个目标，拆成清晰的学习阶段。</p>
                      </div>
                      <div>
                        <span>有据可查</span>
                        <p>结合知乎内容，保留知识出处。</p>
                      </div>
                      <div>
                        <span>下次接着</span>
                        <p>记住学到哪里，也记住你的习惯。</p>
                      </div>
                    </div>
                  </>
                )}

                {home.goals.length > 1 && (
                  <section className="other-goals">
                    <h3>还在探索的目标</h3>
                    {home.goals.filter(item => item.id !== goalID).map(item => (
                      <button type="button" key={item.id} onClick={() => openRoadmap(item.id)}>
                        <span>{item.title}</span>
                        <span>
                          {item.steps.filter(stage => stage.completed).length} / {item.steps.length}
                          <span aria-hidden="true">↗</span>
                        </span>
                      </button>
                    ))}
                  </section>
                )}
              </div>
            )}

            {view === 'roadmap' && (
              goal ? (
                <section className="roadmap-view">
                  <div className="section-intro">
                    <h2>{goal.title}</h2>
                    <p>每个阶段都可以随时开始，也可以回来巩固。</p>
                  </div>
                  <Progress goal={goal} />
                  <ol className="roadmap">
                    {goal.steps.map((item, index) => {
                      const isCurrent = item.id === nextStep?.id

                      return (
                        <li
                          key={item.id}
                          className={item.completed ? 'completed' : isCurrent ? 'current' : ''}
                          aria-current={isCurrent ? 'step' : undefined}
                        >
                          <span
                            className="step-number"
                            aria-label={'第 ' + (index + 1) + ' 阶段' + (item.completed ? '，已完成' : '')}
                          >
                            {item.completed ? '✓' : String(index + 1).padStart(2, '0')}
                          </span>
                          <div className="step-body">
                            <span className="step-status">
                              {item.completed ? '已经学会' : isCurrent ? '接下来学' : '等待探索'}
                            </span>
                            <h3>{item.title}</h3>
                            <p>{item.description}</p>
                            <button
                              type="button"
                              className={isCurrent ? 'primary' : 'text-button'}
                              onClick={() => beginLearning(item.id)}
                            >
                              {item.completed ? '回顾这一阶段' : '学习这一阶段'}
                              <span aria-hidden="true">→</span>
                            </button>
                          </div>
                        </li>
                      )
                    })}
                  </ol>
                </section>
              ) : (
                <section className="empty">
                  <h2>从一个小目标开始</h2>
                  <p>看山会把它拆成一步步可以完成的任务。</p>
                  {goalForm}
                </section>
              )
            )}

            {view === 'learn' && (
              goal && step ? (
                <Learn
                  key={goal.conversation_id}
                  focusVersion={focusVersion}
                  promptRequest={promptRequest}
                  goal={goal}
                  step={step}
                  onState={setState}
                  onUnauthorized={recoverSession}
                  completing={completing}
                  onComplete={() => void completeStep()}
                />
              ) : (
                <section className="empty">
                  <h2>先告诉看山，你想学什么？</h2>
                  <p>有了目标，我们就能从第一步聊起。</p>
                  <button type="button" className="primary" onClick={() => navigate('home')}>
                    去创建目标
                    <span aria-hidden="true">→</span>
                  </button>
                </section>
              )
            )}

            {view === 'growth' && <Growth home={home} onContinue={continueTo} />}
            {view === 'settings' && <Memories onUnauthorized={recoverSession} />}
          </div>
        )}
      </main>

      <aside className="companion-rail" aria-label="看山陪伴">
        <div className="companion-presence">
          <span
            className={'presence-dot' + (state === 'thinking' ? ' is-thinking' : '')}
            aria-hidden="true"
          />
          {state === 'thinking' ? '看山正在思考' : state === 'sleepy' ? '陪你歇一会儿' : '看山在这里'}
        </div>
        <Companion state={state} />
        <div className="companion-context">
          {goal ? (
            <>
              <span className="eyebrow">一起在学</span>
              <h2>{goal.title}</h2>
              <p>{nextStep ? '下一步 · ' + nextStep.title : '每个阶段，都留下了你的足迹。'}</p>
              <Progress goal={goal} />
            </>
          ) : (
            <>
              <span className="eyebrow">你好，我是看山</span>
              <h2>学习这件事，<br />我们一起慢慢来。</h2>
              <p>告诉我你想学什么。遇到难的地方，就换一种讲法。</p>
            </>
          )}
        </div>
        {goal && (
          <div className="companion-actions">
            <button type="button" onClick={askForHelp} disabled={creating || state === 'thinking'}>
              我有点卡住了
              <span aria-hidden="true">↗</span>
            </button>
            <button
              type="button"
              className="text-button"
              onClick={takeBreak}
              disabled={creating || state === 'thinking'}
            >
              {state === 'sleepy' ? '我休息好了' : '先歇一会儿'}
            </button>
          </div>
        )}
        <p className="companion-footnote">按自己的节奏，就很好。</p>
      </aside>
    </div>
  )
}
