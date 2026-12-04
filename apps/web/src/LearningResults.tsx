import { useEffect, useId, useRef, useState } from 'react'
import { api, APIError, errorMessage, type LearningResult, type LearningResultDraft, type LearningResultKind, type LearningResultStatus, type Message } from './api'
import { Icon } from './Icon'
import { Sources } from './Sources'
import { studyStorageKey } from './recentLessons'
import { readStudyDraft, saveStudyDraft } from './studyDrafts'
import './learning-results.css'

export const resultLabels = { resolved: '已解决', needs_practice: '还需练习' } as const
export const evidenceLabels = { conclusion: '提交实验结果', quiz: '提交自测作答' } as const

type EvidenceDraft = { text: string; requestID?: string }

function evidenceKey(userID: string, questionID: string) {
  return studyStorageKey(userID, `evidence.${questionID}`)
}

export function clearSentEvidence(userID: string, message: Message) {
  if (!message.evidence_for_id || message.id === `${message.request_id}-user`) return
  const key = evidenceKey(userID, message.evidence_for_id)
  if (readStudyDraft<EvidenceDraft>(key)?.requestID === message.request_id) saveStudyDraft(key)
}

export function LearningEvidenceDialog({ userID, kind, question, onSend, onClose }: {
  userID: string
  kind: LearningResultKind
  question: Message
  onSend: (text: string, requestID: string) => boolean
  onClose: () => void
}) {
  const heading = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const key = evidenceKey(userID, question.id)
  const [draft, setDraft] = useState(() => readStudyDraft<EvidenceDraft>(key) ?? { text: '' })
  const [problem, setProblem] = useState('')

  useEffect(() => {
    const element = dialog.current
    element?.showModal()
    return () => { element?.close() }
  }, [])

  function update(next: EvidenceDraft) {
    saveStudyDraft(key, next)
    setDraft(next)
  }

  return <dialog ref={dialog} className="learning-note learning-result-dialog" aria-labelledby={heading}
    onCancel={event => { event.preventDefault(); onClose() }}>
    <header className="learning-note-heading">
      <div><h2 id={heading}>{evidenceLabels[kind]}</h2></div>
      <button type="button" className="learning-note-close" aria-label="关闭提交" onClick={onClose}><Icon name="x" size={18} /></button>
    </header>
    <form className="learning-note-main learning-result-form" onSubmit={event => {
      event.preventDefault()
      if (!draft.text.trim()) return
      const next = { text: draft.text, requestID: draft.requestID ?? crypto.randomUUID() }
      update(next)
      if (onSend(next.text, next.requestID)) onClose()
      else setProblem('看山正在回复，稍后可以继续提交。')
    }}>
      <p className="learning-result-question">{question.content}</p>
      <Sources sources={question.sources} />
      <label className="learning-note-label">{kind === 'conclusion' ? '实验观察' : '我的作答'}
        <textarea rows={4} autoFocus value={draft.text} readOnly={!!draft.requestID} maxLength={8000}
          onChange={event => update({ text: event.target.value })} />
      </label>
      {problem && <p role="alert">{problem}</p>}
      <div className="learning-note-actions">
        {draft.requestID && <button type="button" onClick={() => update({ text: draft.text })}>重新编辑</button>}
        <button type="submit" className="primary" disabled={!draft.text.trim()}>{draft.requestID ? '重试提交' : '发送给看山'}</button>
      </div>
    </form>
  </dialog>
}

