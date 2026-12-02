import { useEffect, useRef, useState } from 'react'
import { api, errorMessage, type Memory } from './api'
import './reflection.css'

const memoryGroups: { kind: Memory['kind']; title: string; description: string; empty: string }[] = [
  { kind: 'preference', title: '讲解偏好', description: '你希望看山怎样讲解。', empty: '学习时告诉看山你喜欢的讲解方式，例如先举例，再讲原理。保存的偏好会出现在这里。' },
  { kind: 'learning', title: '学习记忆', description: '后续需要继续练习或复习的要点。', empty: '开始学习后，看山会将有用的学习要点保存在这里，方便下次接着学。' },
]

function memoryDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' })
}

export function Memories({ onUnauthorized }: { onUnauthorized: (cause: unknown) => Promise<void> }) {
  const [memories, setMemories] = useState<Memory[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [deleteError, setDeleteError] = useState('')
  const [notice, setNotice] = useState('')
  const [deleting, setDeleting] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  const actionFeedback = useRef<HTMLParagraphElement>(null)

  useEffect(() => {
    if (notice || deleteError) actionFeedback.current?.focus({ preventScroll: true })
  }, [notice, deleteError])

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

  async function remove(memory: Memory) {
    if (deleting !== null) return
    setDeleting(memory.id)
    setDeleteError('')
    setNotice('')
    try {
      await api(`/memories/${encodeURIComponent(memory.id)}`, { method: 'DELETE' })
      setMemories(previous => previous.filter(item => item.id !== memory.id))
      setNotice(`已删除这条${memory.kind === 'preference' ? '讲解偏好' : '学习记忆'}。后续讲解将从当前进度接续。`)
    } catch (cause) {
      try {
        await onUnauthorized(cause)
      } catch (failure) {
        setDeleteError(errorMessage(failure))
      }
    } finally {
      setDeleting(null)
    }
  }

  return (
    <section className="memories" aria-labelledby="memories-title">
      <header className="memories-heading">
        <div>
          <h2 id="memories-title">用于下次讲解的记忆</h2>
          <p>看山会参考这些偏好和学习要点。你可以随时查看、删除。</p>
        </div>
        {!loading && !loadError && <span className="memories-total">已保存 {memories.length} 条</span>}
      </header>

      {loadError && (
        <div className="memories-feedback memories-feedback-error" role="alert">
          <p>{loadError}</p>
          <button type="button" onClick={() => setAttempt(value => value + 1)}>重新读取</button>
        </div>
      )}
      {deleteError && (
        <p className="memories-feedback memories-feedback-error" role="alert" ref={actionFeedback} tabIndex={-1}>未能删除这条记忆。{deleteError}</p>
      )}
      {notice && <p className="memories-feedback" role="status" ref={actionFeedback} tabIndex={-1}>{notice}</p>}

      {loading ? (
        <p className="memories-loading" role="status">正在读取学习记忆…</p>
      ) : !loadError && (
        <div className="memories-groups">
          {memoryGroups.map(group => {
            const entries = memories.filter(memory => memory.kind === group.kind)
            return (
              <section className="memories-group" key={group.kind} aria-labelledby={`memories-${group.kind}`}>
                <header className="memories-group-heading">
                  <h3 id={`memories-${group.kind}`}>{group.title}<span>{entries.length}</span></h3>
                  <p>{group.description}</p>
                </header>
                {entries.length ? (
                  <ul className="memories-list">
                    {entries.map(memory => {
                      const updated = memoryDate(memory.updated_at)
                      return (
                        <li key={memory.id} aria-busy={deleting === memory.id}>
                          <div className="memories-content">
                            <p>{memory.content}</p>
                            {updated && <time dateTime={memory.updated_at}>更新于 {updated}</time>}
                          </div>
                          <button
                            className="memories-delete"
                            type="button"
                            disabled={deleting !== null}
                            onClick={() => void remove(memory)}
                            aria-label={`删除${group.title}：${memory.content}`}
                          >
                            {deleting === memory.id ? '正在删除…' : '删除'}
                          </button>
                        </li>
                      )
                    })}
                  </ul>
                ) : <p className="memories-empty">{group.empty}</p>}
              </section>
            )
          })}
        </div>
      )}
      <p className="memories-footnote">删除后，看山会从当前进度重新接续教学。之前的对话仍可查看。</p>
    </section>
  )
}
