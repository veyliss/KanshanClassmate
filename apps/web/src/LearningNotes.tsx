import { useEffect, useId, useRef, useState } from 'react'
import { api, errorMessage, getSessionRevision, type NoteCitation, type NoteExcerpt, type NoteOrigin, type StageConclusion } from './api'
import { Icon } from './Icon'
import { Markdown } from './Markdown'
import { Sources } from './Sources'
import { studyStorageKey } from './recentLessons'
import { LearningResultNote, resultLabels } from './LearningResults'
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

export type NoteLocation = { rootID: string; nodeID: string; excerptID?: string }

type Carry = { kind: 'branch'; id?: string; title: string; text: string; initial?: [number, number]; citations: NoteCitation[] }
type Selection = NoteQuote | Carry
type NoteTab = 'conclusions' | 'excerpts' | 'body'
type ConclusionFilter = 'all' | StageConclusion['conclusion']['status']

const conclusionFilters: { value: ConclusionFilter; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'pending', label: '待验证' },
  { value: 'resolved', label: '已解决' },
]

function searchText(value: string) {
  return value.normalize('NFKC').toLowerCase()
}

function matchesExcerpt(item: NoteExcerpt, terms: string[]) {
  if (!terms.length) return true
  const content = searchText([
    item.text, item.origin.title,
    ...item.citations.flatMap(({ source }) => [source.title, source.url, source.knowledge_base]),
  ].join('\n'))
  return terms.every(term => content.includes(term))
}

