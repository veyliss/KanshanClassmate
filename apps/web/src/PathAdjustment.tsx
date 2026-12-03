import { useEffect, useRef, useState, type FormEvent } from 'react'
import { api, APIError, errorMessage, getSessionRevision, listPathVersions, type Goal, type PathAdjustment as Adjustment, type PathVersion, type Step } from './api'
import { Icon } from './Icon'
import { LearningBranches } from './LearningBranches'
import './path-adjustment.css'

type Props = {
  goal: Goal; onLearn: (stepID: string) => void
  onLearnHistory: (stepID: string, version: PathVersion) => void
  onOpenBranch: (stepID: string, branchID: string, version?: PathVersion) => void
  onPathChanged: () => Promise<void>
  onUnauthorized: (cause: unknown) => Promise<void>
}
type Preview = { adjustment: Adjustment; snapshot: string; replaced: Step[] }

function snapshot(goal: Goal) { return `${goal.path_version}:${goal.status}:${goal.steps.map(step => `${step.id}:${step.completed}`).join('|')}` }
function draftKey(goalID: string) { return `kanshan.draft.path-adjustment.${goalID}` }
function readDraft(goalID: string) { try { return sessionStorage.getItem(draftKey(goalID)) || '' } catch { return '' } }
function saveDraft(goalID: string, value: string) {
  try {
    if (value) sessionStorage.setItem(draftKey(goalID), value)
    else sessionStorage.removeItem(draftKey(goalID))
  } catch { /* A temporary storage failure must not stop editing. */ }
}
function savedDate(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' }).format(date)
}

