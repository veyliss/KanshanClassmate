import { Children, isValidElement, useEffect, useRef, useState, type ReactNode } from 'react'
import ReactMarkdown from 'react-markdown'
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
      <span aria-live="polite">{status === 'copied' ? '已复制' : status === 'failed' ? '复制失败，重试' : status === 'copying' ? '复制中…' : label}</span>
    </button>
  )
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const block = useRef<HTMLPreElement>(null)
  const code = Children.toArray(children).find(child => isValidElement<{ className?: string }>(child))
  const language = isValidElement<{ className?: string }>(code)
    ? code.props.className?.match(/language-([^\s]+)/)?.[1]
    : undefined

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

function MarkdownLink({ children, href }: { children?: ReactNode; href?: string }) {
  return <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
}

function MarkdownTable({ children }: { children?: ReactNode }) {
  return <div className="learning-space-table" tabIndex={0} aria-label="表格，可横向滚动"><table>{children}</table></div>
}

const markdownComponents = { pre: CodeBlock, a: MarkdownLink, table: MarkdownTable }

export function Markdown({ content }: { content: string }) {
  return (
    <div className="learning-space-markdown">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        skipHtml
        components={markdownComponents}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}
