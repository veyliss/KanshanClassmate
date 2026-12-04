import { useEffect, useId, useRef, useState } from 'react'
import { errorMessage, listBranches, type Branch, type BranchLocation } from './api'
import { Icon } from './Icon'
import { readRecentBranch } from './recentLessons'
import './learning-branches.css'

type BranchListProps = {
  goalID: string
  parentID: string
  onOpen: (id: string) => void
  onUnauthorized: (cause: unknown) => Promise<void>
  current?: BranchLocation
  depth?: number
}

type TreeProps = BranchListProps & { count: number }

function BranchList({ goalID, parentID, onOpen, onUnauthorized, current, depth = 0 }: BranchListProps) {
  const [branches, setBranches] = useState<Branch[] | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  useEffect(() => {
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
  }, [goalID, parentID, onUnauthorized, retry])

  if (error) return <div className="branch-list-status" role="alert">{error}<button type="button" className="text-button" onClick={() => setRetry(value => value + 1)}>重试</button></div>
  if (!branches) return <p className="branch-list-status" role="status">正在读取分支…</p>
  if (!branches.length) return <p className="branch-list-status">这里还没有分支。可以从学习空间里的提问开一个。</p>
  return <ul className="branch-list" data-deep={depth >= 3}>
    {branches.map(item => <li key={item.id}>
      <button type="button" className="text-button branch-question" aria-current={item.id === current?.id ? 'location' : undefined}
        onClick={() => onOpen(item.id)}>
        <span>{item.title}</span>{item.id === current?.id && <small>当前分支</small>}
      </button>
      {item.branch_count > 0 && <LearningBranches goalID={goalID} parentID={item.id} count={item.branch_count}
        onOpen={onOpen} onUnauthorized={onUnauthorized} current={current} depth={depth + 1} />}
    </li>)}
  </ul>
}

export function LearningBranches({ count, ...props }: TreeProps) {
  const [open, setOpen] = useState(() => props.current?.ancestors.some(node => node.id === props.parentID) ?? false)
  if (!count) return null
  return <details className="learning-branches" open={open} onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{count} 条分支<Icon name="chevronDown" size={14} /></summary>
    {open && <BranchList {...props} />}
  </details>
}

export function BranchNavigator({ goalID, stepID, stageTitle, userID, conversationID, current, onOpen, onUnauthorized }: {
  goalID: string
  stepID: string
  stageTitle: string
  userID: string
  conversationID: string
  current?: BranchLocation
  onOpen: (id: string) => void
  onUnauthorized: (cause: unknown) => Promise<void>
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const headingID = useId()
  const [open, setOpen] = useState(false)
  const recent = open ? readRecentBranch(userID, conversationID, stepID) : null

  function select(id: string) {
    dialog.current?.close()
    if (id !== current?.id) onOpen(id)
  }

  return <>
    <button type="button" className="learning-space-goal-path" aria-haspopup="dialog" onClick={() => {
      dialog.current?.showModal()
      setOpen(true)
    }}><Icon name="route" size={15} />分支</button>
    <dialog ref={dialog} className="branch-navigator" aria-labelledby={headingID} onClose={() => setOpen(false)}>
      <header className="branch-navigator-heading">
        <div><h2 id={headingID}>阶段分支</h2><p>{stageTitle}</p></div>
        <button type="button" className="branch-navigator-close" aria-label="关闭分支列表" autoFocus
          onClick={() => dialog.current?.close()}><Icon name="x" size={18} /></button>
      </header>
      {open && <div className="branch-navigator-content">
        {recent && recent.id !== current?.id && <button type="button" className="branch-recent" onClick={() => select(recent.id)}>
          <span>继续上次分支</span><strong>{recent.title}</strong>
        </button>}
        <BranchList goalID={goalID} parentID={stepID} current={current} onOpen={select} onUnauthorized={onUnauthorized} />
      </div>}
    </dialog>
  </>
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
