import { useEffect, useState } from 'react'

type Health = { state: 'checking' | 'online' } | { state: 'offline'; detail: string }

export function ServiceStatus() {
  const [health, setHealth] = useState<Health>({ state: 'checking' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    let active = true
    const timeout = window.setTimeout(() => controller.abort(), 6000)

    async function checkService() {
      try {
        const response = await fetch('/api/v1/health', {
          signal: controller.signal,
          cache: 'no-store',
          headers: { Accept: 'application/json' },
        })
        if (!response.ok) throw new Error(`服务返回 HTTP ${response.status}`)
        const data = await response.json().catch(() => null)
        if (data?.status !== 'ok') throw new Error('服务返回了未识别的状态')
        if (active) setHealth({ state: 'online' })
      } catch (cause) {
        if (!active) return
        const detail = controller.signal.aborted ? '连接超时' :
          cause instanceof TypeError ? '请检查网络与服务连接' :
          cause instanceof Error ? cause.message : '连接失败'
        setHealth({ state: 'offline', detail })
      } finally {
        window.clearTimeout(timeout)
      }
    }

    void checkService()
    return () => {
      active = false
      window.clearTimeout(timeout)
      controller.abort()
    }
  }, [attempt])

  function recheck() {
    setHealth({ state: 'checking' })
    setAttempt(previous => previous + 1)
  }

  return (
    <footer className="service-panel">
      <div className="connection" role="status">
        <span className={`indicator ${health.state}`} aria-hidden="true" />
        <div>
          {health.state === 'checking' && '正在连接学习服务…'}
          {health.state === 'online' && '学习服务已连接'}
          {health.state === 'offline' && <>学习服务连接失败<small>{health.detail}</small></>}
        </div>
      </div>
      <button type="button" onClick={recheck} disabled={health.state === 'checking'}>重新检测</button>
    </footer>
  )
}