export function ConfirmLearningResultDialog({ conversationID, feedbackID, onClose, onUnauthorized, onSaved }: {
  conversationID: string
  feedbackID: string
  onClose: () => void
  onUnauthorized: (cause: unknown) => Promise<void>
  onSaved: (result: LearningResult, conclusionID?: string) => void
}) {
  const heading = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const submit = useRef<AbortController | null>(null)
  const [load, setLoad] = useState(0)
  const [draft, setDraft] = useState<LearningResultDraft>()
  const [status, setStatus] = useState<LearningResultStatus>()
  const [problem, setProblem] = useState('')
  const [saving, setSaving] = useState(false)
  const path = `/conversations/${encodeURIComponent(conversationID)}/messages/${encodeURIComponent(feedbackID)}/learning-result`

  useEffect(() => {
    const element = dialog.current
    element?.showModal()
    return () => { submit.current?.abort(); element?.close() }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    void api<LearningResultDraft>(path, { signal: controller.signal }).then(result => {
      if (!controller.signal.aborted) setDraft(result)
    }).catch(async cause => {
      if (controller.signal.aborted) return
      try { await onUnauthorized(cause) } catch (failure) {
        if (!controller.signal.aborted) setProblem(errorMessage(failure))
      }
    })
    return () => controller.abort()
  }, [path, load, onUnauthorized])

  async function confirm() {
    if (!draft || !status || submit.current) return
    const controller = new AbortController()
    submit.current = controller
    setSaving(true)
    setProblem('')
    try {
      const result = await api<LearningResult>(path, {
        method: 'PUT', signal: controller.signal, body: JSON.stringify({ status, revision: draft.current?.revision ?? 0 }),
      })
      if (!controller.signal.aborted) onSaved(result, draft.kind === 'conclusion' ? draft.material.id : undefined)
    } catch (cause) {
      if (controller.signal.aborted) return
      if (cause instanceof APIError && cause.status === 409) {
        setDraft(undefined)
        setStatus(undefined)
        setProblem(errorMessage(cause))
        setLoad(value => value + 1)
      } else {
        try { await onUnauthorized(cause) } catch (failure) {
          if (!controller.signal.aborted) setProblem(errorMessage(failure))
        }
      }
    } finally {
      if (submit.current === controller) submit.current = null
      if (!controller.signal.aborted) setSaving(false)
    }
  }

  return <dialog ref={dialog} className="learning-note learning-result-dialog" aria-labelledby={heading}
    onCancel={event => { event.preventDefault(); if (!saving) onClose() }}>
    <header className="learning-note-heading">
      <div><h2 id={heading}>确认学习结果</h2></div>
      <button type="button" className="learning-note-close" aria-label="关闭结果确认" disabled={saving} onClick={onClose} autoFocus><Icon name="x" size={18} /></button>
    </header>
    <div className="learning-note-main">
      {problem && <p role="alert">{problem}</p>}
      {!draft && (problem ? <button type="button" className="learning-note-link" onClick={() => {
        setProblem(''); setLoad(value => value + 1)
      }}>重新读取结果</button> : <p role="status">正在读取验证对话…</p>)}
      {draft && <form className="learning-result-form" onSubmit={event => { event.preventDefault(); void confirm() }}>
        <dl className="learning-result-evidence">
          <dt>{draft.kind === 'conclusion' ? '待验证结论' : '本次自测题'}</dt>
          <dd>{draft.kind === 'conclusion' ? draft.material.text : draft.question}</dd>
          <dt>{draft.kind === 'conclusion' ? '实验观察' : '我的作答'}</dt><dd>{draft.evidence}</dd>
          <dt>看山反馈</dt><dd>{draft.feedback}</dd>
        </dl>
        <Sources sources={draft.material.citations.map(item => item.source)} numbers={draft.material.citations.map(item => item.number)} />
        {draft.current && <p className="learning-note-muted">当前记录为{resultLabels[draft.current.status]}</p>}
        <fieldset disabled={saving}>
          <legend>你的判断</legend>
          {(['resolved', 'needs_practice'] as const).map(value => <label key={value}>
            <input type="radio" name="learning-result" checked={status === value} onChange={() => setStatus(value)} />{resultLabels[value]}
          </label>)}
        </fieldset>
        {status === 'needs_practice' && <p className="learning-note-muted">确认后可在「薄弱点复习」继续练习。</p>}
        <div className="learning-note-actions">
          <button type="submit" className="primary" disabled={!status || saving}>{saving ? '正在保存…' : '确认并记回'}</button>
        </div>
      </form>}
    </div>
  </dialog>
}

export function LearningResultNote({ result, kind, onOrigin }: {
  result: LearningResult
  kind: LearningResultKind
  onOrigin: (id: string) => void
}) {
  return <div className="learning-result-note">
    <strong>{kind === 'conclusion' ? '验证记录' : '最近自测'} · {resultLabels[result.status]}</strong>
    <p>{result.evidence}</p>
    <p>看山反馈 · {result.feedback}</p>
    <button type="button" className="learning-note-link" onClick={() => onOrigin(result.feedback_id)}>回看结果对话</button>
  </div>
}
