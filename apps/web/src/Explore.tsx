import { useEffect, useState } from 'react'
import { APIError, errorMessage, getSessionRevision, sourceURL, subscribeSessionReset } from './api'
import { listHotTopics, type HotTopic } from './exploreApi'
import { Icon } from './Icon'
import './explore.css'

type HotFeed = { status: 'loading' } | { status: 'ready'; topics: HotTopic[] } | { status: 'error'; message: string }

export function Explore({ onLearnTopic, onOpenZhida, onUnauthorized, learningBusy = false }: {
  onLearnTopic: (title: string) => void
  onOpenZhida: () => void
  onUnauthorized: (cause: unknown) => Promise<void>
  learningBusy?: boolean
}) {
  const [feed, setFeed] = useState<HotFeed>({ status: 'loading' })
  const [refresh, setRefresh] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    const revision = getSessionRevision()
    const current = () => !controller.signal.aborted && revision === getSessionRevision()
    const unsubscribe = subscribeSessionReset(() => controller.abort())
    setFeed({ status: 'loading' })

    async function load() {
      try {
        const topics = await listHotTopics(controller.signal)
        if (current()) setFeed({ status: 'ready', topics })
      } catch (cause) {
        if (!current()) return
        if (cause instanceof APIError && cause.status === 401) {
          try { await onUnauthorized(cause) } catch (failure) { cause = failure }
        }
        if (current()) setFeed({ status: 'error', message: errorMessage(cause) })
      }
    }

    void load()
    return () => { unsubscribe(); controller.abort() }
  }, [refresh, onUnauthorized])

  return <div className="explore-view">
    <aside className="explore-zhida" aria-label="知乎直答">
      <button type="button" className="explore-zhida-entry" onClick={onOpenZhida}>
        <Icon name="chat" size={25} />
        <strong>知乎直答</strong>
        <span>去提问<Icon name="arrowRight" size={16} /></span>
      </button>
    </aside>
    <section className="explore-hot" aria-labelledby="explore-hot-title" aria-busy={feed.status === 'loading'}>
      <header className="explore-hot-heading">
        <h2 id="explore-hot-title">知乎热榜</h2>
        <button type="button" className="explore-refresh text-button" disabled={feed.status === 'loading'} onClick={() => setRefresh(value => value + 1)}>
          {feed.status === 'error' ? '重试热榜' : '刷新热榜'}
        </button>
      </header>
      {feed.status === 'loading' && <p className="explore-status" role="status"><span className="loading-mark" />正在读取知乎热榜…</p>}
      {feed.status === 'error' && <p className="explore-status explore-error" role="alert">{feed.message}</p>}
      {feed.status === 'ready' && (feed.topics.length === 0
        ? <p className="explore-status" role="status">热榜暂时没有可浏览的话题。</p>
        : <ol className="explore-hot-list" role="list">
            {feed.topics.map(topic => {
              const original = sourceURL(topic.url)
              return <li key={topic.id} value={topic.rank}>
                <span className="explore-rank"><span className="visually-hidden">第</span>{topic.rank}<span className="visually-hidden">名</span></span>
                <div className="explore-topic">
                  <h3>{topic.title}</h3>
                  {topic.excerpt && <p>{topic.excerpt}</p>}
                  <div className="explore-topic-actions">
                    <button type="button" className="explore-learn-topic secondary" disabled={learningBusy}
                      aria-label={`以「${topic.title}」为学习目标`} onClick={() => onLearnTopic(topic.title)}>
                      <Icon name="flag" size={15} />设为学习目标
                    </button>
                    {original && <a href={original} target="_blank" rel="noopener noreferrer" data-learning-source
                      aria-label={`阅读「${topic.title}」的原文`}>阅读原文</a>}
                  </div>
                </div>
              </li>
            })}
          </ol>)}
    </section>
  </div>
}
