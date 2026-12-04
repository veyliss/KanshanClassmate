import { useCallback, useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { APIError, ensureSession, errorMessage, getSessionRevision, restoreSession, sourceURL, subscribeSessionReset, type Source } from './api'
import { desktopLearningDraftLimit, type DesktopLearningRequest } from './desktopLearning'
import { exploreSearchLimit, readZhida, searchExplore, zhidaQuestionLimit } from './exploreApi'
import { Icon } from './Icon'
import { usePetReceiptSeen } from './usePetReceiptSeen'
import { ZhidaAnswer } from './ZhidaAnswer'

type Action = 'search' | 'ask'
type Result = {
  id: number
  action: Action
  query: string
  status: 'loading' | 'ready' | 'stopped' | 'error'
  sources?: Source[]
  answer?: string
  unread?: boolean
  userID?: string
  error?: string
}

export function usePetSearch() {
  const [draft, setDraft] = useState('')
  const [result, setResult] = useState<Result | null>(null)
  const [sessionExpired, setSessionExpired] = useState(false)
  const request = useRef<AbortController | null>(null)
  const nextResultID = useRef(0)

  const markRead = useCallback((id: number) => {
    setResult(previous => previous?.id === id && previous.unread ? { ...previous, unread: false } : previous)
  }, [])

  useEffect(() => {
    const unsubscribe = subscribeSessionReset(() => {
      request.current?.abort()
      request.current = null
      setDraft('')
      setResult(null)
      setSessionExpired(true)
    })
    return () => { unsubscribe(); request.current?.abort() }
  }, [])

  async function run(action: Action, query: string) {
    const limit = action === 'search' ? exploreSearchLimit : zhidaQuestionLimit
    if (request.current || !query || [...query].length > limit) return
    const controller = new AbortController()
    const { signal } = controller
    const revision = getSessionRevision()
    const current = () => request.current === controller && !signal.aborted && getSessionRevision() === revision
    const pending: Result = { id: ++nextResultID.current, action, query, status: 'loading' }
    request.current = controller
    setSessionExpired(false)
    setResult(pending)
    try {
      const { user_id: userID } = await ensureSession()
      if (!current()) return
      if (action === 'search') {
        const sources = await searchExplore(query, signal)
        if (current()) setResult({ ...pending, sources, userID, status: 'ready' })
      } else {
        let answer = ''
        await readZhida(query, signal, delta => {
          if (!current()) return
          answer += delta
          setResult({ ...pending, answer })
        })
        if (current()) setResult({ ...pending, answer, userID, status: 'ready', unread: true })
      }
    } catch (cause) {
      if (!current()) return
      if (cause instanceof APIError && cause.status === 401) {
        try { await restoreSession(cause) } catch (failure) { cause = failure }
      }
      if (current()) setResult(previous => previous && { ...previous, status: 'error', error: errorMessage(cause) })
    } finally {
      if (request.current === controller) request.current = null
    }
  }

  function stop() {
    request.current?.abort()
    request.current = null
    setResult(previous => previous?.status === 'loading' ? { ...previous, status: 'stopped' } : previous)
  }

  return { draft, setDraft, result, sessionExpired, run, stop, markRead }
}

export function PetSearch({ search, onLearn }: { search: ReturnType<typeof usePetSearch>; onLearn?: (request: DesktopLearningRequest) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const answer = useRef<HTMLDivElement>(null)
  const [handoffError, setHandoffError] = useState<{ resultID: number; sourceID: string }>()
  const { draft, setDraft, result, sessionExpired, run, stop, markRead } = search
  const query = draft.trim()
  const length = [...query].length
  const busy = result?.status === 'loading'
  const tooLong = length > zhidaQuestionLimit
  const searchTooLong = length > exploreSearchLimit
  const searching = result?.action === 'search'
  const sources = result?.sources?.filter(item => sourceURL(item.url)) ?? []

  useLayoutEffect(() => {
    if (!result) input.current?.focus({ preventScroll: true })
  }, [])

  usePetReceiptSeen(answer, result?.unread ? result.id : undefined, markRead)

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const submitter = (event.nativeEvent as SubmitEvent).submitter
    void run(submitter?.getAttribute('value') === 'ask' ? 'ask' : 'search', query)
  }

  function takeToLearning(source?: Source) {
    if (result?.status !== 'ready' || !result.userID) return
    const text = source ? `${result.query}\n\n一起看看这篇资料\n${source.title}\n${source.url}` : result.query
    if (source && text.length > desktopLearningDraftLimit) {
      setHandoffError({ resultID: result.id, sourceID: source.id })
      return
    }
    onLearn?.({ kind: 'draft', userID: result.userID, text })
  }

  return <div className="pet-search">
    <form className="pet-search-form" onSubmit={submit}>
      <label className="visually-hidden" htmlFor="pet-search-input">关键词或问题</label>
      <div className="pet-search-field">
        <Icon name="search" size={15} />
        <input id="pet-search-input" ref={input} type="text" autoComplete="off" value={draft} readOnly={busy}
          placeholder="输入关键词或问题" maxLength={zhidaQuestionLimit * 2} aria-invalid={tooLong || undefined}
          aria-describedby={searchTooLong ? 'pet-search-limit' : undefined} onChange={event => setDraft(event.target.value)} />
      </div>
      <div className="pet-search-actions">
        {busy ? <button type="button" onClick={stop}>{searching ? '取消搜索' : '停止回答'}</button> : <>
          <button type="submit" value="search" disabled={!query || searchTooLong}>搜资料</button>
          <button type="submit" value="ask" disabled={!query || tooLong}><Icon name="chat" size={14} />提问</button>
        </>}
      </div>
      {searchTooLong && <p className="pet-search-note" id="pet-search-limit" role="status">
        {tooLong ? `问题最多 ${zhidaQuestionLimit} 字。` : `搜资料最多 ${exploreSearchLimit} 字。这段文字可以用来提问。`}
      </p>}
    </form>
    {sessionExpired && <p className="pet-search-error" role="alert">学习会话已过期。请重新输入关键词或问题后再试。</p>}
    {result && <section className="pet-search-result" aria-label={searching ? '知乎搜索结果' : '知乎直答回答'} aria-busy={busy} tabIndex={-1}>
      {result.query !== query && <p className="pet-search-query">{result.query}</p>}
      {sources.length > 0 && <ul className="pet-search-sources">
        {sources.map(source => <li key={source.id}>
          <a href={source.url} target="_blank" rel="noopener noreferrer" data-learning-source>{source.title}</a>
          {source.excerpt && <p>{source.excerpt}</p>}
          {onLearn && <button className="pet-take-to-learning" type="button" onClick={() => takeToLearning(source)}
            aria-label={`把「${source.title}」带到学习空间`}>带到学习空间</button>}
          {handoffError?.resultID === result.id && handoffError.sourceID === source.id &&
            <div className="pet-search-error" role="alert">这篇资料的标题或链接太长。可以打开原文，再复制想学的部分。</div>}
        </li>)}
      </ul>}
      {result.answer?.trim() && <>
        <p className="pet-search-attribution">由知乎直答生成</p>
        <ZhidaAnswer ref={answer} text={result.answer} />
        {onLearn && result.status === 'ready' && <button className="pet-take-to-learning" type="button"
          onClick={() => takeToLearning()}>带到学习空间</button>}
      </>}
      {busy && <p className="pet-search-note" role="status">{searching ? '正在搜索知乎…' : '知乎直答正在回答…'}</p>}
      {result.status === 'ready' && searching && !sources.length && <p className="pet-search-note" role="status">没有找到相关资料，换个关键词试试。</p>}
      {result.status === 'stopped' && <p className="pet-search-note" role="status">{searching ? '已取消搜索。' : '已停止回答。'}</p>}
      {result.status === 'error' && <p className="pet-search-error" role="alert">{result.error}</p>}
      {(result.status === 'stopped' || result.status === 'error') && <button type="button" className="pet-retry"
        onClick={() => void run(result.action, result.query)}>{searching ? '重新搜索' : '重试回答'}</button>}
      {!searching && result.status === 'ready' && <p className="visually-hidden" role="status">回答已生成。</p>}
    </section>}
  </div>
}
