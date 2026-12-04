import { useEffect, useId, useRef, useState } from 'react'
import { api, errorMessage, getSessionRevision, type NoteCitation, type NoteExcerpt, type NoteOrigin } from './api'
import { Icon } from './Icon'
import { Markdown } from './Markdown'
import { Sources } from './Sources'
import { studyStorageKey } from './recentLessons'
import { useLearningNote } from './useLearningNote'
import './learning-notes.css'

const noteLimit = 24000
const excerptLimit = 4000

export type NoteQuote = {
  kind: 'message' | 'card'
  id: string
  title: string
  text: string
  citations: NoteCitation[]
}

type Carry = { kind: 'branch'; id?: string; title: string; text: string; initial?: [number, number]; citations: NoteCitation[] }
type Selection = NoteQuote | Carry

function suggestedCitations(content: string, citations: NoteCitation[]) {
  const matching = new Set([...content.matchAll(/\[(\d+)\]/g)].map(match => Number(match[1])))
  const cited = citations.filter(citation => matching.has(citation.number))
  return (cited.length ? cited : citations).map(citation => citation.number)
}

function SelectExcerpt({ selection, busy, error, onCancel, onConfirm }: {
  selection: Selection
  busy: boolean
  error: string
  onCancel: () => void
  onConfirm: (text: string, citations: number[]) => Promise<void>
}) {
  const content = selection.text.replace(/\r\n?/g, '\n')
  const field = useRef<HTMLTextAreaElement>(null)
  const range = selection.kind === 'branch' ? selection.initial : undefined
  const [text, setText] = useState(() => range ? content.slice(...range) : [...content].length <= excerptLimit ? content : '')
  const [chosen, setChosen] = useState<number[] | null>(null)
  const included = chosen ?? suggestedCitations(text, selection.citations)
  const length = [...text.trim()].length
  const carry = selection.kind === 'branch'
  const instruction = useRef<HTMLParagraphElement>(null)

  useEffect(() => {
    const input = field.current
    if (!input) return
    const readSelection = () => setText(content.slice(input.selectionStart, input.selectionEnd))
    input.addEventListener('select', readSelection)
    if (range) input.setSelectionRange(...range)
    else if (text) input.setSelectionRange(0, content.length)
    instruction.current?.focus({ preventScroll: true })
    return () => input.removeEventListener('select', readSelection)
  }, [])

  return <div className="learning-note-select">
    <p ref={instruction} tabIndex={-1}>{carry ? '在下方选中文字，带回所属主线阶段。' : '在下方选中文字，也可以摘录整段。'}</p>
    <label className="learning-note-label">{carry ? '选择笔记片段' : `选择片段 · ${selection.title}`}
      <textarea ref={field} readOnly value={content} />
    </label>
    <div className="learning-note-row">
      <button type="button" className="learning-note-link" onClick={() => {
        field.current?.focus({ preventScroll: true })
        field.current?.setSelectionRange(0, content.length)
        setText(content)
      }}>选中全文</button>
      <span className="learning-note-muted" aria-live="polite">已选 {length} 字{length > excerptLimit ? `，单条最多 ${excerptLimit} 字` : ''}</span>
    </div>
    {selection.citations.length > 0 && <fieldset className="learning-note-citations">
      <legend>{carry ? '一并带回的参考资料' : '保留的参考资料'}</legend>
      {selection.citations.map(({ number, source }) =>
        <label key={number}><input type="checkbox" checked={included.includes(number)} onChange={event => {
          setChosen(event.target.checked ? [...included, number] : included.filter(value => value !== number))
        }} /><span>[{number}] {source.title}</span></label>)}
    </fieldset>}
    {error && <p className="learning-note-error" role="alert">{error}</p>}
    <div className="learning-note-actions">
      <button type="button" disabled={busy} onClick={onCancel}>取消</button>
      <button type="button" className="primary" disabled={busy || length === 0 || length > excerptLimit}
        onClick={() => void onConfirm(text.trim(), included)}>{busy ? '正在保存…' : carry ? '加入阶段笔记' : '确认摘录'}</button>
    </div>
  </div>
}

