import { useEffect, useState } from 'react'
import { api, errorMessage, type Memory } from './api'

export function Memories({ onUnauthorized }: { onUnauthorized: (cause: unknown) => Promise<void> }) {
  const [memories, setMemories] = useState<Memory[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [deleting, setDeleting] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true); setError('')
    api<Memory[]>('/memories', { signal: controller.signal }).then(setMemories).catch(async cause => {
      if (!controller.signal.aborted) {
        try { await onUnauthorized(cause) } catch (failure) { if (!controller.signal.aborted) setError(errorMessage(failure)) }
      }
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [attempt, onUnauthorized])
  async function remove(memory: Memory) {
    setDeleting(memory.id); setError('')
    try {
      await api(`/memories/${encodeURIComponent(memory.id)}`, { method: 'DELETE' })
      setMemories(previous => previous.filter(item => item.id !== memory.id))
    } catch (cause) {
      try { await onUnauthorized(cause) } catch (failure) { setError(errorMessage(failure)) }
    } finally { setDeleting(null) }
  }
  return (
    <section className="memories">
      <div className="intro">
        <h2>看山记住的，是有助于下一次的事。</h2>
        <p>这里保存讲解偏好和需要复习的知识点。删除后，看山会从当前进度重新接续教学，你仍可查看之前的对话。</p>
      </div>
      {error && (
        <div className="error" role="alert">
          {error}
          <button onClick={() => setAttempt(value => value + 1)}>重新读取</button>
        </div>
      )}
      {loading ? (
        <p role="status">正在读取记忆…</p>
      ) : memories.length ? (
        <ul className="memory-list">
          {memories.map(memory => (
            <li key={memory.id}>
              <div>
                <span className="subtle">{memory.kind === 'preference' ? '讲解偏好' : '学习记忆'}</span>
                <p>{memory.content}</p>
              </div>
              <button
                disabled={deleting !== null}
                onClick={() => void remove(memory)}
                aria-label={`删除记忆：${memory.content}`}
              >
                {deleting === memory.id ? '正在删除…' : '删除'}
              </button>
            </li>
          ))}
        </ul>
      ) : !error && (
        <p className="empty">还没有保存的记忆。随着学习进行，有用的偏好和薄弱点会出现在这里。</p>
      )}
    </section>
  )
}