function citationNumbers(content: string) {
  // Scan code spans before plain citation markers. A citation immediately
  // after a word or a code span still belongs to the surrounding prose.
  const codeOrCitation = /(?<![\\`])(`+)(?!`)[\s\S]*?(?<!`)\1(?!`)|(?<!\\)\[(\d+)\](?![(:])/g
  const numbers = new Set<number>()
  for (const [, , number] of content.matchAll(codeOrCitation)) {
    if (number) numbers.add(Number(number))
  }
  return [...numbers]
}

function suggestedCitations(content: string, citations: NoteCitation[]) {
  const matching = citationNumbers(content)
  const cited = citations.filter(citation => matching.includes(citation.number))
  return (cited.length ? cited : citations).map(citation => citation.number)
}

function MissingCitations({ content, kept }: { content: string; kept: number[] }) {
  const missing = citationNumbers(content).filter(number => !kept.includes(number))
  if (!missing.length) return null
  return <p className="learning-note-muted">摘录未附带 {missing.map(number => `[${number}]`).join('、')} 的参考资料。</p>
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
    <MissingCitations content={text} kept={included} />
    {error && <p className="learning-note-error" role="alert">{error}</p>}
    <div className="learning-note-actions">
      <button type="button" disabled={busy} onClick={onCancel}>取消</button>
      <button type="button" className="primary" disabled={busy || length === 0 || length > excerptLimit}
        onClick={() => void onConfirm(text.trim(), included)}>{busy ? '正在保存…' : carry ? '加入阶段笔记' : '确认摘录'}</button>
    </div>
  </div>
}

export function LearningNotes({ userID, goalID, nodeID, title, branch, request, focusExcerptID, onEdit, onDismiss, onUnauthorized, onOrigin, onOpenNote,
  onConclusionsChanged, onContinueConclusion, onExcerptQuestion, onResultOrigin }: {
  userID: string
  goalID: string
  nodeID: string
  title: string
  branch: boolean
  request?: true | NoteQuote
  focusExcerptID?: string
  onEdit: () => void
  onDismiss: () => void
  onUnauthorized: (cause: unknown) => Promise<void>
  onOrigin: (origin: NoteOrigin, card?: boolean) => void
  onOpenNote: (location: NoteLocation) => void
  onConclusionsChanged: () => void
  onContinueConclusion?: (item: StageConclusion) => void
  onExcerptQuestion: (item: NoteExcerpt) => boolean
  onResultOrigin: (id: string) => void
}) {
  const path = `/goals/${encodeURIComponent(goalID)}/steps/${encodeURIComponent(nodeID)}/note`
  const [sending, setSending] = useState(false)
  const editor = useLearningNote(path, studyStorageKey(userID, `note.${goalID}.${nodeID}`), !!request, onUnauthorized, sending)
  const dialog = useRef<HTMLDialogElement>(null)
  const body = useRef<HTMLTextAreaElement>(null)
  const noteTitle = useRef<HTMLHeadingElement>(null)
  const scrollable = useRef<HTMLDivElement>(null)
  const cancelRemove = useRef<HTMLButtonElement>(null)
  const handledFocus = useRef<string | undefined>(undefined)
  const mutation = useRef<AbortController | null>(null)
  const heading = useId()
  const [preview, setPreview] = useState(false)
  const [chosenTab, setChosenTab] = useState<NoteTab>()
  const [conclusionFilter, setConclusionFilter] = useState<ConclusionFilter>('all')
  const [query, setQuery] = useState('')
  const [savedExcerptID, setSavedExcerptID] = useState<string>()
  const [carry, setCarry] = useState<Carry>()
  const [carried, setCarried] = useState<NoteExcerpt>()
  const [removing, setRemoving] = useState<string>()
  const [missingFocus, setMissingFocus] = useState(false)
  const [actionError, setActionError] = useState('')
  const [feedback, setFeedback] = useState('')
  const selection = carry ?? (request === true ? undefined : request)
  const content = editor.draft?.content ?? editor.note?.content ?? ''
  const length = [...content].length
  const ready = !!editor.note && !editor.loading && !editor.loadError
  const localDraft = !!editor.draft && !!editor.loadError
  const entries = editor.note?.excerpts ?? []
  const conclusions = entries.filter(item => item.conclusion)
  const excerpts = entries.filter(item => !item.conclusion)
  const excerptTarget = savedExcerptID ?? focusExcerptID
  const target = excerptTarget && entries.find(item => item.id === excerptTarget)
  const defaultTab = target ? (target.conclusion ? 'conclusions' : 'excerpts')
    : editor.draft ? 'body' : conclusions.length ? 'conclusions' : excerpts.length ? 'excerpts' : 'body'
  const tab = ready ? chosenTab ?? defaultTab : 'body'
  const tabs: { id: NoteTab; label: string; count?: number }[] = [
    ...(!branch ? [{ id: 'conclusions' as const, label: '阶段结论', count: conclusions.length }] : []),
    { id: 'excerpts', label: '摘录', count: excerpts.length },
    { id: 'body', label: '正文' },
  ]
  const terms = searchText(query).trim().split(/\s+/).filter(Boolean)
  const visibleEntries = (tab === 'conclusions'
    ? conclusions.filter(item => conclusionFilter === 'all' || item.conclusion?.status === conclusionFilter)
    : tab === 'excerpts' ? excerpts.filter(item => matchesExcerpt(item, terms)) : []).reverse()

  useEffect(() => {
    if (request && !dialog.current?.open) dialog.current?.showModal()
    if (!request && dialog.current?.open) dialog.current.close()
  }, [request])

  useEffect(() => () => mutation.current?.abort(), [])

  useEffect(() => {
    if (ready && request === true && !excerptTarget && editor.draft && !chosenTab) setChosenTab('body')
  }, [ready, request, excerptTarget, editor.draft, chosenTab])

  useEffect(() => {
    if (!request || !ready || selection || !excerptTarget || handledFocus.current === excerptTarget) return
    const item = dialog.current?.querySelector<HTMLElement>(`[data-excerpt-id="${CSS.escape(excerptTarget)}"]`)
    if (item) {
      handledFocus.current = excerptTarget
      item.scrollIntoView({ block: 'center' })
      item.focus({ preventScroll: true })
    } else if (!target) {
      handledFocus.current = excerptTarget
      setMissingFocus(true)
      noteTitle.current?.focus({ preventScroll: true })
    }
  }, [request, ready, selection, excerptTarget, target, tab])

  useEffect(() => {
    if (removing) cancelRemove.current?.focus({ preventScroll: true })
  }, [removing])

  function dismiss() {
    if (sending) return
    if (!editor.saving && !editor.conflict && !editor.saveError && !editor.loadError && !editor.loading) void editor.save()
    dialog.current?.close()
    setCarry(undefined)
    setCarried(undefined)
    setRemoving(undefined)
    setMissingFocus(false)
    handledFocus.current = undefined
    setActionError('')
    setFeedback('')
    setPreview(false)
    setChosenTab(undefined)
    setConclusionFilter('all')
    setQuery('')
    setSavedExcerptID(undefined)
    onDismiss()
  }

  function switchTab(next: NoteTab) {
    setChosenTab(next)
    setRemoving(undefined)
    setActionError('')
    if (scrollable.current) scrollable.current.scrollTop = 0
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
    setCarried(undefined)
    setRemoving(undefined)
    setCarry({ kind: 'branch', id: item?.id, title, text: item?.text ?? content,
      initial: item ? undefined : range, citations: item?.citations ?? [] })
  }

  async function mutate(operation: (signal: AbortSignal, current: () => boolean) => Promise<void>) {
    if (mutation.current) return
    const session = getSessionRevision()
    const controller = new AbortController()
    mutation.current = controller
    const current = () => !controller.signal.aborted && session === getSessionRevision()
    setSending(true)
    setActionError('')
    try {
      await operation(controller.signal, current)
    } catch (cause) {
      if (current()) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setActionError(errorMessage(failure)) }
      }
    } finally {
      if (mutation.current === controller) mutation.current = null
      if (current()) setSending(false)
    }
  }

  async function confirm(text: string, numbers: number[]) {
    if (!selection) return
    await mutate(async (signal, current) => {
      if (selection.kind === 'branch' && !selection.id && !(await editor.save())) {
        if (current()) setActionError('请先解决正文的保存问题，再带回阶段笔记。')
        return
      }
      if (!current()) return
      const transfer = selection.kind === 'branch'
      const payload = selection.kind === 'branch' ? { excerpt_id: selection.id } : { kind: selection.kind, id: selection.id }
      const saved = await api<NoteExcerpt>(path + (transfer ? '/carry' : '/excerpts'), {
        method: 'POST', signal, body: JSON.stringify({ ...payload, text, citation_numbers: numbers }),
      })
      if (!current()) return
      if (transfer) {
        setCarry(undefined)
        setCarried(saved)
        setFeedback('已加入所属阶段的笔记。')
      } else {
        editor.addExcerpt(saved)
        setChosenTab('excerpts')
        setQuery('')
        handledFocus.current = undefined
        setSavedExcerptID(saved.id)
        setFeedback('摘录已保存。')
        onEdit()
      }
    })
  }

  function cancelRemoval() {
    const id = removing
    setRemoving(undefined)
    setActionError('')
    if (id) requestAnimationFrame(() => dialog.current?.querySelector<HTMLButtonElement>(
      `[data-excerpt-id="${CSS.escape(id)}"] [data-remove-excerpt]`)?.focus({ preventScroll: true }))
  }

  async function removeExcerpt(item: NoteExcerpt) {
    if (editor.saving) return
    await mutate(async (signal, current) => {
      await api(path + '/excerpts/' + encodeURIComponent(item.id), { method: 'DELETE', signal })
      if (!current()) return
      editor.removeExcerpt(item.id)
      if (item.conclusion) onConclusionsChanged()
      setRemoving(undefined)
      setCarried(undefined)
      setFeedback(item.conclusion ? '结论已移除。' : '摘录已移除。')
      requestAnimationFrame(() => dialog.current?.querySelector<HTMLButtonElement>('.learning-note-tabs [aria-pressed="true"]')
        ?.focus({ preventScroll: true }))
    })
  }

  function openCarriedExcerpt() {
    const rootID = carried?.origin.root_id
    if (sending || !rootID || !carried) return
    dismiss()
    onOpenNote({ rootID, nodeID: rootID, excerptID: carried.id })
  }

  function visit(origin: NoteOrigin, card = false) {
    if (sending) return
    dismiss()
    onOrigin(origin, card)
  }

  function askAboutExcerpt(item: NoteExcerpt) {
    if (sending) return
    if (onExcerptQuestion(item)) dismiss()
    else setActionError('请先继续或退出当前自测。')
  }

  const status = editor.saving ? '正在保存…' : editor.conflict ? '有版本冲突' : editor.saveError ? '保存失败'
    : editor.draft ? '有未保存修改' : editor.note ? '已保存' : ''

  return <dialog className={`learning-note learning-notebook${selection ? ' is-selecting' : ''}`} ref={dialog} aria-labelledby={heading}
    onCancel={event => {
      event.preventDefault()
      if (sending) return
      if (selection) cancelSelection()
      else if (removing) cancelRemoval()
      else dismiss()
    }}
    onClick={event => { if (event.target === dialog.current) dismiss() }}>
    <header className="learning-note-heading">
      <div><h2 ref={noteTitle} id={heading} tabIndex={-1}>{selection ? selection.kind === 'branch' ? '带回主线' : '摘到笔记' : branch ? '分支笔记' : '阶段笔记'}</h2>
        <p>{title}</p></div>
      <button type="button" className="learning-note-close" aria-label="关闭学习笔记" disabled={sending}
        onClick={dismiss} autoFocus><Icon name="x" size={19} /></button>
    </header>
    {!selection && ready && <nav className="learning-note-tabs" aria-label="笔记内容">
      {tabs.map(({ id, label, count }) => <button type="button" key={id} aria-pressed={tab === id}
        disabled={sending} onClick={() => switchTab(id)}>
        {label}{!!count && <span>{count}</span>}
      </button>)}
    </nav>}
    <div className="learning-note-main" ref={scrollable}>
      {editor.loading && <p role="status" className="learning-note-muted">正在读取笔记…</p>}
      {editor.loadError && <div role="alert" className="learning-note-error">
        <p>{editor.loadError}</p><button type="button" onClick={() => void editor.refresh()}>重新读取</button>
      </div>}
      {ready && selection &&
        <SelectExcerpt key={`${selection.kind}.${selection.id ?? 'body'}`} selection={selection} busy={sending} error={actionError}
          onConfirm={confirm} onCancel={cancelSelection} />}
      {!selection && (ready || localDraft) && <>
          {missingFocus && <p className="learning-note-muted" role="status">这条摘录已不在笔记中，可以继续查看笔记。</p>}
          {ready && editor.conflict && editor.note && <div className="learning-note-error" role="alert">
            <p>另一个窗口保存了新版本。正文中保留了本窗口的草稿。</p>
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
          {feedback && <div className="learning-note-row learning-note-feedback">
            <span role="status">{feedback}</span>
            {carried && <button type="button" className="learning-note-link" disabled={sending} onClick={openCarriedExcerpt}>查看阶段笔记</button>}
          </div>}
          {actionError && !removing && <p role="alert" className="learning-note-error">{actionError}</p>}
          {tab === 'body' ? <>
            <div className="learning-note-row learning-note-editor-bar">
              <div className="learning-note-switch" role="group" aria-label="正文视图">
                <button type="button" aria-pressed={!preview} onClick={() => setPreview(false)}>编辑</button>
                <button type="button" aria-pressed={preview} onClick={() => setPreview(true)}>预览</button>
              </div>
              <span className="learning-note-muted" role="status">{status}</span>
            </div>
            {preview ? <section className="learning-note-preview" aria-label="笔记预览">
              {content.trim() ? <Markdown content={content} allowImages={false} /> : <p>还没有写下正文。</p>}
            </section>
              : <label className="learning-note-label">笔记正文
                <textarea ref={body} value={content} onChange={event => {
                  if ([...event.target.value].length > noteLimit) return
                  setChosenTab('body')
                  editor.change(event.target.value)
                }} placeholder="写下理解、实验或待查的问题，可使用 Markdown。" />
              </label>}
            {(branch || length >= noteLimit) && <div className="learning-note-row">
              {branch && <button type="button" className="learning-note-link" disabled={!ready || !content.trim() || editor.conflict || editor.saving}
                onClick={() => selectForCarry()}>带回主线</button>}
              {length >= noteLimit && <span className="learning-note-muted">正文已达 {noteLimit} 字</span>}
            </div>}
          </> : <section className="learning-note-excerpts" aria-label={tab === 'conclusions' ? '阶段结论' : '笔记摘录'}>
            {tab === 'conclusions' && conclusions.length > 0 && <div className="learning-note-filters" role="group" aria-label="结论状态">
              {conclusionFilters.map(({ value, label }) => <button key={value} type="button" aria-pressed={conclusionFilter === value}
                disabled={sending} onClick={() => {
                  setConclusionFilter(value)
                  setRemoving(undefined)
                  setActionError('')
                }}>{label}</button>)}
            </div>}
            {tab === 'excerpts' && excerpts.length > 0 && <>
              <label className="learning-note-search">
                <Icon name="search" size={17} />
                <input type="search" aria-label="搜索摘录" placeholder="搜索摘录或出处" value={query} disabled={sending}
                  onChange={event => {
                    setQuery(event.target.value)
                    setRemoving(undefined)
                    setActionError('')
                  }} />
              </label>
              {terms.length > 0 && visibleEntries.length > 0 &&
                <span className="visually-hidden" role="status">找到 {visibleEntries.length} 条摘录</span>}
            </>}
            {!visibleEntries.length && <p className="learning-note-empty" role="status">{tab === 'conclusions'
              ? conclusions.length ? '这个状态下暂无结论。' : '把分支中的结论带回主线后，会显示在这里。'
              : excerpts.length ? '没有匹配的摘录。' : '在问答或知识卡片中选择「摘到笔记」，即可在这里回看。'}</p>}
            {visibleEntries.length > 0 && <ol>{visibleEntries.map(item => <li key={item.id} tabIndex={-1} data-excerpt-id={item.id}
              data-conclusion-status={item.conclusion?.status}>
              <div className="learning-note-entry-meta">
                {item.conclusion && <span className="learning-note-entry-status">{item.result ? resultLabels[item.result.status] : item.conclusion.status === 'resolved' ? '已解决' : '待验证'}</span>}
                <p className="learning-note-origin">{item.origin.title}</p>
              </div>
              {item.conclusion ? <p className="learning-note-conclusion-text">{item.text}</p> : <Markdown content={item.text} allowImages={false} />}
              {item.conclusion && <div className="learning-note-next-step">
                <p className="learning-note-conclusion-next"><strong>下一步</strong> {item.conclusion.next_step}</p>
                <button type="button" className="learning-note-entry-action" disabled={sending || !onContinueConclusion}
                  onClick={() => {
                    if (sending || !item.conclusion || !onContinueConclusion) return
                    dismiss()
                    onContinueConclusion({ ...item, conclusion: item.conclusion })
                  }}><Icon name="arrowRight" size={14} />从这里继续</button>
              </div>}
              {!item.conclusion && <MissingCitations content={item.text} kept={item.citations.map(value => value.number)} />}
              {item.result && <LearningResultNote result={item.result} kind={item.conclusion ? 'conclusion' : 'quiz'} onOrigin={id => {
                if (sending) return
                dismiss()
                onResultOrigin(id)
              }} />}
              <div className="learning-note-entry-footer">
                {!item.conclusion && <button type="button" className="learning-note-entry-action" disabled={sending} onClick={() => askAboutExcerpt(item)}>
                  <Icon name="pencil" size={14} />用这段自测
                </button>}
                <Sources sources={item.citations.map(value => value.source)} numbers={item.citations.map(value => value.number)} />
                <div className="learning-note-excerpt-links">
                  {item.origin.kind === 'branch' && <button type="button" className="learning-note-link" onClick={() => visit(item.origin)}>查看来源分支笔记</button>}
                  {item.origin.card_id && <button type="button" className="learning-note-link" onClick={() => visit(item.origin, true)}>查看原卡片</button>}
                  {item.origin.message_id && <button type="button" className="learning-note-link"
                    onClick={() => visit(item.conclusion ? { ...item.origin, kind: 'message' } : item.origin)}>{item.conclusion ? '回看原提问' : '定位原消息'}</button>}
                  {branch && <button type="button" className="learning-note-link" disabled={sending} onClick={() => selectForCarry(item)}>带回主线</button>}
                  {removing !== item.id && <button type="button" className="learning-note-link learning-note-remove" data-remove-excerpt
                    disabled={sending || editor.saving} onClick={() => { setRemoving(item.id); setActionError('') }}>
                    {item.conclusion ? '移除结论' : '移除摘录'}
                  </button>}
                </div>
              </div>
              {removing === item.id && <div className="learning-note-remove-confirm" role="group" aria-label={item.conclusion ? '确认移除结论' : '确认移除摘录'}>
                <p>从这份笔记移除这条{item.conclusion ? '结论' : '摘录'}？</p>
                {actionError && <p className="learning-note-error" role="alert">{actionError}</p>}
                <div className="learning-note-actions">
                  <button type="button" ref={cancelRemove} disabled={sending} onClick={cancelRemoval}>取消</button>
                  <button type="button" className="learning-note-remove" disabled={sending || editor.saving}
                    onClick={() => void removeExcerpt(item)}>{sending ? '正在移除…' : '确认移除'}</button>
                </div>
              </div>}
            </li>)}</ol>}
          </section>}
        </>}
    </div>
  </dialog>
}