export function LearningNotes({ userID, goalID, nodeID, title, branch, request, onEdit, onDismiss, onUnauthorized, onOrigin }: {
  userID: string
  goalID: string
  nodeID: string
  title: string
  branch: boolean
  request?: true | NoteQuote
  onEdit: () => void
  onDismiss: () => void
  onUnauthorized: (cause: unknown) => Promise<void>
  onOrigin: (origin: NoteOrigin, card?: boolean) => void
}) {
  const path = `/goals/${encodeURIComponent(goalID)}/steps/${encodeURIComponent(nodeID)}/note`
  const editor = useLearningNote(path, studyStorageKey(userID, `note.${goalID}.${nodeID}`), !!request, onUnauthorized)
  const dialog = useRef<HTMLDialogElement>(null)
  const body = useRef<HTMLTextAreaElement>(null)
  const mutation = useRef<AbortController | null>(null)
  const heading = useId()
  const [preview, setPreview] = useState(false)
  const [carry, setCarry] = useState<Carry>()
  const [sending, setSending] = useState(false)
  const [actionError, setActionError] = useState('')
  const [feedback, setFeedback] = useState('')
  const selection = carry ?? (request === true ? undefined : request)
  const content = editor.draft?.content ?? editor.note?.content ?? ''
  const length = [...content].length
  const ready = !!editor.note && !editor.loading && !editor.loadError
  const localDraft = !!editor.draft && !!editor.loadError

  useEffect(() => {
    if (request && !dialog.current?.open) dialog.current?.showModal()
    if (!request && dialog.current?.open) dialog.current.close()
  }, [request])

  useEffect(() => () => mutation.current?.abort(), [])

  function dismiss() {
    if (sending) return
    if (!editor.saving && !editor.conflict && !editor.saveError && !editor.loadError && !editor.loading) void editor.save()
    dialog.current?.close()
    setCarry(undefined)
    setActionError('')
    setFeedback('')
    setPreview(false)
    onDismiss()
  }

  function cancelSelection() {
    setActionError('')
    if (carry) setCarry(undefined)
    else dismiss()
  }

  function selectForCarry(item?: NoteExcerpt) {
    const field = body.current
    const range: [number, number] | undefined = field && field.selectionEnd > field.selectionStart
      ? [field.selectionStart, field.selectionEnd] : undefined
    setActionError('')
    setFeedback('')
    setCarry({ kind: 'branch', id: item?.id, title, text: item?.text ?? content,
      initial: item ? undefined : range, citations: item?.citations ?? [] })
  }

  async function confirm(text: string, numbers: number[]) {
    if (!selection || mutation.current) return
    const session = getSessionRevision()
    const controller = new AbortController()
    mutation.current = controller
    const current = () => !controller.signal.aborted && session === getSessionRevision()
    const transfer = selection.kind === 'branch'
    setSending(true)
    setActionError('')
    try {
      if (selection.kind === 'branch' && !selection.id && !(await editor.save())) {
        if (current()) setActionError('请先解决正文的保存问题，再带回阶段笔记。')
        return
      }
      if (!current()) return
      const payload = selection.kind === 'branch' ? { excerpt_id: selection.id } : { kind: selection.kind, id: selection.id }
      const saved = await api<NoteExcerpt>(path + (transfer ? '/carry' : '/excerpts'), {
        method: 'POST', signal: controller.signal, body: JSON.stringify({ ...payload, text, citation_numbers: numbers }),
      })
      if (!current()) return
      if (transfer) {
        setCarry(undefined)
        setFeedback('已加入所属阶段的笔记。')
      } else {
        editor.addExcerpt(saved)
        setFeedback('摘录已保存。')
        onEdit()
      }
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setActionError(errorMessage(failure)) }
      }
    } finally {
      if (mutation.current === controller) mutation.current = null
      if (current()) setSending(false)
    }
  }

  function visit(origin: NoteOrigin, card = false) {
    dismiss()
    onOrigin(origin, card)
  }

  const status = editor.saving ? '正在保存…' : editor.conflict ? '有版本冲突' : editor.saveError ? '保存失败'
    : editor.draft ? '有未保存修改' : editor.note ? '已保存' : ''

  return <dialog className="learning-note" ref={dialog} aria-labelledby={heading}
    onCancel={event => { event.preventDefault(); if (!sending) selection ? cancelSelection() : dismiss() }}
    onClick={event => { if (event.target === dialog.current) dismiss() }}>
    <header className="learning-note-heading">
      <div><h2 id={heading}>{selection ? selection.kind === 'branch' ? '带回主线' : '摘到笔记' : branch ? '分支笔记' : '阶段笔记'}</h2>
        <p>{title}</p></div>
      <button type="button" className="learning-note-close" aria-label="关闭学习笔记" disabled={sending}
        onClick={dismiss} autoFocus><Icon name="x" size={19} /></button>
    </header>
    <div className="learning-note-main">
      {editor.loading && <p role="status" className="learning-note-muted">正在读取笔记…</p>}
      {editor.loadError && <div role="alert" className="learning-note-error">
        <p>{editor.loadError}</p><button type="button" onClick={() => void editor.refresh()}>重新读取</button>
      </div>}
      {ready && selection &&
        <SelectExcerpt key={`${selection.kind}.${selection.id ?? 'body'}`} selection={selection} busy={sending} error={actionError}
          onConfirm={confirm} onCancel={cancelSelection} />}
      {!selection && (ready || localDraft) && <>
          <div className="learning-note-row learning-note-editor-bar">
            <div className="learning-note-switch" role="group" aria-label="笔记视图">
              <button type="button" aria-pressed={!preview} onClick={() => setPreview(false)}>编辑</button>
              <button type="button" aria-pressed={preview} onClick={() => setPreview(true)}>预览</button>
            </div>
            <span className="learning-note-muted" role="status">{status}</span>
          </div>
          {ready && editor.conflict && editor.note && <div className="learning-note-error" role="alert">
            <p>另一个窗口保存了新版本。下面保留了本窗口的草稿。</p>
            <details><summary>查看已保存的版本</summary><pre>{editor.note.content || '（空白笔记）'}</pre></details>
            <div className="learning-note-actions">
              <button type="button" onClick={editor.discardDraft}>使用已保存版本</button>
              <button type="button" onClick={editor.adoptLatestRevision}>用我的草稿覆盖</button>
            </div>
          </div>}
          {editor.saveError && <div role="alert" className="learning-note-error">
            <p>{editor.saveError}</p><button type="button" onClick={() => void editor.save()}>重试保存</button>
          </div>}
          {editor.draft && !editor.draftAvailable && <p role="alert" className="learning-note-error">当前窗口无法暂存草稿，请保持笔记打开直至保存完成。</p>}
          {preview ? <section className="learning-note-preview" aria-label="笔记预览">
            {content.trim() ? <Markdown content={content} allowImages={false} /> : <p>还没有写下正文。</p>}
          </section>
            : <label className="learning-note-label">笔记正文
              <textarea ref={body} value={content} onChange={event => {
                if ([...event.target.value].length <= noteLimit) editor.change(event.target.value)
              }} placeholder="写下理解、实验或待查的问题，可使用 Markdown。" />
            </label>}
          {(branch || length >= noteLimit) && <div className="learning-note-row">
            {branch && <button type="button" className="learning-note-link" disabled={!ready || !content.trim() || editor.conflict || editor.saving}
              onClick={() => selectForCarry()}>带回主线</button>}
            {length >= noteLimit && <span className="learning-note-muted">正文已达 {noteLimit} 字</span>}
          </div>}
          {feedback && <p role="status" className="learning-note-feedback">{feedback}</p>}
          {ready && editor.note && editor.note.excerpts.length > 0 && <section className="learning-note-excerpts" aria-label="笔记摘录">
            <h3>摘录</h3>
            <ol>{editor.note.excerpts.map(item => <li key={item.id}>
              <p className="learning-note-origin">{item.origin.kind === 'branch' ? '来自分支 · ' : ''}{item.origin.title}</p>
              <Markdown content={item.text} allowImages={false} />
              <Sources sources={item.citations.map(value => value.source)} numbers={item.citations.map(value => value.number)} />
              <div className="learning-note-excerpt-links">
                {item.origin.kind === 'branch' && <button type="button" className="learning-note-link" onClick={() => visit(item.origin)}>打开来源分支</button>}
                {item.origin.card_id && <button type="button" className="learning-note-link" onClick={() => visit(item.origin, true)}>查看原卡片</button>}
                {item.origin.message_id && <button type="button" className="learning-note-link" onClick={() => visit(item.origin)}>定位原消息</button>}
                {branch && <button type="button" className="learning-note-link" onClick={() => selectForCarry(item)}>带回主线</button>}
              </div>
            </li>)}</ol>
          </section>}
        </>}
    </div>
  </dialog>
}
