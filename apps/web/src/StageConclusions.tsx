import { useEffect, useId, useRef, useState } from 'react'
import { api, errorMessage, type ConclusionDetails, type ConclusionDraft, type LearningNote, type StageConclusion } from './api'
import { Icon } from './Icon'
import { Sources } from './Sources'
import { studyStorageKey } from './recentLessons'
import { readStudyDraft, saveStudyDraft } from './studyDrafts'
import { resultLabels } from './LearningResults'
import './stage-conclusions.css'

type Unauthorized = (error: unknown) => Promise<void>

const statusLabels: Record<ConclusionDetails['status'], string> = { resolved: '已解决', pending: '待验证' }
const textLimit = 800
const nextLimit = 280

function notePath(goalID: string, stepID: string) {
  return `/goals/${encodeURIComponent(goalID)}/steps/${encodeURIComponent(stepID)}/note`
}

async function readStageConclusion(path: string, selectedID: string | null, signal: AbortSignal): Promise<StageConclusion | null> {
  if (!selectedID) return api<StageConclusion | null>(path + '/conclusions/latest', { signal })
  const note = await api<LearningNote>(path, { signal })
  // A confirmation can return an existing entry while the stage has a newer one.
  const conclusions = note.excerpts.filter((item): item is StageConclusion => !!item.conclusion)
  return conclusions.find(item => item.id === selectedID) ?? conclusions.at(-1) ?? null
}

export function StageConclusionSummary({ goalID, stepID, selectedID, revision, disabled, onUnauthorized, onContinue, onOrigin, onResultOrigin }: {
  goalID: string
  stepID: string
  selectedID: string | null
  revision: number
  disabled: boolean
  onUnauthorized: Unauthorized
  onContinue: (item: StageConclusion) => void
  onOrigin: (item: StageConclusion) => void
  onResultOrigin: (id: string) => void
}) {
  const [item, setItem] = useState<StageConclusion | null>(null)
  const [loadingError, setLoadingError] = useState('')
  const [retry, setRetry] = useState(0)
  const path = notePath(goalID, stepID)
  useEffect(() => {
    const request = new AbortController()
    setItem(null)
    setLoadingError('')
    void readStageConclusion(path, selectedID, request.signal).then(result => {
      if (!request.signal.aborted) setItem(result)
    }).catch(async cause => {
      if (request.signal.aborted) return
      try { await onUnauthorized(cause) } catch (failure) {
        if (!request.signal.aborted) setLoadingError(errorMessage(failure))
      }
    })
    return () => request.abort()
  }, [path, selectedID, revision, retry, onUnauthorized])

  if (loadingError) return <div className="stage-conclusion stage-conclusion-error" role="alert">
    <span>{loadingError}</span><button type="button" className="learning-note-link" onClick={() => setRetry(value => value + 1)}>重新读取结论</button>
  </div>
  if (!item) return null
  const result = item.result
  return <section className="stage-conclusion" aria-label="阶段结论">
    <header className="stage-conclusion-heading"><h2>阶段结论</h2>
      <span data-status={item.conclusion.status}>{result ? resultLabels[result.status] : statusLabels[item.conclusion.status]}</span>
    </header>
    <p className="stage-conclusion-text">{item.text}</p>
    <p className="stage-conclusion-next"><strong>下一步</strong> {item.conclusion.next_step}</p>
    <div className="stage-conclusion-actions">
      <button type="button" className="learning-space-goal-path stage-conclusion-continue" disabled={disabled} onClick={() => onContinue(item)}>
        <Icon name="arrowRight" size={14} />从这里继续
      </button>
      <button type="button" className="learning-note-link" onClick={() => onOrigin(item)}>{item.origin.message_id ? '回看原提问' : '回看分支'}</button>
      {result && <button type="button" className="learning-note-link" disabled={disabled} onClick={() => onResultOrigin(result.feedback_id)}>回看结果对话</button>}
      <Sources sources={item.citations.map(citation => citation.source)} numbers={item.citations.map(citation => citation.number)} />
    </div>
  </section>
}

type ConclusionEditor = { draft: ConclusionDraft; selected: string[] }

function readConclusionDraft(key: string) {
  const saved = readStudyDraft<ConclusionEditor>(key)
  if (typeof saved?.draft?.text === 'string' && typeof saved.draft.next_step === 'string' &&
    (saved.draft.status === 'resolved' || saved.draft.status === 'pending') &&
    Array.isArray(saved.draft.sources) && saved.draft.sources.every(source => typeof source?.id === 'string') &&
    Array.isArray(saved.selected)) return saved
}

