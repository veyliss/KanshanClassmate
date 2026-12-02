import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { Icon, type IconName } from './Icon'

const prompts: { label: string; icon: IconName; text: string }[] = [
  { label: '画成图解', icon: 'network', text: '请把刚才的关键步骤或关系画成一张图，并用一句话说明。' },
  { label: '举个例子', icon: 'sparkles', text: '请用一个贴近日常生活的例子，帮我理解刚才的内容。' },
  { label: '考考我', icon: 'pencil', text: '请围绕刚才的内容问我一个问题，先不要公布答案，等我回答。' },
  { label: '换个讲法', icon: 'layers', text: '这部分我还没弄懂，请换一种更简单的讲法，一步一步解释。' },
  { label: '先休息一下', icon: 'cup', text: '我有点累，想先休息一下。请帮我简单回顾今天学到的内容。' },
]

type Props = {
  inputRef: RefObject<HTMLTextAreaElement | null>
  draft: string
  loading: boolean
  streaming: boolean
  recovering: boolean
  onChange: (value: string) => void
  onPrefill: (value: string) => void
  onSend: () => void
  onPause: () => void
}

function fitInput(field: HTMLTextAreaElement) {
  field.style.height = '0px'
  field.style.height = `${field.scrollHeight}px`
}

export function ChatComposer({ inputRef, draft, loading, streaming, recovering, onChange, onPrefill, onSend, onPause }: Props) {
  const [open, setOpen] = useState(false)
  const menu = useRef<HTMLDivElement>(null)
  const toggle = useRef<HTMLButtonElement>(null)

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

  return (
    <form className="learning-space-composer" onSubmit={event => { event.preventDefault(); onSend() }}>
      <div className="learning-space-input">
        <div className="learning-space-quick-actions" ref={menu}
          onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false) }}
          onKeyDown={event => {
            if (open && event.key === 'Escape') {
              event.preventDefault()
              setOpen(false)
              toggle.current?.focus()
            }
          }}>
          <button type="button" className="learning-space-add" ref={toggle} disabled={loading}
            aria-label="快捷提问" title="快捷提问" aria-expanded={open} aria-controls="prompt-list"
            onClick={() => setOpen(previous => !previous)}>
            <Icon name="plus" size={21} />
          </button>
          <div id="prompt-list" className="learning-space-prompt-list" data-open={open} inert={!open}
            aria-hidden={!open} role="group" aria-label="选择要填入的问题">
            {prompts.map(prompt => (
              <button type="button" key={prompt.label} onClick={() => {
                setOpen(false)
                onPrefill(prompt.text)
              }}><Icon name={prompt.icon} size={16} />{prompt.label}</button>
            ))}
          </div>
        </div>
        <label className="visually-hidden" htmlFor="message">向看山提问</label>
        <textarea ref={inputRef} id="message" value={draft} onChange={event => onChange(event.target.value)}
          disabled={loading} placeholder="向看山提问…" rows={1} maxLength={8000}
          onKeyDown={event => {
            if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing && event.nativeEvent.keyCode !== 229) {
              event.preventDefault()
              if (!streaming) onSend()
            }
          }}
        />
        {streaming ? (
          <button type="button" className="learning-space-pause" onClick={onPause} disabled={recovering}
            aria-label={recovering ? '确认中…' : '暂停回复'} title={recovering ? '确认中…' : '暂停回复'}>
            <span aria-hidden="true" />
          </button>
        ) : (
          <button type="submit" className="learning-space-send" aria-label="发送" title="发送" disabled={!draft.trim() || loading}>
            <Icon name="arrowUp" size={21} />
          </button>
        )}
      </div>
    </form>
  )
}
