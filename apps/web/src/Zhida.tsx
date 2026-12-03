import { useEffect, useRef, useState, type FormEvent } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { APIError, errorMessage, getSessionRevision, sourceURL, subscribeSessionReset } from './api'
import { readZhida, zhidaQuestionLimit } from './exploreApi'
import { Icon } from './Icon'
import './explore.css'

type Turn = { question: string; text: string; status: 'asking' | 'complete' | 'stopped' | 'failed'; error?: string }

const answerComponents: Components = {
  a: ({ href, children }) => href ? <a href={href} target="_blank" rel="noopener noreferrer" data-learning-source>{children}</a> : <span>{children}</span>,
  table: ({ children }) => <div className="zhida-table" role="region" aria-label="回答中的表格，可横向滚动" tabIndex={0}><table>{children}</table></div>,
}

export function Zhida({ onBack, onUnauthorized }: {
  onBack: () => void
  onUnauthorized: (cause: unknown) => Promise<void>
}) {
  const [draft, setDraft] = useState('')
  const [turn, setTurn] = useState<Turn | null>(null)
  const request = useRef<AbortController | null>(null)
  const question = draft.trim()
  const tooLong = [...question].length > zhidaQuestionLimit
  const asking = turn?.status === 'asking'

  useEffect(() => {
    const unsubscribe = subscribeSessionReset(() => {
      request.current?.abort()
      request.current = null
      setDraft('')
      setTurn(null)
    })
    return () => { unsubscribe(); request.current?.abort() }
  }, [])

  async function ask(text: string) {
    if (request.current || !text || [...text].length > zhidaQuestionLimit) return
    const controller = new AbortController()
    const revision = getSessionRevision()
    const current = () => request.current === controller && !controller.signal.aborted && revision === getSessionRevision()
    request.current = controller
    setTurn({ question: text, text: '', status: 'asking' })
    let reply = ''

    try {
      await readZhida(text, controller.signal, delta => {
        if (!current()) return
        reply += delta
        setTurn({ question: text, text: reply, status: 'asking' })
      })
      if (current()) setTurn({ question: text, text: reply, status: 'complete' })
    } catch (cause) {
      if (!current()) return
      if (cause instanceof APIError && cause.status === 401) {
        try { await onUnauthorized(cause) } catch (failure) { cause = failure }
      }
      if (current()) setTurn({ question: text, text: reply, status: 'failed', error: errorMessage(cause) })
    } finally {
      if (request.current === controller) request.current = null
    }
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    void ask(question)
  }

  function stop() {
    request.current?.abort()
    request.current = null
    setTurn(previous => previous?.status === 'asking' ? { ...previous, status: 'stopped' } : previous)
  }

  return <section className="zhida-view" aria-label="知乎直答">
    <button type="button" className="zhida-back text-button" onClick={onBack}><Icon name="arrowRight" size={16} />返回探索</button>
    <form className="zhida-form" onSubmit={submit}>
      <label htmlFor="zhida-question">向知乎直答提问</label>
      <textarea id="zhida-question" rows={3} value={draft} required disabled={asking} maxLength={zhidaQuestionLimit * 2}
        aria-invalid={tooLong || undefined} aria-describedby={tooLong ? 'zhida-question-error' : undefined}
        placeholder="写下你的问题…" onChange={event => setDraft(event.target.value)} />
      <div className="zhida-form-actions">
        {tooLong && <span id="zhida-question-error" role="status">问题最多 {zhidaQuestionLimit} 字。</span>}
        {asking
          ? <button type="button" className="zhida-stop secondary" onClick={stop}>停止回答</button>
          : <button type="submit" className="zhida-send primary" disabled={!question || tooLong}>
              提问<Icon name="arrowUp" size={17} />
            </button>}
      </div>
    </form>
    {turn && <section className="zhida-answer" aria-label="知乎直答回答" aria-busy={asking}>
      {turn.text.trim() && <h2 className="zhida-source"><Icon name="chat" size={16} />由知乎直答生成</h2>}
      {turn.question !== question && <p className="zhida-asked">{turn.question}</p>}
      {turn.text.trim() && <div className="zhida-response">
        <ReactMarkdown remarkPlugins={[remarkGfm]} skipHtml disallowedElements={['img']} components={answerComponents}
          urlTransform={url => sourceURL(url) || ''}>{turn.text}</ReactMarkdown>
      </div>}
      {asking && <p className="zhida-status" role="status"><span className="loading-mark" />知乎直答正在回答…</p>}
      {turn.status === 'complete' && <p className="visually-hidden" role="status">回答已生成。</p>}
      {turn.status === 'stopped' && <p className="zhida-status" role="status">已停止回答。</p>}
      {turn.status === 'failed' && <p className="zhida-status explore-error" role="alert">{turn.error}</p>}
      {(turn.status === 'failed' || turn.status === 'stopped') && <button type="button" className="zhida-retry text-button"
        onClick={() => void ask(turn.question)}>重试回答</button>}
    </section>}
  </section>
}
