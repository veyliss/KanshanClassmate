import { useEffect, useId, useRef, useState } from 'react'
import { APIError, errorMessage, getSessionRevision, listZhihuAnswers, listZhihuQuestions, sourceURL, type ZhihuAnswerPage, type ZhihuQuestion } from './api'
import { Icon } from './Icon'
import './topic-questions.css'

type Props = {
  goalID: string
  stepID: string
  stageTitle: string
  onUnauthorized: (cause: unknown) => Promise<void>
}

export function TopicQuestions({ goalID, stepID, stageTitle, onUnauthorized }: Props) {
  const titleID = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const request = useRef<AbortController | null>(null)
  const [questions, setQuestions] = useState<ZhihuQuestion[] | null>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [pages, setPages] = useState(() => new Map<string, ZhihuAnswerPage>())
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => () => request.current?.abort(), [])

  function cancelRequest() {
    request.current?.abort()
    request.current = null
    setLoading(false)
    setError('')
  }

  async function read<T>(fetchData: (signal: AbortSignal) => Promise<T>, accept: (data: T) => void) {
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const revision = getSessionRevision()
    const current = () => !controller.signal.aborted && revision === getSessionRevision()
    setLoading(true)
    setError('')
    try {
      const data = await fetchData(controller.signal)
      if (current()) accept(data)
    } catch (cause) {
      if (!current()) return
      if (cause instanceof APIError && cause.status === 401) {
        try { await onUnauthorized(cause) } catch (failure) { if (current()) setError(errorMessage(failure)) }
      } else {
        setError(errorMessage(cause))
      }
    } finally {
      if (current()) {
        request.current = null
        setLoading(false)
      }
    }
  }

  function loadQuestions() {
    return read(signal => listZhihuQuestions(goalID, stepID, signal), setQuestions)
  }

  function loadAnswers(questionID: string) {
    const previous = pages.get(questionID)
    const offset = previous ? previous.next_offset : 0
    if (offset === null) return
    void read(signal => listZhihuAnswers(goalID, stepID, questionID, offset, signal), page => {
      setPages(current => {
        const answers = previous?.answers ?? []
        const seen = new Set(answers.map(answer => answer.id))
        return new Map(current).set(questionID, {
          answers: [...answers, ...page.answers.filter(answer => !seen.has(answer.id))],
          next_offset: page.next_offset,
        })
      })
    })
  }

  function open() {
    dialog.current?.showModal()
    if (questions === null) void loadQuestions()
  }

  function close() {
    cancelRequest()
    setSelected(null)
    dialog.current?.close()
  }

  function toggleQuestion(id: string) {
    cancelRequest()
    if (selected === id) {
      setSelected(null)
      return
    }
    setSelected(id)
    if (!pages.has(id)) loadAnswers(id)
  }

  return (
    <>
      <button type="button" className="topic-questions-entry" aria-haspopup="dialog" onClick={open}>
        <Icon name="chat" size={15} />知乎问题
      </button>
      <dialog ref={dialog} className="topic-questions" aria-labelledby={titleID}
        onCancel={event => { event.preventDefault(); close() }}
        onClick={event => { if (event.target === dialog.current) close() }}>
        <header className="topic-questions-heading">
          <div><h2 id={titleID}>知乎问题</h2><p>{stageTitle}</p></div>
          <button type="button" className="topic-questions-close" autoFocus aria-label="关闭知乎问题" onClick={close}>
            <Icon name="x" size={20} />
          </button>
        </header>
        <div className="topic-questions-reading">
          {!questions && loading && <p className="topic-questions-status" role="status">正在查找相关问题…</p>}
          {!questions && error && <div className="topic-questions-error">
            <p role="alert">{error}</p>
            <button type="button" className="text-button" onClick={() => void loadQuestions()}>重新读取问题</button>
          </div>}
          {questions?.length === 0 && <p className="topic-questions-status" role="status">这个阶段暂未找到相关的知乎问题。</p>}
          {questions && questions.length > 0 && <ul className="topic-questions-list">
            {questions.map(question => {
              const expanded = selected === question.id
              const answersID = `${titleID}-${question.id}`
              const page = pages.get(question.id)
              const original = sourceURL(question.url)
              return <li key={question.id}>
                <button type="button" className="topic-question-toggle" aria-expanded={expanded} aria-controls={answersID}
                  onClick={() => toggleQuestion(question.id)}>
                  <span>{question.title}</span><Icon name="chevronDown" size={16} />
                </button>
                <div id={answersID} className="topic-question-answers" hidden={!expanded}>
                  {expanded && <>
                    {original && <a href={original} data-learning-source target="_blank" rel="noopener noreferrer">查看知乎问题原文</a>}
                    {page && page.answers.length > 0 && <ul>
                      {page.answers.map(answer => {
                        const href = sourceURL(answer.url)
                        return <li key={answer.id} className="topic-question-answer">
                          <p>{answer.excerpt}</p>
                          {href && <a href={href} data-learning-source target="_blank" rel="noopener noreferrer">阅读原回答</a>}
                        </li>
                      })}
                    </ul>}
                    {page?.answers.length === 0 && !loading && !error && <p className="topic-questions-status" role="status">
                      {page.next_offset === null ? '暂无可用的回答摘要。' : '这一页暂无可用摘要，可以继续查看。'}
                    </p>}
                    {loading && <p className="topic-questions-status" role="status">正在读取回答摘要…</p>}
                    {error && <div className="topic-questions-error">
                      <p role="alert">{error}</p>
                      <button type="button" className="text-button" onClick={() => loadAnswers(question.id)}>重新读取回答</button>
                    </div>}
                    {page && page.next_offset !== null && !loading && !error && <button type="button" className="topic-question-more text-button"
                      onClick={() => loadAnswers(question.id)}>加载更多回答</button>}
                  </>}
                </div>
              </li>
            })}
          </ul>}
        </div>
      </dialog>
    </>
  )
}
