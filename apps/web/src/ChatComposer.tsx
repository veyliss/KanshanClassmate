import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { Icon, type IconName } from './Icon'

export const learningPrompts = {
  diagram: { label: '画成图解', icon: 'network', text: '请把刚才的关键步骤或关系画成一张图，并用一句话说明。',
    replyText: '请把引用回复里的关键步骤或关系画成一张图，并用一句话说明。' },
  example: { label: '举个例子', icon: 'sparkles', text: '请用一个贴近日常生活的例子，帮我理解刚才的内容。' },
  quiz: { label: '考考我', icon: 'pencil', text: '请围绕刚才的内容问我一个问题，先不要公布答案，等我回答。',
    replyText: '请围绕引用的回复问我一个问题，先不要公布答案，等我回答。' },
  simpler: { label: '换个讲法', icon: 'layers', text: '这部分我还没弄懂，请换一种更简单的讲法，一步一步解释。' },
  rest: { label: '先休息一下', icon: 'cup', text: '我有点累，想先休息一下。请帮我简单回顾今天学到的内容。' },
} satisfies Record<string, { label: string; icon: IconName; text: string; replyText?: string }>

type Props = {
  inputRef: RefObject<HTMLTextAreaElement | null>
  draft: string
  loading: boolean
  streaming: boolean
  recovering: boolean
  replyReference?: string
  quiz?: { title: string; preview: string; retrying: boolean; onExit: () => void }
  onChange: (value: string) => void
  onPrefill: (value: string) => void
  onSend: () => void
  onPause: () => void
  onRemoveReference: () => void
  onOpenBranch: () => void
  openingBranch: boolean
}

function fitInput(field: HTMLTextAreaElement) {
  field.style.height = '0px'
  field.style.height = `${field.scrollHeight}px`
}

export function ChatComposer({
  inputRef, draft, loading, streaming, recovering, replyReference, onChange, onPrefill, onSend, onPause, onRemoveReference,
  onOpenBranch, openingBranch, quiz,
}: Props) {
  const [open, setOpen] = useState(false)
  const [branchMode, setBranchMode] = useState(false)
  const menu = useRef<HTMLDivElement>(null)
  const toggle = useRef<HTMLButtonElement>(null)
  const sendLabel = quiz ? (quiz.retrying ? '重试自测' : '发起自测') : branchMode ? '创建分支' : '发送'

  useLayoutEffect(() => {
    if (inputRef.current) fitInput(inputRef.current)
  }, [draft, inputRef])

  useEffect(() => {
    const field = inputRef.current
    if (!field) return
    let width = field.clientWidth
    const observer = new ResizeObserver(() => {
      if (width === field.clientWidth) return
      width = field.clientWidth
      fitInput(field)
    })
    observer.observe(field)
    return () => observer.disconnect()
  }, [inputRef])

  useEffect(() => {
    if (!open) return
    function closeOnOutside(event: PointerEvent) {
      if (!menu.current?.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', closeOnOutside)
    return () => document.removeEventListener('pointerdown', closeOnOutside)
  }, [open])

  function submitQuestion() {
    if (!draft.trim() || loading || streaming || openingBranch) return
    if (branchMode) onOpenBranch()
    else onSend()
  }

  function startBranch() {
    setBranchMode(true)
    if (draft.trim()) onOpenBranch()
    else inputRef.current?.focus({ preventScroll: true })
  }

  return (
    <form className="learning-space-composer" onSubmit={event => { event.preventDefault(); submitQuestion() }}>
      {!quiz && <div className="branch-composer-tools">
        {branchMode ? <><span role="status">分支提问</span><button type="button" className="text-button" disabled={openingBranch}
            onClick={() => { setBranchMode(false); inputRef.current?.focus({ preventScroll: true }) }}>取消</button></>
          : <button type="button" className="text-button branch-composer-start" disabled={loading || streaming || openingBranch} onClick={startBranch}>
            <Icon name="route" size={15} />开个分支
          </button>}
      </div>}
      {quiz ? <div className="learning-space-reply-reference">
        <Icon name="pencil" size={14} /><span title={quiz.preview}>笔记自测 · {quiz.title} · {quiz.preview}</span>
        <button type="button" aria-label="退出自测" title="退出自测" onClick={quiz.onExit}><Icon name="x" size={14} /></button>
      </div> : replyReference && <div className="learning-space-reply-reference">
        <Icon name="chat" size={14} /><span title={replyReference}>{replyReference}</span>
        <button type="button" aria-label="移除回复引用" onClick={onRemoveReference}><Icon name="x" size={14} /></button>
      </div>}
      <div className="learning-space-input">
        {!quiz && <div className="learning-space-quick-actions" ref={menu}
          onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false) }}
          onKeyDown={event => {
            if (open && event.key === 'Escape') {
              event.preventDefault()
              setOpen(false)
              toggle.current?.focus()
            }
          }}>
          <button type="button" className="learning-space-quick-toggle" ref={toggle} disabled={loading}
            aria-expanded={open} aria-controls="prompt-list"
            onClick={() => setOpen(previous => !previous)}>
            <Icon name="sparkles" size={15} />快捷提问
          </button>
          <div id="prompt-list" className="learning-space-prompt-list" data-open={open} inert={!open}
            aria-hidden={!open} role="group" aria-label="选择要填入的问题">
            {Object.values(learningPrompts).map(prompt => (
              <button type="button" key={prompt.label} onClick={() => {
                setOpen(false)
                onPrefill(prompt.text)
              }}><Icon name={prompt.icon} size={16} />{prompt.label}</button>
            ))}
          </div>
        </div>}
        <label className="visually-hidden" htmlFor="message">{quiz ? '自测要求' : branchMode ? '要深入的分支问题' : '向看山提问'}</label>
        <textarea ref={inputRef} id="message" value={draft} onChange={event => onChange(event.target.value)}
          disabled={loading} readOnly={quiz?.retrying} placeholder={quiz ? '希望怎么考？' : branchMode ? '想深入了解什么？' : '向看山提问…'} rows={1} maxLength={8000}
          onKeyDown={event => {
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing && event.nativeEvent.keyCode !== 229) {
              event.preventDefault()
              submitQuestion()
            }
          }}
        />
        {streaming ? (
          <button type="button" className="learning-space-pause" onClick={onPause} disabled={recovering}
            aria-label={recovering ? '确认中…' : '暂停回复'} title={recovering ? '确认中…' : '暂停回复'}>
            <span aria-hidden="true" />
          </button>
        ) : (
          <button type="submit" className={`learning-space-send${branchMode || quiz ? ' branch-composer-submit' : ''}`}
            aria-label={sendLabel} title={sendLabel} disabled={!draft.trim() || loading || openingBranch}>
            {branchMode || quiz ? sendLabel : <Icon name="arrowUp" size={21} />}
          </button>
        )}
      </div>
    </form>
  )
}
