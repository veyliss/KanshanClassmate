import { useCallback, useEffect, useRef, useState } from 'react'
import { api, APIError, ensureSession, errorMessage, type CompanionState, type Goal, type Home } from './api'
import { Companion } from './Companion'
import { Learn } from './Learn'
import { Memories } from './Memories'

type View = 'home' | 'roadmap' | 'learn' | 'growth' | 'settings'
const navigation: { id: View; name: string }[] = [{ id: 'home', name: '今日学习' }, { id: 'roadmap', name: '学习路径' }, { id: 'learn', name: '学习空间' }, { id: 'growth', name: '成长记录' }, { id: 'settings', name: '记忆管理' }]
const pendingKey = 'kanshan.pending-goal'
function readPending(): { title: string; key: string } | null {
  try {
    const value = JSON.parse(sessionStorage.getItem(pendingKey) || 'null')
    return value && typeof value.title === 'string' && typeof value.key === 'string' ? value : null
  } catch { return null }
}
function date(value: string) { return new Date(value).toLocaleString('zh-CN', { month: 'long', day: 'numeric', hour: '2-digit', minute: '2-digit' }) }

export function App() {
  const [view, setView] = useState<View>(() => new URLSearchParams(location.search).get('tab') === 'learn' ? 'learn' : 'home')
  const [home, setHome] = useState<Home | null>(null)
  const [goalID, setGoalID] = useState<string | null>(null)
  const [stepID, setStepID] = useState<string | null>(null)
  const [title, setTitle] = useState(() => readPending()?.title || '')
  const [creating, setCreating] = useState(false)
  const [completing, setCompleting] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [state, setState] = useState<CompanionState>('idle')
  const [focusVersion, setFocusVersion] = useState(0)
  const pending = useRef(readPending())
  const mounted = useRef(true)
  const goal = home?.goals.find(item => item.id === goalID) || null
  const step = goal?.steps.find(item => item.id === stepID) || goal?.steps.find(item => !item.completed) || goal?.steps[0]

  const loadHome = useCallback(async (preferred?: string) => {
    const data = await api<Home>('/home')
    if (!mounted.current) return
    setHome(data)
    setGoalID(previous => preferred || (data.goals.some(item => item.id === previous) ? previous : data.current_goal_id))
    return data
  }, [])

  const recoverSession = useCallback(async (cause: unknown) => {
    if (cause instanceof APIError && cause.status === 401) {
      await ensureSession(true)
      setGoalID(null)
      setStepID(null)
      await loadHome()
      setView('home')
      setNotice('本次访问已重新建立，请选择学习目标。')
    } else throw cause
  }, [loadHome])

  const initialize = useCallback(async () => {
    setLoading(true)
    setError('')
    try { await ensureSession(); await loadHome() }
    catch (cause) { if (mounted.current) setError(errorMessage(cause)) }
    finally { if (mounted.current) setLoading(false) }
  }, [loadHome])

  useEffect(() => {
    mounted.current = true
    void initialize()
    return () => { mounted.current = false }
  }, [initialize])

  useEffect(() => window.kanshanDesktop?.onQuestionRequested(() => {
    setView('learn')
    setFocusVersion(previous => previous + 1)
  }), [])

  useEffect(() => {
    if (!window.kanshanDesktop) return
    const channel = new BroadcastChannel('kanshan-companion')
    channel.postMessage(state)
    return () => channel.close()
  }, [state])

  function navigate(next: View) { setView(next); setError(''); setNotice(''); setState('idle') }
  function selectGoal(id: string) { setGoalID(id); setStepID(null); setError(''); setNotice('') }
  function beginLearning(selected?: string) { setStepID(selected || step?.id || null); navigate('learn') }

  async function createGoal(event: React.FormEvent) {
    event.preventDefault()
    const input = title.trim()
    if (!input || creating) return
    if (!pending.current || pending.current.title !== input) pending.current = { title: input, key: crypto.randomUUID() }
    try { sessionStorage.setItem(pendingKey, JSON.stringify(pending.current)) } catch { /* The in-memory request still preserves retries. */ }
    setCreating(true)
    setError('')
    setState('thinking')
    try {
      const created = await api<Goal>('/goals', { method: 'POST', headers: { 'Idempotency-Key': pending.current.key }, body: JSON.stringify({ title: input }) })
      const data = await loadHome(created.id)
      if (data) {
        pending.current = null
        try { sessionStorage.removeItem(pendingKey) } catch { /* Optional request recovery storage. */ }
        setTitle(''); setStepID(null); setView('roadmap'); setState('curious')
      }
    } catch (cause) {
      try { await recoverSession(cause) } catch (failure) { setError(errorMessage(failure)) }
      setState('encouraging')
    } finally { setCreating(false) }
  }

  async function completeStep() {
    if (!goal || !step || step.completed || completing) return
    setCompleting(true); setError(''); setNotice('')
    try {
      await api(`/goals/${encodeURIComponent(goal.id)}/steps/${encodeURIComponent(step.id)}/completion`, { method: 'PUT' })
      await loadHome()
      setState('happy')
      setNotice('这一阶段已完成，经验和学习进度已保存。')
    } catch (cause) {
      try { await recoverSession(cause) } catch (failure) { setError(errorMessage(failure)) }
    } finally { setCompleting(false) }
  }

  const goalForm = (
    <form className="goal-form" onSubmit={createGoal}>
      <label htmlFor="goal">你想学会什么？</label>
      <textarea
        id="goal"
        value={title}
        onChange={event => setTitle(event.target.value)}
        maxLength={500}
        rows={3}
        disabled={creating}
        placeholder="例如，学习 Go 并发，做出自己的服务。"
        required
      />
      <div className="form-actions">
        <span>看山会为你安排 3～5 个学习阶段</span>
        <button className="primary" disabled={creating || !title.trim()}>
          {creating ? '正在生成学习路径…' : '创建学习目标'}
        </button>
      </div>
    </form>
  )

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <a
          className="brand"
          href="#home"
          onClick={event => { event.preventDefault(); navigate('home') }}
        >
          看山同学
        </a>
        <Companion state={state} />
        <nav aria-label="学习导航">
          {navigation.map(item => (
            <button
              type="button"
              key={item.id}
              aria-current={view === item.id ? 'page' : undefined}
              onClick={() => navigate(item.id)}
            >
              {item.name}
            </button>
          ))}
        </nav>
        <p className="sidebar-note">每天进步一点点，<br />剩下的交给时间。</p>
      </aside>
      <main className="main-content">
        <header className="page-heading">
          <h1>{navigation.find(item => item.id === view)?.name}</h1>
          <span>{new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric', weekday: 'long' }).format(new Date())}</span>
        </header>
        {error && (
          <div className="error" role="alert">
            {error}
            {!home && <button type="button" onClick={() => void initialize()}>重新连接</button>}
          </div>
        )}
        {notice && <div className="notice" role="status">{notice}</div>}
        {loading ? (
          <p role="status" className="empty">正在恢复你的学习空间…</p>
        ) : !home ? (
          <p className="empty">学习记录暂时无法读取，请重新连接。</p>
        ) : (
          <>
            {(view === 'roadmap' || view === 'learn') && home.goals.length > 0 && (
              <label className="goal-picker">
                学习目标
                <select value={goalID || ''} onChange={event => selectGoal(event.target.value)}>
                  {home.goals.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}
                </select>
              </label>
            )}
            {view === 'home' && (
              <>
                <section className="intro">
                  <h2>{goal ? '从上次的地方，继续。' : '新的学习，从一个目标开始。'}</h2>
                  <p>{goal ? '不用急着走完整条路，先学懂眼前这一段。' : '把想探索的知识告诉看山，一起找到下一步。'}</p>
                </section>
                {goal && (
                  <>
                    <section className="current-goal">
                      <div>
                        <p className="subtle">当前目标</p>
                        <h2>{goal.title}</h2>
                        <p>{goal.steps.filter(item => item.completed).length} / {goal.steps.length} 个阶段已完成</p>
                      </div>
                      <button
                        className="primary"
                        onClick={() => beginLearning(goal.steps.find(item => !item.completed)?.id || goal.steps[0]?.id)}
                      >
                        {goal.steps.every(item => item.completed) ? '回顾学习' : '继续学习'}
                      </button>
                    </section>
                    <section className="today-task">
                      <h3>下一步</h3>
                      <p>{goal.steps.find(item => !item.completed)?.title || '你已完成这条学习路径，可以回顾已有阶段。'}</p>
                      <p className="subtle">{goal.steps.find(item => !item.completed)?.description}</p>
                    </section>
                  </>
                )}
                {goalForm}
                {home.goals.length > 1 && (
                  <section className="other-goals">
                    <h3>其他学习目标</h3>
                    {home.goals.filter(item => item.id !== goalID).map(item => (
                      <button key={item.id} onClick={() => { selectGoal(item.id); navigate('roadmap') }}>
                        {item.title}
                        <span>{item.steps.filter(stage => stage.completed).length} / {item.steps.length}</span>
                      </button>
                    ))}
                  </section>
                )}
              </>
            )}
            {view === 'roadmap' && (
              goal ? (
                <section>
                  <h2 className="section-title">一步一步，学会它。</h2>
                  <ol className="roadmap">
                    {goal.steps.map((item, index) => (
                      <li key={item.id} className={item.completed ? 'completed' : ''}>
                        <span className="step-number" aria-label={`第 ${index + 1} 阶段`}>
                          {item.completed ? '✓' : index + 1}
                        </span>
                        <div>
                          <h3>{item.title}</h3>
                          <p>{item.description}</p>
                          <button onClick={() => beginLearning(item.id)}>
                            {item.completed ? '回顾这一阶段' : '学习这一阶段'}
                          </button>
                        </div>
                        {item.completed && <span className="step-status">已完成</span>}
                      </li>
                    ))}
                  </ol>
                </section>
              ) : (
                <section className="empty"><h2>先选一个想学会的目标</h2>{goalForm}</section>
              )
            )}
            {view === 'learn' && (
              goal && step ? (
                <Learn
                  key={goal.conversation_id}
                  focusVersion={focusVersion}
                  goal={goal}
                  step={step}
                  onState={setState}
                  onUnauthorized={recoverSession}
                  completing={completing}
                  onComplete={() => void completeStep()}
                />
              ) : (
                <section className="empty">
                  <h2>先建立一个学习目标</h2>
                  <button onClick={() => navigate('home')}>去创建目标</button>
                </section>
              )
            )}
            {view === 'growth' && (
              <section>
                <div className="growth-summary">
                  <div><p>累计经验</p><strong>{home.total_xp}<small> XP</small></strong></div>
                  <p>已经学会的每一步，<br />都在这里。</p>
                </div>
                <h2 className="section-title">完成记录</h2>
                {home.recent_records.length ? (
                  <ul className="records">
                    {home.recent_records.map(record => {
                      const owner = home.goals.find(item => item.id === record.goal_id)
                      return (
                        <li key={record.step_id}>
                          <div>
                            <h3>{owner?.steps.find(item => item.id === record.step_id)?.title || '已完成的学习阶段'}</h3>
                            <p>{owner?.title}</p>
                            <time dateTime={record.completed_at}>{date(record.completed_at)}</time>
                          </div>
                          <span>+{record.xp_awarded} XP</span>
                        </li>
                      )
                    })}
                  </ul>
                ) : (
                  <p className="empty">学懂一个阶段后，在学习空间确认完成，进步就会记录在这里。</p>
                )}
              </section>
            )}
            {view === 'settings' && <Memories onUnauthorized={recoverSession} />}
          </>
        )}
      </main>
    </div>
  )
}
