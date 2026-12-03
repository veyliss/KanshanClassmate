import { useEffect, useState } from 'react'
import { errorMessage, listBranches, type Branch, type BranchLocation } from './api'
import { Icon } from './Icon'
import './learning-branches.css'

type ListProps = {
  goalID: string
  parentID: string
  count: number
  onOpen: (id: string) => void
  onUnauthorized: (cause: unknown) => Promise<void>
  depth?: number
}

export function LearningBranches({ goalID, parentID, count, onOpen, onUnauthorized, depth = 0 }: ListProps) {
  const [open, setOpen] = useState(false)
  const [branches, setBranches] = useState<Branch[] | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setError('')
    setBranches(null)
    void listBranches(goalID, parentID, controller.signal).then(items => {
      if (!controller.signal.aborted) setBranches(items)
    }).catch(async cause => {
      if (controller.signal.aborted) return
      try { await onUnauthorized(cause) } catch (failure) {
        if (!controller.signal.aborted) setError(errorMessage(failure))
      }
    })
    return () => controller.abort()
  }, [open, goalID, parentID, count, onUnauthorized, retry])

  if (!count) return null
  return <details className="learning-branches" data-deep={depth >= 2} onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{branches?.length ?? count} 条分支<Icon name="chevronDown" size={14} /></summary>
    {error ? <div role="alert">{error}<button type="button" className="text-button" onClick={() => setRetry(value => value + 1)}>重试</button></div>
      : !branches ? <p role="status">正在读取分支…</p>
        : branches.length === 0 ? <p>这里还没有分支。</p>
          : <ul>{branches.map(item => <li key={item.id}>
            <button type="button" className="text-button branch-question" onClick={() => onOpen(item.id)}>{item.title}</button>
            <LearningBranches goalID={goalID} parentID={item.id} count={item.branch_count} onOpen={onOpen} onUnauthorized={onUnauthorized} depth={depth + 1} />
          </li>)}</ul>}
  </details>
}

export function BranchTrail({ branch, onOpen }: {
  branch: BranchLocation
  onOpen: (id: string, sourceID?: string) => void
}) {
  const first = branch.ancestors[0]
  const parent = branch.ancestors.at(-1)
  return <nav className="branch-trail" aria-label="分支位置">
    {first && <button type="button" className="text-button" onClick={() => onOpen(first.id)}>{first.title}</button>}
    {branch.ancestors.length > 2 && <details onKeyDown={event => {
      if (event.key === 'Escape') {
        event.currentTarget.open = false
        event.currentTarget.querySelector('summary')?.focus({ preventScroll: true })
      }
    }}>
      <summary aria-label="查看上级分支">…</summary>
      <div className="branch-trail-ancestors">{branch.ancestors.slice(1, -1).map(item =>
        <button key={item.id} type="button" className="text-button" onClick={() => onOpen(item.id)}>{item.title}</button>)}</div>
    </details>}
    {parent && parent !== first && <button type="button" className="text-button" onClick={() => onOpen(parent.id)}>{parent.title}</button>}
    {parent && branch.source_id && <button type="button" className="text-button branch-origin" onClick={() => onOpen(parent.id, branch.source_id)}>原提问</button>}
  </nav>
}