export function ConclusionDraftDialog({ userID, goalID, branchID, branchTitle, onUnauthorized, onClose, onSaved }: {
  userID: string
  goalID: string
  branchID: string
  branchTitle: string
  onUnauthorized: Unauthorized
  onClose: () => void
  onSaved: (saved: StageConclusion) => void
}) {
  const path = notePath(goalID, branchID) + '/conclusions'
  const draftKey = studyStorageKey(userID, `conclusion.${goalID}.${branchID}`)
  const dialog = useRef<HTMLDialogElement>(null)
  const request = useRef<AbortController | null>(null)
  const [editor, setEditor] = useState(() => readConclusionDraft(draftKey))
  const draft = editor?.draft
  const selected = editor?.selected ?? []
  const [busy, setBusy] = useState<'draft' | 'save' | ''>(editor ? '' : 'draft')
  const [problem, setProblem] = useState('')
  const heading = useId()
  const selectedSources = draft?.sources.filter(source => selected.includes(source.id)) ?? []

  function update(next: ConclusionDraft, sources = selected) {
    const saved = { draft: next, selected: sources }
    setEditor(saved)
    saveStudyDraft(draftKey, saved)
  }

  async function run(action: 'draft' | 'save') {
    if (request.current || (action === 'save' && (!draft?.text.trim() || !draft.next_step.trim()))) return
    const controller = new AbortController()
    request.current = controller
    setBusy(action)
    setProblem('')
    try {
      if (action === 'draft') {
        const result = await api<ConclusionDraft>(path + '/draft', { method: 'POST', signal: controller.signal })
        if (!controller.signal.aborted) {
          update(result, result.sources.map(source => source.id))
        }
      } else if (draft) {
        const saved = await api<StageConclusion>(path, {
          method: 'POST', signal: controller.signal,
          body: JSON.stringify({
            text: draft.text, next_step: draft.next_step, status: draft.status,
            source_ids: selectedSources.map(source => source.id),
          }),
        })
        if (!controller.signal.aborted) {
          saveStudyDraft(draftKey)
          dialog.current?.close()
          onSaved(saved)
        }
      }
    } catch (cause) {
      if (!controller.signal.aborted) {
        try { await onUnauthorized(cause) } catch (failure) {
          if (!controller.signal.aborted) setProblem(errorMessage(failure))
        }
      }
    } finally {
      if (request.current === controller) request.current = null
      if (!controller.signal.aborted) setBusy('')
    }
  }

  useEffect(() => {
    const element = dialog.current
    element?.showModal()
    const start = draft ? undefined : requestAnimationFrame(() => void run('draft'))
    return () => {
      if (start !== undefined) cancelAnimationFrame(start)
      request.current?.abort()
      request.current = null
      element?.close()
    }
  }, [])

  function close() {
    if (busy === 'save') return
    dialog.current?.close()
    onClose()
  }

  return <dialog className="learning-note conclusion-draft" ref={dialog} aria-labelledby={heading}
    onCancel={event => { event.preventDefault(); close() }}>
    <header className="learning-note-heading">
      <div><h2 id={heading}>整理分支结论</h2><p>{branchTitle}</p></div>
      <button type="button" className="learning-note-close" aria-label="关闭结论" disabled={busy === 'save'} onClick={close} autoFocus>
        <Icon name="x" size={19} />
      </button>
    </header>
    <div className="learning-note-main">
      {busy === 'draft' && <p role="status" className="learning-note-muted">看山正在整理这个分支…</p>}
      {problem && <div role="alert" className="learning-note-error">
        <p>{problem}</p>
        {!draft && <button type="button" onClick={() => void run('draft')}>重新整理</button>}
      </div>}
      {draft && <form className="conclusion-draft-fields" onSubmit={event => { event.preventDefault(); void run('save') }}>
        <fieldset disabled={busy === 'save'}>
          <legend>当前状态</legend>
          {(['resolved', 'pending'] as const).map(status => <label key={status}>
            <input type="radio" name="conclusion-status" checked={draft.status === status} onChange={() => update({ ...draft, status })} />
            {statusLabels[status]}
          </label>)}
        </fieldset>
        <label className="learning-note-label">{draft.status === 'resolved' ? '我确认的结论' : '我还要验证的问题'}
          <textarea rows={4} disabled={busy === 'save'} value={draft.text} onChange={event => {
            if ([...event.target.value].length <= textLimit) update({ ...draft, text: event.target.value })
          }} />
        </label>
        <label className="learning-note-label">回到阶段后的下一步
          <textarea rows={2} disabled={busy === 'save'} value={draft.next_step} onChange={event => {
            if ([...event.target.value].length <= nextLimit) update({ ...draft, next_step: event.target.value })
          }} />
        </label>
        {!!draft.sources.length && <fieldset className="learning-note-citations conclusion-draft-sources" disabled={busy === 'save'}>
          <legend>保留的出处</legend>
          {draft.sources.map(source => <label key={source.id}>
            <input type="checkbox" checked={selected.includes(source.id)} onChange={event =>
              update(draft, event.target.checked ? [...selected, source.id] : selected.filter(id => id !== source.id))} />
            <span>{source.title}</span>
          </label>)}
          <Sources sources={selectedSources} />
        </fieldset>}
        <div className="learning-note-actions">
          <button type="button" disabled={busy === 'save'} onClick={close}>稍后继续</button>
          <button type="button" disabled={busy === 'save'} onClick={() => { saveStudyDraft(draftKey); close() }}>放弃草稿</button>
          <button type="submit" className="primary" disabled={!!busy || !draft.text.trim() || !draft.next_step.trim()}>
            {busy === 'save' ? '正在带回…' : '确认带回主线'}
          </button>
        </div>
      </form>}
    </div>
  </dialog>
}