export function PathAdjustment({ goal, onLearn, onLearnHistory, onOpenBranch, onPathChanged, onUnauthorized }: Props) {
  const [feedback, setFeedback] = useState(() => readDraft(goal.id))
  const [preview, setPreview] = useState<Preview | null>(null)
  const [consent, setConsent] = useState(false)
  const [busy, setBusy] = useState<'generate' | 'confirm' | null>(null)
  const [refreshing, setRefreshing] = useState(false)
  const [needsRefresh, setNeedsRefresh] = useState(false)
  const [savedVersion, setSavedVersion] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [info, setInfo] = useState('')
  const [versions, setVersions] = useState<PathVersion[] | null>(null)
  const [historyError, setHistoryError] = useState('')
  const [historyAttempt, setHistoryAttempt] = useState(0)
  const active = useRef(false)
  const currentGoal = useRef(goal)
  currentGoal.current = goal
  const previousSnapshot = useRef(snapshot(goal))
  const request = useRef<AbortController | null>(null)
  const refreshingRequest = useRef(false)
  const field = useRef<HTMLTextAreaElement>(null)
  const previewHeading = useRef<HTMLHeadingElement>(null)
  const adoptButton = useRef<HTMLButtonElement>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  const currentSnapshot = snapshot(goal)
  const canAdjust = goal.status === 'active' && goal.steps.some(step => !step.completed)
  const milestones = goal.pending_milestones || []
  const canExtend = goal.status === 'active' && !canAdjust && milestones.length > 0
  const feedbackLength = Array.from(feedback.trim()).length
  const feedbackTooLong = feedbackLength > 800
  const proposal = preview?.snapshot === currentSnapshot && preview.adjustment.base_version === goal.path_version ? preview.adjustment : null
  const currentVersion = versions?.find(version => version.version === goal.path_version)
  const latestVersion = versions?.[0]?.version ?? goal.path_version

  useEffect(() => {
    active.current = true
    return () => { active.current = false; request.current?.abort() }
  }, [])

  useEffect(() => {
    if (previousSnapshot.current === currentSnapshot) return
    previousSnapshot.current = currentSnapshot
    request.current?.abort()
    request.current = null
    setBusy(null); setPreview(null); setConsent(false); setNeedsRefresh(false); setError('')
    if (!savedVersion) setInfo('当前路径或完成进度已更新，请重新生成预览。')
  }, [currentSnapshot, savedVersion])

  useEffect(() => {
    const controller = new AbortController(), session = getSessionRevision()
    const current = () => !controller.signal.aborted && session === getSessionRevision()
    setVersions(null); setHistoryError('')
    listPathVersions(goal.id, controller.signal).then(data => {
      if (!current()) return
      setVersions(data)
      if (data.some(version => version.version > currentGoal.current.path_version)) {
        setNeedsRefresh(true)
        setError('已有新版路径，请刷新当前路径后再调整。')
      }
    }).catch(async cause => {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setHistoryError(errorMessage(failure)) }
      }
    })
    return () => controller.abort()
  }, [goal.id, goal.path_version, currentSnapshot, historyAttempt, onUnauthorized])

  useEffect(() => { if (consent) cancelButton.current?.focus() }, [consent])

  async function refreshCurrent(confirmedVersion?: number) {
    if (request.current || refreshingRequest.current) return
    const goalID = goal.id, session = getSessionRevision()
    const knownSaved = confirmedVersion ?? savedVersion
    const current = () => active.current && currentGoal.current.id === goalID && session === getSessionRevision()
    refreshingRequest.current = true
    setRefreshing(true); setError('')
    try {
      await onPathChanged()
      if (current()) {
        setNeedsRefresh(false)
        setHistoryAttempt(value => value + 1)
        setInfo(knownSaved ? '' : '已刷新当前路径，请检查预览或重新生成。')
      }
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) {
          if (current()) setError(`${knownSaved ? `第 ${knownSaved} 版路径已保存，当前进度暂未读取。` : '未能刷新当前路径。'}${errorMessage(failure)}`)
        }
      }
    } finally {
      refreshingRequest.current = false
      if (current()) setRefreshing(false)
    }
  }

  async function generate(event: FormEvent) {
    event.preventDefault()
    const text = canExtend ? '' : feedback.trim()
    if ((!canExtend && (!canAdjust || !text)) || Array.from(text).length > 800 || request.current || refreshingRequest.current || needsRefresh || savedVersion) return
    const controller = new AbortController(), session = getSessionRevision(), base = snapshot(goal), goalID = goal.id
    request.current = controller
    const current = () => active.current && !controller.signal.aborted && currentGoal.current.id === goalID && session === getSessionRevision()
    setBusy('generate'); setError(''); setInfo(''); setPreview(null); setConsent(false)
    try {
      const adjustment = await api<Adjustment>(`/goals/${encodeURIComponent(goalID)}/path-adjustments`, {
        method: 'POST', signal: controller.signal, body: JSON.stringify({ feedback: text, expected_version: goal.path_version, ...(canExtend && { mode: 'extend' }) }),
      })
      if (!current()) return
      if (snapshot(currentGoal.current) !== base || adjustment.base_version !== currentGoal.current.path_version) {
        setNeedsRefresh(true); setError('路径或完成进度已经变化，请刷新后重新生成。')
        return
      }
      setPreview({ adjustment, snapshot: base, replaced: goal.steps.filter(step => !step.completed) })
      requestAnimationFrame(() => previewHeading.current?.focus({ preventScroll: true }))
    } catch (cause) {
      if (current()) {
        if (cause instanceof APIError && cause.status === 409 && cause.code === 'path_changed') {
          setNeedsRefresh(true); setError('路径版本或完成进度已变化，请刷新当前路径后重新生成。')
        } else if (cause instanceof APIError && cause.status === 409 && cause.code === 'path_adjustment_unavailable') {
          setError(cause.message)
        } else {
          try { await onUnauthorized(cause) } catch (failure) { if (current()) setError(`未能生成调整预览。${errorMessage(failure)}`) }
        }
      }
    } finally {
      if (request.current === controller) request.current = null
      if (current()) setBusy(null)
    }
  }

  async function confirm() {
    if ((!canAdjust && !canExtend) || !proposal || !consent || request.current || refreshingRequest.current || needsRefresh || savedVersion) return
    const controller = new AbortController(), session = getSessionRevision(), goalID = goal.id
    request.current = controller
    const current = () => active.current && !controller.signal.aborted && currentGoal.current.id === goalID && session === getSessionRevision()
    setBusy('confirm'); setError(''); setInfo('')
    let confirmed = false
    try {
      const result = await api<{ path_version: number }>(`/goals/${encodeURIComponent(goalID)}/path-adjustments/${encodeURIComponent(proposal.id)}/confirm`, {
        method: 'PUT', signal: controller.signal,
      })
      if (!current()) return
      confirmed = true
      setSavedVersion(result.path_version); setPreview(null); setConsent(false)
      if (proposal.mode !== 'extend') {
        setFeedback(''); saveDraft(goalID, '')
      }
      request.current = null
      setBusy(null)
      // Only a successful confirmation establishes that this proposal was saved.
      // A subsequent Home refresh is independent and must never repeat the write.
      await refreshCurrent(result.path_version)
    } catch (cause) {
      if (current()) {
        if (cause instanceof APIError && cause.status === 409 && cause.code === 'path_changed') {
          setPreview(null); setConsent(false); setNeedsRefresh(true)
          setError('路径版本或完成进度已变化，请刷新当前路径后重新生成。')
        } else if (cause instanceof APIError && cause.status === 409 && cause.code === 'path_adjustment_unavailable') {
          setPreview(null); setConsent(false); setError(cause.message)
        } else {
          try { await onUnauthorized(cause) } catch (failure) { if (current()) setError(`未能确认保存。${errorMessage(failure)}`) }
        }
      }
    } finally {
      if (request.current === controller) request.current = null
      if (current() && !confirmed) setBusy(null)
    }
  }

  function edit(value: string) {
    setFeedback(value); saveDraft(goal.id, value)
    setPreview(null); setConsent(false); setInfo('')
    if (!needsRefresh) setError('')
  }

  return (
    <section className="path-adjustment" aria-label="学习路径调整与历史">
      {goal.path_version > 1 && currentVersion?.reason && <div className="path-current-reason"><span>本版调整原因</span><p>{currentVersion.reason}</p></div>}
      {milestones.length > 0 && <section className="path-milestones" aria-label="待细化的里程碑">
        <PreviewSteps title="待细化的里程碑" steps={milestones} empty="" />
      </section>}
      {canAdjust || canExtend || savedVersion ? <details className="path-adjustment-panel">
        <summary><span><Icon name="pencil" size={17} />{canExtend ? '规划下一段' : '调整学习路径'}</span><span>{busy === 'generate' ? '正在生成预览…' : savedVersion ? `已保存第 ${savedVersion} 版` : proposal ? '预览已生成' : canExtend ? milestones[0].title : '根据学习反馈重新安排'}<Icon name="chevronDown" size={15} /></span></summary>
        {savedVersion ? <div className="path-adjustment-saved" role="status">
          <h3>第 {savedVersion} 版路径已保存</h3><p>{refreshing ? '正在读取最新学习阶段…' : goal.path_version < savedVersion ? '重新读取当前路径后，就可以继续新版阶段。' : '当前阶段已更新，原路径可在下方历史中回顾。'}</p>
          {!refreshing && goal.path_version >= savedVersion && <button type="button" className="text-button" disabled={needsRefresh} onClick={() => { setSavedVersion(null); setInfo(''); setError(''); requestAnimationFrame(() => field.current?.focus()) }}>提出新的调整</button>}
        </div> : canExtend ? <form className="path-adjustment-form" onSubmit={event => void generate(event)}>
          <p>当前阶段已学完。下一段将围绕「{milestones[0].title}」安排，预览后由你确认。</p>
          <button type="submit" className="primary path-adjustment-generate" disabled={!!busy || refreshing || needsRefresh}>
            {busy === 'generate' ? '正在生成预览…' : '生成下一段预览'}
          </button>
        </form> : <form className="path-adjustment-form" onSubmit={event => void generate(event)}>
          <label htmlFor="path-adjustment-feedback">这条路径哪里需要调整？</label>
          <p id="path-adjustment-help">说说你想加深、放慢或改变的部分。先查看建议，再决定是否替换未完成阶段。</p>
          <textarea id="path-adjustment-feedback" ref={field} value={feedback} rows={3} disabled={!!busy || refreshing} aria-invalid={feedbackTooLong || undefined}
            aria-describedby="path-adjustment-help path-adjustment-count" placeholder="例如：我想先补好基础，再做一个小项目。" onChange={event => edit(event.target.value)} />
          <div className="path-adjustment-form-actions"><button type="submit" className="primary path-adjustment-generate" disabled={!feedbackLength || feedbackTooLong || !!busy || refreshing || needsRefresh}>{busy === 'generate' ? '正在生成预览…' : '生成调整预览'}</button>
            <span id="path-adjustment-count" className={feedbackTooLong ? 'is-over-limit' : ''}>{feedbackLength} / 800 字</span></div>
          {feedbackTooLong && <p className="path-adjustment-error">反馈最多 800 个字，请精简后再生成预览。</p>}
        </form>}
        {proposal && preview && <section className="path-adjustment-preview" aria-labelledby="path-adjustment-preview-title">
          <header><h3 id="path-adjustment-preview-title" ref={previewHeading} tabIndex={-1}>{proposal.mode === 'extend' ? '下一段预览' : '调整预览'}</h3><span>基于第 {proposal.base_version} 版</span></header>
          <p className="path-adjustment-reason">{proposal.reason}</p>
          <PreviewSteps title={`已完成，保留 ${proposal.kept_steps.length} 个阶段`} steps={proposal.kept_steps} empty="还没有已完成阶段。" />
          {proposal.mode !== 'extend' && <PreviewSteps title={`原未完成，将替换 ${preview.replaced.length} 个阶段`} steps={preview.replaced} empty="当前路径没有未完成阶段。" />}
          <PreviewSteps title={`新建议，共 ${proposal.replacement_steps.length} 个阶段`} steps={proposal.replacement_steps} empty="这份建议没有新增阶段。" />
          <p className="path-adjustment-history-hint">原阶段的对话与记录可以在历史版本中回顾。</p>
          {!consent ? <button type="button" ref={adoptButton} className="primary path-adjustment-adopt" disabled={!!busy || refreshing || needsRefresh} onClick={() => setConsent(true)}>{proposal.mode === 'extend' ? '采用下一段' : '采用这份调整'}</button>
            : <div className="path-adjustment-consent" role="group" aria-label="确认调整学习路径">
              <p>{proposal.mode === 'extend' ? '保留已有阶段和进度，在后面追加新阶段。' : '保留已完成阶段，以新建议替换原未完成阶段。'}确认保存为第 {proposal.base_version + 1} 版路径？</p>
              <div><button type="button" className="path-adjustment-cancel" ref={cancelButton} disabled={!!busy || refreshing} onClick={() => { setConsent(false); requestAnimationFrame(() => adoptButton.current?.focus()) }}>返回预览</button>
                <button type="button" className="primary path-adjustment-confirm" disabled={!!busy || refreshing || needsRefresh} onClick={() => void confirm()}>{busy === 'confirm' ? '正在保存…' : proposal.mode === 'extend' ? '确认追加阶段' : '确认保存调整'}</button></div>
            </div>}
        </section>}
        {error && <p className="path-adjustment-error" role="alert">{error}</p>}
        {info && <p className="path-adjustment-info" role="status">{info}</p>}
        {(needsRefresh || error || (savedVersion && goal.path_version < savedVersion)) && <button type="button" className="path-adjustment-refresh" disabled={!!busy || refreshing} onClick={() => void refreshCurrent()}>{refreshing ? '正在刷新…' : '刷新当前路径'}</button>}
      </details> : <p className="path-adjustment-read-only">{goal.status === 'active' ? '这条路径已完成，可在下方回顾历史版本。' : '这条路径已归档，可在下方回顾历史版本。'}</p>}
      <details className="path-version-history">
        <summary><span><Icon name="book" size={17} />路径历史</span><span>{versions ? `${versions.length} 个版本` : ''}<Icon name="chevronDown" size={15} /></span></summary>
        {historyError ? <div className="path-adjustment-error" role="alert"><p>{historyError}</p><button type="button" onClick={() => setHistoryAttempt(value => value + 1)}>重新读取历史</button></div>
          : !versions ? <p className="path-adjustment-info" role="status">正在读取路径历史…</p>
            : versions.map(version => <details key={version.version} className="path-version" data-version={version.version} open={version.version === latestVersion}>
              <summary><strong>第 {version.version} 版{version.version === latestVersion ? ' · 当前路径' : ''}</strong><time dateTime={version.created_at}>{savedDate(version.created_at)}</time><Icon name="chevronDown" size={15} /></summary>
              <p className="path-version-reason">{version.reason || '最初的学习规划。'}</p>
              {version.feedback && <p className="path-version-feedback">调整反馈：{version.feedback}</p>}
              <ol>{version.steps.map((step, index) => <li key={step.id}><div><span>阶段 {index + 1}{step.completed ? ' · 已完成' : ''}</span><h4>{step.title}</h4><p>{step.description}</p>
                <LearningBranches goalID={goal.id} parentID={step.id} count={step.branch_count || 0} onUnauthorized={onUnauthorized}
                  onOpen={id => onOpenBranch(step.id, id, version.version === goal.path_version ? undefined : version)} /></div>
                <button type="button" className="path-version-review" data-version={version.version} data-step-id={step.id} aria-label={`回顾第 ${version.version} 版：${step.title}`}
                  onClick={() => version.version === goal.path_version ? onLearn(step.id) : onLearnHistory(step.id, version)}>回顾这一阶段<Icon name="arrowRight" size={14} /></button>
              </li>)}</ol>
            </details>)}
      </details>
    </section>
  )
}

function PreviewSteps({ title, steps, empty }: { title: string; steps: { title: string; description: string }[]; empty: string }) {
  return <section className="path-adjustment-step-group"><h4>{title}</h4>{steps.length ? <ol>{steps.map((step, index) => <li key={index}><strong>{step.title}</strong><p>{step.description}</p></li>)}</ol> : <p>{empty}</p>}</section>
}
