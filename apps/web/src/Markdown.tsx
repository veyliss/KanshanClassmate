import { Children, createContext, createElement, isValidElement, memo, useContext, useEffect, useRef, useState, type ComponentProps, type ReactNode } from 'react'
import ReactMarkdown, { type ExtraProps } from 'react-markdown'
import { Icon } from './Icon'
import { LessonDiagram } from './LessonDiagram'
import { parseArrowFlow, parseFlowFence } from './lessonFlow'
import remarkGfm from 'remark-gfm'

type CopyProps = { getText: () => string; label: string; disabled?: boolean }

export function CopyButton({ getText, label, disabled = false }: CopyProps) {
  const [status, setStatus] = useState<'idle' | 'copying' | 'copied' | 'failed'>('idle')
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      if (timer.current) clearTimeout(timer.current)
    }
  }, [])

  async function copy() {
    if (timer.current) clearTimeout(timer.current)
    setStatus('copying')
    try {
      await navigator.clipboard.writeText(getText())
      if (mounted.current) setStatus('copied')
    } catch {
      if (mounted.current) setStatus('failed')
    }
    if (mounted.current) timer.current = setTimeout(() => setStatus('idle'), 3000)
  }

  return (
    <button
      type="button"
      className={`learning-space-copy ${status === 'failed' ? 'learning-space-copy-failed' : ''}`}
      disabled={disabled || status === 'copying'}
      onClick={() => void copy()}
      aria-label={status === 'failed' ? `${label}失败，点击重试` : label}
    >
      <Icon name={status === 'copied' ? 'check' : 'copy'} size={14} />
      <span aria-live="polite">{status === 'copied' ? '已复制' : status === 'failed' ? '复制失败，重试' : status === 'copying' ? '复制中…' : label}</span>
    </button>
  )
}

const MessageSource = createContext({ content: '', complete: true })

function CodeBlock({ children, node }: { children?: ReactNode } & ExtraProps) {
  const { content } = useContext(MessageSource)
  const block = useRef<HTMLPreElement>(null)
  const code = Children.toArray(children).find(child => isValidElement<{ className?: string }>(child))
  const language = isValidElement<{ className?: string }>(code)
    ? code.props.className?.match(/language-([^\s]+)/)?.[1]
    : undefined

  if (language === 'flow' && node?.position) {
    // CommonMark also labels unclosed fences as code. Check the original delimiters, including during streaming.
    const { start, end } = node.position
    if (start.offset !== undefined && end.offset !== undefined && end.offset - start.offset <= 1000) {
      const raw = content.slice(start.offset, end.offset)
      const steps = parseFlowFence(raw)
      if (steps) return <LessonDiagram steps={steps} source={raw}><CopyButton label="复制原文" getText={() => raw} /></LessonDiagram>
    }
  }

  return (
    <div className="learning-space-code">
      <div className="learning-space-code-toolbar">
        <span>{language || '代码'}</span>
        <CopyButton label="复制代码" getText={() => block.current?.textContent || ''} />
      </div>
      <pre ref={block} tabIndex={0} aria-label={language ? `${language} 代码，可横向滚动` : '代码，可横向滚动'}>{children}</pre>
    </div>
  )
}

function isCheckLabel(children: ReactNode, requireBold = false) {
  const bold = isValidElement<{ children: ReactNode }>(children) && children.type === 'strong'
  const text = bold ? children.props.children : requireBold ? undefined : children
  return typeof text === 'string' && /^理解检查[：:]?$/.test(text.trim())
}

function MarkdownHeading({ children, node, className, ...attributes }: ComponentProps<'h2'> & ExtraProps) {
  const classes = isCheckLabel(children) ? `${className || ''} lesson-check-title`.trim() : className
  return createElement(node?.tagName || 'h2', { ...attributes, className: classes }, children)
}

function MarkdownParagraph({ children }: { children?: ReactNode }) {
  const { complete } = useContext(MessageSource)
  if (complete && typeof children === 'string') {
    const steps = parseArrowFlow(children)
    if (steps) return <LessonDiagram steps={steps} source={children}><CopyButton label="复制原文" getText={() => children} /></LessonDiagram>
  }
  return <p className={isCheckLabel(children, true) ? 'lesson-check-title' : undefined}>{children}</p>
}

function MarkdownLink({ children, href }: { children?: ReactNode; href?: string }) {
  return <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
}

function MarkdownTable({ children }: { children?: ReactNode }) {
  return <div className="learning-space-table lesson-table" tabIndex={0} role="region" aria-label="表格，可横向滚动"><table>{children}</table></div>
}

const markdownComponents = {
  pre: CodeBlock, p: MarkdownParagraph, a: MarkdownLink, table: MarkdownTable,
  h1: MarkdownHeading, h2: MarkdownHeading, h3: MarkdownHeading, h4: MarkdownHeading, h5: MarkdownHeading, h6: MarkdownHeading,
}

export const Markdown = memo(function Markdown({ content, complete = true, allowImages = true }: { content: string; complete?: boolean; allowImages?: boolean }) {
  return (
    <div className="learning-space-markdown">
      <MessageSource.Provider value={{ content, complete }}>
        <ReactMarkdown remarkPlugins={[remarkGfm]} skipHtml disallowedElements={allowImages ? undefined : ['img']} components={markdownComponents}>{content}</ReactMarkdown>
      </MessageSource.Provider>
    </div>
  )
})
