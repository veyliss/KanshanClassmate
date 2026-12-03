import { useEffect, useRef, useState } from 'react'
import { api, errorMessage, type Memory } from './api'
import { Icon } from './Icon'
import './reflection.css'

const kinds = { preference: '讲解偏好', learning: '学习要点' } as const
const filters = ['all', 'preference', 'learning'] as const
type Filter = typeof filters[number]
type Props = {
  onUnauthorized: (cause: unknown) => Promise<void>
  hasGoals?: boolean
  onOpenLearning?: () => void
}

function memoryDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' })
}

export function Memories({ onUnauthorized, hasGoals, onOpenLearning }: Props) {
  const [memories, setMemories] = useState<Memory[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [deleteError, setDeleteError] = useState('')
  const [notice, setNotice] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const [confirmID, setConfirmID] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const feedback = useRef<HTMLParagraphElement>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  const deleteTrigger = useRef<HTMLButtonElement | null>(null)
  const mounted = useRef(true)
  const preferenceCount = memories.filter(memory => memory.kind === 'preference').length
  const counts = { all: memories.length, preference: preferenceCount, learning: memories.length - preferenceCount }
  const entries = filter === 'all' ? memories : memories.filter(memory => memory.kind === filter)

  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  useEffect(() => {
    if (notice) feedback.current?.focus({ preventScroll: true })
  }, [notice])

  useEffect(() => {
    if (confirmID) cancelButton.current?.focus()
  }, [confirmID])

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setLoadError('')
    api<Memory[]>('/memories', { signal: controller.signal })
      .then(data => {
        if (!controller.signal.aborted) setMemories(data)
      })
      .catch(async cause => {
        if (controller.signal.aborted) return
        try {
          await onUnauthorized(cause)
        } catch (failure) {
          if (!controller.signal.aborted) setLoadError(errorMessage(failure))
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [attempt, onUnauthorized])

  function selectFilter(value: Filter) {
    setFilter(value)
    setConfirmID(null)
    setDeleteError('')
    setNotice('')
  }

  function cancelRemoval() {
    setConfirmID(null)
    setDeleteError('')
    deleteTrigger.current?.focus()
  }

  async function remove(memory: Memory) {
    if (deleting || confirmID !== memory.id) return
    setDeleting(true)
    setDeleteError('')
    try {
      await api(`/memories/${encodeURIComponent(memory.id)}`, { method: 'DELETE' })
      if (!mounted.current) return
      setMemories(previous => previous.filter(item => item.id !== memory.id))
      setConfirmID(null)
      setNotice(`已删除这条${kinds[memory.kind]}。`)
    } catch (cause) {
      if (!mounted.current) return
      try {
        await onUnauthorized(cause)
      } catch (failure) {
        if (mounted.current) setDeleteError(errorMessage(failure))
      }
    } finally {
      if (mounted.current) setDeleting(false)
    }
  }

  return (
    <section className="memories" aria-labelledby="memories-title">
      <header className="memories-intro">
        <span className="memories-intro-mark"><Icon name="memory" size={28} /></span>
        <div>
          <h2 id="memories-title">看山的记忆本</h2>
          <p>下次一起学习时，看山会参考你留下的讲解偏好和学习要点。</p>
        </div>
      </header>

      {loadError && <div className="memory-feedback is-error" role="alert"><p>{loadError}</p><button type="button" onClick={() => setAttempt(value => value + 1)}>重新读取</button></div>}
      {notice && <p className="memory-feedback" role="status" ref={feedback} tabIndex={-1}><Icon name="check" size={16} />{notice}</p>}
      {loading ? <p className="memories-loading" role="status">正在读取学习记忆…</p> : !loadError && (
        <div className="memory-paper">
          {memories.length > 0 && (
            <div className="memory-filters" aria-label="按记忆类型筛选" role="group">
              {filters.map(value => (
                <button key={value} type="button" aria-pressed={value === filter} disabled={deleting} onClick={() => selectFilter(value)}>
                  {value === 'all' ? '全部记忆' : kinds[value]}<span>{counts[value]}</span>
                </button>
              ))}
            </div>
          )}
          {entries.length ? (
            <ul className="memory-list">
              {entries.map(memory => {
                const confirming = confirmID === memory.id
                const updated = memoryDate(memory.updated_at)
                return (
                  <li key={memory.id} aria-busy={confirming && deleting}>
                    <span className={'memory-kind-icon kind-' + memory.kind}><Icon name={memory.kind === 'preference' ? 'sliders' : 'book'} size={19} /></span>
                    <div className="memory-detail">
                      <div className="memory-entry-meta"><strong>{kinds[memory.kind]}</strong>{updated && <time dateTime={memory.updated_at}>更新于 {updated}</time>}</div>
                      <p className="memory-content" id={`memory-text-${memory.id}`}>{memory.content}</p>
                    </div>
                    <button
                      className="memory-delete" type="button" disabled={deleting}
                      aria-expanded={confirming} aria-label={`删除${kinds[memory.kind]}：${memory.content}`}
                      onClick={event => {
                        if (confirming) { cancelRemoval(); return }
                        deleteTrigger.current = event.currentTarget
                        setNotice('')
                        setDeleteError('')
                        setConfirmID(memory.id)
                      }}
                    ><Icon name="trash" size={16} /><span>删除</span></button>
                    {confirming && (
                      <div className="memory-confirm" role="group" aria-label="确认删除记忆" aria-describedby={`memory-text-${memory.id}`}
                        onKeyDown={event => { if (event.key === 'Escape' && !deleting) cancelRemoval() }}>
                        <p>删除后，看山将从当前进度接着讲。之前的对话仍可查看。</p>
                        {memory.kind === 'learning' && <p>关联的复习项和自评结果会一并删除。</p>}
                        {deleteError && <p role="alert" className="memory-delete-error">删除失败。{deleteError}</p>}
                        <div className="memory-confirm-actions">
                          <button type="button" ref={cancelButton} disabled={deleting} onClick={cancelRemoval}>取消</button>
                          <button className="confirm-delete" type="button" disabled={deleting} onClick={() => void remove(memory)}>{deleting ? '正在删除…' : '确认删除'}</button>
                        </div>
                      </div>
                    )}
                  </li>
                )
              })}
            </ul>
          ) : (
            <div className="reflection-empty">
              <span className="reflection-empty-mark"><Icon name="book" size={31} /></span>
              <h3>{memories.length && filter !== 'all' ? `还没有${kinds[filter]}` : '还没有学习记忆'}</h3>
              <p>学习时可以告诉看山「我喜欢先举例，再讲原理」。</p>
              {memories.length ? <button type="button" onClick={() => selectFilter('all')}>查看全部记忆</button> : onOpenLearning && <button className="primary" type="button" onClick={onOpenLearning}>{hasGoals ? '去学习空间' : '创建学习目标'}<Icon name="arrowRight" size={16} /></button>}
            </div>
          )}
        </div>
      )}
    </section>
  )
}
